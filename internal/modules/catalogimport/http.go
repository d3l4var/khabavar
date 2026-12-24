package catalogimport

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/khabavar/khabavar/internal/modules/shared"
	khlog "github.com/khabavar/khabavar/internal/platform/log"
)

// Handlers expose the partner-catalog admin surface (all behind apiMux.admin with
// permission checks; see cmd/khabavar/routes.go adminPermissions).

// maxAdminBodyBytes bounds JSON bodies on the catalog-import admin mutations
// (KEY-SEC-001 §7.3 oversized-payload input; they only carry a UUID and a short note).
const maxAdminBodyBytes = 16 << 10

func decodeAdminBody(w http.ResponseWriter, r *http.Request, dst any) (int, string) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAdminBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return http.StatusRequestEntityTooLarge, "payload too large"
		}
		return http.StatusBadRequest, "invalid JSON body"
	}
	return 0, ""
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, r *http.Request, status int, code, msg string) {
	body := map[string]string{"error": msg, "code": code}
	if tid := khlog.TraceFrom(r.Context()); tid != "" {
		body["trace_id"] = tid
	}
	writeJSON(w, status, body)
}

// writeImportErr maps module sentinel errors to HTTP responses.
func writeImportErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrRunNotFound):
		writeErr(w, r, http.StatusNotFound, "run_not_found", "import run not found")
	case errors.Is(err, ErrProposalNotFound):
		writeErr(w, r, http.StatusNotFound, "proposal_not_found", "price proposal not found")
	case errors.Is(err, ErrItemNotFound):
		writeErr(w, r, http.StatusNotFound, "item_not_found", "source item not found")
	case errors.Is(err, ErrVariantNotFound):
		writeErr(w, r, http.StatusNotFound, "variant_not_found", "mapped variant not found")
	case errors.Is(err, ErrInvalidPage):
		writeErr(w, r, http.StatusUnprocessableEntity, "invalid_page", "snapshot page failed contract validation and was quarantined")
	case errors.Is(err, ErrInvalidDecision):
		writeErr(w, r, http.StatusBadRequest, "invalid_decision", "decision must be approve or reject")
	case errors.Is(err, ErrInvalidMapping):
		writeErr(w, r, http.StatusBadRequest, "invalid_mapping", "variant_id must be a valid UUID")
	case errors.Is(err, ErrInvalidFilter):
		writeErr(w, r, http.StatusBadRequest, "invalid_filter", "status must be empty, PENDING, APPROVED or REJECTED")
	case errors.Is(err, ErrRunCompleted):
		writeErr(w, r, http.StatusConflict, "run_completed", "import run already completed")
	case errors.Is(err, ErrRunFailed):
		writeErr(w, r, http.StatusConflict, "run_failed", "import run failed; start a new snapshot")
	case errors.Is(err, ErrRunExists):
		writeErr(w, r, http.StatusConflict, "run_exists", "an import run for this snapshot already exists")
	case errors.Is(err, ErrRunNotContinuable):
		writeErr(w, r, http.StatusConflict, "run_not_continuable", "import run has no cursor to continue")
	case errors.Is(err, ErrRunConflict):
		writeErr(w, r, http.StatusConflict, "run_conflict", "import run was advanced by another request; reload its state and retry")
	case errors.Is(err, ErrSnapshotExpired):
		writeErr(w, r, http.StatusConflict, "snapshot_expired", "partner snapshot expired; start a new import")
	case errors.Is(err, ErrProposalDecided):
		writeErr(w, r, http.StatusConflict, "proposal_decided", "price proposal already decided")
	case errors.Is(err, ErrProposalInProgress):
		writeErr(w, r, http.StatusConflict, "proposal_in_progress", "price proposal is being decided by another request")
	case errors.Is(err, ErrProposalNotMapped):
		writeErr(w, r, http.StatusConflict, "proposal_not_mapped", "source item is not mapped to a variant")
	case errors.Is(err, ErrNoValidCost):
		writeErr(w, r, http.StatusConflict, "no_valid_cost", "variant has no currently-valid cost record")
	case errors.Is(err, ErrPartnerRateLimited):
		writeErr(w, r, http.StatusTooManyRequests, "partner_rate_limited", "partner rate limit exceeded; retry later")
	case errors.Is(err, ErrPartnerUnauthorized):
		writeErr(w, r, http.StatusBadGateway, "partner_auth_failed", "partner rejected the configured credential")
	case errors.Is(err, ErrPartnerNotFound):
		writeErr(w, r, http.StatusBadGateway, "partner_not_found", "partner resource not found")
	case errors.Is(err, ErrPartnerUnavailable):
		writeErr(w, r, http.StatusBadGateway, "partner_unavailable", "partner API is unavailable")
	case errors.Is(err, ErrActorRequired):
		writeErr(w, r, http.StatusUnauthorized, "unauthorized", "authenticated actor is required")
	case errors.Is(err, ErrPriceRecording):
		writeErr(w, r, http.StatusInternalServerError, "price_recording_failed", "could not record pending price")
	default:
		writeErr(w, r, http.StatusInternalServerError, "internal_error", "internal error")
	}
}

