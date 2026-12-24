// Package catalogimport implements the consumer side (Khabavar) of the Baaravar →
// Khabavar catalog/base-price snapshot contract for journey A (Keyavar KEY-INT-I1
// contract v0.2, KEY-EXEC-001 WA-03, ADR-ARCH-013).
//
// The consumer materialises the producer's immutable snapshot into a durable staging
// surface (catalog_source_items), keyed by the full source tuple, generates price
// proposals only for priced active items, quarantines invalid items/pages instead of
// guessing, and never publishes anything: a proposal approval creates a PENDING price
// record through the pricing module boundary, so the existing approval/publication
// gate stays authoritative (FR-A-10, FR-A-16).
package catalogimport

import (
	"time"
)

// Contract constants (mirror of Keyavar Catalog & Price Snapshot v0.2).
const (
	ContractVersion = "1.0"
	SourceSystem    = "baaravar"
	MaxPageSize     = 500

	StateInProgress  = "IN_PROGRESS"
	StateCompleted   = "COMPLETED"
	StateFailed      = "FAILED"
	StateQuarantined = "QUARANTINED"

	ItemStateActive   = "active"
	ItemStateInactive = "inactive"

	PriceStatusPriced   = "priced"
	PriceStatusUnpriced = "unpriced"

	ProposalPending  = "PENDING"
	ProposalApproved = "APPROVED"
	ProposalRejected = "REJECTED"

	DecisionApprove = "approve"
	DecisionReject  = "reject"

	// Quarantine reason codes (operator-visible, stable).
	ReasonUnknownEnum   = "unknown_enum"
	ReasonDuplicateID   = "duplicate_identity"
	ReasonInvalidFactor = "invalid_factor"
	ReasonInvalidPrice  = "invalid_price"
	ReasonInvalidTime   = "invalid_timestamp"
	ReasonInvalidField  = "invalid_field"
	ReasonInvalidPage   = "invalid_page"
)

// PartnerPrice is the item price object of the contract (§5).
type PartnerPrice struct {
	Status     string  `json:"status"`
	AmountRial *string `json:"amount_rial"`
	Currency   string  `json:"currency"`
	ValidFrom  *string `json:"valid_from"`
	ValidUntil *string `json:"valid_until"`
}

// PartnerItem is one catalog item as emitted by the producer (§5). Unknown JSON
// fields are ignored; unknown enum values are quarantined by the service.
type PartnerItem struct {
	SourceProductID     string        `json:"source_product_id"`
	SourceProductUnitID string        `json:"source_product_unit_id"`
	SourceUnitID        string        `json:"source_unit_id"`
	SKU                 *string       `json:"sku"`
	ProductName         string        `json:"product_name"`
	UnitName            string        `json:"unit_name"`
	ItemState           string        `json:"item_state"`
	FactorNumerator     string        `json:"factor_numerator"`
	FactorDenominator   string        `json:"factor_denominator"`
	Price               *PartnerPrice `json:"price"`
	SourceUpdatedAt     string        `json:"source_updated_at"`
	DeactivatedAt       *string       `json:"deactivated_at"`
}

// PartnerPage is one page of the immutable snapshot (§4).
type PartnerPage struct {
	ContractVersion  string        `json:"contract_version"`
	SnapshotID       string        `json:"snapshot_id"`
	SourceSystem     string        `json:"source_system"`
	SourceInstanceID string        `json:"source_instance_id"`
	GeneratedAt      string        `json:"generated_at"`
	ExpiresAt        string        `json:"expires_at"`
	IncludeInactive  bool          `json:"include_inactive"`
	PageSize         int           `json:"page_size"`
	Items            []PartnerItem `json:"items"`
	HasMore          bool          `json:"has_more"`
	NextCursor       *string       `json:"next_cursor"`
}

