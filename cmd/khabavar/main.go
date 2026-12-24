// Package main is the single entry point for all three units (ADR-DB-002).
// Each unit (khabavar-identity / khabavar-api / khabavar-worker) runs the same
// binary with KH_ROLE=identity|api|worker; the unit split is for independent
// restart and resource isolation, not code separation (DEP v1.1 §۳).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/khabavar/khabavar/internal/modules/audit"
	"github.com/khabavar/khabavar/internal/modules/authorization"
	"github.com/khabavar/khabavar/internal/modules/catalog"
	"github.com/khabavar/khabavar/internal/modules/catalogimport"
	"github.com/khabavar/khabavar/internal/modules/commerce"
	"github.com/khabavar/khabavar/internal/modules/content"
	"github.com/khabavar/khabavar/internal/modules/ecosystem"
	"github.com/khabavar/khabavar/internal/modules/fulfillment"
	"github.com/khabavar/khabavar/internal/modules/identity"
	"github.com/khabavar/khabavar/internal/modules/inventory"
	"github.com/khabavar/khabavar/internal/modules/media"
	"github.com/khabavar/khabavar/internal/modules/notifications"
	"github.com/khabavar/khabavar/internal/modules/pricing"
	"github.com/khabavar/khabavar/internal/modules/reporting"
	"github.com/khabavar/khabavar/internal/modules/suppliers"
	"github.com/khabavar/khabavar/internal/modules/worker"
	"github.com/khabavar/khabavar/internal/platform/config"
	"github.com/khabavar/khabavar/internal/platform/db"
	"github.com/khabavar/khabavar/internal/platform/health"
	khlog "github.com/khabavar/khabavar/internal/platform/log"
	"github.com/khabavar/khabavar/internal/platform/ratelimit"
	"github.com/khabavar/khabavar/internal/platform/security"
)

func main() {
	// `khabavar migrate` applies the embedded schema and baseline seed, then exits. It runs
	// before the units start (deploy/docker-compose.yml) and needs only KH_DB_URL — demanding
	// the token signing key here would make the deploy step fail in a fresh environment for a
	// secret it never uses.
	if len(os.Args) > 1 && os.Args[1] == "migrate" {
		logger := khlog.New("info")
		if err := runMigrate(logger); err != nil {
			logger.Error("migrate", "err", err)
			os.Exit(1)
		}
		logger.Info("migrate: schema and baseline seed applied")
		return
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config: %v\n", err)
		os.Exit(1)
	}
	logger := khlog.New(cfg.LogLevel)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := db.Open(ctx, cfg.DBURL, cfg.DBMaxOpenConns)
	if err != nil {
		logger.Error("open db", "err", err)
		os.Exit(1)
	}
	defer pool.Close()

	switch cfg.Role {
	case "identity":
		runIdentity(ctx, cfg, logger, pool)
	case "api":
		runAPI(ctx, cfg, logger, pool)
	case "worker":
		runWorker(ctx, cfg, logger, pool)
	}
}

// runIdentity mounts the OTP endpoints and the OIDC Authorization Code + PKCE flow
// (F1 — OTP login, SAD §۷; CIAM §۳-۵, R-07 §oauth). It serves the identity unit
// (KH_ROLE=identity) and is the only unit that exposes /oauth/*.
func runIdentity(ctx context.Context, cfg config.Config, logger *slog.Logger, pool *db.Pool) {
	if cfg.TokenSigningKey == "" {
		logger.Error("KH_TOKEN_SIGNING_KEY is required (HMAC for OTP/OIDC secrets)")
		os.Exit(1)
	}
	store := identity.NewDBStore(pool.Pool)
	rl := ratelimit.New(cfg.OTPMaxPerHour, time.Hour)
	svc := identity.NewService(store, cfg.TokenSigningKey,
		time.Duration(cfg.OTPTTLSeconds)*time.Second,
		time.Duration(cfg.AccessTokenTTL)*time.Second,
		5, rl)

	oidcStore := identity.NewDBOIDCStore(pool.Pool)
	resolver := identity.DBSubjectResolver(pool.Pool, cfg.TokenSigningKey)
	oidcSvc := identity.NewOIDCService(oidcStore, resolver, cfg.TokenSigningKey, cfg.OIDCIssuer,
		time.Duration(cfg.AuthCodeTTLSeconds)*time.Second,
		time.Duration(cfg.AccessTokenTTL)*time.Second,
		time.Duration(cfg.RefreshTokenTTL)*time.Second)

	mux := http.NewServeMux()
	hh := health.New(pool)
	hh.Mount(mux)
	// The whole identity table lives in one place, so a pattern cannot be registered twice —
	// which is what stopped this unit from booting.
	mountIdentityRoutes(mux, svc, oidcSvc, identity.NewDBAdminLoginStore(pool.Pool),
		identity.NewAdminLoginGuard(10, 5, 15*time.Minute), audit.NewRecorder(pool.Pool),
		smsProvider(cfg, logger), logger)
	hh.SetReady(true)
	serve(ctx, cfg.HTTPAddr, mux, logger, corsConfig(cfg))
}

