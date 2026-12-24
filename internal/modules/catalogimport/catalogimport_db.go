package catalogimport

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store is the persistence boundary of the catalog import module.
type Store interface {
	CreateRun(ctx context.Context, run *Run) error
	GetRun(ctx context.Context, snapshotID string) (*Run, error)
	CommitPage(ctx context.Context, snapshotID string, c PageCommit) (*Run, error)
	AddPageQuarantine(ctx context.Context, snapshotID string, pageNo int, reasonCode, detail string) error
	MarkRunFailed(ctx context.Context, snapshotID, code string) (*Run, error)
	GetSourceItem(ctx context.Context, id string) (*SourceItem, error)
	ListSourceItems(ctx context.Context, page, pageSize int) ([]SourceItem, int, error)
	SetMapping(ctx context.Context, itemID, variantID, actorID string) (*SourceItem, error)
	ListProposals(ctx context.Context, status string, page, pageSize int) ([]Proposal, int, error)
	GetProposal(ctx context.Context, id string) (*Proposal, error)
	ClaimProposal(ctx context.Context, id string) error
	ReleaseProposalClaim(ctx context.Context, id string) error
	DecideProposal(ctx context.Context, id, status, variantID, priceRecordID, actorID, note string) (*Proposal, error)
	ListQuarantine(ctx context.Context, snapshotID string) ([]QuarantineRow, error)
}

// DBStore is the Postgres implementation of Store.
type DBStore struct {
	pool *pgxpool.Pool
}

// NewDBStore wraps a pgx pool.
func NewDBStore(pool *pgxpool.Pool) *DBStore { return &DBStore{pool: pool} }

const runCols = `snapshot_id, source_instance_id::text, contract_version, include_inactive, page_size,
	state, last_cursor, pages_committed, items_imported, items_quarantined, items_tombstoned,
	last_error_code, started_at, updated_at, completed_at`

func scanRun(row pgx.Row) (*Run, error) {
	var r Run
	if err := row.Scan(&r.SnapshotID, &r.SourceInstanceID, &r.ContractVersion, &r.IncludeInactive,
		&r.PageSize, &r.State, &r.LastCursor, &r.PagesCommitted, &r.ItemsImported,
		&r.ItemsQuarantined, &r.ItemsTombstoned, &r.LastErrorCode, &r.StartedAt, &r.UpdatedAt,
		&r.CompletedAt); err != nil {
		return nil, err
	}
	return &r, nil
}

const sourceItemCols = `id::text, source_system, source_instance_id::text, source_product_id,
	source_product_unit_id, source_unit_id, sku, product_name, unit_name, item_state,
	factor_numerator, factor_denominator, price_status, price_amount_rial, price_valid_from,
	price_valid_until, source_updated_at, deactivated_at, last_snapshot_id, mapped_variant_id::text,
	mapped_by::text, mapped_at, first_seen_at, last_seen_at, updated_at`

func scanSourceItem(row pgx.Row) (*SourceItem, error) {
	var it SourceItem
	if err := row.Scan(&it.ID, &it.SourceSystem, &it.SourceInstanceID, &it.SourceProductID,
		&it.SourceProductUnitID, &it.SourceUnitID, &it.SKU, &it.ProductName, &it.UnitName,
		&it.ItemState, &it.FactorNumerator, &it.FactorDenominator, &it.PriceStatus,
		&it.PriceAmountRial, &it.PriceValidFrom, &it.PriceValidUntil, &it.SourceUpdatedAt,
		&it.DeactivatedAt, &it.LastSnapshotID, &it.MappedVariantID, &it.MappedBy, &it.MappedAt,
		&it.FirstSeenAt, &it.LastSeenAt, &it.UpdatedAt); err != nil {
		return nil, err
	}
	return &it, nil
}

