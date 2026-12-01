package commerce

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// signWebhook is the test-side half of VerifyWebhookSignature: HMAC-SHA256 over the raw body,
// hex encoded. Kept here rather than exported so production cannot accidentally sign.
func signWebhook(secret PaymentWebhookSecret, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// errStore overrides only the methods under test, so the rest of the Store interface keeps
// working. This is the embedding fake the project uses everywhere: a broken database would
// prove the 5xx path but say nothing about which branch answered.
type errStore struct {
	*memStore
	getOrderErr     error
	updatePaidErr   error
	activeIntentErr error
}

func (e *errStore) GetOrder(ctx context.Context, id string) (*Order, error) {
	if e.getOrderErr != nil {
		return nil, e.getOrderErr
	}
	return e.memStore.GetOrder(ctx, id)
}

func (e *errStore) UpdateOrderPaid(ctx context.Context, id string, paidTotal int64, status string) error {
	if e.updatePaidErr != nil {
		return e.updatePaidErr
	}
	return e.memStore.UpdateOrderPaid(ctx, id, paidTotal, status)
}

func (e *errStore) GetActivePaymentIntent(ctx context.Context, orderID string) (*PaymentIntent, error) {
	if e.activeIntentErr != nil {
		return nil, e.activeIntentErr
	}
	return e.memStore.GetActivePaymentIntent(ctx, orderID)
}

// webhookFixture is one PENDING_PAYMENT order with an active intent, resolvable by reference.
func webhookFixture() (*Service, *memStore) {
	store := newMemStore()
	store.intentByRef = map[string]string{"REF-1": "intent-1"}
	store.orders["ord-1"] = &Order{ID: "ord-1", OrderNumber: "KHA-1", Status: OrderPendingPayment, GrandTotal: 25000, Currency: "IRR"}
	store.intents["ord-1"] = []*PaymentIntent{{ID: "intent-1", OrderID: "ord-1", Amount: 25000, Status: IntentRequiresPayment}}
	return NewService(store, nil), store
}

// TestPaymentWebhook_Refusals is the refusal table for the provider callback: every way the
// endpoint can be reached with something that is not a valid, known, confirmable event.
func TestPaymentWebhook_Refusals(t *testing.T) {
	const secret = PaymentWebhookSecret("whsec-test")

	post := func(svc *Service, body io.Reader, sig string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/payments/webhook", body)
		if sig != "" {
			r.Header.Set("X-Provider-Signature", sig)
		}
		rec := httptest.NewRecorder()
		PaymentWebhookHandler(svc, secret)(rec, r)
		return rec
	}

	t.Run("unreadable body", func(t *testing.T) {
		svc, _ := webhookFixture()
		if rec := post(svc, errReader{}, ""); rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", rec.Code)
		}
	})

	t.Run("missing signature", func(t *testing.T) {
		svc, _ := webhookFixture()
		if rec := post(svc, strings.NewReader(`{}`), ""); rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", rec.Code)
		}
	})

	t.Run("wrong signature", func(t *testing.T) {
		svc, _ := webhookFixture()
		body := []byte(`{"provider_reference":"REF-1"}`)
		if rec := post(svc, strings.NewReader(string(body)), signWebhook("other-secret", body)); rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", rec.Code)
		}
	})

	t.Run("invalid json", func(t *testing.T) {
		svc, _ := webhookFixture()
		body := []byte(`{`)
		if rec := post(svc, strings.NewReader(string(body)), signWebhook(secret, body)); rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", rec.Code)
		}
	})

	t.Run("missing provider_reference", func(t *testing.T) {
		svc, _ := webhookFixture()
		body := []byte(`{"provider":"mock"}`)
		rec := post(svc, strings.NewReader(string(body)), signWebhook(secret, body))
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "provider_reference") {
			t.Fatalf("status = %d body %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("unknown reference is accepted and ignored", func(t *testing.T) {
		svc, _ := webhookFixture()
		body := []byte(`{"provider_reference":"NOPE"}`)
		rec := post(svc, strings.NewReader(string(body)), signWebhook(secret, body))
		// 202, not 404: the provider retries until it gets a 2xx, and an unknown reference is
		// not something a retry will fix.
		if rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), "ignored") {
			t.Fatalf("status = %d body %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("already paid answers 200", func(t *testing.T) {
		svc, store := webhookFixture()
		store.orders["ord-1"].Status = OrderPaid
		body := []byte(`{"provider_reference":"REF-1"}`)
		rec := post(svc, strings.NewReader(string(body)), signWebhook(secret, body))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "already_confirmed") {
			t.Fatalf("status = %d body %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("order vanished answers 202", func(t *testing.T) {
		svc, store := webhookFixture()
		delete(store.orders, "ord-1")
		body := []byte(`{"provider_reference":"REF-1"}`)
		rec := post(svc, strings.NewReader(string(body)), signWebhook(secret, body))
		if rec.Code != http.StatusAccepted {
			t.Fatalf("status = %d body %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("confirm failure is a 500", func(t *testing.T) {
		store := &errStore{memStore: newMemStore(), updatePaidErr: errors.New("db down")}
		store.intentByRef = map[string]string{"REF-1": "intent-1"}
		store.orders["ord-1"] = &Order{ID: "ord-1", Status: OrderPendingPayment, GrandTotal: 25000}
		store.intents["ord-1"] = []*PaymentIntent{{ID: "intent-1", OrderID: "ord-1", Amount: 25000, Status: IntentRequiresPayment}}
		svc := NewService(store, nil)
		body := []byte(`{"provider_reference":"REF-1"}`)
		rec := post(svc, strings.NewReader(string(body)), signWebhook(secret, body))
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d body %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("happy path confirms", func(t *testing.T) {
		svc, store := webhookFixture()
		body := []byte(`{"provider_reference":"REF-1"}`)
		rec := post(svc, strings.NewReader(string(body)), signWebhook(secret, body))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "confirmed") {
			t.Fatalf("status = %d body %s", rec.Code, rec.Body.String())
		}
		if store.orders["ord-1"].Status != OrderPaid {
			t.Fatalf("order status = %q, want PAID", store.orders["ord-1"].Status)
		}
	})
}

// errReader fails on the first Read, which is what a dropped connection looks like.
type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("connection reset") }

// TestConfirmPaymentForOrder_Branches walks the order-level confirmation, which is the path the
// webhook uses: the ORDER transition is the authority, so every way it can refuse matters.
func TestConfirmPaymentForOrder_Branches(t *testing.T) {
	ctx := context.Background()

	t.Run("unknown order", func(t *testing.T) {
		svc, _ := webhookFixture()
		if err := svc.ConfirmPaymentForOrder(ctx, "nope"); !errors.Is(err, ErrOrderNotFound) {
			t.Fatalf("got %v, want ErrOrderNotFound", err)
		}
	})

	t.Run("order not awaiting payment", func(t *testing.T) {
		svc, store := webhookFixture()
		store.orders["ord-1"].Status = OrderCancelled
		if err := svc.ConfirmPaymentForOrder(ctx, "ord-1"); !errors.Is(err, ErrAlreadyPaid) {
			t.Fatalf("got %v, want ErrAlreadyPaid", err)
		}
	})

	t.Run("no active intent and the order is already paid", func(t *testing.T) {
		_, store := webhookFixture()
		store.intents["ord-1"] = nil
		// The order was settled by a concurrent callback: the second read sees PAID.
		store.orders["ord-1"].Status = OrderPendingPayment
		svc2 := NewService(&paidOnSecondRead{memStore: store}, nil)
		if err := svc2.ConfirmPaymentForOrder(ctx, "ord-1"); !errors.Is(err, ErrAlreadyPaid) {
			t.Fatalf("got %v, want ErrAlreadyPaid", err)
		}
	})

	t.Run("no intent and nothing settled", func(t *testing.T) {
		svc, store := webhookFixture()
		store.intents["ord-1"] = nil
		if err := svc.ConfirmPaymentForOrder(ctx, "ord-1"); !errors.Is(err, ErrIntentNotSucceeded) {
			t.Fatalf("got %v, want ErrIntentNotSucceeded", err)
		}
	})

	t.Run("intent read fails", func(t *testing.T) {
		store := &errStore{memStore: newMemStore(), activeIntentErr: errors.New("db down")}
		store.orders["ord-1"] = &Order{ID: "ord-1", Status: OrderPendingPayment, GrandTotal: 100}
		svc := NewService(store, nil)
		err := svc.ConfirmPaymentForOrder(ctx, "ord-1")
		if err == nil || !strings.Contains(err.Error(), "load intent") {
			t.Fatalf("got %v, want a wrapped load-intent error", err)
		}
	})

	t.Run("order transition lost the race", func(t *testing.T) {
		store := &errStore{memStore: newMemStore(), updatePaidErr: ErrOrderNotFound}
		store.orders["ord-1"] = &Order{ID: "ord-1", Status: OrderPendingPayment, GrandTotal: 100}
		store.intents["ord-1"] = []*PaymentIntent{{ID: "intent-1", OrderID: "ord-1", Amount: 100, Status: IntentRequiresPayment}}
		svc := NewService(store, nil)
		// A second writer moved the order first: the caller must see "already paid", not a 500.
		if err := svc.ConfirmPaymentForOrder(ctx, "ord-1"); !errors.Is(err, ErrAlreadyPaid) {
			t.Fatalf("got %v, want ErrAlreadyPaid", err)
		}
	})
}

// paidOnSecondRead returns PENDING_PAYMENT on the first GetOrder and PAID on the second, which is
// exactly the interleaving the "no active intent" branch exists for.
type paidOnSecondRead struct {
	*memStore
	calls int
}

func (p *paidOnSecondRead) GetOrder(ctx context.Context, id string) (*Order, error) {
	p.calls++
	o, err := p.memStore.GetOrder(ctx, id)
	if err != nil || o == nil {
		return o, err
	}
	if p.calls > 1 {
		cp := *o
		cp.Status = OrderPaid
		return &cp, nil
	}
	return o, nil
}