// runAPI mounts the storefront read endpoints and the staff (admin) endpoints.
// Storefront reads are public; every /api/v1/admin/* route goes through apiMux.admin,
// which authenticates the Bearer token and checks the seeded permission code for that
// route (IAM §۱). A denial is written to the audit log (IAM §۷).
func runAPI(ctx context.Context, cfg config.Config, logger *slog.Logger, pool *db.Pool) {
	if cfg.TokenSigningKey == "" {
		logger.Error("KH_TOKEN_SIGNING_KEY is required (Bearer token verification)")
		os.Exit(1)
	}
	mux := http.NewServeMux()
	hh := health.New(pool)
	hh.Mount(mux)

	// Staff login must be reachable on the API origin: the panel is served from the same
	// host as /api/v1, and the identity unit listens on its own port. Without this, a
	// deployment that exposes only the API unit answers 404 on POST /auth/admin/login.
	apiIdentitySvc := identity.NewService(identity.NewDBStore(pool.Pool), cfg.TokenSigningKey,
		time.Duration(cfg.OTPTTLSeconds)*time.Second,
		time.Duration(cfg.AccessTokenTTL)*time.Second,
		5, ratelimit.New(cfg.OTPMaxPerHour, time.Hour))

	// Customer OTP login must be reachable on the API origin too. It was mounted only in the
	// identity unit, so a single-unit deployment answered 404 on /auth/otp/* and no customer
	// could sign in — the same gap staff login had.
	mux.HandleFunc("POST /api/v1/auth/otp/start", identity.OTPStartHandler(apiIdentitySvc, smsProvider(cfg, logger)))
	mux.HandleFunc("POST /api/v1/auth/otp/request", identity.OTPStartHandler(apiIdentitySvc, smsProvider(cfg, logger)))
	mux.HandleFunc("POST /api/v1/auth/otp/verify", identity.OTPVerifyHandler(apiIdentitySvc))
	mux.HandleFunc("GET /api/v1/auth/otp/login", identity.OTPLoginPageHandler())

	// The panel's login screen starts an OIDC authorize redirect on the same origin it is
	// served from. Those routes existed only in the identity unit, so a single-unit deployment
	// answered 404 on /oauth/authorize and the panel could not log in at all — the third
	// instance of "mounted in one unit only" (after staff login and OTP).
	apiOIDCSvc := identity.NewOIDCService(identity.NewDBOIDCStore(pool.Pool),
		identity.DBSubjectResolver(pool.Pool, cfg.TokenSigningKey), cfg.TokenSigningKey, cfg.OIDCIssuer,
		time.Duration(cfg.AuthCodeTTLSeconds)*time.Second,
		time.Duration(cfg.AccessTokenTTL)*time.Second,
		time.Duration(cfg.RefreshTokenTTL)*time.Second)
	mux.HandleFunc("GET /api/v1/auth/admin/login", identity.AdminLoginPageHandler())
	mux.HandleFunc("GET /oauth/authorize", identity.AuthorizeHandler(apiOIDCSvc))
	mux.HandleFunc("POST /oauth/token", identity.TokenHandler(apiOIDCSvc))

	// RBAC wiring: token → admin identity → seeded permission matrix (IAM §۱/§۴).
	resolver := identity.DBSubjectResolver(pool.Pool, cfg.TokenSigningKey)
	resolve := func(ctx context.Context, bearer string) (string, string, bool) {
		s, ok := resolver(ctx, bearer)
		return s.Kind, s.ID, ok
	}
	checker := authorization.NewDBChecker(pool.Pool)
	auditor := audit.NewRecorder(pool.Pool)
	api := newAPIMux(mux, newAdminGuard(resolve, checker, auditor), resolve)

	catSvc := catalog.NewService(catalog.NewDBStore(pool.Pool))
	catSvc.SetSearchStore(catalog.NewDBStore(pool.Pool))
	catSvc.SetUpdateStore(catalog.NewDBStore(pool.Pool))
	catSvc.SetMediaStore(catalog.NewDBStore(pool.Pool))
	catSvc.SetAuditor(auditor)
	contentSvc := content.NewService(content.NewDBStore(pool.Pool))
	contentSvc.SetSearchStore(content.NewDBStore(pool.Pool))
	contentSvc.SetAuditor(auditor)

	comSvc := commerce.NewService(commerce.NewDBStore(pool.Pool), commerce.NewDBEventEnqueuer(pool.Pool))
	comSvc.SetRefundStore(commerce.NewDBStore(pool.Pool))
	comSvc.SetAttemptStore(commerce.NewDBStore(pool.Pool))
	comSvc.SetCartStore(commerce.NewDBStore(pool.Pool))
	comSvc.SetPaymentGateway(paymentGateway(cfg))
	comSvc.SetLogger(logger)
	comSvc.SetAuditor(auditor)

	mediaSvc := media.NewService(media.NewDBStore(pool.Pool), mediaStorage(cfg))
	mediaSvc.SetAuditor(auditor)

	pricingSvc := pricing.NewService(pricing.NewDBStore(pool.Pool))
	pricingSvc.SetAuditor(auditor)

	// WA-03: catalog import consumer (Keyavar KEY-INT-I1 / ADR-ARCH-013). Page commits go
	// through catalogimport.DBStore; proposal approval creates a PENDING price record via
	// the pricing boundary, so the pricing approval/publication gate stays authoritative.
	impSvc := catalogimport.NewService(catalogimport.NewDBStore(pool.Pool), partnerCatalogSource(cfg))
	impSvc.SetPriceRecorder(priceRecorderAdapter{svc: pricingSvc})
	impSvc.SetAuditor(auditor)

	invSvc := inventory.NewService(inventory.NewDBStore(pool.Pool))
	invSvc.SetAuditor(auditor)

	supSvc := suppliers.NewService(suppliers.NewDBStore(pool.Pool))
	supSvc.SetAuditor(auditor)

	fulSvc := fulfillment.NewService(fulfillment.NewDBStore(pool.Pool))
	fulSvc.SetAuditor(auditor)
	fulSvc.SetCarrier(carrierAdapter(cfg))

	// The dashboard reads two modules without owning either table: each module answers for its
	// own data through a narrow interface, and the adapters below translate.
	comSvc.SetStatsStore(commerce.NewDBStore(pool.Pool))
	invSvc.SetStockHealthStore(inventory.NewDBStore(pool.Pool))
	reportingSvc := reporting.NewService(orderStatsAdapter{comSvc}, stockStatsAdapter{invSvc}, 5)

	svcs := services{
		catalog:         catSvc,
		pricing:         pricingSvc,
		catalogImport:   impSvc,
		commerce:        comSvc,
		suppliers:       supSvc,
		inventory:       invSvc,
		fulfillment:     fulSvc,
		media:           mediaSvc,
		content:         contentSvc,
		ecosystem:       ecosystem.NewService(catalogSearch{catSvc}, articleSearch{contentSvc}),
		reporting:       reportingSvc,
		customer:        identity.NewDBCustomerStore(pool.Pool),
		cfg:             cfg,
		identity:        apiIdentitySvc,
		adminLoginStore: identity.NewDBAdminLoginStore(pool.Pool),
		loginGuard:      identity.NewAdminLoginGuard(10, 5, 15*time.Minute),
		oidc:            apiOIDCSvc,
		auditor:         auditor,
		checker:         checker,
		catList:         catalog.NewAdminListStore(pool.Pool),
		idem:            commerce.NewDBStore(pool.Pool),
		invAdmin:        inventory.NewAdminStore(pool.Pool),
		iamAdmin:        newAdminStore(pool.Pool, auditor),
		auditList:       audit.NewListStore(pool.Pool),
		orderList:       commerce.NewOrderListStore(pool.Pool),
	}
	mountRoutes(api, svcs)

	hh.SetReady(true)
	serve(ctx, cfg.HTTPAddr, mux, logger, corsConfig(cfg))
}

