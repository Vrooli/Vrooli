#!/usr/bin/env python3
"""Reference prose critic: read one draft and cite the defects it finds.

A critic is a *brief* separate from the maker. This one is deterministic so it can
be calibrated reproducibly; a model-backed brief would cite the same vocabulary.
It reads a draft file and prints one JSON object:

    {"score": 0..10, "defects": ["<label>", ...]}

The labels are the shared prose defect vocabulary (`fixtures/prose.json`). The
score is a convenience for a reader; calibration counts only the defects.

Usage:
  python3 tools/assessment/critics/prose_reader_v1.py <draft-file>
"""
from __future__ import annotations

import json
from pathlib import Path
import re
import sys

TOKEN = re.compile(r"\{\{[^{}]{1,80}\}\}|__[A-Z][A-Z0-9_]{2,}__|\bTODO\b|\bFIXME\b|\bPLACEHOLDER\b", re.IGNORECASE)
WORDS = re.compile(r"[A-Za-z][A-Za-z'-]*")
GENERIC_OPENERS = (
    "i am writing to you today",
    "i hope this email finds you",
    "i wanted to reach out",
    "just following up",
    "my name is",
    "i am reaching out",
)
MIN_WORDS = 25


def first_sentence(text: str) -> str:
    for mark in (".", "!", "?"):
        head, _, tail = text.partition(mark)
        if tail:
            return head.strip().lower()
    return text.strip().lower()


def review(text: str) -> dict:
    defects = []
    if TOKEN.search(text):
        defects.append("unresolved_token")
    if len(WORDS.findall(text)) < MIN_WORDS:
        defects.append("too_short")
    lines = [line.strip() for line in text.splitlines() if line.strip()]
    if lines and max(lines.count(line) for line in set(lines)) > 2:
        defects.append("repeated_line")
    if first_sentence(text).startswith(GENERIC_OPENERS):
        defects.append("weak_hook")
    if "?" not in text:
        defects.append("no_ask")
    score = max(0, 10 - 2 * len(defects))
    return {"score": score, "defects": defects}


def main(argv: list[str] | None = None) -> int:
    args = argv if argv is not None else sys.argv[1:]
    if len(args) != 1:
        print("usage: prose_reader_v1.py <draft-file>", file=sys.stderr)
        return 2
    text = Path(args[0]).read_text(encoding="utf-8")
    print(json.dumps(review(text)))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
