# وضعیت KHABAVAR — سند تحویل

> این سند **فقط چیزهایی را می‌گوید که با اجرای واقعی دستور اثبات شده‌اند**. هر عدد
> خروجی یک فرمان است، نه برآورد. بندهای باز صریحاً به‌عنوان باز علامت‌گذاری شده‌اند.

**شاخه:** `main` · **HEAD:** `6181220` · **کامیت‌ها:** ۲۳۳ · **تاریخ:** ۲۰۲۶-۱۲-۱۳

---

## ۱. اجزای محصول

| جزء | وضعیت | توضیح |
|---|---|---|
| بک‌اند Go (تک‌باینری) | ✅ کامل | `KH_ROLE=identity\|api\|worker` |
| API عمومی + پنل | ✅ کامل | ۱۵۱ مسیر mount‌شده = ۱۵۱ اعلام‌شده (۱۴۷ عملیات API + ۵ مسیر سایت) |
| چهار اپ وب | ✅ بیلد سبز | `main`, `shop`, `admin`, `magazine` (fa-IR/RTL) |
| پنل مدیریت | ✅ ۹ صفحه | داشبورد، سفارش‌ها، محصولات، انبار، مرجوعی‌ها، مقالات، موضوعات، Audit، نقش‌ها |
| پایگاه داده | ✅ ۱۶ migration | forward-only، PostgreSQL 16 (۳۲ فایل با `down`) |
| Storybook | ✅ | کامپوننت‌های مشترک |

**کد:** ۲۰٬۷۶۸ خط Go تولیدی · ۲۱٬۴۴۲ خط تست · **۴۷۵ تابع تست** · **۱۷ ماژول**

دادهٔ دمو (خوانده‌شده از API زنده): ۳ محصول، ۴ دسته، ۱۰ موضوع، ۱ مقالهٔ منتشرشده.

---

## ۲. گیت‌ها — همه blocking، همه سبز روی runner

CI: **۱۴ job، ۱۲ success، ۲ skipped** (run `46463067799` روی `82060c0`).
`perf` و `e2e` فقط روی `schedule` یا `workflow_dispatch` اجرا می‌شوند، نه روی push.

| گیت | فرمان | اثبات |
|---|---|---|
| ساخت و ایستا | `go build ./... && go vet ./... && gofmt -l .` | ✅ خروجی خالی |
| lint | `golangci-lint v2.15.0` (پین‌شده) | ✅ job `lint` سبز |
| تست‌ها (بدون PG) | `go test ./...` | ✅ ۲۱ بسته ok |
| تست‌ها (با PG) | `KH_TEST_PG_DSN=… go test -count=1 ./...` | ✅ job `integration` سبز |
| مسیرها ↔ قرارداد | `audit-routes.py --fail --fail-undocumented` | ✅ ۱۵۱/۱۵۱ |
| انطباق قرارداد | `audit-contract-conformance.py --fail` | ✅ clean |
| پارامترهای مسیر | `audit-pathparams.py --fail` | ✅ ۸۸ مسیر، clean |
| audit ادمین | `audit-admin-audit.py --fail` (call-graph، نه grep) | ✅ ۵۸ روت نوشتاری، همه trail دارند |
| adapter seams | `audit-adapters.py --fail` | ✅ ۴/۴ |
| ADR | `audit-adr.py --fail` | ✅ هر ADR ارجاع‌شده فایل دارد |
| وضعیت مقاله | `audit-article-statuses.py` | ✅ پنل و state machine هم‌خوان |
| nginx | `audit-nginx.py --fail` | ✅ |
| سطح env | `audit-env.py --fail-on-missing` | ✅ |
| OpenAPI | `spectral lint` (هر دو فایل) | ✅ job `openapi-validate` سبز |
| پوشش SQL | `audit-pg-coverage.py --fail-under 95` | ✅ ۹۷/۹۸ (۹۹٪) |
| آستانهٔ پوشش | `audit-coverage.py --fail` | ✅ آستانهٔ اجرایی برآورده |
| a11y | `scripts/a11y-all.sh` (axe در مرورگر واقعی) | ✅ job `a11y` سبز، ۱۷ مسیر |
| جریان لاگین | `node scripts/login-flow.mjs` | ✅ ۷/۷ — **فقط محلی** (پنل در حال اجرا لازم دارد) |

