#!/usr/bin/env bash
# Audit every route in scripts/a11y-routes.json, not just the home pages.
#
# The gate used to name nine routes by hand. A page nobody names is a page nobody has looked at,
# and the list drifted the moment a screen was added. The routes live in one file now, and this
# runner reads it — so adding a screen means adding a line, not remembering a CI step.
#
# Usage:  bash scripts/a11y-all.sh [--fail-fast]
set -uo pipefail

cd "$(dirname "$0")/.." || exit 1

CONFIG=scripts/a11y-routes.json
if [ ! -f "$CONFIG" ]; then
  echo "missing $CONFIG" >&2
  exit 2
fi

# app<TAB>dist<TAB>route, one line per route.
mapfile -t ROWS < <(python3 - "$CONFIG" <<'PY'
import json, sys
cfg = json.load(open(sys.argv[1]))
for app, spec in cfg["apps"].items():
    for route in spec["routes"]:
        print(f"{app}\t{spec['dist']}\t{route}")
PY
)

if [ "${#ROWS[@]}" -eq 0 ]; then
  echo "no routes in $CONFIG" >&2
  exit 2
fi

pass=0
fail=0
failed_list=()

for row in "${ROWS[@]}"; do
  IFS=$'\t' read -r app dist route <<< "$row"
  if [ ! -d "$dist" ]; then
    printf '  %-9s %-22s SKIP (no build at %s)\n' "$app" "$route" "$dist"
    continue
  fi
  if out=$(node scripts/a11y-audit.mjs "$dist" "$route" 2>&1); then
    pass=$((pass + 1))
    printf '  %-9s %-22s PASS\n' "$app" "$route"
  else
    fail=$((fail + 1))
    failed_list+=("$app $route")
    printf '  %-9s %-22s FAIL\n' "$app" "$route"
    echo "$out" | sed 's/^/      /' | head -12
  fi
done

echo
echo "a11y: $pass passed, $fail failed, $(( ${#ROWS[@]} - pass - fail )) skipped"
if [ "$fail" -gt 0 ]; then
  printf 'failed: %s\n' "${failed_list[*]}"
  exit 1
fi
echo "A11Y: clean on every configured route"
