package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// memMediaStore is an in-memory ProductMediaStore. It records what the service handed it so a
// test can assert the normalisation (an omitted media_type must arrive as IMAGE).
type memMediaStore struct {
	items  []ProductMedia
	seq    int
	lastIn ProductMedia
}

func (m *memMediaStore) ListProductMedia(_ context.Context, productID string) ([]ProductMedia, error) {
	out := []ProductMedia{}
	for _, it := range m.items {
		if it.ProductID == productID {
			out = append(out, it)
		}
	}
	return out, nil
}

func (m *memMediaStore) AttachProductMedia(_ context.Context, pm ProductMedia) (string, error) {
	m.seq++
	m.lastIn = pm
	pm.ID = "pm-" + itoa(m.seq)
	m.items = append(m.items, pm)
	return pm.ID, nil
}

func (m *memMediaStore) DetachProductMedia(_ context.Context, productID, mediaID string) error {
	for i, it := range m.items {
		if it.ID == mediaID && it.ProductID == productID {
			m.items = append(m.items[:i], m.items[i+1:]...)
			return nil
		}
	}
	return ErrProductMediaNotFound
}

// mediaFixture returns a service over the in-memory catalog store with one product.
func mediaFixture(t *testing.T) (*Service, *memMediaStore, string) {
	t.Helper()
	ms := newMemStore()
	svc := NewService(ms)
	pid, err := svc.CreateProduct(context.Background(), Product{Title: "بالش", Slug: "pillow"})
	if err != nil {
		t.Fatalf("create product: %v", err)
	}
	media := &memMediaStore{}
	svc.SetMediaStore(media)
	return svc, media, pid
}

// TestAttachProductMedia_Validation is the refusal table: every client mistake must be a
// sentinel the handler maps to 4xx, never a driver error that surfaces as 500.
func TestAttachProductMedia_Validation(t *testing.T) {
	svc, media, pid := mediaFixture(t)
	ctx := context.Background()

	cases := []struct {
		name string
		pid  string
		in   ProductMedia
		want error
	}{
		{"invalid media type", pid, ProductMedia{MediaType: "AUDIO", StorageKey: "k"}, ErrMediaTypeInvalid},
		{"empty storage key", pid, ProductMedia{MediaType: MediaImage}, ErrMediaStorageKeyRequired},
		{"alt text too long", pid, ProductMedia{StorageKey: "k", AltText: strings.Repeat("ب", 501)}, ErrMediaAltTextTooLong},
		{"unknown product", "no-such-product", ProductMedia{StorageKey: "k"}, ErrProductNotFound},
		{"empty product id", "", ProductMedia{StorageKey: "k"}, ErrProductNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.AttachProductMedia(ctx, tc.pid, tc.in)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}

	// An omitted media_type is normalised to IMAGE (the column default), not rejected.
	id, err := svc.AttachProductMedia(ctx, pid, ProductMedia{StorageKey: "media/1.jpg"})
	if err != nil {
		t.Fatalf("attach: %v", err)
	}
	if id == "" {
		t.Fatal("attach returned no id")
	}
	if media.lastIn.MediaType != MediaImage {
		t.Fatalf("media_type = %q, want %q", media.lastIn.MediaType, MediaImage)
	}
	if media.lastIn.ProductID != pid {
		t.Fatalf("product_id = %q, want %q (the path must win over the body)", media.lastIn.ProductID, pid)
	}
}

// TestProductMediaHandlers drives the three routes through their handlers.
func TestProductMediaHandlers(t *testing.T) {
	svc, _, pid := mediaFixture(t)

	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/products/"+pid+"/media", strings.NewReader(body))
		req.SetPathValue("productId", pid)
		w := httptest.NewRecorder()
		AttachProductMediaHandler(svc)(w, req)
		return w
	}

	if w := post(`{"storage_key":"media/a.jpg","alt_text":"بالش"} `); w.Code != http.StatusCreated {
		t.Fatalf("attach status = %d, body %s", w.Code, w.Body.String())
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(post(`{"storage_key":"media/b.jpg"}`).Body.Bytes(), &created); err != nil {
		t.Fatalf("decode attach body: %v", err)
	}
	if created.ID == "" {
		t.Fatal("attach answered 201 with no id")
	}

	// A malformed body is a 400 with a code, not a 500.
	if w := post(`{`); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "invalid_body") {
		t.Fatalf("bad body: status %d body %s", w.Code, w.Body.String())
	}
	// An invalid media type must reach the mapper's 400 branch.
	if w := post(`{"storage_key":"k","media_type":"AUDIO"}`); w.Code != http.StatusBadRequest ||
		!strings.Contains(w.Body.String(), "invalid_media_type") {
		t.Fatalf("invalid type: status %d body %s", w.Code, w.Body.String())
	}

	// List: 200 with the two attachments.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/products/"+pid+"/media", nil)
	req.SetPathValue("productId", pid)
	w := httptest.NewRecorder()
	ListProductMediaHandler(svc)(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("list status = %d, body %s", w.Code, w.Body.String())
	}
	var listed struct {
		Data  []ProductMedia `json:"data"`
		Total int            `json:"total"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if listed.Total != 2 || len(listed.Data) != 2 {
		t.Fatalf("list total = %d len = %d, want 2/2", listed.Total, len(listed.Data))
	}

	// Detach: 200, then the same id is a 404 with a code.
	del := func(pid, mid string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodDelete, "/api/v1/admin/products/"+pid+"/media/"+mid, nil)
		r.SetPathValue("productId", pid)
		r.SetPathValue("mediaId", mid)
		rec := httptest.NewRecorder()
		DetachProductMediaHandler(svc)(rec, r)
		return rec
	}
	if rec := del(pid, created.ID); rec.Code != http.StatusOK {
		t.Fatalf("detach status = %d, body %s", rec.Code, rec.Body.String())
	}
	if rec := del(pid, created.ID); rec.Code != http.StatusNotFound ||
		!strings.Contains(rec.Body.String(), "product_media_not_found") {
		t.Fatalf("second detach: status %d body %s", rec.Code, rec.Body.String())
	}
	// An empty media id must be a 404, not a delete of everything.
	if rec := del(pid, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("empty media id: status %d body %s", rec.Code, rec.Body.String())
	}

	// An unknown product on the list route is a 404, not an empty 200.
	r2 := httptest.NewRequest(http.MethodGet, "/api/v1/admin/products/nope/media", nil)
	r2.SetPathValue("productId", "nope")
	w2 := httptest.NewRecorder()
	ListProductMediaHandler(svc)(w2, r2)
	if w2.Code != http.StatusNotFound {
		t.Fatalf("unknown product list: status %d body %s", w2.Code, w2.Body.String())
	}
}

// TestProductMediaStoreUnconfigured pins the unwired case: a service without a media store
// answers 500 rather than pretending the product has no images.
func TestProductMediaStoreUnconfigured(t *testing.T) {
	svc := NewService(newMemStore())
	if _, err := svc.ListProductMedia(context.Background(), "x"); !errors.Is(err, ErrProductMediaUnsupported) {
		t.Fatalf("got %v, want ErrProductMediaUnsupported", err)
	}
	if err := svc.DetachProductMedia(context.Background(), "x", "y"); !errors.Is(err, ErrProductMediaUnsupported) {
		t.Fatalf("got %v, want ErrProductMediaUnsupported", err)
	}
}
