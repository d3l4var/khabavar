// admin_lists_pg_test.go covers ListSuppliers, the store method behind GET /admin/suppliers.
//
// What a mock cannot prove: that the status filter runs in SQL, so the total matches the filter,
// and that an empty status means "all" rather than "none".
//
// Skipped unless KH_TEST_PG_DSN is set.
package suppliers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPG_ListSuppliersFilter(t *testing.T) {
	_, svc, _ := setupSuppliers(t)
	ctx := context.Background()

	// CreateSupplier lands in ACTIVE; the lifecycle moves it on. Two suppliers, one moved to
	// PROBATION, so the filter has something to separate.
	activeID, err := svc.CreateSupplier(ctx, Supplier{Name: "فعال", SupplierType: "MANUFACTURER"})
	if err != nil {
		t.Fatalf("CreateSupplier(فعال): %v", err)
	}
	probationID, err := svc.CreateSupplier(ctx, Supplier{Name: "آزمایشی", SupplierType: "IMPORTER"})
	if err != nil {
		t.Fatalf("CreateSupplier(آزمایشی): %v", err)
	}
	if err := svc.UpdateSupplierStatus(ctx, probationID, "PROBATION"); err != nil {
		t.Fatalf("UpdateSupplierStatus(PROBATION): %v", err)
	}
	_ = activeID

	all, total, err := svc.ListSuppliers(ctx, "", 1, 20)
	if err != nil {
		t.Fatalf("ListSuppliers(all): %v", err)
	}
	if total != 2 || len(all) != 2 {
		t.Fatalf("empty status must mean all: total=%d len=%d", total, len(all))
	}

	active, n, err := svc.ListSuppliers(ctx, "ACTIVE", 1, 20)
	if err != nil {
		t.Fatalf("ListSuppliers(ACTIVE): %v", err)
	}
	if n != 1 || len(active) != 1 || active[0].Name != "فعال" {
		t.Fatalf("the filter must narrow in SQL: total=%d %+v", n, active)
	}

	probation, pn, err := svc.ListSuppliers(ctx, "PROBATION", 1, 20)
	if err != nil {
		t.Fatalf("ListSuppliers(PROBATION): %v", err)
	}
	if pn != 1 || len(probation) != 1 || probation[0].Name != "آزمایشی" {
		t.Fatalf("the other side of the filter: total=%d %+v", pn, probation)
	}

	// Two rows at size 1: page 2 must hold the second and only the second.
	page2, _, err := svc.ListSuppliers(ctx, "", 2, 1)
	if err != nil {
		t.Fatalf("ListSuppliers(page 2): %v", err)
	}
	if len(page2) != 1 {
		t.Fatalf("page 2 of 2 at size 1 must hold one row, got %d", len(page2))
	}
}

// TestPG_ListSuppliersHandlerRejectsUnknownStatus: the filter is a closed set, and a
// value outside it is a client mistake. Before this, ?status=ACTVE answered 200 with an
// empty page, which reads as "no suppliers" rather than "you typed it wrong".
func TestPG_ListSuppliersHandlerRejectsUnknownStatus(t *testing.T) {
	_, svc, _ := setupSuppliers(t)
	ctx := context.Background()
	if _, err := svc.CreateSupplier(ctx, Supplier{Name: "فعال", SupplierType: "MANUFACTURER"}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	call := func(q string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/admin/suppliers?"+q, nil)
		rec := httptest.NewRecorder()
		ListSuppliersHandler(svc)(rec, r)
		return rec
	}

	rec := call("status=ACTVE")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body["code"] != "unknown_status" {
		t.Fatalf("code = %v, want unknown_status", body["code"])
	}
	if rec := call("status=ACTIVE"); rec.Code != http.StatusOK {
		t.Fatalf("real status = %d: %s", rec.Code, rec.Body.String())
	}

	var page struct {
		PageSize int `json:"page_size"`
	}
	_ = json.Unmarshal(call("page_size=5000").Body.Bytes(), &page)
	if page.PageSize != 100 {
		t.Fatalf("page_size = %d, want the ceiling 100", page.PageSize)
	}
}
