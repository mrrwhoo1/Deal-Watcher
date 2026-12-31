package watcher

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math/rand"
	"os"
	"path/filepath"
	"sync"
	"time"

	"dealwatcher/internal/browser"
	"dealwatcher/internal/config"
	"dealwatcher/internal/filter"
	"dealwatcher/internal/notify"
	"dealwatcher/internal/scraper"
	"dealwatcher/internal/store"
)

type Callbacks struct {
	OnLog            func(string)
	OnStatus         func(string)
	OnDeal           func(filter.Listing)
	OnError          func(string)
	OnBrowserMissing func()
}

type Runner struct {
	cfg     *config.Config
	store   *store.Store
	cb      Callbacks
	mu      sync.Mutex
	running bool
	stop    chan struct{}
}

func New(cfg *config.Config, st *store.Store, cb Callbacks) *Runner {
	return &Runner{cfg: cfg, store: st, cb: cb}
}

func (r *Runner) logf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	log.Print(msg)
	if r.cb.OnLog != nil {
		r.cb.OnLog(msg)
	}
}

func (r *Runner) status(s string) {
	if r.cb.OnStatus != nil {
		r.cb.OnStatus(s)
	}
}

func (r *Runner) Running() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.running
}

func (r *Runner) Stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.running && r.stop != nil {
		close(r.stop)
	}
}

func (r *Runner) Start() error {
	r.mu.Lock()
	if r.running {
		r.mu.Unlock()
		return fmt.Errorf("already running")
	}
	r.running = true
	r.stop = make(chan struct{})
	r.mu.Unlock()

	go func() {
		defer func() {
			r.mu.Lock()
			r.running = false
			r.mu.Unlock()
			r.status("Stopped")
		}()
		r.runLoop()
	}()
	return nil
}

func (r *Runner) RunOnce(ctx context.Context) error {
	r.status("Running — please be patient.")
	return r.checkOnce(ctx)
}

// scanTimeout gives every search URL its own time allowance (including a
// possible navigation retry) plus headroom for description fetches.
func scanTimeout(searchURLs int) time.Duration {
	d := 8*time.Minute + time.Duration(searchURLs)*90*time.Second
	if d > 40*time.Minute {
		d = 40 * time.Minute
	}
	return d
}

func (r *Runner) runLoop() {
	maxAge := "any"
	if r.cfg.Watcher.MaxAgeDays != nil {
		maxAge = fmt.Sprintf("%gd", *r.cfg.Watcher.MaxAgeDays)
	}
	r.logf("Watcher started. interval=%dm jitter=%ds maxAge=%s", r.cfg.Watcher.IntervalMinutes, r.cfg.Watcher.JitterSeconds, maxAge)
	for {
		r.status("Running — please be patient.")
		budget := scanTimeout(len(r.cfg.Location.SearchURLs))
		ctx, cancel := context.WithTimeout(context.Background(), budget)
		err := r.checkOnce(ctx)
		cancel()
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				err = fmt.Errorf("scan timed out after %s (some searches may have been skipped)", budget.Round(time.Second))
			}
			r.logf("Check failed: %v", err)
			if r.cb.OnError != nil {
				r.cb.OnError(err.Error())
			}
		}
		wait := time.Duration(r.cfg.Watcher.IntervalMinutes)*time.Minute + time.Duration(rand.Intn(r.cfg.Watcher.JitterSeconds+1))*time.Second
		prefix := "All caught up."
		if err != nil {
			prefix = "Had trouble checking — will try again."
		}
		r.status(fmt.Sprintf("%s Next check in %s", prefix, wait.Round(time.Second)))
		select {
		case <-time.After(wait):
		case <-r.stop:
			r.logf("Stop requested")
			return
		}
	}
}

