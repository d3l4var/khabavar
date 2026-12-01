package commerce

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestPG_SmallBranches covers four one-branch paths that each hide a real decision: merging a cart
// into itself, starting a payment with no attempt store wired, resolving a refunds request by
// order number, and listing refunds for an order that has none.
func TestPG_SmallBranches(t *testing.T) {
	pool, _, _ := setupCommerce(t)
	ctx := context.Background()
	store := NewDBStore(pool)

	// Merging a cart into itself is a no-op, not a doubled quantity.
	if err := store.MergeCarts(ctx, "same", "same"); err != nil {
		t.Fatalf("MergeCarts(self) = %v, want nil", err)
	}

	// A payment with no attempt store still creates the intent: the attempt row is optional
	// wiring, and a deployment without it must not fail to start a payment.
	svc := NewService(store, nil)
	svc.SetRefundStore(store) // the refunds list reads through it; without it the route is a 500
	svc.SetNow(time.Now)
	orderID := seedPendingOrder(t, ctx, pool, "KHA-ORD-2026-000901", 12000)
	pid, _, err := svc.StartPayment(ctx, orderID)
	if err != nil || pid == "" {
		t.Fatalf("StartPayment without attempt store = %q/%v", pid, err)
	}

	// Refunds by order number: a non-uuid key is resolved through the order, and a failure there
	// is a 500 rather than an empty list.
	closed := NewService(NewDBStore(testpgSetupClosed(t)), nil)
	rec := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/x", nil)
	r.SetPathValue("orderNumber", "KHA-ORD-2026-000001")
	ListRefundsHandler(closed)(rec, r)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("refunds by number on a dead pool = %d, want 500", rec.Code)
	}

	// An order with no refunds answers an empty list, not an error.
	rec = httptest.NewRecorder()
	r = httptest.NewRequest(http.MethodGet, "/x", nil)
	r.SetPathValue("id", orderID)
	ListRefundsHandler(svc)(rec, r)
	if rec.Code != http.StatusOK {
		t.Fatalf("refunds for an order with none = %d: %s", rec.Code, rec.Body.String())
	}
}
