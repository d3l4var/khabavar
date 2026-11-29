#!/usr/bin/env bash
# Lighthouse on the four apps, with the phase-4 criterion enforced: performance and accessibility
# must be at least 80 on every app.
#
# SEO is measured and reported but NOT enforced on the admin panel. The panel is behind a login and
# serves `Disallow: /`; its SEO score is low because it is not crawlable, which is the correct
# behaviour. Raising that number would mean making the panel indexable.
#
# Chrome: Lighthouse needs a real Chrome. On this network Google's bucket returns 403, so the
# binary comes from the npmmirror mirror:
#   https://registry.npmmirror.com/-/binary/chrome-for-testing/<version>/linux64/chrome-headless-shell-linux64.zip
# Set CHROME_PATH to point at it. On a CI runner with Chrome installed, CHROME_PATH can be empty.
#
# Usage:  bash scripts/lighthouse.sh [--fail]
set -uo pipefail

CHROME=${CHROME_PATH:-}
HOST=${LH_HOST:-10.39.99.168}
OUT=${LH_OUT:-/tmp/lh}
FAIL=0
[[ "${1:-}" == "--fail" ]] && FAIL=1

mkdir -p "$OUT"

declare -A PORTS=( [main]=5180 [shop]=5191 [admin]=5182 [magazine]=5193 )
# The apps must already be served. This script does not start servers: a fallback that spawns
# `python3 -m http.server` was written and then removed untested, because the dev stack was up
# every time it ran. Shipping an unexercised code path is the thing this project forbids — so the
# script says what it needs instead.
for app in main shop admin magazine; do
  port=${PORTS[$app]}
  if ! curl -sf -o /dev/null --max-time 2 "http://$HOST:$port/"; then
    echo "lighthouse: nothing is serving http://$HOST:$port/ ($app)" >&2
    echo "            start the apps first, or set LH_HOST to where they are" >&2
    exit 2
  fi
done

FLAGS="--headless --no-sandbox --disable-gpu --disable-dev-shm-usage"
if [[ -n "$CHROME" ]]; then
  export CHROME_PATH="$CHROME"
fi

printf "%-10s %-6s %-6s %-6s %-6s\n" app perf a11y bp seo
BREAKS=0

for app in main shop admin magazine; do
  file="$OUT/$app.json"
  npx --yes lighthouse@12 "http://$HOST:${PORTS[$app]}/" \
    --quiet --output=json --output-path="$file" \
    --chrome-flags="$FLAGS" \
    --only-categories=performance,accessibility,best-practices,seo >/dev/null 2>&1

  read -r perf a11y bp seo < <(python3 - "$file" <<'PY'
import json, sys
try:
    d = json.load(open(sys.argv[1]))
except Exception:
    print("0 0 0 0")
    raise SystemExit(0)
c = d["categories"]
def s(k):
    v = c.get(k, {}).get("score")
    return 0 if v is None else round(v * 100)
print(s("performance"), s("accessibility"), s("best-practices"), s("seo"))
PY
)

  printf "%-10s %-6s %-6s %-6s %-6s\n" "$app" "$perf" "$a11y" "$bp" "$seo"

  if (( perf < 80 )); then
    echo "  ✗ $app performance $perf < 80"
    BREAKS=$((BREAKS + 1))
  fi
  if (( a11y < 80 )); then
    echo "  ✗ $app accessibility $a11y < 80"
    BREAKS=$((BREAKS + 1))
  fi
done

echo
if (( BREAKS > 0 )); then
  echo "LIGHTHOUSE: $BREAKS score(s) below the phase-4 floor of 80"
  exit $(( FAIL ? 1 : 0 ))
fi
echo "LIGHTHOUSE: performance and accessibility ≥ 80 on all four apps"
echo "  (admin SEO is intentionally low: the panel serves Disallow: / and must not be indexable)"
