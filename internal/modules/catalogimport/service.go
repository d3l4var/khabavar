package catalogimport

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	khlog "github.com/khabavar/khabavar/internal/platform/log"
)

// Audit action names (IAM §7 sensitive categories: price changes are audited).
const (
	actionImportStarted   = "partner.import.started"
	actionPageCommitted   = "partner.import.page_committed"
	actionImportFailed    = "partner.import.failed"
	actionItemMapped      = "partner.import.item_mapped"
	actionProposalDecided = "partner.import.proposal_decided"
)

// AuditRecorder records a sensitive action (IAM §7); *audit.Recorder satisfies it.
type AuditRecorder interface {
	Record(ctx context.Context, actorType, actorID, action, entityType, entityID string, oldValues, newValues any, ip string) error
}

// PendingPrice is what the import module needs from the pricing module boundary to
// turn an approved proposal into a PENDING price record (never an approved one).
type PendingPrice struct {
	VariantID    string
	SellingPrice int64
	Currency     string
	ValidFrom    time.Time
	ValidUntil   *time.Time
}

// PriceResult is the created pending price record id plus any pricing warnings.
type PriceResult struct {
	PriceRecordID string
	Warnings      []string
}

// PriceRecorder is the pricing module boundary as the import module sees it. The
// composition root adapts *pricing.Service to it (no module-to-module import).
type PriceRecorder interface {
	CreatePendingPrice(ctx context.Context, p PendingPrice) (PriceResult, error)
}

// Service is the catalog import module boundary.
type Service struct {
	store   Store
	source  PartnerSource
	prices  PriceRecorder
	auditor AuditRecorder
	now     func() time.Time
}

// NewService wires the store and the producer partner adapter.
func NewService(store Store, source PartnerSource) *Service {
	return &Service{store: store, source: source, now: time.Now}
}

// SetPriceRecorder wires the pricing boundary (nil disables proposal approval).
func (s *Service) SetPriceRecorder(p PriceRecorder) { s.prices = p }

// SetAuditor wires the audit recorder (nil = no audit writes).
func (s *Service) SetAuditor(a AuditRecorder) { s.auditor = a }

// SetNow replaces the clock (tests).
func (s *Service) SetNow(f func() time.Time) {
	if f != nil {
		s.now = f
	}
}

func (s *Service) audit(ctx context.Context, actorID, action, entityType, entityID string, oldV, newV any) error {
	if s.auditor == nil {
		return nil
	}
	// NFR-14: carry the request correlation id into the audit payload (copy-on-write).
	if tid := khlog.TraceFrom(ctx); tid != "" {
		if m, ok := newV.(map[string]any); ok {
			merged := make(map[string]any, len(m)+1)
			for k, v := range m {
				merged[k] = v
			}
			merged["trace_id"] = tid
			newV = merged
		}
	}
	return s.auditor.Record(ctx, "ADMIN", actorID, action, entityType, entityID, oldV, newV, "")
}

