package main

import (
	"encoding/json"
	"net/http"
	"strings"
)

// jsonErrors converts the ServeMux's plain-text 404/405 into the JSON envelope every other
// response uses. A client that always parses JSON otherwise gets a parse error on exactly the
// responses it most needs to branch on (wrong method, unknown path).
//
// It must NOT touch a 404 a handler wrote on purpose. The mux answers text/plain; every module
// handler sets application/json before WriteHeader, so the content type is the discriminator.
// Without that check this wrapper silently rewrote every module's specific code — a detach on
// an already-removed product media answered `not_found` instead of `product_media_not_found`,
// which is exactly the code a client branches on. Found by driving DELETE twice through the
// real server; no unit test could see it, because the handler was correct.
func jsonErrors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(&jsonErrorWriter{ResponseWriter: w}, r)
	})
}

type jsonErrorWriter struct {
	http.ResponseWriter
	replaced bool
}

func (w *jsonErrorWriter) WriteHeader(code int) {
	if (code == http.StatusNotFound || code == http.StatusMethodNotAllowed) &&
		!strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		// The mux has not written a body yet; take over the response.
		w.replaced = true
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Del("X-Content-Type-Options")
		w.ResponseWriter.WriteHeader(code)
		msg, name := "not found", "not_found"
		if code == http.StatusMethodNotAllowed {
			msg, name = "method not allowed", "method_not_allowed"
		}
		_ = json.NewEncoder(w.ResponseWriter).Encode(map[string]string{"error": msg, "code": name})
		return
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *jsonErrorWriter) Write(b []byte) (int, error) {
	if w.replaced {
		// Swallow the mux's plain-text body; the JSON envelope is already written.
		return len(b), nil
	}
	return w.ResponseWriter.Write(b)
}
