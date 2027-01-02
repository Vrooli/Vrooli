"""Concepts and books: the operator's portfolio above the immutable edition store.

A concept is one book idea and every retained edition of it, grouped on the
server from the quality ledger's snapshot index. A book is a concept the
operator completed at one exact edition; it carries lifecycle, listings,
analytics sources and release-ledger events.

Operator decisions (preferred cover, completion, lifecycle, listings, sources)
live in the durable `portfolio` store passed by the API composition root.
Everything else is a projection of the edition store, the proof library and
the quality ledger. Vocabulary is data in `config/portfolio.json`. The HTTP
contract is `docs/reference/concepts-and-books-api.md`.

Exit codes: 0 success, 2 invalid request (HTTP 400), 3 unknown concept, book,
listing or source (HTTP 404), 4 rejected by the vocabulary or a lifecycle rule
(HTTP 422). The error message is written to stderr.
"""
from __future__ import annotations

import argparse
from contextlib import contextmanager
from datetime import datetime, timezone
import fcntl
import json
import os
from pathlib import Path
import re
import sys
import tempfile
from typing import Any, Callable, Iterator
from urllib.parse import urlsplit
from uuid import uuid4

from . import releases
from .editions import FIXED_PDF
from . import companions
from .library import build_catalog
from .quality import ASSESSOR_OPERATOR, OVERALL, QualityLedger
from .snapshot import EDITION_ID, summary as snapshot_summary

SCHEMA_VERSION = 1
CONCEPT_SCHEMA = "book-studio.portfolio-concept.v1"
BOOK_SCHEMA = "book-studio.portfolio-book.v1"
KEY = re.compile(r"^[a-z0-9]+(?:-[a-z0-9]+)*$")
ITEM_ID = re.compile(r"^[0-9a-f]{32}$")
DEFAULT_CONFIG = Path(__file__).resolve().parents[3] / "config" / "portfolio.json"
COPY_SUFFIX = re.compile(
    r"^(current print proof|publisher packet|publisher review|page \d+ candidate|seller candidate)",
    re.IGNORECASE,
)
GROUP_SOURCES = {"lifecycle", "book_types", "book_categories", "completed_years"}
PUBLISHER_COPY = (re.compile(r"publisher-(packet|review)"), re.compile(r"publisher-(packet-)?sample"))


class PortfolioError(ValueError):
    """A request the portfolio rejects; `status` maps to the HTTP response."""

    EXIT = {"invalid": 2, "not_found": 3, "rejected": 4}

    def __init__(self, status: str, message: str):
        super().__init__(message)
        self.status = status

    @property
    def exit_code(self) -> int:
        return self.EXIT[self.status]


def _invalid(message: str) -> PortfolioError:
    return PortfolioError("invalid", message)


def _missing(message: str) -> PortfolioError:
    return PortfolioError("not_found", message)


def _rejected(message: str) -> PortfolioError:
    return PortfolioError("rejected", message)


# ----- small helpers -----

def _now() -> str:
    return datetime.now(timezone.utc).isoformat(timespec="seconds").replace("+00:00", "Z")


def _read_json(path: Path) -> Any:
    try:
        return json.loads(path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError):
        return None


def _atomic_write(path: Path, value: Any) -> None:
    path.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
    fd, temp = tempfile.mkstemp(prefix=".tmp-", dir=path.parent)
    temp_path = Path(temp)
    try:
        with os.fdopen(fd, "w", encoding="utf-8") as stream:
            json.dump(value, stream, indent=2, sort_keys=True, ensure_ascii=False)
            stream.write("\n")
            stream.flush()
            os.fsync(stream.fileno())
        os.replace(temp_path, path)
    finally:
        temp_path.unlink(missing_ok=True)


def _stamp(value: Any) -> datetime | None:
    if not isinstance(value, str) or not value.strip():
        return None
    try:
        parsed = datetime.fromisoformat(value.strip().replace("Z", "+00:00"))
    except ValueError:
        return None
    return parsed if parsed.tzinfo else parsed.replace(tzinfo=timezone.utc)


def _newest(values: list[Any]) -> str | None:
    dated = [(stamp, value) for value in values if (stamp := _stamp(value)) is not None]
    return max(dated, key=lambda item: item[0])[1] if dated else None


def humanise(value: str) -> str:
    """`early-reader` -> `Early reader`."""
    words = re.sub(r"[-_]+", " ", value).strip()
    return words[:1].upper() + words[1:]


def slug_key(value: str) -> str:
    return re.sub(r"[^a-z0-9]+", "-", value.lower()).strip("-")


def concept_base_title(title: str) -> str:
    """Text before ` · `, without trailing ` — ` parts that only name a copy."""
    before_dot = title.split(" · ")[0]
    parts = before_dot.split(" — ")
    if len(parts) == 1:
        return before_dot.strip()
    kept = [parts[0], *(part for part in parts[1:] if not COPY_SUFFIX.match(part.strip()))]
    return " — ".join(kept).strip()


def _version_tokens(version: Any) -> list[tuple[int, int, str]]:
    """Numeric-aware collation key: punctuation < digit runs (by value) < letters (caseless)."""
    tokens: list[tuple[int, int, str]] = []
    for match in re.finditer(r"\d+|\D", str(version or "")):
        token = match.group()
        if token.isdigit():
            tokens.append((1, int(token), ""))
        elif token.isalpha():
            tokens.append((2, 0, token.casefold()))
        else:
            tokens.append((0, 0, token))
    return tokens


def newest_first(rows: list[dict[str, Any]]) -> list[dict[str, Any]]:
    """Version descending (numeric-aware), then edition id ascending."""
    ordered = sorted(rows, key=lambda row: str(row.get("edition_id") or ""))
    return sorted(ordered, key=lambda row: _version_tokens(row.get("version")), reverse=True)


def is_publisher_copy(row: dict[str, Any]) -> bool:
    version = str(row.get("version") or "")
    return any(pattern.search(version) for pattern in PUBLISHER_COPY)


def _check_key(key: str) -> str:
    if not isinstance(key, str) or not KEY.fullmatch(key):
        raise _missing("unknown key")
    return key


def _check_url(value: Any, limit: int, field: str) -> str:
    if not isinstance(value, str) or not value.strip() or len(value.strip()) > limit:
        raise _invalid(f"{field} must be an http: or https: URL up to {limit} characters")
    url = value.strip()
    parts = urlsplit(url)
    if parts.scheme not in ("http", "https") or not parts.netloc or any(ch.isspace() for ch in url):
        raise _invalid(f"{field} must be an http: or https: URL")
    return url


def _check_text(value: Any, limit: int, field: str, *, required: bool = False) -> str | None:
    if value is None and not required:
        return None
    if not isinstance(value, str) or len(value) > limit:
        raise _invalid(f"{field} must be a string up to {limit} characters")
    text = value.strip()
    if required and not text:
        raise _invalid(f"{field} is required")
    return text or None


def _check_time(value: Any, field: str) -> str | None:
    if value in (None, ""):
        return None
    if not isinstance(value, str) or _stamp(value) is None:
        raise _invalid(f"{field} must be an ISO 8601 date or timestamp")
    return value.strip()


