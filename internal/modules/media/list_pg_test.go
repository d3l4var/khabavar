package media

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/khabavar/khabavar/internal/platform/testpg"
	"github.com/khabavar/khabavar/migrations"
)

// TestPG_MediaLibrary covers the read side: the panel could upload a file and then had no way to
// see it again, so losing the id from the upload response meant losing the file.
func TestPG_MediaLibrary(t *testing.T) {
	pool, cleanup := testpg.Setup(t)
	t.Cleanup(cleanup)
	if err := migrations.ApplyAll(context.Background(), pool, nil); err != nil {
		t.Fatalf("migrations: %v", err)
	}
	svc := NewService(NewDBStore(pool), NewLocalStorage(t.TempDir()))
	ctx := context.Background()

	// An empty library is an empty list, not an error.
	assets, total, err := svc.ListAssets(ctx, "", 1, 20)
	if err != nil {
		t.Fatalf("empty library: %v", err)
	}
	if total != 0 || len(assets) != 0 {
		t.Fatalf("empty library = %d rows / total %d", len(assets), total)
	}

	upload := func(mediaType, name string) {
		t.Helper()
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		_ = mw.WriteField("media_type", mediaType)
		_ = mw.WriteField("alt_text", "توضیح "+name)
		fw, _ := mw.CreateFormFile("file", name)
		_, _ = fw.Write([]byte("binary-" + name))
		_ = mw.Close()
		r := httptest.NewRequest(http.MethodPost, "/api/v1/admin/media", &buf)
		r.Header.Set("Content-Type", mw.FormDataContentType())
		rec := httptest.NewRecorder()
		UploadHandler(svc)(rec, r)
		if rec.Code != http.StatusCreated {
			t.Fatalf("upload %s = %d: %s", name, rec.Code, rec.Body.String())
		}
	}
	upload("IMAGE", "one.png")
	upload("IMAGE", "two.png")
	upload("DOCUMENT", "spec.pdf")

	// The whole library, newest first.
	assets, total, err = svc.ListAssets(ctx, "", 1, 20)
	if err != nil {
		t.Fatalf("library: %v", err)
	}
	if total != 3 || len(assets) != 3 {
		t.Fatalf("library = %d rows / total %d, want 3", len(assets), total)
	}

	// The filter narrows, and the total follows it — that is what makes the page count honest.
	images, imgTotal, err := svc.ListAssets(ctx, "IMAGE", 1, 20)
	if err != nil {
		t.Fatalf("images: %v", err)
	}
	if imgTotal != 2 || len(images) != 2 {
		t.Fatalf("images = %d rows / total %d, want 2", len(images), imgTotal)
	}
	for _, a := range images {
		if a.MediaType != "IMAGE" {
			t.Fatalf("filter leaked a %s asset", a.MediaType)
		}
	}

	// Paging: two rows at size 2 means page 2 holds one.
	page2, _, err := svc.ListAssets(ctx, "", 2, 2)
	if err != nil {
		t.Fatalf("page 2: %v", err)
	}
	if len(page2) != 1 {
		t.Fatalf("page 2 of 3 at size 2 = %d rows", len(page2))
	}

	// The handler carries the envelope the panel reads.
	rec := httptest.NewRecorder()
	ListAssetsHandler(svc)(rec, httptest.NewRequest(http.MethodGet,
		"/api/v1/admin/media?media_type=IMAGE&page=1&page_size=10", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("handler = %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Data     []Asset `json:"data"`
		Page     int     `json:"page"`
		PageSize int     `json:"page_size"`
		Total    int     `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if body.Total != 2 || len(body.Data) != 2 || body.PageSize != 10 {
		t.Fatalf("body = %+v", body)
	}
}