// Run is one import execution for a snapshot (catalog_import_runs).
type Run struct {
	SnapshotID       string     `json:"snapshot_id"`
	SourceInstanceID string     `json:"source_instance_id"`
	ContractVersion  string     `json:"contract_version"`
	IncludeInactive  bool       `json:"include_inactive"`
	PageSize         int        `json:"page_size"`
	State            string     `json:"state"`
	LastCursor       *string    `json:"last_cursor,omitempty"`
	PagesCommitted   int        `json:"pages_committed"`
	ItemsImported    int        `json:"items_imported"`
	ItemsQuarantined int        `json:"items_quarantined"`
	ItemsTombstoned  int        `json:"items_tombstoned"`
	LastErrorCode    *string    `json:"last_error_code,omitempty"`
	StartedAt        time.Time  `json:"started_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
	CompletedAt      *time.Time `json:"completed_at,omitempty"`
}

// SourceItem is a staged source item / provenance mapping (catalog_source_items).
type SourceItem struct {
	ID                  string     `json:"id"`
	SourceSystem        string     `json:"source_system"`
	SourceInstanceID    string     `json:"source_instance_id"`
	SourceProductID     string     `json:"source_product_id"`
	SourceProductUnitID string     `json:"source_product_unit_id"`
	SourceUnitID        string     `json:"source_unit_id"`
	SKU                 *string    `json:"sku"`
	ProductName         string     `json:"product_name"`
	UnitName            string     `json:"unit_name"`
	ItemState           string     `json:"item_state"`
	FactorNumerator     int64      `json:"factor_numerator"`
	FactorDenominator   int64      `json:"factor_denominator"`
	PriceStatus         string     `json:"price_status"`
	PriceAmountRial     *int64     `json:"price_amount_rial"`
	PriceValidFrom      *time.Time `json:"price_valid_from,omitempty"`
	PriceValidUntil     *time.Time `json:"price_valid_until,omitempty"`
	SourceUpdatedAt     time.Time  `json:"source_updated_at"`
	DeactivatedAt       *time.Time `json:"deactivated_at,omitempty"`
	LastSnapshotID      string     `json:"last_snapshot_id"`
	MappedVariantID     *string    `json:"mapped_variant_id,omitempty"`
	MappedBy            *string    `json:"mapped_by,omitempty"`
	MappedAt            *time.Time `json:"mapped_at,omitempty"`
	FirstSeenAt         time.Time  `json:"first_seen_at"`
	LastSeenAt          time.Time  `json:"last_seen_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

// Proposal is a staged price proposal awaiting an operator decision.
type Proposal struct {
	ID                 string     `json:"id"`
	SourceItemID       string     `json:"source_item_id"`
	SnapshotID         string     `json:"snapshot_id"`
	VariantID          *string    `json:"variant_id,omitempty"`
	ProposedAmountRial int64      `json:"proposed_amount_rial"`
	Currency           string     `json:"currency"`
	ValidFrom          *time.Time `json:"valid_from,omitempty"`
	ValidUntil         *time.Time `json:"valid_until,omitempty"`
	Status             string     `json:"status"`
	PriceRecordID      *string    `json:"price_record_id,omitempty"`
	DecidedBy          *string    `json:"decided_by,omitempty"`
	DecidedAt          *time.Time `json:"decided_at,omitempty"`
	DecisionNote       *string    `json:"decision_note,omitempty"`
	// ApprovalClaimedAt is set while an approval is creating its price record;
	// stale claims older than 5 minutes may be taken over.
	ApprovalClaimedAt *time.Time `json:"approval_claimed_at,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
}

// QuarantineRow is one operator-visible quarantine record.
type QuarantineRow struct {
	ID                  string    `json:"id"`
	SnapshotID          string    `json:"snapshot_id"`
	PageNo              int       `json:"page_no"`
	SourceProductID     *string   `json:"source_product_id,omitempty"`
	SourceProductUnitID *string   `json:"source_product_unit_id,omitempty"`
	ReasonCode          string    `json:"reason_code"`
	ReasonDetail        string    `json:"reason_detail"`
	CreatedAt           time.Time `json:"created_at"`
}

// ValidItem is a validated, normalised item ready for staging.
type ValidItem struct {
	SourceProductID     string
	SourceProductUnitID string
	SourceUnitID        string
	SKU                 *string
	ProductName         string
	UnitName            string
	ItemState           string
	FactorNumerator     int64
	FactorDenominator   int64
	PriceStatus         string
	PriceAmountRial     *int64
	PriceValidFrom      *time.Time
	PriceValidUntil     *time.Time
	SourceUpdatedAt     time.Time
	DeactivatedAt       *time.Time
}

// QuarantineInput is one item/page to quarantine in a page commit.
type QuarantineInput struct {
	PageNo              int
	SourceProductID     *string
	SourceProductUnitID *string
	ReasonCode          string
	ReasonDetail        string
}

// PageCommit is the atomic unit of page import: all items, quarantines and the run
// progress/cursor update commit in one transaction (§6: page import and cursor
// advancement MUST be atomic at the receiver).
type PageCommit struct {
	SourceInstanceID string
	PageNo           int
	Items            []ValidItem
	Quarantines      []QuarantineInput
	State            string
	LastCursor       *string
	// ExpectedPages is the pages_committed value the caller observed; the commit
	// only applies when the run still has it (optimistic guard against concurrent
	// continues inflating counters or skipping a page).
	ExpectedPages    int
	PagesCommitted   int
	ItemsImported    int
	ItemsQuarantined int
	ItemsTombstoned  int
	CompletedAt      *time.Time
}