---

## ۳. پوشش تست — آستانهٔ اجرایی برآورده، ۵ ماژول زیر آستانهٔ advisory

آستانه: مالی/موجودی **۹۰٪**، بقیه **۷۵٪**. تنها `pricing` **اجرایی** است؛ بقیه advisory.

```
shared         100.0%  ✓
ecosystem       97.4%  ✓
pricing         91.0%  / 90%  ✓ [ENFORCED]
seo             86.6%  ✓
worker          86.5%  ✓
audit           83.9%  ✓
notifications   83.3%  ✓
authorization   82.8%  ✓
identity        78.2%  ✓
media           78.1%  ✓
suppliers       76.7%  ✓
catalog         75.5%  ✓
─────────────── زیر آستانهٔ خودشان (advisory) ───────────────
inventory       88.6%  / 90%  below
commerce        81.3%  / 90%  below
fulfillment     73.9%  / 75%  below
content         71.4%  / 75%  below
reporting       60.9%  / 75%  below
```

**پوشش SQL: ۹۷ از ۹۸ (۹۹٪)** — تنها `content.ListRelatedProducts` تست PG ندارد.

> نکتهٔ عملیاتی: `audit-coverage.py --fail` **بدون** `KH_TEST_PG_DSN` عدد fake-store
> می‌دهد (pricing ۴۴.۹٪) و قرمز می‌شود. تست‌های DBStore فقط با پایگاه داده اجرا می‌شوند.

---

## ۴. باگ‌های پیدا و رفع‌شده (۲۵ مورد)

مهم‌ترین‌ها، با اثر واقعی:

### ۴.۱ امنیتی — تأیید پرداخت بدون امضا ✅ رفع شد
```
POST /api/v1/orders/{id}/confirm-payment  →  200 {"status":"paid"}   (بدون امضا)
```
مسیر روی `api.public` بود و `ConfirmPaymentForOrder` وضعیت intent `REQUIRES_PAYMENT` را
می‌پذیرفت — **هر کسی می‌توانست سفارش خودش را PAID کند بدون پول**. حالا امضای HMAC روی
بدنهٔ خام اجباری است؛ بدون امضا → ۴۰۱ و سفارش دست‌نخورده.

### ۴.۲ نشت PII سفارش
`GET /orders/{id}` بدون بررسی مالکیت، سفارش دیگران را برمی‌گرداند. حالا ۴۰۳.

### ۴.۳ هویت از بدنه (سه مورد)
`created_by`/`actor` از بدنهٔ درخواست خوانده می‌شد — پنل می‌توانست تغییر موجودی را به نام
دیگری ثبت کند. حالا از `shared.ActorID(ctx)`؛ بدون actor → ۴۰۱.

### ۴.۴ ورود کارمند روی واحد API وجود نداشت
`POST /api/v1/auth/admin/login` فقط در واحد identity ثبت شده بود؛ در استقرار تک‌واحدی API
ورود پنل **۴۰۴** می‌داد.

### ۴.۵ خطای کلاینت → ۵۰۰ (پنج مورد)
`errors.New` خام بدون sentinel، پس `statusForError` به default می‌افتاد:
- inventory: مقدار صفر، `order_item_id` غایب، مقدار رزرو صفر
- commerce: merge سبد بدون نشست → حالا ۴۰۱
- suppliers: وضعیت ناموجود → حالا ۴۰۰ (قبلاً ۴۰۹)

### ۴.۶ نشت PascalCase در ۱۱ ساختار
`{"ID":…,"WarehouseID":…}` → `{"id":…,"warehouse_id":…}`

