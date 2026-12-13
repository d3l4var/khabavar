# Runbook: Deployment (R-18 §۲–§۶)

آخرین به‌روزرسانی: ۲۰۲۶-۱۲-۱۳ — بازنویسی: این نسخه با `deploy/systemd/*.service` و
`deploy/env/*.example` هم‌خوان است.

> نسخهٔ قبلی این ران‌بوک یک کاربر `khabavar` و یک فایل `/etc/khabavar/env` می‌ساخت، در حالی که
> سه unit مخزن `User=khabavar-api` / `User=khabavar-worker` و
> `EnvironmentFile=/etc/khabavar/khabavar-<unit>.env` می‌خواهند. اجرای آن نسخه واحدها را
> بالا نمی‌آورد. این نسخه همان مغایرت را رفع می‌کند.

## هدف

استقرار KHABAVAR روی یک سرور Ubuntu: یک باینری، سه unit (identity / api / worker)،
چهار اپ استاتیک پشت nginx، و PostgreSQL 16.

## پیش‌نیازها

- Ubuntu 22.04/24.04 با دسترسی root (ابرک ابر آروان — `docs/runbooks/ARVANCLOUD-PROVISIONING.md`)
- پایهٔ سرور آماده: `deploy/scripts/provision-arvancloud.sh` (بسته‌ها، کاربران، مسیرها، PG16)
- نقش‌های DB سیم‌کشی‌شده: `deploy/scripts/wire-db-roles.sh`
- باینری ساخته‌شده برای linux/amd64 (از CI یا build محلی)
- چهار دامنه با رکورد DNS آماده: `khabavar.ir`, `shop.`, `magazine.`, `admin.`

## ۱. دیتابیس و نقش‌ها

```bash
# روی سرور، از ریشهٔ مخزن:
sudo KH_SUPER_DSN="postgres://postgres@/postgres?host=/var/run/postgresql" \
     KH_BINARY=/opt/khabavar/bin/khabavar \
     deploy/scripts/wire-db-roles.sh
```

خروجی مورد انتظار: `DB ROLES: wired and proven` با شش خط `PASS`. رمزها در
`/etc/khabavar/db-credentials.env` (root:600) ساخته می‌شوند و **هرگز** در مخزن نمی‌روند.

اگر migration قبلاً اعمال شده: `KH_SKIP_MIGRATE=1`.

## ۲. باینری

```bash
# روی ماشین build یا CI:
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o bin/khabavar ./cmd/khabavar

# انتقال و نصب:
scp bin/khabavar root@server:/tmp/khabavar.new
ssh root@server
install -o root -g root -m 0755 /tmp/khabavar.new /opt/khabavar/bin/khabavar
/opt/khabavar/bin/khabavar version || true
```

نسخهٔ قبلی را برای rollback نگه دار: `cp -p /opt/khabavar/bin/khabavar /opt/khabavar/bin/khabavar.prev`
**قبل از** جای‌گزینی.

## ۳. فایل‌های env (سه فایل، نه یکی)

```bash
cd /path/to/khabavar
for u in api identity worker; do
  install -o root -g root -m 0600 "deploy/env/khabavar-$u.env.example" "/etc/khabavar/khabavar-$u.env"
done
```

سپس مقادیر واقعی را جای‌گزین کن:

| متغیر | کجا | مقدار |
|---|---|---|
| `KH_DB_URL` | هر سه | `postgres://app_runtime:<رمز>@127.0.0.1:5432/khabavar?sslmode=disable` |
| `KH_TOKEN_SIGNING_KEY` | هر سه | **یکسان** در هر سه (`openssl rand -hex 32`)؛ config آن را برای هر نقش اجباری می‌داند و worker بدون آن بالا نمی‌آید |
| `KH_OIDC_ISSUER` | identity | `https://admin.khabavar.ir` |
| `KH_PAYMENT_WEBHOOK_SECRET` | api | کلید درگاه — خالی بماند، تأیید پرداخت بسته است |
| `KH_STORAGE_ADAPTER` | api | `local` یا `s3` (آروان آبجکت استورج) |

`KH_TOKEN_SIGNING_KEY` ناهم‌خوان یعنی هر توکن bearer رد می‌شود و همهٔ کلاینت‌ها بیرون می‌مانند.

> `KH_OIDC_ISSUER` باید یکی از چهار origin موجود باشد. بلوک `id.khabavar.ir` در nginx وجود
> ندارد؛ پنل جریان OIDC را روی origin خودش شروع می‌کند، پس issuer همان `admin.khabavar.ir` است.

## ۴. فرانت‌اندها (release اتمی)

```bash
cd web && npm ci && for app in main shop admin magazine; do npm run build --workspace "$app"; done

# روی سرور، برای هر اپ:
ts=$(date +%Y%m%d%H%M%S)
install -d -o root -g root "/var/www/main/release-$ts"
cp -r web/main/dist/. "/var/www/main/release-$ts/"
ln -sfn "/var/www/main/release-$ts" /var/www/main/current   # تعویض اتمی
# shop / admin / magazine به همین شکل
```

