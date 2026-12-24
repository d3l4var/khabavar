package catalogimport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	khlog "github.com/khabavar/khabavar/internal/platform/log"
)

func validPricedItem() PartnerItem {
	return PartnerItem{
		SourceProductID: "p-1", SourceProductUnitID: "pu-1", SourceUnitID: "unit-piece",
		SKU: strPtr("SKU-1"), ProductName: "کالا", UnitName: "عدد",
		ItemState: ItemStateActive, FactorNumerator: "1", FactorDenominator: "1",
		Price: &PartnerPrice{
			Status: PriceStatusPriced, AmountRial: strPtr("125000"), Currency: "IRR",
			ValidFrom: strPtr("2026-12-23T00:00:00Z"), ValidUntil: strPtr("2026-12-31T00:00:00Z"),
		},
		SourceUpdatedAt: "2026-12-23T11:00:00Z",
	}
}

func TestValidateItemAcceptsValidVariants(t *testing.T) {
	// priced active
	v, reason, _ := validateItem(validPricedItem())
	if reason != "" {
		t.Fatalf("priced active item rejected: %s", reason)
	}
	if v.PriceStatus != PriceStatusPriced || v.PriceAmountRial == nil || *v.PriceAmountRial != 125000 {
		t.Fatalf("priced normalization wrong: %+v", v)
	}
	if v.FactorNumerator != 1 || v.FactorDenominator != 1 {
		t.Fatalf("factor parse wrong: %+v", v)
	}

	// unpriced active
	it := validPricedItem()
	it.Price = &PartnerPrice{Status: PriceStatusUnpriced, Currency: "IRR"}
	if _, reason, _ := validateItem(it); reason != "" {
		t.Fatalf("unpriced active rejected: %s", reason)
	}

	// inactive tombstone without price
	it = validPricedItem()
	it.ItemState = ItemStateInactive
	it.Price = nil
	it.DeactivatedAt = strPtr("2026-12-22T00:00:00Z")
	if _, reason, _ := validateItem(it); reason != "" {
		t.Fatalf("tombstone rejected: %s", reason)
	}

	// null sku is allowed
	it = validPricedItem()
	it.SKU = nil
	if _, reason, _ := validateItem(it); reason != "" {
		t.Fatalf("null sku rejected: %s", reason)
	}
}

