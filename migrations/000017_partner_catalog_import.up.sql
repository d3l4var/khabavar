-- 000017_partner_catalog_import.up.sql
-- مرجع: Keyavar KEY-INT-I1 (قرارداد Catalog & Price Snapshot v0.2) §6،
--       KEY-EXEC-001 WA-03 (مصرف‌کنندهٔ مسیر A) — ADR-ARCH-013
--
-- مصرف‌کنندهٔ snapshot بارآور: جدول‌های انتساب منبع، اجراهای واردات، قرنطینه و
-- پیشنهاد قیمت. هیچ چیزی از این جداول به‌طور مستقیم قابل انتشار نیست؛ انتشار
-- قیمت همچنان از مسیر گردش کار pricing (product_price_records + تأیید) می‌گذرد.
BEGIN;

-- انتساب منبع بر اساس کلید کامل tuple (قرارداد §3): SKU/نام هرگز کلید نیستند.
CREATE TABLE IF NOT EXISTS catalog_source_items (
    id                    UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    source_system         TEXT NOT NULL DEFAULT 'baaravar' CHECK (source_system = 'baaravar'),
    source_instance_id    UUID NOT NULL,
    source_product_id     VARCHAR(128) NOT NULL,
    source_product_unit_id VARCHAR(128) NOT NULL,
    source_unit_id        VARCHAR(128) NOT NULL,
    sku                   VARCHAR(128),
    product_name          VARCHAR(512) NOT NULL,
    unit_name             VARCHAR(256) NOT NULL,
    item_state            TEXT NOT NULL CHECK (item_state IN ('active','inactive')),
    factor_numerator      BIGINT NOT NULL CHECK (factor_numerator > 0),
    factor_denominator    BIGINT NOT NULL CHECK (factor_denominator > 0),
    price_status          TEXT NOT NULL CHECK (price_status IN ('priced','unpriced')),
    price_amount_rial     BIGINT CHECK (price_amount_rial IS NULL OR price_amount_rial >= 0),
    price_valid_from      TIMESTAMPTZ,
    price_valid_until     TIMESTAMPTZ,
    source_updated_at     TIMESTAMPTZ NOT NULL,
    deactivated_at        TIMESTAMPTZ,
    last_snapshot_id      TEXT NOT NULL,
    mapped_variant_id     UUID REFERENCES product_variants(id) ON DELETE SET NULL,
    mapped_by             UUID REFERENCES admin_users(id),
    mapped_at             TIMESTAMPTZ,
    first_seen_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (source_system, source_instance_id, source_product_id, source_product_unit_id),
    CHECK (price_status = 'priced' OR (price_amount_rial IS NULL AND price_valid_from IS NULL AND price_valid_until IS NULL)),
    CHECK (price_status = 'unpriced' OR price_amount_rial IS NOT NULL),
    CHECK (item_state = 'inactive' OR deactivated_at IS NULL),
    CHECK (item_state = 'active' OR deactivated_at IS NOT NULL),
    CHECK (price_valid_from IS NULL OR price_valid_until IS NULL OR price_valid_until >= price_valid_from)
);
CREATE INDEX IF NOT EXISTS ix_source_items_snapshot ON catalog_source_items (last_snapshot_id);
CREATE INDEX IF NOT EXISTS ix_source_items_mapped ON catalog_source_items (mapped_variant_id) WHERE mapped_variant_id IS NOT NULL;

DROP TRIGGER IF EXISTS trg_catalog_source_items_updated ON catalog_source_items;
CREATE TRIGGER trg_catalog_source_items_updated BEFORE UPDATE ON catalog_source_items
    FOR EACH ROW EXECUTE FUNCTION khabavar_set_updated_at();

