package gui

import (
	"testing"
	"time"

	"dealwatcher/internal/store"
)

func TestPostedAgeAdvancesWithTime(t *testing.T) {
	seen := time.Now().Add(-26 * time.Hour)
	r := store.DealRow{
		Title: "iPhone 11", AgeText: "1 day ago", AgeDays: floatPtr(1),
		FirstSeen: seen.Format(time.RFC3339),
	}
	// Snapshot stored 26h ago at "1 day ago"; by now it is over 2 days old.
	got := displayPostedAge(r, time.Now())
	if got != "2 days ago" {
		t.Fatalf("displayPostedAge = %q, want %q", got, "2 days ago")
	}

	ui := &AppUI{dealFilter: dealFilterToday}
	if ui.matchesDealFilter(r) {
		t.Fatal("a 2-day-old post should no longer match Today")
	}
	ui.dealFilter = dealFilter3Days
	if !ui.matchesDealFilter(r) {
		t.Fatal("a 2-day-old post should match 3 days")
	}
}

func TestFormatPostedAge(t *testing.T) {
	cases := []struct {
		days float64
		want string
	}{
		{0.0, "just now"},
		{0.001, "1 minute ago"},
		{3.0 / 1440.0, "3 minutes ago"},
		{1 / 24.0, "1 hour ago"},
		{3 / 24.0, "3 hours ago"},
		{1, "1 day ago"},
		{2, "2 days ago"},
		{7, "1 week ago"},
		{30, "1 month ago"},
	}
	for _, tc := range cases {
		if got := formatPostedAge(tc.days); got != tc.want {
			t.Errorf("formatPostedAge(%v) = %q, want %q", tc.days, got, tc.want)
		}
	}
}