func TestValidateItemQuarantinesInvalid(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*PartnerItem)
		reason string
	}{
		{"unknown item_state", func(i *PartnerItem) { i.ItemState = "archived" }, ReasonUnknownEnum},
		{"unknown price status", func(i *PartnerItem) { i.Price.Status = "free" }, ReasonUnknownEnum},
		{"empty product id", func(i *PartnerItem) { i.SourceProductID = "" }, ReasonInvalidField},
		{"id with space", func(i *PartnerItem) { i.SourceUnitID = "unit piece" }, ReasonInvalidField},
		{"empty product name", func(i *PartnerItem) { i.ProductName = "" }, ReasonInvalidField},
		{"empty sku string", func(i *PartnerItem) { i.SKU = strPtr("") }, ReasonInvalidField},
		{"long sku", func(i *PartnerItem) { i.SKU = strPtr(strings.Repeat("s", 129)) }, ReasonInvalidField},
		{"zero factor", func(i *PartnerItem) { i.FactorNumerator = "0" }, ReasonInvalidFactor},
		{"leading zero factor", func(i *PartnerItem) { i.FactorNumerator = "01" }, ReasonInvalidFactor},
		{"negative factor", func(i *PartnerItem) { i.FactorNumerator = "-2" }, ReasonInvalidFactor},
		{"huge factor", func(i *PartnerItem) { i.FactorDenominator = "99999999999999999999" }, ReasonInvalidFactor},
		{"active without price", func(i *PartnerItem) { i.Price = nil }, ReasonInvalidPrice},
		{"priced missing amount", func(i *PartnerItem) { i.Price.AmountRial = nil }, ReasonInvalidPrice},
		{"priced leading zero", func(i *PartnerItem) { i.Price.AmountRial = strPtr("0125") }, ReasonInvalidPrice},
		{"priced negative", func(i *PartnerItem) { i.Price.AmountRial = strPtr("-1") }, ReasonInvalidPrice},
		{"priced int64 overflow", func(i *PartnerItem) { i.Price.AmountRial = strPtr("9223372036854775808") }, ReasonInvalidPrice},
		{"priced wrong currency", func(i *PartnerItem) { i.Price.Currency = "USD" }, ReasonInvalidPrice},
		{"validity order", func(i *PartnerItem) { i.Price.ValidUntil = strPtr("2026-12-22T00:00:00Z") }, ReasonInvalidPrice},
		{"unpriced with amount", func(i *PartnerItem) {
			i.Price = &PartnerPrice{Status: PriceStatusUnpriced, AmountRial: strPtr("10"), Currency: "IRR"}
		}, ReasonInvalidPrice},
		{"active with deactivated_at", func(i *PartnerItem) { i.DeactivatedAt = strPtr("2026-12-22T00:00:00Z") }, ReasonInvalidField},
		{"inactive without deactivated_at", func(i *PartnerItem) { i.ItemState = ItemStateInactive }, ReasonInvalidField},
		{"timestamp with offset", func(i *PartnerItem) { i.SourceUpdatedAt = "2026-12-23T15:30:00+03:30" }, ReasonInvalidTime},
		{"bad timestamp", func(i *PartnerItem) { i.SourceUpdatedAt = "not-a-time" }, ReasonInvalidTime},
	}
	for _, tc := range cases {
		it := validPricedItem()
		tc.mutate(&it)
		_, reason, detail := validateItem(it)
		if reason != tc.reason {
			t.Errorf("%s: reason = %q (%s), want %q", tc.name, reason, detail, tc.reason)
		}
		if detail == "" {
			t.Errorf("%s: empty quarantine detail", tc.name)
		}
	}
}

func validPage() *PartnerPage {
	return &PartnerPage{
		ContractVersion: ContractVersion, SnapshotID: "snap-000000000000000000001",
		SourceSystem: SourceSystem, SourceInstanceID: "00000000-0000-4000-8000-000000000001",
		GeneratedAt: "2026-12-23T12:00:00Z", ExpiresAt: "2026-12-24T12:00:00Z",
		IncludeInactive: true, PageSize: 200, HasMore: false, NextCursor: nil,
	}
}

func TestValidatePageHeader(t *testing.T) {
	if err := validatePageHeader(validPage(), "", "", 0); err != nil {
		t.Fatalf("valid page rejected: %v", err)
	}
	withCursor := validPage()
	withCursor.HasMore = true
	withCursor.NextCursor = strPtr("cursor-1")
	if err := validatePageHeader(withCursor, withCursor.SnapshotID, withCursor.SourceInstanceID, 200); err != nil {
		t.Fatalf("valid page with cursor rejected: %v", err)
	}

	cases := []struct {
		name string
		mut  func(*PartnerPage)
	}{
		{"wrong contract version", func(p *PartnerPage) { p.ContractVersion = "2.0" }},
		{"wrong source system", func(p *PartnerPage) { p.SourceSystem = "other" }},
		{"non-canonical instance", func(p *PartnerPage) { p.SourceInstanceID = "not-uuid" }},
		{"short snapshot id", func(p *PartnerPage) { p.SnapshotID = "snap-1" }},
		{"include_inactive false", func(p *PartnerPage) { p.IncludeInactive = false }},
		{"page size zero", func(p *PartnerPage) { p.PageSize = 0 }},
		{"page size 501", func(p *PartnerPage) { p.PageSize = 501 }},
		{"items exceed page size", func(p *PartnerPage) { p.PageSize = 1; p.Items = make([]PartnerItem, 2) }},
		{"non-UTC timestamp", func(p *PartnerPage) { p.GeneratedAt = "2026-12-23T12:00:00+03:30" }},
		{"expires before generated", func(p *PartnerPage) { p.ExpiresAt = "2026-12-23T11:00:00Z" }},
		{"has_more without cursor", func(p *PartnerPage) { p.HasMore = true }},
		{"terminal with cursor", func(p *PartnerPage) { p.NextCursor = strPtr("cursor-x") }},
	}
	for _, tc := range cases {
		p := validPage()
		tc.mut(p)
		if err := validatePageHeader(p, "", "", 0); !errors.Is(err, ErrInvalidPage) {
			t.Errorf("%s: expected ErrInvalidPage, got %v", tc.name, err)
		}
	}

	// mismatches against the run identity
	p := validPage()
	if err := validatePageHeader(p, "snap-other-0000000000001", "", 0); !errors.Is(err, ErrInvalidPage) {
		t.Errorf("snapshot mismatch must be rejected, got %v", err)
	}
	if err := validatePageHeader(p, p.SnapshotID, "11111111-1111-4111-8111-111111111111", 0); !errors.Is(err, ErrInvalidPage) {
		t.Errorf("instance mismatch must be rejected, got %v", err)
	}
	if err := validatePageHeader(p, p.SnapshotID, p.SourceInstanceID, 100); !errors.Is(err, ErrInvalidPage) {
		t.Errorf("page_size mismatch must be rejected, got %v", err)
	}
}