const proposalCols = `id::text, source_item_id::text, snapshot_id, variant_id::text,
	proposed_amount_rial, currency, valid_from, valid_until, status, price_record_id::text,
	decided_by::text, decided_at, decision_note, approval_claimed_at, created_at`

func scanProposal(row pgx.Row) (*Proposal, error) {
	var p Proposal
	if err := row.Scan(&p.ID, &p.SourceItemID, &p.SnapshotID, &p.VariantID, &p.ProposedAmountRial,
		&p.Currency, &p.ValidFrom, &p.ValidUntil, &p.Status, &p.PriceRecordID, &p.DecidedBy,
		&p.DecidedAt, &p.DecisionNote, &p.ApprovalClaimedAt, &p.CreatedAt); err != nil {
		return nil, err
	}
	return &p, nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}

// CreateRun inserts a new import run; a duplicate snapshot id maps to ErrRunExists.
func (s *DBStore) CreateRun(ctx context.Context, run *Run) error {
	row := s.pool.QueryRow(ctx,
		`INSERT INTO catalog_import_runs
		   (snapshot_id, source_instance_id, contract_version, include_inactive, page_size, state)
		 VALUES ($1, $2::uuid, $3, $4, $5, $6)
		 RETURNING `+runCols,
		run.SnapshotID, run.SourceInstanceID, run.ContractVersion, run.IncludeInactive,
		run.PageSize, run.State)
	created, err := scanRun(row)
	if err != nil {
		if isUniqueViolation(err) {
			return ErrRunExists
		}
		return fmt.Errorf("insert import run: %w", err)
	}
	*run = *created
	return nil
}

