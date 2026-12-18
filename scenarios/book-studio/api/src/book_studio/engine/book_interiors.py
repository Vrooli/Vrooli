"""Read the repository-owned book-type templates and critic checks.

The package at ``packages/book-interiors`` is the single source for book-type
page systems, parameters and critic checks. Runtime code never reads the
research library; missing or stale catalog data fails closed with a named
error so every consumer knows to run the package generator.
"""
from __future__ import annotations

import json
import os
from pathlib import Path
from typing import Any

ENGINE = Path(__file__).resolve().parent
REPO_ROOT = ENGINE.parents[5]


class BookInteriorsUnavailable(ValueError):
    """Named fail-closed error for an unavailable or invalid package."""


def package_root() -> Path:
    configured = os.environ.get("BOOK_INTERIORS_DIR")
    root = Path(configured).expanduser() if configured else REPO_ROOT / "packages" / "book-interiors"
    if not (root / "catalog" / "templates.json").is_file() or not (root / "catalog" / "checks.json").is_file():
        raise BookInteriorsUnavailable(
            "book_interiors_catalog_unavailable: run `node packages/book-interiors/bin/rules.mjs generate`"
        )
    return root


def _read(relative: str) -> dict[str, Any]:
    path = package_root() / relative
    try:
        value = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as error:
        raise BookInteriorsUnavailable(f"book_interiors_catalog_invalid: {relative}: {error}") from error
    if not isinstance(value, dict) or value.get("schema_version") != 1:
        raise BookInteriorsUnavailable(f"book_interiors_catalog_invalid: {relative} schema unsupported")
    return value


def templates_catalog() -> dict[str, Any]:
    return _read("catalog/templates.json")


def checks_catalog() -> dict[str, Any]:
    return _read("catalog/checks.json")


def template_ids() -> list[str]:
    return [row["type"] for row in templates_catalog().get("templates", [])]


def template(template_id: str) -> dict[str, Any]:
    """Load the full template JSON after confirming it is in the catalog."""
    catalog = templates_catalog()
    row = next((item for item in catalog.get("templates", []) if item.get("type") == template_id), None)
    if row is None:
        raise ValueError(f"book_type_template_unknown: {template_id}")
    path = package_root() / "templates" / f"{template_id}.json"
    try:
        value = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as error:
        raise BookInteriorsUnavailable(f"book_type_template_unavailable: {template_id}: {error}") from error
    if value.get("schema") != "book-interiors/template/v1" or value.get("type") != template_id:
        raise BookInteriorsUnavailable(f"book_type_template_invalid: {template_id}")
    return value


def checks(*, applies: str | None = None, severity: str | None = None, automatic: bool = False) -> list[dict[str, Any]]:
    rows = checks_catalog().get("checks", [])
    if not isinstance(rows, list):
        raise BookInteriorsUnavailable("book_interiors_checks_invalid: checks must be an array")
    selected = rows
    if applies:
        selected = [row for row in selected if applies in row.get("applies", [])]
    if severity:
        selected = [row for row in selected if row.get("severity") == severity]
    if automatic:
        selected = [row for row in selected if row.get("measure_class") == "automatic"]
    return selected


def check(slug: str) -> dict[str, Any]:
    for row in checks_catalog().get("checks", []):
        if row.get("slug") == slug or row.get("id") == slug or row.get("id") == f"12-critic-checks#{slug}":
            return row
    raise ValueError(f"book_interiors_check_unknown: {slug}")


_TEMPLATE_PRESETS = {
    "picture-book": "picture-book",
    "early-reader": "early-reader",
    "board-book": "board-book",
    "chapter-book": "book-chapter",
    "novel": "book-novel",
    "activity-workbook": "activity-workbook",
    "exercise-workbook": "exercise-workbook",
    "interactive-lesson": "workbook",
    "prompt-journal": "prompt-journal",
    "illustrated-nonfiction": "illustrated-nonfiction",
    "comic-graphic-novel": "comic-graphic-novel",
    "manga": "manga",
    "webtoon": "webtoon",
}


def reading_level_for(template_id: str) -> str:
    """Return the renderer reading-level preset for a book type, including new types."""
    if template_id not in template_ids():
        raise ValueError(f"book_type_template_unknown: {template_id}")
    return _TEMPLATE_PRESETS.get(template_id, "middle-grade")
