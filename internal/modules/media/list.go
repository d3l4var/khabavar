// list.go is the media library: the read side the panel never had.
//
// Why it exists: media had POST and DELETE and nothing else, so the panel could upload a file
// and then had no way to see it again — the only handle on an asset was the id the upload
// returned, and losing that id meant losing the file. This is the third capability in this
// project found writable but unreadable (audit trail, price approvals, now media), which is why
// CONTRIBUTING §۷ now says every write needs a matching read.
//
// There is no product filter here, and the reason is a boundary rather than a missing column:
// the product↔media relation exists (catalog.product_media, since 000002_catalog) but catalog
// owns that table, and this module may not join a table it does not own (SAD §۴.۲ rule 1).
// The per-product view is GET /api/v1/admin/products/{id}/media, served by catalog.
package media

import (
	"context"
	"net/http"
	"strconv"

	"github.com/khabavar/khabavar/internal/modules/shared"
)

// AssetLister is the optional capability. A minimal test store does not implement it and the
// service then answers an empty library rather than failing to build.
type AssetLister interface {
	ListAssets(ctx context.Context, mediaType string, page, pageSize int) ([]Asset, int, error)
}

// ListAssets returns the library, newest first, optionally narrowed to one media type.
func (s *Service) ListAssets(ctx context.Context, mediaType string, page, pageSize int) ([]Asset, int, error) {
	al, ok := s.store.(AssetLister)
	if !ok {
		return []Asset{}, 0, nil
	}
	return al.ListAssets(ctx, mediaType, page, pageSize)
}

// ListAssets reads media_assets. The count follows the filter, so the page count is honest.
func (s *DBStore) ListAssets(ctx context.Context, mediaType string, page, pageSize int) ([]Asset, int, error) {
	where := ""
	args := []any{}
	if mediaType != "" {
		where = " WHERE media_type = $1"
		args = append(args, mediaType)
	}
	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM media_assets"+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, pageSize, (page-1)*pageSize)
	rows, err := s.pool.Query(ctx,
		`SELECT id, media_type, storage_key, alt_text, created_at
		   FROM media_assets`+where+`
		  ORDER BY created_at DESC
		  LIMIT $`+strconv.Itoa(len(args)-1)+` OFFSET $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := make([]Asset, 0, pageSize)
	for rows.Next() {
		var a Asset
		var alt *string
		if err := rows.Scan(&a.ID, &a.MediaType, &a.StorageKey, &alt, &a.CreatedAt); err != nil {
			return nil, 0, err
		}
		if alt != nil {
			a.AltText = *alt
		}
		out = append(out, a)
	}
	return out, total, rows.Err()
}

// ListAssetsHandler serves GET /api/v1/admin/media.
//
// Behind catalog.product.edit, the same permission as upload and delete: whoever may put a file
// in the library may see what is in it.
func ListAssetsHandler(svc *Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		page, pageSize := shared.PageParams(r)
		assets, total, err := svc.ListAssets(r.Context(), r.URL.Query().Get("media_type"), page, pageSize)
		if err != nil {
			writeMediaSvcErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"data": assets, "page": page, "page_size": pageSize, "total": total,
		})
	}
}
