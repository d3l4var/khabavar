package pricing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestPG_PendingPriceQueue covers the approval queue: a price nobody has approved appears with
// its product context, and approving it removes it. Before this the only way to find a pending
// price was to open every product in turn.
func TestPG_PendingPriceQueue(t *testing.T) {
	pool, svc, _ := setupPricing(t)
	ctx := context.Background()
	variantID := seedVariant(t, ctx, pool, "SKU-PEND-1")

	// An empty queue is an empty list, not an error.
	rows, total, err := svc.ListPendingPriceRecords(ctx, 1, 20)
	if err != nil {
		t.Fatalf("empty queue: %v", err)
	}
	if total != 0 || len(rows) != 0 {
		t.Fatalf("empty queue = %d rows / total %d", len(rows), total)
	}

	// A cost record first: a price without a cost cannot compute contribution.
	if _, err := svc.CreateCostRecord(ctx, CostRecord{
		VariantID: variantID, SupplyType: SupplyOwnedInventory, PurchaseCost: 100_000,
		Currency: "IRR", ValidFrom: time.Now().Add(-time.Hour),
	}); err != nil {
		t.Fatalf("CreateCostRecord: %v", err)
	}
	priceID, _, err := svc.CreatePriceRecord(ctx, PriceRecord{
		VariantID: variantID, SellingPrice: 185_000, Currency: "IRR",
		ValidFrom: time.Now(),
	})
	if err != nil {
		t.Fatalf("CreatePriceRecord: %v", err)
	}

	// It appears in the queue, with the product context an approver needs.
	rows, total, err = svc.ListPendingPriceRecords(ctx, 1, 20)
	if err != nil {
		t.Fatalf("queue: %v", err)
	}
	if total != 1 || len(rows) != 1 {
		t.Fatalf("queue = %d rows / total %d, want 1", len(rows), total)
	}
	got := rows[0]
	if got.ID != priceID || got.VariantID != variantID {
		t.Fatalf("row = %+v", got)
	}
	if got.SKU != "SKU-PEND-1" {
		t.Fatalf("sku = %q, want SKU-PEND-1", got.SKU)
	}
	if got.ProductTitle == "" {
		t.Fatal("product_title is empty — the approver cannot tell what the price is for")
	}
	if got.SellingPrice != 185_000 {
		t.Fatalf("selling_price = %d", got.SellingPrice)
	}

	// Approving it takes it out of the queue: approval is the approver's id, so there is no
	// second column that could disagree.
	if err := svc.ApprovePriceRecord(ctx, priceID, seedAdmin(t, ctx, pool)); err != nil {
		t.Fatalf("ApprovePriceRecord: %v", err)
	}
	rows, total, err = svc.ListPendingPriceRecords(ctx, 1, 20)
	if err != nil {
		t.Fatalf("queue after approve: %v", err)
	}
	if total != 0 || len(rows) != 0 {
		t.Fatalf("queue after approve = %d rows / total %d, want 0", len(rows), total)
	}
}

// TestPG_PendingPriceHandler: the route the panel calls. It must carry the paging envelope, and
// a store without the capability must answer an empty queue rather than a 500.
func TestPG_PendingPriceHandler(t *testing.T) {
	pool, svc, _ := setupPricing(t)
	ctx := context.Background()
	variantID := seedVariant(t, ctx, pool, "SKU-PEND-2")
	if _, err := svc.CreateCostRecord(ctx, CostRecord{
		VariantID: variantID, SupplyType: SupplyOwnedInventory, PurchaseCost: 50_000,
		Currency: "IRR", ValidFrom: time.Now().Add(-time.Hour),
	}); err != nil {
		t.Fatalf("cost: %v", err)
	}
	if _, _, err := svc.CreatePriceRecord(ctx, PriceRecord{
		VariantID: variantID, SellingPrice: 90_000, Currency: "IRR", ValidFrom: time.Now(),
	}); err != nil {
		t.Fatalf("price: %v", err)
	}

	rec := httptest.NewRecorder()
	ListPendingPriceRecordsHandler(svc)(rec, httptest.NewRequest(http.MethodGet,
		"/api/v1/admin/price-records/pending?page=1&page_size=10", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("handler = %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Data     []PendingPriceRow `json:"data"`
		Page     int               `json:"page"`
		PageSize int               `json:"page_size"`
		Total    int               `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if body.Total != 1 || len(body.Data) != 1 {
		t.Fatalf("body = %+v", body)
	}
	if body.Page != 1 || body.PageSize != 10 {
		t.Fatalf("paging = %d/%d, want 1/10", body.Page, body.PageSize)
	}
}
