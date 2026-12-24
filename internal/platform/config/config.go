// Package config loads environment variables into a typed Config.
// Slot names live in .env.example; values are NEVER committed (DEP §۵).
package config

import (
	"fmt"
	"os"
	"strconv"
)

type Config struct {
	Role               string // identity | api | worker (ADR-DB-002)
	DBURL              string
	DBMaxOpenConns     int
	OTPTTLSeconds      int
	OTPMaxPerHour      int
	TokenSigningKey    string
	AccessTokenTTL     int // seconds
	RefreshTokenTTL    int // seconds
	HTTPAddr           string
	LogLevel           string
	AuthCodeTTLSeconds int    // OIDC authorization-code TTL (seconds, default 600)
	OIDCIssuer         string // id_token.iss (e.g. https://id.khabavar.ir)
	// CORSExtraOrigins adds origins to the production CORS policy (comma-separated).
	// Local dev servers need it; production leaves it empty.
	CORSExtraOrigins string
	// PublicBaseURL is the origin users and crawlers reach the site on, e.g. https://khabavar.ir.
	// Absolute URLs in sitemap.xml and in the rendered product pages come from here when it is set;
	// otherwise they are derived from the request, which is wrong behind a proxy that rewrites Host.
	PublicBaseURL        string
	WorkerInterval       int // outbox poll interval, seconds (default 5)
	WorkerBatchSize      int // outbox claim batch size (default 100)
	PaymentAdapter       string
	SMSAdapter           string
	PaymentCallbackURL   string
	PaymentSuccessURL    string
	PaymentFailureURL    string
	ZarinpalBaseURL      string
	ZarinpalStartURL     string
	ZarinpalMerchantID   string
	PaymentWebhookSecret string // HMAC key for gateway notifications (empty disables it)
	StorefrontBaseURL    string // where /payments/return sends the browser
	SmsAdapter           string
	StorageAdapter       string
	CarrierAdapter       string
	StorageLocalRoot     string
	S3Endpoint           string
	S3Region             string
	S3Bucket             string
	S3AccessKey          string
	S3SecretKey          string
	S3PathStyle          bool
	Cache                string
	// PartnerCatalogAdapter selects the Baaravar catalog/price snapshot adapter
	// (ADR-ARCH-011 mock-first seam): mock | baaravar.
	PartnerCatalogAdapter string
	BaaravarBaseURL       string
	BaaravarPartnerToken  string
}

// validate refuses to start on a configuration that cannot work. Every one of these used to be
// discovered at request time — an empty signing key minted tokens nobody could verify, and a
// missing DSN surfaced as a 500 on the first query. A service that starts and is broken is worse
// than one that refuses to start, because the orchestrator reports it healthy.
func (c Config) validate() error {
	if c.DBURL == "" {
		return fmt.Errorf("KH_DB_URL is required")
	}
	// 32 bytes is the minimum for HMAC-SHA256 to be worth anything; the smoke-test key is 32.
	if len(c.TokenSigningKey) < 32 {
		return fmt.Errorf("KH_TOKEN_SIGNING_KEY must be at least 32 characters, got %d", len(c.TokenSigningKey))
	}
	if c.PaymentAdapter == "zarinpal" && c.ZarinpalMerchantID == "" {
		return fmt.Errorf("KH_ZARINPAL_MERCHANT_ID is required when KH_PAYMENT_ADAPTER=zarinpal")
	}
	if c.StorageAdapter == "s3" && c.S3Bucket == "" {
		return fmt.Errorf("KH_S3_BUCKET is required when KH_STORAGE_ADAPTER=s3")
	}
	if c.AccessTokenTTL <= 0 {
		return fmt.Errorf("KH_ACCESS_TOKEN_TTL_SECONDS must be positive")
	}
	if c.PartnerCatalogAdapter == "baaravar" && (c.BaaravarBaseURL == "" || c.BaaravarPartnerToken == "") {
		return fmt.Errorf("KH_BAARAVAR_BASE_URL and KH_BAARAVAR_PARTNER_TOKEN are required when KH_PARTNER_ADAPTER=baaravar")
	}
	return nil
}

