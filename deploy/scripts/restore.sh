#!/usr/bin/env bash
# restore.sh — بازیابی پشتیبان KHABAVAR (R-18 §۷)
#
# چرا بازنویسی شد: نسخهٔ قبلی `gunzip -c | pg_restore` می‌زد (ناسازگار با فرمت custom)،
# `dropdb/createdb` را بدون اتصال اجرا می‌کرد (peer auth به‌عنوان root)، و برای migration
# `./bin/khabavar-migrate up` را صدا می‌زد — چنین باینری و چنین زیرفرمانی وجود ندارد. نتیجه
# این بود که بازیابی «موفق» گزارش می‌شد ولی دیتابیس بدون migration و بدون دسترسی
# app_runtime می‌ماند.
#
# Usage:
#   sudo deploy/scripts/restore.sh /var/backups/khabavar/daily/khabavar_20261213_023000.dump
#   sudo KH_RESTORE_DB=khabavar_drill deploy/scripts/restore.sh <dump>   # تمرین بازیابی
set -euo pipefail

DUMP="${1:-}"
KH_DB_NAME="${KH_RESTORE_DB:-khabavar}"
KH_OWNER_ROLE="${KH_OWNER_ROLE:-khabavar_owner}"
KH_CRED_FILE="${KH_CRED_FILE:-/etc/khabavar/db-credentials.env}"
KH_BINARY="${KH_BINARY:-/opt/khabavar/bin/khabavar}"
REPO_DIR="${KH_REPO_DIR:-$(cd "$(dirname "$0")/../.." && pwd)}"

say() { printf '[%s] %s\n' "$(date '+%Y-%m-%d %H:%M:%S')" "$*"; }
die() { printf '[%s] ERROR: %s\n' "$(date '+%Y-%m-%d %H:%M:%S')" "$*" >&2; exit 1; }

[ -n "$DUMP" ] && [ -f "$DUMP" ] || die "usage: $0 <backup.dump>"
[ "$(id -u)" -eq 0 ] || die "با root اجرا کن"
[ -r "$KH_CRED_FILE" ] || die "$KH_CRED_FILE خواندنی نیست"
# shellcheck disable=SC1090
. "$KH_CRED_FILE"

pg_restore --list "$DUMP" >/dev/null || die "آرشیو خواندنی نیست: $DUMP"

say "WARNING: database '${KH_DB_NAME}' روی این سرور drop و بازسازی می‌شود."
say "dump: $DUMP"
read -r -p "برای ادامه 'CONFIRM' را تایپ کن: " confirm
[ "$confirm" = "CONFIRM" ] || { say "aborted"; exit 1; }

say "stopping units"
systemctl stop khabavar-api khabavar-worker khabavar-identity 2>/dev/null || true

say "drop + create ${KH_DB_NAME} (owner ${KH_OWNER_ROLE})"
runuser -u postgres -- dropdb --if-exists "$KH_DB_NAME"
runuser -u postgres -- createdb -O "$KH_OWNER_ROLE" -E UTF8 "$KH_DB_NAME"

say "pg_restore"
# با نقش مالک وصل می‌شویم، نه با postgres: با --no-owner آبجکت‌ها به نام نقشِ متصل ساخته
# می‌شوند، و اگر postgres باشد migration بعدی با «permission denied for table
# schema_migrations» می‌افتد (تجربهٔ تمرین بازیابی).
OWNER_DSN=$(printf 'postgres://%s:%s@127.0.0.1:5432/%s?sslmode=disable' \
  "$KH_OWNER_ROLE" "$KH_OWNER_PASSWORD" "$KH_DB_NAME")
# تازه ساخته شده، پس --clean لازم نیست؛ --exit-on-error تا خطا پنهان نشود.
pg_restore --dbname="$OWNER_DSN" --no-owner --no-privileges --exit-on-error "$DUMP"

say "migrations (bring schema to HEAD)"
[ -x "$KH_BINARY" ] || die "باینری پیدا نشد: $KH_BINARY"
KH_DB_URL="$OWNER_DSN" "$KH_BINARY" migrate

say "re-granting app roles (dump was taken with --no-privileges)"
KH_DB_NAME="$KH_DB_NAME" KH_SKIP_MIGRATE=1 KH_CRED_FILE="$KH_CRED_FILE" KH_BINARY="$KH_BINARY" \
  bash "${REPO_DIR}/deploy/scripts/wire-db-roles.sh"

say "starting units"
systemctl start khabavar-identity khabavar-api khabavar-worker
sleep 3
for p in 8080 8081 8082; do
  printf '  :%s /readyz %s\n' "$p" "$(curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:$p/readyz)"
done
say "restore complete — verify data: curl -s http://127.0.0.1:8080/api/v1/categories | jq '.data|length'"
