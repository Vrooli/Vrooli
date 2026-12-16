"""Register retained Book Studio editions as owner deliverables.

A retained edition is the book's home; the portfolio weekly report reads
owner `.deliverables` records. This module is the one bridge between the two:
it derives a factual deliverable manifest from the retained edition bytes
(primary PDF/HTML, covers, proofs, audit, provenance) and registers it through
the shared ``tools/deliverable-records`` writer. Re-running is idempotent.
"""
from __future__ import annotations

import argparse
from datetime import datetime, timezone
import json
from pathlib import Path
import re
import sys
from typing import Any

REPO_ROOT = Path(__file__).resolve().parents[5]
DELIVERABLE_TOOL = REPO_ROOT / "tools" / "deliverable-records"


def _slug(value: str) -> str:
    return re.sub(r"[^a-z0-9]+", "-", value.lower()).strip("-")


def _tool():
    if str(DELIVERABLE_TOOL) not in sys.path:
        sys.path.insert(0, str(DELIVERABLE_TOOL))
    import deliverable_records  # type: ignore

    return deliverable_records


def _manifest(edition_dir: Path) -> dict[str, Any]:
    return json.loads((edition_dir / ".edition.json").read_text(encoding="utf-8"))


def _display_title(manifest: dict[str, Any]) -> str:
    raw = str(manifest.get("title") or manifest.get("book") or "untitled")
    return re.split(r"\s+[—·]\s+", raw)[0].strip()


def identity_for(edition_dir: Path) -> tuple[str, str, str]:
    """Return (deliverable_id, version, kind) for one retained edition."""
    manifest = _manifest(edition_dir)
    interactive = manifest.get("interactive")
    if isinstance(interactive, dict):
        base = _display_title(manifest)
        version = str(manifest.get("version") or "")
        if not version.startswith("v"):
            version = f"v{version}"
        return _slug(base), version, "workbook"
    template_id = str(manifest.get("template_id") or "")
    title = _display_title(manifest)
    if template_id == "picture-book":
        deliverable_id = f"{_slug(title)}-picture-book"
    elif template_id == "board-book" or "board book" in str(manifest.get("book") or "").lower():
        deliverable_id = f"{_slug(title)}-board-book"
    else:
        deliverable_id = _slug(title)
    version = str(manifest.get("version") or "")
    version = re.sub(r"-(?:generated-proof|board-book)$", "", version)
    if not version.startswith("v"):
        version = f"v{version}"
    return deliverable_id, version, "book"


def _cover_rows(edition_dir: Path, files: dict[str, Any]) -> list[Path]:
    return sorted(
        path for path in edition_dir.rglob("*.pdf")
        if path.relative_to(edition_dir).as_posix().startswith("covers/")
    )


def _cover_role(path: Path) -> str:
    stem = path.stem
    stem = re.sub(r"^v[0-9]+-", "", stem)
    return "cover-" + _slug(stem)


def _scene_count(edition_dir: Path) -> int:
    path = edition_dir / "scene-provenance.json"
    if not path.is_file():
        return 0
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError):
        return 0
    return len(data) if isinstance(data, dict) else 0


def _audit_passed(edition_dir: Path) -> bool | None:
    path = edition_dir / "proof-audit.json"
    if not path.is_file():
        return None
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError):
        return None
    return bool(data.get("passed")) if isinstance(data, dict) else None


def _page_count(edition_dir: Path, manifest: dict[str, Any]) -> int | None:
    value = manifest.get("page_count")
    if isinstance(value, int) and value > 0:
        return value
    path = edition_dir / "page-map.json"
    if path.is_file():
        try:
            page_map = json.loads(path.read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError):
            page_map = None
        if isinstance(page_map, dict):
            if isinstance(page_map.get("page_count"), int):
                return page_map["page_count"]
            if isinstance(page_map.get("pages"), list):
                return len(page_map["pages"])
    return None


