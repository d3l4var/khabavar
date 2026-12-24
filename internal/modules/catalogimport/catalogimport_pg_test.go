package catalogimport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/khabavar/khabavar/internal/modules/audit"
	"github.com/khabavar/khabavar/internal/modules/shared"
	khlog "github.com/khabavar/khabavar/internal/platform/log"
	"github.com/khabavar/khabavar/internal/platform/testpg"
	"github.com/khabavar/khabavar/migrations"
)

// ---------- test harness ----------

type recordingAudit struct {
	mu     sync.Mutex
	events []string
}

func (a *recordingAudit) Record(_ context.Context, _, actorID, action, entityType, entityID string, _, _ any, _ string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.events = append(a.events, action+"|"+entityType+"|"+entityID+"|"+actorID)
	return nil
}

func (a *recordingAudit) has(action string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, e := range a.events {
		if len(e) >= len(action) && e[:len(action)] == action {
			return true
		}
	}
	return false
}

// fakePriceRecorder stands in for the pricing boundary adapter.
type fakePriceRecorder struct {
	pool    *pgxpool.Pool
	hasCost bool
	calls   int
}

func (f *fakePriceRecorder) CreatePendingPrice(ctx context.Context, p PendingPrice) (PriceResult, error) {
	f.calls++
	if !f.hasCost {
		return PriceResult{}, ErrNoValidCost
	}
	var id string
	if err := f.pool.QueryRow(ctx,
		`INSERT INTO product_price_records (variant_id, selling_price, currency, valid_from, valid_until)
		 VALUES ($1::uuid, $2, $3, $4, $5) RETURNING id::text`,
		p.VariantID, p.SellingPrice, p.Currency, p.ValidFrom, p.ValidUntil).Scan(&id); err != nil {
		return PriceResult{}, err
	}
	return PriceResult{PriceRecordID: id}, nil
}

// scriptedPartner is a controllable PartnerSource for edge scenarios.
type scriptedPartner struct {
	createPage *PartnerPage
	createErr  error
	handlePage func(snapshotID, cursor string) (*PartnerPage, error)
}

func (p *scriptedPartner) CreateSnapshot(_ context.Context, _ SnapshotRequest) (*PartnerPage, error) {
	if p.createErr != nil {
		return nil, p.createErr
	}
	return p.createPage, nil
}

func (p *scriptedPartner) GetPage(_ context.Context, snapshotID, cursor string) (*PartnerPage, error) {
	if p.handlePage == nil {
		return nil, ErrPartnerNotFound
	}
	return p.handlePage(snapshotID, cursor)
}

const testInstance = "00000000-0000-4000-8000-000000000001"

func testPage(snapshotID string, pageSize int, items []PartnerItem, hasMore bool, next *string) *PartnerPage {
	return &PartnerPage{
		ContractVersion: ContractVersion, SnapshotID: snapshotID, SourceSystem: SourceSystem,
		SourceInstanceID: testInstance, GeneratedAt: "2026-12-23T12:00:00Z",
		ExpiresAt: "2026-12-24T12:00:00Z", IncludeInactive: true, PageSize: pageSize,
		Items: items, HasMore: hasMore, NextCursor: next,
	}
}

func paidItem(productID string) PartnerItem {
	return PartnerItem{
		SourceProductID: productID, SourceProductUnitID: productID + "-u1", SourceUnitID: "unit-piece",
		SKU: strPtr("SKU-" + productID), ProductName: "کالای " + productID, UnitName: "عدد",
		ItemState: ItemStateActive, FactorNumerator: "1", FactorDenominator: "1",
		Price: &PartnerPrice{Status: PriceStatusPriced, AmountRial: strPtr("125000"), Currency: "IRR",
			ValidFrom: strPtr("2026-12-23T00:00:00Z")},
		SourceUpdatedAt: "2026-12-23T11:00:00Z",
	}
}

func setupImport(t *testing.T) (*pgxpool.Pool, *DBStore, *Service) {
	t.Helper()
	pool, cleanup := testpg.Setup(t)
	t.Cleanup(cleanup)
	ctx := context.Background()
	if err := migrations.ApplyAll(ctx, pool, nil); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	store := NewDBStore(pool)
	return pool, store, NewService(store, NewMockPartner())
}

func seedAdmin(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	var id string
	email := fmt.Sprintf("admin-%s@test.local", uuid.NewString())
	if err := pool.QueryRow(context.Background(),
		`INSERT INTO admin_users (email, full_name, status) VALUES ($1, 'آزمون', 'ACTIVE') RETURNING id::text`,
		email).Scan(&id); err != nil {
		t.Fatalf("seed admin: %v", err)
	}
	return id
}

