package commerce

import (
	"context"
	"testing"
	"time"
)

// TestPG_StoreErrorPaths drives the DBStore read/write surface against a closed pool. A database
// that is gone must surface as an error from every method — an empty result would read as "no
// such order" and hide an outage behind a 404.
func TestPG_StoreErrorPaths(t *testing.T) {
	pool := testpgSetupClosed(t)
	store := NewDBStore(pool)
	ctx := context.Background()
	id := "00000000-0000-0000-0000-000000000000"

	if _, err := store.GetOrder(ctx, id); err == nil {
		t.Error("GetOrder on a closed pool must error")
	}
	if _, err := store.GetOrderByNumber(ctx, "KHA-ORD-2026-000001"); err == nil {
		t.Error("GetOrderByNumber on a closed pool must error")
	}
	if _, err := store.ListOrderItems(ctx, id); err == nil {
		t.Error("ListOrderItems on a closed pool must error")
	}
	if err := store.UpdateOrderStatus(ctx, id, OrderCancelled); err == nil {
		t.Error("UpdateOrderStatus on a closed pool must error")
	}
	if err := store.UpdateOrderPaid(ctx, id, 1, OrderPaid); err == nil {
		t.Error("UpdateOrderPaid on a closed pool must error")
	}
	if _, err := store.GetActivePaymentIntent(ctx, id); err == nil {
		t.Error("GetActivePaymentIntent on a closed pool must error")
	}
	if err := store.UpdatePaymentIntentStatus(ctx, id, IntentSucceeded); err == nil {
		t.Error("UpdatePaymentIntentStatus on a closed pool must error")
	}
	if _, err := store.NextOrderNumber(ctx, 2026); err == nil {
		t.Error("NextOrderNumber on a closed pool must error")
	}
	if _, err := store.CreateAttempt(ctx, PaymentAttempt{
		PaymentIntentID: id, Provider: "mock", Amount: 1,
		Status: AttemptSucceeded, IdempotencyKey: "k-1", CreatedAt: time.Now(),
	}); err == nil {
		t.Error("CreateAttempt on a closed pool must error")
	}
	if err := store.UpdateOrderRefunded(ctx, id, 1000, "REFUNDED"); err == nil {
		t.Error("UpdateOrderRefunded on a closed pool must error")
	}
	if _, err := store.SuccessfulAttemptID(ctx, id); err == nil {
		t.Error("SuccessfulAttemptID on a closed pool must error")
	}
	if err := store.UpdateCartStatus(ctx, id, "ACTIVE"); err == nil {
		t.Error("UpdateCartStatus on a closed pool must error")
	}
	if _, _, err := store.GetCart(ctx, id); err == nil {
		t.Error("GetCart on a closed pool must error")
	}
}