func Load() (Config, error) {
	role := getenv("KH_ROLE", "api")
	if role != "identity" && role != "api" && role != "worker" {
		return Config{}, fmt.Errorf("KH_ROLE must be identity|api|worker, got %q", role)
	}
	c := Config{
		Role:                 role,
		DBURL:                os.Getenv("KH_DB_URL"),
		DBMaxOpenConns:       getenvInt("KH_DB_MAX_OPEN_CONNS", 25),
		OTPTTLSeconds:        getenvInt("KH_OTP_TTL_SECONDS", 120),
		OTPMaxPerHour:        getenvInt("KH_OTP_MAX_PER_HOUR", 5),
		TokenSigningKey:      os.Getenv("KH_TOKEN_SIGNING_KEY"),
		AccessTokenTTL:       getenvInt("KH_ACCESS_TOKEN_TTL_SECONDS", 900),
		RefreshTokenTTL:      getenvInt("KH_REFRESH_TOKEN_TTL_SECONDS", 2592000),
		HTTPAddr:             getenv("KH_HTTP_ADDR", ":8080"),
		LogLevel:             getenv("KH_LOG_LEVEL", "info"),
		AuthCodeTTLSeconds:   getenvInt("KH_AUTH_CODE_TTL_SECONDS", 600),
		OIDCIssuer:           getenv("KH_OIDC_ISSUER", "https://id.khabavar.ir"),
		CORSExtraOrigins:     getenv("KH_CORS_EXTRA_ORIGINS", ""),
		PublicBaseURL:        getenv("KH_PUBLIC_BASE_URL", ""),
		WorkerInterval:       getenvInt("KH_WORKER_INTERVAL_SECONDS", 5),
		WorkerBatchSize:      getenvInt("KH_WORKER_BATCH_SIZE", 100),
		PaymentAdapter:       getenv("KH_PAYMENT_ADAPTER", "mock"),
		SMSAdapter:           getenv("KH_SMS_ADAPTER", "mock"),
		PaymentCallbackURL:   getenv("KH_PAYMENT_CALLBACK_URL", ""),
		PaymentSuccessURL:    getenv("KH_PAYMENT_SUCCESS_URL", ""),
		PaymentFailureURL:    getenv("KH_PAYMENT_FAILURE_URL", ""),
		ZarinpalBaseURL:      getenv("KH_ZARINPAL_BASE_URL", "https://payment.zarinpal.com/pg/v4/payment"),
		ZarinpalStartURL:     getenv("KH_ZARINPAL_START_URL", "https://payment.zarinpal.com/pg/StartPay/"),
		ZarinpalMerchantID:   getenv("KH_ZARINPAL_MERCHANT_ID", ""),
		PaymentWebhookSecret: getenv("KH_PAYMENT_WEBHOOK_SECRET", ""),
		StorefrontBaseURL:    getenv("KH_STOREFRONT_BASE_URL", "https://shop.khabavar.ir"),
		SmsAdapter:           getenv("KH_SMS_ADAPTER", "mock"),
		StorageAdapter:       getenv("KH_STORAGE_ADAPTER", "local"),
		CarrierAdapter:       getenv("KH_CARRIER_ADAPTER", "mock"),
		S3Endpoint:           getenv("KH_S3_ENDPOINT", ""),
		S3Region:             getenv("KH_S3_REGION", "default"),
		S3Bucket:             getenv("KH_S3_BUCKET", ""),
		S3AccessKey:          getenv("KH_S3_ACCESS_KEY", ""),
		S3SecretKey:          getenv("KH_S3_SECRET_KEY", ""),
		S3PathStyle:          getenv("KH_S3_PATH_STYLE", "true") == "true",
		StorageLocalRoot:     getenv("KH_STORAGE_LOCAL_ROOT", "/var/lib/khabavar/media"),
		Cache:                getenv("KH_CACHE", "none"),

		PartnerCatalogAdapter: getenv("KH_PARTNER_ADAPTER", "mock"),
		BaaravarBaseURL:       getenv("KH_BAARAVAR_BASE_URL", ""),
		BaaravarPartnerToken:  getenv("KH_BAARAVAR_PARTNER_TOKEN", ""),
	}
	if c.DBURL == "" {
		return c, fmt.Errorf("KH_DB_URL is required")
	}
	if err := c.validate(); err != nil {
		return Config{}, err
	}
	return c, nil
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func getenvInt(k string, def int) int {
	if v := os.Getenv(k); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}
