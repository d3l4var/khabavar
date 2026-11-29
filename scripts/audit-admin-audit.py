#!/usr/bin/env python3
"""Every admin write route must leave a trail.

Why: an admin action that writes money, stock or content without an audit row cannot be
reconstructed. When a refund is disputed or a partner's numbers disagree with ours, the audit log
is the only answer, and a handler that forgot to write one leaves a hole nobody notices until then.

How it decides: for each `api.admin("POST|PATCH|PUT|DELETE ...")` mount it resolves the handler
function and asks whether an audit write is *reachable* from it inside the same package — a call
graph over the package's own functions, not a text match. Text matching over-reports (a package
that routes every write through one `s.audit()` helper looks clean to nobody), and guessing two
levels deep under-reports in the other direction. Reachability is the honest question.

Usage:
  python3 scripts/audit-admin-audit.py            # report
  python3 scripts/audit-admin-audit.py --fail     # exit 1 when a route has no trail
"""
import glob
import os
import re
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
ROUTES = os.path.join(ROOT, "cmd", "khabavar", "routes.go")

ADMIN_WRITE = re.compile(
    r'api\.(?:admin|adminCustomer)\(\s*"(POST|PATCH|PUT|DELETE)\s+([^"]+)"\s*,\s*(.+?)\)\s*$', re.M
)
FUNC = re.compile(r"^func (?:\(([^)]*)\)\s*)?([A-Za-z_][A-Za-z0-9_]*)\(", re.M)
# Anything that ultimately records an audit row. These are the sinks reachability looks for.
SINK = re.compile(r"auditor\.Record\(|\.Record\(ctx|\.Record\(r\.Context|\.Record\(c\.Context")
CALL = re.compile(r"\.([A-Za-z_][A-Za-z0-9_]*)\(|\.([A-Za-z_][A-Za-z0-9_]*)[,)]|(?<![\w.])([a-z][A-Za-z0-9_]*)\(")


def package_functions(pkg_dir):
    """{func name: body} for every non-test file in the package."""
    funcs = {}
    for path in sorted(glob.glob(os.path.join(pkg_dir, "*.go"))):
        if path.endswith("_test.go"):
            continue
        with open(path, encoding="utf-8") as f:
            text = f.read()
        matches = list(FUNC.finditer(text))
        for i, m in enumerate(matches):
            end = matches[i + 1].start() if i + 1 < len(matches) else len(text)
            receiver, name = (m.group(1) or ""), m.group(2)
            body = text[m.start():end]
            # A name can belong to both a Service method and a store method. The Service one is
            # the one a handler reaches, so it wins the slot.
            if name in funcs and "Service" not in receiver:
                continue
            funcs[name] = body
    return funcs


def reaches_audit(start, funcs, seen=None):
    """True when an audit write is reachable from `start` through same-package calls."""
    if seen is None:
        seen = set()
    if start in seen:
        return False
    seen.add(start)
    body = funcs.get(start)
    if body is None:
        return False
    if SINK.search(body):
        return True
    for group in CALL.findall(body):
        callee = group[0] or group[1] or group[2]
        if not callee or callee == start:
            continue
        if reaches_audit(callee, funcs, set(seen)):
            return True
    return False


def handler_name(expr):
    handlers = re.findall(r"([A-Z][A-Za-z0-9_]*Handler)\b", expr)
    if handlers:
        return handlers[-1]
    m = re.search(r"([A-Z][A-Za-z0-9_]*)\s*\(", expr)
    return m.group(1) if m else ""


def main():
    fail = "--fail" in sys.argv

    with open(ROUTES, encoding="utf-8") as f:
        routes_text = f.read()

    pkg_cache = {}
    missing = []
    checked = 0

    for m in ADMIN_WRITE.finditer(routes_text):
        method, path, expr = m.group(1), m.group(2), m.group(3)
        checked += 1

        pm = re.search(r"([a-z][A-Za-z0-9_]*)\.([A-Z][A-Za-z0-9_]*Handler)", expr)
        pkg_name = pm.group(1) if pm else ""
        name = handler_name(expr)

        if pkg_name not in pkg_cache:
            pkg_dir = os.path.join(ROOT, "internal", "modules", pkg_name)
            pkg_cache[pkg_name] = package_functions(pkg_dir) if os.path.isdir(pkg_dir) else {}
        funcs = pkg_cache[pkg_name]

        if not funcs:
            missing.append((method, path, name, "package not found"))
            continue
        if name not in funcs:
            missing.append((method, path, name, "handler source not found"))
            continue
        if not reaches_audit(name, funcs):
            missing.append((method, path, name, "no audit write reachable"))

    print(f"admin write routes: {checked}")
    if not missing:
        print("ADMIN AUDIT: clean — every write route leaves a trail")
        return 0

    print(f"\nWITHOUT AN AUDIT TRAIL ({len(missing)}):")
    for method, path, name, why in missing:
        print(f"  {method:6} {path:56} {name:36} {why}")
    return 1 if fail else 0


if __name__ == "__main__":
    sys.exit(main())
