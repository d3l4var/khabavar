#!/usr/bin/env bash
# pre-deploy-check.sh — the three checks that only a real deployment can fail.
#
# Why this file exists: three defects shipped past build, vet, gofmt, tsc, the unit suite and
# the a11y gate, and each one was caught only by running the deployment:
#
#   1. nginx answered the apps' own /api/ calls with index.html. The panel was "broken" in
#      production while the API was healthy. No Go test and no tsc can see a missing proxy.
#   2. the migrations were not idempotent, so `khabavar migrate` worked exactly once per
#      database — the second deploy would have failed. Only a second run shows it.
#   3. cmd/khabavar/jsonerrors.go rewrote every 404 a module wrote on purpose, so the specific
#      code a client branches on came out as "not_found". Only calling the same DELETE twice
#      against the real server shows it.
#
# Usage:
#   scripts/pre-deploy-check.sh                         # API on http://127.0.0.1:8099
#   KH_BASE=http://127.0.0.1:8082 scripts/pre-deploy-check.sh    # through nginx (the real shape)
#   KH_SPA_BASE=http://127.0.0.1:8082 …                          # adds the SPA fallback check
#   KH_DB_URL=postgres://… KH_BINARY=/path/to/khabavar …         # adds the migrate-twice check
#
# Exit code 1 on any failure, so a deploy pipeline can gate on it.
set -uo pipefail

BASE="${KH_BASE:-http://127.0.0.1:8099}"
API="$BASE/api/v1"
BIN="${KH_BINARY:-$(command -v khabavar || echo /tmp/khabavar)}"
EMAIL="${KH_ADMIN_EMAIL:-root@khabavar.ir}"
PASSWORD="${KH_ADMIN_PASSWORD:-Khabavar!Dev2026}"

PASS=0
FAIL=0
failed=()

ok()   { PASS=$((PASS + 1)); printf 'PASS  %s\n' "$1"; }
bad()  { FAIL=$((FAIL + 1)); failed+=("$1"); printf 'FAIL  %s\n      %s\n' "$1" "${2:-}"; }

# ── 1. the API answers JSON through whatever is in front of it ─────────────────────────────
# A 200 with <html> is the failure this check exists for: it looks fine to a status-code test
# and breaks every fetch in the browser.
check_api_json() {
  local body ct code
  body=$(curl -s -m 10 -w '\n%{http_code}\n%{content_type}' "$API/categories" 2>/dev/null)
  code=$(printf '%s' "$body" | tail -2 | head -1)
  ct=$(printf '%s' "$body" | tail -1)
  if [ "$code" != "200" ]; then
    bad "GET /api/v1/categories → 200" "got $code from $API/categories"
    return
  fi
  case "$ct" in
    application/json*) ;;
    *) bad "GET /api/v1/categories is JSON" "content-type is '$ct' — a proxy is serving the SPA shell for API paths"; return ;;
  esac
  printf '%s' "$body" | head -n -2 | grep -q '^{' || {
    bad "GET /api/v1/categories is JSON" "body does not start with '{'"; return; }
  ok "GET /api/v1/categories → 200 application/json"
}

# The panel's deep link must reach the SPA, not a 404: the routers live in the hash, but the
# first paint of a path is a real request. Separate base, because the API origin has no SPA —
# running this against the API port tests nothing and would fail for the wrong reason.
check_spa_fallback() {
  if [ -z "${KH_SPA_BASE:-}" ]; then
    printf 'SKIP  SPA history fallback (set KH_SPA_BASE, e.g. http://127.0.0.1:8082)\n'
    return
  fi
  local code
  code=$(curl -s -o /dev/null -m 10 -w '%{http_code}' "$KH_SPA_BASE/products/00000000-0000-4000-8000-000000000000" 2>/dev/null)
  if [ "$code" = "200" ]; then
    ok "SPA history fallback → 200"
  else
    bad "SPA history fallback → 200" "got $code; a deep link would 404"
  fi
}

