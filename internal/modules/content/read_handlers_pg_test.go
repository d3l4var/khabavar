package content

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestPG_ContentReadHandlers covers the three read routes that had no test at all: the admin
// article detail the panel edits from, the topic-by-slug the magazine deep-links to, and the
// article→products list that makes the magazine point at the shop.
func TestPG_ContentReadHandlers(t *testing.T) {
	pool, svc, store := setupContent(t)
	ctx := context.Background()

	call := func(h http.Handler, pv map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/x", nil)
		for k, v := range pv {
			r.SetPathValue(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}

	// ── admin article detail ────────────────────────────────────────────────────
	id, err := svc.CreateArticle(ctx, Article{Title: "خواب عمیق", Slug: "read-handlers", Body: "متن"})
	if err != nil {
		t.Fatalf("CreateArticle: %v", err)
	}
	rec := call(http.HandlerFunc(AdminGetArticleHandler(svc)), map[string]string{"id": id})
	if rec.Code != http.StatusOK {
		t.Fatalf("admin detail = %d: %s", rec.Code, rec.Body.String())
	}
	var detail struct {
		Data    Article `json:"data"`
		Sources []any   `json:"sources"`
		Topics  []any   `json:"topics"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatalf("detail body: %v", err)
	}
	if detail.Data.ID != id || detail.Data.Slug != "read-handlers" {
		t.Fatalf("detail = %+v", detail.Data)
	}
	// The editor needs all three keys even when empty: a missing key reads as "not loaded".
	if detail.Sources == nil || detail.Topics == nil {
		t.Fatalf("sources/topics must be present (got %v/%v)", detail.Sources, detail.Topics)
	}

	rec = call(http.HandlerFunc(AdminGetArticleHandler(svc)),
		map[string]string{"id": "00000000-0000-0000-0000-000000000000"})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing article = %d, want 404", rec.Code)
	}
	var e struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &e)
	if e.Error != "article_not_found" {
		t.Fatalf("error = %q, want article_not_found", e.Error)
	}

	// ── topic by slug ───────────────────────────────────────────────────────────
	if _, err := svc.CreateTopic(ctx, Topic{Name: "علوم خواب", Slug: "read-topic"}); err != nil {
		t.Fatalf("CreateTopic: %v", err)
	}
	rec = call(http.HandlerFunc(TopicBySlugHandler(svc)), map[string]string{"slug": "read-topic"})
	if rec.Code != http.StatusOK {
		t.Fatalf("topic = %d: %s", rec.Code, rec.Body.String())
	}
	var topic struct {
		Data Topic `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &topic); err != nil {
		t.Fatalf("topic body: %v", err)
	}
	if topic.Data.Slug != "read-topic" || topic.Data.Name != "علوم خواب" {
		t.Fatalf("topic = %+v", topic.Data)
	}

	rec = call(http.HandlerFunc(TopicBySlugHandler(svc)), map[string]string{"slug": "no-such-topic"})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing topic = %d, want 404", rec.Code)
	}
	var topicErr struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &topicErr); err != nil {
		t.Fatalf("topic error body: %v", err)
	}
	if topicErr.Error.Code != "topic_not_found" {
		t.Fatalf("code = %q, want topic_not_found", topicErr.Error.Code)
	}

	// ── article → products ──────────────────────────────────────────────────────
	// A published article and a published product, related with a reason (MA-5), plus a DRAFT
	// product that must not leak: the magazine must never reveal an unpublished product.
	var articleID, liveProduct, draftProduct string
	if err := pool.QueryRow(ctx, `INSERT INTO articles (title, slug, body, language, status, published_at)
	        VALUES ('خواب و بالش','read-related','متن','fa-IR','PUBLISHED', now()) RETURNING id`).Scan(&articleID); err != nil {
		t.Fatalf("seed article: %v", err)
	}
	// A PUBLISHED product must satisfy chk_products_publish_gates (sleep_relevance, spec_source,
	// spec_last_reviewed_at) — the same gate the catalog enforces, so the seed has to honour it.
	if err := pool.QueryRow(ctx, `INSERT INTO products (title, slug, status, sleep_relevance,
	                                spec_source, spec_last_reviewed_at, published_at)
	        VALUES ('بالش طبی','rel-live','PUBLISHED','high','سازنده', now(), now())
	        RETURNING id`).Scan(&liveProduct); err != nil {
		t.Fatalf("seed product: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO products (title, slug, status)
	        VALUES ('بالش پیش‌نویس','rel-draft','DRAFT') RETURNING id`).Scan(&draftProduct); err != nil {
		t.Fatalf("seed draft product: %v", err)
	}
	for _, pid := range []string{liveProduct, draftProduct} {
		if _, err := pool.Exec(ctx, `INSERT INTO product_article_relations
		        (product_id, article_id, relation_type, relation_reason)
		        VALUES ($1,$2,'PRODUCT_GUIDE','راهنمای انتخاب')`, pid, articleID); err != nil {
			t.Fatalf("seed relation: %v", err)
		}
	}

	rec = call(ListArticleProductsHandler(svc), map[string]string{"slug": "read-related"})
	if rec.Code != http.StatusOK {
		t.Fatalf("article products = %d: %s", rec.Code, rec.Body.String())
	}
	var related struct {
		Data []RelatedProduct `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &related); err != nil {
		t.Fatalf("related body: %v", err)
	}
	if len(related.Data) != 1 {
		t.Fatalf("related = %d rows, want 1 (the draft product must be dropped): %+v", len(related.Data), related.Data)
	}
	if related.Data[0].ProductID != liveProduct {
		t.Fatalf("related product = %s, want the published one", related.Data[0].ProductID)
	}

	// A slug that is not published is a 404, not an empty list: the two mean different things.
	rec = call(ListArticleProductsHandler(svc), map[string]string{"slug": "no-such-article"})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing article products = %d, want 404", rec.Code)
	}

	// ── search fallback ─────────────────────────────────────────────────────────
	// With no search store wired, the service scans published articles in memory. It is the
	// path a test store takes, and it must not leak drafts either.
	plain := NewService(store)
	hits, total, err := plain.SearchArticles(ctx, "بالش", 1, 10)
	if err != nil {
		t.Fatalf("SearchArticles: %v", err)
	}
	if total < 1 || len(hits) == 0 {
		t.Fatalf("search for بالش = %d hits / total %d, want the published article", len(hits), total)
	}
	for _, h := range hits {
		if h.Article.Status != "PUBLISHED" {
			t.Fatalf("search returned a %s article: %s", h.Article.Status, h.Article.Slug)
		}
	}
	// An empty query is "everything published", not "nothing".
	all, allTotal, err := plain.SearchArticles(ctx, "", 1, 10)
	if err != nil {
		t.Fatalf("SearchArticles(empty): %v", err)
	}
	if allTotal < 1 || len(all) == 0 {
		t.Fatalf("empty query = %d hits / total %d", len(all), allTotal)
	}
}
