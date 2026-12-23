# R-20 — برنامه اثبات اتصال خواب‌آور به اکوسیستم Keyavar

| فیلد | مقدار |
|---|---|
| شناسه | KH-INT-020 |
| نسخه | 1.0 |
| تاریخ | 2026-12-23 |
| وضعیت | برنامه و معیار پذیرش؛ اتصال‌های بیرونی هنوز اثبات نشده‌اند |
| مرتبط | R-06، R-07، R-19، ADR-ARCH-007، ADR-ARCH-008، ADR-ARCH-011، ADR-ARCH-012 |

## 1. مأموریت و جایگاه خواب‌آور

خواب‌آور نخستین **Reference Commerce Implementation** اکوسیستم Keyavar است: فروشگاه آنلاین واقعی‌پذیر و محیط مرجع برای آزمودن قراردادهای اتصال، نه یک سرویس مرکزی اجباری و نه مالک موجودی فیزیکی بارآور.

این نقش به معنی ادعای اتصال آماده نیست. هدف این سند تعریف مسیر قابل‌اندازه‌گیری برای اثبات موارد زیر است:

1. Baaravar ↔ Khabavar: کاتالوگ، قیمت، موجودی قابل عرضه، سفارش و وضعیت عملیات؛
2. Khabavar ↔ Marketplace ایرانی: انتشار کالا، موجودی، دریافت سفارش و تطبیق وضعیت؛
3. Khabavar → Yadavar: اعلان کمپین معتبر، از جمله Black Friday؛
4. Baaravar → Khabavar → Yadavar: پیشنهاد محصولات تخفیف‌دار با داده معتبر و رضایت‌محور.

## 2. شواهد فعلی و شکاف‌ها

بررسی ساختار و اسناد مخزن در 2026-12-23 نشان می‌دهد:

- ماژول‌های catalog، pricing، inventory، commerce، notifications و worker/outbox در کد وجود دارند.
- OpenAPI فعلی قرارداد API فروشگاه و پنل را توصیف می‌کند؛ این به‌تنهایی قرارداد Partner Integration نیست.
- ماژول ecosystem فعلی جست‌وجوی یکپارچه محصول/مقاله و navigation را انجام می‌دهد؛ نام آن به معنی وجود integration runtime نیست.
- Notifications فعلی برای OTP و رویدادهای سفارش از SMS mock استفاده می‌کند؛ ارسال اعلان کمپین به Yadavar اثبات نشده است.
- وضعیت ثبت‌شده در docs/STATUS.md صریحاً می‌گوید ماژول Integration و feed/webhook عمومی هنوز وجود ندارد.
- ADR-ARCH-012 برای Marketplace پیشنهادی است؛ آداپتر واقعی، feed عمومی، سفارش کانال و رزرو کانالی را قابلیت موجود اعلام نمی‌کند.
- ADR-ARCH-011 سیاست mock-first را مقرر می‌کند؛ هیچ سرویس پولی یا اتصال واقعی بدون تأیید مالک فعال نمی‌شود.

**نتیجه:** هسته فروشگاهی پیاده‌سازی قابل توجهی دارد؛ اما اتصال به Baravar، Marketplace و Yadavar در این ممیزی هنوز اثبات‌شده نیست. وضعیت آزمون‌ها و HEAD باید پیش از هر release از نو اجرا و ثبت شود؛ سند STATUS فعلی snapshot مورخ 2026-12-13 است و نباید بدون اجرای مجدد به‌عنوان وضعیت امروز تلقی شود.

## 3. مالکیت داده در اتصال مرجع

| دامنه | مالک |
|---|---|
| مشخصات پایه کالا، SKU و قیمت پایه در حالت اتصال‌شده | Baaravar |
| موجودی فیزیکی، رزرو و اسناد مالی | Baaravar |
| محتوای فروشگاه، SEO، تصاویر انتشار و صفحات محصول | Khabavar |
| قیمت/قواعد تخفیف کمپین در کانال آنلاین | Khabavar، با ثبت قیمت پایه مرجع و تاریخچه |
| سفارش آنلاین و تجربه مشتری | Khabavar |
| ثبت عملیاتی/مالی سفارش و تغییر موجودی محلی | Baaravar، پس از پذیرش و ثبت معتبر |
| کمپین منتشرشده و metadata عمومی فرصت | Khabavar |
| زمینه شخصی، رضایت و نمایش پیشنهاد | Yadavar |

