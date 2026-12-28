package gui

import (
	"testing"
	"time"

	"dealwatcher/internal/config"
	"dealwatcher/internal/store"
)

func TestDealFilters(t *testing.T) {
	now := time.Now()
	row := func(ageDays *float64, seen time.Time) store.DealRow {
		return store.DealRow{AgeDays: ageDays, FirstSeen: seen.Format(time.RFC3339)}
	}
	recent := row(floatPtr(0.1), now.Add(-time.Minute))
	older := row(floatPtr(0.5), now.Add(-20*time.Minute))
	yesterday := row(floatPtr(1.0), now.Add(-26*time.Hour)) // "1 day ago" - must NOT count as today
	three := row(floatPtr(3), now.Add(-3*24*time.Hour))
	week := row(floatPtr(6), now.Add(-6*24*time.Hour))
	ancient := row(floatPtr(40), now.Add(-40*24*time.Hour))
	unknownRecent := row(nil, now.Add(-2*time.Minute))
	unknownYesterday := row(nil, now.Add(-26*time.Hour))

	ui := &AppUI{cfg: &config.Config{Watcher: config.Watcher{IntervalMinutes: 7}}, scanStart: now.Add(-5 * time.Minute)}

	ui.dealFilter = dealFilterRecent
	if !ui.matchesDealFilter(recent) || ui.matchesDealFilter(older) || !ui.matchesDealFilter(unknownRecent) {
		t.Fatal("Recent filter should show only deals from the current scan window")
	}
	ui.dealFilter = dealFilterToday
	if !ui.matchesDealFilter(recent) || !ui.matchesDealFilter(older) {
		t.Fatal("Today filter should include posts from the last hours of today")
	}
	if ui.matchesDealFilter(yesterday) || ui.matchesDealFilter(three) || ui.matchesDealFilter(unknownYesterday) {
		t.Fatal("Today filter must not include yesterday's posts")
	}
	ui.dealFilter = dealFilter3Days
	if !ui.matchesDealFilter(three) || ui.matchesDealFilter(week) {
		t.Fatal("3 days filter mismatch")
	}
	ui.dealFilter = dealFilterWeek
	if !ui.matchesDealFilter(week) || ui.matchesDealFilter(ancient) {
		t.Fatal("Week filter mismatch")
	}
	ui.dealFilter = dealFilterAll
	for _, r := range []store.DealRow{recent, older, yesterday, three, week, ancient, unknownRecent, unknownYesterday} {
		if !ui.matchesDealFilter(r) {
			t.Fatal("All should include every deal")
		}
	}
}
