package catalogimport

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Sentinel errors (mapped to HTTP status by the handlers).
var (
	ErrPartnerUnauthorized = errors.New("catalogimport: partner credential rejected")
	// ErrPartnerRateLimited: the producer answered 429 rate_limited; the client retries
	// after Retry-After with jitter (contract §8) and surfaces this only when exhausted.
	ErrPartnerRateLimited = errors.New("catalogimport: partner rate limit exceeded; retry after Retry-After with jitter")
	ErrPartnerUnavailable = errors.New("catalogimport: partner unavailable")
	ErrSnapshotExpired    = errors.New("catalogimport: snapshot expired")
	ErrPartnerNotFound    = errors.New("catalogimport: partner resource not found")

	ErrInvalidPage       = errors.New("catalogimport: invalid snapshot page")
	ErrRunNotFound       = errors.New("catalogimport: import run not found")
	ErrRunExists         = errors.New("catalogimport: import run already exists")
	ErrRunCompleted      = errors.New("catalogimport: import run already completed")
	ErrRunFailed         = errors.New("catalogimport: import run failed; start a new snapshot")
	ErrRunNotContinuable = errors.New("catalogimport: import run has no cursor to continue")
	// ErrRunConflict: another request advanced the run between read and commit (optimistic guard).
	ErrRunConflict = errors.New("catalogimport: import run was advanced by another request")

	ErrItemNotFound    = errors.New("catalogimport: source item not found")
	ErrVariantNotFound = errors.New("catalogimport: mapped variant not found")
	ErrInvalidMapping  = errors.New("catalogimport: invalid variant mapping")

	ErrProposalNotFound   = errors.New("catalogimport: price proposal not found")
	ErrProposalDecided    = errors.New("catalogimport: price proposal already decided")
	ErrProposalInProgress = errors.New("catalogimport: price proposal is being decided by another request")
	ErrProposalNotMapped  = errors.New("catalogimport: source item is not mapped to a variant")
	ErrInvalidDecision    = errors.New("catalogimport: decision must be approve or reject")
	ErrInvalidFilter      = errors.New("catalogimport: invalid status filter")

	// ErrNoValidCost mirrors pricing.ErrNoValidCost across the module boundary via the
	// composition-root adapter: a proposal cannot become a price record while the variant
	// has no currently-valid cost record.
	ErrNoValidCost    = errors.New("catalogimport: variant has no currently-valid cost record")
	ErrPriceRecording = errors.New("catalogimport: could not record pending price")
	ErrActorRequired  = errors.New("catalogimport: authenticated actor is required")
)

var (
	uuidRe        = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	canonPosRe    = regexp.MustCompile(`^[1-9][0-9]*$`)
	canonNonNegRe = regexp.MustCompile(`^(0|[1-9][0-9]*)$`)
	printableRe   = regexp.MustCompile(`^[!-~]+$`)
)

const int64MaxLen = 19

// isCanonicalUUIDv4 accepts only the canonical lowercase dashed UUIDv4 form (§3).
func isCanonicalUUIDv4(v string) bool { return uuidRe.MatchString(v) }