در اتصال اختیاری، هیچ‌یک از محصولات مجاز به دسترسی مستقیم به پایگاه داده دیگری نیستند. اتصال باید از API/Adapter نسخه‌دار و scope محدود عبور کند.

## 4. فازهای اثبات

### I-0 — قرارداد و قابلیت مشاهده
- تعریف شناسه پایدار اتصال، Organization، actor، scopes و credential lifecycle.
- تعریف external_product_ref و mapping شناسه‌های کالا/variant.
- تعریف correlation_id، idempotency_key، event_id و version.
- ثبت freshness، source_version، last_success_at و خطای قابل‌نمایش.
- تعیین مالکیت داده و مسیر revoke/disconnect.

**قبولی:** قرارداد OpenAPI و event schema نسخه‌دار؛ تست tenant isolation و revoked credential؛ بدون endpoint خیالی.

### I-1 — کاتالوگ و قیمت پایه Baaravar → Khabavar
- همگام‌سازی انتخابی کالا/variant، عنوان، دسته، SKU مجاز، media reference و قیمت پایه.
- عدم خروج بهای تمام‌شده، حاشیه سود، طرف حساب و اسناد مالی.
- mapping پایدار و idempotent؛ تغییر و حذف/غیرفعال‌سازی با semantics مشخص.
- conflict policy: داده مرجع بارآور بازنویسی محلی/محتوای انتشار خواب‌آور را انجام ندهد.

**قبولی:** تکرار snapshot، reorder، حذف کالا، تغییر قیمت و شکست میانی؛ بدون duplicate و بدون افشای فیلدهای مالی.

### I-2 — موجودی و چرخه سفارش
- انتشار فقط available-to-channel پس از رزرو و safety stock معتبر.
- هر snapshot دارای observed_at، source_version و freshness_status باشد.
- stale/unavailable هرگز موجودی قطعی نمایش داده نشود.
- سفارش Khabavar تا تأیید رزرو Baaravar در وضعیت pending قرار گیرد.
- reserve/confirm/release/expire باید atomic و idempotent باشد؛ timeout و retry نتیجه نامعلوم را با query/reconciliation حل کنند.
- تا پیش از پیاده‌سازی و آزمون مرز تراکنش، API رزرو بارآور قابلیت موجود فرض نشود.

**قبولی:** دو سفارش هم‌زمان برای آخرین واحد؛ duplicate webhook/command؛ قطع شبکه پس از reserve؛ expiry/release؛ crash/restart؛ reconciliation؛ هیچ فروش بیش‌ازموجودی خاموش.

### I-3 — اولین Marketplace ایرانی
- ابتدا یک کانال منتخب و قرارداد رسمی/دسترسی API آن مشخص شود؛ انتخاب provider تصمیم باز مالک است.
- MarketplaceAdapter interface مستقل از provider باشد.
- Feed فقط مرحله discovery/catalog است و جایگزین order ingestion یا reservation نیست.
- ثبت وضعیت listing per channel، خطا، rate limit، retry و freshness.
- سفارش کانال با همان چرخه عملیاتی سفارش وارد شود؛ جدول/مسیر موازی که گزارش و انبار را دوپاره کند ایجاد نشود.

**قبولی:** publish/update/withdraw؛ mapping کالا؛ قیمت و موجودی؛ ingest سفارش؛ duplicate؛ لغو/مرجوعی؛ rate limit؛ revoke؛ reconciliation. اتصال واقعی تنها پس از قرارداد و مجوز ارائه‌دهنده.

### I-4 — کمپین و اعلان Khabavar → Yadavar
- کمپین شامل campaign_id، publisher/org، verified_status، start/end، timezone، eligible_products، discount terms، canonical URL، status و event_version باشد.
- ارسال رویداد فقط پس از commit و از Outbox؛ مصرف‌کننده Yadavar با Inbox و idempotency.
- اعلان Black Friday باید به زمان شروع/پایان، منطقه زمانی، وضعیت فعال/لغو و لینک مقصد وفادار باشد.
- اعلان منقضی، لغوشده یا تکراری نباید به کاربر برسد.
- consent purpose-specific، frequency cap، quiet hours و opt-out در سمت Yadavar کنترل شود.
- اعلان سیستم/Activity/Opportunity از Task یا Calendar Entry جدا باشد؛ کمپین به‌صورت خودکار تعهد یا وظیفه ایجاد نکند.

