// pending.go is the approval queue: every price record nobody has approved yet, across all
// variants.
//
// Why it exists: the pricing chain (cost → price → approve) lives inside the product detail
// screen, so an approver had to open products one by one to find the ones waiting. R-05 §۹.۲
// makes approval a named permission (pricing.price.approve) — a permission with no queue is a
// permission nobody can exercise without guessing which product to open.
package pricing

import (
	"context"
	"net/http"
	"time"

	"github.com/khabavar/khabavar/internal/modules/shared"
)

// PendingPriceRow carries the product context an approver needs to decide without a second
// request: the sku and the product title, not just a variant uuid.
type PendingPriceRow struct {
	ID           string    `json:"id"`
	VariantID    string    `json:"variant_id"`
	SKU          string    `json:"sku"`
	ProductID    string    `json:"product_id"`
	ProductTitle string    `json:"product_title"`
	SellingPrice int64     `json:"selling_price"`
	Currency     string    `json:"currency"`
	ValidFrom    time.Time `json:"valid_from"`
	CreatedAt    time.Time `json:"created_at"`
}

// PendingPriceStore is the optional capability. A minimal test store does not implement it, and
// the service then answers an empty queue rather than failing to build.
type PendingPriceStore interface {
	ListPendingPriceRecords(ctx context.Context, page, pageSize int) ([]PendingPriceRow, int, error)
}

// ListPendingPriceRecords returns the approval queue, oldest first: a price that has been waiting
// longest is the one blocking a product from going on sale.
func (s *Service) ListPendingPriceRecords(ctx context.Context, page, pageSize int) ([]PendingPriceRow, int, error) {
	ps, ok := s.store.(PendingPriceStore)
	if !ok {
		return []PendingPriceRow{}, 0, nil
	}
	return ps.ListPendingPriceRecords(ctx, page, pageSize)
}

// ListPendingPriceRecords reads product_price_records where approved_by IS NULL. There is no
// status column: approval is the approver's id, so "pending" and "approved" cannot disagree.
func (s *DBStore) ListPendingPriceRecords(ctx context.Context, page, pageSize int) ([]PendingPriceRow, int, error) {
	var total int
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM product_price_records WHERE approved_by IS NULL`).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT ppr.id, ppr.variant_id, pv.sku, p.id, p.title, ppr.selling_price, ppr.currency,
		       ppr.valid_from, ppr.created_at
		  FROM product_price_records ppr
		  JOIN product_variants pv ON pv.id = ppr.variant_id
		  JOIN products p ON p.id = pv.product_id
		 WHERE ppr.approved_by IS NULL
		 ORDER BY ppr.created_at ASC
		 LIMIT $1 OFFSET $2`, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := make([]PendingPriceRow, 0, pageSize)
	for rows.Next() {
		var r PendingPriceRow
		if err := rows.Scan(&r.ID, &r.VariantID, &r.SKU, &r.ProductID, &r.ProductTitle,
			&r.SellingPrice, &r.Currency, &r.ValidFrom, &r.CreatedAt); err != nil {
			return nil, 0, err
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

// ListPendingPriceRecordsHandler serves GET /api/v1/admin/price-records/pending.
//
// Behind pricing.price.approve: the queue names every price nobody has approved, so reading it
// is the same act as being able to approve them.
func ListPendingPriceRecordsHandler(svc *Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		page, pageSize := shared.PageParams(r)
		rows, total, err := svc.ListPendingPriceRecords(r.Context(), page, pageSize)
		if err != nil {
			writePricingErr(w, err)
			return
		}
		writeJSONP(w, http.StatusOK, map[string]any{
			"data": rows, "page": page, "page_size": pageSize, "total": total,
		})
	}
}
