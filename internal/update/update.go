// Package update checks GitHub Releases for a newer version of Deal Watcher.
// Only the hardcoded official repository is contacted; no personal data is sent.
package update

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	CurrentVersion = "1.0.0"

	// Official endpoints are hardcoded so metadata can never redirect the app
	// to an arbitrary download host. apiURL is a var so tests can point it at
	// a local server.
	DownloadURL   = "https://github.com/mrrwhoo1/Deal-Watcher/releases/latest"
	releasePrefix = "https://github.com/mrrwhoo1/Deal-Watcher/releases/tag/"

	CacheTTL         = 6 * time.Hour
	maxResponseBytes = 64 << 10
	requestTimeout   = 6 * time.Second
)

var apiURL = "https://api.github.com/repos/mrrwhoo1/Deal-Watcher/releases/latest"

// Info describes a newer release. URL is always DownloadURL, never taken from
// the remote response.
type Info struct {
	Version string `json:"version"`
	Notes   string `json:"notes"`
	URL     string `json:"-"`
}

type release struct {
	TagName    string `json:"tag_name"`
	HTMLURL    string `json:"html_url"`
	Body       string `json:"body"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

type cacheEntry struct {
	CheckedAt int64  `json:"checkedAt"`
	HasUpdate bool   `json:"hasUpdate"`
	Version   string `json:"version"`
	Notes     string `json:"notes"`
}

// Check looks for a newer release, using cachePath to avoid a network request
// on every app start. Set force to ignore the cache (manual check). A nil Info
// with a nil error means the app is up to date.
func Check(currentVersion, cachePath string, force bool) (*Info, error) {
	now := time.Now().Unix()
	if !force && cachePath != "" {
		if info, ok := loadCache(cachePath, currentVersion, now); ok {
			return info, nil
		}
	}

	info, err := fetch(currentVersion)
	if err != nil {
		return nil, err
	}
	if cachePath != "" {
		saveCache(cachePath, now, info)
	}
	return info, nil
}

func fetch(currentVersion string) (*Info, error) {
	// Never follow redirects, so only api.github.com itself can supply metadata.
	client := &http.Client{
		Timeout: requestTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	req, err := http.NewRequest(http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "DealWatcher/"+currentVersion)

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub releases returned %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxResponseBytes {
		return nil, fmt.Errorf("release metadata too large")
	}

	var rel release
	if err := json.Unmarshal(body, &rel); err != nil {
		return nil, fmt.Errorf("invalid release metadata: %w", err)
	}
	if rel.Draft || rel.Prerelease || !Newer(rel.TagName, currentVersion) {
		return nil, nil
	}
	// Only trust releases from the official repository.
	if rel.HTMLURL != "" && !strings.HasPrefix(rel.HTMLURL, releasePrefix) {
		return nil, nil
	}
	return &Info{
		Version: strings.TrimSpace(rel.TagName),
		Notes:   strings.TrimSpace(rel.Body),
		URL:     DownloadURL,
	}, nil
}

func loadCache(path, currentVersion string, now int64) (*Info, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var e cacheEntry
	if err := json.Unmarshal(b, &e); err != nil {
		return nil, false
	}
	if e.CheckedAt <= 0 || e.CheckedAt > now || now-e.CheckedAt >= int64(CacheTTL.Seconds()) {
		return nil, false
	}
	if !e.HasUpdate || !Newer(e.Version, currentVersion) {
		return nil, true
	}
	return &Info{
		Version: e.Version,
		Notes:   e.Notes,
		URL:     DownloadURL,
	}, true
}

func saveCache(path string, checkedAt int64, info *Info) {
	e := cacheEntry{CheckedAt: checkedAt}
	if info != nil {
		e.HasUpdate, e.Version, e.Notes = true, info.Version, info.Notes
	}
	b, err := json.Marshal(e)
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, path)
}

// Newer reports whether latest is a higher version than current. Leading "v"
// and prerelease/build suffixes are ignored.
func Newer(latest, current string) bool {
	a, okA := parseVersion(latest)
	b, okB := parseVersion(current)
	if !okA || !okB {
		return false
	}
	n := len(a)
	if len(b) > n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		var x, y int
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			return x > y
		}
	}
	return false
}

func parseVersion(s string) ([]int, bool) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "v"), "V")
	if i := strings.IndexAny(s, "-+"); i >= 0 {
		s = s[:i]
	}
	if s == "" {
		return nil, false
	}
	parts := strings.Split(s, ".")
	if len(parts) > 4 {
		return nil, false
	}
	out := make([]int, len(parts))
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nil, false
		}
		out[i] = n
	}
	return out, true
}
