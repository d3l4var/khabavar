-- 000017_partner_catalog_import.down.sql
BEGIN;
DROP TABLE IF EXISTS catalog_price_proposals;
DROP TABLE IF EXISTS catalog_import_quarantine;
DROP TABLE IF EXISTS catalog_import_runs;
DROP TABLE IF EXISTS catalog_source_items;
COMMIT;