def _object(payload: Any, allowed: set[str], name: str) -> dict[str, Any]:
    if not isinstance(payload, dict):
        raise _invalid(f"{name} must be a JSON object")
    unknown = sorted(set(payload) - allowed)
    if unknown:
        raise _invalid(f"{name} has unknown field(s): {', '.join(unknown)}")
    return payload


# ----- configuration -----

def load_config(path: Path | None = None) -> dict[str, Any]:
    config = json.loads(Path(path or DEFAULT_CONFIG).read_text(encoding="utf-8"))
    for section in ("lifecycle", "channels", "source_kinds", "event_kinds", "groupings"):
        rows = config.get(section)
        if not isinstance(rows, list) or not rows:
            raise RuntimeError(f"portfolio config needs a non-empty {section} list")
        ids = [row.get("id") for row in rows if isinstance(row, dict)]
        if len(ids) != len(rows) or len(set(ids)) != len(ids) or not all(isinstance(item, str) and item for item in ids):
            raise RuntimeError(f"portfolio config {section} needs unique string ids")
    if sum(1 for row in config["lifecycle"] if row.get("initial")) != 1:
        raise RuntimeError("portfolio config needs exactly one initial lifecycle state")
    if sum(1 for row in config["lifecycle"] if row.get("set_by_reopen")) != 1:
        raise RuntimeError("portfolio config needs exactly one lifecycle state set by reopen")
    for row in config["groupings"]:
        if row.get("values_from") not in GROUP_SOURCES or not row.get("field"):
            raise RuntimeError(f"portfolio grouping {row.get('id')} needs a field and values_from in {sorted(GROUP_SOURCES)}")
    briefs = config.get("production_briefs", {})
    if not isinstance(briefs, dict) or any(not isinstance(text, str) or not text.strip() for text in briefs.values()):
        raise RuntimeError("production_briefs must map concept keys to nonempty editorial briefs")
    reviews = config.get("fixed_pdf_reviews", {})
    if not isinstance(reviews, dict):
        raise RuntimeError("fixed_pdf_reviews must be keyed by edition")
    for key, review in reviews.items():
        if (not EDITION_ID.fullmatch(key) or not isinstance(review, dict)
                or (("cover_group" in review or "cover_slug" in review) and not (
                    isinstance(review.get("cover_group"), str) and review["cover_group"].strip()
                    and isinstance(review.get("cover_slug"), str) and KEY.fullmatch(review["cover_slug"])))
                or not isinstance(review.get("version"), str) or not review["version"].strip()
                or not isinstance(review.get("book_type"), str) or not KEY.fullmatch(review["book_type"])
                or not isinstance(review.get("review_requested"), bool)):
            raise RuntimeError("fixed PDF reviews need an edition ID, version, book type and review request flag")
    return config


def pdf_review(config: dict[str, Any], snapshot: dict[str, Any]) -> dict[str, Any]:
    if (snapshot.get("book") or {}).get("schema") != FIXED_PDF:
        return {}
    return config.get("fixed_pdf_reviews", {}).get(snapshot.get("edition_id"), {})


