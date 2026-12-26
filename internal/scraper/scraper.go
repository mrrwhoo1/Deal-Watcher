package scraper

import (
	"context"
	"log"
	"strings"
	"time"

	"github.com/chromedp/chromedp"

	"dealwatcher/internal/filter"
)

type rawCard struct {
	URL  string `json:"url"`
	Text string `json:"text"`
	Alt  string `json:"alt"`
}

func CollectListings(ctx context.Context, searchURL string, maxItems int) ([]filter.RawListing, error) {
	if maxItems <= 0 {
		maxItems = 30
	}
	navCtx, navCancel := context.WithTimeout(ctx, 45*time.Second)
	err := chromedp.Run(navCtx,
		chromedp.Navigate(searchURL),
		chromedp.Sleep(3*time.Second),
	)
	navCancel()
	if err != nil {
		return nil, err
	}
	for i := 0; i < 2; i++ {
		stepCtx, stepCancel := context.WithTimeout(ctx, 15*time.Second)
		_ = chromedp.Run(stepCtx,
			chromedp.Evaluate(`window.scrollBy(0, 1200)`, nil),
			chromedp.Sleep(1*time.Second),
		)
		stepCancel()
	}
	var cards []rawCard
	evalCtx, evalCancel := context.WithTimeout(ctx, 20*time.Second)
	defer evalCancel()
	if err := chromedp.Run(evalCtx,
		chromedp.Evaluate(`
			(() => {
				const out = [];
				const seen = new Set();
				for (const a of document.querySelectorAll('a[href*="/marketplace/item/"]')) {
					const href = a.getAttribute('href') || '';
					if (!href) continue;
					const clean = href.split('?')[0];
					const full = clean.startsWith('http') ? clean : ('https://www.facebook.com' + clean);
					if (seen.has(full)) continue;
					seen.add(full);
					let text = (a.innerText || '').trim();
					if (!text) {
						const p = a.closest('div');
						text = p ? (p.innerText || '').trim() : '';
					}
					let alt = '';
					const img = a.querySelector('img');
					if (img) alt = (img.getAttribute('alt') || '').trim();
					out.push({url: full, text: text, alt: alt});
					if (out.length >= 300) break;
				}
				return out;
			})()
		`, &cards),
	); err != nil {
		return nil, err
	}

	seen := map[string]bool{}
	results := []filter.RawListing{}
	for _, c := range cards {
		if c.URL == "" || seen[c.URL] {
			continue
		}
		seen[c.URL] = true
		item := parseCard(c)
		if item.Title == "" {
			continue
		}
		results = append(results, item)
		if len(results) >= maxItems {
			break
		}
	}
	log.Printf("Found %d raw listings on %s", len(results), searchURL)
	return results, nil
}

func parseCard(c rawCard) filter.RawListing {
	lines := []string{}
	for _, ln := range strings.Split(c.Text, "\n") {
		ln = strings.TrimSpace(ln)
		if ln != "" {
			lines = append(lines, ln)
		}
	}
	priceText := ""
	for _, ln := range lines {
		u := strings.ToUpper(ln)
		if strings.Contains(u, "ZMW") || strings.Contains(u, "ZMK") || (strings.HasPrefix(u, "K") && containsDigit(ln)) || isNumericish(ln) {
			priceText = ln
			break
		}
	}
	title := ""
	for _, ln := range lines {
		if ln == priceText {
			continue
		}
		if len(ln) >= 4 && !isNumericish(ln) {
			title = ln
			break
		}
	}
	location := ""
	for i := len(lines) - 1; i >= 0; i-- {
		ln := lines[i]
		if ln == priceText || ln == title {
			continue
		}
		if len(ln) <= 60 {
			location = ln
			break
		}
	}
	ageText := ""
	for _, ln := range lines {
		low := strings.ToLower(ln)
		if strings.Contains(low, "ago") || strings.Contains(low, "just now") || strings.Contains(low, "minute") || strings.Contains(low, "hour") || strings.Contains(low, "day") || strings.Contains(low, "week") || strings.Contains(low, "month") {
			ageText = ln
			break
		}
	}
	if title == "" {
		title = strings.TrimSpace(c.Alt)
	}
	return filter.RawListing{Title: title, PriceText: priceText, Location: location, AgeText: ageText, URL: c.URL}
}

func isNumericish(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	hasDigit := false
	for _, r := range s {
		if r >= '0' && r <= '9' {
			hasDigit = true
			continue
		}
		if r != ',' && r != '.' && r != ' ' {
			return false
		}
	}
	return hasDigit
}

func containsDigit(s string) bool {
	for _, r := range s {
		if r >= '0' && r <= '9' {
			return true
		}
	}
	return false
}
