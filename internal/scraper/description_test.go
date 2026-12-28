package scraper

import "testing"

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
