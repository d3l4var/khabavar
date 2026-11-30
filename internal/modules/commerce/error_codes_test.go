package commerce

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestErrorCodeMapping pins the machine-readable code for every domain sentinel. A client
// branches on these strings, so a missing or renamed case is a silent contract break — and the
// switch is exactly the kind of table that rots one line at a time.
func TestErrorCodeMapping(t *testing.T) {
	cases := []struct {
		err  error
		code string
	}{
		{ErrCartNotFound, "cart_not_found"},
		{ErrCartTokenRequired, "cart_token_required"},
		{ErrCartItemNotFound, "cart_item_not_found"},
		{ErrCartEmpty, "cart_empty"},
		{ErrCartQuantityInvalid, "cart_quantity_invalid"},
		{ErrCustomerSessionRequired, "customer_session_required"},
		{ErrVariantRequired, "variant_required"},
		{ErrShippingAddressReq, "shipping_address_required"},
		{ErrGuestPhoneRequired, "guest_phone_required"},
		{ErrContactRequired, "contact_required"},
		{ErrIdempotencyKeyMissing, "idempotency_key_required"},
		{ErrIdempotencyConflict, "idempotency_conflict"},
		{ErrIdempotencyInFlight, "idempotency_in_flight"},
		{ErrOrderNotFound, "order_not_found"},
		{ErrOrderNumberRequired, "order_number_required"},
		{ErrPaymentIntentNotFound, "payment_intent_not_found"},
		{ErrIntentExists, "payment_intent_exists"},
		{ErrIntentNotSucceeded, "payment_intent_not_succeeded"},
		{ErrAlreadyPaid, "already_paid"},
		{ErrCannotCancel, "cannot_cancel"},
		{ErrTotalsMismatch, "totals_mismatch"},
		{ErrRefundAmountInvalid, "refund_amount_invalid"},
		{ErrRefundReasonReq, "refund_reason_required"},
		{ErrRefundExceedsPaid, "refund_exceeds_paid"},
		{ErrOrderNotRefundable, "order_not_refundable"},
		{ErrNoSucceededPayment, "no_succeeded_payment"},
		{ErrReturnReasonRequired, "return_reason_required"},
		{ErrReturnQuantityInvalid, "return_quantity_invalid"},
		{ErrReturnNotAllowed, "return_not_allowed"},
		{ErrReturnAlreadyOpen, "return_already_open"},
		{errors.New("something nobody mapped"), "request_failed"},
	}
	for _, c := range cases {
		if got := errorCode(c.err); got != c.code {
			t.Errorf("errorCode(%v) = %q, want %q", c.err, got, c.code)
		}
	}
}

// TestWriteErrorMapping pins the status each sentinel becomes, and the rule that an
// infrastructure failure never leaks driver text: SQL, table names and constraint names are
// reconnaissance for anyone probing the API.
func TestWriteErrorMapping(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{ErrCustomerSessionRequired, http.StatusUnauthorized, "customer_session_required"},
		{ErrVariantRequired, http.StatusBadRequest, "variant_required"},
		{ErrOrderNotFound, http.StatusNotFound, "order_not_found"},
		{ErrCartNotFound, http.StatusNotFound, "cart_not_found"},
		{ErrCartEmpty, http.StatusBadRequest, "cart_empty"},
		{ErrRefundExceedsPaid, http.StatusConflict, "refund_exceeds_paid"},
		{ErrOrderNotRefundable, http.StatusConflict, "order_not_refundable"},
		{errors.New("db exploded"), http.StatusInternalServerError, "internal_error"},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		writeError(rec, c.err)
		if rec.Code != c.status {
			t.Errorf("writeError(%v) status = %d, want %d", c.err, rec.Code, c.status)
		}
		var body errorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("body is not JSON: %v", err)
		}
		if body.Code != c.code {
			t.Errorf("writeError(%v) code = %q, want %q", c.err, body.Code, c.code)
		}
	}

	// The 500 path: the generic body, and no driver text.
	rec := httptest.NewRecorder()
	writeError(rec, errors.New(`pq: relation "orders" does not exist`))
	if strings.Contains(rec.Body.String(), "relation") || strings.Contains(rec.Body.String(), "pq:") {
		t.Fatalf("driver text leaked to the client: %s", rec.Body.String())
	}
}
