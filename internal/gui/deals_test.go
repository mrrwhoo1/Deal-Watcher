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
	three := row(floatPtr(3), now.Add(-3*24*time.Hour))
	week := row(floatPtr(6), now.Add(-6*24*time.Hour))
	ancient := row(floatPtr(40), now.Add(-40*24*time.Hour))
	unknown := row(nil, now.Add(-2*time.Minute))

	ui := &AppUI{cfg: &config.Config{Watcher: config.Watcher{IntervalMinutes: 7}}, scanStart: now.Add(-5 * time.Minute)}

	ui.dealFilter = dealFilterRecent
	if !ui.matchesDealFilter(recent) || ui.matchesDealFilter(older) || !ui.matchesDealFilter(unknown) {
		t.Fatal("Recent filter should show only deals from the current scan window")
	}
	ui.dealFilter = dealFilterToday
	if !ui.matchesDealFilter(recent) || !ui.matchesDealFilter(older) || ui.matchesDealFilter(three) {
		t.Fatal("Today filter mismatch")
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
	for _, r := range []store.DealRow{recent, older, three, week, ancient, unknown} {
		if !ui.matchesDealFilter(r) {
			t.Fatal("All should include every deal")
		}
	}
}
