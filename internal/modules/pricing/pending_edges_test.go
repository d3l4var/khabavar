package pricing

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// brokenPendingStore is brokenStore plus the queue capability, so the queue's own error branch
// can be exercised without a database.
type brokenPendingStore struct{ brokenStore }

func (b brokenPendingStore) ListPendingPriceRecords(context.Context, int, int) ([]PendingPriceRow, int, error) {
	return nil, 0, b.err
}

// TestPendingQueueWithoutCapability: a store that does not implement the queue answers an empty
// list, not an error. The capability is optional by design — the same shape content uses for
// related products — so a minimal test store must not break the route.
func TestPendingQueueWithoutCapability(t *testing.T) {
	svc := NewService(newMemStore())
	rows, total, err := svc.ListPendingPriceRecords(context.Background(), 1, 20)
	if err != nil {
		t.Fatalf("queue without capability = %v, want no error", err)
	}
	if total != 0 || len(rows) != 0 {
		t.Fatalf("queue = %d rows / total %d, want empty", len(rows), total)
	}
}

// TestPendingQueueErrorPath: a database that is gone must surface as an error and a 500 at the
// edge — an empty queue would read as "nothing to approve" and hide the outage.
func TestPendingQueueErrorPath(t *testing.T) {
	svc := NewService(brokenPendingStore{brokenStore{err: errors.New("db down")}})

	if _, _, err := svc.ListPendingPriceRecords(context.Background(), 1, 20); err == nil {
		t.Fatal("a failing store must surface, not answer an empty queue")
	}

	rec := httptest.NewRecorder()
	ListPendingPriceRecordsHandler(svc)(rec, httptest.NewRequest(http.MethodGet,
		"/api/v1/admin/price-records/pending", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("handler with a failing store = %d, want 500", rec.Code)
	}
}

// TestPricingStoreErrorPaths drives the pricing store against a pool that cannot connect. Every
// read must surface the failure: a zero price or an empty history returned on a dead connection
// would read as "no price set" and could take a product off sale.
func TestPricingStoreErrorPaths(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, "postgres://nobody@127.0.0.1:1/none?sslmode=disable")
	if err != nil {
		t.Fatalf("build dead pool: %v", err)
	}
	defer pool.Close()
	store := NewDBStore(pool)
	now := time.Now()
	id := "00000000-0000-0000-0000-000000000000"

	if _, err := store.CreateCostRecord(ctx, CostRecord{VariantID: id, SupplyType: SupplyOwnedInventory}); err == nil {
		t.Error("CreateCostRecord on a dead pool must error")
	}
	if _, err := store.ListCostRecordsByVariant(ctx, id); err == nil {
		t.Error("ListCostRecordsByVariant on a dead pool must error")
	}
	if _, err := store.GetValidCostRecord(ctx, id, now); err == nil {
		t.Error("GetValidCostRecord on a dead pool must error")
	}
	if _, err := store.CreatePriceRecord(ctx, PriceRecord{VariantID: id, SellingPrice: 1}); err == nil {
		t.Error("CreatePriceRecord on a dead pool must error")
	}
	if err := store.ApprovePriceRecord(ctx, id, id); err == nil {
		t.Error("ApprovePriceRecord on a dead pool must error")
	}
	if _, err := store.GetValidPriceRecord(ctx, id, now); err == nil {
		t.Error("GetValidPriceRecord on a dead pool must error")
	}
	if _, err := store.ListPriceRecordsByVariant(ctx, id); err == nil {
		t.Error("ListPriceRecordsByVariant on a dead pool must error")
	}
	if _, _, err := store.ListPendingPriceRecords(ctx, 1, 20); err == nil {
		t.Error("ListPendingPriceRecords on a dead pool must error")
	}
}
