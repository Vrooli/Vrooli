"""Project-wide publishing defaults for Book Studio.

Editable config: ``scenarios/book-studio/config/project.json``. Covers, title
pages, colophons, interactive editions and EPUB metadata use these defaults
unless a per-book source or cover spec explicitly overrides a field.
"""
from __future__ import annotations

import json
from pathlib import Path
from typing import Any

REPO_ROOT = Path(__file__).resolve().parents[6]
PROJECT_CONFIG = REPO_ROOT / "scenarios" / "book-studio" / "config" / "project.json"
FALLBACK = {
    "author": "Matt Halloran",
    "publisher": "Matt Halloran",
    "imprint": "",
    "language": "en",
    "copyright_year": 2026,
    "cover_byline_style": "by",
}


def project_defaults() -> dict[str, Any]:
    values = dict(FALLBACK)
    try:
        document = json.loads(PROJECT_CONFIG.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError):
        document = {}
    if isinstance(document, dict):
        for key, value in document.items():
            if key != "note" and value is not None:
                values[key] = value
    return values


def project_author(override: Any = None) -> str:
    value = str(override or "").strip()
    return value or str(project_defaults().get("author") or FALLBACK["author"])