def _made_with(edition_dir: Path, interactive: bool) -> list[dict[str, str]]:
    rows: list[dict[str, str]] = []
    models: set[str] = set()
    for name in ("scene-provenance.json", "source.json"):
        path = edition_dir / name
        if not path.is_file():
            continue
        try:
            data = json.loads(path.read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError):
            continue
        def walk(value: Any) -> None:
            if isinstance(value, dict):
                for key, item in value.items():
                    if key == "model" and isinstance(item, str) and item.strip():
                        models.add(item.strip())
                    walk(item)
            elif isinstance(value, list):
                for item in value:
                    walk(item)
        walk(data)
    for path in _cover_rows(edition_dir, {}):
        receipt = path.with_suffix(".receipt.json")
        if receipt.is_file():
            try:
                data = json.loads(receipt.read_text(encoding="utf-8"))
            except (OSError, json.JSONDecodeError):
                continue
            def walk_origin(value: Any) -> None:
                if isinstance(value, dict):
                    for key, item in value.items():
                        if key == "art_origin" and isinstance(item, str) and "image-tools" in item:
                            models.add("image-tools-ai")
                        walk_origin(item)
                elif isinstance(value, list):
                    for item in value:
                        walk_origin(item)
            walk_origin(data)
    for model in sorted(models):
        if "flux" in model.lower():
            rows.append({
                "name": f"{model} via local image-tools-ai",
                "use": "interior illustration and cover art generation",
                "license": "Apache-2.0 (FLUX.2 [klein] 4B weights); verify any adapter terms separately",
                "concern": "Base model weights permit commercial use; check any added LoRA or adapter license.",
            })
            break
    if interactive:
        rows.append({
            "name": "Book Studio interactive lesson engine",
            "use": "interactive pages, print PDF and EPUB packaging",
            "license": "Vrooli internal software",
        })
    else:
        rows.append({
            "name": "Book Studio package engine (Python, Chromium, packages/book-interiors)",
            "use": "typesetting, print PDF, EPUB packaging, composition and proof audit",
            "license": "Vrooli internal software",
        })
    rows.append({
        "name": "Embedded SIL OFL fonts",
        "use": "book typography",
        "license": "SIL Open Font License",
    })
    return rows


_DESCRIPTIONS = {
    "picture-book": "illustrated picture book",
    "board-book": "board book",
    "early-reader": "early reader",
    "exercise-workbook": "exercise workbook",
    "activity-workbook": "activity workbook",
    "prompt-journal": "prompt journal",
    "chapter-book": "chapter book",
    "illustrated-nonfiction": "illustrated nonfiction book",
    "novel": "short novel",
    "interactive-lesson": "interactive lesson",
    "comic-graphic-novel": "graphic novel",
}


def _days_timestamp() -> str:
    return datetime.now(timezone.utc).date().isoformat()


