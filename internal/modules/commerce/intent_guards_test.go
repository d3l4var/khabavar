package commerce

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestPG_PaymentIntentGuards: an intent is created once per order and only while the order is
// awaiting payment. Each refusal below is a way a second charge could start.
func TestPG_PaymentIntentGuards(t *testing.T) {
	pool, _, _ := setupCommerce(t)
	ctx := context.Background()
	store := NewDBStore(pool)
	svc := NewService(store, nil)
	svc.SetNow(time.Now)

	// An order that does not exist.
	if _, err := svc.CreatePaymentIntent(ctx, "00000000-0000-0000-0000-000000000000"); !errors.Is(err, ErrOrderNotFound) {
		t.Fatalf("unknown order = %v, want ErrOrderNotFound", err)
	}

	// An order that is already paid must not get a new intent.
	paidID, _ := seedPaidOrder(t, ctx, pool, 30000)
	if _, err := svc.CreatePaymentIntent(ctx, paidID); !errors.Is(err, ErrAlreadyPaid) {
		t.Fatalf("paid order = %v, want ErrAlreadyPaid", err)
	}

	// The first intent is created; the second is refused because one is still active.
	orderID := seedPendingOrder(t, ctx, pool, "KHA-ORD-2026-000701", 45000)
	if _, err := svc.CreatePaymentIntent(ctx, orderID); err != nil {
		t.Fatalf("first intent: %v", err)
	}
	if _, err := svc.CreatePaymentIntent(ctx, orderID); !errors.Is(err, ErrIntentExists) {
		t.Fatalf("second intent = %v, want ErrIntentExists", err)
	}

	// Reading an order that does not exist is a sentinel, not an empty struct.
	if _, err := svc.GetOrderDetail(ctx, "00000000-0000-0000-0000-000000000000"); !errors.Is(err, ErrOrderNotFound) {
		t.Fatalf("GetOrderDetail(unknown) = %v, want ErrOrderNotFound", err)
	}

	// Cancelling a paid order is refused: money has moved.
	if err := svc.CancelOrder(ctx, paidID, "customer request"); !errors.Is(err, ErrCannotCancel) {
		t.Fatalf("cancel paid = %v, want ErrCannotCancel", err)
	}
	// Cancelling a pending order is allowed and moves it to CANCELLED.
	if err := svc.CancelOrder(ctx, orderID, "customer request"); err != nil {
		t.Fatalf("cancel pending: %v", err)
	}
	var status string
	if err := pool.QueryRow(ctx, `SELECT status FROM orders WHERE id = $1`, orderID).Scan(&status); err != nil {
		t.Fatalf("read order: %v", err)
	}
	if status != OrderCancelled {
		t.Fatalf("status = %s, want CANCELLED", status)
	}
}
