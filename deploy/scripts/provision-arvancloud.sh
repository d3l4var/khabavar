#!/usr/bin/env bash
# provision-arvancloud.sh — آماده‌سازی پایهٔ یک ابرک تازهٔ ابر آروان برای KHABAVAR.
#
# این اسکریپت فقط «پایه» را می‌سازد: سخت‌سازی، بسته‌ها، کاربران سیستمی، مسیرها، فایروال و
# PostgreSQL 16. باینری، envها، nginx و TLS کار release است (docs/runbooks/DEPLOYMENT.md).
#
# چرا جدا: پایه یک‌بار در عمر سرور اجرا می‌شود و باید idempotent باشد؛ release هر بار.
# هر دو بار اجرا شدن این فایل بی‌خطر است.
#
# Usage:
#   sudo deploy/scripts/provision-arvancloud.sh
#   sudo KH_SKIP_FIREWALL=1 deploy/scripts/provision-arvancloud.sh   # اگر فایروال شبکهٔ آروان را جدا تنظیم می‌کنی
#
# پیش‌نیاز: Ubuntu 22.04/24.04 (تصویر ابرک)، دسترسی root، و کلید SSH (رمز ورود خاموش می‌شود).
set -euo pipefail

say()  { printf '\n== %s\n' "$*"; }
info() { printf '   %s\n' "$*"; }
die()  { printf 'ERROR: %s\n' "$*" >&2; exit 1; }

[ "$(id -u)" -eq 0 ] || die "با root اجرا کن"
. /etc/os-release
[ "${ID:-}" = "ubuntu" ] || die "این اسکریپت برای Ubuntu نوشته شده (تشخیص: ${ID:-?})"

# ── ۱. بسته‌های پایه ────────────────────────────────────────────────────────────────────────
say "base packages"
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
apt-get install -y -qq --no-install-recommends \
  ca-certificates curl gnupg jq openssl \
  nginx certbot python3-certbot-nginx \
  fail2ban unattended-upgrades chrony ufw \
  postgresql-client-common
info "base packages installed"

# ── ۲. PostgreSQL 16 از مخزن رسمی (نسخهٔ واحد، DEP §۲) ─────────────────────────────────────
say "postgresql 16 (pgdg)"
install -d /usr/share/postgresql-common/pgdg
if [ ! -s /usr/share/postgresql-common/pgdg/apt.postgresql.org.asc ]; then
  curl -fsSL https://www.postgresql.org/media/keys/ACCC4CF8.asc \
    -o /usr/share/postgresql-common/pgdg/apt.postgresql.org.asc
fi
printf 'deb [signed-by=/usr/share/postgresql-common/pgdg/apt.postgresql.org.asc] https://apt.postgresql.org/pub/repos/apt %s-pgdg main\n' \
  "${VERSION_CODENAME}" > /etc/apt/sources.list.d/pgdg.list
apt-get update -qq
apt-get install -y -qq postgresql-16
systemctl enable --now postgresql
info "postgresql $(psql --version | awk '{print $3}') on $(pg_lsclusters -h | awk 'NR==1{print $1"/"$2" port "$3}')"

# ── ۳. کاربران سیستمی (هیچ سرویسی با root اجرا نمی‌شود — DEP §۲) ────────────────────────────
say "system users"
for u in khabavar-api khabavar-worker; do
  if id "$u" >/dev/null 2>&1; then
    info "user $u exists"
  else
    useradd --system --home-dir /var/lib/khabavar --no-create-home \
            --shell /usr/sbin/nologin "$u"
    info "created user $u"
  fi
done

# ── ۴. مسیرها ──────────────────────────────────────────────────────────────────────────────
say "directories"
install -d -o root -g root -m 0755 /opt/khabavar/bin
install -d -o root -g root -m 0750 /etc/khabavar
install -d -o khabavar-api -g khabavar-api -m 0755 /var/lib/khabavar /var/lib/khabavar/media
install -d -o khabavar-api -g khabavar-api -m 0755 /var/log/khabavar
install -d -o root -g root -m 0755 /var/backups/khabavar
for app in main shop admin magazine; do
  install -d -o root -g root -m 0755 "/var/www/$app"
