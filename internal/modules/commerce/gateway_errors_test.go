package commerce

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestZarinpal_ErrorResponses covers the three ways the provider call fails that the happy-path
// tests never reach: a 5xx, a body that is not JSON, and a host that is not there. Each must be
// an error the caller can log — never a silent "not paid", which would leave a paid order open.
func TestZarinpal_ErrorResponses(t *testing.T) {
	// A 5xx: the message carries the status and a truncated body, so an operator can see what
	// the provider said without a 40-line log line.
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(strings.Repeat("x", 400)))
	}))
	defer failing.Close()

	gw := ZarinpalGateway{BaseURL: failing.URL, StartURL: failing.URL + "/start/"}
	_, err := gw.Start(context.Background(), StartPayment{Amount: 1000})
	if err == nil {
		t.Fatal("a 500 from the provider must be an error")
	}
	if !strings.Contains(err.Error(), "gateway 500") {
		t.Fatalf("err = %v, want the status in the message", err)
	}
	if len(err.Error()) > 400 {
		t.Fatalf("the body was not truncated: %d chars", len(err.Error()))
	}

	// A 200 that is not JSON: decode fails, and that is an error rather than an empty result.
	notJSON := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("not json at all"))
	}))
	defer notJSON.Close()
	gw2 := ZarinpalGateway{BaseURL: notJSON.URL}
	if _, err := gw2.Verify(context.Background(), VerifyPayment{Authority: "AUTH", Amount: 1}); err == nil {
		t.Fatal("a non-JSON body must be an error")
	}

	// A host that refuses the connection.
	gw3 := ZarinpalGateway{BaseURL: "http://127.0.0.1:1"}
	if _, err := gw3.Start(context.Background(), StartPayment{Amount: 1}); err == nil {
		t.Fatal("an unreachable gateway must be an error")
	}
}
