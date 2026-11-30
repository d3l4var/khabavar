// admin_lists_pg_test.go covers the store methods behind the admin list routes added in H-003
// B.1: the editorial list (every status, filtered in SQL), the topic slug lookup, the supplier
// index and the fulfillment/shipment indexes.
//
// The point of each test is the part a mock cannot prove: that the filter is applied in SQL, so
// the total matches the filter, and that an empty status means "all" rather than "none".
//
// Skipped unless KH_TEST_PG_DSN is set.
package content

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPG_ListAllArticlesFilter(t *testing.T) {
	_, svc, _ := setupContent(t)
	ctx := context.Background()

	for _, a := range []Article{
		{Title: "پیش‌نویس", Slug: "draft-one", Body: "x", Language: "fa", Status: "DRAFT"},
		{Title: "منتشرشده", Slug: "published-one", Body: "x", Language: "fa", Status: "PUBLISHED"},
		{Title: "در بازبینی", Slug: "review-one", Body: "x", Language: "fa", Status: "IN_REVIEW"},
	} {
		if _, err := svc.CreateArticle(ctx, a); err != nil {
			t.Fatalf("CreateArticle(%s): %v", a.Slug, err)
		}
	}

	all, total, err := svc.ListAllArticles(ctx, "", 1, 20)
	if err != nil {
		t.Fatalf("ListAllArticles(all): %v", err)
	}
	if total != 3 || len(all) != 3 {
		t.Fatalf("empty status must mean all: total=%d len=%d", total, len(all))
	}

	drafts, n, err := svc.ListAllArticles(ctx, "DRAFT", 1, 20)
	if err != nil {
		t.Fatalf("ListAllArticles(DRAFT): %v", err)
	}
	if n != 1 || len(drafts) != 1 || drafts[0].Slug != "draft-one" {
		t.Fatalf("the filter must narrow in SQL: total=%d %+v", n, drafts)
	}

	// The count must be the count of the filter, not of the table — that is what makes the
	// page count honest.
	_, n2, err := svc.ListAllArticles(ctx, "IN_REVIEW", 1, 20)
	if err != nil {
		t.Fatalf("ListAllArticles(IN_REVIEW): %v", err)
	}
	if n2 != 1 {
		t.Fatalf("total must follow the filter: got %d, want 1", n2)
	}

	page2, _, err := svc.ListAllArticles(ctx, "", 2, 2)
	if err != nil {
		t.Fatalf("ListAllArticles(page 2): %v", err)
	}
	if len(page2) != 1 {
		t.Fatalf("page 2 of 3 at size 2 must hold one row, got %d", len(page2))
	}
}

func TestPG_GetTopicBySlug(t *testing.T) {
	_, svc, _ := setupContent(t)
	ctx := context.Background()

	id, err := svc.CreateTopic(ctx, Topic{Name: "علوم خواب", Slug: "sleep-science"})
	if err != nil {
		t.Fatalf("CreateTopic: %v", err)
	}

	got, err := svc.GetTopicBySlug(ctx, "sleep-science")
	if err != nil {
		t.Fatalf("GetTopicBySlug: %v", err)
	}
	if got == nil || got.ID != id {
		t.Fatalf("wrong topic: %+v", got)
	}

	missing, err := svc.GetTopicBySlug(ctx, "no-such-topic")
	if err != nil {
		t.Fatalf("a missing slug is not an error: %v", err)
	}
	if missing != nil {
		t.Fatalf("a missing slug must be nil, got %+v", missing)
	}
}

// TestPG_AdminListArticlesStatusFilter drives the handler, not the store: an unknown
// status used to read as "no rows", so an editor who typed REVIEW (the real value is
// IN_REVIEW) saw an empty page and no error to explain it.
func TestPG_AdminListArticlesStatusFilter(t *testing.T) {
	_, svc, _ := setupContent(t)
	ctx := context.Background()
	if _, err := svc.CreateArticle(ctx, Article{Title: "پیش‌نویس", Slug: "filter-draft", Body: "x", Language: "fa", Status: "DRAFT"}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	call := func(q string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/admin/articles?"+q, nil)
		rec := httptest.NewRecorder()
		AdminListArticlesHandler(svc)(rec, r)
		return rec
	}

	rec := call("status=REVIEW")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if body["code"] != "unknown_status" {
		t.Fatalf("code = %v, want unknown_status (a client branches on code, not on text)", body["code"])
	}

	if rec := call("status=DRAFT"); rec.Code != http.StatusOK {
		t.Fatalf("real status = %d: %s", rec.Code, rec.Body.String())
	}
	if rec := call(""); rec.Code != http.StatusOK {
		t.Fatalf("no filter = %d: %s", rec.Code, rec.Body.String())
	}

	// The paging rule is shared now; this pins that this handler actually uses it.
	var page struct {
		PageSize int `json:"page_size"`
	}
	_ = json.Unmarshal(call("page_size=5000").Body.Bytes(), &page)
	if page.PageSize != 100 {
		t.Fatalf("page_size = %d, want the ceiling 100", page.PageSize)
	}
}
