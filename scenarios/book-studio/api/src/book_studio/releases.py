"""Prepare and track book release packets for operator-approved editions.

An edition becomes production-ready only through an exact-version operator
verdict in its owner `.deliverables` record (`publish_as_is: true`, or an
explicit operator approval). This module reads that verdict, prepares a
private release packet for one approved edition at a time, and appends
sale/marketing events. Event kinds and origins are data in
`config/portfolio.json`: agent- and import-written sale, royalty and listing
events need an evidence reference; operator-entered events may omit it and are
always labelled as recorded, never as imported. It never publishes, contacts
anyone or charges money.
"""
from __future__ import annotations

import argparse
from datetime import datetime, timezone
import hashlib
import json
from pathlib import Path
import re
import sys
import tempfile
from typing import Any
from uuid import uuid4

from .library import build_catalog, default_store
from .quality import QualityLedger

EDITION_ID = re.compile(r"^[0-9a-f]{64}$")
CURRENCY = re.compile(r"^[A-Z]{3}$")
PROJECT_CONFIG = Path(__file__).resolve().parents[3] / "config" / "project.json"
PORTFOLIO_CONFIG = Path(__file__).resolve().parents[3] / "config" / "portfolio.json"


def _event_vocabulary() -> tuple[dict[str, dict[str, Any]], dict[str, dict[str, Any]]]:
    config = json.loads(PORTFOLIO_CONFIG.read_text(encoding="utf-8"))
    kinds = {str(row["id"]): row for row in config.get("event_kinds") or [] if isinstance(row, dict) and row.get("id")}
    origins = {str(row["id"]): row for row in config.get("event_origins") or [] if isinstance(row, dict) and row.get("id")}
    if not kinds or not origins:
        raise RuntimeError(f"{PORTFOLIO_CONFIG} must define event_kinds and event_origins")
    return kinds, origins


EVENT_KIND_CONFIG, EVENT_ORIGIN_CONFIG = _event_vocabulary()
EVENT_KINDS = set(EVENT_KIND_CONFIG)
EVIDENCE_KINDS = {kind for kind, row in EVENT_KIND_CONFIG.items() if row.get("requires_evidence")}


def _now() -> str:
    return datetime.now(timezone.utc).isoformat(timespec="seconds").replace("+00:00", "Z")


def _atomic_write(path: Path, data: bytes) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    handle, temp = tempfile.mkstemp(prefix=".tmp-", dir=path.parent)
    temp_path = Path(temp)
    try:
        with open(handle, "wb") as stream:
            stream.write(data)
            stream.flush()
        temp_path.chmod(0o600)
        temp_path.replace(path)
    finally:
        temp_path.unlink(missing_ok=True)


def _write_json(path: Path, value: Any) -> None:
    _atomic_write(path, (json.dumps(value, indent=2, sort_keys=True, ensure_ascii=False) + "\n").encode("utf-8"))


def _read_json(path: Path) -> Any:
    return json.loads(path.read_text(encoding="utf-8"))


def _stamp(value: Any) -> datetime:
    try:
        parsed = datetime.fromisoformat(str(value).replace("Z", "+00:00"))
        return parsed if parsed.tzinfo else parsed.replace(tzinfo=timezone.utc)
    except (TypeError, ValueError):
        return datetime.min.replace(tzinfo=timezone.utc)


def _project_defaults() -> dict[str, Any]:
    try:
        config = _read_json(PROJECT_CONFIG)
        return config if isinstance(config, dict) else {}
    except (OSError, json.JSONDecodeError):
        return {}


def _edition(catalog: dict[str, Any], edition_id: str) -> tuple[dict[str, Any], dict[str, Any]]:
    if not EDITION_ID.fullmatch(edition_id):
        raise ValueError("edition must be an exact 64-character hexadecimal id")
    for book in catalog.get("books") or []:
        for edition in book.get("editions") or []:
            if edition.get("edition_id") == edition_id:
                return book, edition
    raise ValueError(f"unknown retained edition: {edition_id}")


