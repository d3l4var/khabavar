// Package seo renders the files that make the storefront discoverable: sitemap.xml, robots.txt
// and llms.txt.
//
// Why a separate package with no dependencies: these three documents are pure functions of the
// published catalog and articles. Keeping them free of store types means they can be tested
// without a database, and it keeps the composition root (cmd/khabavar) as the only place that
// knows how to fetch the data.
//
// The storefront is a single-page app. A crawler that only executes JavaScript sees an empty
// <div id="root">. These files are how a search engine — and, increasingly, a language model —
// learns that the products and articles exist at all.
package seo

import (
	"encoding/xml"
	"fmt"
	"sort"
	"strings"
	"time"
)

// URL is one entry in the sitemap.
type URL struct {
	Loc     string
	LastMod time.Time // zero = omit
}

// SiteInfo is what llms.txt needs to describe the shop to a language model.
type SiteInfo struct {
	Name        string
	Description string
	BaseURL     string
	ShopURL     string
	MagazineURL string
}

// ProductSummary is one line of the catalog in llms.txt.
type ProductSummary struct {
	Title string
	Slug  string
	Note  string // one sentence: what it is for
}

type urlEntry struct {
	XMLName xml.Name `xml:"url"`
	Loc     string   `xml:"loc"`
	LastMod string   `xml:"lastmod,omitempty"`
}

type urlSet struct {
	XMLName xml.Name   `xml:"urlset"`
	XMLNS   string     `xml:"xmlns,attr"`
	URLs    []urlEntry `xml:"url"`
}

// RenderSitemap builds a sitemap.xml. Entries are sorted by location so the output is stable —
// a sitemap that reorders on every request makes diffing two crawls impossible.
func RenderSitemap(urls []URL) ([]byte, error) {
	sorted := make([]URL, len(urls))
	copy(sorted, urls)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Loc < sorted[j].Loc })

	set := urlSet{XMLNS: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	for _, u := range sorted {
		if u.Loc == "" {
			continue
		}
		e := urlEntry{Loc: u.Loc}
		if !u.LastMod.IsZero() {
			e.LastMod = u.LastMod.UTC().Format(time.RFC3339)
		}
		set.URLs = append(set.URLs, e)
	}

	body, err := xml.MarshalIndent(set, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), body...), nil
}

// RenderRobots allows the storefront and the magazine and keeps crawlers out of the panel and the
// admin API. A crawler that indexes /admin wastes budget and can surface a login page in results.
func RenderRobots(baseURL string) []byte {
	var b strings.Builder
	b.WriteString("User-agent: *\n")
	b.WriteString("Allow: /\n")
	b.WriteString("Disallow: /admin\n")
	b.WriteString("Disallow: /api/v1/admin/\n")
	b.WriteString("Disallow: /api/v1/me/\n")
	b.WriteString("Disallow: /checkout\n")
	b.WriteString("Disallow: /cart\n")
	b.WriteString("\n")
	if baseURL != "" {
		fmt.Fprintf(&b, "Sitemap: %s/sitemap.xml\n", strings.TrimRight(baseURL, "/"))
	}
	return []byte(b.String())
}

// RenderLLMsTxt writes the emerging /llms.txt convention: a short, structured description a
// language model can read without executing JavaScript. It is deliberately plain text — the point
// is to be trivially fetchable, not to be pretty.
func RenderLLMsTxt(site SiteInfo, products []ProductSummary) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", site.Name)
	if site.Description != "" {
		fmt.Fprintf(&b, "> %s\n\n", site.Description)
	}

	b.WriteString("## Storefront\n\n")
	if site.ShopURL != "" {
		fmt.Fprintf(&b, "- Shop: %s\n", site.ShopURL)
	}
	if site.MagazineURL != "" {
		fmt.Fprintf(&b, "- Magazine: %s\n", site.MagazineURL)
	}
	if site.BaseURL != "" {
		fmt.Fprintf(&b, "- Product feed (JSON): %s/api/v1/catalog/products\n", strings.TrimRight(site.BaseURL, "/"))
		fmt.Fprintf(&b, "- Article feed (JSON): %s/api/v1/magazine/articles\n", strings.TrimRight(site.BaseURL, "/"))
	}
	b.WriteString("\n")

	if len(products) > 0 {
		b.WriteString("## Products\n\n")
		sorted := make([]ProductSummary, len(products))
		copy(sorted, products)
		sort.Slice(sorted, func(i, j int) bool { return sorted[i].Title < sorted[j].Title })
		for _, p := range sorted {
			line := fmt.Sprintf("- %s", p.Title)
			if p.Note != "" {
				line += ": " + p.Note
			}
			if site.ShopURL != "" && p.Slug != "" {
				line += fmt.Sprintf(" (%s/products/%s)", strings.TrimRight(site.ShopURL, "/"), p.Slug)
			}
			b.WriteString(line + "\n")
		}
		b.WriteString("\n")
	}

	b.WriteString("## Notes\n\n")
	b.WriteString("- Prices are in Iranian rial (IRR).\n")
	b.WriteString("- Content is in Persian (fa-IR).\n")
	b.WriteString("- Magazine content is not a substitute for medical advice.\n")
	return []byte(b.String())
}
