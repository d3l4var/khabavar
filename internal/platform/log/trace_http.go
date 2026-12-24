package log

import (
	"net/http"
	"regexp"

	"github.com/google/uuid"
)

var traceIDRe = regexp.MustCompile(`^[!-~]{8,64}$`)

// TraceHeaders gives every request a correlation id (NFR-14): a valid inbound
// X-Trace-Id is reused, otherwise a UUID is generated; the id is stored in the
// request context (WithTrace) and echoed as X-Trace-Id on the response. The id is
// not a secret and carries no payload, so it is safe in logs, audit and headers.
func TraceHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Trace-Id")
		if !traceIDRe.MatchString(id) {
			id = uuid.NewString()
		}
		w.Header().Set("X-Trace-Id", id)
		next.ServeHTTP(w, r.WithContext(WithTrace(r.Context(), id)))
	})
}
