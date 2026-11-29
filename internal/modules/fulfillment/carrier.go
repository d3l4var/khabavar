package fulfillment

import (
	"context"
	"fmt"
	"strings"
)

// CarrierAdapter is the seam for a shipping carrier (پست ایران، چاپار، …).
//
// It exists before any carrier is chosen, on purpose: the shape of "register a parcel, get a
// tracking number, ask where it is" is the same for every Iranian carrier, and the rest of the
// system should not have to change when the owner picks one. A real adapter is a new file plus a
// case in carrierFromConfig — nothing else moves (ADR-ARCH-011).
//
// Two rules the interface encodes rather than documents:
//
//   - CreateShipment returns the tracking number the carrier assigned. The system never invents
//     one, because a fake tracking number is worse than a missing one: the customer chases a
//     parcel that does not exist.
//   - Track is read-only and may be slow. Callers must not hold a transaction across it.
type CarrierAdapter interface {
	// CreateShipment registers a parcel and returns the carrier's tracking number.
	CreateShipment(ctx context.Context, req CarrierShipment) (CarrierResult, error)
	// Track returns the carrier's latest known state for a tracking number.
	Track(ctx context.Context, trackingNumber string) (CarrierTracking, error)
	// Name identifies the adapter in logs and on the shipment row.
	Name() string
}

// CarrierShipment is what the carrier needs to accept a parcel. It carries no price: the shipping
// cost is decided by the shop, and a carrier that quotes differently is a pricing question, not a
// fulfillment one.
type CarrierShipment struct {
	ShipmentID  string
	OrderNumber string
	ServiceType string // e.g. PREMIUM / STANDARD — the carrier's own vocabulary
	Recipient   CarrierRecipient
	WeightGrams int
	ParcelCount int
}

// CarrierRecipient is the delivery address, flattened. Carriers do not accept a JSON blob.
type CarrierRecipient struct {
	Name    string
	Phone   string
	City    string
	Address string
	Postal  string
}

// CarrierResult is what comes back from a successful registration.
type CarrierResult struct {
	TrackingNumber string
	// LabelURL is the printable label when the carrier provides one; empty otherwise.
	LabelURL string
}

// CarrierTracking is the carrier's answer to "where is it".
type CarrierTracking struct {
	TrackingNumber string
	// Status is the carrier's own code, not ours. Mapping it to a shipment status is the caller's
	// job, because two carriers will not agree on the vocabulary.
	Status      string
	Description string
	OccurredAt  string // RFC3339; the carrier's clock, not ours
}

// MockCarrier is the only adapter until a carrier is contracted. It is deterministic: the same
// shipment always gets the same tracking number, so a test can assert on it and a demo can be
// replayed.
type MockCarrier struct{}

// Name identifies the adapter.
func (MockCarrier) Name() string { return "mock" }

// CreateShipment returns a synthetic tracking number derived from the shipment id.
//
// The prefix says MOCK on purpose. A tracking number that looks real is a tracking number someone
// will paste into a carrier's site and then file a bug about.
func (MockCarrier) CreateShipment(_ context.Context, req CarrierShipment) (CarrierResult, error) {
	if req.ShipmentID == "" {
		return CarrierResult{}, fmt.Errorf("carrier: shipment id is required")
	}
	suffix := strings.ReplaceAll(req.ShipmentID, "-", "")
	if len(suffix) > 12 {
		suffix = suffix[:12]
	}
	return CarrierResult{TrackingNumber: "MOCK-" + strings.ToUpper(suffix)}, nil
}

// Track answers with the state the mock always reports: handed to the carrier.
func (MockCarrier) Track(_ context.Context, trackingNumber string) (CarrierTracking, error) {
	if trackingNumber == "" {
		return CarrierTracking{}, fmt.Errorf("carrier: tracking number is required")
	}
	return CarrierTracking{
		TrackingNumber: trackingNumber,
		Status:         "ACCEPTED",
		Description:    "تحویل به شرکت حمل (شبیه‌سازی)",
	}, nil
}

// SetCarrier wires the carrier adapter (nil = no carrier calls).
func (s *Service) SetCarrier(c CarrierAdapter) { s.carrier = c }

// Carrier returns the wired adapter, or nil. Callers check before calling: a shop that has not
// contracted a carrier must still be able to record a shipment manually with a tracking number the
// operator typed in.
func (s *Service) Carrier() CarrierAdapter { return s.carrier }