// GetRun loads one run by snapshot id.
func (s *DBStore) GetRun(ctx context.Context, snapshotID string) (*Run, error) {
	run, err := scanRun(s.pool.QueryRow(ctx,
		`SELECT `+runCols+` FROM catalog_import_runs WHERE snapshot_id = $1`, snapshotID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrRunNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get import run: %w", err)
	}
	return run, nil
}

// CommitPage stages one page atomically: items upsert, price proposals (priced active
// items only), quarantine rows and the run progress/cursor advance all commit or none
// do (§6). Replayed items/proposals/quarantines converge via unique constraints.
func (s *DBStore) CommitPage(ctx context.Context, snapshotID string, c PageCommit) (*Run, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin page commit: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	for _, it := range c.Items {
		var itemID string
		if err := tx.QueryRow(ctx,
			`INSERT INTO catalog_source_items
			   (source_system, source_instance_id, source_product_id, source_product_unit_id,
			    source_unit_id, sku, product_name, unit_name, item_state, factor_numerator,
			    factor_denominator, price_status, price_amount_rial, price_valid_from,
			    price_valid_until, source_updated_at, deactivated_at, last_snapshot_id)
			 VALUES ($1, $2::uuid, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)
			 ON CONFLICT (source_system, source_instance_id, source_product_id, source_product_unit_id)
			 DO UPDATE SET sku = EXCLUDED.sku,
			               product_name = EXCLUDED.product_name,
			               unit_name = EXCLUDED.unit_name,
			               item_state = EXCLUDED.item_state,
			               factor_numerator = EXCLUDED.factor_numerator,
			               factor_denominator = EXCLUDED.factor_denominator,
			               price_status = EXCLUDED.price_status,
			               price_amount_rial = EXCLUDED.price_amount_rial,
			               price_valid_from = EXCLUDED.price_valid_from,
			               price_valid_until = EXCLUDED.price_valid_until,
			               source_updated_at = EXCLUDED.source_updated_at,
			               deactivated_at = EXCLUDED.deactivated_at,
			               last_snapshot_id = EXCLUDED.last_snapshot_id,
			               last_seen_at = now(),
			               updated_at = now()
			 RETURNING id::text`,
			SourceSystem, c.SourceInstanceID, it.SourceProductID, it.SourceProductUnitID,
			it.SourceUnitID, it.SKU, it.ProductName, it.UnitName, it.ItemState,
			it.FactorNumerator, it.FactorDenominator, it.PriceStatus, it.PriceAmountRial,
			it.PriceValidFrom, it.PriceValidUntil, it.SourceUpdatedAt, it.DeactivatedAt,
			snapshotID).Scan(&itemID); err != nil {
			return nil, fmt.Errorf("upsert source item: %w", err)
		}
		// پیشنهاد قیمت فقط برای قلم active با قیمت priced؛ unpriced هرگز پیشنهاد
		// منتشرشدنی نمی‌سازد (§5).
		if it.ItemState == ItemStateActive && it.PriceStatus == PriceStatusPriced && it.PriceAmountRial != nil {
			if err := reconcilePriceProposal(ctx, tx, itemID, snapshotID, *it.PriceAmountRial, it.PriceValidFrom, it.PriceValidUntil); err != nil {
				return nil, fmt.Errorf("reconcile price proposal: %w", err)
			}
		} else {
			// FR-A-06: an item that is no longer priced (unpriced or tombstone) must not
			// leave a PENDING proposal behind that could be approved against stale data.
			if err := dropStalePendingProposal(ctx, tx, itemID); err != nil {
				return nil, fmt.Errorf("drop stale price proposal: %w", err)
			}
		}
	}

	for _, q := range c.Quarantines {
		if _, err := tx.Exec(ctx,
			`INSERT INTO catalog_import_quarantine
			   (snapshot_id, page_no, source_product_id, source_product_unit_id, reason_code, reason_detail)
			 VALUES ($1, $2, $3, $4, $5, $6)
			 ON CONFLICT DO NOTHING`,
			snapshotID, q.PageNo, q.SourceProductID, q.SourceProductUnitID,
			q.ReasonCode, q.ReasonDetail); err != nil {
			return nil, fmt.Errorf("insert quarantine: %w", err)
		}
	}

	run, err := scanRun(tx.QueryRow(ctx,
		`UPDATE catalog_import_runs
		    SET last_cursor = $2,
		        pages_committed = $3,
		        items_imported = items_imported + $4,
		        items_quarantined = items_quarantined + $5,
		        items_tombstoned = items_tombstoned + $6,
		        state = $7,
		        completed_at = $8,
		        last_error_code = NULL,
		        updated_at = now()
		  WHERE snapshot_id = $1 AND pages_committed = $9
		 RETURNING `+runCols,
		snapshotID, c.LastCursor, c.PagesCommitted, c.ItemsImported, c.ItemsQuarantined,
		c.ItemsTombstoned, c.State, c.CompletedAt, c.ExpectedPages))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// Either the run is missing or another request advanced it since the read.
			var exists bool
			if qerr := s.pool.QueryRow(ctx,
				`SELECT EXISTS (SELECT 1 FROM catalog_import_runs WHERE snapshot_id = $1)`, snapshotID).Scan(&exists); qerr == nil && exists {
				return nil, ErrRunConflict
			}
			return nil, ErrRunNotFound
		}
		return nil, fmt.Errorf("update import run: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit page: %w", err)
	}
	return run, nil
}

// dropStalePendingProposal removes the single PENDING proposal of an item whose
// source entry is no longer priced (unpriced active item or explicit tombstone).
// Decided proposals (APPROVED/REJECTED) and price records are never touched; if the
// source is priced again later, reconcilePriceProposal opens a fresh proposal.
func dropStalePendingProposal(ctx context.Context, tx pgx.Tx, itemID string) error {
	_, err := tx.Exec(ctx,
		`DELETE FROM catalog_price_proposals WHERE source_item_id = $1::uuid AND status = 'PENDING'`,
		itemID)
	return err
}