def _proof_audit(store_dir: Path, edition_id: str) -> dict[str, Any] | None:
    path = store_dir / edition_id / "proof-audit.json"
    if not path.is_file():
        return None
    try:
        audit = _read_json(path)
    except (OSError, json.JSONDecodeError):
        return None
    if not isinstance(audit, dict):
        return None
    return {
        "passed": audit.get("passed"),
        "failures": list(audit.get("failures") or []),
        "warnings": list(audit.get("warnings") or []),
    }


def _quality_check(store_dir: Path, edition_id: str, ledger: QualityLedger | None = None) -> dict[str, Any] | None:
    """Read-only quality check over an existing snapshot; never creates ledger data."""
    root = store_dir.parent / "quality"
    if not (root / "snapshots" / f"{edition_id}.json").is_file():
        return None
    try:
        result = (ledger or QualityLedger(root, store_dir)).check(edition_id)
    except (OSError, ValueError):
        return None
    return {
        key: result[key]
        for key in ("status", "own_count", "shared_count", "open_count", "blocker_count",
                    "own_findings", "shared_findings", "warnings", "summary")
    }


def readiness(store_dir: Path) -> dict[str, Any]:
    """Per-book and per-edition production-readiness from exact operator verdicts."""
    store_dir = store_dir.expanduser().resolve()
    catalog = build_catalog(store_dir)
    quality_root = store_dir.parent / "quality"
    ledger = QualityLedger(quality_root, store_dir) if quality_root.is_dir() else None
    books = []
    for book in catalog.get("books") or []:
        if not book.get("editions"):
            continue
        rows = []
        for edition in book.get("editions") or []:
            deliverable = edition.get("primary_deliverable") or {}
            verdict = deliverable.get("latest_verdict") or {}
            quality = _quality_check(store_dir, str(edition.get("edition_id") or ""), ledger)
            rows.append({
                "edition_id": edition.get("edition_id"),
                "version": edition.get("version"),
                "title": deliverable.get("title") or book.get("title"),
                "production_ready": bool(edition.get("production_ready")),
                "review_state": edition.get("review_state", "unreviewed"),
                "deliverable_id": deliverable.get("deliverable_id"),
                "deliverable_version": deliverable.get("version"),
                "quality": {
                    key: quality[key]
                    for key in ("status", "own_count", "shared_count", "open_count", "blocker_count", "warnings")
                } if quality else None,
                "operator_verdict": {
                    key: verdict[key]
                    for key in ("decision", "score", "publish_as_is", "at", "ref", "note")
                    if key in verdict
                } or None,
            })
        books.append({
            "key": book.get("key"),
            "title": book.get("title"),
            "production_ready": bool(book.get("production_ready")),
            "production_ready_edition_ids": book.get("production_ready_edition_ids") or [],
            "review_states": book.get("review_states") or [],
            "editions": rows,
        })
    return {
        "schema_version": 1,
        "store": str(store_dir.expanduser().resolve()),
        "counts": {
            "books": len(books),
            "editions": sum(len(book["editions"]) for book in books),
            "production_ready_books": sum(1 for book in books if book["production_ready"]),
            "production_ready_editions": sum(1 for book in books for row in book["editions"] if row["production_ready"]),
            "quality_blocked_editions": sum(
                1 for book in books for row in book["editions"]
                if (row.get("quality") or {}).get("status") == "blocked"
            ),
        },
        "books": books,
    }


def edition_release_state(store_dir: Path, edition_id: str, catalog: dict[str, Any] | None = None) -> dict[str, Any]:
    """Production readiness, packet and quality status for one exact edition; null when unknown."""
    store_dir = store_dir.expanduser().resolve()
    catalog = catalog if catalog is not None else build_catalog(store_dir)
    try:
        _book, edition = _edition(catalog, edition_id)
        ready: bool | None = bool(edition.get("production_ready"))
    except ValueError:
        ready = None
    quality = _quality_check(store_dir, edition_id)
    return {
        "production_ready": ready,
        "packet_prepared": (_release_path(store_dir, edition_id) / "release.json").is_file(),
        "quality_status": quality.get("status") if quality else None,
    }