func seedVariant(t *testing.T, pool *pgxpool.Pool, sku string) string {
	t.Helper()
	ctx := context.Background()
	var productID, variantID string
	if err := pool.QueryRow(ctx,
		`INSERT INTO products (title, slug, status) VALUES ($1, $2, 'DRAFT') RETURNING id::text`,
		"محصول "+sku, "p-"+sku).Scan(&productID); err != nil {
		t.Fatalf("seed product: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`INSERT INTO product_variants (product_id, sku, status) VALUES ($1::uuid, $2, 'ACTIVE') RETURNING id::text`,
		productID, sku).Scan(&variantID); err != nil {
		t.Fatalf("seed variant: %v", err)
	}
	return variantID
}

// ---------- tests ----------

// TestPG_ImportHappyPathWithMockPartner walks start → continue → completed, checks
// staging items, proposals (priced only), tombstones, audit trail and all read methods.
func TestPG_ImportHappyPathWithMockPartner(t *testing.T) {
	pool, store, svc := setupImport(t)
	ctx := context.Background()
	adminID := seedAdmin(t, pool)
	audit := &recordingAudit{}
	svc.SetAuditor(audit)

	run, err := svc.StartImport(ctx, adminID)
	if err != nil {
		t.Fatalf("StartImport: %v", err)
	}
	if run.State != StateInProgress || run.PagesCommitted != 1 || run.ItemsImported != 2 || run.LastCursor == nil {
		t.Fatalf("unexpected provisional run: %+v", run)
	}
	snapID := run.SnapshotID

	got, err := svc.GetRun(ctx, snapID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if got.SnapshotID != snapID || got.State != StateInProgress {
		t.Fatalf("GetRun mismatch: %+v", got)
	}
	if _, err := svc.GetRun(ctx, "snap-does-not-exist-0001"); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("missing run must map to ErrRunNotFound, got %v", err)
	}

	run, err = svc.ContinueImport(ctx, snapID, adminID)
	if err != nil {
		t.Fatalf("ContinueImport: %v", err)
	}
	if run.State != StateCompleted || run.PagesCommitted != 2 || run.ItemsImported != 3 ||
		run.ItemsTombstoned != 1 || run.ItemsQuarantined != 0 || run.LastCursor != nil || run.CompletedAt == nil {
		t.Fatalf("unexpected completed run: %+v", run)
	}
	if _, err := svc.ContinueImport(ctx, snapID, adminID); !errors.Is(err, ErrRunCompleted) {
		t.Fatalf("continue after completion must be ErrRunCompleted, got %v", err)
	}

	items, total, err := svc.ListSourceItems(ctx, 1, 20)
	if err != nil {
		t.Fatalf("ListSourceItems: %v", err)
	}
	if total != 3 || len(items) != 3 {
		t.Fatalf("expected 3 staged items, got total=%d len=%d", total, len(items))
	}
	if items[0].SourceProductID != "mock-product-1" || items[1].SourceProductID != "mock-product-2" ||
		items[2].SourceProductID != "mock-product-3" {
		t.Fatalf("items not ordered by contract tuple: %v", []string{items[0].SourceProductID, items[1].SourceProductID, items[2].SourceProductID})
	}
	if items[0].PriceStatus != PriceStatusPriced || items[0].PriceAmountRial == nil || *items[0].PriceAmountRial != 125000 {
		t.Fatalf("priced item fields wrong: %+v", items[0])
	}
	if items[0].FactorNumerator != 1 || items[0].FactorDenominator != 1 || items[0].MappedVariantID != nil {
		t.Fatalf("item identity factor/mapping wrong: %+v", items[0])
	}
	if items[1].PriceStatus != PriceStatusUnpriced || items[1].PriceAmountRial != nil {
		t.Fatalf("unpriced item fields wrong: %+v", items[1])
	}
	if items[2].ItemState != ItemStateInactive || items[2].DeactivatedAt == nil {
		t.Fatalf("tombstone fields wrong: %+v", items[2])
	}

	props, ptotal, err := svc.ListProposals(ctx, "", 1, 20)
	if err != nil {
		t.Fatalf("ListProposals: %v", err)
	}
	if ptotal != 1 || len(props) != 1 {
		t.Fatalf("expected exactly one proposal (priced active only), got %d", ptotal)
	}
	p := props[0]
	if p.Status != ProposalPending || p.ProposedAmountRial != 125000 || p.Currency != "IRR" ||
		p.SnapshotID != snapID || p.SourceItemID != items[0].ID || p.ValidFrom == nil {
		t.Fatalf("unexpected proposal: %+v", p)
	}
	if _, _, err := svc.ListProposals(ctx, "BOGUS", 1, 20); !errors.Is(err, ErrInvalidFilter) {
		t.Fatalf("invalid status filter must fail, got %v", err)
	}

	q, err := svc.ListQuarantine(ctx, snapID)
	if err != nil {
		t.Fatalf("ListQuarantine: %v", err)
	}
	if len(q) != 0 {
		t.Fatalf("expected no quarantine rows, got %d", len(q))
	}

	counts, err := store.CountProposalsByStatus(ctx, snapID)
	if err != nil {
		t.Fatalf("CountProposalsByStatus: %v", err)
	}
	if counts[ProposalPending] != 1 || len(counts) != 1 {
		t.Fatalf("unexpected proposal counts: %v", counts)
	}

	if !audit.has(actionImportStarted) || !audit.has(actionPageCommitted) {
		t.Fatalf("audit trail missing actions: %v", audit.events)
	}

	// A second start on the same mock snapshot id hits the unique run constraint;
	// CreateRun is also exercised directly with duplicate input.
	if _, err := svc.StartImport(ctx, adminID); !errors.Is(err, ErrRunExists) {
		t.Fatalf("duplicate snapshot run must map to ErrRunExists, got %v", err)
	}
	if err := store.CreateRun(ctx, &Run{
		SnapshotID: snapID, SourceInstanceID: testInstance, ContractVersion: ContractVersion,
		IncludeInactive: true, PageSize: 200, State: StateInProgress,
	}); !errors.Is(err, ErrRunExists) {
		t.Fatalf("CreateRun duplicate must map to ErrRunExists, got %v", err)
	}
}

// TestPG_ImportQuarantineAndReplay: invalid items are quarantined (never dropped
// silently), the run ends QUARANTINED, and re-committing the same page converges.
func TestPG_ImportQuarantineAndReplay(t *testing.T) {
	pool, store, _ := setupImport(t)
	ctx := context.Background()
	adminID := seedAdmin(t, pool)

	snapID := "snap-quarantine-0000000000000001"
	badState := paidItem("p-bad1")
	badState.ItemState = "archived"
	badPrice := paidItem("p-bad2")
	badPrice.Price.AmountRial = strPtr("0125")
	dup := paidItem("p-ok")
	page := testPage(snapID, 10, []PartnerItem{paidItem("p-ok"), badState, badPrice, dup}, false, nil)

	svc := NewService(store, &scriptedPartner{createPage: page})
	svc.SetAuditor(&recordingAudit{})

	run, err := svc.StartImport(ctx, adminID)
	if err != nil {
		t.Fatalf("StartImport: %v", err)
	}
	if run.State != StateQuarantined || run.ItemsImported != 1 || run.ItemsQuarantined != 3 || run.CompletedAt == nil {
		t.Fatalf("expected QUARANTINED run with 1 imported / 3 quarantined, got %+v", run)
	}

	items, total, err := svc.ListSourceItems(ctx, 1, 10)
	if err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("only the valid item may be staged: total=%d err=%v", total, err)
	}
	_, ptotal, err := svc.ListProposals(ctx, "", 1, 10)
	if err != nil || ptotal != 1 {
		t.Fatalf("quarantined items must not create proposals: total=%d err=%v", ptotal, err)
	}

	q, err := svc.ListQuarantine(ctx, snapID)
	if err != nil {
		t.Fatalf("ListQuarantine: %v", err)
	}
	if len(q) != 3 {
		t.Fatalf("expected 3 quarantine rows, got %d: %+v", len(q), q)
	}
	reasons := map[string]int{}
	for _, row := range q {
		reasons[row.ReasonCode]++
	}
	if reasons[ReasonUnknownEnum] != 1 || reasons[ReasonInvalidPrice] != 1 || reasons[ReasonDuplicateID] != 1 {
		t.Fatalf("unexpected quarantine reasons: %v", reasons)
	}

	// Replay convergence: commit the same page directly a second time.
	valid, _, _ := validateItem(paidItem("p-ok"))
	commit := PageCommit{
		SourceInstanceID: testInstance, PageNo: 1, Items: []ValidItem{valid},
		State: StateQuarantined, ExpectedPages: 1, PagesCommitted: 1, ItemsImported: 1, ItemsQuarantined: 0,
	}
	if _, err := store.CommitPage(ctx, snapID, commit); err != nil {
		t.Fatalf("replay CommitPage: %v", err)
	}
	_, total, _ = svc.ListSourceItems(ctx, 1, 10)
	_, ptotal, _ = svc.ListProposals(ctx, "", 1, 10)
	if total != 1 || ptotal != 1 {
		t.Fatalf("replay must converge: items=%d proposals=%d", total, ptotal)
	}
	q2, _ := svc.ListQuarantine(ctx, snapID)
	if len(q2) != 3 {
		t.Fatalf("replay must not duplicate quarantine rows, got %d", len(q2))
	}

	// Page-level quarantine helper (invalid page path) is idempotent too.
	if err := store.AddPageQuarantine(ctx, snapID, 2, ReasonInvalidPage, "page 2 invalid"); err != nil {
		t.Fatalf("AddPageQuarantine: %v", err)
	}
	if err := store.AddPageQuarantine(ctx, snapID, 2, ReasonInvalidPage, "page 2 invalid"); err != nil {
		t.Fatalf("AddPageQuarantine idempotent: %v", err)
	}
	q3, _ := svc.ListQuarantine(ctx, snapID)
	if len(q3) != 4 {
		t.Fatalf("expected 4 quarantine rows after page quarantine, got %d", len(q3))
	}
}