// runWorker polls the domain_events outbox (ADR-ARCH-007), dispatches each event to
// the handler registered for its event_type, and applies the retry/dead-letter
// policy. It also serves a health endpoint. Reservation-expiry and cleanup jobs are
// added in P5+ (DEP §۳, GUIDE §۴.۴).
func runWorker(ctx context.Context, cfg config.Config, logger *slog.Logger, pool *db.Pool) {
	mux := http.NewServeMux()
	hh := health.New(pool)
	hh.Mount(mux)
	hh.SetReady(true)
	go serve(ctx, cfg.HTTPAddr, mux, logger, corsConfig(cfg)) // #nosec G118 -- ctx is the process context, not a request
	runOutboxDispatcher(ctx, cfg, logger, pool)
}

// runOutboxDispatcher drains domain_events and dispatches to per-event-type handlers.
// Customer-facing events go through the notifications module (ADR-ARCH-011): the mock
// SMS adapter is wired until a real provider is chosen, so the delivery path is the
// production one and only the adapter is swapped by configuration.
func runOutboxDispatcher(ctx context.Context, cfg config.Config, logger *slog.Logger, pool *db.Pool) {
	store := worker.NewDBOutbox(pool.Pool)
	d := worker.NewDispatcher(store, logger, cfg.WorkerBatchSize, 5)

	sms := &notifications.MockSmsAdapter{Logger: logger}
	email := &notifications.MockEmailAdapter{Logger: logger}
	notifier := notifications.NewDispatcher(sms, email)
	handler := notifyHandler(notifier, logger)

	// Known commerce/fulfillment event types (R-06 §۱۰); fallback covers anything else.
	d.Register("OrderCreated", handler)
	d.Register("OrderPaid", handler)
	d.Register("OrderCancelled", handler)
	d.Register("OrderConfirmed", handler)
	d.Register("PaymentCaptured", handler)
	d.Register("ShipmentDispatched", handler)
	d.Register("OrderShipped", handler)
	d.Register("RefundIssued", handler)
	d.SetFallback(handler)
	d.Run(ctx, time.Duration(cfg.WorkerInterval)*time.Second)
}

