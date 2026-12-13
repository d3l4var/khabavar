#!/usr/bin/env bash
# backup.sh — پشتیبان منطقی روزانهٔ KHABAVAR (R-18 §۷)
#
# چرا بازنویسی شد: نسخهٔ قبلی `pg_dump "${DB_NAME}"` را بدون اتصال اجرا می‌کرد، یعنی با
# peer auth به‌عنوان کاربر cron (root) وصل می‌شد و با «role root does not exist» می‌مرد؛
# خروجی custom را دوباره gzip می‌کرد (custom خودش فشرده است) و فایل را .sql.gz می‌نامید؛
# و هیچ بررسی‌ای روی سالم بودن آرشیو نداشت.
#
# نقش: backup_operator (pg_read_all_data) از /etc/khabavar/db-credentials.env.
#
# Usage:
#   sudo deploy/scripts/backup.sh
#   KH_BACKUP_DSN=postgres://backup_operator:…@127.0.0.1:5432/khabavar?sslmode=disable …
set -euo pipefail

BACKUP_DIR="${KH_BACKUP_DIR:-/var/backups/khabavar}"
KH_DB_NAME="${KH_DB_NAME:-khabavar}"
KH_CRED_FILE="${KH_CRED_FILE:-/etc/khabavar/db-credentials.env}"
RETENTION_DAILY="${KH_RETENTION_DAILY:-30}"
RETENTION_WEEKLY="${KH_RETENTION_WEEKLY:-84}"   # ۱۲ هفته
TS="$(date +%Y%m%d_%H%M%S)"
DAILY_FILE="${BACKUP_DIR}/daily/khabavar_${TS}.dump"
WEEKLY_FILE="${BACKUP_DIR}/weekly/khabavar_weekly_$(date +%Y%m%d).dump"

say() { printf '[%s] %s\n' "$(date '+%Y-%m-%d %H:%M:%S')" "$*"; }
die() { printf '[%s] ERROR: %s\n' "$(date '+%Y-%m-%d %H:%M:%S')" "$*" >&2; exit 1; }

# DSN بکاپ: صریح، یا ساخته‌شده از رمز backup_operator
if [ -z "${KH_BACKUP_DSN:-}" ]; then
  [ -r "$KH_CRED_FILE" ] || die "$KH_CRED_FILE خواندنی نیست (اول wire-db-roles.sh)"
  # shellcheck disable=SC1090
  . "$KH_CRED_FILE"
  [ -n "${KH_BACKUP_PASSWORD:-}" ] || die "KH_BACKUP_PASSWORD در $KH_CRED_FILE نیست"
  KH_BACKUP_DSN=$(printf 'postgres://backup_operator:%s@127.0.0.1:5432/%s?sslmode=disable' \
    "$KH_BACKUP_PASSWORD" "$KH_DB_NAME")
fi

mkdir -p "${BACKUP_DIR}/daily" "${BACKUP_DIR}/weekly"

say "backup of ${KH_DB_NAME} → ${DAILY_FILE}"
# --format=custom خودش فشرده است؛ gzip اضافه فقط CPU می‌سوزاند و پسوند را دروغ می‌کند.
pg_dump "$KH_BACKUP_DSN" --format=custom --no-owner --no-privileges --file="$DAILY_FILE" \
  || die "pg_dump شکست خورد"

# آرشیوی که خوانده نشود، آرشیو نیست: فهرست محتوا را بخوان.
pg_restore --list "$DAILY_FILE" >/dev/null || die "آرشیو تولیدشده خواندنی نیست: $DAILY_FILE"
size=$(du -h "$DAILY_FILE" | cut -f1)
tables=$(pg_restore --list "$DAILY_FILE" | grep -c 'TABLE DATA' || true)
say "ok: ${size} · ${tables} جدول داده"

if [ "$(date +%u)" = "7" ]; then
  cp "$DAILY_FILE" "$WEEKLY_FILE"
  say "weekly copy: ${WEEKLY_FILE}"
fi

# خارج از سرور (DEP §۷): بدون این، بکاپ روی همان دیسکی است که باید از آن بازیابی شود.
if [ -n "${KH_BACKUP_S3_BUCKET:-}" ]; then
  if command -v aws >/dev/null 2>&1; then
    aws --endpoint-url "${KH_BACKUP_S3_ENDPOINT:?}" s3 cp "$DAILY_FILE" \
      "s3://${KH_BACKUP_S3_BUCKET}/daily/$(basename "$DAILY_FILE")" --only-show-errors \
      || die "آپلود به آبجکت استورج شکست خورد"
    say "uploaded to s3://${KH_BACKUP_S3_BUCKET}/daily/"
  else
    say "WARN: KH_BACKUP_S3_BUCKET تنظیم است ولی aws CLI نصب نیست — بکاپ فقط محلی است"
  fi
else
  say "WARN: KH_BACKUP_S3_BUCKET تنظیم نشده — بکاپ روی همان سرور است (DEP §۷ نقض می‌شود)"
fi

find "${BACKUP_DIR}/daily"  -name 'khabavar_*.dump'        -mtime +"${RETENTION_DAILY}"  -delete
find "${BACKUP_DIR}/weekly" -name 'khabavar_weekly_*.dump' -mtime +"${RETENTION_WEEKLY}" -delete
say "pruned: daily>${RETENTION_DAILY}d · weekly>${RETENTION_WEEKLY}d"
