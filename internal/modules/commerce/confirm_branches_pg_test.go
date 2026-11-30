package commerce

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestPG_ConfirmPaymentBranches walks every refusal of ConfirmPaymentForOrder plus the one
// success, in the order the service checks them. This is the money path: an order becomes PAID
// here, so each branch is a way money could be recorded wrongly.
func TestPG_ConfirmPaymentBranches(t *testing.T) {
	pool, _, _ := setupCommerce(t)
	ctx := context.Background()
	store := NewDBStore(pool)
	svc := NewService(store, nil)
	svc.SetNow(time.Now)

	// An order that does not exist is a sentinel, not a 500.
	if err := svc.ConfirmPaymentForOrder(ctx, "00000000-0000-0000-0000-000000000000"); !errors.Is(err, ErrOrderNotFound) {
		t.Fatalf("unknown order = %v, want ErrOrderNotFound", err)
	}

	// An order that is already paid cannot be paid again.
	paidID, _ := seedPaidOrder(t, ctx, pool, 50000)
	if err := svc.ConfirmPaymentForOrder(ctx, paidID); !errors.Is(err, ErrAlreadyPaid) {
		t.Fatalf("already paid = %v, want ErrAlreadyPaid", err)
	}

	// A pending order with no intent never had a payment to confirm.
	orderA := seedPendingOrder(t, ctx, pool, "KHA-ORD-2026-000501", 70000)
	if err := svc.ConfirmPaymentForOrder(ctx, orderA); !errors.Is(err, ErrIntentNotSucceeded) {
		t.Fatalf("no intent = %v, want ErrIntentNotSucceeded", err)
	}

	// The success: order PAID, intent SUCCEEDED, one SUCCEEDED attempt row (a refund needs it).
	orderB := seedPendingOrder(t, ctx, pool, "KHA-ORD-2026-000502", 80000)
	pid, err := svc.CreatePaymentIntent(ctx, orderB)
	if err != nil {
		t.Fatalf("CreatePaymentIntent: %v", err)
	}
	svc.SetAttemptStore(store)
	if err := svc.ConfirmPaymentForOrder(ctx, orderB); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	var orderStatus, intentStatus string
	if err := pool.QueryRow(ctx, `SELECT status FROM orders WHERE id = $1`, orderB).Scan(&orderStatus); err != nil {
		t.Fatalf("read order: %v", err)
	}
	if orderStatus != OrderPaid {
		t.Fatalf("order status = %s, want PAID", orderStatus)
	}
	if err := pool.QueryRow(ctx, `SELECT status FROM payment_intents WHERE id = $1`, pid).Scan(&intentStatus); err != nil {
		t.Fatalf("read intent: %v", err)
	}
	if intentStatus != IntentSucceeded {
		t.Fatalf("intent status = %s, want SUCCEEDED", intentStatus)
	}
	var attempts int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM payment_attempts WHERE payment_intent_id = $1 AND status = 'SUCCEEDED'`,
		pid).Scan(&attempts); err != nil {
		t.Fatalf("count attempts: %v", err)
	}
	if attempts != 1 {
		t.Fatalf("succeeded attempts = %d, want 1 — a refund references this row", attempts)
	}

	// A replayed confirmation is not a second payment.
	if err := svc.ConfirmPaymentForOrder(ctx, orderB); !errors.Is(err, ErrAlreadyPaid) {
		t.Fatalf("replay = %v, want ErrAlreadyPaid", err)
	}
}

// decliningGateway says "not paid" — the customer cancelled at the provider.
type decliningGateway struct{}

func (decliningGateway) Name() string { return "declining" }
func (decliningGateway) Start(context.Context, StartPayment) (StartResult, error) {
	return StartResult{}, nil
}
func (decliningGateway) Verify(context.Context, VerifyPayment) (VerifyResult, error) {
	return VerifyResult{Paid: false}, nil
}

// shortPayingGateway says "paid" but echoes an amount smaller than the order.
type shortPayingGateway struct{}

func (shortPayingGateway) Name() string { return "short" }
func (shortPayingGateway) Start(context.Context, StartPayment) (StartResult, error) {
	return StartResult{}, nil
}
func (shortPayingGateway) Verify(_ context.Context, req VerifyPayment) (VerifyResult, error) {
	return VerifyResult{Paid: true, Amount: req.Amount - 1}, nil
}

// brokenGateway cannot answer at all.
type brokenGateway struct{}

func (brokenGateway) Name() string { return "broken" }
func (brokenGateway) Start(context.Context, StartPayment) (StartResult, error) {
	return StartResult{}, nil
}
func (brokenGateway) Verify(context.Context, VerifyPayment) (VerifyResult, error) {
	return VerifyResult{}, errors.New("gateway unreachable")
}

// TestPG_VerifyWithGatewayBranches: the callback must never mark an order paid on a guess. Each
// refusal below is a different way the gateway can fail to prove payment.
func TestPG_VerifyWithGatewayBranches(t *testing.T) {
	pool, _, _ := setupCommerce(t)
	ctx := context.Background()
	store := NewDBStore(pool)
	svc := NewService(store, nil)

	// No adapter configured: verification cannot happen, and that is an error, not a "no".
	if _, err := svc.VerifyWithGateway(ctx, "AUTH", "x"); err == nil {
		t.Fatal("no gateway must be an error, not a silent false")
	}

	svc.SetPaymentGateway(MockGateway{})
	if _, err := svc.VerifyWithGateway(ctx, "AUTH", "00000000-0000-0000-0000-000000000000"); !errors.Is(err, ErrOrderNotFound) {
		t.Fatalf("unknown order = %v, want ErrOrderNotFound", err)
	}

	orderID := seedPendingOrder(t, ctx, pool, "KHA-ORD-2026-000503", 60000)
	if ok, err := svc.VerifyWithGateway(ctx, "AUTH", orderID); err != nil || !ok {
		t.Fatalf("mock verify = %v/%v, want true", ok, err)
	}

	svc.SetPaymentGateway(decliningGateway{})
	if ok, err := svc.VerifyWithGateway(ctx, "AUTH", orderID); err != nil || ok {
		t.Fatalf("declined = %v/%v, want false/nil", ok, err)
	}

	svc.SetPaymentGateway(shortPayingGateway{})
	if ok, err := svc.VerifyWithGateway(ctx, "AUTH", orderID); err != nil || ok {
		t.Fatalf("short payment = %v/%v, want false/nil (amount mismatch)", ok, err)
	}

	svc.SetPaymentGateway(brokenGateway{})
	if _, err := svc.VerifyWithGateway(ctx, "AUTH", orderID); err == nil {
		t.Fatal("gateway error must surface, not be read as unpaid")
	}

	// orderIsPaid is the lost-race check: it must answer from the stored status, not from a guess.
	paidID, _ := seedPaidOrder(t, ctx, pool, 40000)
	if paid, err := svc.orderIsPaid(ctx, paidID); err != nil || !paid {
		t.Fatalf("orderIsPaid(paid) = %v/%v", paid, err)
	}
	if paid, err := svc.orderIsPaid(ctx, orderID); err != nil || paid {
		t.Fatalf("orderIsPaid(pending) = %v/%v", paid, err)
	}
	if paid, _ := svc.orderIsPaid(ctx, "00000000-0000-0000-0000-000000000000"); paid {
		t.Fatal("orderIsPaid(unknown) must be false")
	}
}