// reconcilePriceProposal keeps proposals aligned with the source across repeated
// snapshots (FR-A-14 / §6 reconciliation):
//   - an identical price already APPROVED or REJECTED is never re-proposed;
//   - a PENDING proposal follows the source when amount/validity changes (before this,
//     the partial unique index silently swallowed a new price while one was pending);
//   - when the source returns to an already-decided price, a stale PENDING proposal at a
//     different amount is dropped because it no longer reflects the source.
func reconcilePriceProposal(ctx context.Context, tx pgx.Tx, itemID, snapshotID string, amount int64, validFrom, validUntil *time.Time) error {
	var decidedSame int
	if err := tx.QueryRow(ctx,
		`SELECT COUNT(*) FROM catalog_price_proposals
		  WHERE source_item_id = $1::uuid
		    AND proposed_amount_rial = $2
		    AND valid_from IS NOT DISTINCT FROM $3
		    AND status IN ('APPROVED','REJECTED')`,
		itemID, amount, validFrom).Scan(&decidedSame); err != nil {
		return err
	}
	if decidedSame > 0 {
		_, err := tx.Exec(ctx,
			`DELETE FROM catalog_price_proposals
			  WHERE source_item_id = $1::uuid AND status = 'PENDING'
			    AND (proposed_amount_rial IS DISTINCT FROM $2 OR valid_from IS DISTINCT FROM $3)`,
			itemID, amount, validFrom)
		return err
	}
	_, err := tx.Exec(ctx,
		`INSERT INTO catalog_price_proposals
		   (source_item_id, snapshot_id, proposed_amount_rial, currency, valid_from, valid_until)
		 VALUES ($1::uuid, $2, $3, 'IRR', $4, $5)
		 ON CONFLICT (source_item_id) WHERE status = 'PENDING'
		 DO UPDATE SET snapshot_id = EXCLUDED.snapshot_id,
		               proposed_amount_rial = EXCLUDED.proposed_amount_rial,
		               valid_from = EXCLUDED.valid_from,
		               valid_until = EXCLUDED.valid_until
		 WHERE catalog_price_proposals.proposed_amount_rial IS DISTINCT FROM EXCLUDED.proposed_amount_rial
		    OR catalog_price_proposals.valid_from IS DISTINCT FROM EXCLUDED.valid_from
		    OR catalog_price_proposals.valid_until IS DISTINCT FROM EXCLUDED.valid_until`,
		itemID, snapshotID, amount, validFrom, validUntil)
	return err
}

// AddPageQuarantine records a page-level quarantine without advancing the cursor, so
// a retry resumes the same page (§6: a failed page must not complete reconciliation).
func (s *DBStore) AddPageQuarantine(ctx context.Context, snapshotID string, pageNo int, reasonCode, detail string) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO catalog_import_quarantine (snapshot_id, page_no, reason_code, reason_detail)
		 VALUES ($1, $2, $3, $4)
		 ON CONFLICT DO NOTHING`, snapshotID, pageNo, reasonCode, detail)
	if err != nil {
		return fmt.Errorf("insert page quarantine: %w", err)
	}
	return nil
}

// MarkRunFailed marks the run FAILED (e.g. partner 410 snapshot_expired) and keeps the
// last committed cursor for the audit trail.
func (s *DBStore) MarkRunFailed(ctx context.Context, snapshotID, code string) (*Run, error) {
	run, err := scanRun(s.pool.QueryRow(ctx,
		`UPDATE catalog_import_runs
		    SET state = 'FAILED', last_error_code = $2, completed_at = now(), updated_at = now()
		  WHERE snapshot_id = $1
		 RETURNING `+runCols, snapshotID, code))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrRunNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("mark run failed: %w", err)
	}
	return run, nil
}

// GetSourceItem loads one staged source item.
func (s *DBStore) GetSourceItem(ctx context.Context, id string) (*SourceItem, error) {
	it, err := scanSourceItem(s.pool.QueryRow(ctx,
		`SELECT `+sourceItemCols+` FROM catalog_source_items WHERE id = $1::uuid`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrItemNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get source item: %w", err)
	}
	return it, nil
}

// ListSourceItems lists staged source items ordered by the contract tuple.
func (s *DBStore) ListSourceItems(ctx context.Context, page, pageSize int) ([]SourceItem, int, error) {
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM catalog_source_items`).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count source items: %w", err)
	}
	rows, err := s.pool.Query(ctx,
		`SELECT `+sourceItemCols+` FROM catalog_source_items
		  ORDER BY source_product_id, source_product_unit_id
		  LIMIT $1 OFFSET $2`, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, 0, fmt.Errorf("list source items: %w", err)
	}
	defer rows.Close()
	out := make([]SourceItem, 0, pageSize)
	for rows.Next() {
		it, err := scanSourceItem(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scan source item: %w", err)
		}
		out = append(out, *it)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate source items: %w", err)
	}
	return out, total, nil
}