### ۴.۷ `ActorID(nil)` panic
`shared` صفر درصد بود؛ nil context فرآیند را می‌انداخت. حالا `""` → ۴۰۱.

### ۴.۸ گیت‌هایی که هرگز نمی‌گرفتند (سه مورد)
- `audit-contract-conformance.py` با `continue-on-error: true` **و** بدون `--fail` صدا زده
  می‌شد — دو بار بی‌اثر.
- `audit-routes.py` فقط یک جهت را می‌سنجید؛ **۶۸ مسیر مستندنشده** پیدا شد.

### ۴.۹ تست‌های سبزی که رفتار غلط را قفل کرده بودند (چهار مورد)
sentinel اشتباه در suppliers · ۴۰۹ در برابر ۴۰۰ · تأیید پرداخت بدون امضا · `PATCH` آدرس
که در عمل `PUT` بود.

### ۴.۱۰ لاگین پنل: ارور کنار نشستی که کار می‌کرد (H-003 A.۱)
`beginOIDCLogin` اول توکن نشست را ذخیره می‌کرد و بعد digest مربوط به PKCE را می‌ساخت.
Web Crypto فقط در secure context هست؛ روی HTTP ساده `crypto.subtle` تعریف‌نشده است و
digest می‌ترکید. نتیجه: توکن ذخیره‌شده، ارور روی صفحه، و رفرش بعدی → داشبورد.
سه اصلاح: `oidcAvailable()` روی `isSecureContext`، پاک‌کردن `?code=` **قبل** از exchange،
و پذیرش توکن موجود به‌عنوان نشست معتبر وقتی exchange شکست می‌خورد.

### ۴.۱۱ `page_size` چهار جواب داشت (H-003 بازبینی)
`?page_size=5000` در چهار ماژول ۲۰ برمی‌گرداند، در دو ماژول ۱۰۰، و در دو ماژول ویترین
**۵۰۰۰** (یعنی `LIMIT 5000` مستقیم از query string). دو تست هم دو جواب مخالف را برای همان
درخواست سبز نگه می‌داشتند. حالا `shared.PageParams` تنها پیاده‌سازی است: بالای سقف → ۱۰۰،
غیرعددی → پیش‌فرض. شش کپی مرده حذف شد. `?limit=` دفتر حرکات هم همان سقف را گرفت.

### ۴.۱۲ فیلتر وضعیت ناشناخته = صفحهٔ خالی
`?status=REVIEW` (وضعیت واقعی `IN_REVIEW`) با ۲۰۰ و فهرست خالی جواب می‌داد — اپراتور
«هیچ مقاله‌ای در بازبینی نیست» می‌خواند. حالا چهار فهرست (articles، suppliers،
fulfillment-orders، shipments) `400 {"code":"unknown_status"}` می‌دهند.

---

## ۵. تصمیم‌های مالک

| تصمیم | انتخاب | نتیجه |
|---|---|---|
| `/oauth/authorize` | کوکی HttpOnly + CSRF | ✅ |
| Storybook | انجام شود | ✅ |
| ۹ واگرایی قرارداد | ترکیب | ✅ |
| ۶۸ مسیر مستندنشده | گزینهٔ ۲: مستندسازی منتخب | ✅ ۵۸ → ۱۵۱ مسیر |
| ۴ کامپوننت OpenAPI | وصل یا حذف | ✅ |
| `PATCH /me/addresses` | partial واقعی | ✅ |
| تأیید پرداخت بدون امضا | گزینهٔ ۱: امضای اجباری | ✅ |
| سقف `page_size` | برش به ۱۰۰ (نه بازگشت به ۲۰) | ✅ قرارداد `maximum: 100` |
| فیلتر وضعیت بسته | ۴۰۰ به‌جای فهرست خالی | ✅ چهار فهرست |
| ارائه‌دهندهٔ SMS/پرداخت/کریر | mock تا پس از استقرار | ⏳ اتصال واقعی بعد از ابرآروان |

