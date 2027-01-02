"""Verified retained book covers and optional Web Studio Folio studies."""
import hashlib
import json
from pathlib import Path
from typing import Any

from .editions import FileEditionRepository

DIST = Path(__file__).resolve().parents[4] / "web-studio/ui/dist"


def book_references(styles: list[str], rows: list[dict[str, Any]], snapshots: list[dict[str, Any]],
                    store: Path) -> list[dict[str, Any]]:
    """Find one readable, manifest-checked wrap per verified style, ranked by edition evidence."""
    eligible = {row["id"]: row["reference_editions"] for row in rows
                if row["trust_state"] == "verified" and row["id"] in styles and row.get("reference_editions")}
    if not eligible:
        return []
    repository = FileEditionRepository(store)
    index = {item["edition_id"]: item for item in snapshots}
    results = []
    for style, editions in eligible.items():
        for edition_id in editions:
            covers = index.get(edition_id, {}).get("recipe", {}).get("styles", {}).get("covers", [])
            cover = next((c for c in covers if c.get("style_id") == style and c.get("name")), None)
            if not cover:
                continue
            name = f"covers/{cover['name']}.pdf"
            try:
                with repository.open_artifact(edition_id, name) as stream:
                    if stream.read(5) != b"%PDF-":
                        continue
                    revision = repository.get(edition_id).files[name]
                    if revision != cover.get("pdf_sha256"):
                        continue
            except (OSError, ValueError, TypeError, KeyError, RuntimeError):
                continue
            results.append({"style": style, "edition_id": edition_id, "path": str(repository.root / edition_id / name),
                            "pdf_sha256": revision})
            break
    return results


def web_references(styles: list[str], mapping: dict[str, str], resolved: set[str],
                   dist: Path | None = None) -> list[dict[str, Any]]:
    dist = dist or DIST
    candidates = {style: mapping[style] for style in styles if style in mapping and style not in resolved}
    if not candidates:
        return []
    try:
        rows = json.loads((dist / "library/catalog.json").read_text())
    except (OSError, ValueError):
        return []
    if not isinstance(rows, list):
        return []
    results = []
    for row in rows:
        if not isinstance(row, dict) or row.get("type") != "Styles" or row.get("id") not in candidates.values():
            continue
        if not row.get("revision") or not isinstance(row.get("specimens"), list):
            continue
        for specimen in row["specimens"]:
            if not isinstance(specimen, dict) or not isinstance(specimen.get("path"), str):
                continue
            path = dist / specimen["path"]
            try:
                if path.resolve().parent != (dist / "library/specimens").resolve():
                    continue
                if hashlib.sha256(path.read_bytes()).hexdigest() != specimen.get("revision"):
                    continue
            except (OSError, ValueError, RuntimeError):
                continue
            results.append({"style": row["id"], "revision": row["revision"], "path": str(path),
                            "specimen_revision": specimen["revision"],
                            "alternatives_for": [s for s, target in candidates.items() if target == row["id"]]})
            break
    return results
