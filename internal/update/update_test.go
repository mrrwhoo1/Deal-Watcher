package update

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		latest, current string
		want            bool
	}{
		{"v1.0.1", "1.0.0", true},
		{"v1.10.0", "v1.9.9", true},
		{"v2.0.0", "1.9.9", true},
		{"1.0.0", "1.0.0", false},
		{"v1.0.0", "1.0.1", false},
		{"v1.0.0-rc1", "1.0.0", false},
		{"not-a-version", "1.0.0", false},
		{"v1.0.0", "bad", false},
		{"", "1.0.0", false},
	}
	for _, c := range cases {
		if got := Newer(c.latest, c.current); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.latest, c.current, got, c.want)
		}
	}
}

func TestCheckFetchCacheAndForce(t *testing.T) {
	var hits atomic.Int32
	body := `{"tag_name":"v1.2.0","html_url":"https://github.com/mrrwhoo1/Deal-Watcher/releases/tag/v1.2.0","body":"New features","draft":false,"prerelease":false}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = fmt.Fprint(w, body)
	}))
	defer srv.Close()

	orig := apiURL
	apiURL = srv.URL
	defer func() { apiURL = orig }()

	cache := filepath.Join(t.TempDir(), "update_cache.json")
	info, err := Check("1.0.0", cache, false)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if info == nil || info.Version != "v1.2.0" || info.Notes != "New features" || info.URL != DownloadURL {
		t.Fatalf("unexpected info: %+v", info)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 request, got %d", hits.Load())
	}

	// Cached call makes no network request.
	info, err = Check("1.0.0", cache, false)
	if err != nil || info == nil || info.Version != "v1.2.0" {
		t.Fatalf("cached check = %+v, %v", info, err)
	}
	if hits.Load() != 1 {
		t.Fatalf("cache missed; got %d requests", hits.Load())
	}

	// Manual check bypasses the cache.
	body = `{"tag_name":"v1.0.0","body":null,"draft":false,"prerelease":false}`
	info, err = Check("1.0.0", cache, true)
	if err != nil || info != nil {
		t.Fatalf("expected up-to-date, got %+v, %v", info, err)
	}
	if hits.Load() != 2 {
		t.Fatalf("force check did not fetch: %d requests", hits.Load())
	}
	info, err = Check("1.0.0", cache, false)
	if err != nil || info != nil || hits.Load() != 2 {
		t.Fatalf("expected cached up-to-date, got %+v, %v, %d hits", info, err, hits.Load())
	}
}

func TestCheckIgnoresUnsafeReleases(t *testing.T) {
	cases := []string{
		`{"tag_name":"v9.0.0","draft":true}`,
		`{"tag_name":"v9.0.0","prerelease":true}`,
		`{"tag_name":"v9.0.0","html_url":"https://evil.example/releases/tag/v9.0.0"}`,
		`{"tag_name":"v9.0.0","html_url":"https://github.com/other/repo/releases/tag/v9.0.0"}`,
		`not json`,
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = fmt.Fprint(w, tc)
		}))
		orig := apiURL
		apiURL = srv.URL
		info, err := Check("1.0.0", "", true)
		apiURL = orig
		srv.Close()
		if err == nil && info != nil {
			t.Errorf("accepted unsafe release: %s", tc)
		}
	}
}

func TestCheckRejectsRedirect(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"tag_name":"v99.0.0"}`)
	}))
	defer target.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer srv.Close()
	orig := apiURL
	apiURL = srv.URL
	defer func() { apiURL = orig }()

	info, err := Check("1.0.0", "", true)
	if err == nil || info != nil {
		t.Fatalf("followed redirect: info=%+v err=%v", info, err)
	}
}

func TestCheckRejectsOversizedResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, strings.Repeat("x", maxResponseBytes+100))
	}))
	defer srv.Close()
	orig := apiURL
	apiURL = srv.URL
	defer func() { apiURL = orig }()

	_, err := Check("1.0.0", "", true)
	if err == nil {
		t.Fatal("expected oversized response error")
	}
}
