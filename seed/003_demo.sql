-- Demo content for the container: a staff account, a small catalog and one magazine article.
--
-- The production seed (001) creates roles, permissions, oauth clients, topics and categories and
-- deliberately no catalog and no users. This file is what makes the running container worth
-- looking at: without it every screen is empty and the panel has no way in.
--
--   psql -h 127.0.0.1 -U khabavar -d khabavar -f seed/003_demo.sql
--
-- Staff login: admin@khabavar.ir / Khabavar!2026

INSERT INTO admin_users (id, email, full_name, password_hash, status, created_at, updated_at)
VALUES (
  '00000000-0000-4000-8000-0000000000a1',
  'admin@khabavar.ir',
  'مدیر کهاوار',
  '$2a$12$cVDwwmmaiiID3m.GzwnHE.nYlwd0W8TFYYjY6Pw4.6yhKMWKFiwSC',
  'ACTIVE', now(), now()
)
ON CONFLICT (id) DO NOTHING;

INSERT INTO admin_user_roles (admin_user_id, role_id)
SELECT '00000000-0000-4000-8000-0000000000a1', id FROM roles WHERE code = 'SUPER_ADMIN'
ON CONFLICT DO NOTHING;

-- ── catalog ──────────────────────────────────────────────────────────────────
INSERT INTO products (id, slug, title, description, status,
                      sleep_relevance, spec_source, spec_last_reviewed_at, created_at, updated_at)
VALUES
  ('00000000-0000-4000-8000-0000000000b1', 'balish-tebbi-khab',
   'بالش طبی خواب',
   'بالش طبی با هستهٔ حافظه‌دار برای حمایت از گردن. ارتفاع قابل تنظیم و رویهٔ قابل شست‌وشو.',
   'PUBLISHED', 'high', 'مشخصات فنی سازنده — بازبینی داخلی', now() - interval '10 days', now(), now()),
  ('00000000-0000-4000-8000-0000000000b2', 'matras-rafahat',
   'تشک راحتی',
   'تشک دو نفره با لایهٔ فوم سرد و پارچهٔ تنفسی.',
   'PUBLISHED', 'medium', 'مشخصات فنی سازنده — بازبینی داخلی', now() - interval '8 days', now(), now()),
  ('00000000-0000-4000-8000-0000000000b3', 'chiragh-motaleh',
   'چراغ مطالعه',
   'چراغ مطالعه با نور گرم قابل تنظیم و بازوی مفصلی.',
   'PUBLISHED', 'low', 'کاتالوگ تأمین‌کننده', now() - interval '5 days', now(), now())
ON CONFLICT (id) DO NOTHING;

INSERT INTO product_variants (id, product_id, sku, status, created_at, updated_at)
VALUES
  ('00000000-0000-4000-8000-0000000000c1', '00000000-0000-4000-8000-0000000000b1', 'SKU-BALISH-1', 'ACTIVE', now(), now()),
  ('00000000-0000-4000-8000-0000000000c2', '00000000-0000-4000-8000-0000000000b2', 'SKU-MATRAS-1', 'ACTIVE', now(), now()),
  ('00000000-0000-4000-8000-0000000000c3', '00000000-0000-4000-8000-0000000000b3', 'SKU-CHERAGH-1', 'ACTIVE', now(), now())
ON CONFLICT (id) DO NOTHING;

-- The storefront only lists a variant that has a price.
INSERT INTO product_price_records (id, variant_id, selling_price, currency, valid_from, created_at)
VALUES
  ('00000000-0000-4000-8000-0000000000d1', '00000000-0000-4000-8000-0000000000c1', 1850000, 'IRR', now() - interval '2 days', now()),
  ('00000000-0000-4000-8000-0000000000d2', '00000000-0000-4000-8000-0000000000c2', 12500000, 'IRR', now() - interval '2 days', now()),
  ('00000000-0000-4000-8000-0000000000d3', '00000000-0000-4000-8000-0000000000c3', 950000, 'IRR', now() - interval '2 days', now())
ON CONFLICT (id) DO NOTHING;