func parseCanonicalPositive(v string) (int64, bool) {
	if len(v) == 0 || len(v) > int64MaxLen || !canonPosRe.MatchString(v) {
		return 0, false
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

func parseCanonicalNonNegative(v string) (int64, bool) {
	if len(v) == 0 || len(v) > int64MaxLen || !canonNonNegRe.MatchString(v) {
		return 0, false
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

// parseUTCZ parses an RFC 3339 UTC timestamp that MUST end with Z (§2).
func parseUTCZ(v string) (time.Time, bool) {
	if !strings.HasSuffix(v, "Z") {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, v)
	if err != nil {
		return time.Time{}, false
	}
	return t.UTC(), true
}

// validateItem normalises one partner item. On an invalid item it returns the stable
// quarantine reason code and a safe, value-free detail (names/codes only, never secret
// data; the tuple ids are stored separately in the quarantine row).
func validateItem(it PartnerItem) (ValidItem, string, string) {
	var v ValidItem

	for label, id := range map[string]string{
		"source_product_id":      it.SourceProductID,
		"source_product_unit_id": it.SourceProductUnitID,
		"source_unit_id":         it.SourceUnitID,
	} {
		if id == "" || len(id) > 128 || !printableRe.MatchString(id) {
			return v, ReasonInvalidField, label + " is missing or not printable ASCII (1–128)"
		}
	}
	if it.ProductName == "" || len([]rune(it.ProductName)) > 512 {
		return v, ReasonInvalidField, "product_name is missing or too long"
	}
	if it.UnitName == "" || len([]rune(it.UnitName)) > 256 {
		return v, ReasonInvalidField, "unit_name is missing or too long"
	}
	if it.SKU != nil {
		if *it.SKU == "" || len(*it.SKU) > 128 {
			return v, ReasonInvalidField, "sku must be null or a non-empty string up to 128 characters"
		}
	}

	switch it.ItemState {
	case ItemStateActive, ItemStateInactive:
	default:
		return v, ReasonUnknownEnum, "item_state is not active|inactive"
	}

	fn, ok := parseCanonicalPositive(it.FactorNumerator)
	if !ok {
		return v, ReasonInvalidFactor, "factor_numerator is not a canonical positive integer"
	}
	fd, ok := parseCanonicalPositive(it.FactorDenominator)
	if !ok {
		return v, ReasonInvalidFactor, "factor_denominator is not a canonical positive integer"
	}

	updatedAt, ok := parseUTCZ(it.SourceUpdatedAt)
	if !ok {
		return v, ReasonInvalidTime, "source_updated_at is not an RFC 3339 UTC timestamp ending in Z"
	}

	var deactivatedAt *time.Time
	if it.ItemState == ItemStateActive {
		if it.DeactivatedAt != nil {
			return v, ReasonInvalidField, "active item must have deactivated_at = null"
		}
	} else {
		if it.DeactivatedAt == nil {
			return v, ReasonInvalidField, "inactive tombstone must carry deactivated_at"
		}
		t, ok := parseUTCZ(*it.DeactivatedAt)
		if !ok {
			return v, ReasonInvalidTime, "deactivated_at is not an RFC 3339 UTC timestamp ending in Z"
		}
		deactivatedAt = &t
	}

	// Tombstones may carry price = null (no retained price projection); the staging
	// representation is unpriced for any item without a priced projection.
	v.PriceStatus = PriceStatusUnpriced
	if it.Price == nil {
		if it.ItemState == ItemStateActive {
			return v, ReasonInvalidPrice, "active item must carry a priced or unpriced price object"
		}
	} else {
		p := it.Price
		switch p.Status {
		case PriceStatusPriced, PriceStatusUnpriced:
		default:
			return v, ReasonUnknownEnum, "price.status is not priced|unpriced"
		}
		if p.Currency != "IRR" {
			return v, ReasonInvalidPrice, "price.currency must be IRR"
		}
		switch p.Status {
		case PriceStatusPriced:
			if p.AmountRial == nil {
				return v, ReasonInvalidPrice, "priced item is missing amount_rial"
			}
			amount, ok := parseCanonicalNonNegative(*p.AmountRial)
			if !ok {
				return v, ReasonInvalidPrice, "amount_rial is not a canonical non-negative integer within int64"
			}
			v.PriceStatus = PriceStatusPriced
			v.PriceAmountRial = &amount
			var from, until *time.Time
			if p.ValidFrom != nil {
				t, ok := parseUTCZ(*p.ValidFrom)
				if !ok {
					return v, ReasonInvalidTime, "price.valid_from is not an RFC 3339 UTC timestamp ending in Z"
				}
				from = &t
			}
			if p.ValidUntil != nil {
				t, ok := parseUTCZ(*p.ValidUntil)
				if !ok {
					return v, ReasonInvalidTime, "price.valid_until is not an RFC 3339 UTC timestamp ending in Z"
				}
				until = &t
			}
			if from != nil && until != nil && until.Before(*from) {
				return v, ReasonInvalidPrice, "price.valid_until precedes valid_from"
			}
			v.PriceValidFrom, v.PriceValidUntil = from, until
		case PriceStatusUnpriced:
			if p.AmountRial != nil || p.ValidFrom != nil || p.ValidUntil != nil {
				return v, ReasonInvalidPrice, "unpriced item must have null amount_rial and validity bounds"
			}
			v.PriceStatus = PriceStatusUnpriced
		}
	}

	v.SourceProductID = it.SourceProductID
	v.SourceProductUnitID = it.SourceProductUnitID
	v.SourceUnitID = it.SourceUnitID
	v.SKU = it.SKU
	v.ProductName = it.ProductName
	v.UnitName = it.UnitName
	v.ItemState = it.ItemState
	v.FactorNumerator = fn
	v.FactorDenominator = fd
	v.SourceUpdatedAt = updatedAt
	v.DeactivatedAt = deactivatedAt
	return v, "", ""
}
