package scraper

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/chromedp/chromedp"

	"dealwatcher/internal/filter"
)

type rawCard struct {
	URL  string `json:"url"`
	Text string `json:"text"`
	Alt  string `json:"alt"`
}

type scrapeResult struct {
	Cards []rawCard        `json:"cards"`
	Times map[string]int64 `json:"times"`
}

var itemIDRe = regexp.MustCompile(`/marketplace/item/(\d+)`)

// NavigationTimeout bounds one Marketplace page load. Slow pages are retried
// once before being reported as failed for that search URL.
const NavigationTimeout = 90 * time.Second

const collectCardsJS = `(() => {
	const out = [];
	const seen = new Set();
	for (const a of document.querySelectorAll('a[href*="/marketplace/item/"]')) {
		const href = a.getAttribute('href') || '';
		if (!href) continue;
		const clean = href.split('?')[0];
		const full = clean.startsWith('http') ? clean : ('https://www.facebook.com' + clean);
		if (seen.has(full)) continue;
		seen.add(full);
		let text = (a.innerText || '').trim();
		if (!text) {
			const p = a.closest('div');
			text = p ? (p.innerText || '').trim() : '';
		}
		let alt = '';
		const img = a.querySelector('img');
		if (img) alt = (img.getAttribute('alt') || '').trim();
		out.push({url: full, text: text, alt: alt});
		if (out.length >= 300) break;
	}
	// Search result cards do not render the posted date, but Facebook's
	// embedded Relay data carries creation_time (unix seconds) per listing.
	const times = {};
	const scripts = [...document.querySelectorAll('script')].map(s => s.textContent || '').join('\n');
	for (const c of out) {
		const m = c.url.match(/\/marketplace\/item\/(\d+)/);
		if (!m) continue;
		const pos = scripts.indexOf('"id":"' + m[1] + '"');
		if (pos < 0) continue;
		const tm = scripts.slice(pos, pos + 2000).match(/"creation_time":(\d{9,12})/);
		if (tm) times[m[1]] = Number(tm[1]);
	}
	return {cards: out, times: times};
})()`