-- اجرای واردات: هر snapshot یک اجرا؛ cursor تا صفحه‌بندی بعدی به‌صورت پایدار
-- نگه داشته می‌شود تا تلاش مجدد از آخرین صفحهٔ تثبیت‌شده ادامه یابد (§6).
CREATE TABLE IF NOT EXISTS catalog_import_runs (
    snapshot_id          TEXT PRIMARY KEY,
    source_instance_id   UUID NOT NULL,
    contract_version     VARCHAR(10) NOT NULL,
    include_inactive     BOOLEAN NOT NULL DEFAULT TRUE,
    page_size            INTEGER NOT NULL CHECK (page_size BETWEEN 1 AND 500),
    state                TEXT NOT NULL CHECK (state IN ('IN_PROGRESS','COMPLETED','FAILED','QUARANTINED')),
    last_cursor          TEXT,
    pages_committed      INTEGER NOT NULL DEFAULT 0,
    items_imported       INTEGER NOT NULL DEFAULT 0,
    items_quarantined    INTEGER NOT NULL DEFAULT 0,
    items_tombstoned     INTEGER NOT NULL DEFAULT 0,
    last_error_code      TEXT,
    started_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    completed_at         TIMESTAMPTZ
);

DROP TRIGGER IF EXISTS trg_catalog_import_runs_updated ON catalog_import_runs;
CREATE TRIGGER trg_catalog_import_runs_updated BEFORE UPDATE ON catalog_import_runs
    FOR EACH ROW EXECUTE FUNCTION khabavar_set_updated_at();

-- قرنطینه: ردیف‌های نامعتبر یا صفحهٔ نامعتبر برای بازبینی اپراتور؛ هرگز به‌عنوان
-- tombstone یا حذف تفسیر نمی‌شوند (§6).
CREATE TABLE IF NOT EXISTS catalog_import_quarantine (
    id                    UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    snapshot_id           TEXT NOT NULL REFERENCES catalog_import_runs(snapshot_id) ON DELETE CASCADE,
    page_no               INTEGER NOT NULL CHECK (page_no >= 1),
    source_product_id     VARCHAR(128),
    source_product_unit_id VARCHAR(128),
    reason_code           TEXT NOT NULL,
    reason_detail         TEXT NOT NULL,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_import_quarantine_once
    ON catalog_import_quarantine (snapshot_id, page_no, reason_code,
                                  COALESCE(source_product_id, ''), COALESCE(source_product_unit_id, ''));

-- پیشنهاد قیمت: فقط برای اقلام active با وضعیت priced ساخته می‌شود؛ unpriced هرگز
-- پیشنهاد قیمت منتشرشدنی نمی‌سازد (§5). تأیید اپراتور یک price record در وضعیت
-- PENDING (نیازمند تأیید pricing) می‌سازد و دروازهٔ انتشار را دور نمی‌زند.
CREATE TABLE IF NOT EXISTS catalog_price_proposals (
    id                    UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    source_item_id        UUID NOT NULL REFERENCES catalog_source_items(id) ON DELETE CASCADE,
    snapshot_id           TEXT NOT NULL,
    variant_id            UUID REFERENCES product_variants(id) ON DELETE SET NULL,
    proposed_amount_rial  BIGINT NOT NULL CHECK (proposed_amount_rial >= 0),
    currency              CHAR(3) NOT NULL DEFAULT 'IRR' CHECK (currency = 'IRR'),
    valid_from            TIMESTAMPTZ,
    valid_until           TIMESTAMPTZ,
    status                TEXT NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING','APPROVED','REJECTED')),
    price_record_id       UUID REFERENCES product_price_records(id),
    decided_by            UUID REFERENCES admin_users(id),
    decided_at            TIMESTAMPTZ,
    decision_note         TEXT,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (snapshot_id, source_item_id),
    CHECK (valid_from IS NULL OR valid_until IS NULL OR valid_until >= valid_from),
    CHECK (status = 'PENDING' OR decided_at IS NOT NULL),
    CHECK (status <> 'APPROVED' OR (decided_by IS NOT NULL AND price_record_id IS NOT NULL))
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_price_proposals_pending
    ON catalog_price_proposals (source_item_id) WHERE status = 'PENDING';
CREATE INDEX IF NOT EXISTS ix_price_proposals_snapshot ON catalog_price_proposals (snapshot_id, status);

COMMIT;
