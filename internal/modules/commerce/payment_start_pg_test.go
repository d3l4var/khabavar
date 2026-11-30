package commerce

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func seedPendingOrder(t *testing.T, ctx context.Context, pool *pgxpool.Pool, number string, total int64) string {
	t.Helper()
	var id string
	if err := pool.QueryRow(ctx, `INSERT INTO orders (order_number, guest_phone, status, subtotal,
	                                grand_total, paid_total, shipping_address_snapshot)
	          VALUES ($1,'09120000009','PENDING_PAYMENT',$2,$2,0,'{"city":"Tehran"}'::jsonb)
	          RETURNING id`, number, total).Scan(&id); err != nil {
		t.Fatalf("seed order %s: %v", number, err)
	}
	return id
}

// TestPG_StartPaymentPaths covers the three ways StartPayment can end. The gateway arm was the
// untested one, and it is the arm that writes the attempt row the callback needs to resolve which
// order an authority belongs to — without it a paid order is unclaimable.
func TestPG_StartPaymentPaths(t *testing.T) {
	pool, _, _ := setupCommerce(t)
	ctx := context.Background()
	store := NewDBStore(pool)
	svc := NewService(store, nil)
	svc.SetAttemptStore(store)
	svc.SetNow(time.Now)
	svc.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))

	// 1) No adapter wired: the intent exists, but there is nowhere to send the customer. That is
	// a legal state (a deployment without a payment provider), not an error.
	orderA := seedPendingOrder(t, ctx, pool, "KHA-ORD-2026-000201", 120000)
	pid, redirect, err := svc.StartPayment(ctx, orderA)
	if err != nil {
		t.Fatalf("no gateway: %v", err)
	}
	if pid == "" || redirect != "" {
		t.Fatalf("no gateway: pid=%q redirect=%q, want an intent and no url", pid, redirect)
	}

	// 2) Mock gateway: a redirect URL, and the attempt row that ties the authority to the intent.
	orderB := seedPendingOrder(t, ctx, pool, "KHA-ORD-2026-000202", 99000)
	svc.SetPaymentGateway(MockGateway{BaseURL: "https://mock.local/pay"})
	pid2, redirect2, err := svc.StartPayment(ctx, orderB)
	if err != nil {
		t.Fatalf("mock gateway: %v", err)
	}
	if !strings.HasPrefix(redirect2, "https://mock.local/pay?authority=MOCK-") {
		t.Fatalf("redirect = %q, want the mock gateway's URL", redirect2)
	}
	var provider, ref, status string
	if err := pool.QueryRow(ctx,
		`SELECT provider, provider_reference, status FROM payment_attempts WHERE payment_intent_id = $1`,
		pid2).Scan(&provider, &ref, &status); err != nil {
		t.Fatalf("attempt row: %v — the callback cannot resolve the order without it", err)
	}
	if provider != "mock" || ref != "MOCK-"+orderB || status != AttemptRedirected {
		t.Fatalf("attempt = %s/%s/%s, want mock/MOCK-<order>/REDIRECTED", provider, ref, status)
	}

	// 3) An order that does not exist is a sentinel, not a 500.
	if _, _, err := svc.StartPayment(ctx, "00000000-0000-0000-0000-000000000000"); !errors.Is(err, ErrOrderNotFound) {
		t.Fatalf("unknown order = %v, want ErrOrderNotFound", err)
	}
}

// TestGatewayNamesAndTruncate covers the small surface the module reports about itself: the
// provider name stamped on attempts, and the helper that keeps a gateway's error text from
// filling a log line.
func TestGatewayNamesAndTruncate(t *testing.T) {
	if got := (MockGateway{}).Name(); got != "mock" {
		t.Fatalf("MockGateway.Name() = %q", got)
	}
	if got := (ZarinpalGateway{}).Name(); got != "zarinpal" {
		t.Fatalf("ZarinpalGateway.Name() = %q", got)
	}
	if got := truncate("short", 10); got != "short" {
		t.Fatalf("truncate(short) = %q", got)
	}
	if got := truncate("abcdefghij", 5); got != "abcde…" {
		t.Fatalf("truncate(long) = %q, want abcde…", got)
	}
}