// SetMapping attaches an operator-chosen Khabavar variant to a source item. The import
// itself never creates or guesses this link (FR-A-10: no heuristic matching).
func (s *DBStore) SetMapping(ctx context.Context, itemID, variantID, actorID string) (*SourceItem, error) {
	it, err := scanSourceItem(s.pool.QueryRow(ctx,
		`UPDATE catalog_source_items
		    SET mapped_variant_id = $1::uuid, mapped_by = $2::uuid, mapped_at = now(), updated_at = now()
		  WHERE id = $3::uuid
		 RETURNING `+sourceItemCols, variantID, actorID, itemID))
	if isForeignKeyViolation(err) {
		return nil, ErrVariantNotFound
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrItemNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("set mapping: %w", err)
	}
	return it, nil
}

// ListProposals lists price proposals; status may be empty, PENDING, APPROVED or REJECTED.
func (s *DBStore) ListProposals(ctx context.Context, status string, page, pageSize int) ([]Proposal, int, error) {
	var total int
	if err := s.pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM catalog_price_proposals WHERE ($1 = '' OR status = $1)`, status).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count proposals: %w", err)
	}
	rows, err := s.pool.Query(ctx,
		`SELECT `+proposalCols+` FROM catalog_price_proposals
		  WHERE ($1 = '' OR status = $1)
		  ORDER BY created_at DESC, id
		  LIMIT $2 OFFSET $3`, status, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, 0, fmt.Errorf("list proposals: %w", err)
	}
	defer rows.Close()
	out := make([]Proposal, 0, pageSize)
	for rows.Next() {
		p, err := scanProposal(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scan proposal: %w", err)
		}
		out = append(out, *p)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate proposals: %w", err)
	}
	return out, total, nil
}

// GetProposal loads one proposal.
func (s *DBStore) GetProposal(ctx context.Context, id string) (*Proposal, error) {
	p, err := scanProposal(s.pool.QueryRow(ctx,
		`SELECT `+proposalCols+` FROM catalog_price_proposals WHERE id = $1::uuid`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrProposalNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get proposal: %w", err)
	}
	return p, nil
}

// ClaimProposal atomically claims a PENDING proposal for approval so two concurrent
// approvals cannot both create a price record (FR-A-16). A claim older than five
// minutes may be taken over so a crash mid-approval does not lock the proposal.
func (s *DBStore) ClaimProposal(ctx context.Context, id string) error {
	tag, err := s.pool.Exec(ctx,
		`UPDATE catalog_price_proposals
		    SET approval_claimed_at = now()
		  WHERE id = $1::uuid AND status = 'PENDING'
		    AND (approval_claimed_at IS NULL OR approval_claimed_at < now() - interval '5 minutes')`, id)
	if err != nil {
		return fmt.Errorf("claim proposal: %w", err)
	}
	if tag.RowsAffected() == 1 {
		return nil
	}
	p, err := s.GetProposal(ctx, id)
	if err != nil {
		return err
	}
	if p.Status != ProposalPending {
		return ErrProposalDecided
	}
	return ErrProposalInProgress
}

// ReleaseProposalClaim clears an unused claim (price-record creation failed) so the
// operator can retry immediately.
func (s *DBStore) ReleaseProposalClaim(ctx context.Context, id string) error {
	tag, err := s.pool.Exec(ctx,
		`UPDATE catalog_price_proposals
		    SET approval_claimed_at = NULL
		  WHERE id = $1::uuid AND status = 'PENDING' AND approval_claimed_at IS NOT NULL`, id)
	if err != nil {
		return fmt.Errorf("release proposal claim: %w", err)
	}
	if tag.RowsAffected() == 0 {
		if _, err := s.GetProposal(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// DecideProposal moves a PENDING proposal to APPROVED or REJECTED. APPROVED requires
// a prior claim by this request (cleared on transition); REJECTED requires that no
// other request is currently claiming the proposal. Concurrent decisions surface as
// ErrProposalDecided / ErrProposalInProgress.
func (s *DBStore) DecideProposal(ctx context.Context, id, status, variantID, priceRecordID, actorID, note string) (*Proposal, error) {
	p, err := scanProposal(s.pool.QueryRow(ctx,
		`UPDATE catalog_price_proposals
		    SET status = $2,
		        variant_id = COALESCE(NULLIF($3, '')::uuid, variant_id),
		        price_record_id = NULLIF($4, '')::uuid,
		        decided_by = $5::uuid,
		        decided_at = now(),
		        decision_note = NULLIF($6, ''),
		        approval_claimed_at = NULL
		  WHERE id = $1::uuid AND status = 'PENDING'
		    AND (($2 = 'APPROVED' AND approval_claimed_at IS NOT NULL)
		         OR ($2 = 'REJECTED' AND approval_claimed_at IS NULL))
		 RETURNING `+proposalCols, id, status, variantID, priceRecordID, actorID, note))
	if errors.Is(err, pgx.ErrNoRows) {
		if cur, gerr := s.GetProposal(ctx, id); gerr == nil && cur.Status == ProposalPending {
			return nil, ErrProposalInProgress
		}
		return nil, ErrProposalDecided
	}
	if err != nil {
		return nil, fmt.Errorf("decide proposal: %w", err)
	}
	return p, nil
}

// CountProposalsByStatus is a small helper used by run/status diagnostics.
func (s *DBStore) CountProposalsByStatus(ctx context.Context, snapshotID string) (map[string]int, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT status, COUNT(*) FROM catalog_price_proposals WHERE snapshot_id = $1 GROUP BY status`, snapshotID)
	if err != nil {
		return nil, fmt.Errorf("count proposals by status: %w", err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			return nil, fmt.Errorf("scan proposal count: %w", err)
		}
		out[st] = n
	}
	return out, rows.Err()
}

// ListQuarantine returns the quarantine rows of one snapshot in page order.
func (s *DBStore) ListQuarantine(ctx context.Context, snapshotID string) ([]QuarantineRow, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id::text, snapshot_id, page_no, source_product_id, source_product_unit_id,
		        reason_code, reason_detail, created_at
		   FROM catalog_import_quarantine
		  WHERE snapshot_id = $1
		  ORDER BY page_no, created_at, id`, snapshotID)
	if err != nil {
		return nil, fmt.Errorf("list quarantine: %w", err)
	}
	defer rows.Close()
	out := make([]QuarantineRow, 0)
	for rows.Next() {
		var q QuarantineRow
		if err := rows.Scan(&q.ID, &q.SnapshotID, &q.PageNo, &q.SourceProductID,
			&q.SourceProductUnitID, &q.ReasonCode, &q.ReasonDetail, &q.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan quarantine: %w", err)
		}
		out = append(out, q)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate quarantine: %w", err)
	}
	return out, nil
}

// ensure time import is used even if future edits remove pointer usage.
var _ = time.Now
