-- 000018_proposal_approval_claim.up.sql
-- ادعای اتمیک تأیید پیشنهاد قیمت (FR-A-16): پیش از ساخت price record، اپراتور
-- پیشنهاد را claim می‌کند تا دو تأیید هم‌زمان دو price record نسازند. claim کهنه
-- (بیش از ۵ دقیقه) قابل تصاحب مجدد است تا کرش وسط کار قفل دائمی نسازد.
BEGIN;
ALTER TABLE catalog_price_proposals
    ADD COLUMN IF NOT EXISTS approval_claimed_at TIMESTAMPTZ;
CREATE INDEX IF NOT EXISTS ix_price_proposals_claim
    ON catalog_price_proposals (approval_claimed_at)
    WHERE approval_claimed_at IS NOT NULL;
COMMIT;