**قبولی:** dispatch قابل تکرار بدون duplicate؛ retry/DLQ/replay؛ لغو رضایت؛ کمپین لغوشده؛ تغییر زمان؛ شروع/پایان؛ timezone؛ تست تأخیر و قطعی.

### I-5 — پیشنهاد محصول تخفیف‌دار
- مسیر داده: Baaravar (قیمت پایه/داده مجاز) → Khabavar (قیمت کمپین و صفحه معتبر) → Yadavar (Opportunity).
- payload حداقلی: product_ref، title، category، base_price، campaign_price، currency، discount validity، stock freshness، canonical_url، publisher verification, campaign_id, source_version, expires_at.
- قیمت پایه و قیمت کمپین باید قابل ردیابی باشند؛ درصد تخفیف از منبع معتبر محاسبه شود، نه متن تبلیغ.
- اگر موجودی stale/نامعلوم یا تخفیف منقضی است، پیشنهاد خرید نمایش داده نشود.
- پیشنهادها با رضایت و ترجیحات مجاز تطبیق یابند؛ ناشر به متن تقویم/وظیفه/یادداشت دسترسی نگیرد.
- Organic و Sponsored جدا؛ حداقل relevance قبل از هر جایگاه پولی؛ budget در relevance score وارد نشود.

**قبولی:** قیمت نامعتبر، تخفیف ساختگی، stock stale، campaign expired، ناشر تأییدنشده و consent revoked همگی fail closed؛ تعامل کاربر قابل سنجش و opt-out قابل احترام.

## 5. ماتریس آزمون سرتاسری

| ID | سناریو | معیار نتیجه |
|---|---|---|
| E2E-01 | کالا/variant از Baaravar به Khabavar | mapping یکتا و تکرارپذیر |
| E2E-02 | تغییر قیمت پایه | نسخه و زمان منبع مشخص |
| E2E-03 | موجودی stale | عدم نمایش موجودی قطعی/عدم تأیید سفارش |
| E2E-04 | دو سفارش برای آخرین واحد | فقط یک رزرو موفق |
| E2E-05 | تکرار event و webhook | یک اثر تجاری |
| E2E-06 | لغو/مرجوعی | وضعیت دو طرف قابل تطبیق |
| E2E-07 | Marketplace listing | انتشار و withdraw قابل مشاهده |
| E2E-08 | Marketplace order | ورود idempotent به چرخه سفارش |
| E2E-09 | Black Friday | اعلان دقیق، معتبر و غیرتکراری |
| E2E-10 | campaign revoke/expiry | عدم ارسال یا نمایش پس از ابطال |
| E2E-11 | discounted product opportunity | قیمت، تخفیف، موجودی و لینک معتبر |
| E2E-12 | revoke integration/consent | ارسال بعدی متوقف شود |

## 6. معیارهای release

هیچ اتصال تجاری «اثبات‌شده» اعلام نمی‌شود مگر:
- قرارداد API و schema رویداد versioned باشد؛
- تست‌های contract و E2E در CI اجرا و نتیجه ذخیره شده باشد؛
- failure/retry/replay/reconciliation پوشش داده شود؛
- tenant isolation، scopes، revocation و audit تأیید شوند؛
- داده‌های مالی و شخصی غیرمجاز از boundary خارج نشوند؛
- عملیات پایه هر محصول در قطع اتصال مستقل بماند؛
- آزمون provider واقعی با مجوز و محیط آزمایشی ارائه‌دهنده انجام شده باشد.

## 7. خارج از دامنه فعلی

- اعلام وجود اتصال واقعی Baaravar، Marketplace یا Yadavar؛
- انتخاب خودکار مارکت‌پلیس اول؛
- فعال‌سازی درگاه، SMS، سرویس پولی یا سرور جدید؛
- اجرای سفارش واقعی یا انتقال داده مشتری بدون تأیید مالک؛
- رزرو موجودی صرفاً با feed یا snapshot؛
- تبدیل اعلان تجاری به Task/Calendar بدون رضایت/قاعده.

## 8. گام اجرایی بعدی

پس از تصویب این طرح، اولین کار کدنویسی باید I-0 و I-1 در یک شاخه مستقل باشد: قرارداد Partner API، mapping کالا و snapshot read-only. رزرو و Marketplace تا زمانی که مرز تراکنش و قرارداد provider روشن نشده، وارد production path نشوند.
