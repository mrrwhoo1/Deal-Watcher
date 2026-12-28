package store

import (
	"database/sql"
	"fmt"
	"time"

	_ "modernc.org/sqlite"

	"dealwatcher/internal/filter"
)

type Store struct {
	db *sql.DB
}

type DealRow struct {
	ListingID    string
	Title        string
	Description  string
	PriceZMW     *int
	PriceText    string
	Location     string
	URL          string
	SearchURL    string
	MatchedModel string
	IsHot        bool
	Reason       string
	AgeText      string
	AgeDays      *float64
	FirstSeen    string
	Notified     bool
}

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	// Serialize queries within the process so GUI reads never collide with
	// watcher writes, and wait briefly if another process holds the DB lock.
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA busy_timeout=5000; PRAGMA journal_mode=WAL;`); err != nil {
		db.Close()
		return nil, err
	}
	s := &Store{db: db}
	if err := s.init(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) init() error {
	_, err := s.db.Exec(`
		CREATE TABLE IF NOT EXISTS listings (
			listing_id TEXT PRIMARY KEY,
			title TEXT,
			description TEXT DEFAULT '',
			price_zmw INTEGER,
			price_text TEXT,
			location TEXT,
			url TEXT,
			search_url TEXT,
			matched_model TEXT,
			is_hot INTEGER,
			reason TEXT,
			age_text TEXT DEFAULT '',
			age_days REAL,
			first_seen TEXT,
			notified INTEGER DEFAULT 0
		);
		CREATE INDEX IF NOT EXISTS idx_listings_first_seen ON listings(first_seen);
	`)
	if err != nil {
		return err
	}
	// migrate old DBs
	cols := map[string]bool{}
	rows, err := s.db.Query(`PRAGMA table_info(listings)`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return err
		}
		cols[name] = true
	}
	if !cols["age_text"] {
		if _, err := s.db.Exec(`ALTER TABLE listings ADD COLUMN age_text TEXT DEFAULT ''`); err != nil {
			return err
		}
	}
	if !cols["age_days"] {
		if _, err := s.db.Exec(`ALTER TABLE listings ADD COLUMN age_days REAL`); err != nil {
			return err
		}
	}
	if !cols["description"] {
		if _, err := s.db.Exec(`ALTER TABLE listings ADD COLUMN description TEXT DEFAULT ''`); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Status(listingID string) (string, error) {
	var notified int
	err := s.db.QueryRow(`SELECT notified FROM listings WHERE listing_id = ?`, listingID).Scan(&notified)
	if err == sql.ErrNoRows {
		return "new", nil
	}
	if err != nil {
		return "", err
	}
	if notified == 0 {
		return "unnotified", nil
	}
	return "notified", nil
}

func (s *Store) Insert(l *filter.Listing) error {
	var ageDays interface{}
	if l.AgeDays != nil {
		ageDays = *l.AgeDays
	}
	var price interface{}
	if l.PriceZMW != nil {
		price = *l.PriceZMW
	}
	_, err := s.db.Exec(`
		INSERT OR IGNORE INTO listings
		(listing_id, title, description, price_zmw, price_text, location, url, search_url,
		 matched_model, is_hot, reason, age_text, age_days, first_seen, notified)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0)
	`, l.ListingID, l.Title, l.Description, price, l.PriceText, l.Location, l.URL, l.SearchURL,
		l.MatchedModel, boolToInt(l.IsHot), l.Reason, l.AgeText, ageDays, time.Now().Format(time.RFC3339))
	return err
}

// UpdateDescription fills in a post description for a previously stored listing.
func (s *Store) UpdateDescription(listingID, description string) error {
	if description == "" {
		return nil
	}
	_, err := s.db.Exec(`UPDATE listings SET description = ? WHERE listing_id = ? AND (description IS NULL OR description = '')`, description, listingID)
	return err
}

func (s *Store) MarkNotified(listingID string) error {
	_, err := s.db.Exec(`UPDATE listings SET notified = 1 WHERE listing_id = ?`, listingID)
	return err
}

func (s *Store) Recent(limit int) ([]DealRow, error) {
	if limit <= 0 {
		limit = 500
	}
	rows, err := s.db.Query(`
		SELECT listing_id, title, description, price_zmw, price_text, location, url, search_url,
		       matched_model, is_hot, reason, age_text, age_days, first_seen, notified
		FROM listings
		ORDER BY first_seen DESC, rowid DESC
		LIMIT ?
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DealRow{}
	for rows.Next() {
		var r DealRow
		var price sql.NullInt64
		var ageDays sql.NullFloat64
		var isHot, notified int
		if err := rows.Scan(&r.ListingID, &r.Title, &r.Description, &price, &r.PriceText, &r.Location, &r.URL, &r.SearchURL,
			&r.MatchedModel, &isHot, &r.Reason, &r.AgeText, &ageDays, &r.FirstSeen, &notified); err != nil {
			return nil, err
		}
		if price.Valid {
			v := int(price.Int64)
			r.PriceZMW = &v
		}
		if ageDays.Valid {
			v := ageDays.Float64
			r.AgeDays = &v
		}
		r.IsHot = isHot == 1
		r.Notified = notified == 1
		out = append(out, r)
	}
	return out, rows.Err()
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func (s *Store) Count() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM listings`).Scan(&n)
	return n, err
}

// Clear removes all previously scanned listings so the next scan treats them as new.
func (s *Store) Clear() error {
	_, err := s.db.Exec(`DELETE FROM listings`)
	return err
}

func (s *Store) String() string { return fmt.Sprintf("store(%p)", s.db) }