// TestPG_ImportExpiredSnapshotMarksFailed: partner 410 marks the run FAILED with the
// error code and keeps the last committed cursor; the run cannot continue.
func TestPG_ImportExpiredSnapshotMarksFailed(t *testing.T) {
	pool, store, _ := setupImport(t)
	ctx := context.Background()
	adminID := seedAdmin(t, pool)

	snapID := "snap-expired-00000000000000001"
	page := testPage(snapID, 5, []PartnerItem{paidItem("p-1")}, true, strPtr("cursor-next"))
	partner := &scriptedPartner{
		createPage: page,
		handlePage: func(string, string) (*PartnerPage, error) { return nil, ErrSnapshotExpired },
	}
	svc := NewService(store, partner)
	audit := &recordingAudit{}
	svc.SetAuditor(audit)

	run, err := svc.StartImport(ctx, adminID)
	if err != nil {
		t.Fatalf("StartImport: %v", err)
	}
	if allCursor := run.LastCursor; allCursor == nil || *allCursor != "cursor-next" {
		t.Fatalf("expected committed cursor cursor-next, got %v", run.LastCursor)
	}
	if _, err := svc.ContinueImport(ctx, snapID, adminID); !errors.Is(err, ErrSnapshotExpired) {
		t.Fatalf("expected ErrSnapshotExpired, got %v", err)
	}
	failed, err := svc.GetRun(ctx, snapID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if failed.State != StateFailed || failed.LastErrorCode == nil || *failed.LastErrorCode != "snapshot_expired" {
		t.Fatalf("run must be FAILED with snapshot_expired, got %+v", failed)
	}
	if failed.LastCursor == nil || *failed.LastCursor != "cursor-next" {
		t.Fatal("failed run must keep the last committed cursor for the audit trail")
	}
	if _, err := svc.ContinueImport(ctx, snapID, adminID); !errors.Is(err, ErrRunFailed) {
		t.Fatalf("continue on failed run must be ErrRunFailed, got %v", err)
	}
	if !audit.has(actionImportFailed) {
		t.Fatalf("audit must record import failure: %v", audit.events)
	}
}

// TestPG_ImportInvalidPageQuarantinesWithoutAdvancingCursor: a structurally invalid page
// is quarantined and the cursor/page counter stay unchanged so a retry resumes it.
func TestPG_ImportInvalidPageQuarantinesWithoutAdvancingCursor(t *testing.T) {
	pool, store, _ := setupImport(t)
	ctx := context.Background()
	adminID := seedAdmin(t, pool)

	snapID := "snap-invalidpage-000000000000001"
	page1 := testPage(snapID, 5, []PartnerItem{paidItem("p-1")}, true, strPtr("cursor-1"))
	badPage2 := testPage(snapID, 5, []PartnerItem{paidItem("p-2")}, false, nil)
	badPage2.ContractVersion = "9.9"
	partner := &scriptedPartner{
		createPage: page1,
		handlePage: func(string, string) (*PartnerPage, error) { return badPage2, nil },
	}
	svc := NewService(store, partner)
	svc.SetAuditor(&recordingAudit{})

	if _, err := svc.StartImport(ctx, adminID); err != nil {
		t.Fatalf("StartImport: %v", err)
	}
	if _, err := svc.ContinueImport(ctx, snapID, adminID); !errors.Is(err, ErrInvalidPage) {
		t.Fatalf("expected ErrInvalidPage, got %v", err)
	}
	run, err := svc.GetRun(ctx, snapID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if run.State != StateInProgress || run.PagesCommitted != 1 || run.LastCursor == nil || *run.LastCursor != "cursor-1" {
		t.Fatalf("invalid page must not advance the run: %+v", run)
	}
	q, err := svc.ListQuarantine(ctx, snapID)
	if err != nil {
		t.Fatalf("ListQuarantine: %v", err)
	}
	if len(q) != 1 || q[0].ReasonCode != ReasonInvalidPage || q[0].PageNo != 2 {
		t.Fatalf("expected page-level quarantine for page 2, got %+v", q)
	}
}

// TestPG_MappingAndProposalDecision covers operator mapping, proposal approval through
// the pricing boundary (PENDING price record, never published) and rejection.
func TestPG_MappingAndProposalDecision(t *testing.T) {
	pool, store, svc := setupImport(t)
	ctx := context.Background()
	adminID := seedAdmin(t, pool)
	variantID := seedVariant(t, pool, "SKU-IMP-1")
	audit := &recordingAudit{}
	svc.SetAuditor(audit)

	if _, err := svc.StartImport(ctx, adminID); err != nil {
		t.Fatalf("StartImport: %v", err)
	}
	run, err := svc.ContinueImport(ctx, "snap-mock-00000000000000000001", adminID)
	if err != nil {
		t.Fatalf("ContinueImport: %v", err)
	}
	_ = run

	items, _, err := svc.ListSourceItems(ctx, 1, 10)
	if err != nil {
		t.Fatalf("ListSourceItems: %v", err)
	}
	pricedItemID := items[0].ID

	item, err := store.GetSourceItem(ctx, pricedItemID)
	if err != nil {
		t.Fatalf("GetSourceItem: %v", err)
	}
	if item.MappedVariantID != nil {
		t.Fatal("import must never map automatically")
	}
	if _, err := store.GetSourceItem(ctx, uuid.NewString()); !errors.Is(err, ErrItemNotFound) {
		t.Fatalf("missing item must map to ErrItemNotFound, got %v", err)
	}

	props, _, err := svc.ListProposals(ctx, ProposalPending, 1, 10)
	if err != nil || len(props) != 1 {
		t.Fatalf("expected one pending proposal, got len=%d err=%v", len(props), err)
	}
	proposalID := props[0].ID

	// Approve before mapping → conflict; decision stays PENDING.
	if _, err := svc.DecideProposal(ctx, proposalID, DecisionApprove, "", adminID); !errors.Is(err, ErrProposalNotMapped) {
		t.Fatalf("approve without mapping must fail with ErrProposalNotMapped, got %v", err)
	}

	// Mapping validations.
	if _, err := svc.SetMapping(ctx, pricedItemID, "not-a-uuid", adminID); !errors.Is(err, ErrInvalidMapping) {
		t.Fatalf("invalid mapping uuid must fail, got %v", err)
	}
	if _, err := svc.SetMapping(ctx, pricedItemID, variantID, ""); !errors.Is(err, ErrActorRequired) {
		t.Fatalf("mapping without actor must fail, got %v", err)
	}
	if _, err := svc.SetMapping(ctx, pricedItemID, uuid.NewString(), adminID); !errors.Is(err, ErrVariantNotFound) {
		t.Fatalf("unknown variant must fail with ErrVariantNotFound, got %v", err)
	}
	mapped, err := svc.SetMapping(ctx, pricedItemID, variantID, adminID)
	if err != nil {
		t.Fatalf("SetMapping: %v", err)
	}
	if mapped.MappedVariantID == nil || *mapped.MappedVariantID != variantID || mapped.MappedBy == nil || mapped.MappedAt == nil {
		t.Fatalf("mapping fields wrong: %+v", mapped)
	}
	if !audit.has(actionItemMapped) {
		t.Fatal("mapping must be audited")
	}

	// Invalid decision.
	if _, err := svc.DecideProposal(ctx, proposalID, "maybe", "", adminID); !errors.Is(err, ErrInvalidDecision) {
		t.Fatalf("invalid decision must fail, got %v", err)
	}
	if _, err := svc.DecideProposal(ctx, proposalID, DecisionApprove, "", ""); !errors.Is(err, ErrActorRequired) {
		t.Fatalf("decision without actor must fail, got %v", err)
	}

	// No cost record → proposal stays PENDING.
	noCost := &fakePriceRecorder{pool: pool, hasCost: false}
	svc.SetPriceRecorder(noCost)
	if _, err := svc.DecideProposal(ctx, proposalID, DecisionApprove, "", adminID); !errors.Is(err, ErrNoValidCost) {
		t.Fatalf("approve without cost must fail with ErrNoValidCost, got %v", err)
	}
	if still, _ := store.GetProposal(ctx, proposalID); still.Status != ProposalPending {
		t.Fatalf("proposal must remain PENDING, got %s", still.Status)
	}

	// With a cost record: approval creates a PENDING price record (approved_by NULL).
	withCost := &fakePriceRecorder{pool: pool, hasCost: true}
	svc.SetPriceRecorder(withCost)
	approved, err := svc.DecideProposal(ctx, proposalID, DecisionApprove, "تأیید اپراتور", adminID)
	if err != nil {
		t.Fatalf("DecideProposal approve: %v", err)
	}
	if approved.Status != ProposalApproved || approved.PriceRecordID == nil || approved.VariantID == nil ||
		*approved.VariantID != variantID || approved.DecidedBy == nil || *approved.DecidedBy != adminID ||
		approved.DecidedAt == nil || approved.DecisionNote == nil {
		t.Fatalf("approved proposal fields wrong: %+v", approved)
	}
	var approvedBy *string
	var sellingPrice int64
	var recVariant string
	if err := pool.QueryRow(ctx,
		`SELECT approved_by::text, selling_price, variant_id::text FROM product_price_records WHERE id = $1::uuid`,
		*approved.PriceRecordID).Scan(&approvedBy, &sellingPrice, &recVariant); err != nil {
		t.Fatalf("read price record: %v", err)
	}
	if approvedBy != nil {
		t.Fatal("import approval must not pre-approve the price record (pricing approval gate)")
	}
	if sellingPrice != 125000 || recVariant != variantID {
		t.Fatalf("price record wrong: price=%d variant=%s", sellingPrice, recVariant)
	}
	if !audit.has(actionProposalDecided) {
		t.Fatal("proposal decision must be audited")
	}

	// Second decision is rejected.
	if _, err := svc.DecideProposal(ctx, proposalID, DecisionReject, "", adminID); !errors.Is(err, ErrProposalDecided) {
		t.Fatalf("second decision must be ErrProposalDecided, got %v", err)
	}
	if _, err := store.GetProposal(ctx, uuid.NewString()); !errors.Is(err, ErrProposalNotFound) {
		t.Fatalf("missing proposal must map to ErrProposalNotFound, got %v", err)
	}
	approvedList, total, err := svc.ListProposals(ctx, ProposalApproved, 1, 10)
	if err != nil || total != 1 || len(approvedList) != 1 {
		t.Fatalf("approved list wrong: total=%d err=%v", total, err)
	}

	// Rejection path on a fresh snapshot.
	snap2 := "snap-reject-00000000000000000001"
	page2 := testPage(snap2, 10, []PartnerItem{paidItem("p-rej")}, false, nil)
	svc2 := NewService(store, &scriptedPartner{createPage: page2})
	svc2.SetAuditor(audit)
	svc2.SetPriceRecorder(withCost)
	if _, err := svc2.StartImport(ctx, adminID); err != nil {
		t.Fatalf("StartImport snapshot 2: %v", err)
	}
	props2, _, err := svc2.ListProposals(ctx, ProposalPending, 1, 10)
	if err != nil || len(props2) != 1 {
		t.Fatalf("expected one pending proposal in snapshot 2, got %d (%v)", len(props2), err)
	}
	rejected, err := svc2.DecideProposal(ctx, props2[0].ID, DecisionReject, "قیمت نامناسب", adminID)
	if err != nil {
		t.Fatalf("reject proposal: %v", err)
	}
	if rejected.Status != ProposalRejected || rejected.PriceRecordID != nil || rejected.DecisionNote == nil {
		t.Fatalf("rejected proposal fields wrong: %+v", rejected)
	}
	var priceCount int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM product_price_records`).Scan(&priceCount); err != nil {
		t.Fatalf("count price records: %v", err)
	}
	if priceCount != 1 {
		t.Fatalf("rejection must not create a price record, got %d", priceCount)
	}
}

// TestPG_AdminHandlers exercises the HTTP surface (status codes and JSON envelopes)
// through a mux so PathValue parameters are resolved like in production.
func TestPG_AdminHandlers(t *testing.T) {
	pool, _, svc := setupImport(t)
	ctx := context.Background()
	adminID := seedAdmin(t, pool)
	variantID := seedVariant(t, pool, "SKU-HTTP-1")
	svc.SetAuditor(&recordingAudit{})
	withCost := &fakePriceRecorder{pool: pool, hasCost: true}
	svc.SetPriceRecorder(withCost)

	withActor := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			next(w, r.WithContext(shared.WithActorID(r.Context(), adminID)))
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/admin/partner-catalog/imports", withActor(StartImportHandler(svc)))
	mux.HandleFunc("POST /api/v1/admin/partner-catalog/imports/{snapshotId}/continue", withActor(ContinueImportHandler(svc)))
	mux.HandleFunc("GET /api/v1/admin/partner-catalog/imports/{snapshotId}", withActor(GetImportHandler(svc)))
	mux.HandleFunc("GET /api/v1/admin/partner-catalog/imports/{snapshotId}/quarantine", withActor(ListQuarantineHandler(svc)))
	mux.HandleFunc("GET /api/v1/admin/partner-catalog/source-items", withActor(ListSourceItemsHandler(svc)))
	mux.HandleFunc("PATCH /api/v1/admin/partner-catalog/source-items/{id}/mapping", withActor(SetMappingHandler(svc)))
	mux.HandleFunc("GET /api/v1/admin/partner-catalog/proposals", withActor(ListProposalsHandler(svc)))
	mux.HandleFunc("POST /api/v1/admin/partner-catalog/proposals/{id}/decision", withActor(DecideProposalHandler(svc)))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	do := func(method, path, body string) (*http.Response, map[string]any) {
		t.Helper()
		var rdr *bytes.Reader
		if body != "" {
			rdr = bytes.NewReader([]byte(body))
		} else {
			rdr = bytes.NewReader(nil)
		}
		req, _ := http.NewRequestWithContext(ctx, method, srv.URL+path, rdr)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		var m map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&m)
		return resp, m
	}

	resp, body := do(http.MethodPost, "/api/v1/admin/partner-catalog/imports", "")
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST imports: expected 201, got %d (%v)", resp.StatusCode, body)
	}
	data := body["data"].(map[string]any)
	snapID := data["snapshot_id"].(string)

	resp, _ = do(http.MethodGet, "/api/v1/admin/partner-catalog/imports/"+snapID, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET import: %d", resp.StatusCode)
	}
	resp, _ = do(http.MethodGet, "/api/v1/admin/partner-catalog/imports/snap-missing-00000000000001", "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("GET unknown import: expected 404, got %d", resp.StatusCode)
	}

	resp, body = do(http.MethodPost, "/api/v1/admin/partner-catalog/imports/"+snapID+"/continue", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST continue: expected 200, got %d (%v)", resp.StatusCode, body)
	}
	run := body["data"].(map[string]any)
	if run["state"] != StateCompleted {
		t.Fatalf("expected COMPLETED after continue, got %v", run["state"])
	}
	resp, body = do(http.MethodPost, "/api/v1/admin/partner-catalog/imports/"+snapID+"/continue", "")
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("continue after completion: expected 409, got %d (%v)", resp.StatusCode, body)
	}

	resp, body = do(http.MethodGet, "/api/v1/admin/partner-catalog/imports/"+snapID+"/quarantine", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET quarantine: %d", resp.StatusCode)
	}
	if rows, ok := body["data"].([]any); !ok || len(rows) != 0 {
		t.Fatalf("expected empty quarantine array, got %v", body["data"])
	}

	resp, body = do(http.MethodGet, "/api/v1/admin/partner-catalog/source-items?page=1&page_size=2", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET source-items: %d", resp.StatusCode)
	}
	items := body["data"].([]any)
	meta := body["meta"].(map[string]any)
	if len(items) != 2 || meta["total"].(float64) != 3 {
		t.Fatalf("source-items paging wrong: len=%d meta=%v", len(items), meta)
	}
	first := items[0].(map[string]any)
	itemID := first["id"].(string)

	resp, _ = do(http.MethodPatch, "/api/v1/admin/partner-catalog/source-items/"+itemID+"/mapping", `{"variant_id":"not-a-uuid"}`)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("PATCH bad mapping uuid: expected 400, got %d", resp.StatusCode)
	}
	resp, _ = do(http.MethodPatch, "/api/v1/admin/partner-catalog/source-items/"+itemID+"/mapping",
		fmt.Sprintf(`{"variant_id":"%s"}`, uuid.NewString()))
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("PATCH unknown variant: expected 404, got %d", resp.StatusCode)
	}
	resp, body = do(http.MethodPatch, "/api/v1/admin/partner-catalog/source-items/"+itemID+"/mapping",
		fmt.Sprintf(`{"variant_id":"%s"}`, variantID))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH mapping: expected 200, got %d (%v)", resp.StatusCode, body)
	}

	resp, body = do(http.MethodGet, "/api/v1/admin/partner-catalog/proposals?status=PENDING", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET proposals: %d", resp.StatusCode)
	}
	props := body["data"].([]any)
	if len(props) != 1 {
		t.Fatalf("expected 1 pending proposal, got %d", len(props))
	}
	propID := props[0].(map[string]any)["id"].(string)
	resp, _ = do(http.MethodGet, "/api/v1/admin/partner-catalog/proposals?status=NOPE", "")
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("GET proposals bad status: expected 400, got %d", resp.StatusCode)
	}

	resp, _ = do(http.MethodPost, "/api/v1/admin/partner-catalog/proposals/"+propID+"/decision", `{"decision":"later"}`)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("POST decision invalid: expected 400, got %d", resp.StatusCode)
	}
	resp, body = do(http.MethodPost, "/api/v1/admin/partner-catalog/proposals/"+propID+"/decision",
		`{"decision":"approve","note":"ok"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST decision approve: expected 200, got %d (%v)", resp.StatusCode, body)
	}
	decided := body["data"].(map[string]any)
	if decided["status"] != ProposalApproved {
		t.Fatalf("expected APPROVED proposal, got %v", decided["status"])
	}
	resp, _ = do(http.MethodPost, "/api/v1/admin/partner-catalog/proposals/"+propID+"/decision", `{"decision":"reject"}`)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("second decision: expected 409, got %d", resp.StatusCode)
	}

	_ = time.Now
}

// TestPG_ImportAuditRowsPersist uses the real audit recorder: run-level audits must
// actually land (entity_id NULL because audit_logs.entity_id is UUID and snapshot ids
// are text; snapshot_id is carried in new_values). Regression for the WA-05 E2E finding
// where run-level audit inserts were silently dropped.
func TestPG_ImportAuditRowsPersist(t *testing.T) {
	pool, _, svc := setupImport(t)
	ctx := context.Background()
	adminID := seedAdmin(t, pool)

	svc.SetAuditor(audit.NewRecorder(pool))
	run, err := svc.StartImport(ctx, adminID)
	if err != nil {
		t.Fatalf("StartImport: %v", err)
	}
	snapID := run.SnapshotID
	if _, err := svc.ContinueImport(ctx, snapID, adminID); err != nil {
		t.Fatalf("ContinueImport: %v", err)
	}

	rows, err := pool.Query(ctx,
		`SELECT action, coalesce(entity_id::text, ''), coalesce(new_values->>'snapshot_id', '')
		   FROM audit_logs WHERE action LIKE 'partner.import.%' ORDER BY created_at, id`)
	if err != nil {
		t.Fatalf("query audit_logs: %v", err)
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var action, entityID, snap string
		if err := rows.Scan(&action, &entityID, &snap); err != nil {
			t.Fatalf("scan audit row: %v", err)
		}
		counts[action]++
		if entityID != "" {
			t.Fatalf("run-level audit %s must have NULL entity_id, got %q", action, entityID)
		}
		if snap != snapID {
			t.Fatalf("run-level audit %s must carry snapshot_id in new_values, got %q", action, snap)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate audit rows: %v", err)
	}
	if counts[actionImportStarted] != 1 || counts[actionPageCommitted] != 2 {
		t.Fatalf("expected 1 started + 2 page_committed audit rows, got %v", counts)
	}
	// KEY-SEC-001 §7.5: audit payloads must never contain the paging cursor or a credential.
	var leaked int
	if err := pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM audit_logs
		  WHERE action LIKE 'partner.import.%'
		    AND (coalesce(new_values::text,'') ILIKE '%cursor%' OR coalesce(new_values::text,'') ILIKE '%pcred_%' OR coalesce(old_values::text,'') ILIKE '%cursor%')`).Scan(&leaked); err != nil {
		t.Fatalf("scan audit leak check: %v", err)
	}
	if leaked != 0 {
		t.Fatalf("audit rows must not contain cursors or credentials, found %d", leaked)
	}
}

// TestPG_ProposalReconcile covers proposal lifecycle across repeated snapshots
// (reconciliation): a price change while a proposal is PENDING must update the pending
// proposal (not be silently dropped), an identical already-decided price must not be
// re-proposed on every sync, and a new price after a decision must open a new proposal.
func TestPG_ProposalReconcile(t *testing.T) {
	pool, _, svc := setupImport(t)
	ctx := context.Background()
	adminID := seedAdmin(t, pool)
	variantID := seedVariant(t, pool, "SKU-RECON-1")
	svc.SetAuditor(&recordingAudit{})
	svc.SetPriceRecorder(&fakePriceRecorder{pool: pool, hasCost: true})

	runSnap := func(snapID string, amount int64) *Run {
		t.Helper()
		it := paidItem("p-recon")
		it.Price.AmountRial = strPtr(fmt.Sprintf("%d", amount))
		svc.source = &scriptedPartner{createPage: testPage(snapID, 10, []PartnerItem{it}, false, nil)}
		run, err := svc.StartImport(ctx, adminID)
		if err != nil {
			t.Fatalf("StartImport %s: %v", snapID, err)
		}
		if run.State != StateCompleted {
			t.Fatalf("run %s not completed: %+v", snapID, run)
		}
		return run
	}
	proposals := func() []Proposal {
		t.Helper()
		rows, _, err := svc.ListProposals(ctx, "", 1, 20)
		if err != nil {
			t.Fatalf("ListProposals: %v", err)
		}
		return rows
	}
	pending := func(rows []Proposal) []Proposal {
		out := []Proposal{}
		for _, p := range rows {
			if p.Status == ProposalPending {
				out = append(out, p)
			}
		}
		return out
	}

	// s1: initial price → one pending proposal.
	runSnap("snap-recon-00000000000000001", 100000)
	rows := proposals()
	if len(rows) != 1 || rows[0].Status != ProposalPending || rows[0].ProposedAmountRial != 100000 {
		t.Fatalf("s1: expected 1 pending proposal at 100000, got %+v", rows)
	}
	items, _, err := svc.ListSourceItems(ctx, 1, 10)
	if err != nil || len(items) != 1 {
		t.Fatalf("ListSourceItems: %v (%d)", err, len(items))
	}
	if _, err := svc.SetMapping(ctx, items[0].ID, variantID, adminID); err != nil {
		t.Fatalf("SetMapping: %v", err)
	}

	// s2: price changes while PENDING → pending proposal follows the new price.
	runSnap("snap-recon-00000000000000002", 105000)
	rows = proposals()
	pend := pending(rows)
	if len(rows) != 1 || len(pend) != 1 || pend[0].ProposedAmountRial != 105000 || pend[0].SnapshotID != "snap-recon-00000000000000002" {
		t.Fatalf("s2: pending proposal must follow the new price/snapshot, got %+v", rows)
	}

	// approve the pending proposal at 105000.
	approved, err := svc.DecideProposal(ctx, pend[0].ID, DecisionApprove, "تأیید", adminID)
	if err != nil || approved.Status != ProposalApproved {
		t.Fatalf("approve: %v %+v", err, approved)
	}

	// s3: same price as the approved proposal → no new proposal.
	runSnap("snap-recon-00000000000000003", 105000)
	rows = proposals()
	if len(rows) != 1 || len(pending(rows)) != 0 {
		t.Fatalf("s3: identical approved price must not be re-proposed, got %+v", rows)
	}

	// s4: new price after approval → a new pending proposal opens.
	runSnap("snap-recon-00000000000000004", 90000)
	rows = proposals()
	pend = pending(rows)
	if len(rows) != 2 || len(pend) != 1 || pend[0].ProposedAmountRial != 90000 {
		t.Fatalf("s4: expected approved 105000 + pending 90000, got %+v", rows)
	}

	// reject the 90000 proposal; a replay at the same price must not re-propose it.
	rejected, err := svc.DecideProposal(ctx, pend[0].ID, DecisionReject, "رد", adminID)
	if err != nil || rejected.Status != ProposalRejected {
		t.Fatalf("reject: %v %+v", err, rejected)
	}
	runSnap("snap-recon-00000000000000005", 90000)
	rows = proposals()
	if len(rows) != 2 || len(pending(rows)) != 0 {
		t.Fatalf("s5: rejected price must not be re-proposed, got %+v", rows)
	}

	// s6: source price reverts to an already-approved value → nothing re-proposed.
	runSnap("snap-recon-00000000000000006", 105000)
	rows = proposals()
	if len(rows) != 2 || len(pending(rows)) != 0 {
		t.Fatalf("s6: revert to approved price must not create a proposal, got %+v", rows)
	}

	// s7: another new price → opens a new pending proposal.
	runSnap("snap-recon-00000000000000007", 120000)
	rows = proposals()
	pend = pending(rows)
	if len(rows) != 3 || len(pend) != 1 || pend[0].ProposedAmountRial != 120000 {
		t.Fatalf("s7: expected a new pending proposal at 120000, got %+v", rows)
	}
}

// TestPG_OmittedItemIsNotATombstone covers FR-A-07: an item omitted from a later
// snapshot is simply absent — it is never turned into a tombstone; only an explicit
// item_state=inactive with deactivated_at counts as a tombstone, and the previously
// staged row/proposal is left untouched until such a tombstone arrives.
func TestPG_OmittedItemIsNotATombstone(t *testing.T) {
	pool, _, svc := setupImport(t)
	ctx := context.Background()
	adminID := seedAdmin(t, pool)
	svc.SetAuditor(&recordingAudit{})

	runPage := func(snapID string, items []PartnerItem) *Run {
		t.Helper()
		svc.source = &scriptedPartner{createPage: testPage(snapID, 10, items, false, nil)}
		run, err := svc.StartImport(ctx, adminID)
		if err != nil {
			t.Fatalf("StartImport %s: %v", snapID, err)
		}
		return run
	}
	findItem := func(productID string) *SourceItem {
		t.Helper()
		items, _, err := svc.ListSourceItems(ctx, 1, 20)
		if err != nil {
			t.Fatalf("ListSourceItems: %v", err)
		}
		for i := range items {
			if items[i].SourceProductID == productID {
				return &items[i]
			}
		}
		t.Fatalf("item %s not staged", productID)
		return nil
	}

	// snapshot 1: two active priced items
	r1 := runPage("snap-omit-0000000000000001", []PartnerItem{paidItem("p-keep"), paidItem("p-drop")})
	if r1.ItemsImported != 2 || r1.ItemsTombstoned != 0 {
		t.Fatalf("snapshot 1: %+v", r1)
	}

	// snapshot 2: p-drop omitted → it must stay active (no synthesized tombstone)
	r2 := runPage("snap-omit-0000000000000002", []PartnerItem{paidItem("p-keep")})
	if r2.ItemsImported != 1 || r2.ItemsTombstoned != 0 || r2.ItemsQuarantined != 0 {
		t.Fatalf("snapshot 2 must not report a tombstone for an omitted item: %+v", r2)
	}
	drop := findItem("p-drop")
	if drop.ItemState != ItemStateActive || drop.DeactivatedAt != nil {
		t.Fatalf("omitted item must remain active without deactivated_at: %+v", drop)
	}
	if drop.LastSnapshotID != "snap-omit-0000000000000001" {
		t.Fatalf("omitted item must keep the snapshot that last carried it, got %s", drop.LastSnapshotID)
	}
	q, err := svc.ListQuarantine(ctx, "snap-omit-0000000000000002")
	if err != nil || len(q) != 0 {
		t.Fatalf("omission must not be quarantined: %v (%d)", err, len(q))
	}
	_, ptotal, _ := svc.ListProposals(ctx, "", 1, 20)
	if ptotal != 2 {
		t.Fatalf("proposals of the omitted item must stay untouched, total=%d", ptotal)
	}

	// snapshot 3: explicit tombstone (inactive + deactivated_at, price null)
	tomb := paidItem("p-drop")
	tomb.ItemState = ItemStateInactive
	tomb.Price = nil
	tomb.DeactivatedAt = strPtr("2026-12-23T10:00:00Z")
	r3 := runPage("snap-omit-0000000000000003", []PartnerItem{paidItem("p-keep"), tomb})
	if r3.ItemsTombstoned != 1 || r3.ItemsImported != 2 {
		t.Fatalf("snapshot 3 must record one explicit tombstone: %+v", r3)
	}
	drop = findItem("p-drop")
	if drop.ItemState != ItemStateInactive || drop.DeactivatedAt == nil {
		t.Fatalf("explicit tombstone must mark the item inactive with deactivated_at: %+v", drop)
	}
}

// TestPG_ConcurrentContinueDoesNotInflate advances the same run from two goroutines
// (double-click / retry race): exactly one continue may commit the page; the other
// must fail with ErrRunConflict and leave no inflated counters or duplicate audit rows.
func TestPG_ConcurrentContinueDoesNotInflate(t *testing.T) {
	pool, store, svc := setupImport(t)
	ctx := context.Background()
	adminID := seedAdmin(t, pool)
	audit := &recordingAudit{}
	svc.SetAuditor(audit)

	// page 1 commits one item and leaves the run open with a cursor
	page1 := testPage("snap-race-00000000000000001", 10, []PartnerItem{paidItem("p-race-1")}, true, strPtr("cursor-race-2"))
	page2 := testPage("snap-race-00000000000000001", 10, []PartnerItem{paidItem("p-race-2")}, false, nil)
	gate := make(chan struct{})
	partner := &scriptedPartner{
		createPage: page1,
		handlePage: func(string, string) (*PartnerPage, error) {
			<-gate // hold both callers until they are both inside GetPage
			return page2, nil
		},
	}
	svc.source = partner
	if _, err := svc.StartImport(ctx, adminID); err != nil {
		t.Fatalf("StartImport: %v", err)
	}

	// pre-warm both goroutines at the gate, then release them together
	type result struct {
		run *Run
		err error
	}
	ch := make(chan result, 2)
	for i := 0; i < 2; i++ {
		go func() {
			run, err := svc.ContinueImport(ctx, "snap-race-00000000000000001", adminID)
			ch <- result{run, err}
		}()
	}
	time.Sleep(150 * time.Millisecond) // let both reach GetPage
	close(gate)
	okCount, conflictCount := 0, 0
	for i := 0; i < 2; i++ {
		r := <-ch
		if r.err == nil {
			okCount++
		} else if errors.Is(r.err, ErrRunConflict) {
			conflictCount++
		} else {
			t.Fatalf("unexpected error from concurrent continue: %v", r.err)
		}
	}
	if okCount != 1 || conflictCount != 1 {
		t.Fatalf("expected exactly one success and one ErrRunConflict, got ok=%d conflict=%d", okCount, conflictCount)
	}

	final, err := store.GetRun(ctx, "snap-race-00000000000000001")
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if final.State != StateCompleted || final.PagesCommitted != 2 || final.ItemsImported != 2 {
		t.Fatalf("counters must not be inflated by the losing continue: %+v", final)
	}
	items, total, err := svc.ListSourceItems(ctx, 1, 20)
	if err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("expected exactly 2 staged items, got total=%d err=%v", total, err)
	}
	pageAudits := 0
	for _, e := range audit.events {
		if strings.HasPrefix(e, actionPageCommitted+"|") {
			pageAudits++
		}
	}
	if pageAudits != 2 {
		t.Fatalf("expected 2 page_committed audit rows (page 1 + page 2), got %d: %v", pageAudits, audit.events)
	}
}

// TestPG_AuditGraphWithRealRecorder walks the whole operator path with the real
// audit.Recorder and asserts: mapping survives a later snapshot, every audit row is
// persisted with the admin actor and correct entity ids (run-level rows use NULL
// entity_id + snapshot_id in new_values), the proposal_decided row carries the price
// record id, and the 410 failure path leaves a partner.import.failed row.
func TestPG_AuditGraphWithRealRecorder(t *testing.T) {
	pool, _, svc := setupImport(t)
	ctx := context.Background()
	adminID := seedAdmin(t, pool)
	variantID := seedVariant(t, pool, "SKU-AUDIT-1")
	svc.SetAuditor(audit.NewRecorder(pool))
	svc.SetPriceRecorder(&fakePriceRecorder{pool: pool, hasCost: true})

	importSingle := func(snapID string, amount int64) {
		t.Helper()
		it := paidItem("p-audit")
		it.Price.AmountRial = strPtr(fmt.Sprintf("%d", amount))
		svc.source = &scriptedPartner{createPage: testPage(snapID, 10, []PartnerItem{it}, false, nil)}
		run, err := svc.StartImport(ctx, adminID)
		if err != nil {
			t.Fatalf("StartImport %s: %v", snapID, err)
		}
		if run.State != StateCompleted {
			t.Fatalf("run %s not completed: %+v", snapID, run)
		}
	}

	importSingle("snap-audit-0000000000000001", 100000)
	items, itemTotal, err := svc.ListSourceItems(ctx, 1, 10)
	if err != nil || itemTotal != 1 || len(items) != 1 {
		t.Fatalf("ListSourceItems: %v (%d/%d)", err, itemTotal, len(items))
	}
	itemID := items[0].ID
	mapped, err := svc.SetMapping(ctx, itemID, variantID, adminID)
	if err != nil {
		t.Fatalf("SetMapping: %v", err)
	}
	mappedAt := *mapped.MappedAt

	// a later snapshot with the same price must keep the operator mapping intact
	importSingle("snap-audit-0000000000000002", 100000)
	after, afterTotal, err := svc.ListSourceItems(ctx, 1, 10)
	if err != nil || afterTotal != 1 || len(after) != 1 {
		t.Fatalf("ListSourceItems after reimport: %v (%d/%d)", err, afterTotal, len(after))
	}
	if after[0].MappedVariantID == nil || *after[0].MappedVariantID != variantID ||
		after[0].MappedBy == nil || *after[0].MappedBy != adminID || !after[0].MappedAt.Equal(mappedAt) {
		t.Fatalf("re-import must preserve the operator mapping: %+v", after[0])
	}

	props, _, err := svc.ListProposals(ctx, ProposalPending, 1, 10)
	if err != nil || len(props) != 1 {
		t.Fatalf("expected one pending proposal, got %d (%v)", len(props), err)
	}
	propID := props[0].ID
	approved, err := svc.DecideProposal(ctx, propID, DecisionApprove, "تأیید", adminID)
	if err != nil || approved.PriceRecordID == nil {
		t.Fatalf("DecideProposal: %v %+v", err, approved)
	}

	// failure audit path: snapshot expired mid-run
	snap3 := "snap-audit-0000000000000003"
	svc.source = &scriptedPartner{
		createPage: testPage(snap3, 10, []PartnerItem{paidItem("p-audit")}, true, strPtr("cursor-audit-2")),
		handlePage: func(string, string) (*PartnerPage, error) { return nil, ErrSnapshotExpired },
	}
	if _, err := svc.StartImport(ctx, adminID); err != nil {
		t.Fatalf("StartImport snap3: %v", err)
	}
	if _, err := svc.ContinueImport(ctx, snap3, adminID); !errors.Is(err, ErrSnapshotExpired) {
		t.Fatalf("expected ErrSnapshotExpired, got %v", err)
	}

	rows, err := pool.Query(ctx,
		`SELECT action, coalesce(entity_type,''), coalesce(entity_id::text,''), coalesce(actor_id::text,''), coalesce(new_values::text,'')
		   FROM audit_logs WHERE action LIKE 'partner.import.%' ORDER BY created_at, id`)
	if err != nil {
		t.Fatalf("query audit_logs: %v", err)
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var action, entityType, entityID, actor, payload string
		if err := rows.Scan(&action, &entityType, &entityID, &actor, &payload); err != nil {
			t.Fatalf("scan audit row: %v", err)
		}
		counts[action]++
		if actor != adminID {
			t.Errorf("%s audit row must carry the admin actor, got %q", action, actor)
		}
		if strings.Contains(strings.ToLower(payload), "cursor") || strings.Contains(payload, "pcred_") {
			t.Errorf("%s audit payload must not contain cursor/credential: %s", action, payload)
		}
		switch action {
		case actionImportStarted, actionPageCommitted, actionImportFailed:
			if entityID != "" {
				t.Errorf("%s must have NULL entity_id, got %s", action, entityID)
			}
			if entityType != "catalog_import_run" || !strings.Contains(payload, `"snapshot_id"`) {
				t.Errorf("%s must carry snapshot_id in new_values: %s", action, payload)
			}
		case actionItemMapped:
			if entityID != itemID || !strings.Contains(payload, variantID) {
				t.Errorf("item_mapped row wrong: entity=%s payload=%s", entityID, payload)
			}
		case actionProposalDecided:
			if entityID != propID || !strings.Contains(payload, *approved.PriceRecordID) || !strings.Contains(payload, `"APPROVED"`) {
				t.Errorf("proposal_decided row wrong: entity=%s payload=%s", entityID, payload)
			}
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate audit rows: %v", err)
	}
	want := map[string]int{
		actionImportStarted: 3, actionPageCommitted: 3, actionImportFailed: 1,
		actionItemMapped: 1, actionProposalDecided: 1,
	}
	for action, n := range want {
		if counts[action] != n {
			t.Errorf("audit count for %s = %d, want %d (all: %v)", action, counts[action], n, counts)
		}
	}
}

// TestPG_AuditRowsCarryTraceID: NFR-14 — with a trace id in the request context the
// partner.import.* audit payloads carry trace_id (and nothing secret beyond it).
func TestPG_AuditRowsCarryTraceID(t *testing.T) {
	pool, _, svc := setupImport(t)
	ctx := khlog.WithTrace(context.Background(), "trace-audit-12345678")
	adminID := seedAdmin(t, pool)
	svc.SetAuditor(audit.NewRecorder(pool))

	run, err := svc.StartImport(ctx, adminID)
	if err != nil {
		t.Fatalf("StartImport: %v", err)
	}
	if _, err := svc.ContinueImport(ctx, run.SnapshotID, adminID); err != nil {
		t.Fatalf("ContinueImport: %v", err)
	}
	var withTrace, total int
	if err := pool.QueryRow(context.Background(),
		`SELECT COUNT(*), COUNT(*) FILTER (WHERE new_values->>'trace_id' = 'trace-audit-12345678')
		   FROM audit_logs WHERE action LIKE 'partner.import.%'`).Scan(&total, &withTrace); err != nil {
		t.Fatalf("query audit_logs: %v", err)
	}
	if total != 3 || withTrace != 3 {
		t.Fatalf("all 3 run audit rows must carry trace_id, got %d/%d", withTrace, total)
	}
}

// TestPG_UnpricedOrTombstoneDropsPendingProposal covers FR-A-06 across snapshots: an
// item that stops being priced (becomes unpriced or a tombstone) must not leave a
// PENDING price proposal behind that an operator could still approve against stale
// data; when the item is priced again a fresh proposal is created.
func TestPG_UnpricedOrTombstoneDropsPendingProposal(t *testing.T) {
	pool, _, svc := setupImport(t)
	ctx := context.Background()
	adminID := seedAdmin(t, pool)
	svc.SetAuditor(&recordingAudit{})

	runWith := func(snapID string, item PartnerItem) *Run {
		t.Helper()
		svc.source = &scriptedPartner{createPage: testPage(snapID, 10, []PartnerItem{item}, false, nil)}
		run, err := svc.StartImport(ctx, adminID)
		if err != nil {
			t.Fatalf("StartImport %s: %v", snapID, err)
		}
		if run.State != StateCompleted {
			t.Fatalf("run %s not completed: %+v", snapID, run)
		}
		return run
	}
	proposals := func() []Proposal {
		t.Helper()
		rows, _, err := svc.ListProposals(ctx, "", 1, 20)
		if err != nil {
			t.Fatalf("ListProposals: %v", err)
		}
		return rows
	}
	pendingCount := func(rows []Proposal) int {
		n := 0
		for _, p := range rows {
			if p.Status == ProposalPending {
				n++
			}
		}
		return n
	}

	// s1: priced → one pending proposal
	runWith("snap-stale-0000000000000001", paidItem("p-stale"))
	if rows := proposals(); len(rows) != 1 || pendingCount(rows) != 1 {
		t.Fatalf("s1: expected one pending proposal, got %+v", rows)
	}

	// s2: becomes unpriced (active) → the stale pending proposal must be gone
	unpriced := paidItem("p-stale")
	unpriced.Price = &PartnerPrice{Status: PriceStatusUnpriced, Currency: "IRR"}
	runWith("snap-stale-0000000000000002", unpriced)
	rows := proposals()
	if pendingCount(rows) != 0 {
		t.Fatalf("s2: unpriced item must not keep a pending proposal, got %+v", rows)
	}

	// s3: priced again with the same price → a fresh pending proposal opens
	runWith("snap-stale-0000000000000003", paidItem("p-stale"))
	rows = proposals()
	if pendingCount(rows) != 1 {
		t.Fatalf("s3: repriced item must get a fresh pending proposal, got %+v", rows)
	}

	// s4: explicit tombstone → pending proposal dropped again
	tomb := paidItem("p-stale")
	tomb.ItemState = ItemStateInactive
	tomb.Price = nil
	tomb.DeactivatedAt = strPtr("2026-12-23T10:00:00Z")
	run := runWith("snap-stale-0000000000000004", tomb)
	if run.ItemsTombstoned != 1 {
		t.Fatalf("s4: expected one tombstone, got %+v", run)
	}
	if rows := proposals(); pendingCount(rows) != 0 {
		t.Fatalf("s4: tombstone must not keep a pending proposal, got %+v", rows)
	}
}

// slowPriceRecorder inserts a real product_price_records row after a delay so two
// concurrent approvals overlap inside the pricing boundary call.
type slowPriceRecorder struct {
	pool  *pgxpool.Pool
	delay time.Duration
	mu    sync.Mutex
	calls int
}

func (s *slowPriceRecorder) CreatePendingPrice(ctx context.Context, p PendingPrice) (PriceResult, error) {
	s.mu.Lock()
	s.calls++
	s.mu.Unlock()
	time.Sleep(s.delay)
	var id string
	if err := s.pool.QueryRow(ctx,
		`INSERT INTO product_price_records (variant_id, selling_price, currency, valid_from, valid_until)
		 VALUES ($1::uuid, $2, $3, $4, $5) RETURNING id::text`,
		p.VariantID, p.SellingPrice, p.Currency, p.ValidFrom, p.ValidUntil).Scan(&id); err != nil {
		return PriceResult{}, err
	}
	return PriceResult{PriceRecordID: id}, nil
}

// TestPG_ConcurrentApproveCreatesSinglePriceRecord: two simultaneous approvals of the
// same PENDING proposal must produce exactly one price record and one APPROVED
// decision; the loser gets ErrProposalDecided or ErrProposalInProgress and creates
// nothing.
func TestPG_ConcurrentApproveCreatesSinglePriceRecord(t *testing.T) {
	pool, store, svc := setupImport(t)
	ctx := context.Background()
	adminID := seedAdmin(t, pool)
	variantID := seedVariant(t, pool, "SKU-CONC-APPROVE-1")
	svc.SetAuditor(&recordingAudit{})
	rec := &slowPriceRecorder{pool: pool, delay: 250 * time.Millisecond}
	svc.SetPriceRecorder(rec)

	svc.source = &scriptedPartner{createPage: testPage("snap-conc-approve-0000000001", 10, []PartnerItem{paidItem("p-conc")}, false, nil)}
	if _, err := svc.StartImport(ctx, adminID); err != nil {
		t.Fatalf("StartImport: %v", err)
	}
	items, _, err := svc.ListSourceItems(ctx, 1, 10)
	if err != nil || len(items) != 1 {
		t.Fatalf("ListSourceItems: %v (%d)", err, len(items))
	}
	if _, err := svc.SetMapping(ctx, items[0].ID, variantID, adminID); err != nil {
		t.Fatalf("SetMapping: %v", err)
	}
	props, _, err := svc.ListProposals(ctx, ProposalPending, 1, 10)
	if err != nil || len(props) != 1 {
		t.Fatalf("expected one pending proposal, got %d (%v)", len(props), err)
	}
	propID := props[0].ID

	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			_, err := svc.DecideProposal(ctx, propID, DecisionApprove, "تأیید هم‌زمان", adminID)
			results <- err
		}()
	}
	okCount, conflictCount := 0, 0
	for i := 0; i < 2; i++ {
		err := <-results
		switch {
		case err == nil:
			okCount++
		case errors.Is(err, ErrProposalDecided) || errors.Is(err, ErrProposalInProgress):
			conflictCount++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if okCount != 1 || conflictCount != 1 {
		t.Fatalf("expected one success and one conflict, got ok=%d conflict=%d", okCount, conflictCount)
	}
	var recordCount int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM product_price_records WHERE variant_id = $1::uuid`, variantID).Scan(&recordCount); err != nil {
		t.Fatalf("count price records: %v", err)
	}
	if recordCount != 1 {
		t.Fatalf("concurrent approval must create exactly one price record, got %d (price recorder calls=%d)", recordCount, rec.calls)
	}
	final, err := store.GetProposal(ctx, propID)
	if err != nil || final.Status != ProposalApproved || final.PriceRecordID == nil {
		t.Fatalf("final proposal wrong: %v %+v", err, final)
	}
}

// TestPG_ProposalClaimLifecycle covers the approval claim primitives directly:
// claiming excludes a second claim and blocks rejection while held; releasing allows
// a retry; a stale claim (>5 minutes, e.g. after a crash) can be taken over.
func TestPG_ProposalClaimLifecycle(t *testing.T) {
	pool, store, svc := setupImport(t)
	ctx := context.Background()
	adminID := seedAdmin(t, pool)
	svc.SetAuditor(&recordingAudit{})
	svc.source = &scriptedPartner{createPage: testPage("snap-claim-0000000000000001", 10, []PartnerItem{paidItem("p-claim")}, false, nil)}
	if _, err := svc.StartImport(ctx, adminID); err != nil {
		t.Fatalf("StartImport: %v", err)
	}
	props, _, err := svc.ListProposals(ctx, ProposalPending, 1, 10)
	if err != nil || len(props) != 1 {
		t.Fatalf("expected one pending proposal, got %d (%v)", len(props), err)
	}
	propID := props[0].ID

	if err := store.ClaimProposal(ctx, propID); err != nil {
		t.Fatalf("first claim: %v", err)
	}
	claimed, err := store.GetProposal(ctx, propID)
	if err != nil || claimed.ApprovalClaimedAt == nil {
		t.Fatalf("claim must be visible on the proposal: %v %+v", err, claimed)
	}
	if err := store.ClaimProposal(ctx, propID); !errors.Is(err, ErrProposalInProgress) {
		t.Fatalf("second claim must fail with ErrProposalInProgress, got %v", err)
	}
	if _, err := store.DecideProposal(ctx, propID, ProposalRejected, "", "", adminID, "x"); !errors.Is(err, ErrProposalInProgress) {
		t.Fatalf("rejection while claimed must fail with ErrProposalInProgress, got %v", err)
	}
	if err := store.ReleaseProposalClaim(ctx, propID); err != nil {
		t.Fatalf("release claim: %v", err)
	}
	if err := store.ReleaseProposalClaim(ctx, propID); err != nil {
		t.Fatalf("releasing an unclaimed proposal must be a no-op: %v", err)
	}

	// stale claim takeover (simulated crash six minutes ago)
	if err := store.ClaimProposal(ctx, propID); err != nil {
		t.Fatalf("reclaim: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`UPDATE catalog_price_proposals SET approval_claimed_at = now() - interval '6 minutes' WHERE id = $1::uuid`, propID); err != nil {
		t.Fatalf("age claim: %v", err)
	}
	if err := store.ClaimProposal(ctx, propID); err != nil {
		t.Fatalf("stale claim must be takeover-able: %v", err)
	}
	if err := store.ReleaseProposalClaim(ctx, propID); err != nil {
		t.Fatalf("release before reject: %v", err)
	}

	// with no claim held the operator rejection proceeds normally
	rejected, err := svc.DecideProposal(ctx, propID, DecisionReject, "رد", adminID)
	if err != nil || rejected.Status != ProposalRejected {
		t.Fatalf("reject after release: %v %+v", err, rejected)
	}
	if err := store.ClaimProposal(ctx, propID); !errors.Is(err, ErrProposalDecided) {
		t.Fatalf("claiming a decided proposal must fail with ErrProposalDecided, got %v", err)
	}
	if err := store.ReleaseProposalClaim(ctx, "00000000-0000-4000-8000-000000000000"); !errors.Is(err, ErrProposalNotFound) {
		t.Fatalf("releasing an unknown proposal must fail with ErrProposalNotFound, got %v", err)
	}
	if err := store.ClaimProposal(ctx, "00000000-0000-4000-8000-000000000000"); !errors.Is(err, ErrProposalNotFound) {
		t.Fatalf("claiming an unknown proposal must fail with ErrProposalNotFound, got %v", err)
	}
}
