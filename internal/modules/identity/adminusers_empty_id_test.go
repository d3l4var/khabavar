package identity

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestUpdateAdminUserEmptyID: an empty id used to reach the store and come back as a 500, which
// is a lie about what happened — the request was malformed, not the server broken.
func TestUpdateAdminUserEmptyID(t *testing.T) {
	rec := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPatch, "/api/v1/admin/users/", nil)
	r.SetPathValue("id", "")

	UpdateAdminUserHandler(nil)(rec, r)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty id = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if body := rec.Body.String(); !strings.Contains(body, "invalid_id") {
		t.Fatalf("body = %s, want code invalid_id", body)
	}
}
