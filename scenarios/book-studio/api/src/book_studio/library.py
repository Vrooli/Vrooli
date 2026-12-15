"""Durable, project-owned book library catalog and exact rating index.

The edition store is the book home. This module reads retained manifests,
indexes every exact edition and imported operator/critic verdict, and writes a
single catalog under the store so research folders are provenance rather than
the place books live.
"""
from __future__ import annotations

import argparse
import hashlib
import json
from pathlib import Path
import re
import shutil
import sys
from typing import Any

from .editions import FileEditionRepository, digest


def default_store() -> Path:
    return Path.home() / ".vrooli" / "data" / "vrooli" / "book-studio" / "editions"


def _slug(value: str) -> str:
    return re.sub(r"[^a-z0-9]+", "-", value.lower()).strip("-")


def _display_title(raw: str) -> str:
    title = re.split(r"\s+[—·]\s+", raw)[0].strip()
    if re.fullmatch(r"[a-z0-9]+(?:-[a-z0-9]+)*", title):
        minor = {"a", "an", "and", "as", "at", "but", "by", "for", "from", "in", "of", "on", "or", "the", "to", "with"}
        words = title.split("-")
        return " ".join(word if index and word in minor else word.capitalize() for index, word in enumerate(words))
    return title


def _book_key(title: str) -> str:
    return _slug(title)


def _edition_row(directory: Path) -> dict[str, Any]:
    manifest = json.loads((directory / ".edition.json").read_text(encoding="utf-8"))
    schema = manifest.get("schema")
    files = manifest.get("files") if isinstance(manifest.get("files"), dict) else manifest.get("files_sha256", {})
    if not isinstance(files, dict):
        files = {}
    identity = directory.name
    if schema == "book-studio.version-manifest.v1":
        raw_title = str(manifest.get("book") or "untitled")
        version = manifest.get("version")
        kind = "editable"
        pages = None
        page_map_path = directory / "page-map.json"
        if page_map_path.is_file():
            try:
                page_map = json.loads(page_map_path.read_text(encoding="utf-8"))
                pages = len(page_map.get("pages", [])) if isinstance(page_map, dict) else None
            except (OSError, json.JSONDecodeError):
                pages = None
    elif schema in {"book-studio.fixed-layout-review-handoff.v1"}:
        raw_title = str(manifest.get("title") or "untitled")
        version = manifest.get("version")
        kind = "fixed-layout"
        page_values = []
        anchors = manifest.get("anchors", {})
        if isinstance(anchors, dict):
            for value in anchors.values():
                if isinstance(value, dict):
                    page_value = value.get("page")
                    if isinstance(page_value, dict):
                        page_value = page_value.get("pdf_page", page_value.get("page"))
                    if isinstance(page_value, int):
                        page_values.append(page_value)
        pages = max(page_values, default=None)
    elif schema in {"book-studio.fixed-layout-page-review-handoff.v1", "book-studio.fixed-layout-pdf-review-handoff.v1"}:
        raw_title = str(manifest.get("title") or "untitled")
        version = manifest.get("version")
        kind = "fixed-layout"
        page_rows = manifest.get("pages", [])
        pages = len(page_rows) if isinstance(page_rows, list) else None
    else:
        raw_title = str(manifest.get("title") or manifest.get("book") or directory.name[:12])
        version = manifest.get("version")
        kind = "other"
        pages = None
    total_bytes = sum((directory / name).stat().st_size for name in files if (directory / name).is_file())
    formats = sorted({
        "pdf" if name.endswith(".pdf") else "epub" if name.endswith(".epub") else "zip" if name.endswith(".zip") else Path(name).suffix.lstrip(".")
        for name in files
    })
    title = _display_title(raw_title)
    return {
        "edition_id": identity,
        "book_key": _book_key(title),
        "title": title,
        "label": raw_title,
        "version": version,
        "schema": schema,
        "kind": kind,
        "pages": pages,
        "files": sorted(files),
        "file_hashes": {name: value for name, value in files.items() if isinstance(value, str)},
        "formats": [item for item in formats if item],
        "file_count": len(files),
        "bytes": total_bytes,
        "store_path": str(directory),
    }


def collect_editions(store_dir: Path) -> list[dict[str, Any]]:
    repository = FileEditionRepository(store_dir)
    rows = []
    for edition in repository.list():
        directory = store_dir / edition.identity
        try:
            rows.append(_edition_row(directory))
        except (OSError, json.JSONDecodeError, KeyError, ValueError):
            continue
    return rows


def _walk_verdicts(root: Path) -> list[Path]:
    found = []
    if not root.is_dir():
        return found
    for path in root.rglob("*.json"):
        if "verdicts" in path.parts and path.is_file():
            found.append(path)
    return sorted(found)