// EnsureFreshSort upgrades any Marketplace search URL (including older saved or
// hand-written ones) to newest-first with Facebook's nearest date filter, so
// fresh posts surface ahead of relevance-ranked older listings.
func EnsureFreshSort(searchURL string, maxAgeDays *float64) string {
	u, err := url.Parse(searchURL)
	if err != nil || u.Host == "" {
		return searchURL
	}
	q := u.Query()
	q.Set("sortBy", "creation_time_descend")
	if !q.Has("exact") {
		q.Set("exact", "false")
	}
	switch {
	case maxAgeDays == nil || *maxAgeDays > 30:
		q.Del("daysSinceListed")
	case *maxAgeDays <= 1:
		q.Set("daysSinceListed", "1")
	case *maxAgeDays <= 7:
		q.Set("daysSinceListed", "7")
	default:
		q.Set("daysSinceListed", "30")
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func CollectListings(ctx context.Context, searchURL string, maxItems int) ([]filter.RawListing, error) {
	if maxItems <= 0 {
		maxItems = 80
	}
	navigate := func() error {
		navCtx, navCancel := context.WithTimeout(ctx, NavigationTimeout)
		defer navCancel()
		return chromedp.Run(navCtx,
			chromedp.Navigate(searchURL),
			chromedp.Sleep(3*time.Second),
		)
	}
	if err := navigate(); err != nil {
		if ctx.Err() != nil {
			return nil, err
		}
		log.Printf("Navigation failed for %s (%v), retrying once", searchURL, err)
		if err := navigate(); err != nil {
			return nil, err
		}
	}

	// Facebook virtualizes result cards: only ~20 are mounted at a time, so we
	// accumulate cards and Relay post times across scroll steps.
	all := map[string]rawCard{}
	times := map[string]int64{}
	order := []string{}
	collect := func() int {
		var res scrapeResult
		evalCtx, evalCancel := context.WithTimeout(ctx, 20*time.Second)
		defer evalCancel()
		if err := chromedp.Run(evalCtx, chromedp.Evaluate(collectCardsJS, &res)); err != nil {
			return 0
		}
		added := 0
		for _, c := range res.Cards {
			if c.URL == "" {
				continue
			}
			old, ok := all[c.URL]
			if !ok {
				added++
				order = append(order, c.URL)
			}
			if !ok || old.Text == "" {
				if c.Text != "" || !ok {
					all[c.URL] = c
				}
			}
		}
		for k, v := range res.Times {
			if v > 0 {
				times[k] = v
			}
		}
		return added
	}
	collect()
	stale := 0
	for i := 0; i < 8 && len(all) < maxItems; i++ {
		stepCtx, stepCancel := context.WithTimeout(ctx, 15*time.Second)
		_ = chromedp.Run(stepCtx,
			chromedp.Evaluate(`window.scrollBy(0, 900)`, nil),
			chromedp.Sleep(900*time.Millisecond),
		)
		stepCancel()
		if ctx.Err() != nil {
			break
		}
		if collect() == 0 {
			stale++
			if stale >= 2 {
				break
			}
		} else {
			stale = 0
		}
	}

	now := time.Now()
	results := []filter.RawListing{}
	for _, cardURL := range order {
		c := all[cardURL]
		ageText := ""
		if m := itemIDRe.FindStringSubmatch(c.URL); m != nil {
			if ts := times[m[1]]; ts > 0 {
				ageText = formatAge(now, ts)
			}
		}
		item := parseCard(c, ageText)
		if item.Title == "" {
			continue
		}
		results = append(results, item)
		if len(results) >= maxItems {
			break
		}
	}
	log.Printf("Found %d raw listings on %s", len(results), searchURL)
	return results, nil
}

// DescriptionTimeout bounds how long we spend on one item page. A slow listing
// must never hold up the rest of a scan, so descriptions are best-effort.
const DescriptionTimeout = 15 * time.Second

// DescriptionTarget identifies a listing whose post description should be read.
type DescriptionTarget struct {
	ListingID string
	URL       string
}

// CollectDescription opens a single Marketplace item page and reads the post's
// description from Facebook's embedded Relay payload (with a DOM fallback).
func CollectDescription(ctx context.Context, itemURL string) (string, error) {
	navCtx, cancel := context.WithTimeout(ctx, DescriptionTimeout)
	defer cancel()
	var scripts, body string
	if err := chromedp.Run(navCtx,
		chromedp.Navigate(itemURL),
		chromedp.WaitReady("body", chromedp.ByQuery),
		chromedp.Sleep(1500*time.Millisecond),
		chromedp.Evaluate(`[...document.querySelectorAll('script')].map(s => s.textContent || '').join('\n')`, &scripts),
	); err != nil {
		return "", wrapDescriptionErr(err)
	}
	if d := relayDescription(scripts); d != "" {
		return d, nil
	}
	if navCtx.Err() != nil {
		return "", wrapDescriptionErr(navCtx.Err())
	}
	_ = chromedp.Run(navCtx,
		chromedp.Sleep(1500*time.Millisecond),
		chromedp.Evaluate(`document.body.innerText`, &body),
	)
	return domDescription(body), nil
}

func wrapDescriptionErr(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("description fetch timed out after %s: %w", DescriptionTimeout, err)
	}
	return err
}

// CollectDescriptions fetches post descriptions for several listings in parallel,
// using a separate browser tab per worker so slow pages never stall each other.
// Failures are reported via onErr and simply leave that description empty.
func CollectDescriptions(ctx, bctx context.Context, targets []DescriptionTarget, workers int, onErr func(string, error)) map[string]string {
	out := map[string]string{}
	if len(targets) == 0 {
		return out
	}
	if workers < 1 {
		workers = 1
	}
	if workers > len(targets) {
		workers = len(targets)
	}
	jobs := make(chan DescriptionTarget)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for target := range jobs {
				if ctx.Err() != nil {
					continue // keep draining so the sender never blocks
				}
				tabCtx, tabCancel := chromedp.NewContext(bctx)
				stop := make(chan struct{})
				go func() {
					select {
					case <-ctx.Done():
						tabCancel()
					case <-stop:
					}
				}()
				desc, err := CollectDescription(tabCtx, target.URL)
				close(stop)
				tabCancel()
				if err != nil {
					if onErr != nil {
						onErr(target.ListingID, err)
					}
					continue
				}
				mu.Lock()
				out[target.ListingID] = desc
				mu.Unlock()
			}
		}()
	}
send:
	for _, target := range targets {
		select {
		case jobs <- target:
		case <-ctx.Done():
			break send
		}
	}
	close(jobs)
	wg.Wait()
	return out
}

var descriptionMarkers = []string{
	`"redacted_description":{"text":`,
	`"description":{"text":`,
}

func relayDescription(scripts string) string {
	for _, marker := range descriptionMarkers {
		idx := strings.Index(scripts, marker)
		if idx < 0 {
			continue
		}
		var s string
		if err := json.NewDecoder(strings.NewReader(scripts[idx+len(marker):])).Decode(&s); err == nil {
			if s = strings.TrimSpace(s); s != "" {
				return s
			}
		}
	}
	return ""
}

