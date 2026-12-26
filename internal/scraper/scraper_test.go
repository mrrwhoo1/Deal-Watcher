package scraper

import (
	"testing"
	"time"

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
