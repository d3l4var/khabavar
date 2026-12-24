# Runbook — واردات کاتالوگ/قیمت از شریک بارآور (مصرف‌کننده)

| فیلد | مقدار |
|------|--------|
| تاریخ | 2026-12-24 |
| وضعیت | آمادهٔ dry-run — همراه PR بستهٔ WA-03 (Keyavar KEY-RUN-001 §4/§6) |
| مرجع | ADR-ARCH-013، KEY-INT-I1 (قرارداد v0.2)، KEY-RUN-001، KEY-EXEC-001 WA-03 |

رویه‌های سمت **مصرف‌کننده (خواب‌آور)** برای واردات snapshot کاتالوگ/قیمت پایه.
هیچ چیزی در این مسیر منتشر نمی‌شود؛ واردات فقط به سطح staging می‌نویسد.

## ۱. پیکربندی

| کلید | مقدار | توضیح |
|---|---|---|
| `KH_PARTNER_ADAPTER` | `mock` (پیش‌فرض) یا `baaravar` | انتخاب آداپتور (ADR-ARCH-011) |
| `KH_BAARAVAR_BASE_URL` | مثلاً `http://baaravar.internal:8080` | فقط وقتی `baaravar` |
| `KH_BAARAVAR_PARTNER_TOKEN` | توکن `pcred_...` | فقط در env سرویس؛ هرگز در repo/لاگ |

توکن را با `baravar partner-credential issue --integration khabavar --scopes catalog:read,price:read`
روی بارآور صادر و از کانال امن منتقل کنید. برای چرخش/ابطال، روی بارآور
`partner-credential rotate|revoke` را اجرا و سپس `KH_BAARAVAR_PARTNER_TOKEN` را
به‌روزرسانی کنید. اعتبارنامهٔ شریک به نصب و یکپارچگی گره خورده است و در سطح
`/partner/v1` هیچ توکن محلی کاربران پذیرفته نمی‌شود.

## ۲. اجرای واردات (اپراتور با مجوزهای ادمین)

1. **شروع**: `POST /api/v1/admin/partner-catalog/imports` (مجوز `catalog.product.edit`) —
   یک snapshot تازه در بارآور ساخته و صفحهٔ اول به‌صورت اتمیک در staging ثبت می‌شود.
   پاسخ `data.state = IN_PROGRESS` یا اگر همان صفحه پایانی بود `COMPLETED/QUARANTINED`.
2. **ادامه**: `POST /api/v1/admin/partner-catalog/imports/{snapshotId}/continue` تا
   رسیدن به صفحهٔ پایانی (`next_cursor = null`). هر صفحه در یک تراکنش ثبت می‌شود و
   cursor پایدار ذخیره می‌شود؛ قطعی/خطای شبکه یعنی همان صفحه با همان cursor تکرار
   می‌شود (idempotent).
   - پاسخ `429` شریک طبق قرارداد §۸ با انتظار `Retry-After` + jitter و تا ۴ بار
     درون همان درخواست تکرار می‌شود؛ پاسخ‌های `503` با backoff نمایی محدود و `500`
     فقط اگر `retryable=true` باشد. در صورت اتمام retryها پاسخ
     `429 partner_rate_limited` می‌آید و اجرا `IN_PROGRESS` می‌ماند (cursor سالم).
     کاتالوگ‌های بزرگ (مثلاً ۱۰۰٬۰۰۰ قلم = ۵۰۱ درخواست) طبیعتاً چند پنجرهٔ محدودیت
     نرخ را طی می‌کنند؛ این رفتار عادی است.
3. **وضعیت**: `GET /api/v1/admin/partner-catalog/imports/{snapshotId}` — شمارنده‌ها،
   وضعیت، `last_error_code`.
   - اگر دو درخواست `continue` هم‌زمان روی یک اجرا برسند، فقط یکی صفحه را commit
     می‌کند و دیگری `409 run_conflict` می‌گیرد (گارد خوش‌بینانه روی `pages_committed`)؛
     پس از آن `GET` وضعیت را بخوانید و در صورت نیاز دوباره `continue` بزنید. شمارنده‌ها
     هرگز دوبار افزایش نمی‌یابند.
4. **پایان کار**: `COMPLETED` فقط وقتی همهٔ صفحات معتبرند و صفحهٔ پایانی
   `include_inactive=true` با `next_cursor=null` باشد. هر قرنطینه‌ای وضعیت را
   `QUARANTINED` می‌کند (هرگز completed ادعا نمی‌شود).