func domDescription(body string) string {
	lines := []string{}
	for _, ln := range strings.Split(body, "\n") {
		if s := strings.TrimSpace(ln); s != "" {
			lines = append(lines, s)
		}
	}
	start := -1
	for i, ln := range lines {
		if ln == "Details" || ln == "Condition" {
			start = i + 1
			break
		}
	}
	if start < 0 {
		return ""
	}
	out := []string{}
	for _, ln := range lines[start:] {
		low := strings.ToLower(ln)
		if strings.HasPrefix(low, "seller information") || strings.HasPrefix(low, "related searches") ||
			strings.Contains(ln, "Location is approximate") || ln == "Message" || ln == "Save" || ln == "Share" {
			break
		}
		if isConditionLine(ln) || strings.HasPrefix(low, "listed ") || strings.HasPrefix(low, "zmw") {
			continue
		}
		if len(ln) < 3 {
			continue
		}
		out = append(out, ln)
		if len(out) >= 6 {
			break
		}
	}
	return strings.TrimSpace(strings.Join(out, " "))
}

func isConditionLine(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "new", "like new", "good", "fair", "used - like new", "used - good",
		"used - fair", "used – like new", "used – good", "used – fair",
		"for parts or not working", "used", "condition":
		return true
	}
	return false
}

func formatAge(now time.Time, unix int64) string {
	if unix <= 0 || unix > now.Unix() {
		return "just now"
	}
	d := now.Unix() - unix
	unit := func(n int64, singular, plural string) string {
		if n == 1 {
			return "1 " + singular + " ago"
		}
		return fmt.Sprintf("%d %s ago", n, plural)
	}
	switch {
	case d < 60:
		return "just now"
	case d < 3600:
		return unit(d/60, "minute", "minutes")
	case d < 86400:
		return unit(d/3600, "hour", "hours")
	case d < 7*86400:
		return unit(d/86400, "day", "days")
	case d < 30*86400:
		return unit(d/(7*86400), "week", "weeks")
	default:
		return unit(d/(30*86400), "month", "months")
	}
}

func parseCard(c rawCard, ageText string) filter.RawListing {
	lines := []string{}
	for _, ln := range strings.Split(c.Text, "\n") {
		ln = strings.TrimSpace(ln)
		if ln != "" {
			lines = append(lines, ln)
		}
	}
	isBadge := func(ln string) bool {
		switch strings.ToLower(strings.TrimSpace(ln)) {
		case "just listed", "sponsored", "promoted", "new", "price dropped", "reduced":
			return true
		}
		return false
	}
	looksLikePrice := func(ln string) bool {
		u := strings.ToUpper(strings.TrimSpace(ln))
		if strings.EqualFold(u, "FREE") {
			return true
		}
		return strings.Contains(u, "ZMW") || strings.Contains(u, "ZMK") || strings.Contains(u, "USD") ||
			(strings.HasPrefix(u, "$") && containsDigit(ln)) ||
			(strings.HasPrefix(u, "K") && containsDigit(ln)) || isNumericish(ln)
	}
	priceText := ""
	for _, ln := range lines {
		if isBadge(ln) {
			continue
		}
		if looksLikePrice(ln) {
			priceText = ln
			break
		}
	}
	title := ""
	for _, ln := range lines {
		if ln == priceText || isBadge(ln) || (looksLikePrice(ln) && len(ln) <= 24) {
			continue
		}
		if len(ln) >= 4 && !isNumericish(ln) {
			title = ln
			break
		}
	}
	location := ""
	for i := len(lines) - 1; i >= 0; i-- {
		ln := lines[i]
		if ln == priceText || ln == title || isBadge(ln) {
			continue
		}
		if len(ln) <= 60 {
			location = ln
			break
		}
	}
	if ageText == "" {
		for _, ln := range lines {
			low := strings.ToLower(ln)
			if strings.Contains(low, "ago") || strings.Contains(low, "just now") || strings.Contains(low, "minute") || strings.Contains(low, "hour") || strings.Contains(low, "day") || strings.Contains(low, "week") || strings.Contains(low, "month") {
				ageText = ln
				break
			}
		}
	}
	if title == "" {
		title = strings.TrimSpace(c.Alt)
	}
	return filter.RawListing{Title: title, PriceText: priceText, Location: location, AgeText: ageText, URL: c.URL}
}

func isNumericish(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	hasDigit := false
	for _, r := range s {
		if r >= '0' && r <= '9' {
			hasDigit = true
			continue
		}
		if r != ',' && r != '.' && r != ' ' {
			return false
		}
	}
	return hasDigit
}

func containsDigit(s string) bool {
	for _, r := range s {
		if r >= '0' && r <= '9' {
			return true
		}
	}
	return false
}
