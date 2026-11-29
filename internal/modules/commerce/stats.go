package commerce

import (
	"context"
	"fmt"
)

// SalesPoint is one day of the shop's sales series. It lives here, not in the reporting module,
// because commerce owns orders: reporting asks for numbers, it does not dictate their shape.
type SalesPoint struct {
	Date    string `json:"date"`
	Orders  int    `json:"orders"`
	Revenue int64  `json:"revenue"`
}

// OrderStats is the commerce half of the dashboard.
type OrderStats struct {
	Open       int            `json:"open"`
	ByStatus   map[string]int `json:"by_status"`
	SalesToday int64          `json:"sales_today"`
	Last7Days  []SalesPoint   `json:"last_7_days"`
}

// StatsStore is the read surface the dashboard needs. Separate from Store so a service without it
// answers zeros instead of failing to build.
type StatsStore interface {
	OrderStats(ctx context.Context, days int) (OrderStats, error)
}

// SetStatsStore wires the dashboard reader.
func (s *Service) SetStatsStore(st StatsStore) { s.stats = st }

// OrderStats answers the dashboard. A nil store yields zeros: the panel opens with empty numbers
// rather than a 500, and an empty number is visible while an error page is not.
func (s *Service) OrderStats(ctx context.Context, days int) (OrderStats, error) {
	if s.stats == nil {
		return OrderStats{ByStatus: map[string]int{}, Last7Days: []SalesPoint{}}, nil
	}
	if days <= 0 {
		days = 7
	}
	return s.stats.OrderStats(ctx, days)
}

// DBStore implementation.

// openOrderStatuses are the statuses that still need someone to do something. CLOSED, CANCELLED
// and REFUNDED are done; PENDING_PAYMENT is not, because the customer may still pay.
var openOrderStatuses = []string{"PENDING_PAYMENT", "PAID", "IN_FULFILLMENT", "PARTIALLY_SHIPPED", "SHIPPED"}

// OrderStats reads the last `days` days of orders plus the current open count.
//
// Revenue counts paid_total, not grand_total: an order that was placed and never paid is not
// revenue, and a dashboard that counts it lies to the person reading it. The series is grouped by
// Tehran-local day, because that is the day the owner means when they say "yesterday".
func (s *DBStore) OrderStats(ctx context.Context, days int) (OrderStats, error) {
	out := OrderStats{ByStatus: map[string]int{}, Last7Days: []SalesPoint{}}

	rows, err := s.pool.Query(ctx, `
		SELECT status, count(*) FROM orders GROUP BY status`)
	if err != nil {
		return out, fmt.Errorf("order status counts: %w", err)
	}
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			rows.Close()
			return out, fmt.Errorf("scan status count: %w", err)
		}
		out.ByStatus[st] = n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, fmt.Errorf("order status counts: %w", err)
	}
	for _, st := range openOrderStatuses {
		out.Open += out.ByStatus[st]
	}

	series, today, err := s.salesSeries(ctx, days)
	if err != nil {
		return out, err
	}
	out.Last7Days = series
	out.SalesToday = today
	return out, nil
}

// salesSeries returns one point per day in the window, including days with no orders — a gap in a
// chart reads as "no data" when the truth is "no sales", and those are different things.
func (s *DBStore) salesSeries(ctx context.Context, days int) ([]SalesPoint, int64, error) {
	rows, err := s.pool.Query(ctx, `
		WITH span AS (
		  SELECT generate_series(
		           (now() AT TIME ZONE 'Asia/Tehran')::date - ($1::int - 1),
		           (now() AT TIME ZONE 'Asia/Tehran')::date,
		           interval '1 day')::date AS d
		)
		SELECT to_char(span.d, 'YYYY-MM-DD'),
		       count(o.id),
		       coalesce(sum(o.paid_total), 0)
		  FROM span
		  LEFT JOIN orders o
		    ON (o.created_at AT TIME ZONE 'Asia/Tehran')::date = span.d
		   AND o.status NOT IN ('CANCELLED')
		 GROUP BY span.d
		 ORDER BY span.d`, days)
	if err != nil {
		return nil, 0, fmt.Errorf("sales series: %w", err)
	}
	defer rows.Close()

	series := make([]SalesPoint, 0, days)
	var today int64
	for rows.Next() {
		var p SalesPoint
		if err := rows.Scan(&p.Date, &p.Orders, &p.Revenue); err != nil {
			return nil, 0, fmt.Errorf("scan sales point: %w", err)
		}
		series = append(series, p)
		today = p.Revenue // the last row is today, because the series is ordered
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("sales series: %w", err)
	}
	return series, today, nil
}
