package inventory

import (
	"context"
	"testing"
)

// TestPG_StockHealth covers the inventory half of the dashboard. All three functions on that
// path were at 0%: the panel's stock numbers were produced by code no test had run, and the
// three-way split (tracked / low / out) is exactly what the owner reads as "do I need to reorder".
func TestPG_StockHealth(t *testing.T) {
	pool, svc, store := setupInventory(t)
	ctx := context.Background()

	// Unwired: zeros, not an error. The panel opens with empty numbers instead of a 500.
	zero, err := svc.StockHealth(ctx, 5)
	if err != nil {
		t.Fatalf("unwired StockHealth: %v", err)
	}
	if zero.Tracked != 0 || zero.LowStock != 0 || zero.OutOfStock != 0 {
		t.Fatalf("unwired = %+v, want zeros", zero)
	}

	whID := seedWarehouseRow(t, ctx, pool, "WH-STATS")
	seed := func(sku string, onHand, reserved int) {
		t.Helper()
		var productID, variantID string
		if err := pool.QueryRow(ctx,
			`INSERT INTO products (title, slug, status) VALUES ($1,$2,'DRAFT') RETURNING id`,
			"محصول "+sku, "p-"+sku).Scan(&productID); err != nil {
			t.Fatalf("product %s: %v", sku, err)
		}
		if err := pool.QueryRow(ctx,
			`INSERT INTO product_variants (product_id, sku, status) VALUES ($1,$2,'ACTIVE') RETURNING id`,
			productID, sku).Scan(&variantID); err != nil {
			t.Fatalf("variant %s: %v", sku, err)
		}
		if _, err := pool.Exec(ctx,
			`INSERT INTO stock_balances (warehouse_id, variant_id, on_hand_quantity, reserved_quantity)
			 VALUES ($1,$2,$3,$4)`, whID, variantID, onHand, reserved); err != nil {
			t.Fatalf("balance %s: %v", sku, err)
		}
	}
	seed("SKU-H-OK", 10, 0)  // sellable 10 → neither low nor out
	seed("SKU-H-LOW", 3, 0)  // sellable 3  → low
	seed("SKU-H-RES", 5, 5)  // sellable 0  → out (reserved is not sellable)
	seed("SKU-H-ZERO", 0, 0) // sellable 0  → out

	svc.SetStockHealthStore(store)
	got, err := svc.StockHealth(ctx, 5)
	if err != nil {
		t.Fatalf("StockHealth: %v", err)
	}
	if got.Tracked != 4 || got.OutOfStock != 2 || got.LowStock != 1 {
		t.Fatalf("stock health = %+v, want tracked 4, out 2, low 1", got)
	}

	// The threshold is a business number: raising it moves the boundary and must not change
	// what is tracked.
	wider, err := svc.StockHealth(ctx, 12)
	if err != nil {
		t.Fatalf("StockHealth(12): %v", err)
	}
	if wider.Tracked != 4 || wider.LowStock != 2 || wider.OutOfStock != 2 {
		t.Fatalf("threshold 12 = %+v, want tracked 4, low 2 (10 and 3), out 2", wider)
	}
}