def sync_reviews(store_dir: Path, topic_dir: Path) -> dict[str, Any]:
    """Copy exact rating verdicts into the project store with a hash manifest."""
    target = store_dir / "reviews"
    verdicts_dir = target / "verdicts"
    verdicts_dir.mkdir(parents=True, exist_ok=True)
    rows = []
    copied = 0
    for path in _walk_verdicts(topic_dir):
        try:
            record = json.loads(path.read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError):
            continue
        if not isinstance(record, dict) or ("score" not in record and "decision" not in record):
            continue
        data = path.read_bytes()
        sha = hashlib.sha256(data).hexdigest()
        name = path.name
        destination = verdicts_dir / name
        if not destination.exists():
            shutil.copyfile(path, destination)
            copied += 1
        if digest(destination) != sha:
            raise ValueError(f"imported verdict hash mismatch: {name}")
        rows.append({
            "file": name,
            "sha256": sha,
            "bytes": len(data),
            "store_path": str(destination),
            "source_path": str(path),
            "deliverable_id": record.get("deliverable_id"),
            "version": record.get("version"),
            "decision": record.get("decision"),
            "score": record.get("score"),
            "scale": record.get("scale", "operator-0-10"),
            "note": record.get("note"),
            "judge": record.get("judge"),
            "at": record.get("at"),
            "subject_sha256": record.get("sha256"),
            "manifest_sha256": record.get("manifest_sha256"),
        })
    manifest = {
        "schema_version": 1,
        "store": str(store_dir),
        "topic_source": str(topic_dir),
        "count": len(rows),
        "verdicts": rows,
    }
    (target / "manifest.json").write_text(json.dumps(manifest, indent=2, sort_keys=True) + "\n", encoding="utf-8")
    return {"copied": copied, "records": len(rows), "manifest": str(target / "manifest.json")}


def _load_reviews(store_dir: Path) -> list[dict[str, Any]]:
    path = store_dir / "reviews" / "manifest.json"
    if not path.is_file():
        return []
    document = json.loads(path.read_text(encoding="utf-8"))
    return document.get("verdicts", []) if isinstance(document, dict) else []


def _book_from_rating(row: dict[str, Any]) -> str:
    deliverable = str(row.get("deliverable_id") or "")
    mapping = {
        "a-season-we-can-hold-print-wrap": "A Season We Can Hold",
        "a-season-we-can-hold-cabin-cover": "A Season We Can Hold",
        "a-season-we-can-hold-interior": "A Season We Can Hold",
        "birding-field-notes-digital-edition": "Birding Field Notes",
        "birding-field-notes-observation-form": "Birding Field Notes",
        "birding-field-notes-print-proof": "Birding Field Notes",
        "birding-field-notes-interior": "Birding Field Notes",
        "nb1-birding-field-notes-r8b": "Birding Field Notes",
        "say-it-clearly-at-work-interior": "Say It Clearly at Work",
        "five-minutes-of-noticing-interior": "Five Minutes of Noticing",
        "a-place-out-of-the-rain": "A Place Out of the Rain",
        "tap-tap": "Tap, Tap",
    }
    if deliverable in mapping:
        return mapping[deliverable]
    return _display_title(deliverable)


