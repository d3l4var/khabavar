#!/usr/bin/env python3
"""Print the OSV ids govulncheck found, and exit 1 if there are any.

Why this exists: govulncheck's human output is swallowed by the CI log handling — a run showed a
truncated "ulnerabilities found." with no ids, so the gate was red for a reason nobody could read.
The JSON report is stable, and this prints one line an operator can act on.

Usage:
  govulncheck -format json ./... > /tmp/vuln.json
  python3 scripts/vuln-summary.py /tmp/vuln.json
"""
import json
import sys

path = sys.argv[1] if len(sys.argv) > 1 else "/tmp/vuln.json"

ids = set()
try:
    with open(path, encoding="utf-8") as f:
        for line in f:
            try:
                frame = json.loads(line)
            except json.JSONDecodeError:
                continue
            # The stream mixes finding objects with progress and config frames; some lines decode
            # to a bare string and some carry a string under "finding". Only dicts are findings.
            if not isinstance(frame, dict):
                continue
            finding = frame.get("finding")
            if isinstance(finding, dict) and finding.get("osv"):
                ids.add(finding["osv"])
except FileNotFoundError:
    print(f"no report at {path} — govulncheck did not run")
    sys.exit(2)

if not ids:
    print("govulncheck: no vulnerabilities")
    sys.exit(0)

print(f"VULNERABILITIES ({len(ids)}):")
for v in sorted(ids):
    print(f"  {v}  https://pkg.go.dev/vuln/{v}")
sys.exit(1)
