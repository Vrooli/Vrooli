"""Durable, project-owned book library catalog and exact rating index.

The edition store is the book home. This module reads retained manifests,
indexes every exact edition and imported operator/critic verdict, and writes a
single catalog under the store so research folders are provenance rather than
the place books live.
"""
from __future__ import annotations

import argparse
from datetime import datetime, timezone
import hashlib
import json
from pathlib import Path
import re
import shutil
from typing import Any

from .editions import FileEditionRepository, digest
from .quality import catalog_quality_summary

# The operator decisions that change whether a version may be published; a rating or a note does not.
DISPOSITIONS = frozenset({"approve", "revise"})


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
    found: list[Path] = []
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


def _stamp(value: Any) -> datetime:
    try:
        parsed = datetime.fromisoformat(str(value).replace("Z", "+00:00"))
        return parsed if parsed.tzinfo else parsed.replace(tzinfo=timezone.utc)
    except (TypeError, ValueError):
        return datetime.min.replace(tzinfo=timezone.utc)


def _edition_ref(manifest: dict[str, Any], known: set[str]) -> str | None:
    """The retained edition this deliverable record points at."""
    candidates: list[str] = []
    path = manifest.get("path")
    if isinstance(path, str):
        candidates.append(path.split("/", 1)[0])
    for part in manifest.get("parts") or []:
        if isinstance(part, dict) and isinstance(part.get("path"), str):
            candidates.append(part["path"].split("/", 1)[0])
    provenance = manifest.get("provenance")
    if isinstance(provenance, dict) and isinstance(provenance.get("ref"), str):
        match = re.search(r"(?:^|/)editions/([0-9a-f]{64})/", provenance["ref"])
        if match:
            candidates.append(match.group(1))
    return next((candidate for candidate in candidates if candidate in known), None)


def _withdrawn(version_dir: Path) -> bool:
    amendments = version_dir / "amendments"
    if not amendments.is_dir():
        return False
    for path in sorted(amendments.glob("*.json")):
        try:
            row = json.loads(path.read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError):
            continue
        if isinstance(row, dict) and row.get("action") == "withdraw":
            return True
    return False


def _operator_verdicts(version_dir: Path) -> list[dict[str, Any]]:
    verdicts_dir = version_dir / "verdicts"
    if not verdicts_dir.is_dir():
        return []
    rows: list[dict[str, Any]] = []
    for path in sorted(verdicts_dir.glob("*.json")):
        try:
            row = json.loads(path.read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError):
            continue
        if not isinstance(row, dict) or row.get("judge", "operator") != "operator":
            continue
        rows.append(row)
    rows.sort(key=lambda row: (_stamp(row.get("at")), str(row.get("ref") or "")))
    return rows