def _release_path(store_dir: Path, edition_id: str) -> Path:
    if not EDITION_ID.fullmatch(edition_id):
        raise ValueError("edition must be an exact 64-character hexadecimal id")
    return store_dir.expanduser().resolve() / "releases" / edition_id


def prepare(store_dir: Path, edition_id: str) -> dict[str, Any]:
    """Write one deterministic release packet for a production-ready edition."""
    store_dir = store_dir.expanduser().resolve()
    catalog = build_catalog(store_dir)
    book, edition = _edition(catalog, edition_id)
    deliverable = next(
        (row for row in reversed(edition.get("deliverable_records") or []) if row.get("production_ready")),
        None,
    )
    if deliverable is None:
        latest = (edition.get("deliverable_records") or [{}])[-1]
        raise ValueError(
            "edition is not production-ready: no operator publish_as_is=true approval is recorded"
            + (f" (latest review state: {latest.get('review_state')})" if latest else "")
        )
    audit = _proof_audit(store_dir, edition_id)
    if audit and audit.get("passed") is False:
        raise ValueError("edition proof audit failed; fix blockers before preparing a release")
    quality_check = _quality_check(store_dir, edition_id)
    if quality_check and int(quality_check.get("blocker_count") or 0) > 0:
        raise ValueError(
            f"quality check has {quality_check['blocker_count']} open blocker(s) for this edition; "
            "resolve them or mark the finding accepted before preparing a release"
        )
    verdict = deliverable.get("latest_verdict") or {}
    config = _project_defaults()
    made_with = deliverable.get("made_with") or []
    concerns = [
        {key: item[key] for key in ("name", "use", "license", "concern") if key in item}
        for item in made_with if isinstance(item, dict) and item.get("concern")
    ]
    assets = []
    for part in deliverable.get("parts") or []:
        if not isinstance(part, dict):
            continue
        assets.append({
            "role": part.get("role"),
            "path": part.get("path"),
            "sha256": part.get("sha256"),
        })
    packet = {
        "schema_version": 1,
        "edition_id": edition_id,
        "book_key": book.get("key"),
        "book_title": book.get("title"),
        "title": deliverable.get("title") or book.get("title"),
        "version": deliverable.get("version") or edition.get("version"),
        "kind": deliverable.get("kind"),
        "formats": edition.get("formats") or [],
        "pages": edition.get("pages"),
        "store_path": edition.get("store_path"),
        "file_hashes": edition.get("file_hashes") or {},
        "operator_approval": {
            "decision": verdict.get("decision"),
            "score": verdict.get("score"),
            "publish_as_is": verdict.get("publish_as_is"),
            "at": verdict.get("at"),
            "ref": verdict.get("ref"),
            "source": verdict.get("source"),
            "note": verdict.get("note"),
        },
        "deliverable": {
            "deliverable_id": deliverable.get("deliverable_id"),
            "version": deliverable.get("version"),
            "manifest_path": deliverable.get("manifest_path"),
            "manifest_sha256": deliverable.get("manifest_sha256"),
            "summary": deliverable.get("summary"),
            "partner_summary": deliverable.get("partner_summary"),
            "parts": deliverable.get("parts") or [],
            "made_with": made_with,
            "review_requested": deliverable.get("review_requested", False),
        },
        "rights_and_licenses": {
            "license_concerns": concerns,
            "status": "operator review needed" if concerns else "no concern recorded",
        },
        "quality_check": quality_check,
        "proof_audit": audit,
        "listing": {
            "title": deliverable.get("title") or book.get("title"),
            "author": config.get("author"),
            "publisher": config.get("publisher"),
            "language": config.get("language"),
            "description": deliverable.get("summary") or deliverable.get("partner_summary"),
            "formats": edition.get("formats") or [],
            "physical_files": sorted(name for name in (edition.get("file_hashes") or {}) if name.endswith((".pdf", ".epub"))),
            "channel": None,
            "price": None,
            "currency": None,
            "sku": None,
            "approval_required": ["exact listing and channel", "price/fees/refunds", "seller/merchant account and release"],
        },
        "marketing": {
            "audience": None,
            "promise": None,
            "hooks": [],
            "channels": [],
            "assets": assets,
            "claims_to_verify": [
                "listing and marketing copy matches the retained edition",
                "no invented testimonials, sales, rankings or reviews",
                "license concerns have an operator disposition",
                "one exact review offer and link is approved before external contact",
            ],
        },
        "status": "prepared",
        "created_at": _now(),
    }
    directory = _release_path(store_dir, edition_id)
    release_path = directory / "release.json"
    if release_path.is_file():
        existing = _read_json(release_path)
        if isinstance(existing, dict) and existing.get("edition_id") == edition_id:
            return existing
        raise ValueError("existing release packet does not match this edition")
    _write_json(release_path, packet)
    _atomic_write(directory / "release-brief.md", _release_brief(packet).encode("utf-8"))
    return packet


