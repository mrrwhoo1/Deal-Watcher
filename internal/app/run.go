package app

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"time"

	"dealwatcher/internal/browser"
	"dealwatcher/internal/config"
	"dealwatcher/internal/filter"
	"dealwatcher/internal/notify"
	"dealwatcher/internal/store"
	"dealwatcher/internal/watcher"
)

func DataDir() string { return config.DataDir() }
func ConfigPath() string { return config.DefaultConfigPath() }

func EnsureConfig() (string, error) {
	path := ConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		if err := os.WriteFile(path, []byte(DefaultConfigYAML), 0o644); err != nil {
			return "", err
		}
	}
	return path, nil
}

func Load() (*config.Config, string, error) {
	path, err := EnsureConfig()
	if err != nil {
		return nil, "", err
	}
	cfg, err := config.Load(path)
	if err != nil {
		return nil, path, err
	}
	applyPaths(cfg)
	return cfg, path, nil
}

func applyPaths(cfg *config.Config) {
	dir := DataDir()
	if !filepath.IsAbs(cfg.Watcher.ProfileDir) {
		cfg.Watcher.ProfileDir = filepath.Join(dir, cfg.Watcher.ProfileDir)
	}
	if !filepath.IsAbs(cfg.Watcher.DBPath) {
		cfg.Watcher.DBPath = filepath.Join(dir, cfg.Watcher.DBPath)
	}
	if !filepath.IsAbs(cfg.Watcher.LogPath) {
		cfg.Watcher.LogPath = filepath.Join(dir, cfg.Watcher.LogPath)
	}
}

func OpenStore(cfg *config.Config) (*store.Store, error) {
	if err := os.MkdirAll(filepath.Dir(cfg.Watcher.DBPath), 0o755); err != nil {
		return nil, err
	}
	return store.Open(cfg.Watcher.DBPath)
}

func SetupLogging(cfg *config.Config) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(cfg.Watcher.LogPath), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(cfg.Watcher.LogPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	log.SetOutput(io.MultiWriter(os.Stdout, f))
	log.SetFlags(log.LstdFlags)
	return f, nil
}

func TestAlert(cfg *config.Config) {
	p := 2400
	deal := &filter.Listing{
		ListingID:    "test",
		Title:        "TEST: Samsung S22 (deal watcher)",
		PriceZMW:     &p,
		PriceText:    "ZMW 2,400",
		Location:     "Lusaka, Zambia",
		URL:          "https://www.facebook.com/marketplace/109356825764085/",
		SearchURL:    "https://www.facebook.com/marketplace/109356825764085/",
		MatchedModel: "samsung s22",
		IsHot:        true,
		Reason:       "manual test alert",
		AgeText:      "just now",
	}
	ok := notify.Alert(cfg, deal)
	fmt.Println("Alert sent:", ok)
}

func RunOnce(cfg *config.Config, st *store.Store) error {
	r := watcher.New(cfg, st, watcher.Callbacks{
		OnLog: func(s string) { fmt.Println(s) },
	})
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	return r.RunOnce(ctx)
}

func Login(cfg *config.Config) error {
	browserPath, err := browser.DetectOrEnsure(config.DataDir())
	if err != nil {
		return err
	}
	fmt.Println("Using browser:", browserPath)
	return browser.Login(browserPath, cfg.Watcher.ProfileDir, 5*time.Minute)
}

func RunLoop(cfg *config.Config, st *store.Store) error {
	r := watcher.New(cfg, st, watcher.Callbacks{OnLog: func(s string) { fmt.Println(s) }})
	if err := r.Start(); err != nil {
		return err
	}
	// block forever; Stop() would be called by signal handling in fuller build
	select {}
}

const DefaultConfigYAML = `# Phone Deal Watcher config (Facebook Marketplace - Lusaka, Zambia)
location:
  city: "Lusaka, Zambia"
  search_urls:
    - "https://www.facebook.com/marketplace/109356825764085/search?query=Samsung%20S22&minPrice=500&maxPrice=3500&daysSinceListed=1&sortBy=creation_time_descend&exact=false"
    - "https://www.facebook.com/marketplace/109356825764085/search?query=Samsung%20S21&minPrice=500&maxPrice=3500&daysSinceListed=1&sortBy=creation_time_descend&exact=false"
    - "https://www.facebook.com/marketplace/109356825764085/search?query=Samsung%20S20&minPrice=500&maxPrice=3500&daysSinceListed=1&sortBy=creation_time_descend&exact=false"
    - "https://www.facebook.com/marketplace/109356825764085/search?query=iPhone%2011&minPrice=500&maxPrice=3500&daysSinceListed=1&sortBy=creation_time_descend&exact=false"
    - "https://www.facebook.com/marketplace/109356825764085/search?query=iPhone%2012&minPrice=500&maxPrice=3500&daysSinceListed=1&sortBy=creation_time_descend&exact=false"
    - "https://www.facebook.com/marketplace/109356825764085/search?query=Google%20Pixel%206&minPrice=500&maxPrice=3500&daysSinceListed=1&sortBy=creation_time_descend&exact=false"
    - "https://www.facebook.com/marketplace/109356825764085/search?query=Google%20Pixel%207&minPrice=500&maxPrice=3500&daysSinceListed=1&sortBy=creation_time_descend&exact=false"
    - "https://www.facebook.com/marketplace/109356825764085/search?query=Infinix&minPrice=500&maxPrice=3500&daysSinceListed=1&sortBy=creation_time_descend&exact=false"
    - "https://www.facebook.com/marketplace/109356825764085/search?query=Itel&minPrice=500&maxPrice=3500&daysSinceListed=1&sortBy=creation_time_descend&exact=false"

currency: "ZMW"

price:
  min: 500
  max: 3500

include_keywords:
  - "google pixel 5"
  - "google pixel 6"
  - "google pixel 7"
  - "pixel 5"
  - "pixel 6"
  - "pixel 7"
  - "pixel 6 pro"
  - "pixel 7 pro"
  - "iphone xr"
  - "iphone x"
  - "iphone xs"
  - "iphone xs max"
  - "iphone 11"
  - "iphone 11 pro"
  - "iphone 11 pro max"
  - "iphone 12"
  - "iphone 12 mini"
  - "samsung s20"
  - "samsung s21"
  - "samsung s22"
  - "galaxy s20"
  - "galaxy s21"
  - "galaxy s22"
  - "infinix"
  - "itel"

exclude_keywords:
  - "icloud locked"
  - "icloud lock"
  - "activation lock"
  - "locked icloud"
  - "fmi on"
  - "google locked"
  - "frp"
  - "mdm"
  - "blacklisted"
  - "bad esn"
  - "not working"
  - "for parts"
  - "broken screen"
  - "motherboard"
  - "cracked lcd"
  - "no power"
  - "display problem"

great_deals:
  "samsung s21": 3000
  "samsung s22": 3500
  "iphone 12": 3500
  "google pixel 6": 3000

alerts:
  desktop: true
  email:
    enabled: false
    smtp_host: "smtp.gmail.com"
    smtp_port: 587
    smtp_user: "yourgmail@gmail.com"
    smtp_password: "YOUR_GMAIL_APP_PASSWORD"
    from_addr: "yourgmail@gmail.com"
    to_addr: "yourgmail@gmail.com"

watcher:
  interval_minutes: 7
  jitter_seconds: 25
  max_listings_per_search: 30
  headless: true
  profile_dir: ".fb_profile"
  db_path: "deals.db"
  log_path: "watcher.log"
  max_age_days: 2
  skip_if_age_unknown: false
`