class Portfolio:
    def __init__(self, root: Path, store_dir: Path, quality_dir: Path, proofs_dir: Path,
                 config_path: Path | None = None):
        self.root = Path(root).expanduser().resolve()
        self.store_dir = Path(store_dir).expanduser().resolve()
        self.proofs_dir = Path(proofs_dir).expanduser().resolve()
        self.ledger = QualityLedger(Path(quality_dir), self.store_dir)
        self.config = load_config(config_path)
        self.lifecycle = {row["id"]: row for row in self.config["lifecycle"]}
        self.channels = {row["id"]: row for row in self.config["channels"]}
        self.source_kinds = {row["id"]: row for row in self.config["source_kinds"]}
        self.event_kinds = {row["id"]: row for row in self.config["event_kinds"]}
        self.initial_lifecycle = next(row["id"] for row in self.config["lifecycle"] if row.get("initial"))
        self.reopened_lifecycle = next(row["id"] for row in self.config["lifecycle"] if row.get("set_by_reopen"))
        self.limits = {"note_chars": 4000, "label_chars": 120, "category_chars": 80, "url_chars": 2048,
                       "listings": 50, "analytics_sources": 50, **(self.config.get("limits") or {})}
        self.priority = {"requested": 100, "audit_failed": 40, "open_blocker": 50, "open_finding": 10,
                         "open_flag": 20, **((self.config.get("review") or {}).get("priority") or {})}
        self.facets = [row for row in self.ledger.config.get("facets") or [] if isinstance(row, dict) and row.get("id")]
        self._proof_index: dict[str, dict[str, Any]] | None = None
        self._covers: dict[str, list[dict[str, Any]]] = {}

    # ----- storage -----
    @contextmanager
    def _write_lock(self) -> Iterator[None]:
        self.root.mkdir(parents=True, exist_ok=True, mode=0o700)
        with (self.root / ".portfolio.lock").open("a+", encoding="utf-8") as lock:
            fcntl.flock(lock.fileno(), fcntl.LOCK_EX)
            try:
                yield
            finally:
                fcntl.flock(lock.fileno(), fcntl.LOCK_UN)

    def _concept_path(self, key: str) -> Path:
        return self.root / "concepts" / f"{_check_key(key)}.json"

    def _book_path(self, key: str) -> Path:
        return self.root / "books" / f"{_check_key(key)}.json"

    def _concept_record(self, key: str) -> dict[str, Any]:
        record = _read_json(self._concept_path(key))
        if isinstance(record, dict):
            return record
        return {"schema": CONCEPT_SCHEMA, "key": key, "preferred_cover": None, "history": []}

    def _book_record(self, key: str) -> dict[str, Any] | None:
        record = _read_json(self._book_path(key))
        return record if isinstance(record, dict) else None

    def _book_records(self) -> dict[str, dict[str, Any]]:
        directory = self.root / "books"
        records: dict[str, dict[str, Any]] = {}
        if directory.is_dir():
            for path in sorted(directory.glob("*.json")):
                record = _read_json(path)
                if isinstance(record, dict) and isinstance(record.get("key"), str):
                    records[record["key"]] = record
        return records

    def _concept_records(self) -> dict[str, dict[str, Any]]:
        directory = self.root / "concepts"
        records: dict[str, dict[str, Any]] = {}
        if directory.is_dir():
            for path in sorted(directory.glob("*.json")):
                record = _read_json(path)
                if isinstance(record, dict) and isinstance(record.get("key"), str):
                    records[record["key"]] = record
        return records

    def _on_shelf(self, book: dict[str, Any] | None) -> bool:
        if not book:
            return False
        return bool(self.lifecycle.get(str(book.get("lifecycle")), {}).get("on_shelf"))

    # ----- proof library (read-only) -----
    def _proofs(self) -> dict[str, dict[str, Any]]:
        if self._proof_index is None:
            index = _read_json(self.proofs_dir / "index.json")
            rows = index.get("proofs") if isinstance(index, dict) else None
            self._proof_index = {
                str(row["edition_id"]): row for row in rows or []
                if isinstance(row, dict) and isinstance(row.get("edition_id"), str)
            }
        return self._proof_index

    def _proof_covers(self, edition_id: str) -> list[dict[str, Any]]:
        """Cover directions of one proof, in proof order (no PDF or image work)."""
        if edition_id not in self._covers:
            covers: list[dict[str, Any]] = []
            if edition_id in self._proofs() and EDITION_ID.fullmatch(edition_id):
                record = _read_json(self.proofs_dir / edition_id / "proof.json")
                raw = record.get("covers") if isinstance(record, dict) else None
                for cover in raw if isinstance(raw, list) else []:
                    if not isinstance(cover, dict) or not cover.get("front_asset"):
                        continue
                    palette = cover.get("palette")
                    covers.append({
                        "proof_id": edition_id,
                        "asset": cover["front_asset"],
                        "cover_slug": cover.get("slug"),
                        "style_id": cover.get("style_id"),
                        "style_name": cover.get("style_name"),
                        "palette": palette if isinstance(palette, dict) else None,
                    })
            self._covers[edition_id] = covers
        return self._covers[edition_id]

    def resolve_cover(self, edition_id: str, preferred: dict[str, Any] | None) -> dict[str, Any] | None:
        covers = self._proof_covers(edition_id)
        if not covers:
            return None
        if preferred:
            match = None
            if preferred.get("style_id"):
                match = next((cover for cover in covers if cover["style_id"] == preferred["style_id"]), None)
            if match is None and preferred.get("cover_slug"):
                match = next((cover for cover in covers if cover["cover_slug"] == preferred["cover_slug"]), None)
            if match is not None:
                return {**match, "source": "preferred"}
        return {**(covers[1] if len(covers) >= 2 else covers[0]), "source": "default"}

    # ----- projection inputs -----
    def _inputs(self) -> dict[str, Any]:
        """Read the snapshot index, findings and flags once per call."""
        snapshots = {str(item.get("edition_id")): item for item in self.ledger.snapshots()}
        rows = self.ledger.snapshot_index()["snapshots"]
        for row in rows:
            review = pdf_review(self.config, snapshots[row["edition_id"]])
            if review:
                row.update(version=review["version"], book_type=review["book_type"],
                           review_requested=review["review_requested"], fixed_pdf=True,
                           cover_group=review.get("cover_group"), cover_slug=review.get("cover_slug"))
        findings = self.ledger.findings()
        flags = self.ledger.list_flags()
        reviewed: set[str] = set()
        open_findings: dict[str, list[dict[str, Any]]] = {}
        # One rating per edition and aspect: the operator's outranks an AI's, then the latest wins.
        # The concept rating is `ratings.overall`; a facet's rating is `ratings[facet]`.
        rated: dict[str, dict[str, tuple[bool, str, Any, str]]] = {}
        operator_actors = self.ledger.operator_actors
        for item in findings:
            edition_id = str(item.get("edition_id") or "")
            # Any operator message ends the wait, as does any message carrying a verdict or a rating.
            if item.get("actor") in operator_actors or item.get("decision") or item.get("ratings"):
                reviewed.add(edition_id)
            if not self.ledger.is_closed(item):
                open_findings.setdefault(edition_id, []).append(item)
            assessor = str(item.get("assessor") or self.ledger.assessor(item))
            rank = (assessor == ASSESSOR_OPERATOR, str(item.get("updated_at") or ""))
            bucket = rated.setdefault(edition_id, {})
            for aspect, score in item["ratings"].items():
                previous = bucket.get(aspect)
                if previous is None or rank >= previous[:2]:
                    bucket[aspect] = (*rank, score, assessor)
        edition_ratings = {
            edition_id: {aspect: {"value": entry[2], "assessor": entry[3]} for aspect, entry in bucket.items()}
            for edition_id, bucket in rated.items()
        }
        ratings = {edition_id: bucket[OVERALL]["value"] for edition_id, bucket in edition_ratings.items() if OVERALL in bucket}
        facet_ratings = {f"{edition_id}|{aspect}": entry["value"] for edition_id, bucket in edition_ratings.items()
                         for aspect, entry in bucket.items() if aspect != OVERALL}
        open_flags: dict[str, list[dict[str, Any]]] = {}
        for flag in flags:
            if not self.ledger.is_flag_closed(flag):
                open_flags.setdefault(str(flag.get("edition_id") or ""), []).append(flag)
        return {
            "rows": rows, "snapshots": snapshots, "reviewed": reviewed, "open_findings": open_findings,
            "open_flags": open_flags, "ratings": ratings, "facet_ratings": facet_ratings,
            "edition_ratings": edition_ratings,
        }

    def _edition_facts(self, row: dict[str, Any], inputs: dict[str, Any]) -> dict[str, Any]:
        edition_id = str(row.get("edition_id"))
        snapshot: dict[str, Any] = inputs["snapshots"].get(edition_id) or {}

        def section(parent: dict[str, Any], name: str) -> dict[str, Any]:
            value = parent.get(name)
            return value if isinstance(value, dict) else {}

        book = section(snapshot, "book")
        deliverable = section(section(snapshot, "evidence"), "deliverable")
        proof = self._proofs().get(edition_id)
        page_count = book.get("page_count")
        if not isinstance(page_count, int) and proof:
            page_count = proof.get("page_count") if isinstance(proof.get("page_count"), int) else None
        return {
            "subtitle": book.get("subtitle") or None,
            "page_count": page_count if isinstance(page_count, int) else None,
            "updated_at": _newest([(proof or {}).get("updated_at"), deliverable.get("at")]),
        }

    def _group(self, inputs: dict[str, Any]) -> dict[str, list[dict[str, Any]]]:
        grouped: dict[str, list[dict[str, Any]]] = {}
        for row in inputs["rows"]:
            title = str(row.get("title") or "")
            key = slug_key(concept_base_title(title) or str(row.get("book_key") or "").strip() or title)
            if not key:
                key = f"untitled-{str(row.get('edition_id'))[:12]}"
            if not row.get("book_type"):
                row["book_type"] = self.config.get("legacy_book_types", {}).get(key)
            grouped.setdefault(key, []).append(row)
        return grouped

    def _is_other(self, row: dict[str, Any], featured: dict[str, Any]) -> bool:
        if row.get("fixed_pdf") or row.get("edition_id") == featured.get("edition_id"):
            return False
        if str(row.get("edition_id")) in self._proofs():
            return bool(row.get("template_id") and featured.get("template_id")
                        and row.get("template_id") != featured.get("template_id"))
        return not (row.get("audit_passed") is True and not is_publisher_copy(row))

    def _concept(self, key: str, rows: list[dict[str, Any]], inputs: dict[str, Any],
                 concept_record: dict[str, Any] | None, book: dict[str, Any] | None) -> dict[str, Any]:
        proofs = self._proofs()
        ordered = newest_first(rows)
        proof_rows = [row for row in ordered if str(row.get("edition_id")) in proofs]
        audited = [row for row in ordered
                   if row.get("audit_passed") is True and row.get("template_id") and not is_publisher_copy(row)]
        requests = [row for row in ordered if row.get("fixed_pdf") and row.get("review_requested")]
        featured = (requests[:1] or proof_rows[:1] or audited[:1] or [row for row in ordered if row.get("is_latest")][:1] or ordered)[0]
        featured_id = str(featured["edition_id"])
        has_proof = bool(proof_rows)
        reviewable = bool(requests) or has_proof or bool(audited)
        preferred = (concept_record or {}).get("preferred_cover")
        cover_edition = featured_id if self._proof_covers(featured_id) else next(
            (str(row["edition_id"]) for row in proof_rows if self._proof_covers(str(row["edition_id"]))), None)
        thumbnail = self.resolve_cover(cover_edition, preferred) if cover_edition else None
        # A bound cover belongs to its PDF. Only carry a preference to a matching
        # direction in the featured interior, never change the review target.
        preview_id = None
        if featured.get("cover_group"):
            thumbnail = None
            preview_id = next((row["edition_id"] for row in ordered
                               if row.get("cover_group") == featured["cover_group"]
                               and row.get("cover_slug") == (preferred or {}).get("cover_slug")), featured_id)
        facts = {str(row["edition_id"]): self._edition_facts(row, inputs) for row in ordered}
        review = self._review(featured, reviewable, inputs)
        brief = self.config.get("production_briefs", {}).get(key)
        return {
            "key": key,
            "title": concept_base_title(str(featured.get("title") or "")) or key,
            "subtitle": facts[featured_id]["subtitle"],
            "book_type": featured.get("book_type") or None,
            "template_id": featured.get("template_id") or None,
            "stage": "book" if self._on_shelf(book) else ("concept" if brief or book else "showcase"),
            "production_brief": brief,
            "featured_edition_id": featured_id,
            "featured_version": featured.get("version"),
            "version_count": len(ordered),
            "edition_ids": [str(row["edition_id"]) for row in ordered],
            "page_count": facts[featured_id]["page_count"],
            "updated_at": _newest([value["updated_at"] for value in facts.values()]),
            "has_proof": has_proof,
            "reviewable": reviewable,
            "audit_passed": featured.get("audit_passed"),
            "posture": featured.get("posture"),
            "thumbnail": thumbnail,
            "preview_edition_id": preview_id,
            "preferred_cover": preferred or None,
            "review": review,
            "_rows": ordered,
            "_facts": facts,
        }

    def _review(self, featured: dict[str, Any], reviewable: bool, inputs: dict[str, Any]) -> dict[str, Any]:
        edition_id = str(featured["edition_id"])
        open_items = inputs["open_findings"].get(edition_id, [])
        open_flags = inputs["open_flags"].get(edition_id, [])
        high = self.ledger.high_severities
        blockers = sum(1 for item in open_items if item.get("severity") in high)
        requested = bool(featured.get("review_requested"))
        awaiting = reviewable and requested and edition_id not in inputs["reviewed"]
        audit_failed = featured.get("audit_passed") is False
        attention = bool(open_items or open_flags or audit_failed)
        state = "awaiting" if awaiting else "attention" if attention else "reviewed" if reviewable else "none"
        facet_labels = {str(row["id"]): str(row.get("label") or row["id"]) for row in self.facets}
        reasons: list[str] = []
        if awaiting:
            reasons.append("Review requested")
        if audit_failed:
            reasons.append("Audit failed")
        if blockers:
            reasons.append(f"{blockers} open blocker{'s' if blockers != 1 else ''}")
        if len(open_items) - blockers:
            count = len(open_items) - blockers
            reasons.append(f"{count} open finding{'s' if count != 1 else ''}")
        for flag in open_flags:
            source = flag.get("source_edition_title") or "another edition"
            facet = " + ".join(facet_labels.get(str(value), str(value)) for value in flag["finding_facets"]) or "Other"
            reason = f"Flagged by feedback on {source} · {facet}"
            if reason not in reasons:
                reasons.append(reason)
        weights = self.priority
        priority = (
            (weights["requested"] if awaiting else 0)
            + (weights["audit_failed"] if audit_failed else 0)
            + weights["open_blocker"] * blockers
            + weights["open_finding"] * (len(open_items) - blockers)
            + weights["open_flag"] * len(open_flags)
        )
        facets = [{
            "id": str(row["id"]),
            "label": str(row.get("label") or row["id"]),
            # A facet the operator rated at or above the clear rating is filed under but is not open work.
            "open": sum(1 for item in open_items if row["id"] in self.ledger.concern_facets(item)),
            "flagged": sum(1 for flag in open_flags if row["id"] in flag["finding_facets"]),
            "rating": inputs["facet_ratings"].get(f"{edition_id}|{row['id']}"),
        } for row in self.facets]
        return {
            "state": state,
            "requested": requested,
            "open_findings": len(open_items),
            "open_flags": len(open_flags),
            "blockers": blockers,
            "rating": inputs["ratings"].get(edition_id),
            "priority": priority,
            "reasons": reasons,
            "facets": facets,
        }

    @staticmethod
    def _summary(concept: dict[str, Any]) -> dict[str, Any]:
        return {key: value for key, value in concept.items() if not key.startswith("_")}

    def _concepts(self) -> tuple[list[dict[str, Any]], dict[str, dict[str, Any]], dict[str, Any]]:
        inputs = self._inputs()
        records = self._concept_records()
        books = self._book_records()
        concepts = [self._concept(key, rows, inputs, records.get(key), books.get(key))
                    for key, rows in self._group(inputs).items()]
        concepts.sort(key=lambda item: (not item["has_proof"], item["title"].casefold(), item["key"]))
        return concepts, books, inputs

    # ----- concept reads -----
    def list_concepts(self) -> dict[str, Any]:
        concepts, books, _inputs = self._concepts()
        summaries = [self._summary(concept) for concept in concepts]
        return {
            "schema_version": SCHEMA_VERSION,
            "counts": {
                "concepts": sum(item["stage"] == "concept" for item in summaries),
                "showcases": sum(item["stage"] == "showcase" for item in summaries),
                "awaiting": sum(1 for item in summaries if item["review"]["state"] == "awaiting"),
                "attention": sum(1 for item in summaries if item["review"]["state"] == "attention"),
                "books": sum(1 for book in books.values() if self._on_shelf(book)),
            },
            "concepts": summaries,
        }

    def _find_concept(self, key: str) -> tuple[dict[str, Any], dict[str, Any] | None, dict[str, Any]]:
        _check_key(key)
        concepts, books, inputs = self._concepts()
        concept = next((item for item in concepts if item["key"] == key), None)
        if concept is None:
            raise _missing(f"unknown concept: {key}")
        return concept, books.get(key), inputs

    def show_concept(self, key: str) -> dict[str, Any]:
        concept, book, inputs = self._find_concept(key)
        return self._detail(concept, book, inputs)

    def _detail(self, concept: dict[str, Any], book: dict[str, Any] | None, inputs: dict[str, Any]) -> dict[str, Any]:
        featured_id = concept["featured_edition_id"]
        featured = next(row for row in concept["_rows"] if row["edition_id"] == featured_id)
        preferred = concept["preferred_cover"]
        versions = []
        for row in concept["_rows"]:
            edition_id = str(row["edition_id"])
            versions.append({
                "edition_id": edition_id,
                "version": row.get("version"),
                "label": row.get("title"),
                "template_id": row.get("template_id") or None,
                "book_type": row.get("book_type") or None,
                "kind": "other" if self._is_other(row, featured) else "primary",
                "is_featured": edition_id == featured_id,
                "page_count": concept["_facts"][edition_id]["page_count"],
                "cover_group": row.get("cover_group"),
                "cover_slug": row.get("cover_slug"),
                "interactive": companions.available(self.store_dir, edition_id),
                "pdf_only": inputs["snapshots"][edition_id].get("book", {}).get("schema") == FIXED_PDF,
                "is_latest": bool(row.get("is_latest")),
                "has_proof": edition_id in self._proofs(),
                "audit_passed": row.get("audit_passed"),
                "review_requested": bool(row.get("review_requested")),
                "posture": row.get("posture"),
                "rating": inputs["ratings"].get(edition_id),
                # Every rated aspect with who rated it, so a later version can be scored against this one.
                "ratings": inputs["edition_ratings"].get(edition_id, {}),
                "open_findings": len(inputs["open_findings"].get(edition_id, [])),
                "open_flags": len(inputs["open_flags"].get(edition_id, [])),
                "thumbnail": self.resolve_cover(edition_id, preferred),
                "covers": self._proof_covers(edition_id),
                "updated_at": concept["_facts"][edition_id]["updated_at"],
            })
        return {**self._summary(concept), "versions": versions,
                "book": self._book_detail(book) if book else None}

    # ----- concept writes -----
    def prefer_cover(self, key: str, payload: Any, *, actor: str) -> dict[str, Any]:
        body = _object(payload, {"edition_id", "cover_slug"}, "preferred cover")
        concept, _book, _inputs = self._find_concept(key)
        slug = body.get("cover_slug")
        choice: dict[str, Any] | None = None
        if slug is not None:
            edition_id = body.get("edition_id")
            if not isinstance(edition_id, str) or not EDITION_ID.fullmatch(edition_id):
                raise _invalid("edition_id must be a 64-character lowercase hexadecimal id")
            if not isinstance(slug, str) or not slug.strip():
                raise _invalid("cover_slug must be a non-empty string or null")
            if edition_id not in {row["edition_id"] for row in concept["_rows"]}:
                raise _rejected("edition does not belong to this concept")
            cover = next((item for item in self._proof_covers(edition_id) if item["cover_slug"] == slug), None)
            if cover is None:
                row = next(item for item in concept["_rows"] if item["edition_id"] == edition_id)
                if not row.get("cover_group") or row.get("cover_slug") != slug:
                    raise _rejected("the edition has no cover with that slug")
                cover = {"style_id": None}
            choice = {"style_id": cover["style_id"], "cover_slug": slug, "edition_id": edition_id, "chosen_at": _now()}
        with self._write_lock():
            record = self._concept_record(key)
            record["preferred_cover"] = choice
            history = list(record.get("history") or [])
            history.append({"at": _now(), "actor": actor, "action": "preferred_cover" if choice else "preferred_cover_cleared",
                            "detail": f"{choice['style_id'] or choice['cover_slug']} on {choice['edition_id']}" if choice else ""})
            record["history"] = history
            _atomic_write(self._concept_path(key), record)
        return self.show_concept(key)

    def complete(self, key: str, payload: Any, *, actor: str) -> dict[str, Any]:
        body = _object(payload, {"edition_id", "note"}, "completion")
        edition_id = body.get("edition_id")
        if not isinstance(edition_id, str) or not EDITION_ID.fullmatch(edition_id):
            raise _invalid("edition_id must be a 64-character lowercase hexadecimal id")
        note = _check_text(body.get("note"), self.limits["note_chars"], "note") or ""
        concept, _book, _inputs = self._find_concept(key)
        if concept["stage"] == "showcase":
            raise _rejected("Register a production brief before completing a library example")
        row = next((item for item in concept["_rows"] if item["edition_id"] == edition_id), None)
        if row is None:
            raise _rejected("edition does not belong to this concept")
        facts = concept["_facts"][edition_id]
        now = _now()
        with self._write_lock():
            book = self._book_record(key)
            active = [item for item in (book or {}).get("approvals") or [] if not item.get("withdrawn_at")]
            if book and self._on_shelf(book) and [item.get("edition_id") for item in active] == [edition_id]:
                return self.show_concept(key)
            if book is None:
                book = {"schema": BOOK_SCHEMA, "key": key, "concept_key": key, "category": None, "note": "",
                        "listings": [], "analytics_sources": [], "approvals": [], "history": []}
            history = list(book.get("history") or [])
            for approval in active:
                approval["withdrawn_at"] = now
                approval["withdrawn_note"] = "Superseded by completion at another edition"
                history.append({"at": now, "actor": actor, "action": "approval_withdrawn",
                                "detail": f"{approval.get('version')} ({approval.get('edition_id')})"})
            approvals = list(book.get("approvals") or [])
            approvals.append({"id": uuid4().hex, "edition_id": edition_id, "version": row.get("version"),
                              "title": row.get("title"), "at": now, "actor": actor, "note": note,
                              "withdrawn_at": None})
            if not self._on_shelf(book):
                book["lifecycle"] = self.initial_lifecycle
            book.update({
                "edition_id": edition_id,
                "completed_at": now,
                "approvals": approvals,
                "edition": {
                    "title": concept_base_title(str(row.get("title") or "")) or concept["title"],
                    "label": row.get("title"),
                    "subtitle": facts["subtitle"],
                    "version": row.get("version"),
                    "book_type": row.get("book_type") or None,
                    "template_id": row.get("template_id") or None,
                    "page_count": facts["page_count"],
                },
            })
            history.append({"at": now, "actor": actor, "action": "completed",
                            "detail": f"{row.get('version')} ({edition_id})" + (f": {note}" if note else "")})
            book["history"] = history
            _atomic_write(self._book_path(key), book)
        return self.show_concept(key)

    def reopen(self, key: str, payload: Any, *, actor: str) -> dict[str, Any]:
        body = _object(payload if payload is not None else {}, {"note"}, "reopen")
        note = _check_text(body.get("note"), self.limits["note_chars"], "note") or ""
        self._find_concept(key)
        now = _now()
        with self._write_lock():
            book = self._book_record(key)
            if not self._on_shelf(book):
                raise _rejected("this concept is not a book; complete it first")
            assert book is not None
            history = list(book.get("history") or [])
            for approval in book.get("approvals") or []:
                if not approval.get("withdrawn_at"):
                    approval["withdrawn_at"] = now
                    approval["withdrawn_note"] = note or "Reopened as a concept"
            previous = book.get("lifecycle")
            book["lifecycle"] = self.reopened_lifecycle
            history.append({"at": now, "actor": actor, "action": "reopened",
                            "detail": f"{previous} → {self.reopened_lifecycle}" + (f": {note}" if note else "")})
            book["history"] = history
            _atomic_write(self._book_path(key), book)
        return self.show_concept(key)

    # ----- books -----
    def _require_book(self, key: str) -> dict[str, Any]:
        book = self._book_record(_check_key(key))
        if book is None:
            raise _missing(f"unknown book: {key}")
        return book

    def _book_events(self, book: dict[str, Any]) -> list[dict[str, Any]]:
        editions = list(dict.fromkeys(str(item.get("edition_id")) for item in book.get("approvals") or []
                                      if EDITION_ID.fullmatch(str(item.get("edition_id")))))
        rows: list[dict[str, Any]] = []
        for edition_id in editions:
            for event in releases.edition_events(self.store_dir, edition_id):
                amount = event.get("amount")
                try:
                    amount = float(amount) if amount not in (None, "") else None
                except (TypeError, ValueError):
                    amount = None
                quantity = event.get("quantity")
                rows.append({
                    "id": event.get("id"), "edition_id": edition_id, "kind": event.get("kind"),
                    "at": event.get("at"), "channel": event.get("channel"),
                    "quantity": quantity if isinstance(quantity, int) and not isinstance(quantity, bool) else None,
                    "amount": amount, "currency": event.get("currency"),
                    "note": event.get("note") or "", "evidence": event.get("evidence"),
                    "url": event.get("url"), "origin": event.get("origin"),
                    "evidence_label": event.get("evidence_label"), "recorded_at": event.get("recorded_at"),
                })
        rows.sort(key=lambda row: (_stamp(row.get("at")) or datetime.min.replace(tzinfo=timezone.utc),
                                   str(row.get("recorded_at") or "")), reverse=True)
        return rows

    def _metrics(self, events: list[dict[str, Any]]) -> dict[str, Any]:
        totals: dict[str, float] = {"units": 0, "reviews": 0}
        money: dict[str, dict[str, float]] = {}
        labels: set[str] = set()
        for event in events:
            counts = (self.event_kinds.get(str(event.get("kind"))) or {}).get("counts") or []
            counted = False
            for rule in counts:
                metric, source = rule.get("metric"), rule.get("from")
                if source == "amount":
                    if event.get("amount") is None:
                        continue
                    bucket = money.setdefault(str(metric), {})
                    currency = str(event.get("currency") or "")
                    bucket[currency] = bucket.get(currency, 0.0) + float(event["amount"])
                    counted = True
                elif source == "quantity":
                    if event.get("quantity") is None:
                        continue
                    totals[str(metric)] = totals.get(str(metric), 0) + int(event["quantity"])
                    counted = True
                elif source == "one":
                    totals[str(metric)] = totals.get(str(metric), 0) + 1
                    counted = True
            if counted:
                labels.add(str(event.get("evidence_label") or "recorded"))

        def money_metric(metric: str) -> dict[str, Any]:
            bucket = money.get(metric) or {}
            if not bucket:
                return {"amount": 0, "currency": None, "by_currency": {}}
            by_currency = {currency or "unknown": round(value, 2) for currency, value in sorted(bucket.items())}
            if len(bucket) == 1:
                currency, value = next(iter(bucket.items()))
                return {"amount": round(value, 2), "currency": currency or None, "by_currency": by_currency}
            return {"amount": None, "currency": None, "by_currency": by_currency}

        evidence = "none" if not labels else "imported" if labels == {"imported"} else "recorded"
        return {
            "units": int(totals.get("units", 0)),
            "revenue": money_metric("revenue"),
            "royalties": money_metric("royalties"),
            "reviews": int(totals.get("reviews", 0)),
            "last_event_at": _newest([event.get("at") for event in events]),
            "evidence": evidence,
        }

    def _book_summary(self, book: dict[str, Any], events: list[dict[str, Any]] | None = None) -> dict[str, Any]:
        edition = book.get("edition") or {}
        preferred = self._concept_record(book["key"]).get("preferred_cover")
        listings = [item for item in book.get("listings") or [] if isinstance(item, dict)]
        primary = listings[0] if listings else None
        completed = _stamp(book.get("completed_at"))
        return {
            "key": book["key"],
            "title": edition.get("title") or book["key"],
            "subtitle": edition.get("subtitle"),
            "book_type": edition.get("book_type"),
            "template_id": edition.get("template_id"),
            "edition_id": book.get("edition_id"),
            "version": edition.get("version"),
            "page_count": edition.get("page_count"),
            "completed_at": book.get("completed_at"),
            "completed_year": completed.year if completed else None,
            "lifecycle": book.get("lifecycle"),
            "category": book.get("category"),
            "cover": self.resolve_cover(str(book.get("edition_id")), preferred),
            "listing_count": len(listings),
            "primary_listing": {key: primary.get(key) for key in ("id", "channel", "label", "url")} if primary else None,
            "metrics": self._metrics(events if events is not None else self._book_events(book)),
        }

    def _book_detail(self, book: dict[str, Any], catalog: dict[str, Any] | None = None) -> dict[str, Any]:
        events = self._book_events(book)
        edition_id = str(book.get("edition_id"))
        manifest = _read_json(self.store_dir / edition_id / ".edition.json") if EDITION_ID.fullmatch(edition_id) else None
        files = None
        if isinstance(manifest, dict):
            names = manifest.get("files") if isinstance(manifest.get("files"), dict) else manifest.get("files_sha256")
            names = list(names) if isinstance(names, dict) else []
            proof = self._proofs().get(edition_id)
            files = {
                "interactive": companions.available(self.store_dir, edition_id),
                "pdf": any(str(name).endswith(".pdf") for name in names),
                "epub": any(str(name).endswith(".epub") for name in names),
                "whole_book": bool(proof and proof.get("whole_book_asset")) if proof else None,
            }
        release = releases.edition_release_state(self.store_dir, edition_id, catalog) if EDITION_ID.fullmatch(edition_id) else None
        return {
            **self._book_summary(book, events),
            "concept_key": book.get("concept_key") or book["key"],
            "note": book.get("note") or "",
            "listings": list(book.get("listings") or []),
            "analytics_sources": list(book.get("analytics_sources") or []),
            "events": events,
            "files": files or {"pdf": None, "epub": None, "whole_book": None},
            "release": release or {"production_ready": None, "packet_prepared": None, "quality_status": None},
            "history": list(book.get("history") or []),
        }

    def list_books(self) -> dict[str, Any]:
        books = self._book_records()
        shelf = [self._book_summary(book) for book in books.values() if self._on_shelf(book)]
        shelf.sort(key=lambda item: (str(item.get("title") or "").casefold(), item["key"]))
        by_lifecycle = {row["id"]: 0 for row in self.config["lifecycle"]}
        for book in books.values():
            lifecycle = str(book.get("lifecycle"))
            by_lifecycle[lifecycle] = by_lifecycle.get(lifecycle, 0) + 1
        return {"schema_version": SCHEMA_VERSION, "counts": {"books": len(shelf), "by_lifecycle": by_lifecycle},
                "books": shelf}

    def show_book(self, key: str) -> dict[str, Any]:
        return self._book_detail(self._require_book(key), build_catalog(self.store_dir))

    def _mutate_book(self, key: str, change: Callable[[dict[str, Any], list[dict[str, Any]], str], None]) -> dict[str, Any]:
        with self._write_lock():
            book = self._require_book(key)
            history = list(book.get("history") or [])
            change(book, history, _now())
            book["history"] = history
            _atomic_write(self._book_path(key), book)
        return self.show_book(key)

    def _has_listing_url(self, book: dict[str, Any]) -> bool:
        return any(isinstance(item, dict) and item.get("url") for item in book.get("listings") or [])

    def update_book(self, key: str, payload: Any, *, actor: str) -> dict[str, Any]:
        body = _object(payload, {"lifecycle", "category", "note"}, "book patch")
        if not body:
            raise _invalid("book patch needs at least one of lifecycle, category, note")
        changes: dict[str, Any] = {}
        if "lifecycle" in body:
            if not isinstance(body["lifecycle"], str):
                raise _invalid("lifecycle must be a string id")
            changes["lifecycle"] = body["lifecycle"]
        if "category" in body:
            changes["category"] = _check_text(body["category"], self.limits["category_chars"], "category")
        if "note" in body:
            changes["note"] = _check_text(body["note"], self.limits["note_chars"], "note") or ""

        def change(book: dict[str, Any], history: list[dict[str, Any]], now: str) -> None:
            if "lifecycle" in changes and changes["lifecycle"] != book.get("lifecycle"):
                target = self.lifecycle.get(changes["lifecycle"])
                if target is None:
                    raise _rejected(f"lifecycle must be one of: {', '.join(self.lifecycle)}")
                if not target.get("operator_settable"):
                    raise _rejected(f"lifecycle {target['id']} is set by the system, not by a patch")
                if not self._on_shelf(book):
                    raise _rejected("this book was reopened; complete the concept again before changing its lifecycle")
                if target.get("requires_listing") and not self._has_listing_url(book):
                    raise _rejected(f"lifecycle {target['id']} requires at least one listing with a URL")
                history.append({"at": now, "actor": actor, "action": "lifecycle_changed",
                                "detail": f"{book.get('lifecycle')} → {target['id']}"})
                book["lifecycle"] = target["id"]
            if "category" in changes and changes["category"] != book.get("category"):
                history.append({"at": now, "actor": actor, "action": "category_changed",
                                "detail": f"{book.get('category') or '—'} → {changes['category'] or '—'}"})
                book["category"] = changes["category"]
            if "note" in changes and changes["note"] != (book.get("note") or ""):
                history.append({"at": now, "actor": actor, "action": "note_changed", "detail": ""})
                book["note"] = changes["note"]

        return self._mutate_book(key, change)

    def _channel(self, value: Any, *, required: bool) -> str | None:
        if value is None and not required:
            return None
        if not isinstance(value, str):
            raise _invalid("channel must be a string id")
        if value not in self.channels:
            raise _rejected(f"channel must be one of: {', '.join(self.channels)}")
        return value

    def add_listing(self, key: str, payload: Any, *, actor: str) -> dict[str, Any]:
        body = _object(payload, {"channel", "url", "label", "published_at"}, "listing")
        url = _check_url(body.get("url"), self.limits["url_chars"], "url")
        label = _check_text(body.get("label"), self.limits["label_chars"], "label")
        published_at = _check_time(body.get("published_at"), "published_at")
        channel = self._channel(body.get("channel"), required=True)

        def change(book: dict[str, Any], history: list[dict[str, Any]], now: str) -> None:
            listings = list(book.get("listings") or [])
            if len(listings) >= self.limits["listings"]:
                raise _rejected(f"a book holds at most {self.limits['listings']} listings")
            listing = {"id": uuid4().hex, "channel": channel, "label": label, "url": url,
                       "published_at": published_at, "added_at": now}
            listings.append(listing)
            book["listings"] = listings
            history.append({"at": now, "actor": actor, "action": "listing_added",
                            "detail": f"{self.channels[str(channel)].get('label', channel)}: {url}"})

        return self._mutate_book(key, change)

    def remove_listing(self, key: str, listing_id: str, *, actor: str) -> dict[str, Any]:
        if not ITEM_ID.fullmatch(listing_id):
            raise _missing("unknown listing")

        def change(book: dict[str, Any], history: list[dict[str, Any]], now: str) -> None:
            listings = list(book.get("listings") or [])
            removed = next((item for item in listings if item.get("id") == listing_id), None)
            if removed is None:
                raise _missing("unknown listing")
            remaining = [item for item in listings if item.get("id") != listing_id]
            lifecycle = self.lifecycle.get(str(book.get("lifecycle"))) or {}
            if lifecycle.get("requires_listing") and not any(item.get("url") for item in remaining):
                raise _rejected(f"lifecycle {lifecycle.get('id')} requires at least one listing with a URL; "
                                "change the lifecycle before removing the last listing")
            book["listings"] = remaining
            history.append({"at": now, "actor": actor, "action": "listing_removed",
                            "detail": f"{removed.get('channel')}: {removed.get('url')}"})

        return self._mutate_book(key, change)

    def add_source(self, key: str, payload: Any, *, actor: str) -> dict[str, Any]:
        body = _object(payload, {"kind", "channel", "label", "url"}, "analytics source")
        label = _check_text(body.get("label"), self.limits["label_chars"], "label", required=True)
        url = _check_url(body["url"], self.limits["url_chars"], "url") if body.get("url") is not None else None
        kind = body.get("kind")
        if not isinstance(kind, str):
            raise _invalid("kind must be a string id")
        source_kind = self.source_kinds.get(kind)
        if source_kind is None:
            raise _rejected(f"kind must be one of: {', '.join(self.source_kinds)}")
        if not source_kind.get("implemented"):
            raise _rejected(f"analytics source kind {kind} is not implemented yet; use one of: "
                            + ", ".join(item for item, row in self.source_kinds.items() if row.get("implemented")))
        channel = self._channel(body.get("channel"), required=False)

        def change(book: dict[str, Any], history: list[dict[str, Any]], now: str) -> None:
            sources = list(book.get("analytics_sources") or [])
            if len(sources) >= self.limits["analytics_sources"]:
                raise _rejected(f"a book holds at most {self.limits['analytics_sources']} analytics sources")
            sources.append({"id": uuid4().hex, "kind": kind, "channel": channel, "label": label, "url": url,
                            "status": source_kind.get("status") or kind, "added_at": now, "last_import_at": None})
            book["analytics_sources"] = sources
            history.append({"at": now, "actor": actor, "action": "source_added", "detail": f"{kind}: {label}"})

        return self._mutate_book(key, change)

    def remove_source(self, key: str, source_id: str, *, actor: str) -> dict[str, Any]:
        if not ITEM_ID.fullmatch(source_id):
            raise _missing("unknown analytics source")

        def change(book: dict[str, Any], history: list[dict[str, Any]], now: str) -> None:
            sources = list(book.get("analytics_sources") or [])
            removed = next((item for item in sources if item.get("id") == source_id), None)
            if removed is None:
                raise _missing("unknown analytics source")
            book["analytics_sources"] = [item for item in sources if item.get("id") != source_id]
            history.append({"at": now, "actor": actor, "action": "source_removed",
                            "detail": f"{removed.get('kind')}: {removed.get('label')}"})

        return self._mutate_book(key, change)

    def record_event(self, key: str, payload: Any, *, actor: str) -> dict[str, Any]:
        body = _object(payload, {"kind", "at", "channel", "quantity", "amount", "currency", "note", "evidence", "url"}, "event")
        kind = body.get("kind")
        if not isinstance(kind, str):
            raise _invalid("kind must be a string id")
        if kind not in self.event_kinds:
            raise _rejected(f"kind must be one of: {', '.join(self.event_kinds)}")
        event: dict[str, Any] = {"kind": kind}
        event["at"] = _check_time(body.get("at"), "at")
        event["channel"] = self._channel(body.get("channel"), required=False)
        event["note"] = _check_text(body.get("note"), self.limits["note_chars"], "note")
        event["evidence"] = _check_text(body.get("evidence"), self.limits["url_chars"], "evidence")
        if body.get("url") is not None:
            event["url"] = _check_url(body["url"], self.limits["url_chars"], "url")
        quantity = body.get("quantity")
        if quantity is not None and (isinstance(quantity, bool) or not isinstance(quantity, int) or quantity < 0):
            raise _invalid("quantity must be a non-negative integer")
        event["quantity"] = quantity
        amount = body.get("amount")
        if amount is not None and (isinstance(amount, bool) or not isinstance(amount, (int, float))):
            raise _invalid("amount must be a number")
        event["amount"] = amount
        currency = body.get("currency")
        if currency is not None and (not isinstance(currency, str) or not re.fullmatch(r"[A-Za-z]{3}", currency.strip())):
            raise _invalid("currency must be a three-letter ISO 4217 code")
        event["currency"] = currency.strip().upper() if isinstance(currency, str) else None
        if amount is not None and event["currency"] is None:
            raise _invalid("amount needs a currency")
        event = {name: value for name, value in event.items() if value is not None}

        with self._write_lock():
            book = self._require_book(key)
            if not self._on_shelf(book):
                raise _rejected("this book was reopened; complete the concept again before recording events")
            edition_id = str(book.get("edition_id"))
            try:
                if not (self.store_dir / "releases" / edition_id / "release.json").is_file():
                    releases.prepare(self.store_dir, edition_id)
                row = releases.record_event(self.store_dir, edition_id, event, origin="operator")
            except ValueError as error:
                raise _rejected(str(error)) from None
            history = list(book.get("history") or [])
            history.append({"at": _now(), "actor": actor, "action": "event_recorded",
                            "detail": f"{row['kind']} at {row['at']}"})
            book["history"] = history
            _atomic_write(self._book_path(key), book)
        return self.show_book(key)

    # ----- vocabulary -----
    def _grouping(self, row: dict[str, Any], books: list[dict[str, Any]]) -> dict[str, Any]:
        """Resolve a configured grouping into its known values (display order) and labels."""
        source = row["values_from"]
        order: list[str]
        labels: dict[str, str]
        if source == "lifecycle":
            shelf = [item for item in self.config["lifecycle"] if item.get("on_shelf")]
            order = [item["id"] for item in shelf]
            labels = {item["id"]: str(item.get("label") or item["id"]) for item in shelf}
        elif source == "book_types":
            types = {str(item["book_type"]) for item in self.ledger.snapshot_index()["snapshots"] if item.get("book_type")}
            types |= {str((book.get("edition") or {}).get("book_type")) for book in books
                      if (book.get("edition") or {}).get("book_type")}
            labels = {value: humanise(value) for value in types}
            order = sorted(types, key=lambda value: labels[value].casefold())
        elif source == "book_categories":
            categories = {str(book["category"]) for book in books if book.get("category")}
            order = sorted(categories, key=str.casefold)
            labels = {value: value for value in order}
        else:
            years = {stamp.year for book in books if (stamp := _stamp(book.get("completed_at")))}
            order = [str(year) for year in sorted(years, reverse=True)]
            labels = {value: value for value in order}
        return {"id": row["id"], "label": row.get("label") or row["id"], "field": row["field"],
                "order": order, "labels": labels}

    def config_payload(self) -> dict[str, Any]:
        books = [book for book in self._book_records().values() if self._on_shelf(book)]
        return {
            "schema_version": SCHEMA_VERSION,
            "lifecycle": self.config["lifecycle"],
            "channels": self.config["channels"],
            "source_kinds": self.config["source_kinds"],
            "event_kinds": self.config["event_kinds"],
            "groupings": [self._grouping(row, books) for row in self.config["groupings"]],
            "default_grouping": self.config.get("default_grouping"),
            "limits": self.limits,
        }