def _release_brief(packet: dict[str, Any]) -> str:
    approval = packet["operator_approval"]
    listing = packet["listing"]
    rights = packet["rights_and_licenses"]
    lines = [
        f"# Release brief — {packet['title']}",
        "",
        f"- Exact edition: `{packet['edition_id']}`",
        f"- Deliverable: `{packet['deliverable']['deliverable_id']}@{packet['deliverable']['version']}`",
        f"- Operator approval: {approval.get('decision')} · publish_as_is={approval.get('publish_as_is')} · "
        f"{approval.get('at')} · `{approval.get('ref')}`",
        f"- Formats: {', '.join(packet.get('formats') or []) or 'not recorded'}",
        f"- Author: {listing.get('author') or 'not recorded'}",
        "",
        "## Sale checklist",
        "",
        "1. Resolve any license/rights concerns listed below; record the operator's disposition.",
        "2. Approve the exact listing channel, price/fees/refunds and seller/merchant account.",
        "3. Prepare listing copy from the retained summary; do not add unsupported claims.",
        "4. Approve one exact sample/preview and any marketing asset before external use.",
        "5. Publish only after explicit approval; record the receipt and URL with the release ledger.",
        "6. Track listing, sale and royalty events with evidence; count confirmed earnings only after fees/costs.",
        "",
        "## Rights and licenses",
        "",
    ]
    if rights["license_concerns"]:
        for item in rights["license_concerns"]:
            lines.append(f"- {item.get('name')} ({item.get('use')}): {item.get('license')} — {item.get('concern')}")
    else:
        lines.append("- No concern recorded in the deliverable manifest.")
    quality = packet.get("quality_check")
    lines += ["", "## Quality check", ""]
    if quality:
        lines.append(
            f"- Status: {quality.get('status')} · {quality.get('own_count', 0)} own / "
            f"{quality.get('shared_count', 0)} shared open finding(s) · "
            f"{quality.get('blocker_count', 0)} blocker(s)"
        )
        for item in quality.get("shared_findings") or []:
            lines.append(f"- Shared: {item.get('title')} ({item.get('severity')}, {item.get('edition_title')})")
        for warning in quality.get("warnings") or []:
            lines.append(f"- {warning}")
    else:
        lines.append("- No production snapshot was recorded for this edition; review provenance manually.")
    lines += ["", "## Marketing checklist", ""]
    for item in packet["marketing"]["claims_to_verify"]:
        lines.append(f"- {item}")
    lines += ["", "Nothing in this packet authorizes an external publication, contact, charge or account change.", ""]
    return "\n".join(lines)


def _event_path(store_dir: Path, edition_id: str) -> Path:
    return _release_path(store_dir, edition_id) / "events.jsonl"


def _amount(value: Any) -> float | None:
    if value in (None, ""):
        return None
    if isinstance(value, bool):
        raise ValueError("amount must be a number")
    try:
        number = float(value)
    except (TypeError, ValueError):
        raise ValueError("amount must be a number") from None
    if number != number or number in (float("inf"), float("-inf")):
        raise ValueError("amount must be a finite number")
    return number


