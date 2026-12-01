// media_db.go is the pgx implementation of catalog.ProductMediaStore.
package catalog

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// ListProductMedia reads product_media for one product in display order.
func (s *DBStore) ListProductMedia(ctx context.Context, productID string) ([]ProductMedia, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id, product_id, variant_id, media_type, storage_key, alt_text, sort_order, created_at
		   FROM product_media
		  WHERE product_id = $1
		  ORDER BY sort_order, created_at`, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]ProductMedia, 0, 8)
	for rows.Next() {
		var m ProductMedia
		var variant, alt pgtype.Text
		if err := rows.Scan(&m.ID, &m.ProductID, &variant, &m.MediaType, &m.StorageKey, &alt, &m.SortOrder, &m.CreatedAt); err != nil {
			return nil, err
		}
		if variant.Valid {
			m.VariantID = variant.String
		}
		if alt.Valid {
			m.AltText = alt.String
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// AttachProductMedia inserts one attachment. A foreign-key violation means the product (or
// variant) does not exist; a CHECK violation means the media type is outside the enum. Both
// are client mistakes and are mapped to the sentinels the handler already answers 4xx for,
// rather than surfacing a driver error as a 500.
func (s *DBStore) AttachProductMedia(ctx context.Context, m ProductMedia) (string, error) {
	var id string
	err := s.pool.QueryRow(ctx,
		`INSERT INTO product_media (product_id, variant_id, media_type, storage_key, alt_text, sort_order)
		 VALUES ($1, NULLIF($2,'')::uuid, $3, $4, NULLIF($5,''), $6)
		 RETURNING id`,
		m.ProductID, m.VariantID, m.MediaType, m.StorageKey, m.AltText, m.SortOrder).Scan(&id)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			switch pgErr.Code {
			case "23503": // foreign_key_violation
				return "", ErrProductNotFound
			case "23514": // check_violation
				return "", ErrMediaTypeInvalid
			case "22P02": // invalid_text_representation (bad uuid)
				return "", ErrProductNotFound
			}
		}
		return "", err
	}
	return id, nil
}

// DetachProductMedia deletes one attachment, scoped by product so an id from another
// product cannot be removed through this route.
func (s *DBStore) DetachProductMedia(ctx context.Context, productID, mediaID string) error {
	tag, err := s.pool.Exec(ctx,
		`DELETE FROM product_media WHERE id = $1 AND product_id = $2`, mediaID, productID)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "22P02" {
			return ErrProductMediaNotFound
		}
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrProductMediaNotFound
	}
	return nil
}
