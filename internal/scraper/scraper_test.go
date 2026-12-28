package scraper

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"dealwatcher/internal/config"
	"dealwatcher/internal/filter"
)

func TestFormatAgeMatchesParseAgeDays(t *testing.T) {
	now := time.Unix(1798319177, 0)
	cases := []struct {
		desc string
		secs int64
		want string
		days float64
	}{
		{"just now", 10, "just now", 0},
		{"minutes", 5 * 60, "5 minutes ago", 5.0 / 1440},
		{"one hour", 3600, "1 hour ago", 1.0 / 24},
		{"hours", 3 * 3600, "3 hours ago", 3.0 / 24},
		{"one day", 86400, "1 day ago", 1},
		{"days", 3 * 86400, "3 days ago", 3},
		{"one week", 7 * 86400, "1 week ago", 7},
		{"weeks", 2 * 7 * 86400, "2 weeks ago", 14},
		{"months", 45 * 86400, "1 month ago", 30},
	}
	for _, tc := range cases {
		got := formatAge(now, now.Unix()-tc.secs)
		if got != tc.want {
			t.Fatalf("%s: got %q, want %q", tc.desc, got, tc.want)
		}
		days := filter.ParseAgeDays(got)
		if days == nil {
			t.Fatalf("%s: ParseAgeDays(%q) returned nil", tc.desc, got)
		}
		if diff := *days - tc.days; diff < -1e-6 || diff > 1e-6 {
			t.Fatalf("%s: ParseAgeDays(%q) = %v, want %v", tc.desc, got, *days, tc.days)
		}
	}
}

func TestEnsureFreshSort(t *testing.T) {
	base := "https://www.facebook.com/marketplace/lusaka/search?query=iphone"
	cases := []struct {
		days *float64
		want string
	}{
		{config.FloatPtr(1), "1"},
		{config.FloatPtr(3), "7"},
		{config.FloatPtr(7), "7"},
		{config.FloatPtr(14), "30"},
		{config.FloatPtr(30), "30"},
		{nil, ""},
	}
	for _, tc := range cases {
		u, err := url.Parse(EnsureFreshSort(base, tc.days))
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		if q.Get("query") != "iphone" || q.Get("sortBy") != "creation_time_descend" || q.Get("exact") != "false" {
			t.Fatalf("unexpected query for days=%v: %v", tc.days, q)
		}
		if q.Get("daysSinceListed") != tc.want {
			t.Fatalf("days=%v: daysSinceListed=%q, want %q", tc.days, q.Get("daysSinceListed"), tc.want)
		}
	}
	// Invalid URLs pass through untouched.
	if got := EnsureFreshSort("not a url", config.FloatPtr(1)); got != "not a url" {
		t.Fatalf("expected passthrough, got %q", got)
	}
	// An already fresh URL keeps its query term and becomes newest-first.
	fresh := EnsureFreshSort("https://www.facebook.com/marketplace/lusaka/search?query=s21+ultra&daysSinceListed=30", config.FloatPtr(7))
	if !strings.Contains(fresh, "daysSinceListed=7") || !strings.Contains(fresh, "query=s21+ultra") {
		t.Fatalf("unexpected fresh URL: %q", fresh)
	}
}

func TestParseCardJustListedBadge(t *testing.T) {
	c := rawCard{Text: "Just listed\n$10,800\niPhone 15 pro 128gb 92% battery health\nLusaka, Zambia"}
	got := parseCard(c, "54 minutes ago")
	if got.Title != "iPhone 15 pro 128gb 92% battery health" {
		t.Fatalf("title = %q, want real listing title", got.Title)
	}
	if got.PriceText != "$10,800" || got.Location != "Lusaka, Zambia" {
		t.Fatalf("price/location = %q / %q", got.PriceText, got.Location)
	}

	c2 := rawCard{Text: "Just listed\nZMW3,300\niPhone 11 Pro Max fully functional\nLusaka, Zambia"}
	got2 := parseCard(c2, "1 hour ago")
	if got2.Title != "iPhone 11 Pro Max fully functional" || got2.PriceText != "ZMW3,300" {
		t.Fatalf("unexpected card: %+v", got2)
	}
}
