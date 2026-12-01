package commerce

import (
	"context"
	"testing"
	"time"
)

// TestPG_ClosedPoolSweep walks every store method and every service entry point against a
// database that is already closed.
//
// Why a sweep and not one test per method: in a mature module most of what is left uncovered is
// a single `return err` after each query — thirty of them, one per store method, and no happy
// path reaches any. One table, ~60 lines, and every one of those arms runs. The assertion is
// deliberately weak (non-nil error) because the point is breadth: a method that swallows the
// error and returns a zero value is the defect this catches, and it is the one the panel would
// read as "no data".
//
// Keep this list in step with the store: a new method with no row here is a `return err` arm
// nobody exercises.
func TestPG_ClosedPoolSweep(t *testing.T) {
	pool := testpgSetupClosed(t)
	store := NewDBStore(pool)
	svc := NewService(store, nil)
	// The stats store is optional: without it OrderStats answers an empty dashboard by design, so
	// wiring it is what makes the closed-pool arm reachable.
	svc.SetStatsStore(store)
	ctx := context.Background()

	const id = "00000000-0000-4000-8000-000000000001"

	storeCalls := map[string]func() error{
		"GetOrCreateCart": func() error { _, err := store.GetOrCreateCart(ctx, id, "sess"); return err },
		"AddCartItem":     func() error { return store.AddCartItem(ctx, id, id, 1) },
		"SetCartItemQuantity": func() error {
			return store.SetCartItemQuantity(ctx, id, id, 2)
		},
		"DeleteCartItem": func() error { return store.DeleteCartItem(ctx, id, id) },
		"MergeCarts":     func() error { return store.MergeCarts(ctx, id, "00000000-0000-4000-8000-000000000002") },
		"CartView":       func() error { _, err := store.CartView(ctx, id); return err },
		"GetCart":        func() error { _, _, err := store.GetCart(ctx, id); return err },
		"UpdateCartStatus": func() error {
			return store.UpdateCartStatus(ctx, id, CartActive)
		},
		"CreateOrder": func() error {
			_, err := store.CreateOrder(ctx, Order{CustomerID: id, Status: OrderPendingPayment}, nil)
			return err
		},
		"GetOrder":           func() error { _, err := store.GetOrder(ctx, id); return err },
		"GetOrderByNumber":   func() error { _, err := store.GetOrderByNumber(ctx, "KH-1404-000001"); return err },
		"ListOrderItems":     func() error { _, err := store.ListOrderItems(ctx, id); return err },
		"UpdateOrderStatus":  func() error { return store.UpdateOrderStatus(ctx, id, OrderCancelled) },
		"UpdateOrderPaid":    func() error { return store.UpdateOrderPaid(ctx, id, 1000, OrderPaid) },
		"NextOrderNumber":    func() error { _, err := store.NextOrderNumber(ctx, 1404); return err },
		"CreatePaymentIntent": func() error {
			_, err := store.CreatePaymentIntent(ctx, PaymentIntent{OrderID: id, Amount: 1000})
			return err
		},
		"GetActivePaymentIntent": func() error { _, err := store.GetActivePaymentIntent(ctx, id); return err },
		"UpdatePaymentIntentStatus": func() error {
			return store.UpdatePaymentIntentStatus(ctx, id, IntentSucceeded)
		},
		"CreateRefund":          func() error { _, err := store.CreateRefund(ctx, Refund{OrderID: id, Amount: 500}); return err },
		"ListRefunds":           func() error { _, err := store.ListRefunds(ctx, id); return err },
		"SuccessfulAttemptID":   func() error { _, err := store.SuccessfulAttemptID(ctx, id); return err },
		"UpdateOrderRefunded":   func() error { return store.UpdateOrderRefunded(ctx, id, 500, OrderPaid) },
		"CreateAttempt":         func() error { _, err := store.CreateAttempt(ctx, PaymentAttempt{PaymentIntentID: id, Provider: "mock", Amount: 1000}); return err },
		"SumSucceededAttempts":  func() error { _, err := store.SumSucceededAttempts(ctx, id); return err },
		"Claim":                 func() error { _, _, err := store.Claim(ctx, "k", "scope", "h", time.Minute); return err },
		"Release":               func() error { return store.Release(ctx, "k") },
		"Complete":              func() error { return store.Complete(ctx, "k", 200, []byte(`{}`)) },
		"FindIntentByProviderReference": func() error {
			_, _, err := store.FindIntentByProviderReference(ctx, "ref")
			return err
		},
		"OrderIDForIntent": func() error { _, err := store.OrderIDForIntent(ctx, id); return err },
		"OrderStats":       func() error { _, err := store.OrderStats(ctx, 7); return err },
		"FindCartBySession": func() error { _, err := store.FindCartBySession(ctx, "sess"); return err },
	}
	for name, call := range storeCalls {
		if err := call(); err == nil {
			t.Errorf("%s on a closed pool returned no error — a gone database must not read as empty", name)
		}
	}

	svcCalls := map[string]func() error{
		"Cart":            func() error { _, err := svc.Cart(ctx, id, "sess"); return err },
		"AddToCart":       func() error { _, err := svc.AddToCart(ctx, id, "sess", id, 1); return err },
		"UpdateCartItem":  func() error { _, err := svc.UpdateCartItem(ctx, id, "sess", id, 1); return err },
		"RemoveCartItem":  func() error { _, err := svc.RemoveCartItem(ctx, id, "sess", id); return err },
		"MergeGuestCart":  func() error { _, err := svc.MergeGuestCart(ctx, id, "guest"); return err },
		"GetOrderDetail":  func() error { _, err := svc.GetOrderDetail(ctx, id); return err },
		"GetOrderByNumber": func() error { _, err := svc.GetOrderByNumber(ctx, "KH-1404-000001"); return err },
		"CreatePaymentIntent": func() error {
			_, err := svc.CreatePaymentIntent(ctx, id)
			return err
		},
		"ConfirmPayment":         func() error { return svc.ConfirmPayment(ctx, id) },
		"ConfirmPaymentForOrder": func() error { return svc.ConfirmPaymentForOrder(ctx, id) },
		"FindIntentByProviderReference": func() error {
			_, _, err := svc.FindIntentByProviderReference(ctx, "ref")
			return err
		},
		"StartPayment":          func() error { _, _, err := svc.StartPayment(ctx, id); return err },
		"VerifyWithGateway":     func() error { _, err := svc.VerifyWithGateway(ctx, "auth", id); return err },
		"CreateRefund":          func() error { _, err := svc.CreateRefund(ctx, id, 500, "damaged"); return err },
		"ListRefunds":           func() error { _, err := svc.ListRefunds(ctx, id); return err },
		"ReconcileTransaction":  func() error { _, err := svc.ReconcileTransaction(ctx, id); return err },
		"CancelOrder":           func() error { return svc.CancelOrder(ctx, id, "customer asked") },
		"OrderStats":            func() error { _, err := svc.OrderStats(ctx, 7); return err },
		"ListReturns":           func() error { _, _, err := svc.ListReturns(ctx, "", 1, 20); return err },
		"DecideReturn":          func() error { _, err := svc.DecideReturn(ctx, id, true, "ok"); return err },
		"ReceiveReturn":         func() error { _, err := svc.ReceiveReturn(ctx, id, "ok"); return err },
		"RefundReturn":          func() error { _, err := svc.RefundReturn(ctx, id, 500, "ok"); return err },
		"CreateReturnRequest":   func() error { _, err := svc.CreateReturnRequest(ctx, id, id, 1, "damaged"); return err },
		"ConvertCart":           func() error { return svc.ConvertCart(ctx, id) },
	}
	for name, call := range svcCalls {
		if err := call(); err == nil {
			t.Errorf("%s on a closed pool returned no error", name)
		}
	}
}
