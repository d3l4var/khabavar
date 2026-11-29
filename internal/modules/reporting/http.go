package reporting

import (
	"encoding/json"
	"net/http"
)

// DashboardHandler serves GET /api/v1/admin/reports/dashboard.
//
// Behind reports.view (routes.go). The numbers are shop-wide, so the permission is the coarse one;
// reports.financial.view guards the per-variant economics that reveal margin.
func DashboardHandler(svc *Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		d, err := svc.Dashboard(r.Context())
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "dashboard unavailable", "code": "dashboard_failed"})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": d})
	}
}