func TestHTTPPartnerMapsStatuses(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		if r.Header.Get("Authorization") != "Bearer testcred" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":"unauthenticated"}`))
			return
		}
		switch r.URL.Path {
		case "/partner/v1/catalog/snapshots":
			if r.Header.Get("Idempotency-Key") == "" {
				t.Errorf("Idempotency-Key header missing on create")
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"contract_version":"1.0","snapshot_id":"snap-000000000000000000001","items":[],"has_more":false,"next_cursor":null}`))
		case "/partner/v1/catalog/snapshots/snap-expired/pages":
			w.WriteHeader(http.StatusGone)
		case "/partner/v1/catalog/snapshots/snap-broken/pages":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"contract_version":"1.0","items":[],"has_more":false,"next_cursor":null}`))
		}
	}))
	defer srv.Close()

	client := NewHTTPPartner(srv.URL, "testcred", srv.Client())
	ctx := context.Background()

	page, err := client.CreateSnapshot(ctx, SnapshotRequest{IncludeInactive: true, IdempotencyKey: "imp-1"})
	if err != nil || page.SnapshotID == "" {
		t.Fatalf("create snapshot: page=%v err=%v", page, err)
	}
	if _, err := client.GetPage(ctx, "snap-ok", "cursor-1"); err != nil {
		t.Fatalf("get page: %v", err)
	}
	if _, err := client.GetPage(ctx, "snap-expired", "c"); !errors.Is(err, ErrSnapshotExpired) {
		t.Fatalf("410 must map to ErrSnapshotExpired, got %v", err)
	}
	if _, err := client.GetPage(ctx, "snap-broken", "c"); !errors.Is(err, ErrPartnerUnavailable) {
		t.Fatalf("500 must map to ErrPartnerUnavailable, got %v", err)
	}
	unauthClient := NewHTTPPartner(srv.URL, "wrongcred", srv.Client())
	if _, err := unauthClient.CreateSnapshot(ctx, SnapshotRequest{IncludeInactive: true, IdempotencyKey: "imp-2"}); !errors.Is(err, ErrPartnerUnauthorized) {
		t.Fatalf("401 must map to ErrPartnerUnauthorized, got %v", err)
	}
	if len(calls) == 0 || !strings.Contains(calls[0], "POST /partner/v1/catalog/snapshots") {
		t.Fatalf("unexpected calls: %v", calls)
	}
}

