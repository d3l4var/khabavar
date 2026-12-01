#!/usr/bin/env python3
"""The panel's editorial state machine must be the backend's.

The panel decides which workflow buttons to offer, and it decides from a hand-written map. A map
written from memory drifts: the status is IN_REVIEW not REVIEW, and UNPUBLISHED exists. When it
drifts the panel does not error — it silently offers the wrong buttons, or none, and an article
becomes unreachable. That is a UI that lies, which is worse than a UI that is missing.

This gate reads both maps and compares them.

Exit 1 on drift.
"""
import re
import sys
from pathlib import Path

GO = Path("internal/modules/content/content.go")
# The map moved out of main.tsx when the panel became one screen per file (a5d5606); this
# gate kept reading the old path and failed with "TRANSITIONS not found" from then on — a
# red gate nobody noticed, because it was red for the wrong reason.
TS = Path("web/admin/src/screens/articleStatus.ts")

# action name in the panel → the status it moves to
ACTION_TARGET = {
    "submit": "IN_REVIEW",
    "approve": "APPROVED",
    "reject": "DRAFT",
    "schedule": "SCHEDULED",
    "publish": "PUBLISHED",
    "unpublish": "UNPUBLISHED",
    "archive": "ARCHIVED",
}

# transitions the backend allows but the panel has no button for. Each one is a deliberate gap,
# named here so it is a decision rather than an oversight.
KNOWN_UI_GAPS = {
    ("SCHEDULED", "APPROVED"): "no unschedule endpoint is exposed; the panel cannot offer it",
}


def go_transitions():
    src = GO.read_text(encoding="utf-8")
    m = re.search(r"var allowedTransitions = map\[string\]\[\]string\{(.*?)\n\}", src, re.S)
    if not m:
        raise SystemExit("allowedTransitions not found in content.go")
    out = {}
    for line in m.group(1).splitlines():
        line = line.strip()
        if not line or line.startswith("//"):
            continue
        mm = re.match(r"(\w+):\s*\{([^}]*)\}", line)
        if not mm:
            continue
        const_name, rest = mm.group(1), mm.group(2)
        # StatusDraft → DRAFT
        status = re.sub(r"^Status", "", const_name).upper()
        status = {"INREVIEW": "IN_REVIEW", "UNPUBLISHED": "UNPUBLISHED"}.get(status, status)
        targets = []
        for t in re.findall(r"\w+", rest):
            name = re.sub(r"^Status", "", t).upper()
            targets.append({"INREVIEW": "IN_REVIEW"}.get(name, name))
        out[status] = targets
    return out


def ts_transitions():
    src = TS.read_text(encoding="utf-8")
    m = re.search(r"const TRANSITIONS: Record<string, ArticleAction\[\]> = \{(.*?)\n\}", src, re.S)
    if not m:
        raise SystemExit("TRANSITIONS not found in main.tsx")
    out = {}
    for line in m.group(1).splitlines():
        line = line.strip()
        if not line or line.startswith("//"):
            continue
        mm = re.match(r"(\w+):\s*\[([^\]]*)\]", line)
        if not mm:
            continue
        status, rest = mm.group(1), mm.group(2)
        actions = re.findall(r"'([a-z]+)'", rest)
        out[status] = actions
    return out


def main():
    go = go_transitions()
    ts = ts_transitions()
    problems = []

    for status, targets in go.items():
        if status not in ts:
            problems.append(f"{status}: the backend has this status, the panel does not")
            continue
        offered = {ACTION_TARGET[a] for a in ts[status] if a in ACTION_TARGET}
        for target in targets:
            if target not in offered:
                if (status, target) in KNOWN_UI_GAPS:
                    continue
                problems.append(f"{status} → {target}: allowed by the backend, no button in the panel")
        for target in offered:
            if target not in targets:
                problems.append(f"{status} → {target}: the panel offers it, the backend rejects it")

    for status in ts:
        if status not in go:
            problems.append(f"{status}: the panel has this status, the backend does not")

    print(f"statuses: backend {len(go)}, panel {len(ts)}")
    for status in sorted(go):
        print(f"  {status:<12} backend → {', '.join(go[status]) or '(terminal)'}")

    if problems:
        print()
        for p in problems:
            print(f"DRIFT {p}")
        print(f"\nARTICLE STATUS GATE: {len(problems)} divergence(s)")
        return 1

    print("\nARTICLE STATUS GATE: clean — the panel offers exactly the transitions the backend allows")
    return 0


if __name__ == "__main__":
    sys.exit(main())
