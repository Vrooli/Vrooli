#!/usr/bin/env python3
"""Reference web critic: read one page and cite the defects it finds.

A critic is a *brief* separate from the maker. This one is deterministic so it can
be calibrated reproducibly; a model-backed brief would judge story and craft and
cite the same structural labels. It reads one HTML page and prints one JSON object:

    {"score": 0..10, "defects": ["<label>", ...]}

The labels are the shared web defect vocabulary (`fixtures/web.json`). The score is
a convenience for a reader; calibration counts only the defects. It abstains (no
defects) when the file is not decodable text, so a binary artifact is never graded.

Usage:
  python3 tools/assessment/critics/web_reviewer_v1.py <page.html>
"""
from __future__ import annotations

import json
from pathlib import Path
import re
import sys

TOKEN = re.compile(r"\{\{[^{}]{1,80}\}\}|__[A-Z][A-Z0-9_]{2,}__|\bTODO\b|\bFIXME\b|\bPLACEHOLDER\b", re.IGNORECASE)
LOREM = re.compile(r"\blorem ipsum\b", re.IGNORECASE)
PLACEHOLDER = re.compile(
    r"\b(?:john|jane)\s+doe\b|\bacme\b|example\.com|\bfoo ?bar\b|\btext goes here\b|\bsample only\b|\bdummy text\b",
    re.IGNORECASE,
)
GENERIC_CTA = re.compile(r"\b(?:get started|learn more|sign ?up|book a demo|try it now)\b", re.IGNORECASE)
# A pure black/white used as a colour, with no tinted neutral (the design-floors tell).
PURE = re.compile(r"(?:^|[;{\s])(?:color|background|background-color|fill|stroke)\s*[=:]\s*#(?:0{3}(?:000)?|f{3}(?:fff)?)\b",
                  re.IGNORECASE)
FLUID = re.compile(r"container-type|@container|\bclamp\(", re.IGNORECASE)
MEDIA = re.compile(r"@media[^{]*?\((?:max|min)-width\s*:\s*\d+(?:\.\d+)?px", re.IGNORECASE)
WORDS = re.compile(r"[A-Za-z][A-Za-z'-]*")
MIN_WORDS = 20
MAX_GENERIC_CTAS = 6


def review(text: str) -> dict:
    defects = []
    if TOKEN.search(text):
        defects.append("unresolved_token")
    if LOREM.search(text):
        defects.append("lorem_ipsum")
    if PLACEHOLDER.search(text):
        defects.append("placeholder_copy")
    if not MEDIA.search(text) and not FLUID.search(text):
        defects.append("no_breakpoints")
    if len(GENERIC_CTA.findall(text)) > MAX_GENERIC_CTAS:
        defects.append("generic_ctas")
    if PURE.search(text):
        defects.append("pure_black")
    if len(WORDS.findall(text)) < MIN_WORDS:
        defects.append("too_short")
    return {"score": max(0, 10 - 2 * len(defects)), "defects": defects}


def main(argv: list[str] | None = None) -> int:
    args = argv if argv is not None else sys.argv[1:]
    if len(args) != 1:
        print("usage: web_reviewer_v1.py <page.html>", file=sys.stderr)
        return 2
    try:
        text = Path(args[0]).read_text(encoding="utf-8")
    except (OSError, UnicodeDecodeError):
        print("abstain: not decodable text", file=sys.stderr)
        return 3
    lowered = text.lstrip().lower()
    if "<html" not in lowered and "<!doctype html" not in lowered and "<body" not in lowered:
        print("abstain: not an HTML page", file=sys.stderr)
        return 3
    print(json.dumps(review(text)))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
