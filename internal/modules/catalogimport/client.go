package catalogimport

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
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

// HTTPPartner calls the Baaravar partner API (/partner/v1) per contract v0.2.
type HTTPPartner struct {
	baseURL string
	token   string
	client  *http.Client
}

// NewHTTPPartner builds the real adapter. baseURL is the Baaravar origin; token is
// the partner credential issued by `baravar partner-credential issue`.
func NewHTTPPartner(baseURL, token string, client *http.Client) *HTTPPartner {
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	return &HTTPPartner{baseURL: strings.TrimRight(baseURL, "/"), token: token, client: client}
}

func (p *HTTPPartner) do(ctx context.Context, req *http.Request) (*PartnerPage, error) {
	req.Header.Set("Authorization", "Bearer "+p.token)
	// #nosec G704 -- base URL comes from trusted deployment config (KH_BAARAVAR_BASE_URL), not user input
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrPartnerUnavailable, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))

	switch resp.StatusCode {
	case http.StatusOK, http.StatusCreated:
	case http.StatusUnauthorized:
		return nil, ErrPartnerUnauthorized
	case http.StatusForbidden:
		return nil, ErrPartnerUnauthorized
	case http.StatusGone:
		return nil, ErrSnapshotExpired
	case http.StatusNotFound:
		return nil, ErrPartnerNotFound
	default:
		return nil, fmt.Errorf("%w: status %d", ErrPartnerUnavailable, resp.StatusCode)
	}

	var page PartnerPage
	if err := json.Unmarshal(body, &page); err != nil {
		return nil, fmt.Errorf("%w: invalid JSON page: %v", ErrPartnerUnavailable, err)
	}
	return &page, nil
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
