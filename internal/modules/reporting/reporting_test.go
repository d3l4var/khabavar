package reporting

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeOrders struct {
	st  OrderStats
	err error
}

func (f fakeOrders) OrderStats(context.Context, int) (OrderStats, error) { return f.st, f.err }

type fakeStock struct {
	st  StockStats
	err error
}

func (f fakeStock) StockStats(context.Context, int) (StockStats, error) { return f.st, f.err }

// TestDashboardComposesBothHalves: the panel is one call, but the numbers come from two modules.
// If either half is dropped the owner reads a dashboard that is quietly half-empty.
func TestDashboardComposesBothHalves(t *testing.T) {
	svc := NewService(
		fakeOrders{st: OrderStats{Open: 3, SalesToday: 1_850_000, ByStatus: map[string]int{"PAID": 3}}},
		fakeStock{st: StockStats{LowStock: 2, OutOfStock: 1, Tracked: 9}},
		5,
	)
	svc.SetNow(func() time.Time { return time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC) })

	d, err := svc.Dashboard(context.Background())
	if err != nil {
		t.Fatalf("Dashboard: %v", err)
	}
	if d.Orders.Open != 3 || d.Orders.SalesToday != 1_850_000 {
		t.Fatalf("orders half = %+v", d.Orders)
	}
	if d.Inventory.LowStock != 2 || d.Inventory.OutOfStock != 1 || d.Inventory.Tracked != 9 {
		t.Fatalf("inventory half = %+v", d.Inventory)
	}
	if d.Currency != "IRR" {
		t.Fatalf("currency = %q, want IRR — the panel formats money with it", d.Currency)
	}
}

// TestDashboardWithoutReaders: a module that is not wired must not turn the panel into an error
// page. Zeros are visible; a 500 is not.
func TestDashboardWithoutReaders(t *testing.T) {
	d, err := NewService(nil, nil, 5).Dashboard(context.Background())
	if err != nil {
		t.Fatalf("Dashboard with no readers: %v", err)
	}
	if d.Orders.Open != 0 || d.Inventory.Tracked != 0 {
		t.Fatalf("expected zeros, got %+v", d)
	}
}

// TestDashboardPropagatesReaderFailure: a real query failure must reach the caller, not be
// swallowed into a zero that looks like a quiet shop.
func TestDashboardPropagatesReaderFailure(t *testing.T) {
	boom := errors.New("db down")
	if _, err := NewService(fakeOrders{err: boom}, nil, 5).Dashboard(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("orders failure = %v, want %v", err, boom)
	}
	if _, err := NewService(nil, fakeStock{err: boom}, 5).Dashboard(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("stock failure = %v, want %v", err, boom)
	}
}
