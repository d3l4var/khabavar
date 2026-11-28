package seo

import (
	"strings"
	"testing"
	"time"
)

func TestRenderProductPage_CarriesStructuredData(t *testing.T) {
	out, err := RenderProductPage(ProductPage{
		BaseURL:     "https://shop.khabavar.ir/",
		Slug:        "balish-tebbi",
		Title:       "بالش طبی",
		Description: "بالش طبی با هستهٔ حافظه‌دار",
		PriceIRR:    1850000,
		SKU:         "SKU-BALISH-1",
		Brand:       "خواب‌آور",
	})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)

	for _, want := range []string{
		`<title>بالش طبی — خواب‌آور</title>`,
		`<link rel="canonical" href="https://shop.khabavar.ir/products/balish-tebbi">`,
		`<meta property="og:type" content="product">`,
		`"@type":"Product"`,
		`"price":"1850000"`,
		`"priceCurrency":"IRR"`,
		`"availability":"https://schema.org/InStock"`,
		`<h1>بالش طبی</h1>`,
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("product page is missing %q\n---\n%s", want, s)
		}
	}
	// A trailing slash on the base URL must not produce a double slash.
	if strings.Contains(s, "ir//products") {
		t.Fatal("double slash in canonical URL")
	}
}

func TestRenderArticlePage_IncludesBodyText(t *testing.T) {
	out, err := RenderArticlePage(ArticlePage{
		BaseURL:     "https://khabavar.ir",
		Slug:        "deep-sleep",
		Title:       "معماری خواب عمیق",
		Summary:     "چرا خواب عمیق مهم است",
		Body:        "پاراگراف اول.\n\nپاراگراف دوم.",
		PublishedAt: time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)

	for _, want := range []string{
		`"@type":"Article"`,
		`"datePublished":"2026-11-20T09:00:00Z"`,
		`"inLanguage":"fa-IR"`,
		`<p>پاراگراف اول.</p>`,
		`<p>پاراگراف دوم.</p>`,
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("article page is missing %q\n---\n%s", want, s)
		}
	}
}

// TestRenderPages_EscapeHostileText: the title and body come from the database, which means they
// come from a staff member, which means they are untrusted. A product named "<script>alert(1)</script>"
// must not become executable markup.
func TestRenderPages_EscapeHostileText(t *testing.T) {
	out, err := RenderProductPage(ProductPage{
		BaseURL:     "https://shop.example",
		Slug:        "x",
		Title:       `<script>alert(1)</script>`,
		Description: `" onmouseover="alert(2)`,
	})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if strings.Contains(s, "<script>alert(1)</script>") {
		t.Fatal("title was emitted as markup")
	}
	if !strings.Contains(s, "&lt;script&gt;") {
		t.Fatal("title was not escaped at all")
	}
	if strings.Contains(s, `onmouseover="alert(2)"`) {
		t.Fatal("description broke out of the attribute")
	}

	out2, err := RenderArticlePage(ArticlePage{
		BaseURL: "https://khabavar.ir",
		Slug:    "y",
		Title:   "ok",
		Body:    "<img src=x onerror=alert(3)>",
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out2), "<img src=x") {
		t.Fatal("body was emitted as markup")
	}
}

func TestMoney(t *testing.T) {
	cases := map[int64]string{0: "0", 950: "950", 1850000: "1,850,000", 12500000: "12,500,000", -1500: "-1,500"}
	for in, want := range cases {
		if got := money(in); got != want {
			t.Fatalf("money(%d)=%q want %q", in, got, want)
		}
	}
}
