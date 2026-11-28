package seo

import (
	"bytes"
	"encoding/json"
	"html/template"
	"time"
)

// ProductPage is what a search engine and a language model need from a product URL.
type ProductPage struct {
	BaseURL      string
	Slug         string
	Title        string
	Description  string
	ImageURL     string
	PriceIRR     int64
	Currency     string
	Availability string // schema.org value: InStock, OutOfStock, PreOrder
	Brand        string
	SKU          string
}

// ArticlePage is the same for a magazine article.
type ArticlePage struct {
	BaseURL     string
	Slug        string
	Title       string
	Summary     string
	Body        string
	PublishedAt time.Time
	SourceURL   string
}

// productLD is the JSON-LD payload. Field order follows the schema.org examples so a reader can
// compare it with the documentation without translating names.
type productLD struct {
	Context     string   `json:"@context"`
	Type        string   `json:"@type"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Image       string   `json:"image,omitempty"`
	SKU         string   `json:"sku,omitempty"`
	Brand       *brandLD `json:"brand,omitempty"`
	Offers      *offerLD `json:"offers,omitempty"`
}

type brandLD struct {
	Type string `json:"@type"`
	Name string `json:"name"`
}

type offerLD struct {
	Type          string `json:"@type"`
	Price         string `json:"price"`
	PriceCurrency string `json:"priceCurrency"`
	Availability  string `json:"availability"`
	URL           string `json:"url"`
}

type articleLD struct {
	Context          string `json:"@context"`
	Type             string `json:"@type"`
	Headline         string `json:"headline"`
	Description      string `json:"description,omitempty"`
	DatePublished    string `json:"datePublished,omitempty"`
	MainEntityOfPage string `json:"mainEntityOfPage"`
	InLanguage       string `json:"inLanguage"`
	IsBasedOn        string `json:"isBasedOn,omitempty"`
}

// pageTemplate is shared by both page kinds. Everything user-visible is escaped by html/template;
// the JSON-LD block is inserted as template.JS only after json.Marshal, which cannot emit a raw
// "<" that would close the script tag.
var pageTemplate = template.Must(template.New("page").Funcs(template.FuncMap{
	"jsonld": func(v any) template.JS {
		b, err := json.Marshal(v)
		if err != nil {
			return template.JS("{}")
		}
		return template.JS(b)
	},
	"money": func(v int64) string {
		// Group with thousands separators without pulling in a formatting dependency.
		s := ""
		neg := v < 0
		if neg {
			v = -v
		}
		for i := 0; v > 0; i++ {
			if i > 0 && i%3 == 0 {
				s = "," + s
			}
			s = string(rune('0'+v%10)) + s
			v /= 10
		}
		if s == "" {
			s = "0"
		}
		if neg {
			s = "-" + s
		}
		return s
	},
}).Parse(`<!DOCTYPE html>
<html lang="fa" dir="rtl">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}} — خواب‌آور</title>
<meta name="description" content="{{.Description}}">
<link rel="canonical" href="{{.Canonical}}">
<meta property="og:type" content="{{.OGType}}">
<meta property="og:title" content="{{.Title}}">
<meta property="og:description" content="{{.Description}}">
<meta property="og:url" content="{{.Canonical}}">
{{if .ImageURL}}<meta property="og:image" content="{{.ImageURL}}">{{end}}
<meta name="twitter:card" content="{{.TwitterCard}}">
<meta name="twitter:title" content="{{.Title}}">
<meta name="twitter:description" content="{{.Description}}">
<script type="application/ld+json">{{jsonld .JSONLD}}</script>
<style>
body{font-family:system-ui,Tahoma,sans-serif;max-width:46rem;margin:2rem auto;padding:0 1rem;line-height:1.9;color:#1a1a1a}
h1{font-size:1.6rem;margin-bottom:.5rem}
.price{font-size:1.3rem;font-weight:700;margin:1rem 0}
.meta{color:#666;font-size:.9rem}
a{color:#0b5fff}
</style>
</head>
<body>
<main>
<h1>{{.Title}}</h1>
{{if .Price}}<p class="price">{{.Price}}</p>{{end}}
<p>{{.Description}}</p>
{{.Body}}
{{if .SourceURL}}<p class="meta">منبع: <a href="{{.SourceURL}}" rel="nofollow noopener">{{.SourceURL}}</a></p>{{end}}
<p class="meta">{{.Footer}}</p>
</main>
</body>
</html>
`))

// renderedPage is the flat shape the template consumes.
type renderedPage struct {
	Title       string
	Description string
	Canonical   string
	OGType      string
	TwitterCard string
	ImageURL    string
	Price       string
	Body        template.HTML
	SourceURL   string
	Footer      string
	JSONLD      any
}

// RenderProductPage produces a complete HTML document for one product.
//
// This exists because the storefront is client-rendered: without a server-rendered document a
// crawler sees an empty root element and a language model has nothing to read. The page is
// deliberately plain — it carries the facts and the structured data, and the app takes over when
// a human follows the link.
func RenderProductPage(p ProductPage) ([]byte, error) {
	canonical := trimSlash(p.BaseURL) + "/products/" + p.Slug

	availability := p.Availability
	if availability == "" {
		availability = "InStock"
	}
	currency := p.Currency
	if currency == "" {
		currency = "IRR"
	}

	ld := productLD{
		Context:     "https://schema.org",
		Type:        "Product",
		Name:        p.Title,
		Description: p.Description,
		Image:       p.ImageURL,
		SKU:         p.SKU,
	}
	if p.Brand != "" {
		ld.Brand = &brandLD{Type: "Brand", Name: p.Brand}
	}
	if p.PriceIRR > 0 {
		ld.Offers = &offerLD{
			Type:          "Offer",
			Price:         itoa(p.PriceIRR),
			PriceCurrency: currency,
			Availability:  "https://schema.org/" + availability,
			URL:           canonical,
		}
	}

	price := ""
	if p.PriceIRR > 0 {
		price = money(p.PriceIRR) + " " + currency
	}

	var buf bytes.Buffer
	err := pageTemplate.Execute(&buf, renderedPage{
		Title:       p.Title,
		Description: p.Description,
		Canonical:   canonical,
		OGType:      "product",
		TwitterCard: "summary_large_image",
		ImageURL:    p.ImageURL,
		Price:       price,
		Footer:      "خواب‌آور — اکوسیستم تجارت و محتوای تخصصی خواب",
		JSONLD:      ld,
	})
	return buf.Bytes(), err
}

// RenderArticlePage produces a complete HTML document for one article, including the full body so
// a crawler reads the text rather than a loading spinner.
func RenderArticlePage(a ArticlePage) ([]byte, error) {
	canonical := trimSlash(a.BaseURL) + "/magazine/articles/" + a.Slug

	ld := articleLD{
		Context:          "https://schema.org",
		Type:             "Article",
		Headline:         a.Title,
		Description:      a.Summary,
		MainEntityOfPage: canonical,
		InLanguage:       "fa-IR",
		IsBasedOn:        a.SourceURL,
	}
	if !a.PublishedAt.IsZero() {
		ld.DatePublished = a.PublishedAt.UTC().Format(time.RFC3339)
	}

	var buf bytes.Buffer
	err := pageTemplate.Execute(&buf, renderedPage{
		Title:       a.Title,
		Description: a.Summary,
		Canonical:   canonical,
		OGType:      "article",
		TwitterCard: "summary_large_image",
		Body:        paragraphs(a.Body),
		SourceURL:   a.SourceURL,
		Footer:      "محتوای مجله جایگزین توصیهٔ پزشکی نیست.",
		JSONLD:      ld,
	})
	return buf.Bytes(), err
}

// paragraphs turns a plain-text body into escaped <p> elements. The body is stored as text, not
// HTML, so this is the only place that decides how it becomes markup — and it never trusts it.
func paragraphs(body string) template.HTML {
	if body == "" {
		return ""
	}
	var b bytes.Buffer
	start := 0
	for i := 0; i <= len(body); i++ {
		if i == len(body) || (i+1 < len(body) && body[i] == '\n' && body[i+1] == '\n') {
			chunk := body[start:i]
			if trimmed := trimSpace(chunk); trimmed != "" {
				b.WriteString("<p>")
				b.WriteString(template.HTMLEscapeString(trimmed))
				b.WriteString("</p>\n")
			}
			start = i + 2
			i++
		}
	}
	return template.HTML(b.String())
}

func trimSlash(s string) string {
	for len(s) > 0 && s[len(s)-1] == '/' {
		s = s[:len(s)-1]
	}
	return s
}

func trimSpace(s string) string {
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\n' || s[0] == '\r' || s[0] == '\t') {
		s = s[1:]
	}
	for len(s) > 0 {
		c := s[len(s)-1]
		if c == ' ' || c == '\n' || c == '\r' || c == '\t' {
			s = s[:len(s)-1]
			continue
		}
		break
	}
	return s
}

func itoa(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var b []byte
	for v > 0 {
		b = append([]byte{byte('0' + v%10)}, b...)
		v /= 10
	}
	if neg {
		return "-" + string(b)
	}
	return string(b)
}

func money(v int64) string {
	s := itoa(v)
	neg := ""
	if len(s) > 0 && s[0] == '-' {
		neg, s = "-", s[1:]
	}
	out := ""
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			out += ","
		}
		out += string(c)
	}
	return neg + out
}
