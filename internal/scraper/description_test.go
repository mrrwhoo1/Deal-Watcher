package scraper

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestRelayDescription(t *testing.T) {
	scripts := `... "redacted_description":{"text":"No face iPhone 11 64gb battery health 76\u0025 going at k2300 \u0026 swap"},"creation_time":1798293036 ...`
	got := relayDescription(scripts)
	want := "No face iPhone 11 64gb battery health 76% going at k2300 & swap"
	if got != want {
		t.Fatalf("relayDescription = %q, want %q", got, want)
	}
	if relayDescription("no payload here") != "" {
		t.Fatal("expected empty description")
	}
}

func TestDOMDescriptionFallback(t *testing.T) {
	body := "iPhone 11\nZMW2,200\nListed a day ago in Lusaka, Zambia\nMessage\nSave\nShare\nDetails\nCondition\nUsed – fair\nClean phone, battery 76%\nLusaka, Zambia · Location is approximate\nSeller information\n"
	got := domDescription(body)
	want := "Clean phone, battery 76%"
	if got != want {
		t.Fatalf("domDescription = %q, want %q", got, want)
	}
}

func TestWrapDescriptionErr(t *testing.T) {
	got := wrapDescriptionErr(context.DeadlineExceeded)
	if !errors.Is(got, context.DeadlineExceeded) {
		t.Fatalf("expected deadline error, got %v", got)
	}
	if !strings.Contains(got.Error(), "description fetch timed out after") || !strings.Contains(got.Error(), "context deadline exceeded") {
		t.Fatalf("expected descriptive timeout message, got %q", got.Error())
	}
	other := errors.New("navigation failed")
	if wrapDescriptionErr(other) != other {
		t.Fatal("non-deadline errors should be returned unchanged")
	}
}