def record_event(store_dir: Path, edition_id: str, event: dict[str, Any], *, origin: str = "agent") -> dict[str, Any]:
    """Append one truthful sale/marketing event to a prepared release ledger.

    `origin` names who wrote the event (config `event_origins`). Only an
    origin whose `evidence_optional` is true may omit evidence on a kind that
    requires it; such rows are stored with that origin and labelled recorded.
    """
    store_dir = store_dir.expanduser().resolve()
    directory = _release_path(store_dir, edition_id)
    if not (directory / "release.json").is_file():
        raise ValueError("prepare the release packet before recording events")
    if not isinstance(event, dict):
        raise ValueError("event must be an object")
    if origin not in EVENT_ORIGIN_CONFIG:
        raise ValueError(f"origin must be one of {', '.join(sorted(EVENT_ORIGIN_CONFIG))}")
    kind = event.get("kind")
    if kind not in EVENT_KINDS:
        raise ValueError(f"kind must be one of {', '.join(sorted(EVENT_KINDS))}")
    evidence = str(event.get("evidence") or "").strip()
    if kind in EVIDENCE_KINDS and not evidence and not EVENT_ORIGIN_CONFIG[origin].get("evidence_optional"):
        raise ValueError(f"{kind} requires an evidence reference or receipt path")
    row: dict[str, Any] = {key: event[key] for key in ("kind", "at", "note", "evidence", "channel", "url", "amount", "currency", "reference", "quantity")
           if key in event and event[key] not in (None, "")}
    if "amount" in row:
        row["amount"] = _amount(row["amount"])
    if "currency" in row:
        currency = str(row["currency"]).strip().upper()
        if not CURRENCY.fullmatch(currency):
            raise ValueError("currency must be a three-letter ISO 4217 code")
        row["currency"] = currency
    if "quantity" not in row and EVENT_KIND_CONFIG[kind].get("default_quantity") is not None:
        row["quantity"] = EVENT_KIND_CONFIG[kind]["default_quantity"]
    if "quantity" in row:
        quantity = row["quantity"]
        if isinstance(quantity, str) and quantity.strip().isdigit():
            quantity = int(quantity.strip())
        if isinstance(quantity, bool) or not isinstance(quantity, int) or quantity < 0:
            raise ValueError("quantity must be a non-negative integer")
        row["quantity"] = quantity
    row["id"] = uuid4().hex
    row["origin"] = origin
    at = str(row.get("at") or _now())
    try:
        parsed = datetime.fromisoformat(at.replace("Z", "+00:00"))
        if parsed.tzinfo is None:
            raise ValueError
    except ValueError:
        raise ValueError("at must be a timezone-qualified ISO timestamp or date") from None
    row["at"] = at
    row["recorded_at"] = _now()
    row["schema_version"] = 1
    events_path = _event_path(store_dir, edition_id)
    events_path.parent.mkdir(parents=True, exist_ok=True)
    with events_path.open("a", encoding="utf-8") as stream:
        stream.write(json.dumps(row, sort_keys=True, ensure_ascii=False) + "\n")
    return row


def edition_events(store_dir: Path, edition_id: str) -> list[dict[str, Any]]:
    """Release-ledger events for one edition, oldest first, each with an id and evidence label."""
    path = _event_path(store_dir.expanduser().resolve(), edition_id)
    if not path.is_file():
        return []
    rows = []
    for line in path.read_text(encoding="utf-8").splitlines():
        if not line.strip():
            continue
        try:
            row = json.loads(line)
        except json.JSONDecodeError:
            continue
        if isinstance(row, dict):
            row.setdefault("id", hashlib.sha256(line.strip().encode("utf-8")).hexdigest()[:32])
            row.setdefault("origin", "agent")
            origin = EVENT_ORIGIN_CONFIG.get(str(row["origin"])) or {}
            row["evidence_label"] = origin.get("evidence_label", "recorded")
            rows.append(row)
    rows.sort(key=lambda row: (_stamp(row.get("at")), str(row.get("recorded_at") or "")))
    return rows


def status(store_dir: Path, edition_id: str) -> dict[str, Any]:
    store_dir = store_dir.expanduser().resolve()
    directory = _release_path(store_dir, edition_id)
    release_path = directory / "release.json"
    if not release_path.is_file():
        raise ValueError("no release packet for this edition; prepare it first")
    packet = _read_json(release_path)
    events = edition_events(store_dir, edition_id)
    kinds = {row.get("kind") for row in events}
    derived = "selling" if kinds & {"sale", "royalty"} else "listed" if "listing_opened" in kinds else packet.get("status", "prepared")
    return {**packet, "events": events, "derived_status": derived}


