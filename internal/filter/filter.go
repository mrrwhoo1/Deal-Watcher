package filter

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"dealwatcher/internal/config"
)

type Listing struct {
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
}

func Normalize(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(s))), " ")
}

var priceWithCurrency = regexp.MustCompile(`(?i)(?:ZMW|ZMK|K)\s*([0-9][0-9,\. ]{1,12})`)
var anyNumber = regexp.MustCompile(`([0-9][0-9,\. ]{2,12})`)

func ParsePriceZMW(text string) (*int, error) {
	t := strings.ToUpper(strings.ReplaceAll(text, "\u00a0", " "))
	m := priceWithCurrency.FindStringSubmatch(t)
	if m == nil {
		m = anyNumber.FindStringSubmatch(t)
	}
	if m == nil {
		return nil, fmt.Errorf("no number")
	}
	digits := regexp.MustCompile(`[^0-9]`).ReplaceAllString(m[1], "")
	if digits == "" {
		return nil, fmt.Errorf("no digits")
	}
	v, err := strconv.Atoi(digits)
	if err != nil {
		return nil, err
	}
	if v < 1 || v > 10_000_000 {
		return nil, fmt.Errorf("out of range")
	}
	return &v, nil
}

var ageRe = regexp.MustCompile(`(?i)(?:listed\s+)?(?:about\s+)?(a|an|\d+)\s*(minute|min|hour|hr|day|week|wk|month|year)s?\s+ago`)

func ParseAgeDays(text string) *float64 {
	t := Normalize(text)
	if t == "" {
		return nil
	}
	if strings.Contains(t, "just now") || strings.Contains(t, "moment") {
		v := 0.0
		return &v
	}
	m := ageRe.FindStringSubmatch(t)
	if m == nil {
		return nil
	}
	n := 1.0
	if m[1] != "a" && m[1] != "an" {
		nf, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			return nil
		}
		n = nf
	}
	var v float64
	switch strings.ToLower(m[2]) {
	case "minute", "min":
		v = n / (60 * 24)
	case "hour", "hr":
		v = n / 24
	case "day":
		v = n
	case "week", "wk":
		v = n * 7
	case "month":
		v = n * 30
	case "year":
		v = n * 365
	default:
		return nil
	}
	return &v
}

func KeywordMatch(text string, keywords []string) (string, bool) {
	t := Normalize(text)
	for _, kw := range keywords {
		k := Normalize(kw)
		if k != "" && strings.Contains(t, k) {
			return kw, true
		}
	}
	return "", false
}

func IsExcluded(text string, exclude []string) (string, bool)     { return KeywordMatch(text, exclude) }
func MatchesInclude(text string, include []string) (string, bool) { return KeywordMatch(text, include) }

func PickGreatDealModel(title string, greatDeals map[string]int) (string, *int) {
	t := Normalize(title)
	keys := make([]string, 0, len(greatDeals))
	for k := range greatDeals {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return len(keys[i]) > len(keys[j]) })
	for _, model := range keys {
		if strings.Contains(t, Normalize(model)) {
			cap := greatDeals[model]
			return model, &cap
		}
	}
	return "", nil
}

type RawListing struct {
	Title       string
	Description string
	PriceText   string
	Location    string
	AgeText     string
	URL         string
}

func ExtractListingID(url string) string {
	m := regexp.MustCompile(`/marketplace/item/(\d+)`).FindStringSubmatch(url)
	if m != nil {
		return m[1]
	}
	m = regexp.MustCompile(`[?&]id=(\d+)`).FindStringSubmatch(url)
	if m != nil {
		return m[1]
	}
	return ""
}

func Evaluate(raw RawListing, cfg *config.Config, searchURL string) (*Listing, string) {
	title := strings.TrimSpace(raw.Title)
	priceText := strings.TrimSpace(raw.PriceText)
	location := strings.TrimSpace(raw.Location)
	ageText := strings.TrimSpace(raw.AgeText)
	url := strings.TrimSpace(raw.URL)
	if title == "" || url == "" {
		return nil, ""
	}
	id := ExtractListingID(url)
	if id == "" {
		return nil, ""
	}
	description := strings.TrimSpace(raw.Description)
	full := title + " " + description + " " + priceText + " " + location
	matched, ok := MatchesInclude(full, cfg.IncludeKeywords)
	if !ok {
		return nil, ""
	}
	if ex, bad := IsExcluded(full, cfg.ExcludeKeywords); bad {
		return nil, "excluded:" + ex
	}
	price, err := ParsePriceZMW(priceText)
	if err != nil || price == nil {
		return nil, "no-price"
	}
	if *price < cfg.Price.Min || *price > cfg.Price.Max {
		return nil, ""
	}
	ageDays := ParseAgeDays(ageText)
	if cfg.Watcher.MaxAgeDays != nil {
		maxAge := *cfg.Watcher.MaxAgeDays
		if ageDays == nil {
			if cfg.Watcher.SkipIfAgeUnknown {
				return nil, "unknown-age"
			}
		} else if *ageDays > maxAge {
			return nil, "too-old"
		}
	}
	modelKey, greatCap := PickGreatDealModel(title, cfg.GreatDeals)
	isHot := false
	if greatCap != nil && *price <= *greatCap {
		isHot = true
	}
	reason := fmt.Sprintf("matched '%s', price %s %d", matched, cfg.Currency, *price)
	if ageText != "" {
		reason += ", age: " + ageText
	}
	if modelKey != "" && greatCap != nil {
		state := "ok"
		if isHot {
			state = "HOT"
		}
		reason += fmt.Sprintf(", target %s <= %d (%s)", modelKey, *greatCap, state)
	}
	match := matched
	if modelKey != "" {
		match = modelKey
	}
	return &Listing{
		ListingID:    id,
		Title:        title,
		Description:  description,
		PriceZMW:     price,
		PriceText:    priceText,
		Location:     location,
		URL:          url,
		SearchURL:    searchURL,
		MatchedModel: match,
		IsHot:        isHot,
		Reason:       reason,
		AgeText:      ageText,
		AgeDays:      ageDays,
	}, ""
}
