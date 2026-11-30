package commerce

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

// TestValidateOrderInput pins every refusal of the order validator. Each one used to be a 500 —
// a constraint violation or a bad uuid reaching Postgres — for what is plainly the caller's
// mistake, so the mapping to 400 is the behaviour worth locking.
func TestValidateOrderInput(t *testing.T) {
	valid := OrderInput{
		OrderNumber:  "KHA-ORD-2026-000999",
		CustomerID:   "00000000-0000-4000-8000-000000000001",
		ShippingAddr: json.RawMessage(`{"city":"تهران"}`),
		Items: []OrderItemInput{{
			VariantID:     "00000000-0000-4000-8000-000000000002",
			SupplyType:    "OWNED_INVENTORY",
			SKUSnapshot:   "SKU-1",
			TitleSnapshot: "محصول",
			Quantity:      1,
			UnitPrice:     1000,
		}},
	}
	if err := validateOrderInput(valid); err != nil {
		t.Fatalf("a valid input was refused: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(*OrderInput)
		want   error
	}{
		{"no order number", func(o *OrderInput) { o.OrderNumber = "" }, ErrOrderNumberRequired},
		{"no contact", func(o *OrderInput) { o.CustomerID = ""; o.GuestPhone = "" }, ErrContactRequired},
		{"no items", func(o *OrderInput) { o.Items = nil }, ErrCartEmpty},
		{"blank address", func(o *OrderInput) { o.ShippingAddr = json.RawMessage("   ") }, ErrShippingAddressReq},
		{"null address", func(o *OrderInput) { o.ShippingAddr = json.RawMessage("null") }, ErrShippingAddressReq},
		{"variant not a uuid", func(o *OrderInput) { o.Items[0].VariantID = "nope" }, ErrOrderItemInvalid},
		{"product not a uuid", func(o *OrderInput) { o.Items[0].ProductID = "nope" }, ErrOrderItemInvalid},
		{"unknown supply type", func(o *OrderInput) { o.Items[0].SupplyType = "MAGIC" }, ErrOrderItemInvalid},
		{"missing snapshot", func(o *OrderInput) { o.Items[0].SKUSnapshot = "" }, ErrOrderItemInvalid},
	}
	for _, c := range cases {
		in := valid
		in.Items = append([]OrderItemInput(nil), valid.Items...)
		c.mutate(&in)
		if err := validateOrderInput(in); !errors.Is(err, c.want) {
			t.Errorf("%s = %v, want %v", c.name, err, c.want)
		}
	}
}

// TestPG_CreateOrderLineGuards covers the two per-line refusals that happen after validation:
// a non-positive quantity, and a line whose discount makes the total negative. Both are money
// arithmetic, so both are worth a test rather than a reading.
func TestPG_CreateOrderLineGuards(t *testing.T) {
	pool, _, _ := setupCommerce(t)
	ctx := context.Background()
	store := NewDBStore(pool)
	svc := NewService(store, nil)
	svc.SetNow(time.Now)

	productID, variantID := seedProductVariant(t, ctx, pool, "SKU-LINE-1")
	base := OrderInput{
		CustomerID:   seedCustomerRow(t, ctx, pool),
		Currency:     "IRR",
		ShippingAddr: json.RawMessage(`{"city":"تهران"}`),
	}

	zeroQty := base
	zeroQty.Items = []OrderItemInput{{
		ProductID: productID, VariantID: variantID, SKUSnapshot: "SKU-LINE-1", TitleSnapshot: "x",
		Quantity: 0, UnitPrice: 1000, SupplyType: "OWNED_INVENTORY",
	}}
	if _, err := svc.CreateOrder(ctx, zeroQty); err == nil {
		t.Fatal("quantity 0 must be refused")
	}

	negative := base
	negative.Items = []OrderItemInput{{
		ProductID: productID, VariantID: variantID, SKUSnapshot: "SKU-LINE-1", TitleSnapshot: "x",
		Quantity: 1, UnitPrice: 100, DiscountAmount: 1000, SupplyType: "OWNED_INVENTORY",
	}}
	if _, err := svc.CreateOrder(ctx, negative); err == nil {
		t.Fatal("a negative line total must be refused")
	}
}
