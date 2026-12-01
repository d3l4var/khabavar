package inventory

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestPG_InventoryReadEdges covers the read path the panel uses for a single variant and the two
// refusals around it. A variant with no stock row must answer zero, not 404: "never stocked" and
// "warehouse not found" are different facts.
func TestPG_InventoryReadEdges(t *testing.T) {
	pool, svc, store := setupInventory(t)
	ctx := context.Background()

	whID := seedWarehouseRow(t, ctx, pool, "WH-EDGE")
	_, variantID := seedOrderItem(t, ctx, pool, "KHA-ORD-2026-000801", "SKU-EDGE-1")

	call := func(pv map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/x", nil)
		for k, v := range pv {
			r.SetPathValue(k, v)
		}
		rec := httptest.NewRecorder()
		GetStockBalanceHandler(svc)(rec, r)
		return rec
	}

	// No balance row yet: a zero balance, 200.
	rec := call(map[string]string{"wid": whID, "vid": variantID})
	if rec.Code != http.StatusOK {
		t.Fatalf("zero balance = %d: %s", rec.Code, rec.Body.String())
	}

	// Missing path values are a 400 before any query runs.
	rec = call(map[string]string{"wid": "", "vid": ""})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing ids = %d, want 400", rec.Code)
	}

	// Updating a reservation that does not exist is a sentinel, so the caller can answer 404
	// instead of a silent success on a row that was never there.
	if err := store.UpdateReservationStatus(ctx, "00000000-0000-0000-0000-000000000000",
		ReservationReleased); !errors.Is(err, ErrReservationNotFound) {
		t.Fatalf("unknown reservation = %v, want ErrReservationNotFound", err)
	}

	// The dashboard reader must surface a dead pool rather than report a healthy empty shop.
	closed := NewDBStore(setupClosedPool(t))
	if _, err := closed.StockHealth(ctx, 5); err == nil {
		t.Fatal("StockHealth on a closed pool must error")
	}
}