func TestMockPartnerProducesValidPages(t *testing.T) {
	mock := NewMockPartner()
	ctx := context.Background()
	page1, err := mock.CreateSnapshot(ctx, SnapshotRequest{IncludeInactive: true, IdempotencyKey: "k"})
	if err != nil {
		t.Fatalf("mock create: %v", err)
	}
	if err := validatePageHeader(page1, "", "", 0); err != nil {
		t.Fatalf("mock page1 invalid: %v", err)
	}
	for _, it := range page1.Items {
		if _, reason, detail := validateItem(it); reason != "" {
			t.Fatalf("mock item invalid: %s (%s)", reason, detail)
		}
	}
	page2, err := mock.GetPage(ctx, page1.SnapshotID, *page1.NextCursor)
	if err != nil {
		t.Fatalf("mock page2: %v", err)
	}
	if err := validatePageHeader(page2, page1.SnapshotID, page1.SourceInstanceID, page1.PageSize); err != nil {
		t.Fatalf("mock page2 invalid: %v", err)
	}
	if _, err := mock.GetPage(ctx, page1.SnapshotID, "wrong-cursor"); !errors.Is(err, ErrPartnerNotFound) {
		t.Fatalf("mock unknown cursor must map to ErrPartnerNotFound, got %v", err)
	}
}

