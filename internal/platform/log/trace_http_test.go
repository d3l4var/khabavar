package log_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	khlog "github.com/khabavar/khabavar/internal/platform/log"
)

func TestTraceHeadersPreservesValidIDAndPropagatesContext(t *testing.T) {
	var seen string
	handler := khlog.TraceHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = khlog.TraceFrom(r.Context())
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("X-Trace-Id", "trace-abc-12345678")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if seen != "trace-abc-12345678" {
		t.Fatalf("context trace = %q", seen)
	}
	if got := rec.Header().Get("X-Trace-Id"); got != "trace-abc-12345678" {
		t.Fatalf("response header = %q", got)
	}
}

func TestTraceHeadersGeneratesWhenMissingOrInvalid(t *testing.T) {
	handler := khlog.TraceHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if khlog.TraceFrom(r.Context()) == "" {
			t.Error("context must carry a generated trace id")
		}
	}))
	for _, inbound := range []string{"", "short", "bad id with spaces", "x\tbad"} {
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		if inbound != "" {
			req.Header.Set("X-Trace-Id", inbound)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		got := rec.Header().Get("X-Trace-Id")
		if got == "" || got == inbound || len(got) < 8 {
			t.Fatalf("inbound %q: expected generated trace id, got %q", inbound, got)
		}
	}
}