# ── 2. migrate is safe to run twice ────────────────────────────────────────────────────────
# The first run against a fresh database must apply everything; the second must apply nothing.
check_migrate_idempotent() {
  if [ -z "${KH_DB_URL:-}" ]; then
    printf 'SKIP  migrate twice (set KH_DB_URL)\n'
    return
  fi
  if [ ! -x "$BIN" ]; then
    bad "migrate twice" "no binary at $BIN (set KH_BINARY)"
    return
  fi
  local first second
  first=$("$BIN" migrate 2>&1)
  if [ $? -ne 0 ]; then
    bad "migrate (first run)" "$(printf '%s' "$first" | tail -2)"
    return
  fi
  second=$("$BIN" migrate 2>&1)
  if [ $? -ne 0 ]; then
    bad "migrate (second run)" "$(printf '%s' "$second" | tail -2)"
    return
  fi
  if printf '%s' "$second" | grep -q '"msg":"migrations: applied"'; then
    bad "migrate twice is a no-op" "the second run applied a migration again — it is not idempotent"
    return
  fi
  ok "migrate twice: second run applied nothing"
}

# ── 3. a module's own 404 code survives the JSON error wrapper ─────────────────────────────
# The wrapper used to overwrite every 404 with {"code":"not_found"}, which is exactly the code a
# client cannot branch on. Detaching the same media twice is the cheapest way to see it.
check_specific_404() {
  local token pid mid first second code
  token=$(curl -s -m 10 -X POST "$API/auth/admin/login" -H 'Content-Type: application/json' \
    -d "{\"email\":\"$EMAIL\",\"password\":\"$PASSWORD\"}" | sed -n 's/.*"access_token":"\([^"]*\)".*/\1/p')
  if [ -z "$token" ]; then
    bad "specific 404 code" "could not sign in as $EMAIL (rate limit, or the account is missing)"
    return
  fi
  pid=$(curl -s -m 10 -X POST "$API/admin/products" -H "Authorization: Bearer $token" \
    -H 'Content-Type: application/json' \
    -d "{\"title\":\"pre-deploy check\",\"slug\":\"pre-deploy-check-$(date +%s)\"}" \
    | sed -n 's/.*"id":"\([^"]*\)".*/\1/p')
  if [ -z "$pid" ]; then
    bad "specific 404 code" "could not create a product to attach media to"
    return
  fi
  mid=$(curl -s -m 10 -X POST "$API/admin/products/$pid/media" -H "Authorization: Bearer $token" \
    -H 'Content-Type: application/json' -d '{"storage_key":"media/pre-deploy-check.jpg"}' \
    | sed -n 's/.*"id":"\([^"]*\)".*/\1/p')
  if [ -z "$mid" ]; then
    bad "specific 404 code" "could not attach media"
    return
  fi
  first=$(curl -s -o /dev/null -m 10 -w '%{http_code}' -X DELETE "$API/admin/products/$pid/media/$mid" \
    -H "Authorization: Bearer $token")
  second=$(curl -s -m 10 -X DELETE "$API/admin/products/$pid/media/$mid" -H "Authorization: Bearer $token")
  code=$(printf '%s' "$second" | sed -n 's/.*"code":"\([^"]*\)".*/\1/p')
  if [ "$first" != "200" ]; then
    bad "detach media → 200" "got $first"
    return
  fi
  if [ "$code" = "product_media_not_found" ]; then
    ok "second detach keeps its own code (product_media_not_found)"
  else
    bad "second detach keeps its own code" "got code='$code' — the JSON error wrapper is overwriting module 404s"
  fi
}

printf 'pre-deploy check against %s\n\n' "$BASE"
check_api_json
check_spa_fallback
check_migrate_idempotent
check_specific_404

printf '\npass %d · fail %d\n' "$PASS" "$FAIL"
if [ "$FAIL" -gt 0 ]; then
  printf 'failed: %s\n' "${failed[*]}"
  exit 1
fi
printf 'PRE-DEPLOY: clean\n'