def _deliverable_records(store_dir: Path, known: set[str]) -> dict[str, list[dict[str, Any]]]:
    """Exact owner records and operator production-readiness verdicts for retained editions."""
    root = store_dir / ".deliverables"
    if not root.is_dir():
        return {}
    matched: dict[str, list[dict[str, Any]]] = {}
    for identity_dir in sorted(root.iterdir()):
        if not identity_dir.is_dir():
            continue
        for version_dir in sorted(identity_dir.iterdir()):
            if not version_dir.is_dir() or _withdrawn(version_dir):
                continue
            manifest_path = version_dir / "manifest.json"
            if not manifest_path.is_file():
                continue
            try:
                manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
            except (OSError, json.JSONDecodeError):
                continue
            if not isinstance(manifest, dict):
                continue
            edition_id = _edition_ref(manifest, known)
            if not edition_id:
                continue
            verdicts = _operator_verdicts(version_dir)
            latest = verdicts[-1] if verdicts else None
            publish_verdicts = [row for row in verdicts if isinstance(row.get("publish_as_is"), bool)]
            publish_verdict = publish_verdicts[-1] if publish_verdicts else None
            # A rating or a note carries no approval effect: only his latest approve or revise decides.
            decided = [row for row in verdicts if row.get("decision") in DISPOSITIONS]
            decision = decided[-1].get("decision") if decided else None
            production_ready = False
            review_state = "unreviewed"
            if publish_verdict is not None:
                production_ready = publish_verdict["publish_as_is"] is True
                review_state = "production_ready" if production_ready else "needs_revision"
            elif decision == "approve":
                production_ready = True
                review_state = "production_ready"
            elif decision == "revise":
                review_state = "needs_revision"
            elif latest:
                review_state = "reviewed"
            matched.setdefault(edition_id, []).append({
                "deliverable_id": manifest.get("deliverable_id"),
                "version": manifest.get("version"),
                "title": manifest.get("title"),
                "kind": manifest.get("kind"),
                "summary": manifest.get("summary"),
                "weekly_outcome": manifest.get("weekly_outcome"),
                "partner_summary": manifest.get("partner_summary"),
                "at": manifest.get("at"),
                "path": manifest.get("path"),
                "parts": manifest.get("parts") or [],
                "made_with": manifest.get("made_with") or [],
                "review_requested": bool(manifest.get("review_requested")),
                "manifest_path": str(manifest_path),
                "manifest_sha256": hashlib.sha256(manifest_path.read_bytes()).hexdigest(),
                "verdicts": verdicts,
                "latest_verdict": latest,
                "production_ready": production_ready,
                "review_state": review_state,
            })
    for rows in matched.values():
        rows.sort(key=lambda row: (str(row.get("at") or ""), str(row.get("version") or ""), str(row.get("manifest_sha256") or "")))
    return matched


def portfolio_root(store_dir: Path) -> Path:
    """The portfolio store sits beside the edition store, like the quality ledger."""
    return store_dir.expanduser().resolve().parent / "portfolio"