def list_releases(store_dir: Path) -> dict[str, Any]:
    store_dir = store_dir.expanduser().resolve()
    root = store_dir / "releases"
    rows = []
    if root.is_dir():
        for directory in sorted(root.iterdir()):
            if not directory.is_dir() or not EDITION_ID.fullmatch(directory.name):
                continue
            if not (directory / "release.json").is_file():
                continue
            try:
                packet = _read_json(directory / "release.json")
                events = edition_events(store_dir, directory.name)
            except (OSError, json.JSONDecodeError):
                continue
            kinds = {row.get("kind") for row in events}
            derived = "selling" if kinds & {"sale", "royalty"} else "listed" if "listing_opened" in kinds else packet.get("status", "prepared")
            rows.append({
                "edition_id": directory.name,
                "title": packet.get("title"),
                "version": packet.get("version"),
                "derived_status": derived,
                "events": len(events),
                "created_at": packet.get("created_at"),
            })
    return {"schema_version": 1, "store": str(store_dir), "count": len(rows), "releases": rows}


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--store-dir", type=Path, default=default_store())
    commands = parser.add_subparsers(dest="command", required=True)
    commands.add_parser("readiness", help="show operator production-readiness by book and edition")
    prepare_parser = commands.add_parser("prepare", help="write a private release packet for a production-ready edition")
    prepare_parser.add_argument("edition_id")
    prepare_parser.add_argument("--json", action="store_true")
    show_parser = commands.add_parser("show", help="show a prepared release packet and its events")
    show_parser.add_argument("edition_id")
    show_parser.add_argument("--json", action="store_true")
    list_parser = commands.add_parser("list", help="list prepared releases and derived status")
    list_parser.add_argument("--json", action="store_true")
    record_parser = commands.add_parser("record", help="append a sale/marketing event to a prepared release")
    record_parser.add_argument("edition_id")
    record_parser.add_argument("--kind", required=True, choices=sorted(EVENT_KINDS))
    record_parser.add_argument("--note")
    record_parser.add_argument("--evidence")
    record_parser.add_argument("--channel")
    record_parser.add_argument("--url")
    record_parser.add_argument("--amount")
    record_parser.add_argument("--currency")
    record_parser.add_argument("--quantity", type=int)
    record_parser.add_argument("--reference")
    record_parser.add_argument("--at")
    record_parser.add_argument("--json", action="store_true")
    args = parser.parse_args(argv)
    try:
        if args.command == "readiness":
            print(json.dumps(readiness(args.store_dir), indent=2, sort_keys=True))
            return 0
        if args.command == "prepare":
            packet = prepare(args.store_dir, args.edition_id)
            print(json.dumps(packet, indent=2, sort_keys=True) if args.json else f"prepared release {args.edition_id}: {packet['title']}")
            return 0
        if args.command == "show":
            data = status(args.store_dir, args.edition_id)
            print(json.dumps(data, indent=2, sort_keys=True) if args.json else f"{data['title']} · {data['derived_status']} · {len(data['events'])} event(s)")
            return 0
        if args.command == "list":
            data = list_releases(args.store_dir)
            if args.json:
                print(json.dumps(data, indent=2, sort_keys=True))
            else:
                for row in data["releases"]:
                    print(f"{row['edition_id']}  {row['title']} {row['version']}  {row['derived_status']}  ({row['events']} events)")
            return 0
        if args.command == "record":
            event = {key: getattr(args, key) for key in ("kind", "note", "evidence", "channel", "url", "amount", "currency", "reference", "at", "quantity") if getattr(args, key) is not None}
            row = record_event(args.store_dir, args.edition_id, event)
            print(json.dumps(row, indent=2, sort_keys=True) if args.json else f"recorded {row['kind']} at {row['at']}")
            return 0
    except (OSError, ValueError, json.JSONDecodeError) as error:
        parser.exit(2, f"{error}\n")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
