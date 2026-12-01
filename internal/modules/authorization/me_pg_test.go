// me_pg_test.go proves GET /api/v1/admin/me answers with exactly the set the guard would
// check: the same join, the same ACTIVE gate, and a suspended account holding nothing.
package authorization_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/khabavar/khabavar/internal/modules/authorization"
	"github.com/khabavar/khabavar/internal/platform/testpg"
	"github.com/khabavar/khabavar/migrations"
)

func TestPG_MeHandlerReturnsHeldPermissions(t *testing.T) {
	pool, cleanup := testpg.Setup(t)
	t.Cleanup(cleanup)
	ctx := context.Background()
	if err := migrations.ApplyAll(ctx, pool, nil); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	must := func(err error, what string) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	var roleID, viewID, refundID string
	must(pool.QueryRow(ctx, `INSERT INTO roles (code, name) VALUES ('REVIEWER','بازبین') RETURNING id`).Scan(&roleID), "insert role")
	must(pool.QueryRow(ctx, `INSERT INTO permissions (code, resource, action) VALUES ('content.article.review','content','review') RETURNING id`).Scan(&viewID), "insert review perm")
	must(pool.QueryRow(ctx, `INSERT INTO permissions (code, resource, action) VALUES ('order.refund.approve','commerce','refund') RETURNING id`).Scan(&refundID), "insert refund perm")
	_, err := pool.Exec(ctx, `INSERT INTO role_permissions (role_id, permission_id) VALUES ($1,$2)`, roleID, viewID)
	must(err, "grant review")

	activeID := uuid.NewString()
	suspendedID := uuid.NewString()
	_, err = pool.Exec(ctx, `INSERT INTO admin_users (id, email, full_name, status) VALUES ($1,'me@x.ir','Me','ACTIVE')`, activeID)
	must(err, "insert active")
	_, err = pool.Exec(ctx, `INSERT INTO admin_users (id, email, full_name, status) VALUES ($1,'off@x.ir','Off','SUSPENDED')`, suspendedID)
	must(err, "insert suspended")
	_, err = pool.Exec(ctx, `INSERT INTO admin_user_roles (admin_user_id, role_id) VALUES ($1,$2)`, activeID, roleID)
	must(err, "assign active")
	_, err = pool.Exec(ctx, `INSERT INTO admin_user_roles (admin_user_id, role_id) VALUES ($1,$2)`, suspendedID, roleID)
	must(err, "assign suspended")

	chk := authorization.NewDBChecker(pool)

	// The lister and the checker must agree: a code the menu shows is a code the guard allows.
	perms, err := chk.Permissions(ctx, activeID)
	if err != nil {
		t.Fatalf("Permissions: %v", err)
	}
	if len(perms) != 1 || perms[0] != "content.article.review" {
		t.Fatalf("permissions = %v, want [content.article.review]", perms)
	}
	ok, err := chk.HasPermission(ctx, activeID, perms[0])
	if err != nil || !ok {
		t.Fatalf("HasPermission(%s) = %v, %v — the menu and the guard disagree", perms[0], ok, err)
	}
	if ok, _ := chk.HasPermission(ctx, activeID, "order.refund.approve"); ok {
		t.Fatal("the reviewer must not hold order.refund.approve")
	}

	// Suspended staff hold nothing, and the route says so rather than erroring.
	if p, err := chk.Permissions(ctx, suspendedID); err != nil || len(p) != 0 {
		t.Fatalf("suspended permissions = %v (%v), want empty", p, err)
	}
	// A malformed id is an empty set, never a 500.
	if p, err := chk.Permissions(ctx, "not-a-uuid"); err != nil || len(p) != 0 {
		t.Fatalf("bad uuid = %v (%v), want empty set", p, err)
	}

	// Through the handler: the identity comes from the context, so an anonymous call is a 401
	// even though the route is mounted at the authentication level.
	rec := httptest.NewRecorder()
	authorization.MeHandler(chk)(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/me", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous me = %d, want 401", rec.Code)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/me", nil)
	req = req.WithContext(authorization.WithAdminUserID(req.Context(), activeID))
	rec = httptest.NewRecorder()
	authorization.MeHandler(chk)(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("me = %d, body %s", rec.Code, rec.Body.String())
	}
	var body struct {
		AdminUserID string   `json:"admin_user_id"`
		Permissions []string `json:"permissions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.AdminUserID != activeID {
		t.Fatalf("admin_user_id = %q, want %q", body.AdminUserID, activeID)
	}
	if len(body.Permissions) != 1 || body.Permissions[0] != "content.article.review" {
		t.Fatalf("body permissions = %v", body.Permissions)
	}
}
