// me.go answers "who am I and what may I do" for the signed-in staff member.
//
// Why it exists: the panel has to hide the navigation items an operator cannot use, and the
// project's rule is that the panel decides no permissions itself — the seed is the single
// source of truth. Without this route the panel could only guess (render everything and let
// each screen collect its own 403), which is how a 15-item flat menu turns into a wall of
// errors for a reviewer who holds three permissions. The route returns exactly what the
// checker would answer, from the same join, so the menu and the guard cannot disagree.
package authorization

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
)

// PermissionLister resolves every permission code an admin user currently holds.
type PermissionLister interface {
	Permissions(ctx context.Context, adminUserID string) ([]string, error)
}

// permissionsSQL is the same join as hasPermissionSQL, without the single-code filter: the
// menu needs the whole set in one round trip rather than 24 calls.
const permissionsSQL = `
SELECT p.code
  FROM admin_users au
  JOIN admin_user_roles aur ON aur.admin_user_id = au.id
  JOIN role_permissions rp  ON rp.role_id = aur.role_id
  JOIN permissions p        ON p.id = rp.permission_id
 WHERE au.id = $1::uuid
   AND au.status = 'ACTIVE'
 ORDER BY p.code`

// Permissions returns the codes the admin user holds, sorted. A suspended account holds
// none, exactly as HasPermission reports. A malformed id is an empty set, not an error.
func (c *DBChecker) Permissions(ctx context.Context, adminUserID string) ([]string, error) {
	out := []string{}
	if _, err := uuid.Parse(adminUserID); err != nil {
		return out, nil
	}
	rows, err := c.q.Query(ctx, permissionsSQL, adminUserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, err
		}
		out = append(out, code)
	}
	return out, rows.Err()
}

// MeHandler serves GET /api/v1/admin/me. It is mounted at the "authenticated" level: any
// signed-in staff member may ask what they hold, which is the one question a permission
// check cannot answer for itself.
func MeHandler(l PermissionLister) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid := AdminUserID(r.Context())
		if uid == "" {
			writeAuthErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if l == nil {
			writeAuthErr(w, http.StatusInternalServerError, "internal_error")
			return
		}
		perms, err := l.Permissions(r.Context(), uid)
		if err != nil {
			// A checker error must fail closed, like Require does: no permission list means
			// the panel cannot safely render anything, so it must not get an empty 200.
			writeAuthErr(w, http.StatusInternalServerError, "internal_error")
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"admin_user_id": uid,
			"permissions":   perms,
		})
	}
}