done
# worker باید بتواند در /var/lib/khabavar بنویسد (ReadWritePaths واحد worker)
chgrp khabavar-worker /var/lib/khabavar
chmod 0775 /var/lib/khabavar
info "/opt/khabavar/bin · /etc/khabavar · /var/lib/khabavar · /var/log/khabavar · /var/www/{main,shop,admin,magazine}"

# ── ۵. سخت‌سازی SSH و فایروال ──────────────────────────────────────────────────────────────
say "ssh hardening"
install -d -m 0755 /etc/ssh/sshd_config.d
cat > /etc/ssh/sshd_config.d/99-khabavar.conf <<'CONF'
# KHABAVAR — DEP §۲: فقط کلید عمومی، بدون رمز
PasswordAuthentication no
KbdInteractiveAuthentication no
PermitRootLogin prohibit-password
CONF
# تصاویر ابری آروان openssh-server دارند، ولی یک تصویر مینیمال/کانتینر ندارد. نبودن sshd
# نباید کل provisioning را متوقف کند؛ فقط هشدار بده که سخت‌سازی SSH اعمال نشده.
if command -v sshd >/dev/null 2>&1; then
  sshd -t || die "کانفیگ sshd نامعتبر است"
  systemctl reload ssh 2>/dev/null || systemctl reload sshd
  info "password login disabled (کلید SSH خودت را قبل از این مرحله تست کن)"
else
  info "WARN: sshd نصب نیست — سخت‌سازی SSH اعمال نشد (روی سرور واقعی این اتفاق نمی‌افتد)"
fi

if [ "${KH_SKIP_FIREWALL:-0}" != "1" ]; then
  say "firewall"
  ufw --force reset >/dev/null
  ufw default deny incoming >/dev/null
  ufw default allow outgoing >/dev/null
  # شمارهٔ پورت، نه نام profile: پروفایل OpenSSH فقط وقتی وجود دارد که openssh-server نصب
  # باشد، و روی یک تصویر مینیمال نیست — و آن‌وقت کل provisioning می‌ایستاد.
  ufw allow 22/tcp >/dev/null
  ufw allow 80/tcp >/dev/null
  ufw allow 443/tcp >/dev/null
  ufw --force enable >/dev/null
  ufw status | sed -n '1p;/^22\|^80\|^443/p'
  info "ufw: 22/80/443 only"
fi

# ── ۶. سرویس‌های نگه‌داری ──────────────────────────────────────────────────────────────────
say "maintenance services"
systemctl enable --now fail2ban
systemctl enable --now chrony
# NTP برای صحت مهرهای Audit Log (DEP §۲)
timedatectl set-ntp true || true
cat > /etc/apt/apt.conf.d/20auto-upgrades <<'CONF'
APT::Periodic::Update-Package-Lists "1";
APT::Periodic::Unattended-Upgrade "1";
CONF
systemctl enable --now unattended-upgrades
info "fail2ban · chrony (ntp) · unattended-upgrades"

# ── ۷. swap ملایم: خرابی یک unit نباید سرور را بکشد (DEP §۲) ───────────────────────────────
say "swap"
if swapon --show | grep -q .; then
  info "swap already active"
else
  fallocate -l 2G /swapfile
  chmod 600 /swapfile
  mkswap /swapfile >/dev/null
  swapon /swapfile
  grep -q '^/swapfile' /etc/fstab || echo '/swapfile none swap sw 0 0' >> /etc/fstab
  sysctl -w vm.swappiness=10 >/dev/null
  printf 'vm.swappiness=10\n' > /etc/sysctl.d/99-khabavar.conf
  info "2G swapfile active, swappiness=10"
fi

# ── ۸. خلاصه و قدم بعد ────────────────────────────────────────────────────────────────────
say "done"
cat <<'NEXT'
قدم‌های بعد (docs/runbooks/ARVANCLOUD-PROVISIONING.md):
  1. دیتابیس و نقش‌ها:  deploy/scripts/wire-db-roles.sh
  2. باینری و envها:     docs/runbooks/DEPLOYMENT.md §۳-§۴
  3. nginx + TLS:        docs/runbooks/DEPLOYMENT.md §۵
  4. گیت استقرار:        KH_BASE=https://khabavar.ir scripts/pre-deploy-check.sh
NEXT