// queryPageSize reads page and page_size from the query string.
func queryPageSize(r *http.Request) (int, int) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	pageSize, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
	return normalizePage(page, pageSize)
}

// StartImportHandler handles POST /api/v1/admin/partner-catalog/imports.
func StartImportHandler(svc *Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		run, err := svc.StartImport(r.Context(), shared.ActorID(r.Context()))
		if err != nil {
			writeImportErr(w, r, err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"data": run})
	}
}

// ContinueImportHandler handles POST /api/v1/admin/partner-catalog/imports/{snapshotId}/continue.
func ContinueImportHandler(svc *Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		run, err := svc.ContinueImport(r.Context(), r.PathValue("snapshotId"), shared.ActorID(r.Context()))
		if err != nil {
			writeImportErr(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"data": run})
	}
}

// GetImportHandler handles GET /api/v1/admin/partner-catalog/imports/{snapshotId}.
func GetImportHandler(svc *Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		run, err := svc.GetRun(r.Context(), r.PathValue("snapshotId"))
		if err != nil {
			writeImportErr(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"data": run})
	}
}

// ListQuarantineHandler handles GET /api/v1/admin/partner-catalog/imports/{snapshotId}/quarantine.
func ListQuarantineHandler(svc *Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rows, err := svc.ListQuarantine(r.Context(), r.PathValue("snapshotId"))
		if err != nil {
			writeImportErr(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"data": rows})
	}
}

// ListSourceItemsHandler handles GET /api/v1/admin/partner-catalog/source-items.
func ListSourceItemsHandler(svc *Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		page, pageSize := queryPageSize(r)
		items, total, err := svc.ListSourceItems(r.Context(), page, pageSize)
		if err != nil {
			writeImportErr(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"data": items,
			"meta": map[string]any{"page": page, "page_size": pageSize, "total": total},
		})
	}
}

// SetMappingHandler handles PATCH /api/v1/admin/partner-catalog/source-items/{id}/mapping.
func SetMappingHandler(svc *Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			VariantID string `json:"variant_id"`
		}
		if status, msg := decodeAdminBody(w, r, &body); status != 0 {
			code := "invalid_body"
			if status == http.StatusRequestEntityTooLarge {
				code = "payload_too_large"
			}
			writeErr(w, r, status, code, msg)
			return
		}
		item, err := svc.SetMapping(r.Context(), r.PathValue("id"), body.VariantID, shared.ActorID(r.Context()))
		if err != nil {
			writeImportErr(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"data": item})
	}
}

// ListProposalsHandler handles GET /api/v1/admin/partner-catalog/proposals.
func ListProposalsHandler(svc *Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		page, pageSize := queryPageSize(r)
		status := r.URL.Query().Get("status")
		rows, total, err := svc.ListProposals(r.Context(), status, page, pageSize)
		if err != nil {
			writeImportErr(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"data": rows,
			"meta": map[string]any{"page": page, "page_size": pageSize, "total": total},
		})
	}
}

// DecideProposalHandler handles POST /api/v1/admin/partner-catalog/proposals/{id}/decision.
func DecideProposalHandler(svc *Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Decision string `json:"decision"`
			Note     string `json:"note"`
		}
		if status, msg := decodeAdminBody(w, r, &body); status != 0 {
			code := "invalid_body"
			if status == http.StatusRequestEntityTooLarge {
				code = "payload_too_large"
			}
			writeErr(w, r, status, code, msg)
			return
		}
		proposal, err := svc.DecideProposal(r.Context(), r.PathValue("id"), body.Decision, body.Note, shared.ActorID(r.Context()))
		if err != nil {
			writeImportErr(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"data": proposal})
	}
}
