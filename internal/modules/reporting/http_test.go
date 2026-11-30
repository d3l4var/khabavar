package reporting

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestDashboardHandler: the handler is the only thing the panel calls, so its two outcomes
// matter more than the service's internals — a 200 carrying the envelope, and a 500 carrying a
// machine code when a reader fails. Before this test the module's HTTP layer had no coverage at
// all, which is how a route can be "done" and still be unproven.
func TestDashboardHandler(t *testing.T) {
	svc := NewService(
		fakeOrders{st: OrderStats{Open: 2, SalesToday: 500_000, ByStatus: map[string]int{"PAID": 2}}},
		fakeStock{st: StockStats{LowStock: 1, Tracked: 4}},
		5,
	)
	svc.SetNow(func() time.Time { return time.Date(2026, 11, 30, 8, 0, 0, 0, time.UTC) })

	rec := httptest.NewRecorder()
	DashboardHandler(svc)(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/reports/dashboard", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Data Dashboard `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if body.Data.Orders.Open != 2 || body.Data.Inventory.Tracked != 4 {
		t.Fatalf("data = %+v, want both halves", body.Data)
	}
	if body.Data.Currency != "IRR" {
		t.Fatalf("currency = %q, want IRR", body.Data.Currency)
	}
	if body.Data.GeneratedAt.IsZero() {
		t.Fatal("generated_at is zero — the panel shows it as the freshness stamp")
	}
}

// TestDashboardHandlerFailure: a failing reader must surface as a 500 with a code the panel can
// branch on, not as a 200 with zeros that reads like a quiet shop.
func TestDashboardHandlerFailure(t *testing.T) {
	svc := NewService(fakeOrders{err: errors.New("db down")}, nil, 5)
	rec := httptest.NewRecorder()
	DashboardHandler(svc)(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/reports/dashboard", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if body["code"] != "dashboard_failed" {
		t.Fatalf("code = %v — the panel branches on the code, not the text", body["code"])
	}
}
