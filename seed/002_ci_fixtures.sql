-- CI fixtures: the smallest catalog that lets the concurrency gate run.
--
-- Why this file exists: scripts/concurrency-check.py needs one published product with one variant
-- to post an order against. The production seed (001) deliberately creates no catalog — it seeds
-- roles, permissions, oauth clients, topics and categories only — so on a fresh CI database the
-- gate stopped with "no catalog and no staff login; cannot run" and failed the run.
--
-- This is NOT production data. It is applied only by the CI jobs that need a catalog, and the
-- ids are fixed so a failure is reproducible.
--
--   psql "$PG_URL" -f seed/002_ci_fixtures.sql

-- chk_products_publish_gates refuses PUBLISHED without a spec source and a review date, which is
-- the rule working as intended: a published product must say where its spec came from.
INSERT INTO products (id, slug, title, description, status,
                      sleep_relevance, spec_source, spec_last_reviewed_at, created_at, updated_at)
VALUES (
  '00000000-0000-4000-8000-0000000000c1',
  'ci-fixture-product',
  'کالای آزمون CI',
  'این ردیف فقط برای گیت concurrency ساخته می‌شود.',
  'PUBLISHED',
  'fixture',
  'CI fixture — not a real product',
  now(), now(), now()
)
ON CONFLICT (id) DO NOTHING;

INSERT INTO product_variants (id, product_id, sku, status, created_at, updated_at)
VALUES (
  '00000000-0000-4000-8000-0000000000c2',
  '00000000-0000-4000-8000-0000000000c1',
  'CI-FIXTURE-1',
  'ACTIVE',
  now(), now()
)
ON CONFLICT (id) DO NOTHING;

-- The storefront only lists a variant that has a price, so the fixture needs one. Without it
-- GET /api/v1/catalog/products returns an empty list and the concurrency gate reports "no catalog".
INSERT INTO product_price_records (id, variant_id, selling_price, currency, valid_from, created_at)
VALUES (
  '00000000-0000-4000-8000-0000000000c3',
  '00000000-0000-4000-8000-0000000000c2',
  250000,
  'IRR',
  now() - interval '1 day',
  now()
)
ON CONFLICT (id) DO NOTHING;

-- A staff login, so the concurrency gate can create a product through the admin API when the
-- catalog is empty. GET /api/v1/catalog/products answered 401 in CI, so the gate needs a token
-- rather than an anonymous read.
--
-- Password: CiFixture!2026  (bcrypt cost 12, the same cost the identity module uses)
-- This account exists only in the CI fixture. It is not created by seed/001.
INSERT INTO admin_users (id, email, full_name, password_hash, status, created_at, updated_at)
VALUES (
  '00000000-0000-4000-8000-0000000000c4',
  'ci-fixture@khabavar.ir',
  'CI Fixture Staff',
  '$2a$12$LkADW4lFRcxdnzQ0YGRRJ.uZ1yL6F7j8wSuGYn8QaA5/dY3Xp9wFu',
  'ACTIVE',
  now(), now()
)
ON CONFLICT (id) DO NOTHING;

-- There is no role called "admin": the seed defines SUPER_ADMIN, STORE_MANAGER, FINANCE and the
-- rest. The first version of this file matched nothing, so the fixture user logged in with no
-- permissions and every write answered 403. SUPER_ADMIN is what a CI fixture needs.
INSERT INTO admin_user_roles (admin_user_id, role_id)
SELECT '00000000-0000-4000-8000-0000000000c4', id
FROM roles WHERE code = 'SUPER_ADMIN'
ON CONFLICT DO NOTHING;
