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
# Empty as of 2026-11-29: every ADR cited from Go now has a file. The set stays so that a future
# migration can record debt deliberately instead of weakening the gate for everyone.
KNOWN_DEBT = set()

PATTERN = re.compile(r"ADR-[A-Z]+-[0-9]+")

# ADR ids are identifiers: ASCII digits only. A Persian numeral inside an id is invisible to grep
# and splits one id into two.
NON_ASCII_ID = re.compile(r"ADR-[A-Z]+-[0-9\u06F0-\u06F9]+")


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

    mixed = []
    for path in glob.glob(os.path.join(ROOT, "**", "*.go"), recursive=True):
        try:
            text = open(path, encoding="utf-8").read()
        except OSError:
            continue
        for m in NON_ASCII_ID.finditer(text):
            if any("\u06F0" <= c <= "\u06F9" for c in m.group(0)):
                mixed.append((os.path.relpath(path, ROOT), m.group(0)))

    print(f"  ADR files written:        {len(have)}")
    print(f"  ADRs cited from Go:       {len(cited)}")
    print(f"  cited and written:        {len([a for a in cited if a in have])}")
    print(f"  cited, known debt:        {len([a for a in cited if a in KNOWN_DEBT and a not in have])}")

    if mixed:
        print()
        print("ADR IDS WITH A NON-ASCII DIGIT (unsearchable — use ASCII digits):")
        for path, adr in mixed:
            print(f"  {adr}  ← {path}")
        print()
        print(f"ADR GATE: {len(mixed)} id(s) cannot be grepped")
        return 1 if fail else 0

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
