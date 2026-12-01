// media.go is the product↔media relation: the read and write side of product_media.
//
// Why it exists: product_media has been in the schema since 000002_catalog, but no Go code
// ever touched it, so a product in this shop could not carry a single image. The media
// module's library (GET /admin/media) lists media_assets — the content-addressed store — and
// answers "which files do we have", never "which file belongs to this product". The relation
// lives in catalog (catalog owns product_media, media owns media_assets), so the per-product
// filter belongs on this route, not on the library endpoint: media may not join a table it
// does not own (SAD §۴.۲ rule 1).
//
// This closes the fourth "writable but unreadable" gap in the project — after the audit
// trail, the price approval queue and the media library itself — and it is the one the
// panel needed most: until now the operator could upload a file to the library and then had
// no way to say which product it was for.
package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

// Media types mirror the CHECK constraint on product_media.media_type.
const (
	MediaImage    = "IMAGE"
	MediaVideo    = "VIDEO"
	MediaDocument = "DOCUMENT"
)

// maxAltText keeps an operator from pasting a document into the alt attribute. The column
// is TEXT, so the database would accept it and the storefront would ship it to a screen
// reader; the guard belongs at the edge.
const maxAltText = 500

var (
	ErrMediaTypeInvalid        = errors.New("catalog: media_type must be IMAGE, VIDEO or DOCUMENT")
	ErrMediaStorageKeyRequired = errors.New("catalog: storage_key required")
	ErrMediaAltTextTooLong     = errors.New("catalog: alt_text must be at most 500 characters")
	ErrProductMediaNotFound    = errors.New("catalog: product media not found")
	ErrProductMediaUnsupported = errors.New("catalog: media store not configured")
)

// ProductMedia mirrors product_media (DB v2 §۶.۵: the database keeps only storage_key).
type ProductMedia struct {
	ID         string    `json:"id"`
	ProductID  string    `json:"product_id"`
	VariantID  string    `json:"variant_id,omitempty"`
	MediaType  string    `json:"media_type"`
	StorageKey string    `json:"storage_key"`
	AltText    string    `json:"alt_text,omitempty"`
	SortOrder  int       `json:"sort_order"`
	CreatedAt  time.Time `json:"created_at"`
}

// ProductMediaStore is the optional persistence capability, wired like ProductUpdateStore so
// a minimal test store does not have to implement it.
type ProductMediaStore interface {
	ListProductMedia(ctx context.Context, productID string) ([]ProductMedia, error)
	AttachProductMedia(ctx context.Context, m ProductMedia) (string, error)
	DetachProductMedia(ctx context.Context, productID, mediaID string) error
}

// SetMediaStore wires the product-media store (DBStore implements it).
func (s *Service) SetMediaStore(ms ProductMediaStore) { s.media = ms }

// validateProductMedia normalises then checks an attach payload. An omitted media_type
// becomes IMAGE — the column default — rather than a 400, the same rule the product create
// follows for status: a client that does not send the field must not be punished for it.
func validateProductMedia(m *ProductMedia) error {
	if m.MediaType == "" {
		m.MediaType = MediaImage
	}
	switch m.MediaType {
	case MediaImage, MediaVideo, MediaDocument:
	default:
		return ErrMediaTypeInvalid
	}
	if m.StorageKey == "" {
		return ErrMediaStorageKeyRequired
	}
	if len([]rune(m.AltText)) > maxAltText {
		return ErrMediaAltTextTooLong
	}
	return nil
}

// ListProductMedia returns the media attached to one product, in display order.
func (s *Service) ListProductMedia(ctx context.Context, productID string) ([]ProductMedia, error) {
	if s.media == nil {
		return nil, ErrProductMediaUnsupported
	}
	if productID == "" {
		return nil, ErrProductNotFound
	}
	p, err := s.store.GetProduct(ctx, productID)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, ErrProductNotFound
	}
	return s.media.ListProductMedia(ctx, productID)
}

// AttachProductMedia links a stored file to a product.
func (s *Service) AttachProductMedia(ctx context.Context, productID string, m ProductMedia) (string, error) {
	if s.media == nil {
		return "", ErrProductMediaUnsupported
	}
	if productID == "" {
		return "", ErrProductNotFound
	}
	m.ProductID = productID
	if err := validateProductMedia(&m); err != nil {
		return "", err
	}
	p, err := s.store.GetProduct(ctx, productID)
	if err != nil {
		return "", err
	}
	if p == nil {
		return "", ErrProductNotFound
	}
	return s.media.AttachProductMedia(ctx, m)
}

// DetachProductMedia removes one attachment. The delete is scoped by product_id as well as
// media id, so a panel bug cannot detach another product's image by guessing an id.
func (s *Service) DetachProductMedia(ctx context.Context, productID, mediaID string) error {
	if s.media == nil {
		return ErrProductMediaUnsupported
	}
	if productID == "" || mediaID == "" {
		return ErrProductMediaNotFound
	}
	return s.media.DetachProductMedia(ctx, productID, mediaID)
}

// ListProductMediaHandler serves GET /api/v1/admin/products/{productId}/media.
func ListProductMediaHandler(svc *Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		items, err := svc.ListProductMedia(r.Context(), pathID(r, "productId", "id"))
		if err != nil {
			writeCatalogErr(w, err)
			return
		}
		if items == nil {
			items = []ProductMedia{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"data": items, "total": len(items)})
	}
}

// AttachProductMediaHandler serves POST /api/v1/admin/products/{productId}/media.
func AttachProductMediaHandler(svc *Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			VariantID  string `json:"variant_id"`
			MediaType  string `json:"media_type"`
			StorageKey string `json:"storage_key"`
			AltText    string `json:"alt_text"`
			SortOrder  int    `json:"sort_order"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"error": "invalid JSON body", "code": "invalid_body",
			})
			return
		}
		id := pathID(r, "productId", "id")
		mediaID, err := svc.AttachProductMedia(r.Context(), id, ProductMedia{
			VariantID: req.VariantID, MediaType: req.MediaType,
			StorageKey: req.StorageKey, AltText: req.AltText, SortOrder: req.SortOrder,
		})
		if err != nil {
			writeCatalogErr(w, err)
			return
		}
		auditErr := svc.audit(r, "catalog.product.media_attached", id, nil, map[string]any{
			"media_id": mediaID, "media_type": req.MediaType, "storage_key": req.StorageKey,
		})
		body := map[string]string{"id": mediaID}
		if auditErr != nil {
			body["audit_warning"] = "the audit trail could not be written"
		}
		writeJSON(w, http.StatusCreated, body)
	}
}

// DetachProductMediaHandler serves DELETE /api/v1/admin/products/{productId}/media/{mediaId}.
func DetachProductMediaHandler(svc *Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := pathID(r, "productId", "id")
		mediaID := pathID(r, "mediaId")
		if err := svc.DetachProductMedia(r.Context(), id, mediaID); err != nil {
			writeCatalogErr(w, err)
			return
		}
		auditErr := svc.audit(r, "catalog.product.media_detached", id, nil, map[string]any{"media_id": mediaID})
		body := map[string]any{"detached": mediaID}
		if auditErr != nil {
			body["audit_warning"] = "the audit trail could not be written"
		}
		writeJSON(w, http.StatusOK, body)
	}
}
