package watcher

import (
	"testing"
	"time"
)

func TestScanTimeoutScalesWithSearchURLs(t *testing.T) {
	cases := []struct {
		urls int
		want time.Duration
	}{
		{0, 10 * time.Minute},
		{10, 17*time.Minute + 30*time.Second},
		{100, 30 * time.Minute}, // capped
	}
	for _, tc := range cases {
		if got := scanTimeout(tc.urls); got != tc.want {
			t.Fatalf("scanTimeout(%d) = %v, want %v", tc.urls, got, tc.want)
		}
	}
}
