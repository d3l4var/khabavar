package shared

import (
	"net/http/httptest"
	"testing"
)

// TestPageParams pins the contract's rule, including the four answers the
// hand-rolled copies used to give for page_size=5000 (20, 100, 5000, error).
func TestPageParams(t *testing.T) {
	cases := []struct {
		name     string
		query    string
		wantPage int
		wantSize int
	}{
		{"no query", "", 1, 20},
		{"explicit", "?page=3&page_size=50", 3, 50},
		{"page zero", "?page=0", 1, 20},
		{"page negative", "?page=-5", 1, 20},
		{"page not a number", "?page=abc", 1, 20},
		{"size zero", "?page_size=0", 1, 20},
		{"size negative", "?page_size=-1", 1, 20},
		{"size over the ceiling", "?page_size=5000", 1, 100},
		{"size at the ceiling", "?page_size=100", 1, 100},
		{"size one", "?page_size=1", 1, 1},
		{"size not a number", "?page_size=xyz", 1, 20},
		{"size fractional", "?page_size=2.5", 1, 20},
		{"both nonsense", "?page=abc&page_size=xyz", 1, 20},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/list"+c.query, nil)
			page, size := PageParams(r)
			if page != c.wantPage || size != c.wantSize {
				t.Fatalf("PageParams(%q) = %d,%d want %d,%d", c.query, page, size, c.wantPage, c.wantSize)
			}
		})
	}
}

// TestPageParamsWithDefault: a route that documents a different default keeps it,
// but the ceiling is not negotiable.
func TestPageParamsWithDefault(t *testing.T) {
	r := httptest.NewRequest("GET", "/search", nil)
	if page, size := PageParamsWith(r, 10); page != 1 || size != 10 {
		t.Fatalf("default = %d,%d want 1,10", page, size)
	}
	r = httptest.NewRequest("GET", "/search?page=2&page_size=15", nil)
	if page, size := PageParamsWith(r, 10); page != 2 || size != 15 {
		t.Fatalf("explicit = %d,%d want 2,15", page, size)
	}
	r = httptest.NewRequest("GET", "/search?page_size=5000", nil)
	if page, size := PageParamsWith(r, 10); page != 1 || size != 100 {
		t.Fatalf("over the ceiling = %d,%d want 1,100", page, size)
	}
}

// TestPageParamsNilRequest: a nil request must not panic. The helper is called from
// handlers, and a panic there is a 500 that reads as a product bug.
func TestPageParamsNilRequest(t *testing.T) {
	if page, size := PageParams(nil); page != 1 || size != DefaultPageSize {
		t.Fatalf("nil request = %d,%d", page, size)
	}
}
