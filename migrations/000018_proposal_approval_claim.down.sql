-- 000018_proposal_approval_claim.down.sql
BEGIN;
DROP INDEX IF EXISTS ix_price_proposals_claim;
ALTER TABLE catalog_price_proposals DROP COLUMN IF EXISTS approval_claimed_at;
COMMIT;
