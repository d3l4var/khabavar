// Package reporting answers "how is the shop doing" without owning any table.
//
// The dashboard needs numbers from commerce (orders, sales) and inventory (stock health). Reading
// those tables here would break data ownership (SAD §۴.۲): the moment reporting knows the shape of
// orders.status, every future change to it has two places to update. So the module declares two
// narrow reader interfaces and the composition root wires the modules that own the data.
//
// This is the same shape ecosystem already uses to compose catalog and content.
package reporting

import (
	"context"
	"time"
)

// DaySales is one day of the sales series.
type DaySales struct {
	Date   string `json:"date"` // YYYY-MM-DD, Tehran-local
	Orders int    `json:"orders"`
	// Revenue is what was actually paid that day, in IRR — not what was ordered. An order that
	// was placed and never paid is not revenue, and a dashboard that counts it lies to the owner.
	Revenue int64 `json:"revenue"`
}

// OrderStats is the commerce half of the dashboard.
type OrderStats struct {
	Open       int            `json:"open"`
	ByStatus   map[string]int `json:"by_status"`
	SalesToday int64          `json:"sales_today"`
	Last7Days  []DaySales     `json:"last_7_days"`
}

// StockStats is the inventory half.
type StockStats struct {
	LowStock   int `json:"low_stock"`
	OutOfStock int `json:"out_of_stock"`
	Tracked    int `json:"tracked"`
}

// OrderStatsReader is implemented by commerce. The dashboard asks for a window, not for SQL.
type OrderStatsReader interface {
	OrderStats(ctx context.Context, days int) (OrderStats, error)
}

// StockStatsReader is implemented by inventory.
type StockStatsReader interface {
	StockStats(ctx context.Context, lowThreshold int) (StockStats, error)
}

// Dashboard is the whole answer.
type Dashboard struct {
	Orders      OrderStats `json:"orders"`
	Inventory   StockStats `json:"inventory"`
	Currency    string     `json:"currency"`
	GeneratedAt time.Time  `json:"generated_at"`
}

// Service composes the readers. A nil reader yields zeros rather than an error: the panel should
// still open when one module is not wired, and a missing number is visible while a 500 is not.
type Service struct {
	orders  OrderStatsReader
	stock   StockStatsReader
	now     func() time.Time
	lowMark int
}

// NewService wires the readers. lowMark is the on-hand quantity at or below which a variant is
// called low — a business number, so it is passed in rather than buried here.
func NewService(orders OrderStatsReader, stock StockStatsReader, lowMark int) *Service {
	return &Service{orders: orders, stock: stock, now: time.Now, lowMark: lowMark}
}

// SetNow injects a clock (tests only).
func (s *Service) SetNow(f func() time.Time) { s.now = f }

// Dashboard assembles the panel's numbers.
func (s *Service) Dashboard(ctx context.Context) (Dashboard, error) {
	out := Dashboard{Currency: "IRR", GeneratedAt: s.now().UTC()}
	if s.orders != nil {
		o, err := s.orders.OrderStats(ctx, 7)
		if err != nil {
			return Dashboard{}, err
		}
		out.Orders = o
	}
	if s.stock != nil {
		st, err := s.stock.StockStats(ctx, s.lowMark)
		if err != nil {
			return Dashboard{}, err
		}
		out.Inventory = st
	}
	return out, nil
}