// TestPartnerClientErrorsNeverLeakTokenOrCursor: KEY-SEC-001 §7.2 log/error capture
// evidence — the partner bearer token and the paging cursor must never appear in
// returned error text or in emitted slog output.
func TestPartnerClientErrorsNeverLeakTokenOrCursor(t *testing.T) {
	const sentinelToken = "pcred_SENTINEL_TOKEN_0000000000000000000000000000000000000000"
	const sentinelCursor = "SENTINEL-CURSOR-0000000000000000000000000000000000000000000000000000"

	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(old)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"code":"boom"}`))
	}))
	defer server.Close()

	client := NewHTTPPartner(server.URL, sentinelToken, server.Client())
	ctx := context.Background()

	_, errCreate := client.CreateSnapshot(ctx, SnapshotRequest{IncludeInactive: true, IdempotencyKey: "imp-secret-check"})
	if errCreate == nil {
		t.Fatal("expected error from 500 partner response")
	}
	_, errPage := client.GetPage(ctx, "snap-secret-sentinel-00000001", sentinelCursor)
	if errPage == nil {
		t.Fatal("expected error from 500 partner page response")
	}
	for name, err := range map[string]error{"create": errCreate, "page": errPage} {
		msg := err.Error()
		if strings.Contains(msg, sentinelToken) {
			t.Errorf("%s error must not contain the partner token", name)
		}
		if strings.Contains(msg, sentinelCursor) {
			t.Errorf("%s error must not contain the cursor", name)
		}
		if strings.Contains(strings.ToLower(msg), "authorization") || strings.Contains(strings.ToLower(msg), "bearer") {
			t.Errorf("%s error must not describe credentials: %q", name, msg)
		}
	}
	if strings.Contains(logs.String(), sentinelToken) || strings.Contains(logs.String(), sentinelCursor) {
		t.Fatalf("captured slog output must not contain the token or cursor: %q", logs.String())
	}
}

func validEmptyPageJSON() string {
	return `{"contract_version":"1.0","snapshot_id":"snap-000000000000000000001","items":[],"has_more":false,"next_cursor":null}`
}

// TestHTTPPartnerRetriesRateLimitAfterRetryAfter: a 429 must be retried only after
// Retry-After (with jitter applied on top), and succeed once the producer recovers.
func TestHTTPPartnerRetriesRateLimitAfterRetryAfter(t *testing.T) {
	var mu sync.Mutex
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests++
		n := requests
		mu.Unlock()
		if n <= 2 {
			w.Header().Set("Retry-After", "3")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"type":"urn:keyavar:problem:rate_limited","code":"rate_limited","retryable":true}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(validEmptyPageJSON()))
	}))
	defer server.Close()

	var sleeps []time.Duration
	client := NewHTTPPartner(server.URL, "tok", server.Client())
	client.sleep = func(_ context.Context, d time.Duration) error { sleeps = append(sleeps, d); return nil }
	client.jitter = func(d time.Duration) time.Duration { return d }

	if _, err := client.GetPage(context.Background(), "snap-000000000000000000001", "cursor-1"); err != nil {
		t.Fatalf("GetPage after rate-limit retries: %v", err)
	}
	if len(sleeps) != 2 || sleeps[0] != 3*time.Second || sleeps[1] != 3*time.Second {
		t.Fatalf("expected two 3s waits honouring Retry-After, got %v", sleeps)
	}
	if requests != 3 {
		t.Fatalf("expected 3 requests, got %d", requests)
	}
}

func TestDefaultJitterBounds(t *testing.T) {
	base := 10 * time.Second
	for i := 0; i < 40; i++ {
		d := defaultJitter(base)
		if d < base || d >= base+base/5 {
			t.Fatalf("jitter out of 0-20%% bounds: %v", d)
		}
	}
}

// TestHTTPPartnerRetryBoundsAndClassification covers bounded retries for 429, 503 and
// retryable/non-retryable 500 responses and the sentinel each one produces.
func TestHTTPPartnerRetryBoundsAndClassification(t *testing.T) {
	cases := []struct {
		name      string
		status    int
		body      string
		retryHdr  string
		maxRet    int
		wantErr   error
		wantCalls int
		wantSleep []time.Duration
	}{
		{"rate limit exhausted", http.StatusTooManyRequests, `{"retryable":true}`, "", 2, ErrPartnerRateLimited, 3, []time.Duration{time.Second, time.Second}},
		{"rate limit honours header", http.StatusTooManyRequests, `{"retryable":true}`, "5", 1, ErrPartnerRateLimited, 2, []time.Duration{5 * time.Second}},
		{"503 exhausted backoff", http.StatusServiceUnavailable, `{"retryable":true}`, "", 2, ErrPartnerUnavailable, 3, []time.Duration{time.Second, 2 * time.Second}},
		{"503 honours retry-after", http.StatusServiceUnavailable, `{"retryable":true}`, "7", 1, ErrPartnerUnavailable, 2, []time.Duration{7 * time.Second}},
		{"500 retryable exhausted", http.StatusInternalServerError, `{"retryable":true}`, "", 1, ErrPartnerUnavailable, 2, []time.Duration{time.Second}},
		{"500 non-retryable immediate", http.StatusInternalServerError, `{"retryable":false}`, "", 3, ErrPartnerUnavailable, 1, nil},
		{"500 plain body immediate", http.StatusInternalServerError, `oops`, "", 3, ErrPartnerUnavailable, 1, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if tc.retryHdr != "" {
					w.Header().Set("Retry-After", tc.retryHdr)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			var sleeps []time.Duration
			client := NewHTTPPartner(server.URL, "tok", server.Client())
			client.maxRetries = tc.maxRet
			client.sleep = func(_ context.Context, d time.Duration) error { sleeps = append(sleeps, d); return nil }
			client.jitter = func(d time.Duration) time.Duration { return d }
			_, err := client.GetPage(context.Background(), "snap-000000000000000000001", "c")
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
			if calls != tc.wantCalls {
				t.Fatalf("calls = %d, want %d", calls, tc.wantCalls)
			}
			if len(sleeps) != len(tc.wantSleep) {
				t.Fatalf("sleeps = %v, want %v", sleeps, tc.wantSleep)
			}
			for i := range sleeps {
				if sleeps[i] != tc.wantSleep[i] {
					t.Fatalf("sleeps = %v, want %v", sleeps, tc.wantSleep)
				}
			}
		})
	}
}

// TestHTTPPartnerRetryable500Recovers: a retryable 500 followed by success must recover.
func TestHTTPPartnerRetryable500Recovers(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"retryable":true}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(validEmptyPageJSON()))
	}))
	defer server.Close()
	var sleeps []time.Duration
	client := NewHTTPPartner(server.URL, "tok", server.Client())
	client.sleep = func(_ context.Context, d time.Duration) error { sleeps = append(sleeps, d); return nil }
	client.jitter = func(d time.Duration) time.Duration { return d }
	if _, err := client.CreateSnapshot(context.Background(), SnapshotRequest{IncludeInactive: true, IdempotencyKey: "imp-1"}); err != nil {
		t.Fatalf("retryable 500 must recover: %v", err)
	}
	if calls != 2 || len(sleeps) != 1 || sleeps[0] != time.Second {
		t.Fatalf("calls=%d sleeps=%v", calls, sleeps)
	}
}

// TestWriteImportErrRateLimited: exhausted partner rate limiting surfaces as 429
// partner_rate_limited (retryable) instead of a generic 502.
func TestWriteImportErrRateLimited(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/x", nil)
	rec := httptest.NewRecorder()
	writeImportErr(rec, req, fmt.Errorf("%w: after 4 retries", ErrPartnerRateLimited))
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"code":"partner_rate_limited"`) {
		t.Fatalf("expected partner_rate_limited code, got %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "trace_id") {
		t.Fatalf("no trace_id must be emitted when the request has no trace context: %s", rec.Body.String())
	}
	reqTrace := httptest.NewRequest(http.MethodPost, "/x", nil).WithContext(khlog.WithTrace(context.Background(), "trace-err-12345678"))
	rec = httptest.NewRecorder()
	writeImportErr(rec, reqTrace, ErrPartnerUnavailable)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("unavailable must stay 502, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"trace_id":"trace-err-12345678"`) {
		t.Fatalf("error body must carry the request trace id, got %s", rec.Body.String())
	}
}

