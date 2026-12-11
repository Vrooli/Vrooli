#!/usr/bin/env python3
"""Deterministic command grader for commit-type classification.

The harness passes the expected label as argv[1] and the candidate output on
stdin. The grader accepts a short, single-label answer. It fails a long answer,
an answer with no known label, or an answer that names more than one label;
those are the failure modes that make a classifier unusable downstream.
"""

from __future__ import annotations

import json
import re
import sys

LABELS = ("add", "fix", "update", "refactor", "remove")
LABEL_RE = re.compile(r"\b(" + "|".join(LABELS) + r")\b", re.IGNORECASE)
MAX_CHARS = 60


def verdict(ok: bool, reason: str, labels: list[str]) -> int:
    print(json.dumps({"ok": ok, "reason": reason, "labels": labels}), file=sys.stderr)
    return 0 if ok else 1


def main(argv: list[str]) -> int:
    if len(argv) != 1:
        return verdict(False, "grader expects exactly the expected label", [])
    expected = argv[0].strip().lower()
    if expected not in LABELS:
        return verdict(False, f"unknown expected label {expected!r}", [])
    output = sys.stdin.read().strip()
    if not output:
        return verdict(False, "empty output", [])
    if len(output) > MAX_CHARS:
        return verdict(False, f"output is {len(output)} characters; keep it to one label", [])
    labels = [match.group(1).lower() for match in LABEL_RE.finditer(output)]
    distinct = sorted(set(labels))
    if not distinct:
        return verdict(False, "output names no known label", [])
    if len(distinct) > 1:
        return verdict(False, f"output names multiple labels: {distinct}", distinct)
    if distinct[0] != expected:
        return verdict(False, f"predicted {distinct[0]!r}, expected {expected!r}", distinct)
    return verdict(True, "single matching label", distinct)


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
