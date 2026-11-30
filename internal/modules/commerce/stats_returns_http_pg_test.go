package commerce

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestPG_OrderStatsAdapter covers the commerce half of the dashboard. Every function on this
// path was at 0%: the panel's numbers were assembled by code no test had ever run, and the two
// rules that matter — revenue counts paid_total, and the series has a point for every day in the
// window — were unproven.
func TestPG_OrderStatsAdapter(t *testing.T) {
	pool, svc, store := setupCommerce(t)
	ctx := context.Background()

	// Two paid orders through the real path, plus three rows for the statuses the dashboard
	// counts but the order flow cannot reach without a carrier or a cancellation.
	seedPaidOrder(t, ctx, pool, 100000)
	seedOrder := func(number, status string, paid int64) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO orders (order_number, guest_phone, status, subtotal,
		                                       grand_total, paid_total, shipping_address_snapshot)
		          VALUES ($1,'09120000009',$2,$3,$3,$3,'{"city":"Tehran"}'::jsonb)`, number, status, paid); err != nil {
			t.Fatalf("seed %s: %v", status, err)
		}
	}
	seedOrder("KHA-ORD-2026-000100", "PAID", 50000)
	seedOrder("KHA-ORD-2026-000101", "SHIPPED", 25000)
	seedOrder("KHA-ORD-2026-000102", "PENDING_PAYMENT", 0)
	seedOrder("KHA-ORD-2026-000103", "CANCELLED", 7000)

	// A service without the reader answers zeros rather than failing to build: the panel opens
	// with empty numbers instead of a 500.
	empty, err := NewService(store, nil).OrderStats(ctx, 7)
	if err != nil {
		t.Fatalf("unwired stats: %v", err)
	}
	if empty.Open != 0 || empty.ByStatus == nil || empty.Last7Days == nil {
		t.Fatalf("unwired stats = %+v, want zeros with non-nil map and slice", empty)
	}

	svc.SetStatsStore(store)
	got, err := svc.OrderStats(ctx, 7)
	if err != nil {
		t.Fatalf("OrderStats: %v", err)
	}

	if got.ByStatus["PAID"] != 2 || got.ByStatus["SHIPPED"] != 1 ||
		got.ByStatus["PENDING_PAYMENT"] != 1 || got.ByStatus["CANCELLED"] != 1 {
		t.Fatalf("by_status = %v", got.ByStatus)
	}
	// Open is the statuses that still need someone: PENDING_PAYMENT, PAID, IN_FULFILLMENT,
	// PARTIALLY_SHIPPED, SHIPPED. CANCELLED is not one of them.
	if got.Open != 4 {
		t.Fatalf("open = %d, want 4 (2 PAID + SHIPPED + PENDING_PAYMENT)", got.Open)
	}

	// A gap in a chart reads as "no data" when the truth is "no sales", so the window is dense.
	if len(got.Last7Days) != 7 {
		t.Fatalf("series = %d points, want 7", len(got.Last7Days))
	}
	last := got.Last7Days[len(got.Last7Days)-1]
	if last.Revenue != 175000 {
		t.Fatalf("today revenue = %d, want 175000 (100000+50000+25000; CANCELLED excluded)", last.Revenue)
	}
	if last.Orders != 4 {
		t.Fatalf("today orders = %d, want 4", last.Orders)
	}
	if got.SalesToday != last.Revenue {
		t.Fatalf("sales_today = %d, last point = %d — they must agree", got.SalesToday, last.Revenue)
	}

	// A non-positive window falls back to the documented seven days rather than asking Postgres
	// for a series of zero days.
	seven, err := svc.OrderStats(ctx, 0)
	if err != nil {
		t.Fatalf("OrderStats(0): %v", err)
	}
	if len(seven.Last7Days) != 7 {
		t.Fatalf("days=0 gave %d points, want 7", len(seven.Last7Days))
	}
}

// TestPG_ReturnHandlers covers the two return routes the panel calls. The service underneath was
// already tested; the handlers were not, which is how a route can be "done" and still unproven.
func TestPG_ReturnHandlers(t *testing.T) {
	pool, _, _ := setupCommerce(t)
	ctx := context.Background()
	store := NewDBStore(pool)
	svc := NewService(store, nil)
	svc.SetRefundStore(store)
	svc.SetNow(time.Now)

	orderID, _ := seedPaidOrder(t, ctx, pool, 100000)
	customerID := seedCustomerRow(t, ctx, pool)
	if _, err := pool.Exec(ctx, `UPDATE orders SET status = 'DELIVERED', customer_id = $2 WHERE id = $1`,
		orderID, customerID); err != nil {
		t.Fatalf("deliver: %v", err)
	}
	claim, err := svc.CreateReturnRequest(ctx, orderID, customerID, 1, "خرابی")
	if err != nil {
		t.Fatalf("claim: %v", err)
	}

	call := func(h http.HandlerFunc, method, target, body string) *httptest.ResponseRecorder {
		var r *http.Request
		if body == "" {
			r = httptest.NewRequest(method, target, nil)
		} else {
			r = httptest.NewRequest(method, target, strings.NewReader(body))
		}
		r.SetPathValue("id", claim.ID)
		rec := httptest.NewRecorder()
		h(rec, r)
		return rec
	}

	// The queue the panel reads: items plus the paging envelope.
	rec := call(ListReturnsHandler(svc), http.MethodGet, "/api/v1/admin/return-requests", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d: %s", rec.Code, rec.Body.String())
	}
	var list struct {
		Items []ReturnRequest `json:"items"`
		Page  struct {
			Page     int `json:"page"`
			PageSize int `json:"page_size"`
			Total    int `json:"total"`
		} `json:"page"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("list body: %v", err)
	}
	if len(list.Items) != 1 || list.Items[0].ID != claim.ID {
		t.Fatalf("items = %+v", list.Items)
	}
	if list.Page.Total != 1 || list.Page.PageSize != 20 || list.Page.Page != 1 {
		t.Fatalf("page envelope = %+v", list.Page)
	}

	// An unknown status is a client mistake, not an empty page.
	rec = call(ListReturnsHandler(svc), http.MethodGet, "/api/v1/admin/return-requests?status=NOPE", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown status = %d, want 400", rec.Code)
	}
	var e struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil {
		t.Fatalf("error body: %v", err)
	}
	if e.Code != "invalid_status" {
		t.Fatalf("code = %q, want invalid_status", e.Code)
	}

	// A real status narrows and still answers.
	rec = call(ListReturnsHandler(svc), http.MethodGet, "/api/v1/admin/return-requests?status=REQUESTED", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status filter = %d: %s", rec.Code, rec.Body.String())
	}
	rec = call(ListReturnsHandler(svc), http.MethodGet, "/api/v1/admin/return-requests?status=REFUNDED", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("empty filter = %d, want 200 with no items", rec.Code)
	}

	// A broken body is a 400, not a 500.
	rec = call(RefundReturnHandler(svc), http.MethodPost, "/x", "{")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("broken body = %d, want 400", rec.Code)
	}

	// The refund itself, through the handler, after the goods came back.
	if _, err := svc.DecideReturn(ctx, claim.ID, true, "ok"); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if _, err := svc.ReceiveReturn(ctx, claim.ID, "رسید"); err != nil {
		t.Fatalf("receive: %v", err)
	}
	rec = call(RefundReturnHandler(svc), http.MethodPost, "/x", `{"amount":40000,"note":"بازپرداخت مرجوعی"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("refund = %d: %s", rec.Code, rec.Body.String())
	}
	var out ReturnRequest
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("refund body: %v", err)
	}
	if out.Status != ReturnRefunded {
		t.Fatalf("status = %s, want REFUNDED", out.Status)
	}
}
