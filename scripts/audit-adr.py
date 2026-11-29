#!/usr/bin/env python3
"""Code that cites an ADR must be able to point at one.

Why: a comment saying "ADR-ARCH-008 requires this" is a claim of authority. If the file does not
exist, the comment is asking the reader to trust a document they cannot open — and the next person
either believes it or ignores it, and both are wrong.

This gate ratchets. Ten ADRs are cited from Go today and none are written; failing on all ten would
block every build and teach people to skip the gate. So the existing citations are recorded as
known debt and reported, while any NEW citation must ship with its file. The list only shrinks.

Usage:  python3 scripts/audit-adr.py [--fail]
"""
import glob
import os
import re
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
ADR_DIR = os.path.join(ROOT, "docs", "adr")

# Cited from Go before this gate existed. Write the ADR, then delete the line.
KNOWN_DEBT = {
    "ADR-ARCH-00",
    "ADR-ARCH-007",
    "ADR-ARCH-008",
    "ADR-ARCH-010",
    "ADR-ARCH-011",
    "ADR-COM-001",
    "ADR-CONTENT-001",
    "ADR-DATA-001",
    "ADR-DB-002",
    "ADR-IAM-00",
}

PATTERN = re.compile(r"ADR-[A-Z]+-[0-9]+")


def written():
    names = set()
    for path in glob.glob(os.path.join(ADR_DIR, "*.md")):
        base = os.path.basename(path)
        m = PATTERN.match(base)
        if m:
            names.add(m.group(0))
    return names


def cited_in_go():
    found = {}
    for path in glob.glob(os.path.join(ROOT, "**", "*.go"), recursive=True):
        if "/vendor/" in path:
            continue
        try:
            text = open(path, encoding="utf-8").read()
        except OSError:
            continue
        for adr in PATTERN.findall(text):
            found.setdefault(adr, set()).add(os.path.relpath(path, ROOT))
    return found


def main():
    fail = "--fail" in sys.argv
    have = written()
    cited = cited_in_go()

    new_breaks = []
    for adr in sorted(cited):
        if adr in have:
            continue
        if adr in KNOWN_DEBT:
            continue
        new_breaks.append(adr)

    print(f"  ADR files written:        {len(have)}")
    print(f"  ADRs cited from Go:       {len(cited)}")
    print(f"  cited and written:        {len([a for a in cited if a in have])}")
    print(f"  cited, known debt:        {len([a for a in cited if a in KNOWN_DEBT and a not in have])}")

    if new_breaks:
        print()
        print("NEW CITATIONS WITH NO ADR FILE (write the ADR, or drop the citation):")
        for adr in new_breaks:
            print(f"  {adr}  ← {', '.join(sorted(cited[adr]))}")
        print()
        print(f"ADR GATE: {len(new_breaks)} new citation(s) point at nothing")
        return 1 if fail else 0

    debt = sorted(a for a in KNOWN_DEBT if a not in have)
    if debt:
        print()
        print(f"known debt ({len(debt)}): {', '.join(debt)}")
    print()
    print("ADR GATE: clean — no new citation points at a missing document")
    return 0


if __name__ == "__main__":
    sys.exit(main())
