package config

import (
	"strings"
	"testing"
)

func TestPresetCategoriesAndGeneratedURLs(t *testing.T) {
	want := []string{"Phones", "Clothes", "Cars", "Shoes", "Houses"}
	if len(Categories) != len(want) {
		t.Fatalf("got %d presets, want %d", len(Categories), len(want))
	}
	for i, name := range want {
		if Categories[i].Name != name {
			t.Fatalf("preset %d = %q, want %q", i, Categories[i].Name, name)
		}
	}
	inc, exc, queries := PresetKeywords([]string{"Phones"})
	if len(inc) == 0 || len(exc) == 0 || len(queries) != 7 {
		t.Fatalf("unexpected phone preset sizes: inc=%d exc=%d queries=%d", len(inc), len(exc), len(queries))
	}

	c := &Config{Location: Location{City: "Lusaka, Zambia"}}
	c.ApplySelection([]string{"Phones"}, nil, nil, nil)
	if len(c.Location.SearchURLs) != 7 {
		t.Fatalf("default search URLs = %d, want 7", len(c.Location.SearchURLs))
	}
	for _, u := range c.Location.SearchURLs {
		if !strings.HasPrefix(u, "https://www.facebook.com/marketplace/lusaka/search?query=") {
			t.Fatalf("unexpected URL %q", u)
		}
		if !strings.Contains(u, "sortBy=creation_time_descend") || !strings.Contains(u, "daysSinceListed=1") {
			t.Fatalf("URL missing newest-first/date filter: %q", u)
		}
	}

	// Custom "Other" term and manual include keyword both generate their own link.
	c.ApplySelection([]string{"Phones"}, []string{"land"}, []string{"bikes"}, nil)
	joined := strings.Join(c.Location.SearchURLs, "\n")
	if !strings.Contains(joined, "query=land") || !strings.Contains(joined, "query=bikes") {
		t.Fatalf("custom/manual queries missing from URLs:\n%s", joined)
	}
	if !strings.Contains(strings.Join(c.IncludeKeywords, "\n"), "land") {
		t.Fatal("custom term not added to include keywords")
	}
	if !strings.Contains(strings.Join(c.ExcludeKeywords, "\n"), "icloud locked") {
		t.Fatal("phone exclude keywords missing")
	}

	urls := GeneratedSearchURLs("Lusaka", []string{"Houses"}, []string{"land"}, []string{"house", "plot"})
	joined = strings.Join(urls, "\n")
	if !strings.Contains(joined, "query=house") || !strings.Contains(joined, "query=land") || !strings.Contains(joined, "query=plot") {
		t.Fatalf("generated URLs missing queries:\n%s", joined)
	}
}
