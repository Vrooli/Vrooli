"""Durable book quality ledger: production snapshots, structured review and propagation.

Book Studio owns this domain under the `quality` data store. It keeps immutable
production snapshots per retained edition, append-only-structured review
findings with quality facets and root causes, propagation candidates derived
from shared production features, and evidence-backed trust summaries. There is
no hidden feedback file: the offline review export can be imported into the
same records so the operator's existing workflow converges on one store.
"""
from __future__ import annotations

import argparse
from contextlib import contextmanager
from datetime import datetime, timezone
import fcntl
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import sys
import tempfile
from typing import Any, Iterator
import unicodedata
from uuid import uuid4

from .cover_references import book_references, web_references
from . import deliverables
from .editions import FIXED_PDF, FileEditionRepository, digest
from .snapshot import (
    EDITION_ID,
    build_snapshot,
    load_quality_config,
    summary as snapshot_summary,
    canonical_digest,
    default_quality_dir,
    default_store_dir,
    write_snapshot,
    skill_key,
)

FINDING_ID = re.compile(r"^[0-9a-f]{32}$")
FLAG_ID = FINDING_ID
ATTACHMENT_ID = FINDING_ID
MARK_ID = re.compile(r"^[0-9a-f]{8}$")
FINDING_SCHEMA = "book-studio.quality-finding.v1"
FLAG_SCHEMA = "book-studio.quality-flag.v1"
TRUST_SCHEMA = "book-studio.quality-trust.v1"
ATTACHMENT_SCHEMA = "book-studio.quality-attachment.v1"
OVERALL = "overall"
# Who made an assessment. The operator's outranks an AI's wherever both exist.
ASSESSOR_OPERATOR = "operator"
ASSESSOR_AI = "ai"
VERDICT_SOURCE_KIND = "book-studio.quality-verdict"
# What a message says about the work. Only an author of the same kind (the operator, or an AI) changes these.
JUDGEMENT_FIELDS = ("statement", "decision", "ratings", "marks")
FALLBACK_FACET = "other"
# Mark fields that locate a part of the book; `scope` keeps these for older readers.
SCOPE_FIELDS = ("type", "cover", "spread", "page", "asset", "note")
# Worker exit statuses the HTTP layer maps to response codes.
EXIT_INVALID, EXIT_NOT_FOUND, EXIT_CONFLICT = 2, 3, 4


class QualityError(ValueError):
    """Invalid review/provenance request."""


class QualityNotFound(QualityError):
    """The named finding, flag or attachment does not exist."""


class QualityConflict(QualityError):
    """The request conflicts with ledger state (for example deleting a referenced attachment)."""


def _now() -> str:
    return datetime.now(timezone.utc).isoformat(timespec="seconds").replace("+00:00", "Z")


def _read_json(path: Path) -> Any:
    if not path.is_file():
        return None
    try:
        return json.loads(path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError):
        return None


def _dict(value: Any) -> dict[str, Any]:
    return value if isinstance(value, dict) else {}


def _list(value: Any) -> list[Any]:
    return value if isinstance(value, list) else []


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


def _id_set(items: list[Any]) -> set[str]:
    return {str(item.get("id")) for item in items if isinstance(item, dict) and item.get("id")}


def _normalise_evidence(value: Any) -> list[Any]:
    if value in (None, ""):
        return []
    if isinstance(value, str):
        return [value.strip()] if value.strip() else []
    if isinstance(value, list):
        return [item for item in value if item not in (None, "")]
    return [value]


def _legacy_mark_id(finding_id: Any, index: int) -> str:
    return hashlib.sha256(f"{finding_id}|mark|{index}".encode("utf-8")).hexdigest()[:8]


def scope_of(marks: list[Any]) -> dict[str, Any]:
    """The pre-marks `scope` view: the first mark without its region, or the whole edition."""
    first = next((mark for mark in marks if isinstance(mark, dict) and mark.get("type")), None)
    if first is None:
        return {"type": "edition"}
    return {key: first[key] for key in SCOPE_FIELDS if first.get(key) not in (None, "")}


def normal_finding(raw: dict[str, Any]) -> dict[str, Any]:
    """Read any stored finding in the current normal form.

    Findings written before feedback messages carried one `facet`, one `rating`
    and one `scope`. They are normalised on read so no migration step exists:
    `facets`/`facet`, `ratings`/`rating`, `marks`/`scope` and `attachments` are
    always present and consistent.
    """
    item = dict(raw)
    facets = [str(value) for value in _list(item.get("facets")) if isinstance(value, str) and value]
    if not facets:
        facet = item.get("facet")
        facets = [facet] if isinstance(facet, str) and facet else [FALLBACK_FACET]
    item["facets"] = list(dict.fromkeys(facets))
    item["facet"] = item["facets"][0]
    ratings = item.get("ratings")
    if not isinstance(ratings, dict):
        rating = item.get("rating")
        ratings = {OVERALL: rating} if isinstance(rating, int) and not isinstance(rating, bool) else {}
    item["ratings"] = {str(key): value for key, value in ratings.items()
                       if isinstance(value, int) and not isinstance(value, bool)}
    item["rating"] = item["ratings"].get(OVERALL)
    marks = item.get("marks")
    if not isinstance(marks, list):
        scope = _dict(item.get("scope"))
        marks = []
        if scope.get("type") not in (None, "", "edition"):
            marks = [{"id": _legacy_mark_id(item.get("id"), 0),
                      **{key: scope[key] for key in SCOPE_FIELDS if scope.get(key) not in (None, "")}}]
    item["marks"] = [mark for mark in marks if isinstance(mark, dict)]
    item["scope"] = scope_of(item["marks"])
    item["attachments"] = [entry for entry in _list(item.get("attachments")) if isinstance(entry, dict) and entry.get("id")]
    item.setdefault("statement", "")
    return item


def normal_flag(raw: dict[str, Any]) -> dict[str, Any]:
    """Flags written before multi-facet findings carry only `finding_facet`."""
    item = dict(raw)
    facets = [str(value) for value in _list(item.get("finding_facets")) if isinstance(value, str) and value]
    if not facets and isinstance(item.get("finding_facet"), str) and item["finding_facet"]:
        facets = [item["finding_facet"]]
    item["finding_facets"] = facets
    if facets:
        item["finding_facet"] = facets[0]
    return item


def sanitize_attachment_name(value: Any, *, limit: int = 200) -> str:
    """Base name only, no control or format characters, at most `limit` characters."""
    text = str(value or "").replace("\\", "/").rsplit("/", 1)[-1]
    text = "".join(char for char in text if unicodedata.category(char)[0] != "C")
    text = " ".join(text.split()).strip(" .")
    if len(text) > limit:
        stem, dot, ext = text.rpartition(".")
        if dot and 0 < len(ext) <= 16 and stem:
            text = stem[: limit - len(ext) - 1].rstrip() + "." + ext
        else:
            text = text[:limit]
    return text or "attachment"


_SIGNATURES: tuple[tuple[int, bytes, str], ...] = (
    (0, b"\x89PNG\r\n\x1a\n", "image/png"),
    (0, b"\xff\xd8\xff", "image/jpeg"),
    (0, b"GIF87a", "image/gif"),
    (0, b"GIF89a", "image/gif"),
    (0, b"%PDF-", "application/pdf"),
    (0, b"ID3", "audio/mpeg"),
    (0, b"OggS", "audio/ogg"),
    (0, b"fLaC", "audio/flac"),
    (0, b"\x1a\x45\xdf\xa3", "video/webm"),
    (0, b"BM", "image/bmp"),
)


def sniff_media_type(data: bytes, hint: str | None, text_types: set[str]) -> str:
    """Media type from the bytes; the client's claim is only used to name a text flavour.

    Script-capable markup (HTML, SVG, XML) is identified so it can be served as a
    download, never trusted from the client as something harmless.
    """
    claimed = str(hint or "").split(";", 1)[0].strip().casefold()
    head = data[:64]
    if head[:4] == b"RIFF" and len(head) >= 12:
        return {b"WEBP": "image/webp", b"WAVE": "audio/wav", b"AVI ": "video/x-msvideo"}.get(head[8:12], "application/octet-stream")
    if head[4:8] == b"ftyp":
        brand = head[8:12]
        if brand in {b"M4A ", b"M4B "}:
            return "audio/mp4"
        return "video/quicktime" if brand == b"qt  " else "video/mp4"
    if len(head) >= 2 and head[0] == 0xFF and head[1] & 0xE0 == 0xE0 and head[1] & 0x06:
        return "audio/mpeg"
    for offset, signature, media in _SIGNATURES:
        if head[offset:offset + len(signature)] == signature:
            return media
    if head[:4] == b"PK\x03\x04":
        return claimed if claimed.startswith("application/vnd.") or claimed.endswith("+zip") else "application/zip"
    sample = data[:8192]
    if b"\x00" in sample:
        return "application/octet-stream"
    try:
        text = sample.decode("utf-8")
    except UnicodeDecodeError as error:
        if error.start < len(sample) - 3:
            return "application/octet-stream"
        text = sample[: error.start].decode("utf-8")
    lowered = text.lstrip("\ufeff \t\r\n").casefold()
    if "<svg" in lowered[:4096]:
        return "image/svg+xml"
    if lowered.startswith(("<!doctype html", "<html", "<head", "<body", "<script", "<iframe")) or "<script" in lowered[:4096]:
        return "text/html"
    if lowered.startswith("<?xml"):
        return "application/xml"
    return claimed if claimed in text_types else "text/plain"


