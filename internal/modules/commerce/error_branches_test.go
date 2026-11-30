package commerce

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestPaymentCallback_ErrorBranches covers the three ways the browser-facing callback ends that
// the happy-path tests never reached: a missing authority, a gateway that cannot answer, and the
// redirect a real gateway sends the customer back to.
func TestPaymentCallback_ErrorBranches(t *testing.T) {
	// No authority at all: the query string is not a payment.
	svc := callbackService(t, &stubGateway{paid: true, amount: 25000})
	rec := httptest.NewRecorder()
	PaymentCallbackHandler(svc, "", "").ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/cb", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing authority = %d, want 400", rec.Code)
	}

	// The gateway is unreachable: never mark an order paid on a guess.
	svc = callbackService(t, &stubGateway{err: errors.New("gateway unreachable")})
	rec = httptest.NewRecorder()
	PaymentCallbackHandler(svc, "", "").ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
		"/cb?Authority=AUTH-1&Status=OK", nil))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("verify error = %d, want 502", rec.Code)
	}

	// Success with a redirect configured: the customer's browser is sent somewhere a human can
	// read, rather than being shown JSON.
	svc = callbackService(t, &stubGateway{paid: true, amount: 25000})
	rec = httptest.NewRecorder()
	PaymentCallbackHandler(svc, "/order/paid", "/order/failed").ServeHTTP(rec,
		httptest.NewRequest(http.MethodGet, "/cb?Authority=AUTH-1&Status=OK", nil))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("redirect = %d, want 303: %s", rec.Code, rec.Body.String())
	}
	if loc := rec.Header().Get("Location"); loc != "/order/paid" {
		t.Fatalf("Location = %q, want /order/paid", loc)
	}
}

// TestPG_CommerceErrorBranches drives the read paths against a closed pool. A database that is
// gone must surface as an error (and a 500 at the edge), not as an empty list that reads like
// "no data" — the same distinction the panel depends on everywhere else.
func TestPG_CommerceErrorBranches(t *testing.T) {
	pool := testpgSetupClosed(t)
	store := NewDBStore(pool)
	ctx := context.Background()

	if _, err := store.SumSucceededAttempts(ctx, "00000000-0000-0000-0000-000000000000"); err == nil {
		t.Fatal("SumSucceededAttempts on a closed pool must error")
	}
	if _, err := store.OrderStats(ctx, 7); err == nil {
		t.Fatal("OrderStats on a closed pool must error")
	}
	if _, err := store.FindCartBySession(ctx, "session-x"); err == nil {
		t.Fatal("FindCartBySession on a closed pool must error")
	}

	svc := NewService(store, nil)
	call := func(h http.HandlerFunc) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/x", nil)
		r.SetPathValue("id", "00000000-0000-0000-0000-000000000000")
		rec := httptest.NewRecorder()
		h(rec, r)
		return rec
	}

	if rec := call(ListReturnsHandler(svc)); rec.Code != http.StatusInternalServerError {
		t.Fatalf("returns on a closed pool = %d, want 500", rec.Code)
	}
	if rec := call(ListRefundsHandler(svc)); rec.Code != http.StatusInternalServerError {
		t.Fatalf("refunds on a closed pool = %d, want 500", rec.Code)
	}
}