// validatePageHeader checks the page-level contract invariants (§4.2, §4.3, §5). An
// invalid page is quarantined and never completes reconciliation.
func validatePageHeader(page *PartnerPage, expectedSnapshot, expectedInstance string, expectedPageSize int) error {
	if page == nil {
		return fmt.Errorf("%w: missing page", ErrInvalidPage)
	}
	if page.ContractVersion != ContractVersion {
		return fmt.Errorf("%w: unsupported contract_version", ErrInvalidPage)
	}
	if page.SourceSystem != SourceSystem {
		return fmt.Errorf("%w: unexpected source_system", ErrInvalidPage)
	}
	if !isCanonicalUUIDv4(page.SourceInstanceID) {
		return fmt.Errorf("%w: source_instance_id is not a canonical UUIDv4", ErrInvalidPage)
	}
	if expectedInstance != "" && page.SourceInstanceID != expectedInstance {
		return fmt.Errorf("%w: source_instance_id changed within a snapshot", ErrInvalidPage)
	}
	if len(page.SnapshotID) < 16 || len(page.SnapshotID) > 128 || !printableRe.MatchString(page.SnapshotID) {
		return fmt.Errorf("%w: snapshot_id is missing or invalid", ErrInvalidPage)
	}
	if expectedSnapshot != "" && page.SnapshotID != expectedSnapshot {
		return fmt.Errorf("%w: page belongs to a different snapshot", ErrInvalidPage)
	}
	if !page.IncludeInactive {
		return fmt.Errorf("%w: include_inactive must be true for reconciliation", ErrInvalidPage)
	}
	if page.PageSize < 1 || page.PageSize > MaxPageSize {
		return fmt.Errorf("%w: page_size is out of range", ErrInvalidPage)
	}
	if expectedPageSize > 0 && page.PageSize != expectedPageSize {
		return fmt.Errorf("%w: page_size changed within a snapshot", ErrInvalidPage)
	}
	if len(page.Items) > page.PageSize {
		return fmt.Errorf("%w: items exceed page_size", ErrInvalidPage)
	}
	gen, ok := parseUTCZ(page.GeneratedAt)
	if !ok {
		return fmt.Errorf("%w: generated_at is not an RFC 3339 UTC timestamp ending in Z", ErrInvalidPage)
	}
	exp, ok := parseUTCZ(page.ExpiresAt)
	if !ok {
		return fmt.Errorf("%w: expires_at is not an RFC 3339 UTC timestamp ending in Z", ErrInvalidPage)
	}
	if !exp.After(gen) {
		return fmt.Errorf("%w: expires_at is not after generated_at", ErrInvalidPage)
	}
	if page.HasMore {
		if page.NextCursor == nil || *page.NextCursor == "" || len(*page.NextCursor) > 4096 {
			return fmt.Errorf("%w: has_more requires a next_cursor", ErrInvalidPage)
		}
	} else if page.NextCursor != nil {
		return fmt.Errorf("%w: terminal page must have next_cursor = null", ErrInvalidPage)
	}
	return nil
}

// StartImport creates a new snapshot at the producer and imports its first page.
func (s *Service) StartImport(ctx context.Context, actorID string) (*Run, error) {
	if s.source == nil {
		return nil, ErrPartnerUnavailable
	}
	page, err := s.source.CreateSnapshot(ctx, SnapshotRequest{
		IncludeInactive: true,
		IdempotencyKey:  "imp-" + uuid.NewString(),
	})
	if err != nil {
		return nil, err
	}
	if err := validatePageHeader(page, "", "", 0); err != nil {
		return nil, err
	}
	run := &Run{
		SnapshotID:       page.SnapshotID,
		SourceInstanceID: page.SourceInstanceID,
		ContractVersion:  page.ContractVersion,
		IncludeInactive:  page.IncludeInactive,
		PageSize:         page.PageSize,
		State:            StateInProgress,
	}
	if err := s.store.CreateRun(ctx, run); err != nil {
		return nil, err
	}
	run, err = s.applyPage(ctx, run, page, 1, actorID)
	if err != nil {
		return nil, err
	}
	// audit_logs.entity_id is UUID; a snapshot id is text, so the run is identified by
	// entity_id NULL + snapshot_id inside new_values (never silent: audit errors surface).
	if err := s.audit(ctx, actorID, actionImportStarted, "catalog_import_run", "", nil,
		map[string]any{"snapshot_id": run.SnapshotID, "state": run.State, "items_imported": run.ItemsImported, "pages_committed": run.PagesCommitted}); err != nil {
		return nil, err
	}
	return run, nil
}

// ContinueImport fetches the next page from the last durably committed cursor and
// commits it atomically. A failed page leaves the cursor untouched, so a retry resumes
// the same page (§6).
func (s *Service) ContinueImport(ctx context.Context, snapshotID, actorID string) (*Run, error) {
	run, err := s.store.GetRun(ctx, snapshotID)
	if err != nil {
		return nil, err
	}
	switch run.State {
	case StateCompleted:
		return nil, ErrRunCompleted
	case StateFailed:
		return nil, ErrRunFailed
	}
	if run.LastCursor == nil {
		return nil, ErrRunNotContinuable
	}
	if s.source == nil {
		return nil, ErrPartnerUnavailable
	}
	nextPageNo := run.PagesCommitted + 1
	page, err := s.source.GetPage(ctx, snapshotID, *run.LastCursor)
	if err != nil {
		if errors.Is(err, ErrSnapshotExpired) {
			if _, merr := s.store.MarkRunFailed(ctx, snapshotID, "snapshot_expired"); merr != nil {
				return nil, merr
			}
			if aerr := s.audit(ctx, actorID, actionImportFailed, "catalog_import_run", "", nil,
				map[string]any{"snapshot_id": snapshotID, "error_code": "snapshot_expired", "page_no": nextPageNo}); aerr != nil {
				return nil, aerr
			}
			return nil, ErrSnapshotExpired
		}
		return nil, err
	}
	if err := validatePageHeader(page, snapshotID, run.SourceInstanceID, run.PageSize); err != nil {
		_ = s.store.AddPageQuarantine(ctx, snapshotID, nextPageNo, ReasonInvalidPage, err.Error())
		return nil, ErrInvalidPage
	}
	return s.applyPage(ctx, run, page, nextPageNo, actorID)
}

