package commerce

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestReturnErrMapping pins the status and code each return error becomes. The panel branches on
// these, and the default arm must still route through writeError so an unmapped error is a 500
// with a generic body rather than a leaked message.
func TestReturnErrMapping(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{ErrReturnNotFound, http.StatusNotFound, "return_not_found"},
		{ErrReturnTransition, http.StatusConflict, "invalid_return_transition"},
		{ErrRefundAmountInvalid, http.StatusBadRequest, "invalid_amount"},
		{ErrReturnDecisionNote, http.StatusBadRequest, "decision_note_required"},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		returnErr(rec, c.err)
		if rec.Code != c.status {
			t.Errorf("returnErr(%v) status = %d, want %d", c.err, rec.Code, c.status)
		}
		var body errorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("body is not JSON: %v", err)
		}
		if body.Code != c.code {
			t.Errorf("returnErr(%v) code = %q, want %q", c.err, body.Code, c.code)
		}
	}

	// The default arm: an unmapped error is not a 400.
	rec := httptest.NewRecorder()
	returnErr(rec, errors.New("something else"))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("default arm = %d, want 500", rec.Code)
	}
}

// TestHashRequest: the idempotency hash must ignore JSON formatting (a client that pretty-prints
// the same body is still the same request) and must still hash a body that is not JSON.
func TestHashRequest(t *testing.T) {
	a := HashRequest([]byte(`{"a":1,"b":2}`))
	b := HashRequest([]byte(`{ "b": 2, "a": 1 }`))
	if a != b {
		t.Fatalf("key order changed the hash: %s vs %s", a, b)
	}
	if HashRequest([]byte(`{"a":2,"b":2}`)) == a {
		t.Fatal("different bodies must hash differently")
	}
	notJSON := HashRequest([]byte("not json"))
	if notJSON == "" || notJSON == a {
		t.Fatalf("a non-JSON body must still hash: %q", notJSON)
	}
}

// TestRecorderWrite covers the small writer the idempotency middleware wraps handlers with: a
// handler that writes without calling WriteHeader must still be recorded as a 200.
func TestRecorderWrite(t *testing.T) {
	rec := httptest.NewRecorder()
	r := &recorder{ResponseWriter: rec}
	n, err := r.Write([]byte("hello"))
	if err != nil || n != 5 {
		t.Fatalf("Write = %d/%v", n, err)
	}
	if r.status != http.StatusOK {
		t.Fatalf("status = %d, want 200", r.status)
	}
	if r.body.String() != "hello" {
		t.Fatalf("captured body = %q", r.body.String())
	}

	// An explicit status is preserved.
	r2 := &recorder{ResponseWriter: httptest.NewRecorder()}
	r2.WriteHeader(http.StatusCreated)
	_, _ = r2.Write([]byte("x"))
	if r2.status != http.StatusCreated {
		t.Fatalf("status = %d, want 201", r2.status)
	}
}

// TestZarinpalClientUsesInjectedClient: a gateway built with its own client must use it, so a
// deployment can set timeouts and proxies once instead of per call.
func TestZarinpalClientUsesInjectedClient(t *testing.T) {
	injected := &http.Client{Timeout: 3 * time.Second}
	gw := ZarinpalGateway{Client: injected}
	if gw.client() != injected {
		t.Fatal("the injected client must be used")
	}
	if (ZarinpalGateway{}).client() == nil {
		t.Fatal("the default client must exist")
	}
}