## ۳. قرنطینه و بازبینی

- `GET /api/v1/admin/partner-catalog/imports/{snapshotId}/quarantine` — ردیف‌ها با
  `page_no`، `reason_code` و `reason_detail` پایدار: `unknown_enum`، `invalid_price`،
  `invalid_factor`، `invalid_timestamp`، `invalid_field`، `duplicate_identity`،
  `invalid_page`.
- صفحهٔ نامعتبر (`invalid_page`) cursor را جلو نمی‌برد؛ پس از رفع مشکل شریک،
  `continue` همان صفحه را دوباره می‌گیرد.
- قلم قرنطینه‌شده در staging درج نمی‌شود، tombstone نیست و پیشنهاد قیمت نمی‌سازد؛
  حذف صفحه/قلم هرگز به‌عنوان حذف تلقی نمی‌شود (§6 قرارداد).
- انقضای snapshot (پاسخ `410` شریک) اجرا را `FAILED` با
  `last_error_code=snapshot_expired` می‌کند؛ **snapshot جدید** شروع کنید، cursor را
  دست‌کاری نکنید.

## ۴. نگاشت و پیشنهاد قیمت

1. `GET /api/v1/admin/partner-catalog/source-items` — فهرست staging با tuple منبع و
   `mapped_variant_id` (در ابتدا خالی؛ واردات هرگز خودکار نگاشت نمی‌کند).
2. `PATCH /api/v1/admin/partner-catalog/source-items/{id}/mapping` با
   `{"variant_id":"<uuid>"}` (مجوز `catalog.product.edit`) — نگاشت صریح و ممیزی‌شده.
   variant ناموجود → `404 variant_not_found`.
3. `GET /api/v1/admin/partner-catalog/proposals?status=PENDING` — پیشنهادها فقط برای
   اقلام `active` با قیمت `priced` ساخته می‌شوند؛ قلم `unpriced` هرگز پیشنهاد
   منتشرشدنی ندارد. هم‌راست‌سازی پیشنهادها با snapshotهای بعدی:
   - اگر قیمت منبع هنگام وجود یک پیشنهاد `PENDING` عوض شود، همان پیشنهاد به مبلغ/اعتبار
     جدید و `snapshot_id` تازه به‌روزرسانی می‌شود (مبلغ قدیمی پنهان نمی‌شود).
   - قیمتی که قبلاً `APPROVED` یا `REJECTED` شده و در snapshotهای بعدی بدون تغییر آمده
     است، دوباره پیشنهاد نمی‌شود (هر اجرای همگام‌سازی پیشنهاد تکراری نمی‌سازد).
   - اگر قیمت منبع به مقدار تصمیم‌گرفته‌شدهٔ قبلی برگردد، پیشنهاد `PENDING` قدیمی با
     مبلغ متفاوت حذف می‌شود چون دیگر بازتاب منبع نیست.
   - اگر قلم از حالت قیمت‌دار خارج شود (`unpriced` یا tombstone)، پیشنهاد `PENDING`
     آن حذف می‌شود تا کسی نتواند قیمت کهنه را تأیید کند (FR-A-06)؛ اگر بعداً دوباره
     قیمت‌دار شود، پیشنهاد تازه‌ای باز می‌شود. پیشنهادهای تصمیم‌گرفته‌شده و
     `price record`ها دست‌نخورده می‌مانند.
4. `POST /api/v1/admin/partner-catalog/proposals/{id}/decision` (مجوز
   `pricing.price.approve`) با `{"decision":"approve|reject","note":"..."}`:
   - **approve** فقط وقتی قلم نگاشت دارد؛ از مرز ماژول pricing یک `price record` در
     وضعیت **PENDING** ساخته می‌شود (نیازمند هزینهٔ معتبر variant؛ در غیر این صورت
     `409 no_valid_cost` و پیشنهاد PENDING می‌ماند). تأیید نهایی قیمت همچنان از مسیر
     `POST /api/v1/admin/price-records/{id}/approve` (دروازهٔ pricing) انجام می‌شود؛
     واردات آن را دور نمی‌زند.
   - **reject** فقط پیشنهاد را می‌بندد.
   - دو تصمیم هم‌زمان روی یک پیشنهاد: تأیید پیش از ساخت `price record` پیشنهاد را
     اتمیک claim می‌کند؛ فقط یکی موفق می‌شود و دیگری `409 proposal_decided` یا
     `409 proposal_in_progress` می‌گیرد. هیچ‌گاه دو `price record` ساخته نمی‌شود؛
     claim کهنه (بیش از ۵ دقیقه، مثلاً پس از کرش) با تلاش بعدی قابل تصاحب است.
     **ریسک باقی‌ماندهٔ کرش:** اگر سرویس دقیقاً بین ساخت `price record` (مرز pricing)
     و ثبت تصمیم کرش کند، آن رکورد PENDING بی‌ارتباط می‌ماند و تلاش بعدی ممکن است
     رکورد PENDING دیگری بسازد؛ اپراتور باید فهرست PENDING قیمت را ببیند و رکورد
     بی‌ارتباط را رد/نادیده بگیرد (هیچ‌کدام خودکار منتشر نمی‌شوند).

