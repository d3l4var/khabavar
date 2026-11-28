package seo

import (
	"strings"
	"testing"
	"time"
)

func TestRenderSitemap_SortedAndWellFormed(t *testing.T) {
	ts := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	out, err := RenderSitemap([]URL{
		{Loc: "https://shop.khabavar.ir/products/z", LastMod: ts},
		{Loc: "https://shop.khabavar.ir/products/a"},
		{Loc: ""}, // dropped
	})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !strings.HasPrefix(s, "<?xml") {
		t.Fatal("missing xml header")
	}
	if !strings.Contains(s, `xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"`) {
		t.Fatal("missing namespace")
	}
	if strings.Count(s, "<url>") != 2 {
		t.Fatalf("want 2 urls, got %d", strings.Count(s, "<url>"))
	}
	// Sorted, so /a comes before /z.
	if strings.Index(s, "/products/a") > strings.Index(s, "/products/z") {
		t.Fatal("entries are not sorted by location")
	}
	if !strings.Contains(s, "<lastmod>2026-11-20T10:00:00Z</lastmod>") {
		t.Fatal("lastmod missing or misformatted")
	}
}

func TestRenderRobots_KeepsCrawlersOutOfAdmin(t *testing.T) {
	s := string(RenderRobots("https://khabavar.ir"))
	for _, want := range []string{"Disallow: /admin", "Disallow: /api/v1/admin/", "Sitemap: https://khabavar.ir/sitemap.xml"} {
		if !strings.Contains(s, want) {
			t.Fatalf("robots.txt is missing %q", want)
		}
	}
}

func TestRenderLLMsTxt_ListsProductsAndFeeds(t *testing.T) {
	s := string(RenderLLMsTxt(
		SiteInfo{Name: "خواب‌آور", Description: "کالای خواب", BaseURL: "https://khabavar.ir", ShopURL: "https://shop.khabavar.ir"},
		[]ProductSummary{{Title: "بالش طبی", Slug: "balish", Note: "برای گردن‌درد"}},
	))
	for _, want := range []string{"# خواب‌آور", "بالش طبی", "/products/balish", "/api/v1/catalog/products", "IRR"} {
		if !strings.Contains(s, want) {
			t.Fatalf("llms.txt is missing %q", want)
		}
	}
}