---

## ۶. بندهای باز — صریح

### ۶.۱ ردیف audit بعد از commit نوشته می‌شود، نه داخل تراکنش
اگر فرآیند بین commit و audit بمیرد، عمل انجام شده ولی trail ندارد. برای عملیات مالی
(بازپرداخت، لغو سفارش) باید به same-transaction ارتقا یابد.

### ۶.۲ اعتبارسنجی فیلتر وضعیت کامل نیست
`admin/orders`، `admin/products` و دو فهرست انبار هنوز مقدار ناشناخته را به SQL می‌دهند و
فهرست خالی برمی‌گردانند. دلیلش این نیست که قاعده به آن‌ها نمی‌خورد؛ این است که مجموعهٔ
وضعیتشان در Go کامل تعریف نشده (بخشی فقط در `CHECK` جدول است). بستنش نیاز به تولید enum
از منبع واحد دارد، نه یک لیست از حافظه.

### ۶.۳ `KH_PAYMENT_WEBHOOK_SECRET` در production
اگر خالی باشد `VerifyWebhookSignature` همیشه `false` است و تأیید پرداخت کاملاً بسته
می‌ماند — رفتار امن، ولی پرداخت واقعی کار نمی‌کند تا کلید تنظیم شود.

### ۶.۴ چهار سؤال ADR معماری B2B
ADR §۹ چهار سؤال برای مالک دارد و هر چهار حالا issue دارند با برچسب `decision-needed`:
#۱ کانال اول · #۲ buffer موجودی · #۳ جدول سفارش کانال · #۴ قیمت per-channel.

### ۶.۵ ماژول integration (۵.۲/۵.۳)
ADR نوشته شد؛ کد ماژول و feed/webhook عمومی هنوز نه.

### ۶.۶ استقرار روی ابر آروان (فاز ۶)
تصمیم: **ابر آروان** (نه پارس‌پک — دلایل و قیمت‌ها در `docs/runbooks/ARVANCLOUD-PROVISIONING.md`).
Artifactها آماده و **تمرین‌شده‌اند** روی یک Ubuntu 24.04.5 تازه (§۵.۴۶): provision، نقش‌های DB،
سه unit، nginx با گواهی، گیت استقرار، بکاپ و تمرین بازیابی — همه سبز.
باز مانده: **خرید سرور**، سپس certbot واقعی روی چهار دامنه، Object Storage (S3 با PathStyle)،
فایروال شبکهٔ آروان، و تمرین بازیابی روی همان سرور. تا ابرک نباشد این بند بسته نمی‌شود.

### ۶.۷ `perf` و `e2e` روی push اجرا نمی‌شوند
هر دو فقط با `schedule` یا `workflow_dispatch` بالا می‌آیند. سبز بودنشان روی push اثبات نشده.

### ۶.۸ پنج ماژول زیر آستانهٔ advisory
content ۷۱.۴٪، reporting ۶۰.۹٪، fulfillment ۷۳.۹٪، commerce ۸۱.۳٪، inventory ۸۸.۶٪.
گیت را قرمز نمی‌کنند، ولی روند نزولی است: کد جدید سریع‌تر از تستش اضافه شده.

### ۶.۹ یک store method بدون تست PG
`content.ListRelatedProducts` — تنها مورد باز در گیت پوشش SQL.

---

## ۷. فرمان‌های تأیید

