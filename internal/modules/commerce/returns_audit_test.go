package commerce

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/khabavar/khabavar/internal/modules/shared"
)

// recordingAuditor captures the actions the returns lifecycle writes. IAM §۷ makes a return
// decision an audited event, and the audit call sits after the state change — so if it fails the
// caller must hear about it rather than get a silent success.
type recordingAuditor struct {
	actions []string
	err     error
}

func (r *recordingAuditor) Record(_ context.Context, _, _, action, _, _ string, _, _ any, _ string) error {
	r.actions = append(r.actions, action)
	return r.err
}

// TestPG_ReturnAuditTrail: every return transition writes an audit row, and an auditor failure
// surfaces instead of being swallowed.
func TestPG_ReturnAuditTrail(t *testing.T) {
	pool, _, _ := setupCommerce(t)
	ctx := context.Background()
	store := NewDBStore(pool)
	svc := NewService(store, nil)
	svc.SetRefundStore(store)
	svc.SetNow(time.Now)

	auditor := &recordingAuditor{}
	svc.SetAuditor(auditor)

	orderID, _ := seedPaidOrder(t, ctx, pool, 100000)
	customerID := seedCustomerRow(t, ctx, pool)
	if _, err := pool.Exec(ctx, `UPDATE orders SET status = 'DELIVERED', customer_id = $2 WHERE id = $1`,
		orderID, customerID); err != nil {
		t.Fatalf("deliver: %v", err)
	}
	claim, err := svc.CreateReturnRequest(ctx, orderID, customerID, 1, "خرابی")
	if err != nil {
		t.Fatalf("claim: %v", err)
	}

	adminCtx := shared.WithActorID(ctx, seedAdmin(t, ctx, pool))
	if _, err := svc.DecideReturn(adminCtx, claim.ID, true, "تأیید"); err != nil {
		t.Fatalf("decide: %v", err)
	}
	if _, err := svc.ReceiveReturn(adminCtx, claim.ID, "رسید"); err != nil {
		t.Fatalf("receive: %v", err)
	}
	if _, err := svc.RefundReturn(adminCtx, claim.ID, 40000, "بازپرداخت"); err != nil {
		t.Fatalf("refund: %v", err)
	}

	// The lifecycle writes one row per step; the refund path also writes its own order-level row,
	// so the assertion is on the return.* sequence rather than on the whole list.
	var returnActions []string
	for _, a := range auditor.actions {
		if strings.HasPrefix(a, "return.") {
			returnActions = append(returnActions, a)
		}
	}
	want := []string{"return.request", "return.decide", "return.receive", "return.refund"}
	if len(returnActions) != len(want) {
		t.Fatalf("return actions = %v, want %v (all: %v)", returnActions, want, auditor.actions)
	}
	for i, a := range want {
		if returnActions[i] != a {
			t.Fatalf("return action[%d] = %q, want %q (all: %v)", i, returnActions[i], a, auditor.actions)
		}
	}
	found := false
	for _, a := range auditor.actions {
		if a == "order.refund.issued" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the refund must also be audited at the order level: %v", auditor.actions)
	}

	// A second delivered order: seedPaidOrder cannot run twice (fixed slug), and a second claim on
	// the same order is refused as already open.
	orderB := seedPendingOrder(t, ctx, pool, "KHA-ORD-2026-000601", 100000)
	if _, err := pool.Exec(ctx, `UPDATE orders SET status = 'DELIVERED', customer_id = $2 WHERE id = $1`,
		orderB, customerID); err != nil {
		t.Fatalf("deliver B: %v", err)
	}
	claimB, err := svc.CreateReturnRequest(ctx, orderB, customerID, 1, "خرابی دوم")
	if err != nil {
		t.Fatalf("claim B: %v", err)
	}

	// A failing audit must not be swallowed: the caller sees it. Wired after the claim exists,
	// because creating a claim audits too.
	svc.SetAuditor(&recordingAuditor{err: errors.New("audit sink down")})
	if _, err := svc.DecideReturn(adminCtx, claimB.ID, true, "ok"); err == nil {
		t.Fatal("a failing auditor must surface, not be swallowed")
	}
}

// TestReturnsWithoutStore: a service with no refund store wired says so, instead of answering an
// empty queue that reads like "no claims".
func TestReturnsWithoutStore(t *testing.T) {
	svc := NewService(newMemStore(), nil)
	if _, _, err := svc.ListReturns(context.Background(), "", 1, 20); !errors.Is(err, ErrRefundStoreNotWired) {
		t.Fatalf("ListReturns without store = %v, want ErrRefundStoreNotWired", err)
	}
	if _, err := svc.RefundReturn(context.Background(), "x", 100, "r"); !errors.Is(err, ErrRefundStoreNotWired) {
		t.Fatalf("RefundReturn without store = %v, want ErrRefundStoreNotWired", err)
	}
}

// TestPG_IdempotencyKeyTooLong: the key column is varchar(100), so an over-long key used to
// reach the database and come back as a 500 for what is plainly a bad request.
func TestPG_IdempotencyKeyTooLong(t *testing.T) {
	pool, _, _ := setupCommerce(t)
	store := NewDBStore(pool)
	h := Idempotent(store, "too-long", func(http.ResponseWriter, *http.Request) {
		t.Fatal("the handler must not run for an over-long key")
	})
	r := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(`{}`))
	r.Header.Set("Idempotency-Key", strings.Repeat("k", maxIdempotencyKeyLen+1))
	rec := httptest.NewRecorder()
	h(rec, r)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("long key = %d, want 400", rec.Code)
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if body.Code != "idempotency_key_too_long" {
		t.Fatalf("code = %q, want idempotency_key_too_long", body.Code)
	}
}
