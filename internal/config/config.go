package config

import (
	"os"
	"path/filepath"
	"runtime"

	"gopkg.in/yaml.v3"
)

type Location struct {
	City       string   `yaml:"city"`
	SearchURLs []string `yaml:"search_urls"`
}

type Price struct {
	Min int `yaml:"min"`
	Max int `yaml:"max"`
}

type EmailAlerts struct {
	Enabled      bool   `yaml:"enabled"`
	SMTPHost     string `yaml:"smtp_host"`
	SMTPPort     int    `yaml:"smtp_port"`
	SMTPUser     string `yaml:"smtp_user"`
	SMTPPassword string `yaml:"smtp_password"`
	FromAddr     string `yaml:"from_addr"`
	ToAddr       string `yaml:"to_addr"`
}

type Alerts struct {
	Desktop bool        `yaml:"desktop"`
	Email   EmailAlerts `yaml:"email"`
}

type Watcher struct {
	IntervalMinutes      int      `yaml:"interval_minutes"`
	JitterSeconds        int      `yaml:"jitter_seconds"`
	MaxListingsPerSearch int      `yaml:"max_listings_per_search"`
	Headless             bool     `yaml:"headless"`
	ProfileDir           string   `yaml:"profile_dir"`
	DBPath               string   `yaml:"db_path"`
	LogPath              string   `yaml:"log_path"`
	MaxAgeDays           *float64 `yaml:"max_age_days"`
	SkipIfAgeUnknown     bool     `yaml:"skip_if_age_unknown"`
}

type Config struct {
	Location        Location       `yaml:"location"`
	Currency        string         `yaml:"currency"`
	Price           Price          `yaml:"price"`
	Categories      []string       `yaml:"categories,omitempty"`
	CustomTerms     []string       `yaml:"custom_terms,omitempty"`
	IncludeKeywords []string       `yaml:"include_keywords"`
	ExcludeKeywords []string       `yaml:"exclude_keywords"`
	GreatDeals      map[string]int `yaml:"great_deals"`
	Alerts          Alerts         `yaml:"alerts"`
	Watcher         Watcher        `yaml:"watcher"`
}

func DataDir() string {
	if runtime.GOOS == "windows" {
		base := os.Getenv("LOCALAPPDATA")
		if base == "" {
			base = os.Getenv("APPDATA")
		}
		if base == "" {
			base, _ = os.UserHomeDir()
		}
		return filepath.Join(base, "PhoneDealWatcher")
	}
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(base, "phone-deal-watcher")
}

func DefaultConfigPath() string { return filepath.Join(DataDir(), "config.yaml") }

func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg Config
	if err := yaml.Unmarshal(b, &cfg); err != nil {
		return nil, err
	}
	cfg.applyDefaults()
	return &cfg, nil
}

func Save(path string, cfg *Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

func EnsureDefaultConfig(path string, exampleYAML []byte) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, exampleYAML, 0o644)
}

func (c *Config) applyDefaults() {
	if c.Currency == "" {
		c.Currency = "ZMW"
	}
	if c.Price.Max == 0 {
		c.Price.Max = 3500
	}
	if c.Watcher.IntervalMinutes <= 0 {
		c.Watcher.IntervalMinutes = 7
	}
	if c.Watcher.MaxListingsPerSearch <= 0 {
		c.Watcher.MaxListingsPerSearch = 80
	}
	if c.Watcher.ProfileDir == "" {
		c.Watcher.ProfileDir = ".fb_profile"
	}
	if c.Watcher.DBPath == "" {
		c.Watcher.DBPath = "deals.db"
	}
	if c.Watcher.LogPath == "" {
		c.Watcher.LogPath = "watcher.log"
	}
	if c.Alerts.Email.SMTPHost == "" {
		c.Alerts.Email.SMTPHost = "smtp.gmail.com"
	}
	if c.Alerts.Email.SMTPPort == 0 {
		c.Alerts.Email.SMTPPort = 587
	}
	// Existing phone-focused configs predate the categories field: infer Phones
	// so the Settings UI shows the matching preset instead of an empty selection.
	if len(c.Categories) == 0 && len(c.Location.SearchURLs) > 0 {
		phoneInc, _, _ := PresetKeywords([]string{"Phones"})
		have := map[string]bool{}
		for _, kw := range c.IncludeKeywords {
			have[NormalizeKeywords(kw)] = true
		}
		for _, kw := range phoneInc {
			if have[NormalizeKeywords(kw)] {
				c.Categories = []string{"Phones"}
				break
			}
		}
	}
}

func FloatPtr(v float64) *float64 { return &v }
