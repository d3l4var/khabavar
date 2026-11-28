package main

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/khabavar/khabavar/internal/modules/catalog"
	"github.com/khabavar/khabavar/internal/modules/seo"
	"github.com/khabavar/khabavar/internal/platform/config"
)

// mountSEORoutes registers the three files that make the storefront discoverable. They live in the
// composition root because they read from two modules — catalog and content — and a module that
// reads another module's tables is exactly what SAD §۴.۲ forbids.
func mountSEORoutes(api *apiMux, s services) {
	api.public("GET /sitemap.xml", sitemapHandler(s))
	api.public("GET /robots.txt", robotsHandler(s))
	api.public("GET /llms.txt", llmsHandler(s))
}

// publicBaseURL derives the absolute origin from the request. Behind nginx the Host header is the
// public one, and X-Forwarded-Proto says whether the client used https; without it a sitemap
// served over TLS would advertise http:// URLs and Search Console would reject them.
func publicBaseURL(r *http.Request, cfg config.Config) string {
	if cfg.PublicBaseURL != "" {
		return strings.TrimRight(cfg.PublicBaseURL, "/")
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if p := r.Header.Get("X-Forwarded-Proto"); p == "https" || p == "http" {
		scheme = p
	}
	host := r.Host
	if host == "" {
		host = "localhost"
	}
	return scheme + "://" + host
}

// sitemapLimit caps how many rows one sitemap request reads. The protocol allows 50 000 URLs per
// file; a shop that outgrows this needs a sitemap index, which is a deliberate next step rather
// than something to discover when the query starts timing out.
const sitemapLimit = 5000

func sitemapHandler(s services) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		base := publicBaseURL(r, s.cfg)
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		urls := []seo.URL{{Loc: base + "/"}}

		if s.catalog != nil {
			hits, _, err := s.catalog.SearchProducts(ctx, catalog.SearchFilter{
				Status: "PUBLISHED", Page: 1, PageSize: sitemapLimit,
			})
			if err == nil {
				for _, h := range hits {
					if h.Product.Slug == "" {
						continue
					}
					u := seo.URL{Loc: base + "/products/" + h.Product.Slug}
					if h.Product.PublishedAt != nil {
						u.LastMod = *h.Product.PublishedAt
					}
					urls = append(urls, u)
				}
			}
		}

		if s.content != nil {
			articles, _, err := s.content.ListPublishedArticles(ctx, 1, sitemapLimit)
			if err == nil {
				for _, a := range articles {
					if a.Slug == "" {
						continue
					}
					urls = append(urls, seo.URL{Loc: base + "/magazine/articles/" + a.Slug, LastMod: a.UpdatedAt})
				}
			}
		}

		body, err := seo.RenderSitemap(urls)
		if err != nil {
			http.Error(w, "sitemap unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		_, _ = w.Write(body)
	}
}

func robotsHandler(s services) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		_, _ = w.Write(seo.RenderRobots(publicBaseURL(r, s.cfg)))
	}
}

func llmsHandler(s services) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		base := publicBaseURL(r, s.cfg)
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		var products []seo.ProductSummary
		if s.catalog != nil {
			hits, _, err := s.catalog.SearchProducts(ctx, catalog.SearchFilter{
				Status: "PUBLISHED", Page: 1, PageSize: 200,
			})
			if err == nil {
				for _, h := range hits {
					note := h.Product.ShortDescription
					if note == "" {
						note = h.Product.Description
					}
					products = append(products, seo.ProductSummary{
						Title: h.Product.Title,
						Slug:  h.Product.Slug,
						Note:  firstSentence(note, 140),
					})
				}
			}
		}

		body := seo.RenderLLMsTxt(seo.SiteInfo{
			Name:        "خواب‌آور",
			Description: "فروشگاه تخصصی کالای خواب و مجلهٔ علوم خواب در ایران",
			BaseURL:     base,
			ShopURL:     base,
			MagazineURL: base,
		}, products)

		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		_, _ = w.Write(body)
	}
}

// firstSentence trims a description to one readable line. A language model reading llms.txt does
// not need the marketing paragraph, and a 2 KB description per product makes the file useless.
func firstSentence(s string, max int) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if i := strings.IndexAny(s, ".!؟\n"); i > 0 {
		s = s[:i+1]
	}
	if len(s) > max {
		s = strings.TrimSpace(s[:max]) + "…"
	}
	return s
}
