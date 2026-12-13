# Runbook: استقرار روی ابر آروان (فاز ۶ — R-18)

آخرین به‌روزرسانی: ۲۰۲۶-۱۲-۱۳ · وضعیت: **آمادهٔ اجرا، منتظر خرید سرور**

## چرا ابر آروان و نه پارس‌پک

| معیار | ابر آروان | پارس‌پک |
|---|---|---|
| DNS + SSL + CDN + DDoS | در همان پنل، SSL رایگان، خودش اپراتور `.ir` | CDN جدا، DNS جدا |
| Object Storage سازگار S3 | دارد (Path-Style) | دارد |
| دیتابیس مدیریت‌شده | PostgreSQL / MySQL / Redis / MongoDB | در PaaS دارد |
| API / CLI / Terraform | دارد | API دارد، Terraform ندارد |
| هم‌خوانی با artifactهای این مخزن | کامل (systemd + nginx) | PaaS با ADR-DEP-001 (بدون Docker) در تضاد |
| RAM | ۱۹۶٬۲۰۰ تومان/GB/ماه | ۳۶۰٬۰۰۰ تومان/GB/ماه (PaaS) |

`Dockerfile` مخزن هم از قبل `docker.arvancloud.ir/library/` را به‌عنوان mirror در نظر گرفته،
چون Docker Hub از ایران ۴۰۳ می‌دهد.

## ۱. خرید و ساخت ابرک

| محیط | کانفیگ | هزینهٔ ماهانه |
|---|---|---|
| Production | 2 vCPU / 4 GB / 50 GB Hot-SSD + 1 IPv4 | ۲٬۴۲۲٬۸۰۰ تومان (Basic) |
| Staging (اختیاری) | eco-small3 — 1 CPU / 3 GB / 30 GB | ۱٬۳۶۲٬۴۲۰ تومان |

- منطقه: **ایران** (تأخیر برای کاربر داخلی و درگاه پرداخت).
- تصویر: Ubuntu 24.04 LTS · دسترسی: **کلید SSH** (رمز یک‌بارمصرف را انتخاب نکن).
- فایروال شبکهٔ آروان: فقط 22/80/443. (اسکریپت provision هم ufw را همین‌طور می‌بندد — دفاع دو لایه.)
- Snapshot و بکاپ زمان‌بندی‌شده را از همان روز اول روشن کن.

## ۲. DNS (قبل از TLS)

در DNS ابری آروان برای `khabavar.ir`:

```
A     khabavar.ir              → IPv4 ابرک
A     shop.khabavar.ir         → همان IPv4
A     magazine.khabavar.ir     → همان IPv4
A     admin.khabavar.ir        → همان IPv4
```

`id.khabavar.ir` لازم **نیست**: بلوک nginx ندارد و پنل جریان OIDC را روی origin خودش
(`admin.khabavar.ir`) شروع می‌کند. `KH_OIDC_ISSUER` هم همان مقدار است.

## ۳. پایهٔ سرور

```bash
scp -r deploy root@<ip>:/root/
ssh root@<ip>
bash /root/deploy/scripts/provision-arvancloud.sh
```

چه می‌کند (idempotent): بسته‌های پایه، PostgreSQL 16 از مخزن رسمی، کاربران `khabavar-api` و
`khabavar-worker` (بدون shell)، مسیرهای `/opt/khabavar` `/etc/khabavar` `/var/lib/khabavar`
`/var/www/{main,shop,admin,magazine}`، خاموش‌کردن ورود با رمز، ufw (22/80/443)، fail2ban،
chrony/NTP برای مهرهای Audit، unattended-upgrades، و ۲GB swap با `swappiness=10`.

> قبل از بستن ورود با رمز، در یک ترمینال دوم مطمئن شو کلید SSH کار می‌کند.

## ۴. دیتابیس و نقش‌ها

```bash
sudo KH_SUPER_DSN="postgres://postgres@/postgres?host=/var/run/postgresql" \
     KH_BINARY=/opt/khabavar/bin/khabavar \
     deploy/scripts/wire-db-roles.sh
```

`khabavar_owner` (مالک) · `db_migrator` (migration) · `app_runtime` (DML برنامه) ·
`reporting_reader` (فقط SELECT) · `backup_operator` (`pg_read_all_data`).

اسکریپت خودش اثبات می‌کند: نوشتن/خواندن/حذف با `app_runtime`، رد شدن DDL، فقط‌خواندنی بودن
`reporting_reader`، کار کردن `pg_dump`، و ارث‌بری `db_migrator`. اگر یکی رد شود، با کد ۱
می‌ایستد.

## ۵. بقیهٔ استقرار

`docs/runbooks/DEPLOYMENT.md` §۲ تا §۹: باینری، سه فایل env، فرانت‌اندها با symlink اتمی،
nginx + certbot، شروع واحدها، و گیت `pre-deploy-check.sh`.

## ۶. Object Storage (مدیا و بکاپ)

1. در پنل آروان یک باکت بساز (مثلاً `khabavar-media` و `khabavar-backup`).
2. کلید دسترسی بساز و در `khabavar-api.env` بگذار:
   `KH_STORAGE_ADAPTER=s3` + endpoint/region/bucket/keys (نام‌ها در `deploy/env/*.example`).
3. `deploy/scripts/backup.sh` را به همان باکت بفرست (Path-Style)، رمزنگاری‌شده.
4. **تمرین بازیابی** را یک‌بار واقعاً انجام بده: restore روی دیتابیس موقت، سپس
   `KH_TEST_PG_DSN` را روی همان بگذار و `go test ./...` بگیر.

## ۷. چک‌لیست Go-Live

- [ ] `pre-deploy-check.sh` → `PRE-DEPLOY: clean`
- [ ] چهار دامنه TLS سبز، HSTS فعال
- [ ] `/oauth/authorize` بدون پارامتر → 400 (نه 404)
- [ ] اولین `admin_users` ساخته شد و ورود پنل کار می‌کند
- [ ] درگاه پرداخت واقعی + `KH_PAYMENT_WEBHOOK_SECRET` تنظیم شد (بدون آن پرداخت بسته است)
- [ ] سرویس پیامک واقعی (`KH_SMS_ADAPTER`) وصل شد
- [ ] بکاپ روزانه اجرا شد و یک restore واقعی تست شد
- [ ] مانیتورینگ بیرونی روی چهار دامنه
- [ ] دسترسی دوم شخص و فهرست تماس اضطراری ثبت شد

## هزینهٔ ماهانهٔ تخمینی

```
ابرک 2/4/50 + IPv4              ۲٬۴۲۲٬۸۰۰
بکاپ (۱۷٬۲۸۰/GB) ۲۰GB             ۳۴۵٬۶۰۰
آبجکت استورج (مدیا/بکاپ)         متغیر، چند صد هزار
ترافیک ورودی تا 250GB            رایگان
─────────────────────────────────────────
حدود ۲٬۸ تا ۳ میلیون تومان در ماه
```

قیمت‌ها از صفحهٔ رسمی قیمت‌گذاری آروان در تاریخ ۲۰۲۶-۱۲-۱۳ خوانده شده‌اند؛ قبل از خرید
دوباره چک کن.
