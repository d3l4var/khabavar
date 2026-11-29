package fulfillment

import (
	"context"
	"strings"
	"testing"
)

// TestMockCarrierIsDeterministic: the same shipment must always get the same tracking number.
// A mock that invents a new one per call cannot be asserted on, and a demo cannot be replayed.
func TestMockCarrierIsDeterministic(t *testing.T) {
	c := MockCarrier{}
	req := CarrierShipment{ShipmentID: "0f8fad5b-d9cb-469f-a165-70867728950e", OrderNumber: "KH-1"}

	first, err := c.CreateShipment(context.Background(), req)
	if err != nil {
		t.Fatalf("CreateShipment: %v", err)
	}
	second, err := c.CreateShipment(context.Background(), req)
	if err != nil {
		t.Fatalf("CreateShipment (second): %v", err)
	}
	if first.TrackingNumber != second.TrackingNumber {
		t.Fatalf("tracking number changed between calls: %q vs %q", first.TrackingNumber, second.TrackingNumber)
	}
}

// TestMockCarrierTrackingLooksFake: a tracking number that looks real is one an operator will paste
// into a carrier's site and then file a bug about. The prefix must say so.
func TestMockCarrierTrackingLooksFake(t *testing.T) {
	res, err := MockCarrier{}.CreateShipment(context.Background(), CarrierShipment{ShipmentID: "abc-123"})
	if err != nil {
		t.Fatalf("CreateShipment: %v", err)
	}
	if !strings.HasPrefix(res.TrackingNumber, "MOCK-") {
		t.Fatalf("tracking number %q does not announce itself as a mock", res.TrackingNumber)
	}
}

// TestMockCarrierRequiresShipmentID: registering a parcel without an id would produce a tracking
// number nobody can tie back to an order.
func TestMockCarrierRequiresShipmentID(t *testing.T) {
	if _, err := (MockCarrier{}).CreateShipment(context.Background(), CarrierShipment{}); err == nil {
		t.Fatal("expected an error for an empty shipment id")
	}
	if _, err := (MockCarrier{}).Track(context.Background(), ""); err == nil {
		t.Fatal("expected an error for an empty tracking number")
	}
}

// TestCarrierSeamIsOptional: a shop with no contracted carrier must still build and run. The
// service answers nil rather than panicking, so a shipment can be recorded by hand.
func TestCarrierSeamIsOptional(t *testing.T) {
	svc := NewService(newMemStore())
	if svc.Carrier() != nil {
		t.Fatal("a fresh service should have no carrier wired")
	}
	svc.SetCarrier(MockCarrier{})
	if svc.Carrier() == nil || svc.Carrier().Name() != "mock" {
		t.Fatalf("carrier = %v, want the mock", svc.Carrier())
	}
}
