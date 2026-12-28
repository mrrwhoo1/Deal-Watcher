package config

import (
	"net/url"
	"regexp"
	"strings"
)

// Category bundles Marketplace search queries with matching include/exclude
// keywords so users can watch different kinds of listings without hand-writing URLs.
type Category struct {
	Name    string
	Queries []string // used to build search_urls
	Include []string
	Exclude []string
}

const OtherCategory = "Other"

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

func NormalizeKeywords(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(s))), " ")
}

// CitySlug turns a city like "Lusaka, Zambia" into the Marketplace area "lusaka".
func CitySlug(city string) string {
	name, _, _ := strings.Cut(city, ",")
	s := nonSlug.ReplaceAllString(strings.ToLower(strings.TrimSpace(name)), "")
	if s == "" {
		return "lusaka"
	}
	return s
}

// SearchURL builds a Facebook Marketplace search link for a single query.
// Sorting by newest and limiting to the last day surfaces fresh posts first
// instead of relevance-ranked older listings.
func SearchURL(city, query string) string {
	return "https://www.facebook.com/marketplace/" + CitySlug(city) +
		"/search?query=" + url.QueryEscape(strings.TrimSpace(query)) +
		"&daysSinceListed=1&sortBy=creation_time_descend&exact=false"
}

// SearchURLs builds one Marketplace search link per query, de-duplicated.
func SearchURLs(city string, queries []string) []string {
	urls := []string{}
	for _, q := range UniqueStrings(queries) {
		urls = append(urls, SearchURL(city, q))
	}
	return urls
}

var Categories = []Category{
	{
		Name: "Phones",
		Queries: []string{
			"google pixel", "iphone", "samsung s20", "samsung s21", "samsung s22", "infinix", "itel",
		},
		Include: []string{
			"pixel 5", "pixel 5a", "pixel 6", "pixel 6a", "pixel 6 pro", "pixel 7", "pixel 7 pro",
			"iphone xr", "iphone x r", "iphone x", "iphone xs", "iphone 11", "iphone 12", "iphone 12 pro", "iphone 12 mini", "iphone 13",
			"s20", "s21", "s21+", "s22", "galaxy s20", "galaxy s21", "galaxy s22",
			"infinix", "itel",
		},
		Exclude: []string{
			"icloud locked", "icloud lock", "activation lock", "locked icloud", "fmi on",
			"google locked", "frp", "mdm", "blacklisted", "bad esn", "not working",
			"for parts", "broken screen", "motherboard", "cracked lcd", "no power", "display problem",
			"dead", "stolen",
		},
	},
	{
		Name: "Clothes",
		Queries: []string{
			"clothes", "shirts", "dresses", "jackets", "jeans", "hoodies",
		},
		Include: []string{
			"clothes", "clothing", "shirt", "dress", "jacket", "jeans", "trousers",
			"hoodie", "sweater", "blouse", "top", "skirt", "suit", "jumpsuit", "loungewear",
		},
		Exclude: []string{"for parts", "torn", "stained", "damaged", "dirty", "ripped", "stolen"},
	},
	{
		Name: "Cars",
		Queries: []string{
			"toyota", "honda", "nissan", "ford", "mazda", "hyundai", "kia", "mercedes", "bmw",
		},
		Include: []string{
			"toyota", "honda", "nissan", "ford", "mazda", "hyundai", "kia", "volkswagen",
			"mercedes", "benz", "bmw", "audi", "suzuki", "mitsubishi", "isuzu", "car", "suv", "sedan", "pickup", "bakkie",
		},
		Exclude: []string{
			"accident", "salvage", "for parts", "not running", "engine problem", "burnt",
			"flooded", "stolen", "no papers", "chassis only", "roller", "scrap", "dead",
		},
	},
	{
		Name: "Shoes",
		Queries: []string{
			"shoes", "sneakers", "trainers", "boots", "sandals",
		},
		Include: []string{
			"shoes", "sneakers", "trainers", "boots", "sandals", "heels", "flats",
			"loafers", "slippers", "nike", "adidas", "puma", "converse", "bata",
		},
		Exclude: []string{"worn out", "torn", "damaged", "single shoe", "one shoe", "for parts", "stolen"},
	},
	{
		Name: "Houses",
		Queries: []string{
			"house", "apartment", "flat", "townhouse", "house for rent",
		},
		Include: []string{
			"house", "apartment", "flat", "townhouse", "duplex", "rental",
			"for rent", "to let", "bedroom", "bedsitter", "cottage",
		},
		Exclude: []string{"for parts", "not available", "already booked", "scam", "stolen"},
	},
}

func CategoryByName(name string) (Category, bool) {
	for _, c := range Categories {
		if strings.EqualFold(c.Name, strings.TrimSpace(name)) {
			return c, true
		}
	}
	return Category{}, false
}

func canonicalNames(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, s := range in {
		if c, ok := CategoryByName(s); ok {
			key := strings.ToLower(c.Name)
			if !seen[key] {
				seen[key] = true
				out = append(out, c.Name)
			}
		} else if s = strings.TrimSpace(s); s != "" && !seen[strings.ToLower(s)] {
			seen[strings.ToLower(s)] = true
			out = append(out, s)
		}
	}
	return out
}

func UniqueStrings(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, s := range in {
		s = NormalizeKeywords(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func Difference(in, remove []string) []string {
	skip := map[string]bool{}
	for _, s := range remove {
		skip[NormalizeKeywords(s)] = true
	}
	out := []string{}
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s != "" && !skip[NormalizeKeywords(s)] {
			out = append(out, s)
		}
	}
	return out
}

// PresetKeywords returns the combined include/exclude keywords for chosen categories.
func PresetKeywords(names []string) (include, exclude, queries []string) {
	for _, name := range names {
		c, ok := CategoryByName(name)
		if !ok {
			continue
		}
		include = append(include, c.Include...)
		exclude = append(exclude, c.Exclude...)
		queries = append(queries, c.Queries...)
	}
	return UniqueStrings(include), UniqueStrings(exclude), UniqueStrings(queries)
}

// GeneratedSearchURLs returns the Marketplace URLs for selected presets, custom
// "Other" terms and any extra keywords typed into the include box.
func GeneratedSearchURLs(city string, selected, customTerms, include []string) []string {
	presetInc, _, presetQueries := PresetKeywords(selected)
	known := UniqueStrings(append(append([]string{}, presetInc...), customTerms...))
	manual := Difference(include, known)
	return SearchURLs(city, append(append(append([]string{}, presetQueries...), customTerms...), manual...))
}

// ApplySelection regenerates search URLs, include and exclude keywords from
// selected categories, custom "Other" terms and any extra manual keywords.
// customTerms are both searched and included; extra keywords typed into the
// include box also get their own generated Marketplace search link.
func (c *Config) ApplySelection(selected, customTerms, manualInclude, manualExclude []string) {
	presetInc, presetExc, _ := PresetKeywords(selected)
	terms := UniqueStrings(append(append([]string{}, customTerms...), manualInclude...))
	c.Categories = canonicalNames(selected)
	c.CustomTerms = UniqueStrings(customTerms)
	c.Location.SearchURLs = GeneratedSearchURLs(c.Location.City, c.Categories, c.CustomTerms, terms)
	c.IncludeKeywords = UniqueStrings(append(append([]string{}, presetInc...), terms...))
	c.ExcludeKeywords = UniqueStrings(append(append([]string{}, presetExc...), manualExclude...))
}