```bash
# ایستا
go build ./... && go vet ./... && gofmt -l .

# تست‌ها (بدون پایگاه داده)
go test ./...

# تست‌ها (با پایگاه داده — لازم برای DBStore)
KH_TEST_PG_DSN="postgres://khabavar_test:…@127.0.0.1:5432/khabavar_test?sslmode=disable" \
  go test -count=1 ./...

# گیت‌های قرارداد
python3 scripts/audit-routes.py --fail --fail-undocumented
python3 scripts/audit-contract-conformance.py --fail
python3 scripts/audit-pathparams.py --fail
python3 scripts/audit-admin-audit.py --fail
python3 scripts/audit-adapters.py --fail
python3 scripts/audit-adr.py --fail
python3 scripts/audit-pg-coverage.py --fail-under 95
KH_TEST_PG_DSN="…" python3 scripts/audit-coverage.py --fail
npx @stoplight/spectral-cli lint api/openapi.yaml --ruleset api/.spectral.yaml

# اجرا
KH_ROLE=api KH_DB_URL=… KH_TOKEN_SIGNING_KEY=… KH_HTTP_ADDR=:8080 \
  KH_STORAGE_LOCAL_ROOT=/tmp/khmedia ./khabavar
```

---

## ۸. سجل کار

جزئیات هر تغییر، با شاهد و علت، در `docs/ACTIVITY-LOG.md`. آخرین بند: §۵.۲۹
(یکسان‌سازی قاعدهٔ صفحه‌بندی و فیلتر وضعیت).

---

## ۹. برنامهٔ کار یکپارچگی اکوسیستم (Keyavar) — مسیر A

بر پایهٔ KEY-GOV-007 (طرح پذیرش استانداردها در مخازن محصول) و مجوز پیاده‌سازی
I-1.5 در Keyavar (2026-12-24). خواب‌آور در مسیر A **مصرف‌کننده**ٔ snapshot
کاتالوگ/قیمت پایهٔ بارآور است؛ سند هم‌راستایی: `docs/ecosystem/KEYAVAR_ALIGNMENT.md`
(KH-ECO-001). مسیرهای B (بازارگاه) و C (Yadavar) تا تصمیم بعدی مالک خارج از دامنه‌اند.

| بسته | شرح | مرجع Keyavar | وضعیت |
|---|---|---|---|
| K1 | رفع قرمزی CI (openapi-validate، security) و سبزکردن خط پایهٔ CI | KEY-GOV-007 §3.2 | انجام‌شده — main `4105131` (PR #7) |
| K2 | مصرف‌کنندهٔ مسیر A: جدول‌های انتساب/staging/قرنطینه/پیشنهاد (migration 000017)، اجرای صفحه‌به‌صفحهٔ اتمیک با cursor پایدار، قرنطینهٔ اقلام/صفحه، پیشنهاد قیمت فقط برای active+priced، نقشه‌برداری صریح اپراتور، تصمیم پیشنهاد از مرز pricing (price record در وضعیت PENDING) | KEY-INT-001، قرارداد v0.2، KEY-REQ-001 FR-A-09…16 | در PR بستهٔ WA-03 (شاخهٔ `feat/wa-03-partner-catalog-import`) |
| K3 | ADR واردات/استیجینگ | KEY-GOV-007 §3.2 | انجام‌شده — `docs/adr/ADR-013-partner-catalog-import` (ADR-ARCH-013) |
| K4 | سند هم‌راستایی + ثبت در INDEX | KEY-GOV-007 | انجام‌شده — main `3777f5c` (PR #6) |
| K5 | همین بخش برنامهٔ کار | KEY-EXEC-001 §1.2 | انجام‌شده — main `3777f5c` (PR #6) |
| K6 | Runbookهای مصرف‌کننده: واردات snapshot، quarantine، نگاشت/پیشنهاد، چرخش/ابطال credential | KEY-RUN-001 | انجام‌شده — `docs/runbooks/PARTNER_CATALOG_IMPORT.md` (dry-run باقی) |

این بخش با PR بستهٔ WA-03 به‌روزرسانی شد؛ ادعای قابلیت تنها بر پایهٔ تست‌های همان PR
است (service/PG/HTTP: مسیر موفق، قرنطینه، انقضای snapshot، صفحهٔ نامعتبر، نگاشت و
تصمیم پیشنهاد، سطح ادمین).
