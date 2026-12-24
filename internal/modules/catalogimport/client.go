package catalogimport

import (
	"bytes"
	"context"
	cryptorand "crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// SnapshotRequest is the producer create-snapshot request (§4.1).
type SnapshotRequest struct {
	IncludeInactive bool
	PageSize        int
	IdempotencyKey  string
}

// PartnerSource is the Baaravar partner catalog seam (ADR-ARCH-011: swappable by
// configuration alone — KH_PARTNER_ADAPTER=mock|baaravar). It is the only place that
// knows the producer wire format.
type PartnerSource interface {
	CreateSnapshot(ctx context.Context, req SnapshotRequest) (*PartnerPage, error)
	GetPage(ctx context.Context, snapshotID, cursor string) (*PartnerPage, error)
}

// defaultPartnerRetries bounds retries for retryable partner responses (429/503 and
// retryable 500) so an import cannot spin forever on a broken producer.
const defaultPartnerRetries = 4

// HTTPPartner calls the Baaravar partner API (/partner/v1) per contract v0.2.
type HTTPPartner struct {
	baseURL    string
	token      string
	client     *http.Client
	maxRetries int
	sleep      func(context.Context, time.Duration) error
	jitter     func(time.Duration) time.Duration
}

// NewHTTPPartner builds the real adapter. baseURL is the Baaravar origin; token is
// the partner credential issued by `baravar partner-credential issue`.
func NewHTTPPartner(baseURL, token string, client *http.Client) *HTTPPartner {
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	return &HTTPPartner{
		baseURL: strings.TrimRight(baseURL, "/"), token: token, client: client,
		maxRetries: defaultPartnerRetries, sleep: sleepCtx, jitter: defaultJitter,
	}
}

func (p *HTTPPartner) do(ctx context.Context, req *http.Request) (*PartnerPage, error) {
	req.Header.Set("Authorization", "Bearer "+p.token)
	maxRetries := p.maxRetries
	if maxRetries < 0 {
		maxRetries = 0
	}
	attempt := 0
	for {
		// #nosec G704 -- base URL comes from trusted deployment config (KH_BAARAVAR_BASE_URL), not user input
		resp, err := p.client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrPartnerUnavailable, err)
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		_ = resp.Body.Close()

		var delay time.Duration
		switch resp.StatusCode {
		case http.StatusOK, http.StatusCreated:
			var page PartnerPage
			if err := json.Unmarshal(body, &page); err != nil {
				return nil, fmt.Errorf("%w: invalid JSON page: %v", ErrPartnerUnavailable, err)
			}
			return &page, nil
		case http.StatusUnauthorized, http.StatusForbidden:
			return nil, ErrPartnerUnauthorized
		case http.StatusGone:
			return nil, ErrSnapshotExpired
		case http.StatusNotFound:
			return nil, ErrPartnerNotFound
		case http.StatusTooManyRequests:
			// §8: retry only after Retry-After, with jitter.
			if attempt >= maxRetries {
				return nil, fmt.Errorf("%w (after %d retries)", ErrPartnerRateLimited, attempt)
			}
			delay = parseRetryAfter(resp.Header.Get("Retry-After"), time.Second)
		case http.StatusServiceUnavailable:
			// §8: retry after Retry-After with bounded exponential backoff.
			if attempt >= maxRetries {
				return nil, fmt.Errorf("%w: status 503 after %d retries", ErrPartnerUnavailable, attempt)
			}
			delay = parseRetryAfter(resp.Header.Get("Retry-After"), time.Second<<uint(attempt))
			if delay > 30*time.Second {
				delay = 30 * time.Second
			}
		case http.StatusInternalServerError:
			// §8: retry only when retryable=true, bounded.
			if !problemRetryable(body) || attempt >= maxRetries {
				return nil, fmt.Errorf("%w: status 500", ErrPartnerUnavailable)
			}
			delay = time.Second << uint(attempt)
			if delay > 30*time.Second {
				delay = 30 * time.Second
			}
		default:
			return nil, fmt.Errorf("%w: status %d", ErrPartnerUnavailable, resp.StatusCode)
		}

		if err := p.wait(ctx, delay); err != nil {
			return nil, err
		}
		attempt++
		if req.GetBody != nil {
			next, err := req.GetBody()
			if err != nil {
				return nil, fmt.Errorf("%w: rewind request body: %v", ErrPartnerUnavailable, err)
			}
			req.Body = next
		}
	}
}

// wait sleeps for delay plus jitter, honouring context cancellation.
func (p *HTTPPartner) wait(ctx context.Context, base time.Duration) error {
	if base <= 0 {
		base = time.Second
	}
	d := base
	if p.jitter != nil {
		d = p.jitter(base)
	}
	if d < 0 {
		d = 0
	}
	if p.sleep != nil {
		return p.sleep(ctx, d)
	}
	return sleepCtx(ctx, d)
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// defaultJitter adds 0–20% to the base delay (contract §8 "with jitter") using
// crypto/rand so gosec does not treat it as weak randomness.
func defaultJitter(base time.Duration) time.Duration {
	if base <= 0 {
		return base
	}
	var b [2]byte
	n := 0
	if _, err := cryptorand.Read(b[:]); err == nil {
		n = int(b[0])<<8 | int(b[1])
	}
	extra := time.Duration(n%200) * base / 1000 // 0..19.9% of base
	return base + extra
}

// parseRetryAfter reads an integer-seconds Retry-After header, falling back to def
// when the header is missing or malformed.
func parseRetryAfter(v string, def time.Duration) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return def
	}
	return time.Duration(n) * time.Second
}

