package app

import (
	"path/filepath"
	"strings"
	"testing"

	"dealwatcher/internal/config"
)

func TestDefaultConfigYAMLMatchesPhonesPreset(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := config.EnsureDefaultConfig(path, []byte(DefaultConfigYAML)); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Categories) != 1 || cfg.Categories[0] != "Phones" {
		t.Fatalf("categories = %v, want [Phones]", cfg.Categories)
	}
	if len(cfg.Location.SearchURLs) != 7 {
		t.Fatalf("search URLs = %d, want 7", len(cfg.Location.SearchURLs))
	}
	if !strings.Contains(strings.Join(cfg.IncludeKeywords, "\n"), "iphone 11") {
		t.Fatal("default include keywords missing phone terms")
	}
	for _, u := range cfg.Location.SearchURLs {
		if !strings.Contains(u, "/marketplace/lusaka/search?query=") {
			t.Fatalf("unexpected URL %q", u)
		}
	}
}