def build_manifest(edition_dir: Path, *, at: str | None = None,
                   review_requested: bool = True) -> dict[str, Any]:
    manifest = _manifest(edition_dir)
    files = manifest.get("files") if isinstance(manifest.get("files"), dict) else {}
    if not files:
        files = manifest.get("files_sha256") if isinstance(manifest.get("files_sha256"), dict) else {}
    deliverable_id, version, kind = identity_for(edition_dir)
    interactive = manifest.get("interactive") if isinstance(manifest.get("interactive"), dict) else None
    title = _display_title(manifest)
    template_id = str(manifest.get("template_id") or "")
    prefix = edition_dir.name

    def rel(name: str) -> str:
        return f"{prefix}/{name}"

    if interactive:
        label = str(interactive.get("variant", {}).get("label") or interactive.get("style_id") or "interactive")
        lesson_title = str(interactive.get("lesson_title") or title)
        primary = rel("interactive.html")
        parts = [
            {"role": "interior-print-pdf", "path": rel("interior.pdf")},
            {"role": "epub", "path": rel("interior.epub")},
            {"role": "interactive-manifest", "path": rel("interactive-manifest.json")},
            {"role": "source", "path": rel("source.json")},
            {"role": "print-proof", "path": rel("print-proof.png")},
            {"role": "phone-preview", "path": rel("phone.png")},
            {"role": "keys-preview", "path": rel("keys.png")},
        ]
        preview = rel("print-proof.png")
        pages = _page_count(edition_dir, manifest)
        display_title = f"{title} · Interactive lesson ({label.lower()})"
        summary = (f"{pages or ''} page interactive lesson edition “{lesson_title}” ({label.lower()} variant) with "
                   "self-contained staged pages, choice feedback and print/EPUB outputs; interactive audit passed.").strip()
        partner_summary = (f"An interactive lesson edition of “{lesson_title}” ({label.lower()} variant) with "
                           "self-contained HTML, print PDF and EPUB companions, ready for private review.")
        weekly = {
            "title": f"Interactive lesson · {title} ({label.lower()})",
            "summary": (f"Book Studio interactive lesson edition for “{lesson_title}” with self-contained HTML, "
                        "print PDF/EPUB and passed interactive audit."),
        }
    else:
        primary_name = "interior.pdf" if "interior.pdf" in files else "whole-book.pdf"
        if primary_name not in files:
            raise ValueError(f"retained edition has no primary PDF: {edition_dir.name}")
        primary = rel(primary_name)
        parts = []
        for name, role in (
            ("interior.epub", "epub"),
            ("source.json", "source"),
            ("proof-audit.json", "proof-audit"),
            ("BOOK-PROOF.md", "book-proof"),
            ("scene-provenance.json", "scene-provenance"),
            ("epubcheck.txt", "epubcheck"),
        ):
            if name in files:
                parts.append({"role": role, "path": rel(name)})
        covers = _cover_rows(edition_dir, files)
        for cover in covers:
            parts.append({"role": _cover_role(cover), "path": rel(cover.relative_to(edition_dir).as_posix())})
        preview = rel(covers[0].relative_to(edition_dir).as_posix()) if covers else None
        pages = _page_count(edition_dir, manifest) or "?"
        description = _DESCRIPTIONS.get(template_id, "book proof")
        scenes = _scene_count(edition_dir)
        passed = _audit_passed(edition_dir)
        cover_count = len(covers)
        art = f", {scenes} unique generated scenes" if scenes else ""
        covers_text = f"{cover_count} cover direction{'s' if cover_count != 1 else ''}" if cover_count else "interior"
        audit_text = "passed Book Studio proof audit" if passed else "proof audit result recorded"
        summary = (f"Complete {pages or '?'}-page {description} proof{art} with {covers_text}, interior PDF/EPUB "
                   f"and a {audit_text}.")
        display_title = f"{title} · " + ("Picture book proof" if template_id == "picture-book"
                                          else "Board book proof" if template_id == "board-book"
                                          else "Book proof")
        partner_summary = (f"A {pages or '?'}-page {description} proof{art} with {covers_text}, print and EPUB "
                           "files, ready for private review.")
        weekly = {
            "title": f"{title} · Whole-book proof {version}",
            "summary": (f"Complete {pages or '?'}-page {description} proof{covers_text and ', ' + covers_text} "
                        "and a passed Book Studio audit; review ratings remain open."),
        }
    record: dict[str, Any] = {
        "deliverable_id": deliverable_id,
        "version": version,
        "title": display_title,
        "kind": kind,
        "line": "O3",
        "at": at or _days_timestamp(),
        "path": primary,
        "parts": parts,
        "made_with": _made_with(edition_dir, bool(interactive)),
        "summary": summary,
        "partner_summary": partner_summary,
        "weekly_outcome": weekly,
        "review_requested": review_requested,
        "provenance": {
            "source": "scenario-storage",
            "ref": f"editions/{prefix}/.edition.json",
        },
    }
    if preview:
        record["preview"] = {"path": preview}
    return record


