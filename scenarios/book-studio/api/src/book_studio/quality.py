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
import sys
import tempfile
from typing import Any, Iterator
from uuid import uuid4

from .editions import digest
from .snapshot import (
    EDITION_ID,
    build_snapshot,
    load_quality_config,
    summary as snapshot_summary,
    canonical_digest,
    default_quality_dir,
    default_store_dir,
    write_snapshot,
)

FINDING_ID = re.compile(r"^[0-9a-f]{32}$")
FLAG_ID = FINDING_ID
FINDING_SCHEMA = "book-studio.quality-finding.v1"
FLAG_SCHEMA = "book-studio.quality-flag.v1"
TRUST_SCHEMA = "book-studio.quality-trust.v1"


class QualityError(ValueError):
    """Invalid review/provenance request."""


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
        self.propagation_config = _dict(self.config.get("propagation"))
        self.shared_entity_prefixes = _dict(self.config.get("shared_entity_prefixes"))
        self.closed_statuses = set(_list(self.trust_policy.get("closed_statuses"))) or {
            "fixed", "verified", "accepted", "wontfix", "duplicate",
        }
        self.high_severities = set(_list(self.trust_policy.get("high_severities"))) or {"blocker", "high"}
        self.calibrated_scales = set(_list(self.trust_policy.get("calibrated_scales"))) or {"operator-0-10"}
        self._snapshots_cache: list[dict[str, Any]] | None = None
        self._findings_cache: list[dict[str, Any]] | None = None
        self._flags_cache: list[dict[str, Any]] | None = None

    def _infer_facet(self, text: str) -> str:
        lowered = text.casefold()
        best_facet, best_pos = "other", None
        for rule in _list(self.config.get("facet_inference")):
            if not isinstance(rule, dict):
                continue
            facet = rule.get("facet")
            keywords = [str(item).casefold() for item in _list(rule.get("keywords")) if item]
            if not facet or not keywords:
                continue
            positions = [lowered.find(keyword) for keyword in keywords]
            hits = [position for position in positions if position >= 0]
            if not hits:
                continue
            position = min(hits)
            if best_pos is None or position < best_pos:
                best_facet, best_pos = str(facet), position
        return best_facet

    def is_closed(self, finding: dict[str, Any]) -> bool:
        return str(finding.get("status") or "open") in self.closed_statuses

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
    def capture_snapshot(self, edition_id: str, *, build_context: dict[str, Any] | None = None) -> dict[str, Any]:
        if isinstance(build_context, dict):
            posture = build_context.get("posture")
            if posture is not None and posture not in _dict(self.config.get("postures")):
                raise QualityError(f"posture must be one of: {', '.join(sorted(_dict(self.config.get('postures'))))}")
        snapshot = build_snapshot(self.store_dir, edition_id, build_context=build_context)
        with self._write_lock():
            write_snapshot(self.root, snapshot)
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
                _path, changed = write_snapshot(self.root, snapshot)
                updated += 1 if changed else 0
                rows.append(snapshot_summary(snapshot))
        self._snapshots_cache = None
        verdicts = self.import_verdicts(actor="operator-sync")
        flags = self.sync_auto_flags(actor="operator-sync")
        return {"schema_version": 1, "store_dir": str(self.store_dir), "count": len(rows),
                "updated": updated, "snapshots": rows, "verdicts": verdicts,
                "flags": len(flags), "flagged_editions": sorted({item.get("edition_id") for item in flags})}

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

    # ----- findings -----
    def _validate_scope(self, scope: Any, snapshot: dict[str, Any]) -> dict[str, Any]:
        if scope in (None, {}):
            return {"type": "edition"}
        if not isinstance(scope, dict):
            raise QualityError("scope must be an object")
        allowed = {"type", "page", "spread", "asset", "cover", "note"}
        unknown = set(scope) - allowed
        if unknown:
            raise QualityError(f"scope has unknown field(s): {', '.join(sorted(unknown))}")
        result = dict(scope)
        result.setdefault("type", "edition")
        if result["type"] not in {"edition", "page", "spread", "asset", "cover"}:
            raise QualityError("scope.type must be edition, page, spread, asset or cover")
        if "page" in result:
            page = result["page"]
            if type(page) is not int or page < 1:
                raise QualityError("scope.page must be a positive integer")
            page_count = _dict(snapshot.get("book")).get("page_count")
            if isinstance(page_count, int) and page > page_count:
                raise QualityError(f"scope.page {page} exceeds the edition page count {page_count}")
        if "spread" in result and (type(result["spread"]) is not int or result["spread"] < 1):
            raise QualityError("scope.spread must be a positive integer")
        for key in ("asset", "cover", "note"):
            if key in result and (not isinstance(result[key], str) or not result[key].strip()):
                raise QualityError(f"scope.{key} must be a non-empty string")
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

    def _validate_payload(self, payload: Any, snapshot: dict[str, Any], *, creating: bool) -> dict[str, Any]:
        if not isinstance(payload, dict):
            raise QualityError("finding payload must be an object")
        allowed = {
            "edition_id", "facet", "kind", "severity", "status", "scope", "title", "statement",
            "desired_outcome", "evidence", "decision", "rating", "root_cause", "tags", "actor",
            "source", "fix_edition_id", "resolution_note", "linked_editions",
        }
        unknown = set(payload) - allowed
        if unknown:
            raise QualityError(f"finding has unknown field(s): {', '.join(sorted(unknown))}")
        if creating:
            for required in ("edition_id", "facet", "statement"):
                if required not in payload or payload[required] in (None, ""):
                    raise QualityError(f"finding requires {required}")
        result: dict[str, Any] = {}
        if "facet" in payload:
            if payload["facet"] not in self.facets:
                raise QualityError(f"facet must be one of: {', '.join(sorted(self.facets))}")
            result["facet"] = payload["facet"]
        if "kind" in payload:
            if payload["kind"] not in self.kinds:
                raise QualityError(f"kind must be one of: {', '.join(sorted(self.kinds))}")
            result["kind"] = payload["kind"]
        elif creating:
            result["kind"] = "defect"
        if "severity" in payload:
            if payload["severity"] not in self.severities:
                raise QualityError(f"severity must be one of: {', '.join(sorted(self.severities))}")
            result["severity"] = payload["severity"]
        elif creating:
            result["severity"] = "medium"
        if "status" in payload:
            if payload["status"] not in self.statuses:
                raise QualityError(f"status must be one of: {', '.join(sorted(self.statuses))}")
            result["status"] = payload["status"]
        elif creating:
            result["status"] = "open"
        if "scope" in payload:
            result["scope"] = self._validate_scope(payload["scope"], snapshot)
        elif creating:
            result["scope"] = {"type": "edition"}
        if "title" in payload:
            if not isinstance(payload["title"], str) or not payload["title"].strip() or len(payload["title"]) > 200:
                raise QualityError("title must be 1–200 characters")
            result["title"] = payload["title"].strip()
        if "statement" in payload:
            if not isinstance(payload["statement"], str) or len(payload["statement"].strip()) < 3:
                raise QualityError("statement must be at least 3 characters")
            if len(payload["statement"]) > 6000:
                raise QualityError("statement must be at most 6000 characters")
            result["statement"] = payload["statement"].strip()
        if "desired_outcome" in payload:
            if payload["desired_outcome"] is not None and (not isinstance(payload["desired_outcome"], str) or len(payload["desired_outcome"]) > 3000):
                raise QualityError("desired_outcome must be a string up to 3000 characters")
            result["desired_outcome"] = (payload["desired_outcome"] or "").strip()
        elif creating:
            result["desired_outcome"] = ""
        if "evidence" in payload:
            result["evidence"] = _normalise_evidence(payload["evidence"])
        elif creating:
            result["evidence"] = []
        if "decision" in payload:
            if payload["decision"] in (None, ""):
                result["decision"] = None
            elif payload["decision"] not in self.decisions:
                raise QualityError(f"decision must be one of: {', '.join(sorted(self.decisions))}")
            else:
                result["decision"] = payload["decision"]
        elif creating:
            result["decision"] = None
        if "rating" in payload:
            rating = payload["rating"]
            if rating in (None, ""):
                result["rating"] = None
            else:
                if isinstance(rating, str) and rating.strip().isdigit():
                    rating = int(rating.strip())
                if type(rating) is not int and not (isinstance(rating, float) and rating.is_integer()):
                    raise QualityError("rating must be an integer from 0 to 10")
                rating = int(rating)
                if not 0 <= rating <= 10:
                    raise QualityError("rating must be an integer from 0 to 10")
                result["rating"] = rating
        elif creating:
            result["rating"] = None
        if "root_cause" in payload:
            result["root_cause"] = self._validate_root_cause(payload["root_cause"])
        elif creating:
            result["root_cause"] = None
        if "tags" in payload:
            tags = payload["tags"]
            if tags is None:
                tags = []
            if not isinstance(tags, list) or any(not isinstance(tag, str) or not tag.strip() for tag in tags):
                raise QualityError("tags must be a list of non-empty strings")
            result["tags"] = sorted({tag.strip() for tag in tags})
        elif creating:
            result["tags"] = []
        if "fix_edition_id" in payload:
            fix = payload["fix_edition_id"]
            if fix in (None, ""):
                result["fix_edition_id"] = None
            elif not isinstance(fix, str) or not EDITION_ID.fullmatch(fix):
                raise QualityError("fix_edition_id must be a 64-character edition id")
            else:
                result["fix_edition_id"] = fix
        elif creating:
            result["fix_edition_id"] = None
        if "resolution_note" in payload:
            note = payload["resolution_note"]
            if note is not None and not isinstance(note, str):
                raise QualityError("resolution_note must be a string")
            result["resolution_note"] = (note or "").strip()
        elif creating:
            result["resolution_note"] = ""
        if "linked_editions" in payload:
            links = payload["linked_editions"]
            if links is None:
                links = []
            if not isinstance(links, list) or any(not isinstance(item, str) or not EDITION_ID.fullmatch(item) for item in links):
                raise QualityError("linked_editions must be a list of 64-character edition ids")
            result["linked_editions"] = sorted(set(links))
        elif creating:
            result["linked_editions"] = []
        return result

    def create_finding(self, payload: dict[str, Any], *, actor: str | None = None) -> dict[str, Any]:
        if not isinstance(payload, dict) or not isinstance(payload.get("edition_id"), str):
            raise QualityError("finding requires edition_id")
        edition_id = payload["edition_id"]
        snapshot = self.snapshot(edition_id)
        clean = self._validate_payload(payload, snapshot, creating=True)
        title = clean.get("title") or " ".join(clean["statement"].split())[:90]
        if len(title) > 200:
            title = title[:197] + "..."
        now = _now()
        actor_name = actor or payload.get("actor") or "operator"
        finding = {
            "schema_version": FINDING_SCHEMA,
            "id": uuid4().hex,
            "created_at": now,
            "updated_at": now,
            "actor": actor_name,
            "edition_id": edition_id,
            "edition_title": _dict(snapshot.get("book")).get("title"),
            "edition_version": _dict(snapshot.get("book")).get("version"),
            "snapshot_id": snapshot.get("snapshot_id"),
            "facet": clean["facet"],
            "kind": clean.get("kind", "defect"),
            "severity": clean.get("severity", "medium"),
            "status": clean.get("status", "open"),
            "scope": clean.get("scope", {"type": "edition"}),
            "title": title,
            "statement": clean["statement"],
            "desired_outcome": clean.get("desired_outcome", ""),
            "evidence": clean.get("evidence", []),
            "decision": clean.get("decision"),
            "rating": clean.get("rating"),
            "root_cause": clean.get("root_cause"),
            "tags": clean.get("tags", []),
            "fix_edition_id": clean.get("fix_edition_id"),
            "resolution_note": clean.get("resolution_note", ""),
            "linked_editions": clean.get("linked_editions", []),
            "source": payload.get("source"),
            "history": [{"at": now, "actor": actor_name, "action": "created"}],
        }
        with self._write_lock():
            path = self._finding_path(finding["id"])
            if path.exists():
                raise QualityError("finding id collision")
            _atomic_write(path, finding)
        self._findings_cache = None
        flagged = self.apply_auto_flags(finding, actor=actor_name)
        if flagged:
            finding["auto_flags_created"] = len(flagged)
            finding["auto_flagged_edition_ids"] = sorted({str(item.get("edition_id")) for item in flagged if item.get("edition_id")})
        return finding

    def get_finding(self, finding_id: str) -> dict[str, Any]:
        finding = _read_json(self._finding_path(finding_id))
        if not isinstance(finding, dict):
            raise QualityError("finding not found")
        return finding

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
                rows.append(finding)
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
            if facet and finding.get("facet") != facet:
                continue
            if status and finding.get("status") != status:
                continue
            if severity and finding.get("severity") != severity:
                continue
            if kind and finding.get("kind") != kind:
                continue
            rows.append(finding)
        return rows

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
                rows.append(flag)
        rows.sort(key=lambda item: (str(item.get("created_at") or ""), item.get("id") or ""), reverse=True)
        self._flags_cache = rows
        return rows

    def get_flag(self, flag_id: str) -> dict[str, Any]:
        flag = _read_json(self._flag_path(flag_id))
        if not isinstance(flag, dict):
            raise QualityError("flag not found")
        return flag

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
                              matched: list[dict[str, Any]], score: float, actor: str) -> dict[str, Any] | None:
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
        flag = {
            "schema_version": FLAG_SCHEMA,
            "id": flag_id,
            "created_at": now,
            "updated_at": now,
            "actor": actor,
            "finding_id": finding.get("id"),
            "finding_title": finding.get("title"),
            "finding_statement": finding.get("statement"),
            "finding_facet": finding.get("facet"),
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
        if not isinstance(patch, dict):
            raise QualityError("finding patch must be an object")
        disallowed = {"id", "created_at", "updated_at", "edition_id", "snapshot_id", "history", "schema_version"}
        if disallowed & set(patch):
            raise QualityError("patch cannot change immutable finding fields: " + ", ".join(sorted(disallowed & set(patch))))
        current = self.get_finding(finding_id)
        snapshot = self.snapshot(current["edition_id"])
        clean = self._validate_payload(patch, snapshot, creating=False)
        now = _now()
        actor_name = actor or patch.get("actor") or "operator"
        updated = {key: value for key, value in current.items() if key in {
            "schema_version", "id", "created_at", "actor", "edition_id", "edition_title", "edition_version",
            "snapshot_id", "facet", "kind", "severity", "status", "scope", "title", "statement",
            "desired_outcome", "evidence", "decision", "rating", "root_cause", "tags", "fix_edition_id",
            "resolution_note", "linked_editions", "source", "history",
        }}
        changed = []
        for key, value in clean.items():
            if updated.get(key) != value:
                updated[key] = value
                changed.append(key)
        if "status" in changed and "resolution_note" not in changed and patch.get("resolution_note") is None:
            pass
        updated["updated_at"] = now
        history = list(_list(updated.get("history")))
        history.append({"at": now, "actor": actor_name, "action": "updated",
                        "changed": changed, **({"note": updated.get("resolution_note")} if updated.get("resolution_note") and "resolution_note" in changed else {})})
        updated["history"] = history
        with self._write_lock():
            _atomic_write(self._finding_path(finding_id), updated)
        self._findings_cache = None
        if self.is_closed(updated) and "status" in changed:
            self._resolve_flags_for_finding(finding_id, actor_name,
                                            "Source finding closed; reopen if the issue recurs.")
        elif {"severity", "status", "root_cause", "linked_editions"} & set(changed):
            self.apply_auto_flags(updated, actor=actor_name)
        return updated

    def _resolve_flags_for_finding(self, finding_id: str, actor: str, note: str) -> list[dict[str, Any]]:
        resolved: list[dict[str, Any]] = []
        for flag in self.list_flags(finding_id=finding_id):
            if flag.get("status") in {"resolved", "dismissed"}:
                continue
            updated = self.update_flag(str(flag["id"]), {
                "status": "resolved", "resolution_note": note,
            }, actor=actor)
            resolved.append(updated)
        return resolved

    # ----- propagation & risk checks -----
    def _feature_rules(self, facet: str) -> tuple[list[tuple[str, str, float]], set[str]]:
        groups = [group for group in _list(self.propagation_config.get("groups")) if isinstance(group, dict)]
        group = next((item for item in groups if facet in _list(item.get("facets"))), None)
        if group is None:
            group = next((item for item in groups if item.get("id") == "other"), {})
        merged: dict[str, tuple[str, str, float]] = {}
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
        return list(merged.values()), {str(item) for item in _list(group.get("anchors")) if item}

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
        rules, anchors = self._feature_rules(str(finding.get("facet") or "other"))
        min_score = float(self.propagation_config.get("min_score", 2.5))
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
            features = _dict(snapshot.get("features"))
            matched: list[dict[str, Any]] = []
            score = 0.0
            for key, label, weight in rules:
                shared = self._matches(key, features.get(key), target_features.get(key))
                if not shared:
                    continue
                matched.append({"feature": key, "label": label, "value": shared, "weight": weight})
                score += weight * (1 + min(2, len(shared) - 1) * 0.25)
            if not matched or score < min_score:
                continue
            if not any(item["feature"] in anchors for item in matched):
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
                "score": round(score, 2),
                "matched": sorted(matched, key=lambda item: -float(item["weight"])),
                "why": self._why(matched),
            })
        candidates.sort(key=lambda item: (-float(item["score"]), item.get("title") or ""))
        return {
            "schema_version": 1,
            "finding_id": finding_id,
            "edition_id": finding["edition_id"],
            "facet": finding.get("facet"),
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
        min_score = float(self.propagation_config.get("min_score", 2.5))
        severity_rank = {"blocker": 0, "high": 1, "medium": 2, "low": 3, "note": 4}
        rows: list[dict[str, Any]] = []
        for finding in findings:
            if finding.get("edition_id") == edition_id:
                rows.append({
                    "id": finding.get("id"),
                    "title": finding.get("title"),
                    "statement": finding.get("statement"),
                    "facet": finding.get("facet"),
                    "kind": finding.get("kind"),
                    "severity": finding.get("severity"),
                    "status": finding.get("status"),
                    "edition_id": finding.get("edition_id"),
                    "edition_title": finding.get("edition_title"),
                    "edition_version": finding.get("edition_version"),
                    "root_cause": finding.get("root_cause"),
                    "scope": "own",
                    "matched": [],
                    "score": None,
                    "why": "recorded on this exact edition",
                })
                continue
            linked = edition_id in _list(finding.get("linked_editions"))
            matched: list[dict[str, Any]] = []
            score = 0.0
            entity = self._shared_entity_match(finding, target_features)
            if entity:
                matched.append(entity)
            source = snapshots_by_edition.get(str(finding.get("edition_id")))
            if source:
                source_features = _dict(source.get("features"))
                rules, anchors = self._feature_rules(str(finding.get("facet") or "other"))
                feature_matches: list[dict[str, Any]] = []
                feature_score = 0.0
                for key, label, weight in rules:
                    shared = self._matches(key, target_features.get(key), source_features.get(key))
                    if not shared:
                        continue
                    feature_matches.append({"feature": key, "label": label, "value": shared, "weight": weight})
                    feature_score += weight * (1 + min(2, len(shared) - 1) * 0.25)
                if feature_matches and feature_score >= min_score and any(item["feature"] in anchors for item in feature_matches):
                    matched.extend(feature_matches)
                    score = feature_score
            if linked:
                matched.insert(0, {"feature": "linked", "label": "linked affected edition", "value": [edition_id], "weight": 0.0})
            if not matched:
                continue
            rows.append({
                "id": finding.get("id"),
                "title": finding.get("title"),
                "statement": finding.get("statement"),
                "facet": finding.get("facet"),
                "kind": finding.get("kind"),
                "severity": finding.get("severity"),
                "status": finding.get("status"),
                "edition_id": finding.get("edition_id"),
                "edition_title": finding.get("edition_title"),
                "edition_version": finding.get("edition_version"),
                "root_cause": finding.get("root_cause"),
                "scope": "shared",
                "matched": sorted(matched, key=lambda item: -float(item.get("weight") or 0.0)),
                "score": round(score, 2) if score else None,
                "why": self._why(matched),
            })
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
                 if item.get("status") not in {"resolved", "dismissed"}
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
                f"Investigation flag from {flag.get('finding_facet')}/{flag.get('finding_severity')} finding "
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
            group["facets"].add(str(finding.get("facet") or "other"))
            group["findings"].append({
                "id": finding.get("id"),
                "title": finding.get("title"),
                "statement": finding.get("statement"),
                "facet": finding.get("facet"),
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
        rules, anchors = self._feature_rules(str(finding.get("facet") or "other"))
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
        source = "critic" if judge_name.startswith("critic") else "operator"
        scale_name = str(scale or ("operator-0-10" if source == "operator" else "unspecified"))
        record = {
            "score": numeric,
            "source": source,
            "judge": judge_name,
            "scale": scale_name,
            "calibrated": scale_name in self.calibrated_scales,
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
                    if not isinstance(verdict, dict):
                        continue
                    add({
                        "origin": "deliverable-verdict",
                        "sha256": digest(verdict_path),
                        "edition_id": edition_id,
                        "deliverable_id": verdict.get("deliverable_id") or manifest.get("deliverable_id"),
                        "version": verdict.get("version") or manifest.get("version"),
                        "decision": verdict.get("decision"),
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

        for finding in self.findings():
            edition_id = str(finding.get("edition_id") or "")
            source = _dict(finding.get("source"))
            ref = source.get("sha256") if isinstance(source.get("sha256"), str) and source["sha256"] else str(finding.get("id") or "")
            add(edition_id, self._rating_record(
                score=finding.get("rating"),
                judge=finding.get("actor") or "operator",
                scale="operator-0-10",
                origin="finding",
                ref=ref,
                at=finding.get("updated_at") or finding.get("created_at"),
                edition_id=edition_id,
            ))

        for record in self._verdict_records(edition_ids):
            edition_id = str(record.get("edition_id") or "")
            add(edition_id, self._rating_record(
                score=record.get("score"),
                judge=record.get("judge"),
                scale=record.get("scale"),
                origin=str(record.get("origin") or "verdict"),
                ref=str(record.get("sha256") or record.get("file") or ""),
                at=record.get("at"),
                edition_id=edition_id,
            ))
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
            facet = self._infer_facet(statement)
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
                "scale": record.get("scale"),
                "judge": record.get("judge"),
                "publish_as_is": record.get("publish_as_is"),
                "at": record.get("at"),
            }
            payload = {
                "edition_id": record.get("edition_id"),
                "facet": facet,
                "kind": kind,
                "severity": severity,
                "status": "open",
                "scope": {"type": "edition"},
                "statement": statement,
                "rating": rating,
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
    def resolve_prompt(self, *, posture: str | None = None, template_id: str | None = None,
                       book_type: str | None = None, skills: list[str] | None = None,
                       edition_id: str | None = None, deviations: list[dict[str, Any]] | None = None,
                       ambition: str | None = None) -> dict[str, Any]:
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
                    lines.append(f"- [{item.get('scope')}/{item.get('facet')}/{item.get('severity')}/{item.get('status')}] "
                                 f"{item.get('title')}: {item.get('statement')}")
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
                summary = self._rating_summary(ratings)
                calibrated = [item for item in ratings if item.get("calibrated")]
                if not calibrated:
                    reasons.append(f"{len(ratings)} uncalibrated rating(s); no operator or calibrated critic score")
                    return "experimental", reasons
                average = float(summary["calibrated_average"] or 0.0)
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

        dimensions: dict[str, dict[str, dict[str, Any]]] = {
            "templates": {}, "cover_styles": {}, "illustration_styles": {},
            "routes": {}, "models": {}, "skills": {}, "postures": {},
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
            add("cover_styles", _list(features.get("cover_styles")))
            add("illustration_styles", _list(features.get("illustration_styles")))
            add("routes", _list(features.get("routes")))
            add("models", _list(features.get("models")))
            add("skills", _list(features.get("skills")))
            add("postures", [features.get("posture")])

        configured = {feature: prefix for prefix, feature in self.shared_entity_prefixes.items() if isinstance(feature, str)}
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
                open_items = list(open_by_id.values())
                editions = len(bucket["editions"])
                audit_passed = len(bucket["audit_passed_editions"])
                bucket_ratings: dict[str, dict[str, Any]] = {}
                for edition_id in bucket["editions"]:
                    for rating in ratings_by_edition.get(str(edition_id), []):
                        bucket_ratings.setdefault(str(rating["ref"]), {**rating, "edition_id": edition_id})
                ratings = list(bucket_ratings.values())
                state, reasons = entry_state(editions, audit_passed, open_items, ratings)
                rows.append({
                    "id": key,
                    "editions": editions,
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

        def import_item(source_key: str, edition_id: str, title: str | None, item: dict[str, Any], *, facet: str = "other",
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
            if facet == "other" and notes:
                facet = self._infer_facet(notes)
            if interactive:
                facet = "interactive"
            if notes:
                finding = self.create_finding({
                    "edition_id": edition_id,
                    "facet": facet,
                    "kind": "defect" if decision in {"revise", "reject"} or not decision else "decision",
                    "severity": "high" if decision in {"revise", "reject"} else "medium",
                    "statement": notes,
                    "decision": decision,
                    "rating": rating,
                    "title": f"{title or edition_id[:12]} — review note",
                    "tags": ["imported-review", f"source:{source_key}"],
                    "source": {"kind": "book-review-feedback/v1", "export_sha256": export_sha, "item": source_key},
                }, actor=actor)
                created.append(finding["id"])
            elif decision or rating is not None:
                finding = self.create_finding({
                    "edition_id": edition_id,
                    "facet": facet,
                    "kind": "decision",
                    "severity": "medium",
                    "statement": f"Operator decision: {decision or 'no decision'}{f' ({rating}/10)' if rating is not None else ''}",
                    "decision": decision,
                    "rating": rating,
                    "title": f"{title or edition_id[:12]} — review decision",
                    "tags": ["imported-review", f"source:{source_key}"],
                    "source": {"kind": "book-review-feedback/v1", "export_sha256": export_sha, "item": source_key},
                }, actor=actor)
                created.append(finding["id"])
            if best_cover:
                finding = self.create_finding({
                    "edition_id": edition_id,
                    "facet": "cover",
                    "kind": "preference",
                    "severity": "note",
                    "scope": {"type": "cover", "cover": best_cover},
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
                        "facet": "cover",
                        "kind": "preference",
                        "severity": "note",
                        "scope": {"type": "cover", "cover": str(cover_key)},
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
                        item.get("title"), item, facet="interactive", interactive=True)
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
            edition_id = str(finding.get("edition_id") or "")
            result["open_findings"].setdefault(edition_id, []).append({
                "id": finding.get("id"),
                "facet": finding.get("facet"),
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
    prompt_cmd = commands.add_parser("prompt", help="resolve an agent guidance prompt for a posture and book context")
    prompt_cmd.add_argument("--posture")
    prompt_cmd.add_argument("--template")
    prompt_cmd.add_argument("--book-type")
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
    args = parser.parse_args(argv)
    ledger = QualityLedger(args.quality_dir, args.store_dir, args.config)
    try:
        if args.command == "sync":
            result = ledger.sync()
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
        else:
            raise QualityError("unknown command")
    except (OSError, ValueError, json.JSONDecodeError) as error:
        print(f"quality failed: {error}", file=sys.stderr)
        return 2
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