def _stdin_json() -> Any:
    raw = sys.stdin.read()
    if not raw.strip():
        return None
    try:
        return json.loads(raw)
    except json.JSONDecodeError:
        raise _invalid("request body must be JSON") from None


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--portfolio-dir", type=Path, required=True)
    parser.add_argument("--store-dir", type=Path, required=True)
    parser.add_argument("--quality-dir", type=Path, required=True)
    parser.add_argument("--proofs-dir", type=Path, required=True)
    parser.add_argument("--actor", default="local")
    commands = parser.add_subparsers(dest="command", required=True)
    commands.add_parser("config", help="show the portfolio vocabulary")
    commands.add_parser("concepts", help="list concepts")
    commands.add_parser("books", help="list books on the shelf")
    for name in ("concept", "book", "prefer-cover", "complete", "reopen", "update-book",
                 "add-listing", "add-source", "record-event"):
        commands.add_parser(name).add_argument("key")
    for name in ("remove-listing", "remove-source"):
        sub = commands.add_parser(name)
        sub.add_argument("key")
        sub.add_argument("item_id")
    args = parser.parse_args(argv)
    try:
        portfolio = Portfolio(args.portfolio_dir, args.store_dir, args.quality_dir, args.proofs_dir)
        actor = str(args.actor)
        readers: dict[str, Callable[[], dict[str, Any]]] = {
            "config": portfolio.config_payload,
            "concepts": portfolio.list_concepts,
            "books": portfolio.list_books,
        }
        if args.command in readers:
            result = readers[args.command]()
        elif args.command == "concept":
            result = portfolio.show_concept(args.key)
        elif args.command == "book":
            result = portfolio.show_book(args.key)
        elif args.command == "remove-listing":
            result = portfolio.remove_listing(args.key, args.item_id, actor=actor)
        elif args.command == "remove-source":
            result = portfolio.remove_source(args.key, args.item_id, actor=actor)
        else:
            writers = {
                "prefer-cover": portfolio.prefer_cover, "complete": portfolio.complete, "reopen": portfolio.reopen,
                "update-book": portfolio.update_book, "add-listing": portfolio.add_listing,
                "add-source": portfolio.add_source, "record-event": portfolio.record_event,
            }
            result = writers[args.command](args.key, _stdin_json(), actor=actor)
    except PortfolioError as error:
        print(str(error), file=sys.stderr)
        return error.exit_code
    print(json.dumps(result, sort_keys=True, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
