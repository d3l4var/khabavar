#!/usr/bin/env python3
"""Every external seam must be swappable by configuration alone.

Why: the strategy is mock-first (ADR-ARCH-011) — the shop ships with mocks and swaps in a real
provider after deployment. That promise is only true if, for each seam, all five of these exist:

  1. an interface in the module that owns the capability
  2. a mock implementation of it
  3. a config key the binary reads
  4. a case in the switch that picks the implementation
  5. the key documented in .env.example

Miss any one and "swap it with config" becomes "change code and redeploy", which is the thing the
seam was supposed to prevent. This gate is cheap; discovering it during a production cutover is not.

Usage:  python3 scripts/audit-adapters.py [--fail]
"""
import os
import re
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))

# seam -> (module dir, interface name, mock type, config key)
SEAMS = [
    ("payment",   "internal/modules/commerce",    "PaymentGateway", "MockGateway",   "KH_PAYMENT_ADAPTER"),
    ("sms",       "internal/modules/identity",    "SMSProvider",    "MockSMS",       "KH_SMS_ADAPTER"),
    ("storage",   "internal/modules/media",       "StorageAdapter", "LocalStorage",  "KH_STORAGE_ADAPTER"),
    ("carrier",   "internal/modules/fulfillment", "CarrierAdapter", "MockCarrier",   "KH_CARRIER_ADAPTER"),
    ("partner_catalog", "internal/modules/catalogimport", "PartnerSource", "MockPartner", "KH_PARTNER_ADAPTER"),
]


def read(path):
    with open(path, encoding="utf-8") as f:
        return f.read()


def module_text(rel_dir):
    out = []
    d = os.path.join(ROOT, rel_dir)
    if not os.path.isdir(d):
        return ""
    for name in sorted(os.listdir(d)):
        if name.endswith(".go") and not name.endswith("_test.go"):
            out.append(read(os.path.join(d, name)))
    return "\n".join(out)


def main():
    fail = "--fail" in sys.argv

    config_go = read(os.path.join(ROOT, "internal", "platform", "config", "config.go"))
    main_go = read(os.path.join(ROOT, "cmd", "khabavar", "main.go"))
    env_example = read(os.path.join(ROOT, ".env.example"))

    rows = []
    broken = []

    for name, rel, iface, mock, key in SEAMS:
        text = module_text(rel)
        has_iface = re.search(rf"type {iface} interface \{{", text) is not None
        has_mock = re.search(rf"type {mock} struct", text) is not None
        has_key = re.search(rf'getenv\w*\("{key}"', config_go) is not None
        # A selector function that takes the config and returns this interface. Extra parameters
        # are allowed (smsProvider also takes a logger).
        has_switch = re.search(
            rf"func \w+\(cfg config\.Config[^)]*\) (?:\w+\.)?{iface}\b", main_go
        ) is not None
        has_doc = re.search(rf"^{key}=", env_example, re.M) is not None

        missing = []
        if not has_iface:
            missing.append("interface")
        if not has_mock:
            missing.append("mock")
        if not has_key:
            missing.append("config key")
        if not has_switch:
            missing.append("switch")
        if not has_doc:
            missing.append("documented")

        rows.append((name, iface, mock, key, missing))
        if missing:
            broken.append((name, missing))

    width = max(len(r[0]) for r in rows) + 2
    for name, iface, mock, key, missing in rows:
        status = "ok" if not missing else "MISSING " + ", ".join(missing)
        print(f"  {name:<{width}} {iface:<16} {mock:<14} {key:<22} {status}")

    print()
    if broken:
        print(f"ADAPTER SEAMS: {len(broken)} of {len(SEAMS)} incomplete — a swap would need a code change")
        return 1 if fail else 0
    print(f"ADAPTER SEAMS: {len(SEAMS)}/{len(SEAMS)} swappable by configuration alone")
    return 0


if __name__ == "__main__":
    sys.exit(main())