// notifyHandler adapts the notifications dispatcher to the worker's Handler shape.
// A delivery failure returns the error so the outbox retries (then dead-letters).
func notifyHandler(n *notifications.Dispatcher, logger *slog.Logger) worker.Handler {
	return func(ctx context.Context, e worker.Event) error {
		var payload map[string]any
		if len(e.Payload) > 0 {
			if err := json.Unmarshal(e.Payload, &payload); err != nil {
				// A malformed payload must not wedge the queue: log and acknowledge.
				logger.Warn("worker: unparseable event payload", "event_type", e.EventType, "err", err)
				return nil
			}
		}
		return n.Dispatch(ctx, notifications.Event{
			EventType:   e.EventType,
			AggregateID: e.AggregateID,
			Payload:     payload,
		})
	}
}

// corsConfig adds any extra origins from KH_CORS_EXTRA_ORIGINS (comma-separated) to the
// production policy, so a local dev server can talk to the API without weakening production.
func corsConfig(cfg config.Config) security.CORSConfig {
	c := security.DefaultCORSConfig()
	for _, o := range strings.Split(cfg.CORSExtraOrigins, ",") {
		if o = strings.TrimSpace(o); o != "" {
			c.AllowedOrigins = append(c.AllowedOrigins, o)
		}
	}
	return c
}

func serve(ctx context.Context, addr string, mux *http.ServeMux, logger *slog.Logger, cors security.CORSConfig) {
	// Wrap the mux with security headers + CORS (R-19 P9). SecurityHeaders adds
	// HSTS, X-Content-Type-Options, CSP, Cache-Control. CORS allows the four
	// khabavar subdomains to make authenticated cross-origin requests.
	handler := khlog.TraceHeaders(security.Chain(jsonErrors(mux),
		security.CORS(cors),
		security.SecurityHeaders,
	))
	srv := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		logger.Info("http listen", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("http server", "err", err)
			os.Exit(1)
		}
	}()
	<-ctx.Done()
	shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutCtx)
}

