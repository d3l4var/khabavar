package main

import (
	"context"
	"net/http"
	"testing"
)

// TestBareProductsRouteIsMounted: GET /api/v1/products is the canonical list. It did not exist,
// so every client that tried the REST convention got a 404 while /products/search answered fine.
//
// The route sits next to /products/{id} and /products/search, which is exactly the shape ServeMux
// panics on when two patterns are ambiguous — so mounting the whole table here also proves the
// three coexist. The handler is exercised by the catalog package tests and by a live check; this
// test is about the route table.
func TestBareProductsRouteIsMounted(t *testing.T) {
	mux := http.NewServeMux()
	api := newAPIMux(mux, newAdminGuard(nil, denyAllChecker{}, nil), func(context.Context, string) (string, string, bool) { return "", "", false })

	// Panics on a conflicting pattern, so this is also the startup smoke check for the new route.
	mountRoutes(api, services{})

	access, ok := api.mounted["GET /api/v1/products"]
	if !ok {
		t.Fatal("GET /api/v1/products is not mounted")
	}
	// apiMux.public records an empty string; a permission code means it is not public.
	if access != "" {
		t.Fatalf("the bare list must be public, but it is mounted behind %q", access)
	}
}