برگشت = بازنشاندن symlink قبلی؛ چند ثانیه، بدون downtime.

## ۵. TLS و nginx (ترتیب مهم است)

`deploy/nginx/khabavar.conf` مستقیم به گواهی اشاره می‌کند، پس nginx تا وقتی گواهی نباشد
بالا نمی‌آید. اول گواهی، بعد nginx:

```bash
# ۱. گواهی — nginx هنوز روشن نیست، پس standalone روی پورت ۸۰
certbot certonly --standalone --non-interactive --agree-tos -m ops@khabavar.ir \
  -d khabavar.ir -d shop.khabavar.ir -d magazine.khabavar.ir -d admin.khabavar.ir

# ۲. کانفیگ
install -d /var/www/acme
install -o root -g root -m 0644 deploy/nginx/khabavar.conf /etc/nginx/sites-available/khabavar.conf
ln -sfn /etc/nginx/sites-available/khabavar.conf /etc/nginx/sites-enabled/khabavar.conf
rm -f /etc/nginx/sites-enabled/default
nginx -t && systemctl reload nginx

# ۳. تمدید: تایمر certbot + reload بعد از تمدید
systemctl enable --now certbot.timer
echo 'deploy-hook = systemctl reload nginx' >> /etc/letsencrypt/cli.ini
```

`deploy/nginx/khabavar.conf` هشت بلوک دارد: چهار بلوک پورت ۸۰ (فقط `/.well-known/acme-challenge/`
و ریدایرکت ۳۰۱) و چهار بلوک ۴۴۳. در هر چهار بلوک ۴۴۳، `/api/v1/auth/` و `/oauth/` به unit
identity و `/api/` به unit api می‌رود. rate limit روی auth/otp: ۱۰ درخواست در دقیقه به ازای هر
IP (لایهٔ اول؛ سقف نرم‌افزاری ۵ در ساعت لایهٔ دوم است).

## ۶. شروع واحدها

```bash
install -o root -g root -m 0644 deploy/systemd/khabavar-*.service /etc/systemd/system/
systemctl daemon-reload
systemctl enable --now khabavar-identity khabavar-api khabavar-worker
systemctl status --no-pager khabavar-identity khabavar-api khabavar-worker
```

## ۷. بررسی سلامت

```bash
curl -sf https://khabavar.ir/healthz   && echo ok      # از طریق nginx (location = /healthz)
curl -sf https://khabavar.ir/readyz    && echo ready      # شامل اتصال DB
curl -sf https://admin.khabavar.ir/api/v1/categories | jq '.data | length'
curl -s -o /dev/null -w '%{http_code}\n' https://admin.khabavar.ir/            # 200 (SPA)
curl -s -o /dev/null -w '%{http_code}\n' https://admin.khabavar.ir/oauth/authorize   # 400، نه 404
```

`/oauth/authorize` بدون پارامتر باید **400** بدهد؛ 404 یعنی هندلر mount نشده.

## ۸. گیت استقرار (اجباری قبل از اعلام ریلیز)

```bash
KH_BASE=https://admin.khabavar.ir \
KH_SPA_BASE=https://admin.khabavar.ir \
KH_DB_URL="postgres://khabavar_owner:<رمز>@127.0.0.1:5432/khabavar?sslmode=disable" \
KH_BINARY=/opt/khabavar/bin/khabavar \
scripts/pre-deploy-check.sh
```

باید `PRE-DEPLOY: clean` بدهد. این سه چیزی را می‌سنجد که build/vet/tsc نمی‌بینند:
پاسخ JSON از پشت proxy، idempotent بودن migration، و کد خطای اختصاصی در تکرار DELETE.

## ۹. ریلیز بعدی و Rollback

```bash
# ریلیز
install -m 0755 /tmp/khabavar.new /opt/khabavar/bin/khabavar
systemctl restart khabavar-api && sleep 2
systemctl restart khabavar-worker && sleep 2
systemctl restart khabavar-identity
curl -sf https://khabavar.ir/readyz && echo ready

# rollback
install -m 0755 /opt/khabavar/bin/khabavar.prev /opt/khabavar/bin/khabavar
systemctl restart khabavar-api khabavar-worker khabavar-identity
```

قاعده‌ها: migration فقط forward؛ هر ریلیز یک علت تغییر؛ پنجرهٔ کم‌ترافیک ۲ تا ۵ بامداد؛
بکاپ قبل از هر ریلیز (`deploy/scripts/backup.sh`).

## نکات

- `KH_TOKEN_SIGNING_KEY` و رمزهای DB فقط در `/etc/khabavar/*` با دسترسی 600.
- هیچ سرویسی با root اجرا نمی‌شود؛ سه unit با `NoNewPrivileges` و `ProtectSystem=strict`.
- اولین حساب کارمند را out-of-band بساز: seed پایه عمداً هیچ `admin_users` نمی‌سازد
  (شکل SQL در `scripts/dev/002_dev_admin.sql`، رمز هرگز از آن فایل).