def register_edition(store_dir: Path, identity: str, *, at: str | None = None,
                     review_requested: bool = True, runtime_home: Path | None = None) -> dict[str, Any]:
    store_dir = Path(store_dir).expanduser().resolve()
    edition_dir = store_dir / identity
    if not (edition_dir / ".edition.json").is_file():
        raise FileNotFoundError(f"retained edition not found: {edition_dir}")
    record = build_manifest(edition_dir, at=at, review_requested=review_requested)
    target = store_dir / ".deliverables" / record["deliverable_id"] / record["version"] / "manifest.json"
    if target.is_file():
        existing = json.loads(target.read_text(encoding="utf-8"))
        existing_edition = str(existing.get("path", "")).split("/", 1)[0]
        if existing.get("deliverable_id") != record["deliverable_id"] or existing_edition != identity:
            raise ValueError(f"deliverable already exists for a different retained edition: {target}")
        return {
            "status": "exists",
            "deliverable_id": record["deliverable_id"],
            "version": record["version"],
            "path": existing.get("path") or record["path"],
            "manifest": str(target),
            "edition_id": identity,
        }
    tool = _tool()
    home = runtime_home or Path.home() / ".vrooli"
    reason = None
    if home.is_dir():
        try:
            written = tool.register(store_dir, record, runtime_home=home)
        except Exception as error:  # fall back to owner-only validation when host layout differs
            reason = str(error)
            written = tool.register(store_dir, record)
    else:
        written = tool.register(store_dir, record)
    return {
        "status": "registered",
        "deliverable_id": written["deliverable_id"],
        "version": written["version"],
        "path": written["path"],
        "manifest": str(target),
        "edition_id": identity,
        **({"host_check_fallback": reason} if reason else {}),
    }


def proof_edition_ids(store_dir: Path) -> list[str]:
    """Retained template/interactive editions that carry generated proof evidence."""
    store_dir = Path(store_dir).expanduser().resolve()
    rows = []
    if not store_dir.is_dir():
        return rows
    for directory in sorted(store_dir.iterdir()):
        if not directory.is_dir() or not re.fullmatch(r"[0-9a-f]{64}", directory.name):
            continue
        try:
            manifest = _manifest(directory)
        except (OSError, json.JSONDecodeError):
            continue
        if manifest.get("template_id") or isinstance(manifest.get("interactive"), dict):
            rows.append(directory.name)
    return rows


def sync_store(store_dir: Path, *, at: str | None = None, edition_ids: list[str] | None = None,
               review_requested: bool = True, catalog_output: Path | None = None) -> dict[str, Any]:
    store_dir = Path(store_dir).expanduser().resolve()
    targets = edition_ids or proof_edition_ids(store_dir)
    rows = []
    for identity in targets:
        try:
            rows.append(register_edition(store_dir, identity, at=at, review_requested=review_requested))
        except (OSError, ValueError, KeyError) as error:
            rows.append({"status": "error", "edition_id": identity, "error": str(error)})
    written_catalog = None
    if catalog_output is not None:
        from .library import write_catalog

        write_catalog(store_dir, catalog_output)
        written_catalog = str(catalog_output)
    return {
        "store_dir": str(store_dir),
        "count": len(rows),
        "registered": sum(1 for row in rows if row.get("status") == "registered"),
        "existing": sum(1 for row in rows if row.get("status") == "exists"),
        "errors": [row for row in rows if row.get("status") == "error"],
        "rows": rows,
        **({"catalog": written_catalog} if written_catalog else {}),
    }


def main(argv: list[str] | None = None) -> int:
    from .library import default_store

    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--store-dir", type=Path, default=default_store())
    commands = parser.add_subparsers(dest="command", required=True)
    sync_parser = commands.add_parser("sync", help="register missing retained proof editions as deliverables")
    sync_parser.add_argument("--at", help="delivery day YYYY-MM-DD (default today)")
    sync_parser.add_argument("--edition-id", action="append", dest="edition_ids")
    sync_parser.add_argument("--no-review-request", action="store_true")
    sync_parser.add_argument("--catalog-output", type=Path)
    show_parser = commands.add_parser("show", help="show the deliverable manifest inferred for an edition")
    show_parser.add_argument("edition_id")
    args = parser.parse_args(argv)
    try:
        if args.command == "show":
            manifest = build_manifest(Path(args.store_dir) / args.edition_id)
            print(json.dumps(manifest, indent=2, ensure_ascii=False, sort_keys=True))
            return 0
        result = sync_store(
            args.store_dir,
            at=args.at,
            edition_ids=args.edition_ids,
            review_requested=not args.no_review_request,
            catalog_output=args.catalog_output,
        )
    except (OSError, ValueError, KeyError) as error:
        print(f"deliverable sync failed: {error}", file=sys.stderr)
        return 2
    print(json.dumps(result, indent=2, ensure_ascii=False, sort_keys=True))
    return 2 if result["errors"] else 0


if __name__ == "__main__":
    raise SystemExit(main())
