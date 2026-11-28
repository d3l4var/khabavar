package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/khabavar/khabavar/internal/modules/catalog"
	"github.com/khabavar/khabavar/internal/modules/seo"
)

// mountStorefrontPages serves the server-rendered product and article documents.
//
// The apps are single-page: the browser gets an empty root element and React fills it. A crawler
// does not run React, and a language model does not either. These two routes answer with a
// complete document — title, description, canonical, OpenGraph, JSON-LD and the text itself — for
// exactly the URLs a search result would point at. nginx sends /products/* and /magazine/articles/*
// here; the app keeps the same paths for humans who navigate inside it.
func mountStorefrontPages(api *apiMux, s services) {
	api.public("GET /products/{slug}", ProductPageHandler(s))
	api.public("GET /magazine/articles/{slug}", ArticlePageHandler(s))
}

func ProductPageHandler(s services) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		if slug == "" {
			http.NotFound(w, r)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		detail, err := s.catalog.GetStorefrontProduct(ctx, slug)
		if err != nil {
			// A draft, a paused product and a product that never existed all answer 404. The
			// difference is not the crawler's business and leaking it would reveal drafts.
			if errors.Is(err, catalog.ErrProductNotFound) {
				http.NotFound(w, r)
				return
			}
			http.Error(w, "product unavailable", http.StatusInternalServerError)
			return
		}

		page := seo.ProductPage{
			BaseURL:     publicBaseURL(r, s.cfg),
			Slug:        detail.Product.Slug,
			Title:       detail.Product.Title,
			Description: firstNonEmpty(detail.Product.ShortDescription, detail.Product.Description),
		}

		// The cheapest variant price is what the storefront shows as "from". A product with no
		// approved price still renders — it just carries no offer, which is honest.
		if s.pricing != nil {
			for _, v := range detail.Variants {
				sp, perr := s.pricing.StorefrontPrice(ctx, v.ID)
				if perr != nil || sp == nil {
					continue
				}
				if page.PriceIRR == 0 || sp.SellingPrice < page.PriceIRR {
					page.PriceIRR = sp.SellingPrice
					page.Currency = sp.Currency
				}
			}
		}
		if len(detail.Variants) > 0 {
			page.SKU = detail.Variants[0].SKU
		}

		body, rerr := seo.RenderProductPage(page)
		if rerr != nil {
			http.Error(w, "product unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=300")
		_, _ = w.Write(body)
	}
}

func ArticlePageHandler(s services) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		if slug == "" {
			http.NotFound(w, r)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		a, err := s.content.GetPublishedArticleBySlug(ctx, slug)
		if err != nil || a == nil {
			http.NotFound(w, r)
			return
		}

		page := seo.ArticlePage{
			BaseURL:   publicBaseURL(r, s.cfg),
			Slug:      a.Slug,
			Title:     a.Title,
			Summary:   a.Summary,
			Body:      a.Body,
			SourceURL: a.SourceURL,
		}
		if a.PublishedAt != nil {
			page.PublishedAt = *a.PublishedAt
		}

		body, rerr := seo.RenderArticlePage(page)
		if rerr != nil {
			http.Error(w, "article unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=300")
		_, _ = w.Write(body)
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