// paymentGateway selects the payment adapter. Only the mock exists today; a real provider is a
// new implementation of commerce.PaymentGateway plus a case here.
// priceRecorderAdapter adapts *pricing.Service to the catalogimport PriceRecorder
// boundary (no module imports another module's concrete service directly).
type priceRecorderAdapter struct{ svc *pricing.Service }

func (a priceRecorderAdapter) CreatePendingPrice(ctx context.Context, p catalogimport.PendingPrice) (catalogimport.PriceResult, error) {
	res, err := a.svc.CreatePriceRecordWithWarning(ctx, pricing.PriceRecord{
		VariantID:    p.VariantID,
		SellingPrice: p.SellingPrice,
		Currency:     p.Currency,
		ValidFrom:    p.ValidFrom,
		ValidUntil:   p.ValidUntil,
	})
	if err != nil {
		if errors.Is(err, pricing.ErrNoValidCost) {
			return catalogimport.PriceResult{}, catalogimport.ErrNoValidCost
		}
		return catalogimport.PriceResult{}, err
	}
	return catalogimport.PriceResult{PriceRecordID: res.ID, Warnings: res.Warnings}, nil
}

// partnerCatalogSource selects the Baaravar partner catalog adapter (ADR-ARCH-011).
func partnerCatalogSource(cfg config.Config) catalogimport.PartnerSource {
	switch cfg.PartnerCatalogAdapter {
	case "", "mock":
		return catalogimport.NewMockPartner()
	case "baaravar":
		return catalogimport.NewHTTPPartner(cfg.BaaravarBaseURL, cfg.BaaravarPartnerToken, nil)
	default:
		panic("unknown KH_PARTNER_ADAPTER: " + cfg.PartnerCatalogAdapter)
	}
}

func paymentGateway(cfg config.Config) commerce.PaymentGateway {
	switch cfg.PaymentAdapter {
	case "", "mock":
		return commerce.MockGateway{}
	case "zarinpal":
		return commerce.ZarinpalGateway{
			BaseURL:     cfg.ZarinpalBaseURL,
			StartURL:    cfg.ZarinpalStartURL,
			MerchantID:  cfg.ZarinpalMerchantID,
			CallbackURL: cfg.PaymentCallbackURL,
		}
	default:
		panic("unknown KH_PAYMENT_ADAPTER: " + cfg.PaymentAdapter)
	}
}

// mediaStorage selects the object-store adapter. Local disk is the default; s3 covers ArvanCloud,
// AWS, MinIO and anything else speaking the protocol.
// carrierAdapter picks the shipping carrier. Only the mock exists: no carrier is contracted, and
// a real one is a new file plus a case here (ADR-ARCH-011).
func carrierAdapter(cfg config.Config) fulfillment.CarrierAdapter {
	switch cfg.CarrierAdapter {
	case "", "mock":
		return fulfillment.MockCarrier{}
	default:
		panic("unknown KH_CARRIER_ADAPTER: " + cfg.CarrierAdapter)
	}
}

func mediaStorage(cfg config.Config) media.StorageAdapter {
	switch cfg.StorageAdapter {
	case "", "local":
		return media.NewLocalStorage(cfg.StorageLocalRoot)
	case "s3":
		st, err := media.NewS3Storage(media.S3Config{
			Endpoint:  cfg.S3Endpoint,
			Region:    cfg.S3Region,
			Bucket:    cfg.S3Bucket,
			AccessKey: cfg.S3AccessKey,
			SecretKey: cfg.S3SecretKey,
			PathStyle: cfg.S3PathStyle,
		})
		if err != nil {
			// Starting with no storage means every upload fails at request time; refuse now.
			panic("media storage: " + err.Error())
		}
		return st
	default:
		panic("unknown KH_STORAGE_ADAPTER: " + cfg.StorageAdapter)
	}
}

// smsProvider selects the SMS adapter. Only the mock exists today; a real provider is a new
// implementation of identity.SMSProvider plus a case here, with no change to the OTP handler.
func smsProvider(cfg config.Config, logger *slog.Logger) identity.SMSProvider {
	switch cfg.SMSAdapter {
	case "", "mock":
		return identity.MockSMS{Logger: logger}
	default:
		// Refuse to start rather than silently deliver nothing: an unknown adapter in
		// production would mean every customer waits for a code that never arrives.
		panic("unknown KH_SMS_ADAPTER: " + cfg.SMSAdapter)
	}
}