class QualityLedger:
    def __init__(self, root: Path, store_dir: Path | None = None, config_path: Path | None = None):
        self.root = Path(root).expanduser().resolve()
        self.store_dir = Path(store_dir or default_store_dir()).expanduser().resolve()
        self.config = load_quality_config(config_path)
        self.facets = _id_set(self.config.get("facets", []))
        self.kinds = _id_set(self.config.get("finding_kinds", []))
        self.severities = _id_set(self.config.get("severities", []))
        self.decisions = _id_set(self.config.get("decisions", []))
        self.statuses = _id_set(self.config.get("statuses", []))
        self.root_causes = _id_set(self.config.get("root_cause_classes", []))
        self.trust_policy = _dict(self.config.get("trust_policy"))
        self.check_policy = _dict(self.config.get("check_policy"))
        self.auto_flag = _dict(self.config.get("auto_flag"))
        self.flag_statuses = _id_set(_list(self.config.get("flag_statuses"))) or {
            "open", "acknowledged", "investigating", "resolved", "dismissed",
        }
        self.closed_flag_statuses = {
            str(item.get("id")) for item in _list(self.config.get("flag_statuses"))
            if isinstance(item, dict) and item.get("id") and item.get("closed") is True
        } or {"resolved", "dismissed"}
        self.propagation_config = _dict(self.config.get("propagation"))
        self.shared_entity_prefixes = _dict(self.config.get("shared_entity_prefixes"))
        self.closed_statuses = set(_list(self.trust_policy.get("closed_statuses"))) or {
            "fixed", "verified", "accepted", "wontfix", "duplicate",
        }
        self.high_severities = set(_list(self.trust_policy.get("high_severities"))) or {"blocker", "high"}
        self.calibrated_scales = set(_list(self.trust_policy.get("calibrated_scales"))) or {"operator-0-10"}
        # Feedback-message vocabulary and policy (config/quality.json).
        self.facet_order = [str(item["id"]) for item in _list(self.config.get("facets"))
                            if isinstance(item, dict) and item.get("id")]
        self.labels = {
            "facets": {str(item["id"]): str(item.get("short_label") or item.get("label") or item["id"])
                       for item in _list(self.config.get("facets")) if isinstance(item, dict) and item.get("id")},
            "decisions": {str(item["id"]): str(item.get("label") or item["id"])
                          for item in _list(self.config.get("decisions")) if isinstance(item, dict) and item.get("id")},
            "marks": {str(item["id"]): str(item.get("label") or item["id"])
                      for item in _list(self.config.get("mark_types")) if isinstance(item, dict) and item.get("id")},
        }
        aspects = _dict(self.config.get("rating_aspects"))
        overall = _dict(aspects.get("overall"))
        self.overall_label = str(overall.get("label") or "Overall")
        self.rating_range = (int(aspects.get("min", 0)), int(aspects.get("max", 10)))
        self.decision_defaults = {
            str(item["id"]): _dict(item.get("defaults"))
            for item in _list(self.config.get("decisions")) if isinstance(item, dict) and item.get("id")
        }
        self.finding_defaults = _dict(self.config.get("finding_defaults")) or {
            "kind": "defect", "severity": "medium", "status": "open",
        }
        self.mark_types = {
            str(item["id"]): [str(field) for field in _list(item.get("requires")) if field]
            for item in _list(self.config.get("mark_types")) if isinstance(item, dict) and item.get("id")
        }
        self.mark_facets = {str(key): str(value) for key, value in _dict(self.config.get("mark_facets")).items()
                            if isinstance(value, str) and value in self.facets}
        clear = self.auto_flag.get("clear_rating")
        self.clear_rating = clear if isinstance(clear, (int, float)) and not isinstance(clear, bool) else None
        feedback = _dict(self.config.get("feedback"))
        self.max_statement = int(feedback.get("max_statement", 6000))
        self.max_marks = int(feedback.get("max_marks", 24))
        self.max_attachments = int(feedback.get("max_attachments", 12))
        self.max_mark_note = int(feedback.get("max_mark_note", 200))
        self.operator_actors = {str(item) for item in _list(feedback.get("operator_actors")) if item}
        self.shared_record = _dict(self.config.get("shared_record"))
        self.attachment_policy = _dict(self.config.get("attachments"))
        self.max_attachment_bytes = int(self.attachment_policy.get("max_bytes", 25 << 20))
        self.max_attachment_name = int(self.attachment_policy.get("max_name_length", 200))
        self._snapshots_cache: list[dict[str, Any]] | None = None
        self._findings_cache: list[dict[str, Any]] | None = None
        self._flags_cache: list[dict[str, Any]] | None = None

    def _infer_facets(self, text: str) -> list[str]:
        """Every facet whose inference keywords appear in `text`, in order of first appearance."""
        lowered = text.casefold()
        first_seen: dict[str, int] = {}
        for rule in _list(self.config.get("facet_inference")):
            if not isinstance(rule, dict):
                continue
            facet = rule.get("facet")
            keywords = [str(item).casefold() for item in _list(rule.get("keywords")) if item]
            if not facet or facet not in self.facets or not keywords:
                continue
            hits = [position for position in (lowered.find(keyword) for keyword in keywords) if position >= 0]
            if hits and (facet not in first_seen or min(hits) < first_seen[facet]):
                first_seen[str(facet)] = min(hits)
        return sorted(first_seen, key=lambda facet: (first_seen[facet], self.facet_order.index(facet)
                                                       if facet in self.facet_order else len(self.facet_order)))

    def _derive_facets(self, marks: list[dict[str, Any]], ratings: dict[str, Any], statement: str) -> list[str]:
        """Facets implied by marks, then rated aspects in config order, then the text, then the fallback."""
        derived: list[str] = []
        for mark in marks:
            facet = self.mark_facets.get(str(mark.get("type")))
            if facet and facet not in derived:
                derived.append(facet)
        for facet in self.facet_order:
            if facet in ratings and facet not in derived:
                derived.append(facet)
        if not derived:
            derived = self._infer_facets(statement)
        return derived or [FALLBACK_FACET]

    def concern_facets(self, finding: dict[str, Any]) -> list[str]:
        """Facets that still carry concern: not rated at or above auto_flag.clear_rating."""
        ratings = _dict(finding.get("ratings"))
        facets = _list(finding.get("facets")) or [finding.get("facet") or FALLBACK_FACET]
        if self.clear_rating is None:
            return [str(facet) for facet in facets]
        return [str(facet) for facet in facets
                if not (isinstance(ratings.get(facet), int) and ratings[facet] >= self.clear_rating)]

    def is_closed(self, finding: dict[str, Any]) -> bool:
        return str(finding.get("status") or "open") in self.closed_statuses

    def is_flag_closed(self, flag: dict[str, Any]) -> bool:
        return str(flag.get("status") or "open") in self.closed_flag_statuses

    # ----- storage helpers -----
    def _snapshot_path(self, edition_id: str) -> Path:
        if not EDITION_ID.fullmatch(edition_id):
            raise QualityError("edition id must be 64-character hexadecimal")
        return self.root / "snapshots" / f"{edition_id}.json"

    def _findings_dir(self) -> Path:
        return self.root / "findings"

    def _finding_path(self, finding_id: str) -> Path:
        if not FINDING_ID.fullmatch(finding_id):
            raise QualityError("finding id must be 32-character hexadecimal")
        return self._findings_dir() / f"{finding_id}.json"

    def _flags_dir(self) -> Path:
        return self.root / "flags"

    def _flag_path(self, flag_id: str) -> Path:
        if not FLAG_ID.fullmatch(flag_id):
            raise QualityError("flag id must be 32-character hexadecimal")
        return self._flags_dir() / f"{flag_id}.json"

    @contextmanager
    def _write_lock(self) -> Iterator[None]:
        self.root.mkdir(parents=True, exist_ok=True, mode=0o700)
        lock_path = self.root / ".quality.lock"
        with lock_path.open("a+", encoding="utf-8") as lock:
            fcntl.flock(lock.fileno(), fcntl.LOCK_EX)
            try:
                yield
            finally:
                fcntl.flock(lock.fileno(), fcntl.LOCK_UN)

    # ----- snapshots -----
    def _credits_path(self, edition_id: str) -> Path:
        return self.root / "credits" / self._snapshot_path(edition_id).name

    def record_credits(self, edition_id: str, payload: dict[str, Any], *, actor: str) -> dict[str, Any]:
        """Record a complete, source-attributed production credit sheet outside the edition."""
        path = self._credits_path(edition_id)
        def text(value: Any, limit: int) -> str:
            if not isinstance(value, str) or not value.strip() or len(value) > limit or not value.isprintable():
                raise QualityError(f"credits require nonempty printable text up to {limit} characters")
            return value.strip()

        if set(payload) not in ({"source", "tasks"}, {"source", "tasks", "request_id", "applied_skills"}) or not isinstance(payload["tasks"], list) or not 1 <= len(payload["tasks"]) <= 64:
            raise QualityError("credits require source and 1–64 task entries")
        tasks = []
        for raw in payload["tasks"]:
            if not isinstance(raw, dict) or set(raw) != {"task", "agent", "execution", "model"}:
                raise QualityError("each credit needs task, agent, execution and model (null when unknown)")
            task = {key: text(raw[key], 160) for key in ("task", "agent", "execution")}
            model = None if raw["model"] is None else text(raw["model"], 160)
            if model and model.lower() in {"unknown", "none", "unspecified", "unrecorded", "n/a"}:
                raise QualityError("use null when the model is unknown")
            tasks.append({**task, "model": model})
        record = {"source": text(payload["source"], 512), "tasks": tasks}
        if "request_id" in payload:
            request_id = text(payload["request_id"], 64)
            if not EDITION_ID.fullmatch(request_id):
                raise QualityError("invalid request ID")
            request = _read_json(self.root / "requests" / (request_id + ".json"))
            applied = payload["applied_skills"]
            if not request or request.get("id") != request_id or not isinstance(applied, list) or any(
                    not isinstance(key, str) or key not in request["skills"] for key in applied):
                raise QualityError("credit only skills applied from a saved request")
            record.update(request_id=request_id, applied_skills=[
                {"id": key, "digest": request["skills"][key], "usage": "applied"} for key in sorted(set(applied))])
        with self._write_lock():
            FileEditionRepository(self.store_dir).verify(edition_id)
            snapshot = build_snapshot(self.store_dir, edition_id)
            if snapshot["book"]["schema"] != FIXED_PDF:
                raise QualityError("credits apply to retained PDF-only editions")
            current = _read_json(path) or {}
            if any(current.get(key) != record.get(key) for key in ("source", "tasks", "request_id", "applied_skills")):
                history = current.pop("history", [])
                if current:
                    history.append(current)
                current = {**record, "edition_id": edition_id, "recorded_by": actor, "recorded_at": _now(), "history": history}
                _atomic_write(path, current)
            self._save_snapshot(snapshot)
        self._snapshots_cache = None
        return snapshot["recipe"]["credits"]

    def _save_snapshot(self, snapshot: dict[str, Any]) -> bool:
        """Rejoin the credit sheet inside the ledger lock on every snapshot write."""
        credits = _read_json(self._credits_path(snapshot["edition_id"]))
        if credits:
            recipe = snapshot["recipe"]
            recipe["credits"] = {k: v for k, v in credits.items() if k != "history"}
            if credits.get("applied_skills"):
                skills = credits["applied_skills"]
                snapshot["guidance"].update(source="commission", skills=skills)
                snapshot["features"]["skills"] = [skill_key(skill) for skill in skills]
            tasks = credits["tasks"]
            recipe["models"] = sorted(set(recipe["models"]) | {t["model"] for t in tasks if t["model"]})
            snapshot["features"].update(models=recipe["models"],
                                        agents=sorted({t["agent"] for t in tasks}),
                                        executions=sorted({t["execution"] for t in tasks}))
            snapshot["unknowns"].extend(f"credits.model: {t['task']} has no verified model ID"
                                        for t in tasks if t["model"] is None)
            snapshot.pop("snapshot_id", None)
            snapshot.pop("content_sha256", None)
            snapshot["snapshot_id"] = snapshot["content_sha256"] = canonical_digest(snapshot)
        return write_snapshot(self.root, snapshot)[1]

    def capture_snapshot(self, edition_id: str, *, build_context: dict[str, Any] | None = None) -> dict[str, Any]:
        if isinstance(build_context, dict):
            posture = build_context.get("posture")
            if posture is not None and posture not in _dict(self.config.get("postures")):
                raise QualityError(f"posture must be one of: {', '.join(sorted(_dict(self.config.get('postures'))))}")
        snapshot = build_snapshot(self.store_dir, edition_id, build_context=build_context)
        with self._write_lock():
            self._save_snapshot(snapshot)
        self._snapshots_cache = None
        return snapshot

    def sync(self) -> dict[str, Any]:
        rows: list[dict[str, Any]] = []
        updated = 0
        if not self.store_dir.is_dir():
            raise QualityError(f"edition store not found: {self.store_dir}")
        with self._write_lock():
            for directory in sorted(self.store_dir.iterdir()):
                if not directory.is_dir() or not EDITION_ID.fullmatch(directory.name):
                    continue
                if not (directory / ".edition.json").is_file() or digest(directory / ".edition.json") != directory.name:
                    continue
                snapshot = build_snapshot(self.store_dir, directory.name)
                changed = self._save_snapshot(snapshot)
                updated += 1 if changed else 0
                rows.append(snapshot_summary(snapshot))
        self._snapshots_cache = None
        verdicts = self.import_verdicts(actor="operator-sync")
        exported = self.export_verdicts()
        flags = self.sync_auto_flags(actor="operator-sync")
        pruned = self.prune_attachments()
        return {"schema_version": 1, "store_dir": str(self.store_dir), "count": len(rows),
                "updated": updated, "snapshots": rows, "verdicts": verdicts, "exported": exported,
                "flags": len(flags), "flagged_editions": sorted({item.get("edition_id") for item in flags}),
                "attachments_pruned": pruned}

    def snapshot(self, edition_id: str) -> dict[str, Any]:
        if self._snapshots_cache is not None:
            for item in self._snapshots_cache:
                if item.get("edition_id") == edition_id:
                    return item
        path = self._snapshot_path(edition_id)
        snapshot = _read_json(path)
        if isinstance(snapshot, dict) and snapshot.get("schema_version"):
            return snapshot
        return self.capture_snapshot(edition_id)

    def snapshots(self) -> list[dict[str, Any]]:
        if self._snapshots_cache is not None:
            return self._snapshots_cache
        directory = self.root / "snapshots"
        if not directory.is_dir():
            self._snapshots_cache = []
            return self._snapshots_cache
        rows = []
        for path in sorted(directory.glob("*.json")):
            snapshot = _read_json(path)
            if isinstance(snapshot, dict) and snapshot.get("schema_version"):
                rows.append(snapshot)
        self._snapshots_cache = rows
        return rows

    def _latest_edition_ids(self) -> dict[str, str]:
        """Read the project catalog's latest-edition choice when available."""
        catalog = _read_json(self.store_dir / "catalog.json")
        latest: dict[str, str] = {}
        for book in _list(_dict(catalog).get("books")):
            if not isinstance(book, dict):
                continue
            key = book.get("key")
            edition_id = book.get("latest_edition_id")
            if isinstance(key, str) and isinstance(edition_id, str) and EDITION_ID.fullmatch(edition_id):
                latest[edition_id] = key
        return latest

    def snapshot_index(self) -> dict[str, Any]:
        latest = self._latest_edition_ids()
        rows = []
        for item in self.snapshots():
            row = snapshot_summary(item)
            row["is_latest"] = row.get("edition_id") in latest
            rows.append(row)
        rows.sort(key=lambda row: (str(row.get("title") or "").casefold(), str(row.get("version") or ""), row.get("edition_id") or ""))
        return {"schema_version": 1, "count": len(rows), "snapshots": rows}

    # ----- findings (feedback messages) -----
    PAYLOAD_FIELDS = frozenset({
        "edition_id", "facet", "facets", "kind", "severity", "status", "scope", "marks", "title", "statement",
        "desired_outcome", "evidence", "decision", "rating", "ratings", "attachments", "root_cause", "tags",
        "actor", "source", "fix_edition_id", "resolution_note", "linked_editions",
    })
    STORED_FIELDS = (
        "schema_version", "id", "created_at", "actor", "edition_id", "edition_title", "edition_version",
        "snapshot_id", "facets", "facet", "kind", "severity", "status", "marks", "scope", "title", "statement",
        "desired_outcome", "evidence", "decision", "ratings", "rating", "attachments", "root_cause", "tags",
        "fix_edition_id", "resolution_note", "linked_editions", "source", "history",
    )
    DERIVED_FIELDS = ("facets", "title", "kind", "severity", "status")

    def _rating_value(self, value: Any, label: str) -> int | None:
        if value in (None, ""):
            return None
        low, high = self.rating_range
        if isinstance(value, str) and value.strip().isdigit():
            value = int(value.strip())
        if isinstance(value, bool) or not (type(value) is int or (isinstance(value, float) and value.is_integer())):
            raise QualityError(f"{label} must be an integer from {low} to {high}")
        value = int(value)
        if not low <= value <= high:
            raise QualityError(f"{label} must be an integer from {low} to {high}")
        return value

    @staticmethod
    def _fraction(value: Any, label: str) -> float:
        if isinstance(value, bool) or not isinstance(value, (int, float)) or not 0 <= value <= 1:
            raise QualityError(f"{label} must be a number from 0 to 1")
        return round(float(value), 6)

    @staticmethod
    def _validate_asset_path(value: Any, label: str) -> str:
        if not isinstance(value, str) or not value.strip() or len(value) > 500:
            raise QualityError(f"{label} must be a relative path of 1-500 characters")
        path = value.strip()
        segments = path.split("/")
        if (path.startswith("/") or "\\" in path or ":" in segments[0]
                or any(segment in ("", ".", "..") for segment in segments)
                or any(unicodedata.category(char)[0] == "C" for char in path)):
            raise QualityError(f"{label} must be a relative path without '..' segments")
        return path

    def _validate_mark(self, raw: Any, label: str, snapshot: dict[str, Any], edition_id: str) -> dict[str, Any]:
        if not isinstance(raw, dict):
            raise QualityError(f"{label} must be an object")
        allowed = {"id", "type", "cover", "spread", "page", "asset", "region", "point", "crop_attachment_id", "note"}
        unknown = set(raw) - allowed
        if unknown:
            raise QualityError(f"{label} has unknown field(s): {', '.join(sorted(unknown))}")
        kind = raw.get("type")
        if kind not in self.mark_types:
            raise QualityError(f"{label}.type must be one of: {', '.join(self.mark_types)}")
        for field in self.mark_types[kind]:
            if raw.get(field) in (None, ""):
                raise QualityError(f"{label}.{field} is required for a {kind} mark")
        mark: dict[str, Any] = {"type": kind}
        if raw.get("cover") is not None:
            cover = raw["cover"]
            if not isinstance(cover, str) or not cover.strip() or len(cover) > 200:
                raise QualityError(f"{label}.cover must be a non-empty string")
            mark["cover"] = cover.strip()
        if raw.get("spread") is not None:
            if type(raw["spread"]) is not int or raw["spread"] < 1:
                raise QualityError(f"{label}.spread must be a positive integer")
            mark["spread"] = raw["spread"]
        if raw.get("page") is not None:
            page = raw["page"]
            if type(page) is not int or page < 1:
                raise QualityError(f"{label}.page must be a positive integer")
            page_count = _dict(snapshot.get("book")).get("page_count")
            if isinstance(page_count, int) and page > page_count:
                raise QualityError(f"{label}.page {page} exceeds the edition page count {page_count}")
            mark["page"] = page
        if raw.get("asset") is not None:
            mark["asset"] = self._validate_asset_path(raw["asset"], f"{label}.asset")
        region, point = raw.get("region"), raw.get("point")
        if region is not None and point is not None:
            raise QualityError(f"{label} carries a region or a point, not both")
        if region is not None:
            if not isinstance(region, dict) or set(region) != {"x", "y", "width", "height"}:
                raise QualityError(f"{label}.region must be an object with x, y, width and height")
            box = {key: self._fraction(region[key], f"{label}.region.{key}") for key in ("x", "y", "width", "height")}
            if box["width"] <= 0 or box["height"] <= 0:
                raise QualityError(f"{label}.region must have a positive width and height")
            if box["x"] + box["width"] > 1.000001 or box["y"] + box["height"] > 1.000001:
                raise QualityError(f"{label}.region must stay inside the image")
            mark["region"] = box
        if point is not None:
            if not isinstance(point, dict) or set(point) != {"x", "y"}:
                raise QualityError(f"{label}.point must be an object with x and y")
            mark["point"] = {key: self._fraction(point[key], f"{label}.point.{key}") for key in ("x", "y")}
        if raw.get("crop_attachment_id") not in (None, ""):
            mark["crop_attachment_id"] = self._edition_attachment(raw["crop_attachment_id"], edition_id,
                                                                  f"{label}.crop_attachment_id")["id"]
        if raw.get("note") is not None:
            note = raw["note"]
            if not isinstance(note, str) or len(note) > self.max_mark_note:
                raise QualityError(f"{label}.note must be a string of at most {self.max_mark_note} characters")
            if note.strip():
                mark["note"] = note.strip()
        mark_id = raw.get("id")
        if mark_id in (None, ""):
            mark_id = uuid4().hex[:8]
        elif not isinstance(mark_id, str) or not MARK_ID.fullmatch(mark_id):
            raise QualityError(f"{label}.id must be 8 hexadecimal characters")
        return {"id": mark_id, **mark}

    def _validate_marks(self, payload: dict[str, Any], snapshot: dict[str, Any], edition_id: str) -> list[dict[str, Any]]:
        marks = payload.get("marks")
        if marks is None:
            marks = []
        if not isinstance(marks, list):
            raise QualityError("marks must be a list")
        labelled = [(f"marks[{index}]", mark) for index, mark in enumerate(marks)]
        scope = payload.get("scope")
        if scope not in (None, {}):
            if not isinstance(scope, dict):
                raise QualityError("scope must be an object")
            if scope.get("type", "edition") != "edition":
                if marks:
                    raise QualityError("send marks or a non-edition scope, not both")
                labelled = [("scope", scope)]
        if len(labelled) > self.max_marks:
            raise QualityError(f"a message carries at most {self.max_marks} marks")
        result: list[dict[str, Any]] = []
        for label, raw in labelled:
            mark = self._validate_mark(raw, label, snapshot, edition_id)
            if any(existing["id"] == mark["id"] for existing in result):
                raise QualityError(f"{label}.id {mark['id']} is used twice")
            result.append(mark)
        return result

    def _validate_root_cause(self, value: Any) -> dict[str, Any] | None:
        if value in (None, {}):
            return None
        if not isinstance(value, dict):
            raise QualityError("root_cause must be an object")
        allowed = {"class", "owner", "shared_entity", "note"}
        unknown = set(value) - allowed
        if unknown:
            raise QualityError(f"root_cause has unknown field(s): {', '.join(sorted(unknown))}")
        cls = value.get("class") or "unknown"
        if cls not in self.root_causes:
            raise QualityError(f"root_cause.class must be one of: {', '.join(sorted(self.root_causes))}")
        row: dict[str, Any] = {"class": cls}
        for key in ("owner", "shared_entity", "note"):
            if value.get(key) is not None:
                if not isinstance(value[key], str) or (key == "shared_entity" and not value[key].strip()):
                    raise QualityError(f"root_cause.{key} must be a non-empty string")
                if value[key]:
                    row[key] = value[key]
        return row

    def _validate_payload(self, payload: Any, snapshot: dict[str, Any], *, creating: bool,
                          edition_id: str) -> dict[str, Any]:
        if not isinstance(payload, dict):
            raise QualityError("finding payload must be an object")
        unknown = set(payload) - self.PAYLOAD_FIELDS
        if unknown:
            raise QualityError(f"finding has unknown field(s): {', '.join(sorted(unknown))}")
        if creating and payload.get("edition_id") in (None, ""):
            raise QualityError("finding requires edition_id")
        result: dict[str, Any] = {}
        if "facets" in payload or "facet" in payload:
            facets: list[str] = []
            if payload.get("facets") is not None:
                raw = payload["facets"]
                if not isinstance(raw, list) or any(item not in self.facets for item in raw):
                    raise QualityError(f"facets must be a list of: {', '.join(self.facet_order)}")
                facets = list(dict.fromkeys(raw))
            facet = payload.get("facet")
            if facet not in (None, ""):
                if facet not in self.facets:
                    raise QualityError(f"facet must be one of: {', '.join(self.facet_order)}")
                if facets and facets[0] != facet:
                    raise QualityError("facet must equal facets[0] when both are sent")
                facets = facets or [facet]
            result["facets"] = facets  # empty means "derive"
        for key, vocabulary in (("kind", self.kinds), ("severity", self.severities), ("status", self.statuses)):
            if key in payload and payload[key] is not None:
                if payload[key] not in vocabulary:
                    raise QualityError(f"{key} must be one of: {', '.join(sorted(vocabulary))}")
                result[key] = payload[key]
        if "ratings" in payload or "rating" in payload:
            ratings: dict[str, int] = {}
            raw_ratings = payload.get("ratings")
            if raw_ratings is not None:
                if not isinstance(raw_ratings, dict):
                    raise QualityError("ratings must be an object of aspect id to integer")
                for key, value in raw_ratings.items():
                    if key != OVERALL and key not in self.facets:
                        raise QualityError(f"ratings has unknown aspect {key!r}; use {OVERALL} or a facet id")
                    score = self._rating_value(value, f"ratings.{key}")
                    if score is not None:
                        ratings[key] = score
            if "rating" in payload:
                score = self._rating_value(payload["rating"], "rating")
                if score is not None:
                    if OVERALL in ratings and ratings[OVERALL] != score:
                        raise QualityError("rating must equal ratings.overall when both are sent")
                    ratings[OVERALL] = score
            result["ratings"] = {key: ratings[key] for key in (OVERALL, *self.facet_order) if key in ratings}
        if "marks" in payload or "scope" in payload:
            result["marks"] = self._validate_marks(payload, snapshot, edition_id)
        if "attachments" in payload:
            raw_attachments = payload["attachments"] if payload["attachments"] is not None else []
            if not isinstance(raw_attachments, list):
                raise QualityError("attachments must be a list of attachment ids")
            if len(raw_attachments) > self.max_attachments:
                raise QualityError(f"a message carries at most {self.max_attachments} attachments")
            records: dict[str, dict[str, Any]] = {}
            for index, item in enumerate(raw_attachments):
                attachment_id = item.get("id") if isinstance(item, dict) else item
                record = self._edition_attachment(attachment_id, edition_id, f"attachments[{index}]")
                records.setdefault(record["id"], self._attachment_record(record))
            result["attachments"] = list(records.values())
        if "title" in payload:
            title = payload["title"]
            if title in (None, ""):
                result["title"] = None  # derive
            elif not isinstance(title, str) or not title.strip() or len(title) > 200:
                raise QualityError("title must be 1–200 characters")
            else:
                result["title"] = title.strip()
        if "statement" in payload:
            statement = payload["statement"] if payload["statement"] is not None else ""
            if not isinstance(statement, str):
                raise QualityError("statement must be a string")
            if len(statement) > self.max_statement:
                raise QualityError(f"statement must be at most {self.max_statement} characters")
            result["statement"] = statement.strip()
        if "desired_outcome" in payload:
            if payload["desired_outcome"] is not None and (not isinstance(payload["desired_outcome"], str) or len(payload["desired_outcome"]) > 3000):
                raise QualityError("desired_outcome must be a string up to 3000 characters")
            result["desired_outcome"] = (payload["desired_outcome"] or "").strip()
        if "evidence" in payload:
            result["evidence"] = _normalise_evidence(payload["evidence"])
        if "decision" in payload:
            if payload["decision"] in (None, ""):
                result["decision"] = None
            elif payload["decision"] not in self.decisions:
                raise QualityError(f"decision must be one of: {', '.join(sorted(self.decisions))}")
            else:
                result["decision"] = payload["decision"]
        if "root_cause" in payload:
            result["root_cause"] = self._validate_root_cause(payload["root_cause"])
        if "tags" in payload:
            tags = payload["tags"]
            if tags is None:
                tags = []
            if not isinstance(tags, list) or any(not isinstance(tag, str) or not tag.strip() for tag in tags):
                raise QualityError("tags must be a list of non-empty strings")
            result["tags"] = sorted({tag.strip() for tag in tags})
        if "fix_edition_id" in payload:
            fix = payload["fix_edition_id"]
            if fix in (None, ""):
                result["fix_edition_id"] = None
            elif not isinstance(fix, str) or not EDITION_ID.fullmatch(fix):
                raise QualityError("fix_edition_id must be a 64-character edition id")
            else:
                result["fix_edition_id"] = fix
        if "resolution_note" in payload:
            note = payload["resolution_note"]
            if note is not None and not isinstance(note, str):
                raise QualityError("resolution_note must be a string")
            result["resolution_note"] = (note or "").strip()
        if "linked_editions" in payload:
            links = payload["linked_editions"]
            if links is None:
                links = []
            if not isinstance(links, list) or any(not isinstance(item, str) or not EDITION_ID.fullmatch(item) for item in links):
                raise QualityError("linked_editions must be a list of 64-character edition ids")
            result["linked_editions"] = sorted(set(links))
        return result

    # ----- derived fields and agent-facing descriptions -----
    def _triage_defaults(self, decision: Any) -> dict[str, Any]:
        defaults = dict(self.finding_defaults)
        defaults.update({key: value for key, value in self.decision_defaults.get(str(decision or ""), {}).items()
                         if key in ("kind", "severity", "status")})
        return defaults

    def _ratings_text(self, ratings: dict[str, Any]) -> str:
        high = self.rating_range[1]
        parts = []
        for key in (OVERALL, *self.facet_order):
            if isinstance(ratings.get(key), int):
                label = self.overall_label if key == OVERALL else self.labels["facets"].get(key, key)
                parts.append(f"{label} {ratings[key]}/{high}")
        return ", ".join(parts)

    def describe_mark(self, mark: dict[str, Any], *, detailed: bool = True) -> str:
        """Compact words for one mark, e.g. `spread 2, page 7, box 12–42% across, 20–38% down of spreads/spread-02.png`."""
        kind = str(mark.get("type") or "")
        noun = self.labels["marks"].get(kind, kind).lower()
        if kind == "cover":
            text = f"{noun} {mark.get('cover')}"
        elif kind == "spread":
            text = f"{noun} {mark.get('spread')}" + (f", page {mark['page']}" if mark.get("page") else "")
        elif kind == "page":
            text = f"{noun} {mark.get('page')}"
        else:
            text = f"{noun} {mark.get('asset')}"
        if not detailed:
            return text
        region, point = _dict(mark.get("region")), _dict(mark.get("point"))
        if region:
            x0, x1 = round(region["x"] * 100), round((region["x"] + region["width"]) * 100)
            y0, y1 = round(region["y"] * 100), round((region["y"] + region["height"]) * 100)
            text += f", box {x0}–{x1}% across, {y0}–{y1}% down"
        elif point:
            text += f", pin at {round(point['x'] * 100)}% across, {round(point['y'] * 100)}% down"
        if mark.get("asset") and kind != "asset":
            text += f" of {mark['asset']}"
        if mark.get("note"):
            text += f" “{mark['note']}”"
        if mark.get("crop_attachment_id"):
            text += f" (crop attachment {mark['crop_attachment_id']})"
        return text

    def _derive_title(self, finding: dict[str, Any]) -> str:
        statement = " ".join(str(finding.get("statement") or "").split())
        if statement:
            return statement[:90]
        parts: list[str] = []
        if finding.get("decision"):
            parts.append(self.labels["decisions"].get(str(finding["decision"]), str(finding["decision"])))
        if _dict(finding.get("ratings")):
            parts.append(self._ratings_text(finding["ratings"]))
        marks = _list(finding.get("marks"))
        if len(marks) == 1:
            parts.append(self.describe_mark(marks[0], detailed=False))
        elif marks:
            parts.append(f"{len(marks)} marks")
        attachments = _list(finding.get("attachments"))
        if attachments:
            parts.append(f"{len(attachments)} attachment{'s' if len(attachments) != 1 else ''}")
        return " · ".join(parts)[:200] or "Feedback"

    def _derivations(self, finding: dict[str, Any]) -> dict[str, Any]:
        return {
            "facets": self._derive_facets(_list(finding.get("marks")), _dict(finding.get("ratings")),
                                          str(finding.get("statement") or "")),
            "title": self._derive_title(finding),
            **self._triage_defaults(finding.get("decision")),
        }

    @staticmethod
    def _require_content(finding: dict[str, Any]) -> None:
        if not (finding.get("statement") or finding.get("decision") or finding.get("ratings")
                or finding.get("marks") or finding.get("attachments")):
            raise QualityError("feedback needs a statement, verdict, rating, mark or attachment")

    def finding_digest(self, finding: dict[str, Any]) -> dict[str, Any]:
        """Facets, ratings and marks in words, for check rows and agent prompts."""
        return {
            "facets": list(_list(finding.get("facets"))),
            "ratings": dict(_dict(finding.get("ratings"))),
            "ratings_text": self._ratings_text(_dict(finding.get("ratings"))),
            "marks": list(_list(finding.get("marks"))),
            "mark_descriptions": [self.describe_mark(mark) for mark in _list(finding.get("marks"))],
            "attachments": [{key: item.get(key) for key in ("id", "name", "media_type")}
                            for item in _list(finding.get("attachments"))],
            "decision": finding.get("decision"),
        }

    def create_finding(self, payload: dict[str, Any], *, actor: str | None = None) -> dict[str, Any]:
        if not isinstance(payload, dict) or not isinstance(payload.get("edition_id"), str):
            raise QualityError("finding requires edition_id")
        edition_id = payload["edition_id"]
        snapshot = self.snapshot(edition_id)
        clean = self._validate_payload(payload, snapshot, creating=True, edition_id=edition_id)
        now = _now()
        actor_name = actor or payload.get("actor") or "operator"
        finding: dict[str, Any] = {
            "schema_version": FINDING_SCHEMA,
            "id": uuid4().hex,
            "created_at": now,
            "updated_at": now,
            "actor": actor_name,
            "edition_id": edition_id,
            "edition_title": _dict(snapshot.get("book")).get("title"),
            "edition_version": _dict(snapshot.get("book")).get("version"),
            "snapshot_id": snapshot.get("snapshot_id"),
            "statement": clean.get("statement", ""),
            "decision": clean.get("decision"),
            "ratings": clean.get("ratings", {}),
            "marks": clean.get("marks", []),
            "attachments": clean.get("attachments", []),
            "desired_outcome": clean.get("desired_outcome", ""),
            "evidence": clean.get("evidence", []),
            "root_cause": clean.get("root_cause"),
            "tags": clean.get("tags", []),
            "fix_edition_id": clean.get("fix_edition_id"),
            "resolution_note": clean.get("resolution_note", ""),
            "linked_editions": clean.get("linked_editions", []),
            "source": payload.get("source"),
            "history": [{"at": now, "actor": actor_name, "action": "created"}],
        }
        self._require_content(finding)
        derived = self._derivations(finding)
        for key in self.DERIVED_FIELDS:
            finding[key] = clean.get(key) or derived[key]
        finding = self._normal(finding)
        with self._write_lock():
            path = self._finding_path(finding["id"])
            if path.exists():
                raise QualityError("finding id collision")
            _atomic_write(path, {key: finding.get(key) for key in self.STORED_FIELDS} | {"updated_at": now})
        self._findings_cache = None
        flagged = self.apply_auto_flags(finding, actor=actor_name)
        if flagged:
            finding["auto_flags_created"] = len(flagged)
            finding["auto_flagged_edition_ids"] = sorted({str(item.get("edition_id")) for item in flagged if item.get("edition_id")})
        finding["shared_record"] = self.record_judgement(finding)
        return finding

    def _actor_assessor(self, actor: Any) -> str:
        return ASSESSOR_OPERATOR if actor in self.operator_actors else ASSESSOR_AI

    def record_judgement(self, finding: dict[str, Any]) -> dict[str, Any]:
        """Write what a finding says about its version to the owner `.deliverables` record.

        That record is what `tools/assessment` and research climbs read, so a
        judgement given here counts everywhere. A finding imported from that
        record is already there. An agent's finding is a judgement only when it
        carries a score; its notes alone stay in this thread. Saving feedback
        never fails on this step: the outcome is returned as `shared_record`
        and `export-verdicts` records anything that was missed.
        """
        if _dict(finding.get("source")).get("kind") == VERDICT_SOURCE_KIND:
            return {"status": "none"}
        operator = self.assessor(finding) == ASSESSOR_OPERATOR
        if not operator and not _dict(finding.get("ratings")):
            return {"status": "none"}
        try:
            return deliverables.record_finding(
                self.store_dir, finding,
                judge=deliverables.OPERATOR if operator else deliverables.critic_judge(finding.get("actor")),
                source=str(self.shared_record.get("source" if operator else "critic_source") or ""),
                decisions={str(key): str(value) for key, value in _dict(self.shared_record.get("decisions")).items()},
                aspects={str(key): str(value) for key, value in _dict(self.shared_record.get("aspects")).items()},
                overall=OVERALL,
            )
        except Exception as error:  # the shared record must never cost the operator a message
            return {"status": "error", "error": str(error)}

    def export_verdicts(self) -> dict[str, Any]:
        """Record every finding's judgement in the owner records. Idempotent: only what is missing is written."""
        rows = [{"finding_id": finding["id"], "edition_id": finding.get("edition_id"), **self.record_judgement(finding)}
                for finding in sorted(self.findings(), key=lambda item: str(item.get("created_at") or ""))]
        counts: dict[str, int] = {}
        for row in rows:
            counts[row["status"]] = counts.get(row["status"], 0) + 1
        return {"schema_version": 1, "considered": len(rows), "counts": counts,
                "recorded": [ref for row in rows for ref in row.get("recorded", [])],
                "problems": [row for row in rows if row["status"] in {"error", "unregistered"}]}

    def assessor(self, finding: dict[str, Any]) -> str:
        """Who made this assessment: the operator, or an AI.

        A message written through the UI or CLI is the operator's when its actor
        is one of `feedback.operator_actors`. An imported deliverable verdict is
        the operator's unless it names a judge other than the operator. Anything
        else was written by an agent.
        """
        source = _dict(finding.get("source"))
        if source.get("kind") == VERDICT_SOURCE_KIND:
            judge = str(source.get("judge") or ASSESSOR_OPERATOR)
            return ASSESSOR_OPERATOR if judge == ASSESSOR_OPERATOR else ASSESSOR_AI
        return ASSESSOR_OPERATOR if finding.get("actor") in self.operator_actors else ASSESSOR_AI

    def _normal(self, raw: dict[str, Any]) -> dict[str, Any]:
        """The normal form plus `assessor`, which is derived on every read and never stored."""
        finding = normal_finding(raw)
        finding["assessor"] = self.assessor(finding)
        return finding

    def get_finding(self, finding_id: str) -> dict[str, Any]:
        finding = _read_json(self._finding_path(finding_id))
        if not isinstance(finding, dict):
            raise QualityNotFound("finding not found")
        return self._normal(finding)

    def _all_findings(self) -> list[dict[str, Any]]:
        if self._findings_cache is not None:
            return self._findings_cache
        directory = self._findings_dir()
        if not directory.is_dir():
            self._findings_cache = []
            return self._findings_cache
        rows = []
        for path in sorted(directory.glob("*.json")):
            finding = _read_json(path)
            if isinstance(finding, dict):
                rows.append(self._normal(finding))
        rows.sort(key=lambda item: (str(item.get("created_at") or ""), item.get("id") or ""), reverse=True)
        self._findings_cache = rows
        return rows

    def findings(self, *, edition_id: str | None = None, facet: str | None = None,
                 status: str | None = None, severity: str | None = None,
                 kind: str | None = None) -> list[dict[str, Any]]:
        rows = []
        for finding in self._all_findings():
            if edition_id and finding.get("edition_id") != edition_id:
                continue
            if facet and facet not in finding["facets"]:
                continue
            if status and finding.get("status") != status:
                continue
            if severity and finding.get("severity") != severity:
                continue
            if kind and finding.get("kind") != kind:
                continue
            rows.append(finding)
        return rows

    # ----- attachments -----
    def _attachments_dir(self) -> Path:
        return self.root / "attachments"

    def _attachment_dir(self, attachment_id: Any) -> Path:
        if not isinstance(attachment_id, str) or not ATTACHMENT_ID.fullmatch(attachment_id):
            raise QualityError("attachment id must be 32-character hexadecimal")
        return self._attachments_dir() / attachment_id

    @staticmethod
    def _attachment_record(meta: dict[str, Any]) -> dict[str, Any]:
        return {key: meta.get(key) for key in ("id", "name", "media_type", "size", "sha256")}

    def _attachment_disposition(self, media_type: str) -> str:
        inline_types = {str(item) for item in _list(self.attachment_policy.get("inline_media_types"))}
        prefixes = tuple(str(item) for item in _list(self.attachment_policy.get("inline_media_prefixes")) if item)
        return "inline" if media_type in inline_types or (prefixes and media_type.startswith(prefixes)) else "attachment"

    def attachment(self, attachment_id: Any) -> dict[str, Any]:
        """Metadata for one attachment, with the absolute content path and the serving disposition."""
        directory = self._attachment_dir(attachment_id)
        meta = _read_json(directory / "meta.json")
        content = directory / "content"
        if not isinstance(meta, dict) or not content.is_file() or content.is_symlink():
            raise QualityNotFound("attachment not found")
        media_type = str(meta.get("media_type") or "application/octet-stream")
        return {**meta, "path": str(content.resolve()), "disposition": self._attachment_disposition(media_type)}

    def _edition_attachment(self, attachment_id: Any, edition_id: str, label: str) -> dict[str, Any]:
        try:
            meta = self.attachment(attachment_id)
        except QualityError as error:
            raise QualityError(f"{label}: {error}") from error
        if meta.get("edition_id") != edition_id:
            raise QualityError(f"{label}: attachment {attachment_id} was uploaded for another edition")
        return meta

    def attach(self, edition_id: str, data: bytes, *, name: Any, media_type: Any = None,
               sha256: str | None = None, actor: str | None = None) -> dict[str, Any]:
        """Store uploaded bytes for a feedback message on one edition."""
        if not isinstance(edition_id, str) or not EDITION_ID.fullmatch(edition_id):
            raise QualityError("edition id must be 64-character hexadecimal")
        self.snapshot(edition_id)
        if not data:
            raise QualityError("attachment is empty")
        if len(data) > self.max_attachment_bytes:
            raise QualityError(f"attachment exceeds {self.max_attachment_bytes} bytes")
        digest_hex = hashlib.sha256(data).hexdigest()
        if sha256 and sha256 != digest_hex:
            raise QualityError("attachment bytes do not match the declared sha256")
        text_types = {str(item) for item in _list(self.attachment_policy.get("text_media_types"))}
        meta = {
            "schema_version": ATTACHMENT_SCHEMA,
            "id": uuid4().hex,
            "edition_id": edition_id,
            "name": sanitize_attachment_name(name, limit=self.max_attachment_name),
            "media_type": sniff_media_type(data, str(media_type or ""), text_types),
            "size": len(data),
            "sha256": digest_hex,
            "created_at": _now(),
            "actor": actor or "operator",
        }
        with self._write_lock():
            parent = self._attachments_dir()
            parent.mkdir(parents=True, exist_ok=True, mode=0o700)
            staging = Path(tempfile.mkdtemp(prefix=".tmp-", dir=parent))
            try:
                with (staging / "content").open("wb") as stream:
                    stream.write(data)
                    stream.flush()
                    os.fsync(stream.fileno())
                _atomic_write(staging / "meta.json", meta)
                os.replace(staging, self._attachment_dir(meta["id"]))
            finally:
                if staging.exists():
                    shutil.rmtree(staging)
        return {key: meta[key] for key in ("id", "edition_id", "name", "media_type", "size", "sha256", "created_at")}

    @staticmethod
    def _referenced_ids(finding: dict[str, Any]) -> set[str]:
        ids = {str(item.get("id")) for item in _list(finding.get("attachments")) if isinstance(item, dict)}
        return ids | {str(mark["crop_attachment_id"]) for mark in _list(finding.get("marks"))
                      if isinstance(mark, dict) and mark.get("crop_attachment_id")}

    def _release_attachments(self, attachment_ids: set[str], at: str) -> None:
        """Stamp when a finding stopped referring to attachments; retention counts from then."""
        for attachment_id in attachment_ids:
            path = self._attachment_dir(attachment_id) / "meta.json"
            meta = _read_json(path)
            if isinstance(meta, dict):
                _atomic_write(path, {**meta, "released_at": at})

    def _attachment_references(self) -> dict[str, list[str]]:
        """Attachment id -> finding ids that name it as an attachment or a mark crop."""
        references: dict[str, list[str]] = {}
        for finding in self._all_findings():
            for attachment_id in self._referenced_ids(finding):
                references.setdefault(attachment_id, []).append(str(finding.get("id")))
        return references

    def detach(self, attachment_id: Any) -> dict[str, Any]:
        """Delete an attachment that no finding refers to."""
        self.attachment(attachment_id)
        with self._write_lock():
            self._findings_cache = None
            referenced = self._attachment_references().get(str(attachment_id))
            if referenced:
                raise QualityConflict(f"attachment is referenced by finding(s): {', '.join(sorted(referenced))}")
            shutil.rmtree(self._attachment_dir(attachment_id))
        return {"schema_version": 1, "id": attachment_id, "deleted": True}

    def prune_attachments(self, *, now: datetime | None = None) -> list[str]:
        """Remove attachments no finding has referred to for the retention period.

        The period counts from upload, or from the last time a finding stopped referring to it.
        """
        directory = self._attachments_dir()
        if not directory.is_dir():
            return []
        days = float(self.attachment_policy.get("orphan_retention_days", 7))
        current = now or datetime.now(timezone.utc)
        removed: list[str] = []
        with self._write_lock():
            self._findings_cache = None
            references = self._attachment_references()
            for child in sorted(directory.iterdir()):
                if not child.is_dir() or not ATTACHMENT_ID.fullmatch(child.name) or child.name in references:
                    continue
                meta = _dict(_read_json(child / "meta.json"))
                try:
                    since = datetime.fromisoformat(
                        str(meta.get("released_at") or meta.get("created_at")).replace("Z", "+00:00"))
                except ValueError:
                    since = datetime.fromtimestamp(child.stat().st_mtime, timezone.utc)
                if (current - since).total_seconds() >= days * 86400:
                    shutil.rmtree(child)
                    removed.append(child.name)
        return removed

    # ----- investigation flags (automatic propagation to related books) -----
    @staticmethod
    def _flag_id(finding_id: str, edition_id: str) -> str:
        return hashlib.sha256(f"{finding_id}|{edition_id}".encode("utf-8")).hexdigest()[:32]

    def _all_flags(self) -> list[dict[str, Any]]:
        if self._flags_cache is not None:
            return self._flags_cache
        directory = self._flags_dir()
        if not directory.is_dir():
            self._flags_cache = []
            return self._flags_cache
        rows = []
        for path in sorted(directory.glob("*.json")):
            flag = _read_json(path)
            if isinstance(flag, dict):
                rows.append(normal_flag(flag))
        rows.sort(key=lambda item: (str(item.get("created_at") or ""), item.get("id") or ""), reverse=True)
        self._flags_cache = rows
        return rows

    def get_flag(self, flag_id: str) -> dict[str, Any]:
        flag = _read_json(self._flag_path(flag_id))
        if not isinstance(flag, dict):
            raise QualityNotFound("flag not found")
        return normal_flag(flag)

    def list_flags(self, *, status: str | None = None, edition_id: str | None = None,
                   finding_id: str | None = None) -> list[dict[str, Any]]:
        rows = []
        for flag in self._all_flags():
            if status and flag.get("status") != status:
                continue
            if edition_id and flag.get("edition_id") != edition_id:
                continue
            if finding_id and flag.get("finding_id") != finding_id:
                continue
            rows.append(flag)
        return rows

    def update_flag(self, flag_id: str, patch: dict[str, Any], *, actor: str | None = None) -> dict[str, Any]:
        if not isinstance(patch, dict):
            raise QualityError("flag patch must be an object")
        allowed = {"status", "note", "resolution_note", "actor"}
        unknown = set(patch) - allowed
        if unknown:
            raise QualityError(f"flag patch has unknown field(s): {', '.join(sorted(unknown))}")
        current = self.get_flag(flag_id)
        status = patch.get("status")
        if status is not None:
            if not isinstance(status, str) or status not in self.flag_statuses:
                raise QualityError(f"flag status must be one of: {', '.join(sorted(self.flag_statuses))}")
        updated = dict(current)
        now = _now()
        changed: list[str] = []
        actor_name = actor or patch.get("actor") or "operator"
        for key in ("status", "note", "resolution_note"):
            if key not in patch:
                continue
            value = patch[key]
            if value is None:
                value = ""
            if not isinstance(value, str) or len(value) > 4000:
                raise QualityError(f"flag {key} must be a string up to 4000 characters")
            value = value.strip() if key == "status" else value.strip()
            if key == "note" and not value:
                value = updated.get("note", "")
            if updated.get(key) != value:
                updated[key] = value
                changed.append(key)
        updated["updated_at"] = now
        history = list(_list(updated.get("history")))
        history.append({"at": now, "actor": actor_name, "action": "updated", "changed": changed})
        updated["history"] = history
        with self._write_lock():
            _atomic_write(self._flag_path(flag_id), updated)
        self._flags_cache = None
        return updated

    def _flag_severities(self) -> set[str]:
        configured = {str(item) for item in _list(self.auto_flag.get("min_severities")) if item}
        return configured or {"blocker", "high"}

    def _blocking_flag_severities(self) -> set[str]:
        configured = {str(item) for item in _list(self.auto_flag.get("blocking_severities")) if item}
        return configured or {"blocker", "high"}

    def _flag_decisions(self) -> set[str]:
        return {str(item) for item in _list(self.auto_flag.get("flag_decisions")) if item}

    def _flag_related_edition(self, finding: dict[str, Any], edition_id: str,
                              matched: list[dict[str, Any]], score: float, actor: str,
                              facets: list[str] | None = None) -> dict[str, Any] | None:
        """Create the flag once per (finding, edition); `facets` are the facets that qualified.

        Flags raised through linked editions carry the finding's full facet list.
        """
        flag_id = self._flag_id(str(finding["id"]), edition_id)
        path = self._flag_path(flag_id)
        existing = _read_json(path)
        if isinstance(existing, dict):
            return existing
        try:
            snapshot = self.snapshot(edition_id)
        except (OSError, ValueError):
            return None
        book = _dict(snapshot.get("book"))
        now = _now()
        flag_facets = list(facets or finding.get("facets") or [FALLBACK_FACET])
        flag = {
            "schema_version": FLAG_SCHEMA,
            "id": flag_id,
            "created_at": now,
            "updated_at": now,
            "actor": actor,
            "finding_id": finding.get("id"),
            "finding_title": finding.get("title"),
            "finding_statement": finding.get("statement"),
            "finding_facet": flag_facets[0],
            "finding_facets": flag_facets,
            "finding_severity": finding.get("severity"),
            "finding_status": finding.get("status"),
            "source_edition_id": finding.get("edition_id"),
            "source_edition_title": finding.get("edition_title"),
            "source_edition_version": finding.get("edition_version"),
            "edition_id": edition_id,
            "edition_title": book.get("title"),
            "edition_version": book.get("version"),
            "snapshot_id": snapshot.get("snapshot_id"),
            "score": round(float(score), 2) if score else None,
            "matched": matched,
            "why": self._why(matched),
            "status": "open",
            "note": "Related book flagged automatically from shared production evidence. Investigate the root cause before regenerating; resolve or dismiss with a note.",
            "resolution_note": "",
            "history": [{"at": now, "actor": actor, "action": "auto_flagged",
                         "finding_id": finding.get("id"), "why": self._why(matched)}],
        }
        with self._write_lock():
            if not path.exists():
                _atomic_write(path, flag)
        self._flags_cache = None
        return flag

    def apply_auto_flags(self, finding: dict[str, Any], *, actor: str | None = None) -> list[dict[str, Any]]:
        """Flag related editions for a blocker/high finding (idempotent)."""
        if not self.auto_flag.get("enabled", False):
            return []
        if self.is_closed(finding):
            return []
        flags_decision = str(finding.get("decision") or "") in self._flag_decisions()
        if finding.get("severity") not in self._flag_severities() and not flags_decision:
            return []
        min_score = float(self.auto_flag.get("min_score", self.propagation_config.get("min_score", 2.5)))
        rows: list[dict[str, Any]] = []
        candidates = self.propagation(str(finding["id"])).get("candidates", [])
        seen: set[str] = set()
        for candidate in candidates:
            edition_id = str(candidate.get("edition_id") or "")
            if not edition_id or edition_id in seen:
                continue
            if float(candidate.get("score") or 0.0) < min_score:
                continue
            seen.add(edition_id)
            flag = self._flag_related_edition(
                finding, edition_id, list(candidate.get("matched") or []),
                float(candidate.get("score") or 0.0), actor or "system",
                facets=list(candidate.get("facets") or []),
            )
            if flag:
                rows.append(flag)
        for edition_id in _list(finding.get("linked_editions")):
            edition_id = str(edition_id)
            if not edition_id or edition_id in seen or edition_id == finding.get("edition_id"):
                continue
            seen.add(edition_id)
            flag = self._flag_related_edition(
                finding, edition_id,
                [{"feature": "linked", "label": "linked affected edition", "value": [edition_id], "weight": 0.0}],
                0.0, actor or "system",
            )
            if flag:
                rows.append(flag)
        return rows

    def sync_auto_flags(self, *, actor: str = "system") -> list[dict[str, Any]]:
        created: list[dict[str, Any]] = []
        for finding in self.findings():
            created.extend(self.apply_auto_flags(finding, actor=actor))
        return created

    def update_finding(self, finding_id: str, patch: dict[str, Any], *, actor: str | None = None) -> dict[str, Any]:
        """Patch a finding. `ratings`, `marks`, `attachments` and `facets` replace the whole field.

        Derived fields (facets, title, kind, severity, status) follow the new
        content when the writer never set them, i.e. when the stored value still
        equals what the server derived from the old content.
        """
        if not isinstance(patch, dict):
            raise QualityError("finding patch must be an object")
        disallowed = {"id", "created_at", "updated_at", "edition_id", "snapshot_id", "history", "schema_version"}
        if disallowed & set(patch):
            raise QualityError("patch cannot change immutable finding fields: " + ", ".join(sorted(disallowed & set(patch))))
        current = self.get_finding(finding_id)
        snapshot = self.snapshot(current["edition_id"])
        if "rating" in patch and "ratings" not in patch:
            # The `rating` alias patches only the overall rating and keeps the per-facet ratings.
            ratings = {key: value for key, value in current["ratings"].items() if key != OVERALL}
            score = self._rating_value(patch["rating"], "rating")
            if score is not None:
                ratings[OVERALL] = score
            patch = {key: value for key, value in patch.items() if key != "rating"} | {"ratings": ratings}
        clean = self._validate_payload(patch, snapshot, creating=False, edition_id=current["edition_id"])
        now = _now()
        actor_name = actor or patch.get("actor") or "operator"
        updated = {key: current.get(key) for key in self.STORED_FIELDS if key in current}
        for key, value in clean.items():
            if key not in self.DERIVED_FIELDS:
                updated[key] = value
        reworded = [key for key in JUDGEMENT_FIELDS if key in clean and updated.get(key) != current.get(key)]
        if reworded and self._actor_assessor(actor_name) != current["assessor"]:
            author = "the operator" if current["assessor"] == ASSESSOR_OPERATOR else "an AI"
            raise QualityError(f"this message was written by {author}; only {author} changes its "
                               + ", ".join(reworded) + ". Reply with a new message instead.")
        self._require_content(updated)
        before, after = self._derivations(current), self._derivations(updated)
        for key in self.DERIVED_FIELDS:
            if clean.get(key):
                updated[key] = clean[key]
            elif key in clean or current.get(key) == before[key]:
                updated[key] = after[key]
        updated = self._normal(updated)
        changed = [key for key in self.STORED_FIELDS
                   if key not in {"history", "facet", "rating", "scope"} and updated.get(key) != current.get(key)]
        updated["updated_at"] = now
        history = list(_list(updated.get("history")))
        history.append({"at": now, "actor": actor_name, "action": "updated",
                        "changed": changed, **({"note": updated.get("resolution_note")} if updated.get("resolution_note") and "resolution_note" in changed else {})})
        updated["history"] = history
        with self._write_lock():
            _atomic_write(self._finding_path(finding_id),
                          {key: updated.get(key) for key in self.STORED_FIELDS} | {"updated_at": now})
            self._release_attachments(self._referenced_ids(current) - self._referenced_ids(updated), now)
        self._findings_cache = None
        if self.is_closed(updated) and "status" in changed:
            self._resolve_flags_for_finding(finding_id, actor_name,
                                            "Source finding closed; reopen if the issue recurs.")
        elif {"severity", "status", "root_cause", "linked_editions", "facets", "ratings", "decision"} & set(changed):
            self.apply_auto_flags(updated, actor=actor_name)
        updated["shared_record"] = self.record_judgement(updated)
        return updated

    def _resolve_flags_for_finding(self, finding_id: str, actor: str, note: str) -> list[dict[str, Any]]:
        resolved: list[dict[str, Any]] = []
        for flag in self.list_flags(finding_id=finding_id):
            if self.is_flag_closed(flag):
                continue
            updated = self.update_flag(str(flag["id"]), {
                "status": "resolved", "resolution_note": note,
            }, actor=actor)
            resolved.append(updated)
        return resolved

    # ----- propagation & risk checks -----
    def _feature_rules(self, facets: list[str]) -> tuple[list[tuple[str, str, float]], set[str]]:
        """Rules and anchors of the facets' groups merged (max weight per feature, union of anchors).

        Used for one facet at a time by propagation, and for the relevant anchors of a fix in `verify`.
        """
        groups = [group for group in _list(self.propagation_config.get("groups")) if isinstance(group, dict)]
        fallback = next((item for item in groups if item.get("id") == FALLBACK_FACET), {})
        selected: list[dict[str, Any]] = []
        for facet in facets:
            group = next((item for item in groups if facet in _list(item.get("facets"))), fallback)
            if group and all(group is not existing for existing in selected):
                selected.append(group)
        merged: dict[str, tuple[str, str, float]] = {}
        anchors: set[str] = set()
        for group in selected:
            rules = list(_list(group.get("rules")))
            if group.get("include_common"):
                rules += list(_list(self.propagation_config.get("common")))
            for row in rules:
                if not isinstance(row, dict) or not row.get("feature"):
                    continue
                key = str(row["feature"])
                weight = float(row.get("weight", 1.0))
                label = str(row.get("label") or key)
                if key not in merged or weight > merged[key][2]:
                    merged[key] = (key, label, weight)
            anchors |= {str(item) for item in _list(group.get("anchors")) if item}
        return list(merged.values()), anchors

    def _related_by_facet(self, finding: dict[str, Any], features: dict[str, Any],
                          source_features: dict[str, Any]) -> dict[str, Any] | None:
        """Evaluate each concern facet on its own rules, anchors and min_score.

        A book is related when at least one concern facet qualifies. The score is
        the best qualifying facet's score, `matched` merges the qualifying facets'
        matches (max weight per feature) and `facets` lists the qualifying facets
        in the finding's order, so one facet's anchor never vouches for another
        facet's features.
        """
        min_score = float(self.propagation_config.get("min_score", 2.5))
        qualifying: list[str] = []
        best = 0.0
        merged: dict[str, dict[str, Any]] = {}
        for facet in self.concern_facets(finding):
            rules, anchors = self._feature_rules([facet])
            matched: list[dict[str, Any]] = []
            score = 0.0
            for key, label, weight in rules:
                shared = self._matches(key, features.get(key), source_features.get(key))
                if not shared:
                    continue
                matched.append({"feature": key, "label": label, "value": shared, "weight": weight})
                score += weight * (1 + min(2, len(shared) - 1) * 0.25)
            if not matched or score < min_score or not any(item["feature"] in anchors for item in matched):
                continue
            qualifying.append(facet)
            best = max(best, score)
            for item in matched:
                if item["feature"] not in merged or item["weight"] > merged[item["feature"]]["weight"]:
                    merged[item["feature"]] = item
        if not qualifying:
            return None
        return {"facets": qualifying, "score": best,
                "matched": sorted(merged.values(), key=lambda item: -float(item["weight"]))}

    @staticmethod
    def _matches(feature: str, a: Any, b: Any) -> list[str]:
        if a in (None, "", [], {}) or b in (None, "", [], {}):
            return []
        if feature == "skills" and isinstance(a, list) and isinstance(b, list):
            left = {str(item).split("@", 1)[0] for item in a if item}
            right = {str(item).split("@", 1)[0] for item in b if item}
            return sorted(left & right)
        if isinstance(a, list) and isinstance(b, list):
            return [str(item) for item in a if item in b]
        if isinstance(a, dict) and isinstance(b, dict):
            return ["same value"] if a == b else []
        return [str(a)] if a == b else []

    def _shared_entity_match(self, finding: dict[str, Any], features: dict[str, Any]) -> dict[str, Any] | None:
        shared = _dict(finding.get("root_cause")).get("shared_entity")
        if not isinstance(shared, str) or ":" not in shared:
            return None
        prefix, value = shared.split(":", 1)
        feature = self.shared_entity_prefixes.get(prefix)
        if not isinstance(feature, str) or not value:
            return None
        values = features.get(feature)
        if feature == "skills":
            matched = value in [str(item).split("@", 1)[0] for item in _list(values)]
        elif isinstance(values, list):
            matched = value in [str(item) for item in values]
        elif isinstance(values, str):
            matched = values == value
        else:
            matched = False
        if not matched:
            return None
        return {"feature": feature, "label": "confirmed shared entity", "value": [value], "weight": 0.0}

    @staticmethod
    def _why(matched: list[dict[str, Any]]) -> str:
        ordered = sorted(matched, key=lambda item: -float(item.get("weight") or 0.0))
        return "; ".join(f"{item['label']}: {', '.join(str(value) for value in _list(item.get('value')))}" for item in ordered)

    def propagation(self, finding_id: str) -> dict[str, Any]:
        finding = self.get_finding(finding_id)
        target = self.snapshot(finding["edition_id"])
        target_features = _dict(target.get("features"))
        concern = self.concern_facets(finding)
        linked = set(_list(finding.get("linked_editions")))
        candidates = []
        findings_by_edition: dict[str, list[dict[str, Any]]] = {}
        for existing in self.findings():
            if self.is_closed(existing):
                continue
            findings_by_edition.setdefault(str(existing.get("edition_id")), []).append(existing)
        for snapshot in self.snapshots():
            edition_id = snapshot.get("edition_id")
            if edition_id == finding["edition_id"]:
                continue
            related = self._related_by_facet(finding, _dict(snapshot.get("features")), target_features)
            if related is None:
                continue
            book = _dict(snapshot.get("book"))
            candidate_findings = findings_by_edition.get(str(edition_id), [])
            candidates.append({
                "edition_id": edition_id,
                "title": book.get("title"),
                "version": book.get("version"),
                "template_id": book.get("template_id"),
                "book_type": book.get("book_type"),
                "posture": _dict(snapshot.get("guidance")).get("posture"),
                "audit_passed": _dict(_dict(snapshot.get("evidence")).get("audit")).get("passed"),
                "open_findings": len(candidate_findings),
                "open_blockers": sum(1 for item in candidate_findings if item.get("severity") in self.high_severities),
                "already_linked": edition_id in linked,
                "facets": related["facets"],
                "score": round(related["score"], 2),
                "matched": related["matched"],
                "why": self._why(related["matched"]),
            })
        candidates.sort(key=lambda item: (-float(item["score"]), item.get("title") or ""))
        return {
            "schema_version": 1,
            "finding_id": finding_id,
            "edition_id": finding["edition_id"],
            "facet": finding.get("facet"),
            "facets": finding.get("facets"),
            "concern_facets": concern,
            "target_snapshot_id": target.get("snapshot_id"),
            "linked_editions": sorted(linked),
            "count": len(candidates),
            "candidates": candidates,
            "note": self.propagation_config.get(
                "note",
                "Candidates are derived from shared production-snapshot features. Confirm before regenerating or linking; precision matters more than recall.",
            ),
        }

    def _matching_findings(self, target: dict[str, Any], findings: list[dict[str, Any]],
                            snapshots_by_edition: dict[str, dict[str, Any]]) -> list[dict[str, Any]]:
        edition_id = target.get("edition_id")
        target_features = _dict(target.get("features"))
        severity_rank = {"blocker": 0, "high": 1, "medium": 2, "low": 3, "note": 4}
        rows: list[dict[str, Any]] = []

        def row(finding: dict[str, Any], **extra: Any) -> dict[str, Any]:
            return {
                "id": finding.get("id"),
                "title": finding.get("title"),
                "statement": finding.get("statement"),
                "facet": finding.get("facet"),
                **self.finding_digest(finding),
                "kind": finding.get("kind"),
                "severity": finding.get("severity"),
                "status": finding.get("status"),
                "edition_id": finding.get("edition_id"),
                "edition_title": finding.get("edition_title"),
                "edition_version": finding.get("edition_version"),
                "root_cause": finding.get("root_cause"),
                **extra,
            }

        for finding in findings:
            if finding.get("edition_id") == edition_id:
                rows.append(row(finding, scope="own", matched=[], score=None, why="recorded on this exact edition"))
                continue
            linked = edition_id in _list(finding.get("linked_editions"))
            matched: list[dict[str, Any]] = []
            score = 0.0
            facets = list(finding["facets"])  # linked or shared-entity matches keep the full list
            entity = self._shared_entity_match(finding, target_features)
            if entity:
                matched.append(entity)
            source = snapshots_by_edition.get(str(finding.get("edition_id")))
            related = self._related_by_facet(finding, target_features, _dict(source.get("features"))) if source else None
            if related:
                matched.extend(related["matched"])
                score = related["score"]
                if not entity and not linked:
                    facets = related["facets"]
            if linked:
                matched.insert(0, {"feature": "linked", "label": "linked affected edition", "value": [edition_id], "weight": 0.0})
            if not matched:
                continue
            rows.append(row(finding, scope="shared", facets=facets,
                            matched=sorted(matched, key=lambda item: -float(item.get("weight") or 0.0)),
                            score=round(score, 2) if score else None, why=self._why(matched)))
        rows.sort(key=lambda item: (
            severity_rank.get(str(item.get("severity")), 9),
            -(float(item.get("score") or 0.0)),
            str(item.get("title") or ""),
        ))
        return rows

    def check(self, edition_id: str) -> dict[str, Any]:
        """Open findings and provenance warnings that affect one exact edition."""
        target = self.snapshot(edition_id)
        snapshots = self.snapshots()
        snapshots_by_edition = {str(item.get("edition_id")): item for item in snapshots}
        snapshots_by_edition.setdefault(edition_id, target)
        open_findings = [item for item in self.findings() if not self.is_closed(item)]
        matched = self._matching_findings(target, open_findings, snapshots_by_edition)
        own = [item for item in matched if item["scope"] == "own"]
        shared = [item for item in matched if item["scope"] == "shared"]
        open_finding_ids = {str(item.get("id")) for item in open_findings}
        flags = [item for item in self.list_flags(edition_id=edition_id)
                 if not self.is_flag_closed(item)
                 and str(item.get("finding_id")) in open_finding_ids]
        warnings: list[str] = []
        audit = _dict(_dict(target.get("evidence")).get("audit"))
        if self.check_policy.get("warn_on_audit_failure", True):
            if not audit.get("present"):
                warnings.append("No automated audit is recorded for this historical edition.")
            elif audit.get("passed") is not True:
                warnings.append("Automated audit failed for this edition.")
        if (self.check_policy.get("warn_on_unrecorded_guidance", True)
                and _dict(target.get("guidance")).get("posture") == "unrecorded"):
            warnings.append("Guidance posture and skills are unrecorded for this historical edition.")
        if self.check_policy.get("warn_on_unknowns", True):
            for unknown in _list(target.get("unknowns")):
                warnings.append(f"Provenance unknown: {unknown}")
        for flag in flags:
            warnings.append(
                f"Investigation flag from {'+'.join(flag.get('finding_facets') or [])}/{flag.get('finding_severity')} finding "
                f"\u201c{flag.get('finding_title')}\u201d ({flag.get('finding_id')}): {flag.get('why')}"
            )
        blocked_severities = set(_list(self.check_policy.get("blocked_severities"))) or {"blocker"}
        blockers = [item for item in matched if item.get("severity") in blocked_severities]
        flag_blocking = self._blocking_flag_severities()
        blocking_flags = [item for item in flags if item.get("finding_severity") in flag_blocking]
        if blockers or blocking_flags:
            status = "blocked"
        elif matched or flags or warnings:
            status = "warn"
        else:
            status = "pass"
        summary = (
            f"{len(own)} own and {len(shared)} shared open finding(s); "
            f"{len(blockers)} blocker(s); {len(flags)} open investigation flag(s); "
            f"{len(warnings)} warning(s)."
        )
        return {
            "schema_version": 1,
            "edition_id": edition_id,
            "snapshot_id": target.get("snapshot_id"),
            "status": status,
            "own_count": len(own),
            "shared_count": len(shared),
            "open_count": len(matched),
            "blocker_count": len(blockers),
            "flag_count": len(flags),
            "blocking_flag_count": len(blocking_flags),
            "own_findings": own,
            "shared_findings": shared,
            "flags": flags,
            "warnings": warnings,
            "summary": summary,
        }

    def _root_cause_meta(self, root: dict[str, Any]) -> tuple[str, str, str]:
        cls = str(root.get("class") or "unknown")
        label, owner = cls, "unassigned"
        for item in _list(self.config.get("root_cause_classes")):
            if isinstance(item, dict) and item.get("id") == cls:
                label = str(item.get("label") or cls)
                owner = str(item.get("owner") or owner)
                break
        if isinstance(root.get("owner"), str) and root["owner"].strip():
            owner = root["owner"].strip()
        return cls, label, owner

    @staticmethod
    def _shared_entity_label(shared: str) -> str:
        prefix, _, value = shared.partition(":")
        words = prefix.replace("-", " ").replace("_", " ").strip()
        title = " ".join(word.capitalize() for word in words.split()) or prefix
        return f"{title}: {value}" if value else title

    def causes(self) -> dict[str, Any]:
        """Group open findings by shared root cause and compute affected editions."""
        snapshots = self.snapshots()
        snapshots_by_edition = {str(item.get("edition_id")): item for item in snapshots}
        open_findings = [item for item in self.findings() if not self.is_closed(item)]
        groups: dict[str, dict[str, Any]] = {}
        for finding in open_findings:
            root = _dict(finding.get("root_cause"))
            shared = root.get("shared_entity")
            cls, class_label, owner = self._root_cause_meta(root)
            if isinstance(shared, str) and shared.strip():
                key, kind, label = shared, "shared_entity", self._shared_entity_label(shared)
            elif root.get("class"):
                key, kind, label = f"class:{cls}", "root_cause_class", class_label
            else:
                key, kind, label = "unclassified", "unclassified", "Unclassified findings"
            group = groups.setdefault(key, {
                "key": key, "kind": kind, "label": label, "classes": set(), "owners": set(),
                "findings": [], "affected": {}, "facets": set(),
            })
            group["classes"].add(cls)
            group["owners"].add(owner)
            group["facets"].update(finding["facets"])
            group["findings"].append({
                "id": finding.get("id"),
                "title": finding.get("title"),
                "statement": finding.get("statement"),
                "facet": finding.get("facet"),
                "facets": finding.get("facets"),
                "kind": finding.get("kind"),
                "severity": finding.get("severity"),
                "status": finding.get("status"),
                "decision": finding.get("decision"),
                "edition_id": finding.get("edition_id"),
                "edition_title": finding.get("edition_title"),
                "edition_version": finding.get("edition_version"),
                "created_at": finding.get("created_at"),
                "updated_at": finding.get("updated_at"),
            })
            for snapshot in snapshots:
                target_id = str(snapshot.get("edition_id"))
                matches = self._matching_findings(snapshot, [finding], snapshots_by_edition)
                if not matches:
                    continue
                row = matches[0]
                edition = group["affected"].setdefault(target_id, {
                    "edition_id": target_id,
                    "title": _dict(snapshot.get("book")).get("title"),
                    "version": _dict(snapshot.get("book")).get("version"),
                    "audit_passed": _dict(_dict(snapshot.get("evidence")).get("audit")).get("passed"),
                    "scopes": set(),
                    "finding_ids": set(),
                    "why": row.get("why"),
                })
                edition["scopes"].add(str(row.get("scope") or "own"))
                edition["finding_ids"].add(str(finding.get("id")))
        rows = []
        for group in groups.values():
            findings = sorted(
                group["findings"],
                key=lambda item: (
                    {"blocker": 0, "high": 1, "medium": 2, "low": 3, "note": 4}.get(str(item.get("severity")), 9),
                    str(item.get("title") or ""),
                ),
            )
            affected = []
            for item in group["affected"].values():
                affected.append({
                    "edition_id": item["edition_id"],
                    "title": item["title"],
                    "version": item["version"],
                    "audit_passed": item["audit_passed"],
                    "scopes": sorted(item["scopes"]),
                    "finding_ids": sorted(item["finding_ids"]),
                    "affected": bool(item["scopes"]),
                })
            affected.sort(key=lambda item: (str(item.get("title") or ""), str(item.get("version") or ""), item["edition_id"]))
            classes = sorted(group["classes"])
            owners = sorted(group["owners"])
            rows.append({
                "key": group["key"],
                "kind": group["kind"],
                "label": group["label"],
                "class": classes[0] if len(classes) == 1 else classes,
                "classes": classes,
                "owner": owners[0] if len(owners) == 1 else owners,
                "owners": owners,
                "facets": sorted(group["facets"]),
                "open_findings": len(findings),
                "blockers": sum(1 for item in findings if item.get("severity") == "blocker"),
                "high_severities": sum(1 for item in findings if item.get("severity") in self.high_severities),
                "affected_editions": affected,
                "affected_edition_count": len(affected),
                "findings": findings,
                "latest_at": max((str(item.get("updated_at") or item.get("created_at") or "") for item in findings), default=""),
            })
        rows.sort(key=lambda item: (
            -int(item["high_severities"]),
            -int(item["blockers"]),
            -int(item["affected_edition_count"]),
            -int(item["open_findings"]),
            item["key"],
        ))
        owners_summary: dict[str, int] = {}
        for row in rows:
            for owner in row["owners"]:
                owners_summary[owner] = owners_summary.get(owner, 0) + 1
        return {
            "schema_version": 1,
            "count": len(rows),
            "open_findings": len(open_findings),
            "blockers": sum(1 for item in open_findings if item.get("severity") == "blocker"),
            "owners": [{"owner": key, "causes": value} for key, value in sorted(owners_summary.items())],
            "causes": rows,
            "note": "Groups open findings by shared root cause; affected editions include own, shared-entity, feature-matched and linked editions.",
        }

    # ----- version comparison and fix verification -----
    @staticmethod
    def _edition_ref(snapshot: dict[str, Any]) -> dict[str, Any]:
        book = _dict(snapshot.get("book"))
        return {
            "edition_id": snapshot.get("edition_id"),
            "title": book.get("title"),
            "version": book.get("version"),
            "snapshot_id": snapshot.get("snapshot_id"),
        }

    @staticmethod
    def _skill_labels(snapshot: dict[str, Any]) -> list[str]:
        labels = []
        for item in _list(_dict(snapshot.get("guidance")).get("skills")):
            if not isinstance(item, dict) or not item.get("id"):
                continue
            suffix = item.get("revision") if item.get("revision") is not None else (item.get("digest") or "unversioned")
            labels.append(f"{item.get('id')}@{suffix}")
        return sorted(labels)

    @staticmethod
    def _deviation_labels(snapshot: dict[str, Any]) -> list[str]:
        labels = []
        for item in _list(_dict(snapshot.get("guidance")).get("deviations")):
            if not isinstance(item, dict) or not item.get("note"):
                continue
            note = str(item["note"])
            if item.get("why"):
                note += f" — {item['why']}"
            labels.append(note)
        return sorted(labels)

    def compare(self, edition_a: str, edition_b: str) -> dict[str, Any]:
        """Structured diff between two exact production snapshots."""
        before = self.snapshot(edition_a)
        after = self.snapshot(edition_b)
        before_features = _dict(before.get("features"))
        after_features = _dict(after.get("features"))
        feature_rows = []
        for key in sorted(set(before_features) | set(after_features)):
            old_value, new_value = before_features.get(key), after_features.get(key)
            feature_rows.append({
                "feature": key, "from": old_value, "to": new_value, "changed": old_value != new_value,
            })
        changed_features = [row["feature"] for row in feature_rows if row["changed"]]
        before_guidance, after_guidance = _dict(before.get("guidance")), _dict(after.get("guidance"))
        before_skills, after_skills = self._skill_labels(before), self._skill_labels(after)
        before_deviations, after_deviations = self._deviation_labels(before), self._deviation_labels(after)
        guidance = {
            "posture": {"from": before_guidance.get("posture"), "to": after_guidance.get("posture"),
                        "changed": before_guidance.get("posture") != after_guidance.get("posture")},
            "skills": {"from": before_skills, "to": after_skills,
                       "added": sorted(set(after_skills) - set(before_skills)),
                       "removed": sorted(set(before_skills) - set(after_skills))},
            "deviations": {"from": before_deviations, "to": after_deviations,
                           "added": sorted(set(after_deviations) - set(before_deviations)),
                           "removed": sorted(set(before_deviations) - set(after_deviations))},
        }
        guidance["changed"] = bool(
            guidance["posture"]["changed"] or guidance["skills"]["added"] or guidance["skills"]["removed"]
            or guidance["deviations"]["added"] or guidance["deviations"]["removed"]
        )
        before_audit = _dict(_dict(before.get("evidence")).get("audit"))
        after_audit = _dict(_dict(after.get("evidence")).get("audit"))
        audit = {
            "from": before_audit.get("passed"), "to": after_audit.get("passed"),
            "changed": before_audit.get("passed") != after_audit.get("passed"),
            "warnings_from": _list(before_audit.get("warnings")),
            "warnings_to": _list(after_audit.get("warnings")),
        }
        before_unknowns, after_unknowns = _list(before.get("unknowns")), _list(after.get("unknowns"))
        unknowns = {
            "from": before_unknowns, "to": after_unknowns,
            "added": sorted(set(after_unknowns) - set(before_unknowns)),
            "removed": sorted(set(before_unknowns) - set(after_unknowns)),
        }
        before_artifacts = _dict(_dict(before.get("recipe")).get("artifacts"))
        after_artifacts = _dict(_dict(after.get("recipe")).get("artifacts"))
        artifacts_changed = sorted(
            key for key in set(before_artifacts) | set(after_artifacts)
            if before_artifacts.get(key) != after_artifacts.get(key)
        )
        parts = [f"{len(changed_features)} changed feature(s)"]
        if guidance["changed"]:
            parts.append("guidance changed")
        if audit["changed"]:
            parts.append(f"audit {before_audit.get('passed')} -> {after_audit.get('passed')}")
        if unknowns["added"] or unknowns["removed"]:
            parts.append(f"unknowns +{len(unknowns['added'])}/-{len(unknowns['removed'])}")
        return {
            "schema_version": 1,
            "from": self._edition_ref(before),
            "to": self._edition_ref(after),
            "features": feature_rows,
            "changed_features": changed_features,
            "guidance": guidance,
            "audit": audit,
            "unknowns": unknowns,
            "artifacts_changed": artifacts_changed,
            "summary": "; ".join(parts),
        }

    def verify(self, finding_id: str) -> dict[str, Any]:
        """Evidence for reviewing a finding's recorded fix edition."""
        finding = self.get_finding(finding_id)
        base_snapshot = self.snapshot(finding["edition_id"])
        base = self._edition_ref(base_snapshot)
        fix_id = finding.get("fix_edition_id")
        if not fix_id:
            return {
                "schema_version": 1,
                "finding_id": finding_id,
                "finding_status": finding.get("status"),
                "status": "no_fix_edition",
                "base": base,
                "fix": None,
                "checks": [],
                "relevant_features": [],
                "relevant_changes": [],
                "changed_features": [],
                "fix_check": None,
                "note": "Record a fix_edition_id before verifying a fix.",
            }
        try:
            fix_snapshot = self.snapshot(str(fix_id))
        except (OSError, ValueError) as error:
            return {
                "schema_version": 1,
                "finding_id": finding_id,
                "finding_status": finding.get("status"),
                "status": "missing_fix_edition",
                "base": base,
                "fix": None,
                "checks": [],
                "relevant_features": [],
                "relevant_changes": [],
                "changed_features": [],
                "fix_check": None,
                "error": str(error),
                "note": "The recorded fix edition is not available in the retained edition store.",
            }
        diff = self.compare(finding["edition_id"], str(fix_id))
        fix_check = self.check(str(fix_id))
        root = _dict(finding.get("root_cause"))
        shared = root.get("shared_entity")
        _rules, anchors = self._feature_rules(finding["facets"])
        relevant = set(anchors)
        if isinstance(shared, str) and ":" in shared:
            prefix = shared.split(":", 1)[0]
            feature = self.shared_entity_prefixes.get(prefix)
            if isinstance(feature, str):
                relevant.add(feature)
        relevant_changes = [
            row for row in diff["features"] if row["changed"] and row["feature"] in relevant
        ]
        fix_audit = _dict(_dict(fix_snapshot.get("evidence")).get("audit"))
        audit_passed = fix_audit.get("passed") is True
        no_blockers = int(fix_check.get("blocker_count") or 0) == 0
        cause_absent = None
        if isinstance(shared, str) and shared.strip():
            cause_absent = self._shared_entity_match(finding, _dict(fix_snapshot.get("features"))) is None
        checks = [
            {
                "id": "fix_edition_audit_passed",
                "passed": audit_passed,
                "detail": f"fix edition automated audit passed={fix_audit.get('passed')}",
            },
            {
                "id": "no_open_blockers_on_fix",
                "passed": no_blockers,
                "detail": f"{fix_check.get('blocker_count', 0)} open blocker(s) affect the fix edition",
            },
            {
                "id": "relevant_recipe_changed",
                "passed": bool(relevant_changes),
                "detail": ", ".join(sorted(row["feature"] for row in relevant_changes)) or "no relevant anchor feature changed",
            },
        ]
        if cause_absent is not None:
            checks.append({
                "id": "cause_entity_absent_from_fix",
                "passed": bool(cause_absent),
                "detail": f"shared entity {shared!r} {'is absent from' if cause_absent else 'is still present in'} the fix snapshot",
            })
        status = "ready_for_review" if audit_passed and no_blockers else "needs_attention"
        return {
            "schema_version": 1,
            "finding_id": finding_id,
            "finding_status": finding.get("status"),
            "status": status,
            "base": base,
            "fix": self._edition_ref(fix_snapshot),
            "checks": checks,
            "relevant_features": sorted(relevant),
            "relevant_changes": relevant_changes,
            "changed_features": diff["changed_features"],
            "cause_absent_from_fix": cause_absent,
            "fix_check": {
                key: fix_check[key]
                for key in ("status", "own_count", "shared_count", "open_count", "blocker_count", "warnings")
            },
            "diff_summary": diff["summary"],
            "note": "Signals support operator re-review of the exact fix edition; a style-data fix may change the implementation behind the same style id, so confirmation stays human/agent judgement.",
        }

    # ----- trust summary -----
    @staticmethod
    def _numeric_score(value: Any) -> float | None:
        if isinstance(value, bool) or value in (None, ""):
            return None
        try:
            score = float(value)
        except (TypeError, ValueError):
            return None
        return score if 0.0 <= score <= 10.0 else None

    def _rating_record(self, *, score: Any, judge: Any, scale: Any, origin: str, ref: str,
                       at: Any = None, edition_id: str | None = None) -> dict[str, Any] | None:
        numeric = self._numeric_score(score)
        if numeric is None or not ref:
            return None
        judge_name = str(judge or "operator")
        source = "operator" if judge_name == ASSESSOR_OPERATOR else "critic"
        scale_name = str(scale or ("operator-0-10" if source == "operator" else "unspecified"))
        record = {
            "score": numeric,
            "source": source,
            "judge": judge_name,
            "scale": scale_name,
            "calibrated": scale_name in self.calibrated_scales and (source == "operator" or scale_name != "operator-0-10"),
            "origin": origin,
            "ref": ref,
            "at": at,
        }
        if edition_id:
            record["edition_id"] = edition_id
        return record

    @staticmethod
    def _deliverable_edition_id(manifest: dict[str, Any], known: set[str]) -> str | None:
        candidates: list[str] = []
        path = manifest.get("path")
        if isinstance(path, str):
            candidates.append(path.split("/", 1)[0])
        for part in _list(manifest.get("parts")):
            if isinstance(part, dict) and isinstance(part.get("path"), str):
                candidates.append(part["path"].split("/", 1)[0])
        provenance = _dict(manifest.get("provenance"))
        if isinstance(provenance.get("ref"), str):
            match = re.search(r"(?:^|/)editions/([0-9a-f]{64})/", provenance["ref"])
            if match:
                candidates.append(match.group(1))
        return next((item for item in candidates if item in known), None)

    def _verdict_records(self, edition_ids: set[str]) -> list[dict[str, Any]]:
        records: list[dict[str, Any]] = []
        seen: set[tuple[str, str]] = set()

        def add(record: dict[str, Any]) -> None:
            edition_id = str(record.get("edition_id") or "")
            sha = str(record.get("sha256") or record.get("file") or "")
            if not edition_id or edition_id not in edition_ids or not sha:
                return
            key = (edition_id, sha)
            if key in seen:
                return
            seen.add(key)
            records.append(record)

        deliverables_root = self.store_dir / ".deliverables"
        if deliverables_root.is_dir():
            for manifest_path in sorted(deliverables_root.glob("*/*/manifest.json")):
                manifest = _read_json(manifest_path)
                if not isinstance(manifest, dict):
                    continue
                edition_id = self._deliverable_edition_id(manifest, edition_ids)
                if not edition_id:
                    continue
                verdicts_dir = manifest_path.parent / "verdicts"
                if not verdicts_dir.is_dir():
                    continue
                for verdict_path in sorted(verdicts_dir.glob("*.json")):
                    verdict = _read_json(verdict_path)
                    # A verdict this ledger wrote from one of its own findings is not evidence to import back.
                    if not isinstance(verdict, dict) or deliverables.is_finding_ref(verdict.get("ref")):
                        continue
                    add({
                        "origin": "deliverable-verdict",
                        "sha256": digest(verdict_path),
                        "edition_id": edition_id,
                        "deliverable_id": verdict.get("deliverable_id") or manifest.get("deliverable_id"),
                        "version": verdict.get("version") or manifest.get("version"),
                        "decision": verdict.get("decision"),
                        "aspect": verdict.get("aspect"),
                        "score": verdict.get("score"),
                        "scale": verdict.get("scale"),
                        "judge": verdict.get("judge"),
                        "note": verdict.get("note"),
                        "publish_as_is": verdict.get("publish_as_is"),
                        "at": verdict.get("at"),
                        "ref": verdict.get("ref"),
                        "file": verdict_path.name,
                    })

        reviews_path = self.store_dir / "reviews" / "manifest.json"
        if reviews_path.is_file():
            reviews = _read_json(reviews_path)
            if isinstance(reviews, dict):
                hash_to_editions: dict[str, set[str]] = {}
                for edition_id in edition_ids:
                    manifest = _read_json(self.store_dir / edition_id / ".edition.json")
                    if not isinstance(manifest, dict):
                        continue
                    for mapping in ("files", "files_sha256"):
                        for value in _dict(manifest.get(mapping)).values():
                            if isinstance(value, str):
                                hash_to_editions.setdefault(value, set()).add(edition_id)
                for row in _list(reviews.get("verdicts")):
                    if not isinstance(row, dict):
                        continue
                    matched: set[str] = set()
                    manifest_sha = str(row.get("manifest_sha256") or "")
                    if manifest_sha in edition_ids:
                        matched.add(manifest_sha)
                    subject = row.get("subject_sha256")
                    if isinstance(subject, str):
                        matched.update(hash_to_editions.get(subject, set()))
                    for edition_id in sorted(matched):
                        add({
                            "origin": "review-manifest",
                            "sha256": str(row.get("sha256") or row.get("file") or ""),
                            "edition_id": edition_id,
                            "deliverable_id": row.get("deliverable_id"),
                            "version": row.get("version"),
                            "decision": row.get("decision"),
                            "aspect": row.get("aspect"),
                            "score": row.get("score"),
                            "scale": row.get("scale"),
                            "judge": row.get("judge"),
                            "note": row.get("note"),
                            "publish_as_is": row.get("publish_as_is"),
                            "at": row.get("at"),
                            "ref": row.get("ref"),
                            "file": row.get("file"),
                        })
        return records

    def _rating_evidence(self, edition_ids: set[str]) -> dict[str, list[dict[str, Any]]]:
        evidence: dict[str, list[dict[str, Any]]] = {}
        seen: set[str] = set()

        def add(edition_id: str, record: dict[str, Any] | None) -> None:
            if record is None or edition_id not in edition_ids or record["ref"] in seen:
                return
            seen.add(record["ref"])
            evidence.setdefault(edition_id, []).append(record)

        # Read the original verdict before its imported message. Preserve its
        # scale and aspect even if the note happens to mention another facet.
        aliases = {v: k for k, v in self.shared_record.get("aspects", {}).items()}
        for record in self._verdict_records(edition_ids):
            edition_id = str(record.get("edition_id") or "")
            rating = self._rating_record(
                score=record.get("score"), judge=record.get("judge"), scale=record.get("scale"),
                origin=str(record.get("origin") or "verdict"),
                ref=str(record.get("sha256") or record.get("file") or ""),
                at=record.get("at"), edition_id=edition_id)
            if rating:
                aspect = record.get("aspect") or OVERALL
                rating["facet"] = aliases.get(aspect, aspect)
                add(edition_id, rating)

        for finding in self.findings():
            edition_id = str(finding.get("edition_id") or "")
            source = _dict(finding.get("source"))
            imported = source.get("kind") == VERDICT_SOURCE_KIND
            operator = self.assessor(finding) == ASSESSOR_OPERATOR
            covers = {m["cover"] for m in finding["marks"] if m.get("cover")}
            for aspect, score in finding["ratings"].items():
                facet = aspect
                if aspect == OVERALL and imported:
                    facet = source.get("aspect") or OVERALL
                elif aspect == OVERALL and covers and finding["facets"] == ["cover"]:
                    facet = "cover"
                    if facet in finding["ratings"]:
                        continue
                rating = self._rating_record(
                    score=score, judge="operator" if operator else "critic:" + str(finding.get("actor")),
                    scale=source.get("scale") if imported else ("operator-0-10" if operator else "unspecified"),
                    origin="finding", ref=source.get("sha256") if imported else f"{finding['id']}:{aspect}",
                    at=finding.get("updated_at") or finding.get("created_at"), edition_id=edition_id)
                if rating:
                    rating.update(facet=aliases.get(facet, facet), covers=covers)
                    add(edition_id, rating)
        return evidence

    def import_verdicts(self, *, actor: str = "operator-verdict-import") -> dict[str, Any]:
        """Import exact operator/critic deliverable verdicts as structured findings."""
        edition_ids = {str(item.get("edition_id")) for item in self.snapshots()}
        records = self._verdict_records(edition_ids)
        existing = {
            (str(_dict(item.get("source")).get("sha256") or ""), str(item.get("edition_id") or ""))
            for item in self.findings()
        }
        created: list[str] = []
        existing_count = 0
        ignored: list[dict[str, Any]] = []
        for record in records:
            key = (str(record.get("sha256") or ""), str(record.get("edition_id") or ""))
            if key in existing:
                existing_count += 1
                continue
            note = str(record.get("note") or "").strip()
            decision = str(record.get("decision") or "").strip() or None
            judge = str(record.get("judge") or "operator")
            score = self._numeric_score(record.get("score"))
            if not note and decision not in {"revise", "reject"} and not (score is not None and score <= 4):
                ignored.append({
                    "origin": record.get("origin"),
                    "sha256": record.get("sha256"),
                    "edition_id": record.get("edition_id"),
                    "reason": "no qualitative note or revision decision",
                })
                continue
            statement = note or (
                f"Review verdict: {decision or 'rate_only'}"
                + (f" ({score:g}/10)" if score is not None else "")
            )
            facets = self._infer_facets(statement) or [FALLBACK_FACET]
            if decision in {"revise", "reject"} or (score is not None and score <= 4):
                kind, severity = "defect", "high"
            elif decision == "approve":
                kind, severity = "decision", "note"
            else:
                kind, severity = "decision", "low"
            rating = int(score) if score is not None and score.is_integer() else None
            source = {
                "kind": "book-studio.quality-verdict",
                "origin": record.get("origin"),
                "sha256": record.get("sha256"),
                "ref": record.get("ref"),
                "file": record.get("file"),
                "deliverable_id": record.get("deliverable_id"),
                "version": record.get("version"),
                "decision": record.get("decision"),
                "score": record.get("score"),
                "aspect": record.get("aspect"),
                "scale": record.get("scale"),
                "judge": record.get("judge"),
                "publish_as_is": record.get("publish_as_is"),
                "at": record.get("at"),
            }
            payload = {
                "edition_id": record.get("edition_id"),
                "facets": facets,
                "kind": kind,
                "severity": severity,
                "status": "open",
                "statement": statement,
                "ratings": {OVERALL: rating} if rating is not None else {},
                "root_cause": {"class": "unknown", "note": "Imported review evidence; root cause not triaged."},
                "tags": [
                    "imported-verdict",
                    str(record.get("origin") or "verdict"),
                    "critic" if judge.startswith("critic") else "operator",
                    *([decision] if decision else []),
                ],
                "source": source,
                "evidence": [value for value in (record.get("ref"), record.get("file")) if value],
            }
            if decision in self.decisions:
                payload["decision"] = decision
            finding = self.create_finding(payload, actor=actor)
            created.append(finding["id"])
            existing.add(key)
        return {
            "schema_version": 1,
            "considered": len(records),
            "created": created,
            "created_count": len(created),
            "existing_count": existing_count,
            "ignored": ignored,
            "ignored_count": len(ignored),
            "already_imported": len(created) == 0,
        }

    # ----- resolved agent guidance prompt -----
    @staticmethod
    def evidence_line(item: dict[str, Any]) -> str:
        """One agent-readable line for a check row: facets, triage, ratings, marks and attachments."""
        facets = "+".join(_list(item.get("facets"))) or str(item.get("facet") or FALLBACK_FACET)
        line = (f"- [{item.get('scope')}/{facets}/{item.get('severity')}/{item.get('status')}"
                + (f"/{item['decision']}" if item.get("decision") else "") + f"] {item.get('title')}")
        if item.get("statement") and item.get("statement") != item.get("title"):
            line += f": {item.get('statement')}"
        if item.get("ratings_text"):
            line += f" | ratings: {item['ratings_text']}"
        if _list(item.get("mark_descriptions")):
            line += " | marks: " + "; ".join(_list(item["mark_descriptions"]))
        if _list(item.get("attachments")):
            line += " | attachments: " + ", ".join(
                f"{entry.get('name')} ({entry.get('id')})" for entry in item["attachments"])
        return line

    def resolve_prompt(self, *, posture: str | None = None, template_id: str | None = None,
                       book_type: str | None = None, skills: list[str] | None = None,
                       edition_id: str | None = None, deviations: list[dict[str, Any]] | None = None,
                       ambition: str | None = None, study: dict[str, Any] | None = None,
                       cover_style: str | None = None, illustration_style: str | None = None,
                       practice: bool = False, dimensions: dict[str, Any] | None = None) -> dict[str, Any]:
        """Return an agent-ready prompt for the selected guidance posture and context.

        Postures live in quality config so the same directive text drives skills,
        CLI/API callers and recorded production snapshots. Hard invariants always
        apply; deviations stay visible instead of silently overriding guidance.
        """
        postures = _dict(self.config.get("postures"))
        name = posture or ""
        if not name and edition_id:
            recorded = _dict(self.snapshot(edition_id).get("guidance")).get("posture")
            if isinstance(recorded, str) and recorded and recorded != "unrecorded":
                name = recorded
        if not name:
            name = str(self.config.get("default_posture") or "adaptive")
        if name == "unrecorded" or name not in postures:
            raise QualityError(f"posture must be one of: {', '.join(sorted(k for k in postures if k != 'unrecorded'))}")
        definition = _dict(postures.get(name))
        defaults = _dict(self.config.get("guidance_defaults"))
        by_template = _dict(defaults.get("skills_by_template"))
        selected: list[str] = []

        def add_skill(value: Any) -> None:
            if isinstance(value, dict):
                value = value.get("id")
            if isinstance(value, str) and value.strip() and value.strip() not in selected:
                selected.append(value.strip())

        if template_id:
            template_skills = _list(by_template.get(template_id))
            for item in template_skills:
                add_skill(item)
        if not selected:
            for item in _list(by_template.get("default")):
                add_skill(item)
        for item in _list(skills):
            add_skill(item)

        snapshot: dict[str, Any] | None = None
        check_result: dict[str, Any] | None = None
        if edition_id:
            snapshot = self.snapshot(edition_id)
            check_result = self.check(edition_id)
            book = _dict(snapshot.get("book"))
            template_id = template_id or book.get("template_id")
            book_type = book_type or book.get("book_type")
            for item in _list(_dict(snapshot.get("guidance")).get("skills")):
                add_skill(item)
            if template_id and not selected:
                for item in _list(by_template.get(template_id)):
                    add_skill(item)

        invariants = [str(item) for item in _list(self.config.get("invariants")) if item]
        normalized_deviations = []
        for item in _list(deviations):
            if isinstance(item, str) and item.strip():
                normalized_deviations.append({"note": item.strip()})
            elif isinstance(item, dict) and item.get("note"):
                normalized_deviations.append({k: v for k, v in item.items() if v is not None})

        lines = [str(definition.get("prompt_template") or definition.get("directive") or "")]
        lines.append("")
        lines.append(f"Guidance posture: {name} ({definition.get('label') or name}).")
        references = []
        retained = []
        styles = []
        if dimensions is None:
            dimensions = self.trust()["dimensions"] if template_id or book_type or snapshot or cover_style or illustration_style else {}
        if snapshot:
            # Portfolio consumes this ledger, so resolve the editorial context at call time.
            from .portfolio import concept_base_title, load_config, pdf_review, slug_key
            key = slug_key(concept_base_title(str(book.get("title") or ""))) or book.get("key")
            portfolio = load_config()
            book_type = book_type or pdf_review(portfolio, snapshot).get("book_type") or portfolio.get("legacy_book_types", {}).get(key)
            brief = portfolio.get("production_briefs", {}).get(key)
            if not practice:
                lines.append(f"Production brief — {brief}" if brief else
                             "Library example. Use this edition to study craft. Register a full reader brief before counting production progress.")
            # Preserve earlier feedback as regression questions, never as
            # verdicts on an edition the reviewer has not seen.
            siblings = {s["edition_id"] for s in self.snapshots() if s["edition_id"] != edition_id
                        and key and slug_key(concept_base_title(str(s["book"].get("title") or ""))) == key}
            current = {item["id"] for field in ("own_findings", "shared_findings")
                       for item in check_result.get(field, [])}
            for item in self.findings() if siblings else []:
                if item["edition_id"] in siblings and item["id"] not in current and not self.is_closed(item):
                    lines.append(f"Recheck another edition’s concern [{item['edition_id'][:8]} / {item['id']}] "
                                 f"without assuming it persists — {item.get('statement') or item.get('title')}")
            styles = _list(_dict(snapshot.get("features")).get("cover_styles"))
        elif study:
            styles = [study["cover_style"]]
            lines.append(f"Library study — {study['title']}. {study['task']} Compare {styles[0]} with an independent cover direction. Retain the complete study under this exact title with the model and route. Request review of the whole edition and separate cover ratings. Do not count it toward production.")
        elif not practice:
            lines.append("Define the reader, full scope and ending or final task. Register the brief in Book Studio config/portfolio.json. Uncommissioned trials enter the example library.")
        if cover_style:
            styles = [cover_style]
        if styles:
            trust = {row["id"]: row["trust_state"] for row in dimensions["cover_styles"]["items"]}
            lines.append("Book cover evidence — " + ", ".join(f"{s} ({trust.get(s, 'unrecorded')})" for s in styles))
            retained = book_references(styles, dimensions["cover_styles"]["items"], self.snapshots(), self.store_dir)
            if retained:
                lines.append("Inspect these retained Book Studio wraps first. Edition ratings describe the whole work and do not approve any individual cover. Check title, spine and back at print size.")
                for ref in retained:
                    lines.append(f"- {ref['style']} · edition {ref['edition_id']} — {ref['path']}")
            references = web_references(styles, _dict(self.config.get("web_style_references")),
                                        {ref["style"] for ref in retained})
            if references:
                lines.append("Optional Web Studio studies. Inspect the specimens for visual grammar only. Compare with a distinct direction. Recompose live title, spine and back copy at print size. Record revisions actually used. Web examples carry no book approval.")
                for ref in references:
                    lines.append(f"- {ref['style']}@{ref['revision']} for {', '.join(ref['alternatives_for'])} — {ref['path']}")
        matches = {"templates": [template_id], "book_types": [book_type], "cover_styles": styles,
                   "illustration_styles": [illustration_style] if illustration_style else _list(_dict((snapshot or {}).get("features")).get("illustration_styles"))}
        evidence = [dict(row, dimension=dim) for dim, keys in matches.items()
                    for row in dimensions.get(dim, {}).get("items", []) if row["id"] in keys]
        seen = set()
        for row in evidence:
            library = row["library"]
            if not library["editions"]:
                continue
            scores = library["ratings"]
            mean = scores["calibrated_average"]
            score = f"{mean}/10 across {scores['calibrated_count']} calibrated ratings" if mean is not None else "no calibrated ratings"
            lines.append(f"Library context for {row['id']} — {library['briefs']} briefs, {score}. Scores concern editions, not individual style votes.")
            for finding in library["open_reviews"]:
                if finding["edition_id"] != edition_id and finding["id"] not in seen:
                    lines.append(f"Test this prior concern on the new work [{finding['id']}] — {finding['statement']}")
                    seen.add(finding["id"])
        if ambition:
            lines.append(f"Ambition: {str(ambition).strip()}")
        if template_id or book_type:
            context = []
            if template_id:
                context.append(f"template={template_id}")
            if book_type:
                context.append(f"book_type={book_type}")
            if edition_id:
                context.append(f"edition={edition_id}")
            lines.append("Book context: " + ", ".join(context) + ".")
        if selected:
            lines.append("Selected skills (launchpads and strong starting guidance, not ceilings):")
            for skill in selected:
                lines.append(f"- {skill}")
        if invariants:
            lines.append("Hard invariants that apply in every posture:")
            for invariant in invariants:
                lines.append(f"- {invariant}")
        if normalized_deviations:
            lines.append("Recorded departures and stronger alternatives:")
            for item in normalized_deviations:
                note = str(item.get("note"))
                why = item.get("why")
                lines.append(f"- {note}" + (f" — {why}" if why else ""))
        if snapshot:
            guidance = _dict(snapshot.get("guidance"))
            if guidance.get("directive"):
                lines.append("")
                lines.append(f"Posture directive: {guidance.get('directive')}")
        if check_result:
            open_items = _list(check_result.get("own_findings")) + _list(check_result.get("shared_findings"))
            flags = _list(check_result.get("flags"))
            if open_items or flags:
                lines.append("")
                lines.append("Current review evidence to resolve (do not ignore or duplicate):")
                for item in open_items:
                    lines.append(self.evidence_line(item))
                for flag in flags:
                    lines.append(f"- [flag/{flag.get('status')}] {flag.get('finding_title')} — {flag.get('why')}")
        lines.append("")
        lines.append("Record every departure from selected guidance, the stronger alternative you chose, and your craft decisions in the production snapshot so the exact edition stays honest and reviewable.")
        return {
            "schema_version": 1,
            "posture": name,
            "label": definition.get("label"),
            "summary": definition.get("summary"),
            "directive": definition.get("directive"),
            "book_references": retained,
            "web_references": references,
            "matched_evidence": evidence,
            "prompt_template": definition.get("prompt_template"),
            "prompt": "\n".join(lines).strip() + "\n",
            "skills": selected,
            "invariants": invariants,
            "deviations": normalized_deviations,
            "template_id": template_id,
            "book_type": book_type,
            "edition_id": edition_id,
            "check": check_result,
        }

    @staticmethod
    def _rating_summary(ratings: list[dict[str, Any]]) -> dict[str, Any]:
        calibrated = [item for item in ratings if item.get("calibrated")]
        average_rows = calibrated or ratings
        average = round(sum(item["score"] for item in average_rows) / len(average_rows), 2) if average_rows else None
        calibrated_average = round(sum(item["score"] for item in calibrated) / len(calibrated), 2) if calibrated else None
        return {
            "count": len(ratings),
            "calibrated_count": len(calibrated),
            "operator_count": sum(1 for item in ratings if item.get("source") == "operator"),
            "critic_count": sum(1 for item in ratings if item.get("source") == "critic"),
            "average": average,
            "calibrated_average": calibrated_average,
            "sources": sorted({str(item.get("origin")) for item in ratings if item.get("origin")}),
            "scales": sorted({str(item.get("scale")) for item in ratings if item.get("scale")}),
        }

    def trust(self) -> dict[str, Any]:
        snapshots = self.snapshots()
        findings = self.findings()
        open_findings = [item for item in findings if not self.is_closed(item)]
        edition_ids = {str(item.get("edition_id")) for item in snapshots}
        ratings_by_edition = self._rating_evidence(edition_ids)
        by_entity: dict[str, list[dict[str, Any]]] = {}
        for finding in open_findings:
            shared = _dict(finding.get("root_cause")).get("shared_entity")
            if isinstance(shared, str) and ":" in shared:
                by_entity.setdefault(shared, []).append(finding)
        policy = self.trust_policy
        min_editions = int(policy.get("min_verified_editions", 2))
        min_ratings = int(policy.get("min_verified_ratings", 1))
        threshold = float(policy.get("verified_min_average", 7.0))

        def entry_state(editions: int, audit_passed: int, open_items: list[dict[str, Any]],
                        ratings: list[dict[str, Any]]) -> tuple[str, list[str]]:
            if editions == 0:
                return "unrecorded", ["no retained editions"]
            reasons = [f"{editions} retained edition(s), {audit_passed} audit-passed"]
            high_open = [item for item in open_items if item.get("severity") in self.high_severities]
            if high_open:
                reasons.append(f"{len(high_open)} open high-severity finding(s)")
                return "experimental", reasons
            if audit_passed < editions:
                reasons.append(f"{editions - audit_passed} edition(s) failed or lack automated audit")
                return "experimental", reasons
            if ratings:
                calibrated = [item for item in ratings if item.get("calibrated")]
                if not calibrated:
                    reasons.append(f"{len(ratings)} uncalibrated rating(s); no operator or calibrated critic score")
                    return "experimental", reasons
                average = sum(r["score"] for r in calibrated) / len(calibrated)
                reasons.append(f"{len(calibrated)} calibrated rating(s), mean {average:.2f}/10")
                if editions >= min_editions and len(calibrated) >= min_ratings and average >= threshold:
                    reasons.append("meets verification policy")
                    return "verified", reasons
                reasons.append("evidence is thin, below threshold or limited to one brief")
                return "experimental", reasons
            if audit_passed == editions:
                reasons.append("automated checks pass; no calibrated operator or critic judgement recorded")
                return "audit-passed", reasons
            return "unrecorded", reasons

        from .portfolio import concept_base_title, load_config, pdf_review, slug_key
        portfolio = load_config()
        briefs = portfolio.get("production_briefs", {})
        titles = {}
        library_ids = set()
        for snapshot in snapshots:
            book = _dict(snapshot.get("book"))
            key = slug_key(concept_base_title(str(book.get("title") or ""))) or book.get("key")
            if key:
                titles[snapshot["edition_id"]] = key
                if key not in briefs:
                    library_ids.add(snapshot["edition_id"])
        library_reviews = sorted((item for item in open_findings if item.get("edition_id") in library_ids),
                                 key=lambda item: (item.get("severity") in self.high_severities, item.get("updated_at") or ""), reverse=True)
        dimensions: dict[str, dict[str, dict[str, Any]]] = {
            "book_types": {}, "agents": {}, "executions": {}, "task_models": {},
            "templates": {}, "cover_styles": {}, "illustration_styles": {},
            "routes": {}, "models": {}, "skills": {}, "postures": {}, "review_facets": {},
        }

        def ensure(dim: str, key: str) -> dict[str, Any]:
            return dimensions[dim].setdefault(key, {
                "editions": set(), "audit_passed_editions": set(), "unknown_fields": set(),
            })

        for snapshot in snapshots:
            edition_id = snapshot.get("edition_id")
            features = _dict(snapshot.get("features"))
            audit = _dict(_dict(snapshot.get("evidence")).get("audit"))
            passed = audit.get("passed") is True
            unknowns = _list(snapshot.get("unknowns"))

            def add(dim: str, values: list[Any]) -> None:
                for value in values:
                    if not value:
                        continue
                    bucket = ensure(dim, str(value))
                    bucket["editions"].add(edition_id)
                    if passed:
                        bucket["audit_passed_editions"].add(edition_id)
                    bucket["unknown_fields"].update(str(item).split(":", 1)[0] for item in unknowns)

            add("templates", [features.get("template_id")])
            add("book_types", [features.get("book_type") or _dict(snapshot.get("book")).get("book_type")
                               or pdf_review(portfolio, snapshot).get("book_type") or portfolio.get("legacy_book_types", {}).get(titles.get(edition_id))])
            add("cover_styles", _list(features.get("cover_styles")))
            add("illustration_styles", _list(features.get("illustration_styles")))
            add("routes", _list(features.get("routes")))
            add("models", _list(features.get("models")))
            add("agents", _list(features.get("agents")))
            add("executions", _list(features.get("executions")))
            credits = _dict(_dict(snapshot.get("recipe")).get("credits"))
            add("task_models", [f"{task['task']} · {task['model']}" for task in credits.get("tasks", []) if task["model"]])
            guidance = _dict(snapshot.get("guidance"))
            # Older default sheets have the stock note but no source field.
            if guidance.get("source") != "launchpad" and not str(guidance.get("note", "")).startswith(
                    "No explicit guidance block"):
                add("skills", [skill_key(skill) for skill in guidance.get("skills", [])
                               if skill.get("id") and skill.get("usage") in {"applied", "adapted"}])
            add("review_facets", [r["facet"] for r in ratings_by_edition.get(edition_id, [])] +
                [facet for f in findings if f["edition_id"] == edition_id for facet in f["facets"]])
            add("postures", [features.get("posture")])

        by_id = {s["edition_id"]: s for s in snapshots}

        def matches(dim, key, edition_id, rating):
            facet = rating["facet"]
            if dim == "review_facets":
                return facet == key
            if dim == "skills":
                return facet in policy.get("skill_facets", {}).get(key.split("@")[0], [])
            if dim in {"cover_styles", "illustration_styles"}:
                if facet != ("cover" if dim == "cover_styles" else "illustration"):
                    return False
                snapshot = by_id[edition_id]
                if dim == "cover_styles" and rating.get("covers"):
                    covers = snapshot["recipe"]["styles"]["covers"]
                    return {c.get("style_id") for c in covers if c.get("name") in rating["covers"]} == {key}
                return len(snapshot["features"][dim]) == 1
            return facet == OVERALL or (dim in {"book_types", "templates"} and facet != "cover")

        configured = {feature: prefix for prefix, feature in self.shared_entity_prefixes.items() if isinstance(feature, str)}
        configured.update(templates="template", book_types="book-type")
        output: dict[str, Any] = {}
        for dim, buckets in dimensions.items():
            rows = []
            for key, bucket in sorted(buckets.items()):
                prefix = configured.get(dim, dim)
                shared_keys = {f"{prefix}:{key}"}
                if dim == "skills" and "@" in key:
                    shared_keys.add(f"{prefix}:{key.split('@', 1)[0]}")
                open_by_id: dict[str, dict[str, Any]] = {}
                for shared_key in shared_keys:
                    for item in by_entity.get(shared_key, []):
                        open_by_id[str(item.get("id"))] = item
                if dim in {"review_facets", "skills", "cover_styles", "illustration_styles"}:
                    for f in open_findings:
                        if f["edition_id"] in bucket["editions"] and any(
                            matches(dim, key, f["edition_id"], {"facet": facet, "covers": {
                                m["cover"] for m in f["marks"] if m.get("cover")}})
                            for facet in self.concern_facets(f)):
                            open_by_id[f["id"]] = f
                open_items = list(open_by_id.values())
                editions = len(bucket["editions"])
                audit_passed = len(bucket["audit_passed_editions"])
                bucket_ratings: dict[str, dict[str, Any]] = {}
                for edition_id in bucket["editions"]:
                    for rating in ratings_by_edition.get(str(edition_id), []):
                        if not matches(dim, key, edition_id, rating):
                            continue
                        bucket_ratings.setdefault(str(rating["ref"]), {**rating, "edition_id": edition_id})
                ratings = list(bucket_ratings.values())
                state, reasons = entry_state(editions, audit_passed, open_items, ratings)
                distinct = {titles[e] for e in bucket["editions"] if e in titles}
                rated = {titles[r["edition_id"]] for r in ratings if r["calibrated"] and r["edition_id"] in titles}
                if state == "verified" and len(rated) < int(policy.get("min_verified_briefs", 2)):
                    state = "experimental"
                    reasons[-1] = "too few distinct briefs with calibrated ratings"
                reference_editions = []
                if dim == "cover_styles" and state == "verified":
                    scores = {e: self._rating_summary([r for r in ratings if r["edition_id"] == e])["calibrated_average"]
                              for e in bucket["audit_passed_editions"]}
                    reference_editions = sorted((e for e, score in scores.items() if score is not None and score >= threshold),
                                                key=lambda e: (-scores[e], e))
                examples = bucket["editions"] & library_ids
                example_ratings = {r["ref"]: r for r in ratings if r["edition_id"] in examples}
                reviews = [{"id": f["id"], "edition_id": f["edition_id"],
                            "statement": str(f.get("desired_outcome") or f.get("statement") or f.get("title"))[:400]}
                           for f in library_reviews if f["edition_id"] in examples and (dim not in {"review_facets", "skills", "cover_styles", "illustration_styles"} or f["id"] in open_by_id)][:2]
                rows.append({
                    "id": key,
                    "editions": editions,
                    "briefs": len(distinct), "rated_briefs": len(rated),
                    **({"reference_editions": reference_editions} if dim == "cover_styles" else {}),
                    "library": {"editions": len(examples), "briefs": len({titles[e] for e in examples}),
                                "ratings": self._rating_summary(list(example_ratings.values())), "open_reviews": reviews},
                    "audit_passed": audit_passed,
                    "audit_failed": editions - audit_passed,
                    "open_findings": len(open_items),
                    "open_blockers": sum(1 for item in open_items if item.get("severity") in self.high_severities),
                    "ratings": self._rating_summary(ratings),
                    "trust_state": state,
                    "reasons": reasons,
                    "unknown_fields": sorted(bucket["unknown_fields"]),
                })
            output[dim] = {"count": len(rows), "items": rows}
        unique_ratings: dict[str, dict[str, Any]] = {}
        for rows in ratings_by_edition.values():
            for rating in rows:
                unique_ratings.setdefault(str(rating["ref"]), rating)
        calibrated_total = sum(1 for item in unique_ratings.values() if item.get("calibrated"))
        # A retained study leaves the generation queue. Its next work is review.
        planned = []
        for study in self.config.get("library_studies", []):
            key = slug_key(study["title"])
            if key in titles.values() or key in briefs:
                continue
            targets = {"book_types": study["book_type"], "cover_styles": study["cover_style"]}
            gaps = []
            for dim, target in targets.items():
                row = next((r for r in output[dim]["items"] if r["id"] == target), None)
                if row and row["trust_state"] == "verified":
                    continue
                lib = row["library"] if row else {}
                gaps.append({"dimension": dim, "id": target, "briefs": lib.get("briefs", 0),
                             "mean": lib.get("ratings", {}).get("calibrated_average"),
                             "reviews": lib.get("open_reviews", [])})
            if gaps:
                resolved = self.resolve_prompt(book_type=study["book_type"], template_id=study["book_type"],
                                               study=study, dimensions=output)
                planned.append({**study, "key": key, "gaps": gaps, "prompt": resolved["prompt"]})
        planned.sort(key=lambda job: (not any(g["reviews"] for g in job["gaps"]),
                                      min((g["mean"] for g in job["gaps"] if g["mean"] is not None), default=11),
                                      sum(g["briefs"] for g in job["gaps"]), job["key"]))
        return {
            "schema_version": TRUST_SCHEMA,
            "note": "Trust states join retained audit evidence, open findings and calibrated operator/critic ratings under the policy in config/quality.json. Uncalibrated or single-brief evidence remains experimental.",
            "policy": policy,
            "totals": {
                "editions": len(snapshots),
                "findings": len(findings),
                "open_findings": len(open_findings),
                "blockers": sum(1 for item in open_findings if item.get("severity") == "blocker"),
                "ratings": len(unique_ratings),
                "calibrated_ratings": calibrated_total,
            },
            "states": self.config.get("trust_states", []),
            "dimensions": output,
            "library_plan": planned,
        }

    # ----- offline review import -----
    def import_review(self, payload: dict[str, Any], *, actor: str = "operator-import") -> dict[str, Any]:
        if not isinstance(payload, dict) or payload.get("schema") != "book-review-feedback/v1":
            raise QualityError("expected a book-review-feedback/v1 export")
        export_sha = canonical_digest(payload)
        import_path = self.root / "imports" / f"{export_sha}.json"
        existing_import = _read_json(import_path)
        if isinstance(existing_import, dict):
            return {**existing_import, "already_imported": True}
        created: list[str] = []
        skipped: list[dict[str, str]] = []
        snapshot_ids = {str(item.get("edition_id")) for item in self.snapshots()}

        def import_item(source_key: str, edition_id: str, title: str | None, item: dict[str, Any], *,
                        interactive: bool = False) -> None:
            if not EDITION_ID.fullmatch(edition_id) or edition_id not in snapshot_ids:
                skipped.append({"source": source_key, "edition_id": edition_id, "reason": "edition not in snapshot store"})
                return
            notes = str(item.get("notes") or "").strip()
            decision = str(item.get("decision") or "").strip() or None
            rating_value = item.get("rating")
            rating = None
            if rating_value not in (None, ""):
                try:
                    rating = int(str(rating_value))
                except ValueError:
                    rating = None
                if rating is not None and not 0 <= rating <= 10:
                    rating = None
            best_cover = str(item.get("bestCover") or "").strip()
            if not notes and not decision and rating is None and not best_cover:
                return
            facets = ["interactive"] if interactive else (self._infer_facets(notes) or [FALLBACK_FACET])
            ratings = {OVERALL: rating} if rating is not None else {}
            if notes:
                finding = self.create_finding({
                    "edition_id": edition_id,
                    "facets": facets,
                    "kind": "defect" if decision in {"revise", "reject"} or not decision else "decision",
                    "severity": "high" if decision in {"revise", "reject"} else "medium",
                    "statement": notes,
                    "decision": decision,
                    "ratings": ratings,
                    "title": f"{title or edition_id[:12]} — review note",
                    "tags": ["imported-review", f"source:{source_key}"],
                    "source": {"kind": "book-review-feedback/v1", "export_sha256": export_sha, "item": source_key},
                }, actor=actor)
                created.append(finding["id"])
            elif decision or rating is not None:
                finding = self.create_finding({
                    "edition_id": edition_id,
                    "facets": facets,
                    "kind": "decision",
                    "severity": "medium",
                    "statement": f"Operator decision: {decision or 'no decision'}{f' ({rating}/10)' if rating is not None else ''}",
                    "decision": decision,
                    "ratings": ratings,
                    "title": f"{title or edition_id[:12]} — review decision",
                    "tags": ["imported-review", f"source:{source_key}"],
                    "source": {"kind": "book-review-feedback/v1", "export_sha256": export_sha, "item": source_key},
                }, actor=actor)
                created.append(finding["id"])
            if best_cover:
                finding = self.create_finding({
                    "edition_id": edition_id,
                    "facets": ["cover"],
                    "kind": "preference",
                    "severity": "note",
                    "marks": [{"type": "cover", "cover": best_cover}],
                    "statement": f"Preferred cover direction: {best_cover}",
                    "decision": "keep",
                    "tags": ["imported-review", "best-cover", f"source:{source_key}"],
                    "source": {"kind": "book-review-feedback/v1", "export_sha256": export_sha, "item": f"{source_key}:bestCover"},
                }, actor=actor)
                created.append(finding["id"])
            votes = item.get("covers")
            if isinstance(votes, dict):
                for cover_key, vote in sorted(votes.items()):
                    if not vote:
                        continue
                    finding = self.create_finding({
                        "edition_id": edition_id,
                        "facets": ["cover"],
                        "kind": "preference",
                        "severity": "note",
                        "marks": [{"type": "cover", "cover": str(cover_key)}],
                        "statement": f"Cover direction {cover_key}: {vote}",
                        "tags": ["imported-review", "cover-vote", f"source:{source_key}"],
                        "source": {"kind": "book-review-feedback/v1", "export_sha256": export_sha, "item": f"{source_key}:cover:{cover_key}"},
                    }, actor=actor)
                    created.append(finding["id"])

        for proof_id, item in sorted(_dict(payload.get("proofs")).items()):
            if not isinstance(item, dict):
                continue
            import_item(f"proof:{proof_id}", str(item.get("proof_id") or proof_id), item.get("title"), item)
        for interactive_id, item in sorted(_dict(payload.get("interactive")).items()):
            if not isinstance(item, dict):
                continue
            import_item(f"interactive:{interactive_id}", str(item.get("interactive_id") or interactive_id),
                        item.get("title"), item, interactive=True)
        for group_key, item in sorted(_dict(payload.get("catalog_groups")).items()):
            if not isinstance(item, dict):
                continue
            import_item(f"group:{group_key}", str(item.get("edition_id") or ""), item.get("title"), item)

        result = {
            "schema_version": 1,
            "export_sha256": export_sha,
            "created": created,
            "created_count": len(created),
            "skipped": skipped,
            "skipped_count": len(skipped),
            "overall": _dict(payload.get("overall")),
            "already_imported": False,
        }
        with self._write_lock():
            _atomic_write(import_path, result)
        return result