// problemRetryable reports whether a problem+json body marks the failure retryable.
func problemRetryable(body []byte) bool {
	var p struct {
		Retryable bool `json:"retryable"`
	}
	return json.Unmarshal(body, &p) == nil && p.Retryable
}

// CreateSnapshot calls POST /partner/v1/catalog/snapshots and returns the first page.
func (p *HTTPPartner) CreateSnapshot(ctx context.Context, req SnapshotRequest) (*PartnerPage, error) {
	payload := map[string]any{"include_inactive": req.IncludeInactive}
	if req.PageSize > 0 {
		payload["page_size"] = req.PageSize
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, // #nosec G704 -- trusted config base URL
		p.baseURL+"/partner/v1/catalog/snapshots", bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if req.IdempotencyKey != "" {
		httpReq.Header.Set("Idempotency-Key", req.IdempotencyKey)
	}
	return p.do(ctx, httpReq)
}

// GetPage calls GET /partner/v1/catalog/snapshots/{id}/pages?cursor=...; the cursor is
// replayed unchanged (§4.2) and never logged.
func (p *HTTPPartner) GetPage(ctx context.Context, snapshotID, cursor string) (*PartnerPage, error) {
	u := p.baseURL + "/partner/v1/catalog/snapshots/" + url.PathEscape(snapshotID) +
		"/pages?cursor=" + url.QueryEscape(cursor)
	// #nosec G704 -- trusted config base URL; path/query values are escaped
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	return p.do(ctx, httpReq)
}

// MockPartner is the offline mock of the producer seam (ADR-ARCH-011): two pages with
// one priced, one unpriced and one inactive tombstone item. Used with
// KH_PARTNER_ADAPTER=mock and in tests.
type MockPartner struct {
	InstanceID string
	SnapshotID string
	Now        func() time.Time
}

// NewMockPartner creates the default two-page mock snapshot.
func NewMockPartner() *MockPartner {
	return &MockPartner{
		InstanceID: "00000000-0000-4000-8000-0000000000aa",
		SnapshotID: "snap-mock-00000000000000000001",
		Now:        time.Now,
	}
}

func (m *MockPartner) now() time.Time {
	if m.Now != nil {
		return m.Now().UTC()
	}
	return time.Now().UTC()
}

func (m *MockPartner) basePage(generated time.Time) PartnerPage {
	ts := generated.Format("2006-01-02T15:04:05Z")
	return PartnerPage{
		ContractVersion:  ContractVersion,
		SnapshotID:       m.SnapshotID,
		SourceSystem:     SourceSystem,
		SourceInstanceID: m.InstanceID,
		GeneratedAt:      ts,
		ExpiresAt:        generated.Add(24 * time.Hour).Format("2006-01-02T15:04:05Z"),
		IncludeInactive:  true,
		PageSize:         2,
	}
}

func strPtr(s string) *string { return &s }

// CreateSnapshot returns the first mock page.
func (m *MockPartner) CreateSnapshot(_ context.Context, _ SnapshotRequest) (*PartnerPage, error) {
	gen := m.now()
	page := m.basePage(gen)
	page.Items = []PartnerItem{
		{
			SourceProductID: "mock-product-1", SourceProductUnitID: "mock-unit-1", SourceUnitID: "unit-piece",
			SKU: strPtr("MOCK-SKU-1"), ProductName: "کالای نمونه ۱", UnitName: "عدد",
			ItemState: ItemStateActive, FactorNumerator: "1", FactorDenominator: "1",
			Price: &PartnerPrice{
				Status: PriceStatusPriced, AmountRial: strPtr("125000"), Currency: "IRR",
				ValidFrom: strPtr("2026-12-23T00:00:00Z"), ValidUntil: nil,
			},
			SourceUpdatedAt: gen.Add(-2 * time.Hour).Format("2006-01-02T15:04:05Z"),
		},
		{
			SourceProductID: "mock-product-2", SourceProductUnitID: "mock-unit-2", SourceUnitID: "unit-piece",
			SKU: nil, ProductName: "کالای بدون قیمت", UnitName: "عدد",
			ItemState: ItemStateActive, FactorNumerator: "1", FactorDenominator: "1",
			Price:           &PartnerPrice{Status: PriceStatusUnpriced, Currency: "IRR"},
			SourceUpdatedAt: gen.Add(-2 * time.Hour).Format("2006-01-02T15:04:05Z"),
		},
	}
	page.HasMore = true
	page.NextCursor = strPtr("mock-cursor-2")
	return &page, nil
}

// GetPage serves the terminal mock page for cursor "mock-cursor-2".
func (m *MockPartner) GetPage(_ context.Context, snapshotID, cursor string) (*PartnerPage, error) {
	if snapshotID != m.SnapshotID || cursor != "mock-cursor-2" {
		return nil, ErrPartnerNotFound
	}
	gen := m.now()
	page := m.basePage(gen)
	deact := gen.Add(-24 * time.Hour).Format("2006-01-02T15:04:05Z")
	page.Items = []PartnerItem{
		{
			SourceProductID: "mock-product-3", SourceProductUnitID: "mock-unit-3", SourceUnitID: "unit-piece",
			SKU: strPtr("MOCK-SKU-3"), ProductName: "کالای غیرفعال", UnitName: "عدد",
			ItemState: ItemStateInactive, FactorNumerator: "1", FactorDenominator: "1",
			Price: nil, SourceUpdatedAt: deact, DeactivatedAt: strPtr(deact),
		},
	}
	page.HasMore = false
	return &page, nil
}

var _ PartnerSource = (*HTTPPartner)(nil)
var _ PartnerSource = (*MockPartner)(nil)