func (r *Runner) checkOnce(ctx context.Context) error {
	dataDir := config.DataDir()
	browserPath, err := browser.DetectOrEnsure(dataDir, func() {
		if r.cb.OnBrowserMissing != nil {
			r.cb.OnBrowserMissing()
		}
	})
	if err != nil {
		return err
	}
	r.logf("Using browser: %s", browserPath)
	profileDir := r.cfg.Watcher.ProfileDir
	if !filepath.IsAbs(profileDir) {
		profileDir = filepath.Join(dataDir, profileDir)
	}

	bctx, cancel, err := browser.NewContext(browserPath, profileDir, r.cfg.Watcher.Headless)
	if err != nil {
		return fmt.Errorf("launch browser: %w", err)
	}
	defer cancel()

	type candidate struct {
		deal      *filter.Listing
		searchURL string
		status    string
	}
	seenThisRun := map[string]bool{}
	candidates := []candidate{}
	targets := []scraper.DescriptionTarget{}

	// Pass 1: sweep search URLs without opening item pages, so one slow listing
	// cannot hold up the rest of the searches.
	for i, searchURL := range r.cfg.Location.SearchURLs {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		freshURL := scraper.EnsureFreshSort(searchURL, r.cfg.Watcher.MaxAgeDays)
		r.status(fmt.Sprintf("Looking for new listings... (%d of %d)", i+1, len(r.cfg.Location.SearchURLs)))
		r.logf("Scanning: %s", freshURL)
		rawListings, err := scraper.CollectListings(bctx, freshURL, r.cfg.Watcher.MaxListingsPerSearch)
		if err != nil {
			r.logf("Scrape failed for %s: %v", freshURL, err)
			continue
		}
		for _, raw := range rawListings {
			deal, _ := filter.Evaluate(raw, r.cfg, searchURL)
			if deal == nil || seenThisRun[deal.ListingID] {
				continue
			}
			seenThisRun[deal.ListingID] = true

			status, err := r.store.Status(deal.ListingID)
			if err != nil {
				r.logf("DB status error: %v", err)
				continue
			}
			if status == "notified" {
				continue
			}
			candidates = append(candidates, candidate{deal: deal, searchURL: searchURL, status: status})
			targets = append(targets, scraper.DescriptionTarget{ListingID: deal.ListingID, URL: deal.URL})
		}
	}

	// Pass 2: fetch post descriptions for new/unnotified matches in parallel.
	// Descriptions are best-effort: a timeout leaves the description empty and
	// never drops the deal.
	descriptions := map[string]string{}
	if len(targets) > 0 {
		r.status("Reading listing details — this can take a moment...")
		descriptions = scraper.CollectDescriptions(ctx, bctx, targets, 3, func(id string, err error) {
			r.logf("Description skipped for %s: %v", id, err)
		})
	}

	// Pass 3: re-check keyword filters with descriptions, store, and alert.
	newCount := 0
	alerting := false
	for _, c := range candidates {
		deal := c.deal
		if desc := descriptions[deal.ListingID]; desc != "" {
			deal.Description = desc
			raw2 := filter.RawListing{
				Title: deal.Title, Description: deal.Description,
				PriceText: deal.PriceText, Location: deal.Location,
				AgeText: deal.AgeText, URL: deal.URL,
			}
			rechecked, _ := filter.Evaluate(raw2, r.cfg, c.searchURL)
			if rechecked == nil {
				continue
			}
			deal = rechecked
		}
		if c.status == "new" {
			if err := r.store.Insert(deal); err != nil {
				r.logf("DB insert error: %v", err)
				continue
			}
		} else if err := r.store.UpdateDescription(deal.ListingID, deal.Description); err != nil {
			r.logf("DB description update error: %v", err)
		}
		if !alerting {
			alerting = true
			r.status("Sending alerts for new deals...")
		}
		alerted := notify.Alert(r.cfg, deal)
		if alerted || !r.cfg.Alerts.Desktop && !r.cfg.Alerts.Email.Enabled {
			_ = r.store.MarkNotified(deal.ListingID)
		} else {
			r.logf("No alert delivered for %s; will retry next run", deal.ListingID)
		}
		if c.status == "new" {
			newCount++
			r.logf("MATCH: %s | %s | %s | %s", deal.Title, deal.PriceText, deal.Location, deal.URL)
			r.logf("  reason: %s", deal.Reason)
			if r.cb.OnDeal != nil {
				r.cb.OnDeal(*deal)
			}
		} else {
			r.logf("RETRY ALERT: %s | %s", deal.Title, deal.URL)
		}
	}
	if newCount == 0 {
		r.logf("No new matching deals this run.")
	} else {
		r.logf("New matching deals this run: %d", newCount)
	}
	return ctx.Err()
}

func AcquireLock(dataDir string) (*os.File, error) {
	lockPath := filepath.Join(dataDir, "watcher.lock")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	// simple lock via exclusive create behavior not portable; use pid file heuristic
	b := make([]byte, 64)
	n, _ := f.Read(b)
	if n > 0 {
		// best-effort: if pid exists on unix, refuse
		// on windows this is just advisory
		_ = b
	}
	_ = f.Truncate(0)
	_, _ = f.Seek(0, 0)
	_, _ = fmt.Fprintf(f, "%d", os.Getpid())
	return f, nil
}