-- ── magazine ─────────────────────────────────────────────────────────────────
-- articles carries summary (not excerpt) and no topic_id; language and source_type are required.
INSERT INTO articles (id, slug, title, summary, body, language, source_type, status, published_at, created_at, updated_at)
VALUES (
  '00000000-0000-4000-8000-0000000000e1',
  'deep-sleep-architecture',
  'معماری خواب عمیق',
  'چرا خواب عمیق مهم‌تر از مدت خواب است و چه چیزی آن را می‌سازد.',
  E'خواب عمیق مرحله‌ای است که بدن ترمیم می‌شود.\n\nدمای اتاق، نور و ارتفاع بالش سه عاملی هستند که بیشترین اثر را دارند.',
  'fa', 'ORIGINAL', 'PUBLISHED', now() - interval '3 days', now(), now()
)
ON CONFLICT (id) DO NOTHING;

INSERT INTO product_article_relations (id, product_id, article_id, relation_type, relation_reason, created_at)
VALUES (
  '00000000-0000-4000-8000-0000000000e2',
  '00000000-0000-4000-8000-0000000000b1',
  '00000000-0000-4000-8000-0000000000e1',
  'PRODUCT_GUIDE', 'مقاله دربارهٔ همین محصول است', now()
)
ON CONFLICT DO NOTHING;

-- ── stock ────────────────────────────────────────────────────────────────────
-- warehouses uses warehouse_code, and has no updated_at.
INSERT INTO warehouses (id, name, warehouse_code, status, created_at)
VALUES ('00000000-0000-4000-8000-0000000000f1', 'انبار تهران', 'WH-TEHRAN', 'ACTIVE', now())
ON CONFLICT (id) DO NOTHING;

-- ── OAuth redirect URIs for this container ───────────────────────────────────
-- The seed registers production URIs only, so the panel's OIDC login answers invalid_client when
-- it runs anywhere else. These are the origins the container serves on.
UPDATE oauth_clients
SET redirect_uris = redirect_uris || ARRAY[
      'http://10.39.99.168:5182/auth/callback',
      'http://127.0.0.1:5182/auth/callback',
      'http://localhost:5182/auth/callback'
    ]
WHERE client_id = 'khabavar-admin';

UPDATE oauth_clients
SET redirect_uris = redirect_uris || ARRAY[
      'http://10.39.99.168:5191/auth/callback',
      'http://127.0.0.1:5191/auth/callback'
    ]
WHERE client_id = 'khabavar-shop';

UPDATE oauth_clients
SET redirect_uris = redirect_uris || ARRAY[
      'http://10.39.99.168:5180/auth/callback',
      'http://127.0.0.1:5180/auth/callback'
    ]
WHERE client_id = 'khabavar-main';

UPDATE oauth_clients
SET redirect_uris = redirect_uris || ARRAY[
      'http://10.39.99.168:5193/auth/callback',
      'http://127.0.0.1:5193/auth/callback'
    ]
WHERE client_id = 'khabavar-magazine';

-- approved_by is what makes a price visible to the storefront. There is no status column, and an
-- unapproved record answers not_found on /variants/{id}/price — the first version of this file
-- left it null, so every product rendered without a price and without an offer in its JSON-LD.
UPDATE product_price_records
SET approved_by = '00000000-0000-4000-8000-0000000000a1'
WHERE approved_by IS NULL;

-- ── categories for the demo products ─────────────────────────────────────────
-- Without this the storefront's category filter works and returns nothing: the chips render, the
-- heading resolves, and the customer sees "۰ محصول". The filter was never broken — the data had
-- no category to filter on, which is the kind of gap a UI test passes straight through.
INSERT INTO product_categories (product_id, category_id)
SELECT p.id, c.id
  FROM products p, categories c
 WHERE (p.slug = 'balish-tebbi-khab' AND c.slug = 'orthopedic-pillows')
    OR (p.slug = 'matras-rafahat'    AND c.slug = 'mattresses')
    OR (p.slug = 'chiragh-motaleh'   AND c.slug = 'sleep-accessories')
ON CONFLICT DO NOTHING;
