package app

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"time"

	"gopkg.in/yaml.v3"

	"dealwatcher/internal/browser"
	"dealwatcher/internal/config"
	"dealwatcher/internal/filter"
	"dealwatcher/internal/notify"
	"dealwatcher/internal/store"
	"dealwatcher/internal/watcher"
)

func DataDir() string    { return config.DataDir() }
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

func Login(cfg *config.Config, onBrowserMissing ...func()) error {
	browserPath, err := browser.DetectOrEnsure(config.DataDir(), onBrowserMissing...)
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

// DefaultConfigYAML is generated from the Phones preset so search URLs,
// include and exclude keywords always stay consistent with the category list.
var DefaultConfigYAML = defaultConfigYAML()

func defaultConfigYAML() string {
	c := &config.Config{
		Location: config.Location{City: "Lusaka, Zambia"},
		Currency: "ZMW",
		Price:    config.Price{Min: 500, Max: 3500},
		GreatDeals: map[string]int{
			"samsung s21": 3000, "samsung s22": 3500,
			"iphone 12": 3500, "google pixel 6": 3000,
		},
		Alerts: config.Alerts{
			Desktop: true,
			Email: config.EmailAlerts{
				Enabled: false, SMTPHost: "smtp.gmail.com", SMTPPort: 587,
				SMTPUser: "yourgmail@gmail.com", SMTPPassword: "YOUR_GMAIL_APP_PASSWORD",
				FromAddr: "yourgmail@gmail.com", ToAddr: "yourgmail@gmail.com",
			},
		},
		Watcher: config.Watcher{
			IntervalMinutes: 7, JitterSeconds: 25, MaxListingsPerSearch: 80,
			Headless: true, ProfileDir: ".fb_profile", DBPath: "deals.db",
			LogPath: "watcher.log", MaxAgeDays: config.FloatPtr(2), SkipIfAgeUnknown: false,
		},
	}
	c.ApplySelection([]string{"Phones"}, nil, nil, nil)
	b, err := yaml.Marshal(c)
	if err != nil {
		panic(err)
	}
	return "# Phone Deal Watcher config (Facebook Marketplace - Lusaka, Zambia)\n" +
		"# Choose categories in Settings -> Preferences; search_urls and keywords are generated automatically.\n" + string(b)
}