def build_catalog(store_dir: Path) -> dict[str, Any]:
    store_dir = store_dir.expanduser().resolve()
    editions = collect_editions(store_dir)
    reviews = _load_reviews(store_dir)
    books: dict[str, dict[str, Any]] = {}
    for row in editions:
        book = books.setdefault(row["book_key"], {
            "key": row["book_key"],
            "title": row["title"],
            "editions": [],
            "ratings": [],
            "partial_material": [],
        })
        book["editions"].append(row)
    for review in reviews:
        title = _book_from_rating(review)
        key = _book_key(title)
        book = books.setdefault(key, {"key": key, "title": title, "editions": [], "ratings": [], "partial_material": []})
        review = dict(review)
        matched = []
        for edition in book["editions"]:
            hashes = set(edition["file_hashes"].values())
            if review.get("subject_sha256") in hashes or review.get("manifest_sha256") == edition["edition_id"]:
                matched.append(edition["edition_id"])
        review["matched_edition_ids"] = matched
        book["ratings"].append(review)
    # Project-owned partial material: cover families and illustration assets.
    engine = Path(__file__).resolve().parent / "engine"
    for folder, kind in ((engine / "assets" / "covers", "cover"), (engine / "assets" / "illustrations", "illustration")):
        if not folder.is_dir():
            continue
        for path in sorted(folder.rglob("*")):
            if not path.is_file() or path.suffix.lower() not in {".svg", ".png", ".jpg", ".jpeg", ".webp"}:
                continue
            group = path.relative_to(folder).parts[0]
            key = _book_key(group)
            title = _display_title(group)
            # Map project partial folders onto existing book titles where possible.
            aliases = {"nb1": "Birding Field Notes", "nb7": "Cover explorations", "nb9-bk1": "A Season We Can Hold", "moth": "A Place Out of the Rain", "planner": "A Season We Can Hold", "bk1": "A Season We Can Hold", "bk2": "Birding Field Notes", "bk3": "Say It Clearly at Work", "bk4": "Five Minutes of Noticing", "transfer-fixtures": "Production fixtures"}
            if group.lower() in aliases:
                title = aliases[group.lower()]
                key = _book_key(title)
            book = books.setdefault(key, {"key": key, "title": title, "editions": [], "ratings": [], "partial_material": []})
            book["partial_material"].append({
                "kind": kind,
                "group": group,
                "path": str(path),
                "relative": str(path.relative_to(engine)),
                "bytes": path.stat().st_size,
            })
    for book in books.values():
        book["editions"].sort(key=lambda row: (str(row.get("version") or ""), row["edition_id"]))
        book["ratings"].sort(key=lambda row: str(row.get("at") or ""))
        book["latest_edition_id"] = book["editions"][-1]["edition_id"] if book["editions"] else None
        book["latest_version"] = book["editions"][-1].get("version") if book["editions"] else None
    ordered = sorted(books.values(), key=lambda item: (not item["ratings"], item["title"].lower()))
    catalog = {
        "schema_version": 1,
        "generated_by": "scenarios/book-studio/api/src/book_studio/library.py",
        "store": str(store_dir),
        "counts": {
            "books": len(ordered),
            "editions": len(editions),
            "ratings": len(reviews),
            "partial_assets": sum(len(book["partial_material"]) for book in ordered),
        },
        "books": ordered,
    }
    return catalog


def write_catalog(store_dir: Path, output: Path | None = None) -> dict[str, Any]:
    catalog = build_catalog(store_dir)
    targets = [store_dir.expanduser().resolve() / "catalog.json"]
    if output is not None:
        targets.append(output.expanduser().resolve())
    for target in targets:
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_text(json.dumps(catalog, indent=2, sort_keys=True) + "\n", encoding="utf-8")
    return catalog


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--store-dir", type=Path, default=default_store())
    commands = parser.add_subparsers(dest="command", required=True)
    catalog_parser = commands.add_parser("catalog", help="write the durable library catalog")
    catalog_parser.add_argument("--output", type=Path)
    catalog_parser.add_argument("--json", action="store_true")
    sync_parser = commands.add_parser("sync-reviews", help="import exact verdicts into the project store")
    sync_parser.add_argument("--topic-dir", type=Path, required=True)
    list_parser = commands.add_parser("list", help="list books in the catalog")
    list_parser.add_argument("--json", action="store_true")
    show_parser = commands.add_parser("show", help="show one book by key or title")
    show_parser.add_argument("book")
    show_parser.add_argument("--json", action="store_true")
    args = parser.parse_args(argv)
    try:
        if args.command == "sync-reviews":
            result = sync_reviews(args.store_dir.expanduser().resolve(), args.topic_dir.expanduser().resolve())
            print(json.dumps(result, indent=2, sort_keys=True))
            return 0
        if args.command == "catalog":
            catalog = write_catalog(args.store_dir, args.output)
            if args.json:
                print(json.dumps(catalog, indent=2, sort_keys=True))
            else:
                print(f"wrote catalog: {catalog['counts']}")
            return 0
        catalog = build_catalog(args.store_dir)
        if args.command == "list":
            if args.json:
                print(json.dumps([{k: book[k] for k in ("key", "title", "latest_version", "editions", "ratings")} for book in catalog["books"]], indent=2))
            else:
                for book in catalog["books"]:
                    print(f"{book['title']}\t{len(book['editions'])} editions\t{len(book['ratings'])} ratings\tlatest {book['latest_version'] or '—'}")
            return 0
        if args.command == "show":
            key = _slug(args.book)
            book = next((item for item in catalog["books"] if item["key"] == key or item["title"].lower() == args.book.lower() or key in item["key"]), None)
            if book is None:
                parser.exit(2, f"unknown book: {args.book}\n")
            print(json.dumps(book, indent=2, sort_keys=True))
            return 0
    except (OSError, ValueError, json.JSONDecodeError) as error:
        parser.exit(2, f"{error}\n")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