## ۵. پایش و عیب‌یابی

| نشانه | بررسی | اقدام |
|---|---|---|
| `502 partner_auth_failed` | اعتبارنامه ابطال/چرخش شده یا هدر اشتباه | توکن جدید روی بارآور صادر و env را به‌روز کنید |
| `429 partner_rate_limited` | سقف نرخ شریک (پیش‌فرض ۱۲۰ درخواست در دقیقه برای هر اعتبارنامه) پس از retryهای محدود | صبر کنید و دوباره `continue` بزنید؛ cursor دست‌نخورده است |
| `502 partner_unavailable` | دسترسی شبکه/TLS یا خطای 5xx بارآور | تلاش مجدد با backoff؛ cursor دست‌نخورده است |
| `409 snapshot_expired` | عمر ۲۴ساعتهٔ snapshot گذشته | `imports` جدید شروع کنید |
| `409 run_completed` | اجرا تمام شده | کار جدیدی لازم نیست |
| `409 run_conflict` | درخواست هم‌زمان دیگری صفحه را جلو برده | `GET` وضعیت و در صورت نیاز `continue` دوباره |
| `409 proposal_not_mapped` | قلم staging نگاشت ندارد | ابتدا mapping را ثبت کنید |
| `409 no_valid_cost` | variant هزینهٔ معتبر ندارد | ابتدا cost record را از مسیر pricing ثبت کنید |
| `422 invalid_page` | صفحه ساختار قرارداد را نقض کرده | ردیف `invalid_page` را ببینید؛ با شریک هماهنگ کنید |
| `QUARANTINED` | اقلام/صفحات قرنطینه‌شده | قرنطینه را بازبینی کنید؛ اجرای تازه پس از اصلاح شریک |

رویدادهای ممیزی (Audit Log): `partner.import.started`،
`partner.import.page_committed`، `partner.import.failed`،
`partner.import.item_mapped`، `partner.import.proposal_decided` — با actor ادمین،
شناسهٔ موجودیت و `trace_id` درخواست؛ مقدار cursor هرگز لاگ نمی‌شود.

**همبستگی (NFR-14):** هر پاسخ API سربرگ `X-Trace-Id` دارد؛ اگر کلاینت مقدار معتبر
(۸ تا ۶۴ کاراکتر چاپ‌شدنی) بفرستد همان حفظ می‌شود وگرنه UUID تولید می‌شود. پاسخ‌های
خطا (`{error, code, trace_id}`) و ردیف‌های ممیزی همین `trace_id` را حمل می‌کنند تا
خطای اپراتور با رویداد ممیزی و لاگ سرور هم‌بند شود.

## ۶. غیرفعال‌سازی/بازگشت

1. `KH_PARTNER_ADAPTER=mock` (یا حذف env) و ری‌استارت سرویس API — هیچ ارتباطی با
   بارآور برقرار نمی‌شود؛ فروشگاه/محصولات/قیمت‌های تأییدشده دست‌نخورده می‌مانند.
2. ابطال اعتبارنامه روی بارآور (`partner-credential revoke`).
3. ردیف‌های staging/قرنطینه/پیشنهاد با audit باقی می‌مانند (حذف فیزیکی مجاز نیست)؛
   حذف محتوای تحریریه یا محصول هرگز توسط واردات انجام نشده است.

## ۷. تاریخچهٔ تغییر

- 2026-12-24 — نسخهٔ 0.1 همراه PR بستهٔ WA-03 (مصرف‌کنندهٔ snapshot، بر پایهٔ ADR-ARCH-013).