// applyPage validates items, quarantines invalid ones and commits the page atomically.
func (s *Service) applyPage(ctx context.Context, run *Run, page *PartnerPage, pageNo int, actorID string) (*Run, error) {
	if err := validatePageHeader(page, run.SnapshotID, run.SourceInstanceID, run.PageSize); err != nil {
		_ = s.store.AddPageQuarantine(ctx, run.SnapshotID, pageNo, ReasonInvalidPage, err.Error())
		return nil, ErrInvalidPage
	}
	valid := make([]ValidItem, 0, len(page.Items))
	quarantines := make([]QuarantineInput, 0)
	seen := make(map[string]bool, len(page.Items))
	tombstoned := 0

	for i := range page.Items {
		it := page.Items[i]
		key := it.SourceProductID + "\x00" + it.SourceProductUnitID
		if seen[key] {
			pid, puid := it.SourceProductID, it.SourceProductUnitID
			quarantines = append(quarantines, QuarantineInput{
				PageNo: pageNo, SourceProductID: &pid, SourceProductUnitID: &puid,
				ReasonCode: ReasonDuplicateID, ReasonDetail: "duplicate source identity within the page",
			})
			continue
		}
		seen[key] = true

		v, reason, detail := validateItem(it)
		if reason != "" {
			if len(detail) > 500 {
				detail = detail[:500]
			}
			var pid, puid *string
			if it.SourceProductID != "" {
				p := it.SourceProductID
				pid = &p
			}
			if it.SourceProductUnitID != "" {
				u := it.SourceProductUnitID
				puid = &u
			}
			quarantines = append(quarantines, QuarantineInput{
				PageNo: pageNo, SourceProductID: pid, SourceProductUnitID: puid,
				ReasonCode: reason, ReasonDetail: detail,
			})
			continue
		}
		if v.ItemState == ItemStateInactive {
			tombstoned++
		}
		valid = append(valid, v)
	}

	terminal := !page.HasMore
	state := StateInProgress
	var completedAt *time.Time
	if terminal {
		now := s.now().UTC()
		completedAt = &now
		if run.ItemsQuarantined+len(quarantines) > 0 {
			state = StateQuarantined
		} else {
			state = StateCompleted
		}
	}

	commit := PageCommit{
		SourceInstanceID: run.SourceInstanceID,
		PageNo:           pageNo,
		Items:            valid,
		Quarantines:      quarantines,
		State:            state,
		LastCursor:       page.NextCursor,
		ExpectedPages:    run.PagesCommitted,
		PagesCommitted:   pageNo,
		ItemsImported:    len(valid),
		ItemsQuarantined: len(quarantines),
		ItemsTombstoned:  tombstoned,
		CompletedAt:      completedAt,
	}
	updated, err := s.store.CommitPage(ctx, run.SnapshotID, commit)
	if err != nil {
		return nil, err
	}
	if err := s.audit(ctx, actorID, actionPageCommitted, "catalog_import_run", "", nil,
		map[string]any{
			"snapshot_id": run.SnapshotID, "page_no": pageNo, "state": updated.State,
			"items_imported": len(valid), "items_quarantined": len(quarantines), "items_tombstoned": tombstoned,
		}); err != nil {
		return nil, err
	}
	return updated, nil
}

// GetRun returns the current state of one import run.
func (s *Service) GetRun(ctx context.Context, snapshotID string) (*Run, error) {
	return s.store.GetRun(ctx, snapshotID)
}

// ListQuarantine returns the quarantine rows of one run.
func (s *Service) ListQuarantine(ctx context.Context, snapshotID string) ([]QuarantineRow, error) {
	if _, err := s.store.GetRun(ctx, snapshotID); err != nil {
		return nil, err
	}
	return s.store.ListQuarantine(ctx, snapshotID)
}

// ListSourceItems lists staged source items with provenance and mapping state.
func (s *Service) ListSourceItems(ctx context.Context, page, pageSize int) ([]SourceItem, int, error) {
	page, pageSize = normalizePage(page, pageSize)
	return s.store.ListSourceItems(ctx, page, pageSize)
}