// TestPartnerPageIgnoresUnknownFields covers NFR-13: additive unknown fields are
// ignored by the consumer decoder (contract compatibility), while validation still
// applies to the known fields.
func TestPartnerPageIgnoresUnknownFields(t *testing.T) {
	page := validPage()
	page.PageSize = 10
	page.Items = []PartnerItem{validPricedItem()}
	raw, err := json.Marshal(page)
	if err != nil {
		t.Fatalf("marshal page: %v", err)
	}
	var generic map[string]any
	if err := json.Unmarshal(raw, &generic); err != nil {
		t.Fatalf("unmarshal map: %v", err)
	}
	generic["future_top_level"] = map[string]any{"nested": true}
	items := generic["items"].([]any)
	items[0].(map[string]any)["future_item_field"] = "ignored"
	generic["items"] = items
	futureRaw, err := json.Marshal(generic)
	if err != nil {
		t.Fatalf("marshal extended page: %v", err)
	}
	var decoded PartnerPage
	if err := json.Unmarshal(futureRaw, &decoded); err != nil {
		t.Fatalf("consumer decoder must ignore unknown fields: %v", err)
	}
	if err := validatePageHeader(&decoded, "", "", 0); err != nil {
		t.Fatalf("page with unknown fields must remain valid: %v", err)
	}
	if _, reason, detail := validateItem(decoded.Items[0]); reason != "" {
		t.Fatalf("item with unknown field must remain valid: %s (%s)", reason, detail)
	}
	// unknown enum values are still quarantined, not ignored
	decoded.Items[0].ItemState = "future_state"
	if _, reason, _ := validateItem(decoded.Items[0]); reason != ReasonUnknownEnum {
		t.Fatalf("unknown enum must be quarantined, got %q", reason)
	}
}

// TestAdminMutationsRejectOversizedBody: KEY-SEC-001 §7.3 — oversized JSON bodies on
// the admin mutations are rejected with 413 before touching the service (nil service is
// safe to pass because decoding fails first).
func TestAdminMutationsRejectOversizedBody(t *testing.T) {
	var svc *Service
	huge := `{"variant_id":"` + strings.Repeat("a", maxAdminBodyBytes+100) + `"}`
	for name, h := range map[string]http.HandlerFunc{
		"mapping":  SetMappingHandler(svc),
		"decision": DecideProposalHandler(svc),
	} {
		req := httptest.NewRequest(http.MethodPatch, "/x", strings.NewReader(huge))
		rec := httptest.NewRecorder()
		h(rec, req)
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("%s: expected 413 for oversized body, got %d: %s", name, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"code":"payload_too_large"`) {
			t.Fatalf("%s: expected payload_too_large code, got %s", name, rec.Body.String())
		}
		// malformed small body still maps to 400 invalid_body
		req = httptest.NewRequest(http.MethodPatch, "/x", strings.NewReader("{bad"))
		rec = httptest.NewRecorder()
		h(rec, req)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"code":"invalid_body"`) {
			t.Fatalf("%s: malformed body must be 400 invalid_body, got %d %s", name, rec.Code, rec.Body.String())
		}
	}
}
