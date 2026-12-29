#!/usr/bin/env python3
"""Reference book critic: read a manuscript (a text file, or a PDF proof through `pdftotext`) and cite the defects it finds.

A critic is a *brief* separate from the maker. This one is deterministic so it can be calibrated reproducibly; a
model-backed brief would cite the same vocabulary. It reads one file and prints:

    {"score": 0..10, "defects": ["<label>", ...]}

Labels are the shared book defect vocabulary (`fixtures/book.json`). The score is a convenience; calibration counts only
the defects.

Usage:
  python3 tools/assessment/critics/book_reader_v1.py <manuscript-file-or-proof.pdf>
"""
from __future__ import annotations

import json
from pathlib import Path
import re
import shutil
import subprocess
import sys

TOKEN = re.compile(r"\{\{[^{}]{1,80}\}\}|__[A-Z][A-Z0-9_]{2,}__|\bTODO\b|\bFIXME\b|\bPLACEHOLDER\b", re.IGNORECASE)
LOREM = re.compile(r"lorem ipsum", re.IGNORECASE)
WORDS = re.compile(r"[A-Za-z][A-Za-z'-]*")
# A floor that catches a truncated or near-empty proof, not a length judgment: a board book is short by design.
MIN_WORDS = 20


def text_of(path: Path) -> str:
    """A text file as-is; a PDF through `pdftotext` when it is on this host."""
    if path.suffix.lower() != ".pdf":
        return path.read_text(encoding="utf-8", errors="replace")
    binary = shutil.which("pdftotext")
    if binary is None:
        return ""
    completed = subprocess.run([binary, "-q", str(path), "-"], capture_output=True, text=True, timeout=120)
    return completed.stdout if completed.returncode == 0 else ""


def review(text: str) -> dict:
    defects = []
    if TOKEN.search(text):
        defects.append("unresolved_token")
    if LOREM.search(text):
        defects.append("lorem_ipsum")
    if len(WORDS.findall(text)) < MIN_WORDS:
        defects.append("too_short")
    blocks = [block.strip() for block in re.split(r"\n\s*\n", text) if block.strip()]
    if blocks and max(blocks.count(block) for block in set(blocks)) > 2:
        defects.append("repeated_passage")
    return {"score": max(0, 10 - 2 * len(defects)), "defects": defects}


def main(argv: list[str] | None = None) -> int:
    args = argv if argv is not None else sys.argv[1:]
    if len(args) != 1:
        print("usage: book_reader_v1.py <manuscript-file-or-proof.pdf>", file=sys.stderr)
        return 2
    print(json.dumps(review(text_of(Path(args[0])))))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
