package catalog

import (
	"context"
	"errors"
	"testing"
)

// TestPG_ProductMediaCycle is the only place the product_media SQL runs: attach, read back in
// display order, detach scoped by product, and the two constraint violations mapped to the
// sentinels the handler answers 4xx for.
func TestPG_ProductMediaCycle(t *testing.T) {
	pool := setupPG(t)
	ctx := context.Background()
	store := NewDBStore(pool)
	svc := NewService(store)
	svc.SetMediaStore(store)

	aID, err := svc.CreateProduct(ctx, Product{Title: "بالش الف", Slug: "pillow-a"})
	if err != nil {
		t.Fatalf("create product a: %v", err)
	}
	bID, err := svc.CreateProduct(ctx, Product{Title: "بالش ب", Slug: "pillow-b"})
	if err != nil {
		t.Fatalf("create product b: %v", err)
	}

	imgID, err := svc.AttachProductMedia(ctx, aID, ProductMedia{
		MediaType: MediaImage, StorageKey: "media/pillow-a-front.jpg",
		AltText: "بالش از نمای روبرو", SortOrder: 2,
	})
	if err != nil {
		t.Fatalf("attach image: %v", err)
	}
	docID, err := svc.AttachProductMedia(ctx, aID, ProductMedia{
		MediaType: MediaDocument, StorageKey: "media/pillow-a-manual.pdf", SortOrder: 1,
	})
	if err != nil {
		t.Fatalf("attach document: %v", err)
	}

	items, err := svc.ListProductMedia(ctx, aID)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("list len = %d, want 2", len(items))
	}
	// sort_order wins over insertion order: the manual (1) comes before the photo (2).
	if items[0].ID != docID || items[1].ID != imgID {
		t.Fatalf("order = [%s %s], want [%s %s]", items[0].ID, items[1].ID, docID, imgID)
	}
	if items[1].AltText != "بالش از نمای روبرو" {
		t.Fatalf("alt_text = %q", items[1].AltText)
	}
	if items[1].MediaType != MediaImage {
		t.Fatalf("media_type = %q, want IMAGE", items[1].MediaType)
	}

	// The relation is per product: b has none.
	if other, err := svc.ListProductMedia(ctx, bID); err != nil || len(other) != 0 {
		t.Fatalf("product b media = %v (%v), want empty", other, err)
	}

	// A delete scoped to the wrong product must not remove the row.
	if err := svc.DetachProductMedia(ctx, bID, imgID); !errors.Is(err, ErrProductMediaNotFound) {
		t.Fatalf("cross-product detach = %v, want ErrProductMediaNotFound", err)
	}
	if items, _ := svc.ListProductMedia(ctx, aID); len(items) != 2 {
		t.Fatalf("cross-product detach removed a row: %d left", len(items))
	}

	if err := svc.DetachProductMedia(ctx, aID, imgID); err != nil {
		t.Fatalf("detach: %v", err)
	}
	if err := svc.DetachProductMedia(ctx, aID, imgID); !errors.Is(err, ErrProductMediaNotFound) {
		t.Fatalf("second detach = %v, want ErrProductMediaNotFound", err)
	}

	// Store-level constraint mapping, bypassing the service validation: the FK violation is
	// "product does not exist" and the CHECK violation is "bad media type", both 4xx.
	if _, err := store.AttachProductMedia(ctx, ProductMedia{
		ProductID: "00000000-0000-0000-0000-000000000000", MediaType: MediaImage, StorageKey: "k",
	}); !errors.Is(err, ErrProductNotFound) {
		t.Fatalf("FK violation = %v, want ErrProductNotFound", err)
	}
	if _, err := store.AttachProductMedia(ctx, ProductMedia{
		ProductID: aID, MediaType: "AUDIO", StorageKey: "k",
	}); !errors.Is(err, ErrMediaTypeInvalid) {
		t.Fatalf("CHECK violation = %v, want ErrMediaTypeInvalid", err)
	}
	if err := store.DetachProductMedia(ctx, aID, "not-a-uuid"); !errors.Is(err, ErrProductMediaNotFound) {
		t.Fatalf("bad uuid detach = %v, want ErrProductMediaNotFound", err)
	}
}
