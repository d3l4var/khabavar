package inventory

import (
	"context"
	"fmt"
)

// StockStats is the inventory half of the dashboard.
type StockStats struct {
	LowStock   int `json:"low_stock"`
	OutOfStock int `json:"out_of_stock"`
	// Tracked is how many (warehouse, variant) rows exist at all. Without it "0 low stock" is
	// ambiguous: nothing is low, or nothing is tracked.
	Tracked int `json:"tracked"`
}

// StockHealthStore is the read surface the dashboard needs, separate from Store so a service
// without it answers zeros rather than failing to build.
type StockHealthStore interface {
	StockHealth(ctx context.Context, lowThreshold int) (StockStats, error)
}

// SetStockHealthStore wires the dashboard reader.
func (s *Service) SetStockHealthStore(st StockHealthStore) { s.health = st }

// StockHealth answers the dashboard. A nil store yields zeros: the panel opens with empty numbers
// rather than a 500.
func (s *Service) StockHealth(ctx context.Context, lowThreshold int) (StockStats, error) {
	if s.health == nil {
		return StockStats{}, nil
	}
	return s.health.StockHealth(ctx, lowThreshold)
}

// StockHealth reports stock levels against a low-water mark.
//
// on_hand_quantity is what is physically there; reserved is already promised to an order. A
// variant with 10 on hand and 10 reserved cannot sell, so the number that matters is available.
func (s *DBStore) StockHealth(ctx context.Context, lowThreshold int) (StockStats, error) {
	var out StockStats
	err := s.pool.QueryRow(ctx, `
		SELECT count(*),
		       count(*) FILTER (WHERE on_hand_quantity - reserved_quantity <= 0),
		       count(*) FILTER (WHERE on_hand_quantity - reserved_quantity > 0
		                          AND on_hand_quantity - reserved_quantity <= $1)
		  FROM stock_balances`, lowThreshold).Scan(&out.Tracked, &out.OutOfStock, &out.LowStock)
	if err != nil {
		return out, fmt.Errorf("stock health: %w", err)
	}
	return out, nil
}
