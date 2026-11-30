// pagination.go is the single implementation of the contract's paging rule
// (api/openapi.yaml, «صفحه‌بندی»: page ≥ 1, page_size 1..100, default 20).
//
// It lives here because every module may depend on shared and on nothing else
// (SAD §۴.۲), and because the rule had four hand-rolled copies that disagreed:
// page_size=5000 answered 20 in one handler, 100 in another, 5000 in a third
// (an unbounded LIMIT), and 20 only because the caller forgot to pass it in a
// fourth. A list route whose page size is not the contract's page size is a
// contract defect, so the rule gets one home.
package shared

import (
	"net/http"
	"strconv"
)

const (
	// DefaultPageSize is the contract's default for every list route.
	DefaultPageSize = 20
	// MaxPageSize is the contract's ceiling. A larger request is not a larger
	// page; it is a request the contract does not describe.
	MaxPageSize = 100
)

// PageParams reads page and page_size from r and applies the contract's rule.
//
// A value that is not a number, or is below 1, falls back to the default: paging is
// not user input to be validated, it is a hint, and a read that could answer a legal
// page should not answer 400. A value above the ceiling is clamped to the ceiling
// rather than reset — the client asked for "as many as allowed", and 100 is that.
func PageParams(r *http.Request) (page, size int) {
	return PageParamsWith(r, DefaultPageSize)
}

// PageParamsWith is PageParams for a route whose documented default is not 20 —
// unified search defaults to 10. The ceiling is the same for every route.
func PageParamsWith(r *http.Request, def int) (page, size int) {
	page, size = 1, def
	if r == nil {
		return page, size
	}
	q := r.URL.Query()
	if n, err := strconv.Atoi(q.Get("page")); err == nil && n > 0 {
		page = n
	}
	if n, err := strconv.Atoi(q.Get("page_size")); err == nil && n >= 1 {
		if n > MaxPageSize {
			n = MaxPageSize
		}
		size = n
	}
	return page, size
}