// SetMapping attaches an operator-chosen variant to a source item (explicit, audited;
// never done automatically by the import).
func (s *Service) SetMapping(ctx context.Context, itemID, variantID, actorID string) (*SourceItem, error) {
	if actorID == "" {
		return nil, ErrActorRequired
	}
	if _, err := uuid.Parse(variantID); err != nil {
		return nil, ErrInvalidMapping
	}
	item, err := s.store.SetMapping(ctx, itemID, variantID, actorID)
	if err != nil {
		return nil, err
	}
	if err := s.audit(ctx, actorID, actionItemMapped, "catalog_source_item", item.ID, nil,
		map[string]any{"mapped_variant_id": variantID}); err != nil {
		return nil, err
	}
	return item, nil
}

// ListProposals lists price proposals, optionally filtered by status.
func (s *Service) ListProposals(ctx context.Context, status string, page, pageSize int) ([]Proposal, int, error) {
	switch status {
	case "", ProposalPending, ProposalApproved, ProposalRejected:
	default:
		return nil, 0, ErrInvalidFilter
	}
	page, pageSize = normalizePage(page, pageSize)
	return s.store.ListProposals(ctx, status, page, pageSize)
}

// DecideProposal records the operator decision on a PENDING proposal. Approving never
// publishes a price: it creates a PENDING price record through the pricing boundary,
// which still requires the pricing approval workflow (FR-A-16). Rejecting only marks
// the proposal.
func (s *Service) DecideProposal(ctx context.Context, proposalID, decision, note, actorID string) (*Proposal, error) {
	if actorID == "" {
		return nil, ErrActorRequired
	}
	proposal, err := s.store.GetProposal(ctx, proposalID)
	if err != nil {
		return nil, err
	}
	if proposal.Status != ProposalPending {
		return nil, ErrProposalDecided
	}

	switch decision {
	case DecisionReject:
		updated, err := s.store.DecideProposal(ctx, proposalID, ProposalRejected, "", "", actorID, note)
		if err != nil {
			return nil, err
		}
		if err := s.audit(ctx, actorID, actionProposalDecided, "catalog_price_proposal", proposalID,
			map[string]any{"status": ProposalPending}, map[string]any{"status": ProposalRejected}); err != nil {
			return nil, err
		}
		return updated, nil

	case DecisionApprove:
		item, err := s.store.GetSourceItem(ctx, proposal.SourceItemID)
		if err != nil {
			return nil, err
		}
		if item.MappedVariantID == nil || *item.MappedVariantID == "" {
			return nil, ErrProposalNotMapped
		}
		if s.prices == nil {
			return nil, ErrPriceRecording
		}
		// ادعای اتمیک پیش از ساخت price record تا دو تأیید هم‌زمان دو رکورد نسازند.
		if err := s.store.ClaimProposal(ctx, proposalID); err != nil {
			return nil, err
		}
		validFrom := s.now().UTC()
		if proposal.ValidFrom != nil {
			validFrom = *proposal.ValidFrom
		}
		res, err := s.prices.CreatePendingPrice(ctx, PendingPrice{
			VariantID:    *item.MappedVariantID,
			SellingPrice: proposal.ProposedAmountRial,
			Currency:     proposal.Currency,
			ValidFrom:    validFrom,
			ValidUntil:   proposal.ValidUntil,
		})
		if err != nil {
			_ = s.store.ReleaseProposalClaim(ctx, proposalID)
			if errors.Is(err, ErrNoValidCost) {
				return nil, ErrNoValidCost
			}
			return nil, fmt.Errorf("%w: %v", ErrPriceRecording, err)
		}
		updated, err := s.store.DecideProposal(ctx, proposalID, ProposalApproved,
			*item.MappedVariantID, res.PriceRecordID, actorID, note)
		if err != nil {
			return nil, err
		}
		if err := s.audit(ctx, actorID, actionProposalDecided, "catalog_price_proposal", proposalID,
			map[string]any{"status": ProposalPending},
			map[string]any{
				"status": ProposalApproved, "price_record_id": res.PriceRecordID,
				"variant_id": *item.MappedVariantID, "warnings": res.Warnings,
			}); err != nil {
			return nil, err
		}
		return updated, nil

	default:
		return nil, ErrInvalidDecision
	}
}

func normalizePage(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	return page, pageSize
}