def catalog_quality_summary(store_dir: Path) -> dict[str, Any]:
    """Read the sibling quality ledger for catalog summaries without rebuilding snapshots."""
    root = Path(store_dir).expanduser().resolve().parent / "quality"
    result: dict[str, Any] = {"present": root.is_dir(), "snapshots": {}, "open_findings": {}}
    if not root.is_dir():
        return result
    try:
        config = load_quality_config()
    except (OSError, ValueError, json.JSONDecodeError):
        config = {}
    policy = _dict(config.get("trust_policy"))
    closed = set(_list(policy.get("closed_statuses"))) or {
        "fixed", "verified", "accepted", "wontfix", "duplicate",
    }
    high = set(_list(policy.get("high_severities"))) or {"blocker", "high"}
    snapshots_dir = root / "snapshots"
    if snapshots_dir.is_dir():
        for path in sorted(snapshots_dir.glob("*.json")):
            snapshot = _read_json(path)
            if not isinstance(snapshot, dict) or not snapshot.get("edition_id"):
                continue
            result["snapshots"][str(snapshot["edition_id"])] = {
                "snapshot_id": snapshot.get("snapshot_id"),
                "posture": _dict(snapshot.get("guidance")).get("posture"),
                "audit_passed": _dict(_dict(snapshot.get("evidence")).get("audit")).get("passed"),
                "unknown_count": len(_list(snapshot.get("unknowns"))),
                "template_id": _dict(snapshot.get("book")).get("template_id"),
                "models": _list(_dict(snapshot.get("recipe")).get("models")),
                "routes": _list(_dict(snapshot.get("recipe")).get("routes")),
            }
    findings_dir = root / "findings"
    if findings_dir.is_dir():
        for path in sorted(findings_dir.glob("*.json")):
            finding = _read_json(path)
            if not isinstance(finding, dict) or finding.get("status") in closed:
                continue
            finding = normal_finding(finding)
            edition_id = str(finding.get("edition_id") or "")
            result["open_findings"].setdefault(edition_id, []).append({
                "id": finding.get("id"),
                "facet": finding.get("facet"),
                "facets": finding.get("facets"),
                "severity": finding.get("severity"),
                "status": finding.get("status"),
                "title": finding.get("title"),
                "high": finding.get("severity") in high,
            })
    return result


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--quality-dir", type=Path, default=default_quality_dir())
    parser.add_argument("--store-dir", type=Path, default=default_store_dir())
    parser.add_argument("--config", type=Path)
    commands = parser.add_subparsers(dest="command", required=True)
    commands.add_parser("sync", help="build/update production snapshots for every retained edition")
    credits = commands.add_parser("credits", help="record PDF generation credits")
    credits.add_argument("edition_id")
    credits.add_argument("--actor", required=True)
    commands.add_parser("snapshots", help="list production snapshots")
    snapshot_cmd = commands.add_parser("snapshot", help="show one production snapshot")
    snapshot_cmd.add_argument("edition_id")
    config_cmd = commands.add_parser("config", help="show the data-driven quality vocabulary")
    config_cmd.add_argument("--json", action="store_true")
    findings_cmd = commands.add_parser("findings", help="list structured review findings")
    findings_cmd.add_argument("--edition")
    findings_cmd.add_argument("--facet")
    findings_cmd.add_argument("--status")
    findings_cmd.add_argument("--severity")
    findings_cmd.add_argument("--kind")
    show_cmd = commands.add_parser("finding", help="show one finding")
    show_cmd.add_argument("finding_id")
    create_cmd = commands.add_parser("create", help="create a finding from JSON on stdin")
    create_cmd.add_argument("--actor")
    update_cmd = commands.add_parser("update", help="update a finding from JSON on stdin")
    update_cmd.add_argument("finding_id")
    update_cmd.add_argument("--actor")
    propagate_cmd = commands.add_parser("propagation", help="find related editions sharing production features")
    propagate_cmd.add_argument("finding_id")
    flags_cmd = commands.add_parser("flags", help="list automatic investigation flags on related editions")
    flags_cmd.add_argument("--status")
    flags_cmd.add_argument("--edition")
    flags_cmd.add_argument("--finding")
    flag_update_cmd = commands.add_parser("flag-update", help="update an investigation flag status or note")
    flag_update_cmd.add_argument("flag_id")
    flag_update_cmd.add_argument("--actor")
    commands.add_parser("resources").add_argument("--proofs")
    commands.add_parser("requests")
    commands.add_parser("commission").add_argument("--save", action="store_true")
    prompt_cmd = commands.add_parser("prompt", help="resolve an agent guidance prompt for a posture and book context")
    prompt_cmd.add_argument("--posture")
    prompt_cmd.add_argument("--template")
    prompt_cmd.add_argument("--book-type", "--book_type")
    prompt_cmd.add_argument("--edition")
    prompt_cmd.add_argument("--skills", action="append", default=[])
    prompt_cmd.add_argument("--deviations", action="append", default=[])
    prompt_cmd.add_argument("--ambition")
    check_cmd = commands.add_parser("check", help="check one edition for own and shared open findings and provenance warnings")
    check_cmd.add_argument("edition_id")
    commands.add_parser("causes", help="group open findings by shared root cause and affected editions")
    compare_cmd = commands.add_parser("compare", help="compare two exact production snapshots")
    compare_cmd.add_argument("edition_a")
    compare_cmd.add_argument("edition_b")
    verify_cmd = commands.add_parser("verify", help="show review evidence for a finding's recorded fix edition")
    verify_cmd.add_argument("finding_id")
    trust_cmd = commands.add_parser("trust", help="summarize evidence and open findings per production dimension")
    trust_cmd.add_argument("--json", action="store_true")
    import_cmd = commands.add_parser("import-review", help="import a book-review-feedback/v1 export from stdin")
    import_cmd.add_argument("--actor", default="operator-import")
    import_verdicts_cmd = commands.add_parser("import-verdicts", help="import exact operator/critic deliverable verdicts as findings")
    import_verdicts_cmd.add_argument("--actor", default="operator-verdict-import")
    commands.add_parser("export-verdicts", help="record every finding's judgement in the owner deliverable records")
    attach_cmd = commands.add_parser("attach", help="store an attachment for one edition from bytes on stdin")
    attach_cmd.add_argument("--edition", required=True)
    attach_cmd.add_argument("--name", required=True)
    attach_cmd.add_argument("--media-type", default="")
    attach_cmd.add_argument("--sha256")
    attach_cmd.add_argument("--actor")
    attachment_cmd = commands.add_parser("attachment", help="show one attachment's metadata, content path and disposition")
    attachment_cmd.add_argument("attachment_id")
    detach_cmd = commands.add_parser("detach", help="delete an attachment no finding refers to")
    detach_cmd.add_argument("attachment_id")
    args = parser.parse_args(argv)
    ledger = QualityLedger(args.quality_dir, args.store_dir, args.config)
    try:
        if args.command == "sync":
            result = ledger.sync()
        elif args.command == "credits":
            result = ledger.record_credits(args.edition_id, preset_json_text(sys.stdin.read()), actor=args.actor)
        elif args.command == "snapshots":
            result = ledger.snapshot_index()
        elif args.command == "snapshot":
            result = ledger.snapshot(args.edition_id)
        elif args.command == "config":
            result = ledger.config
        elif args.command == "findings":
            rows = ledger.findings(edition_id=args.edition, facet=args.facet, status=args.status,
                                   severity=args.severity, kind=args.kind)
            result = {"schema_version": 1, "count": len(rows), "findings": rows}
        elif args.command == "finding":
            result = ledger.get_finding(args.finding_id)
        elif args.command == "create":
            result = ledger.create_finding(preset_json_text(sys.stdin.read()), actor=args.actor)
        elif args.command == "update":
            result = ledger.update_finding(args.finding_id, preset_json_text(sys.stdin.read()), actor=args.actor)
        elif args.command == "propagation":
            result = ledger.propagation(args.finding_id)
        elif args.command == "flags":
            rows = ledger.list_flags(status=args.status, edition_id=args.edition, finding_id=args.finding)
            result = {"schema_version": 1, "count": len(rows), "flags": rows}
        elif args.command == "flag-update":
            patch = preset_json_text(sys.stdin.read()) if not sys.stdin.isatty() else {}
            result = ledger.update_flag(args.flag_id, patch, actor=args.actor)
        elif args.command == "resources":
            from .commission import catalog
            result = catalog(ledger, Path(args.proofs) if args.proofs else None)
        elif args.command == "requests":
            rows = [_read_json(p) for p in (ledger.root / "requests").glob("*.json")]
            result = {"requests": sorted(rows, key=lambda row: row["created"], reverse=True)}
        elif args.command == "commission":
            from .commission import compose
            result = compose(ledger, preset_json_text(sys.stdin.read()))
            if args.save:
                path = ledger.root / "requests" / (result["id"] + ".json")
                with ledger._write_lock():
                    if not path.exists():
                        result["created"] = _now()
                        _atomic_write(path, result)
                    else:
                        result = _read_json(path)
        elif args.command == "prompt":
            result = ledger.resolve_prompt(
                posture=args.posture, template_id=args.template, book_type=args.book_type,
                skills=args.skills, edition_id=args.edition,
                deviations=[{"note": item} for item in args.deviations], ambition=args.ambition,
            )
        elif args.command == "check":
            result = ledger.check(args.edition_id)
        elif args.command == "causes":
            result = ledger.causes()
        elif args.command == "compare":
            result = ledger.compare(args.edition_a, args.edition_b)
        elif args.command == "verify":
            result = ledger.verify(args.finding_id)
        elif args.command == "trust":
            result = ledger.trust()
        elif args.command == "import-review":
            result = ledger.import_review(preset_json_text(sys.stdin.read()), actor=args.actor)
        elif args.command == "import-verdicts":
            result = ledger.import_verdicts(actor=args.actor)
        elif args.command == "export-verdicts":
            result = ledger.export_verdicts()
        elif args.command == "attach":
            data = sys.stdin.buffer.read(ledger.max_attachment_bytes + 1)
            result = ledger.attach(args.edition, data, name=args.name, media_type=args.media_type,
                                   sha256=args.sha256, actor=args.actor)
        elif args.command == "attachment":
            result = ledger.attachment(args.attachment_id)
        elif args.command == "detach":
            result = ledger.detach(args.attachment_id)
        else:
            raise QualityError("unknown command")
    except (OSError, ValueError, json.JSONDecodeError) as error:
        print(f"quality failed: {error}", file=sys.stderr)
        if isinstance(error, QualityNotFound):
            return EXIT_NOT_FOUND
        if isinstance(error, QualityConflict):
            return EXIT_CONFLICT
        return EXIT_INVALID
    print(json.dumps(result, indent=2, sort_keys=True, ensure_ascii=False))
    return 0


def preset_json_text(text: str) -> dict[str, Any]:
    try:
        value = json.loads(text)
    except json.JSONDecodeError as error:
        raise QualityError(f"invalid JSON input: {error}") from error
    if not isinstance(value, dict):
        raise QualityError("expected a JSON object")
    return value


if __name__ == "__main__":
    raise SystemExit(main())