def _portfolio_approvals(store_dir: Path, known: set[str]) -> dict[str, list[dict[str, Any]]]:
    """Active in-app completions as exact-version operator approvals.

    Completing a concept in Book Studio (portfolio.py) appends an approval to
    the book record; reopening withdraws it. Each active approval is the
    operator's own production-ready verdict for that exact edition, so it is
    indexed beside imported `.deliverables` records rather than written into
    them.
    """
    books_dir = portfolio_root(store_dir) / "books"
    if not books_dir.is_dir():
        return {}
    matched: dict[str, list[dict[str, Any]]] = {}
    for path in sorted(books_dir.glob("*.json")):
        try:
            record = json.loads(path.read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError):
            continue
        if not isinstance(record, dict):
            continue
        for approval in record.get("approvals") or []:
            if not isinstance(approval, dict) or approval.get("withdrawn_at"):
                continue
            edition_id = approval.get("edition_id")
            if edition_id not in known:
                continue
            ref = f"portfolio:{record.get('key')}:{approval.get('id')}"
            verdict = {
                "decision": "approve",
                "publish_as_is": True,
                "judge": "operator",
                "source": "book-studio-completion",
                "ref": ref,
                "at": approval.get("at"),
                "note": approval.get("note") or None,
                "actor": approval.get("actor"),
            }
            matched.setdefault(str(edition_id), []).append({
                "deliverable_id": f"portfolio:{record.get('key')}",
                "version": approval.get("version"),
                "title": approval.get("title"),
                "kind": "book-completion",
                "summary": None,
                "weekly_outcome": None,
                "partner_summary": None,
                "at": approval.get("at"),
                "path": None,
                "parts": [],
                "made_with": [],
                "review_requested": False,
                "manifest_path": str(path),
                "manifest_sha256": None,
                "verdicts": [verdict],
                "latest_verdict": verdict,
                "production_ready": True,
                "review_state": "production_ready",
            })
    return matched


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
    known = {row["edition_id"] for row in editions}
    deliverables = _deliverable_records(store_dir, known)
    for edition_id, rows in _portfolio_approvals(store_dir, known).items():
        merged = deliverables.setdefault(edition_id, [])
        merged.extend(rows)
        merged.sort(key=lambda row: (_stamp(row.get("at")), str(row.get("version") or ""), str(row.get("manifest_sha256") or "")))
    quality = catalog_quality_summary(store_dir)
    reviews = _load_reviews(store_dir)
    books: dict[str, dict[str, Any]] = {}
    for edition in editions:
        rows = deliverables.get(edition["edition_id"], [])
        ready = next((row for row in reversed(rows) if row["production_ready"]), None)
        latest = rows[-1] if rows else None
        primary = ready or latest
        open_items = quality["open_findings"].get(edition["edition_id"], [])
        quality_row = {
            **(quality["snapshots"].get(edition["edition_id"]) or {"snapshot_id": None, "posture": None,
                                                                    "audit_passed": None, "unknown_count": 0}),
            "open_findings": len(open_items),
            "open_blockers": sum(1 for item in open_items if item.get("high")),
            "open_finding_ids": [item["id"] for item in open_items if item.get("id")],
        }
        row = {**edition,
               "deliverable_records": rows,
               "primary_deliverable": primary,
               "production_ready": ready is not None,
               "review_state": (ready or latest or {}).get("review_state", "unreviewed"),
               "quality": quality_row}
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
            aliases = {
                "nb1": "Birding Field Notes", "nb7": "Cover explorations", "nb9-bk1": "A Season We Can Hold",
                "moth": "A Place Out of the Rain", "rain": "A Place Out of the Rain",
                "planner": "A Season We Can Hold", "bk1": "A Season We Can Hold",
                "bk2": "Birding Field Notes", "bk3": "Say It Clearly at Work",
                "bk4": "Five Minutes of Noticing", "transfer-fixtures": "Production fixtures",
                "weather": "The Small Weather Book", "clear-notes": "Clear Notes at Work",
                "small-rooms": "The Keeper of Small Rooms",
                "lantern-hour": "The Lantern Hour", "map-margins": "The Map in the Margins",
                "street-guide": "How a Street Works", "best-puddle": "The Very Best Puddle",
                "rain-collage": "A Place Out of the Rain", "rain-collage-ai": "A Place Out of the Rain",
                "rain-open": "A Place Out of the Rain", "weather-atlas": "The Small Weather Book",
            }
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
        ready = [row for row in book["editions"] if row.get("production_ready")]
        book["production_ready"] = bool(ready)
        book["production_ready_edition_ids"] = [row["edition_id"] for row in ready]
        book["review_states"] = sorted({row.get("review_state", "unreviewed") for row in book["editions"]})
        book["quality"] = {
            "open_findings": sum(int(row["quality"].get("open_findings") or 0) for row in book["editions"]),
            "open_blockers": sum(int(row["quality"].get("open_blockers") or 0) for row in book["editions"]),
            "snapshots": sum(1 for row in book["editions"] if row["quality"].get("snapshot_id")),
            "postures": sorted({str(row["quality"].get("posture")) for row in book["editions"] if row["quality"].get("posture")}),
        }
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
            "deliverable_records": sum(1 for book in ordered for row in book["editions"] for _ in row.get("deliverable_records") or []),
            "production_ready_books": sum(1 for book in ordered if book["production_ready"]),
            "production_ready_editions": sum(1 for book in ordered for row in book["editions"] if row.get("production_ready")),
            "quality_snapshots": sum(1 for book in ordered for row in book["editions"] if row["quality"].get("snapshot_id")),
            "open_findings": sum(1 for book in ordered for row in book["editions"] for _ in row["quality"].get("open_finding_ids") or []),
            "open_blockers": sum(int(row["quality"].get("open_blockers") or 0) for book in ordered for row in book["editions"]),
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
