#!/usr/bin/env python3
"""Durable operational store for approval-gated outreach.

The reviewable campaign/sequence JSON packs stay the source of truth for
campaign, lead and sequence registry data. This module adds a scenario-owned
SQLite store for operational state that JSON alone cannot safely hold:
conversation phases, reply classifications, staged response drafts,
suppressions, approval/delivery receipt mirrors, events and an audit log.

Hard boundaries:
- This store never sends, calls, texts, mails or posts. It holds no credential.
- Approval and delivery state is only advanced by applying a receipt whose
  source is Vrooli Mail / Notification Hub and whose fields match the exact
  draft revision. The store never invents approval.
- SCRYR business identity and raw reply bodies are never written here. SCRYR
  repo rows use lead IDs; reply events keep only a hash and classification.
"""
from __future__ import annotations

import datetime as dt
import hashlib
import json
import os
import re
import sqlite3
from pathlib import Path
from typing import Any

HERE = Path(__file__).resolve()
SCENARIO = HERE.parents[1]
OUTREACH = SCENARIO / "outreach"
DB_PATH = OUTREACH / "outreach.db"
RULES_PATH = OUTREACH / "rules" / "register.json"
SUPPRESSIONS_PATH = OUTREACH / "suppressions.json"
OPERATOR_SETUP_EXAMPLE = OUTREACH / "operator-setup.example.json"
PRIVATE_OPERATOR_SETUP = Path.home() / "private" / "marketing" / "operator-setup.json"


SCHEMA_VERSION = "4"
SCHEMA_PATH = OUTREACH / "schema" / "schema-v4.sql"


def schema_sql() -> str:
    return SCHEMA_PATH.read_text()


class StateTransitionError(RuntimeError):
    """A receipt or transition was refused; no state changed."""


def utcnow() -> str:
    return dt.datetime.now(dt.timezone.utc).replace(microsecond=0).isoformat().replace("+00:00", "Z")


def today() -> dt.date:
    return dt.datetime.now(dt.timezone.utc).date()


def sha256_text(text: str) -> str:
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


def sha256_bytes(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def connect(db_path: Path | str | None = None) -> sqlite3.Connection:
    path = Path(db_path) if db_path else DB_PATH
    path.parent.mkdir(parents=True, exist_ok=True)
    conn = sqlite3.connect(str(path))
    conn.row_factory = sqlite3.Row
    conn.execute("PRAGMA foreign_keys = ON")
    return conn


def _migrate(conn: sqlite3.Connection) -> None:
    cols = {r[1] for r in conn.execute("PRAGMA table_info(campaigns)").fetchall()}
    if "qualification_json" not in cols:
        conn.execute("ALTER TABLE campaigns ADD COLUMN qualification_json TEXT")
    approval_cols = {r[1] for r in conn.execute("PRAGMA table_info(approvals)").fetchall()}
    if approval_cols:
        if "kind" not in approval_cols:
            conn.execute("ALTER TABLE approvals ADD COLUMN kind TEXT NOT NULL DEFAULT 'first_touch'")
        if "response_draft_id" not in approval_cols:
            conn.execute("ALTER TABLE approvals ADD COLUMN response_draft_id INTEGER")


MIGRATION_NOTES = (
    (1, "initial outreach store"),
    (2, "qualification gate evidence ledger"),
    (3, "reply approval kind and response draft link"),
    (4, "experiments and assignments"),
)


def _ensure_migrations(conn: sqlite3.Connection) -> None:
    conn.execute(
        """CREATE TABLE IF NOT EXISTS schema_migrations (
               version INTEGER PRIMARY KEY,
               applied_at TEXT NOT NULL,
               note TEXT
           )"""
    )
    now = utcnow()
    for version, note in MIGRATION_NOTES:
        conn.execute(
            "INSERT OR IGNORE INTO schema_migrations(version, applied_at, note) VALUES (?,?,?)",
            (version, now, note),
        )


def init_db(conn: sqlite3.Connection) -> None:
    conn.executescript(schema_sql())
    _migrate(conn)
    _ensure_migrations(conn)
    conn.execute("INSERT OR REPLACE INTO meta(key, value) VALUES ('schema_version', ?)", (SCHEMA_VERSION,))
    conn.commit()


def ensure_db(conn: sqlite3.Connection) -> None:
    row = conn.execute("SELECT name FROM sqlite_master WHERE type='table' AND name='meta'").fetchone()
    if not row:
        init_db(conn)
    else:
        version = conn.execute("SELECT value FROM meta WHERE key='schema_version'").fetchone()
        if not version or version["value"] != SCHEMA_VERSION:
            init_db(conn)
        else:
            _migrate(conn)
            _ensure_migrations(conn)
            conn.commit()


def _json_dump(value: Any) -> str:
    return json.dumps(value, ensure_ascii=False, separators=(",", ":"))


def _read_json(path: Path) -> Any:
    return json.loads(path.read_text())


def load_campaigns_dir(outreach_dir: Path = OUTREACH) -> dict[str, dict]:
    out: dict[str, dict] = {}
    for path in sorted((outreach_dir / "campaigns").glob("*.json")):
        out[path.stem] = _read_json(path)
    return out


def load_sequences_dir(outreach_dir: Path = OUTREACH) -> dict[str, dict]:
    out: dict[str, dict] = {}
    for path in sorted((outreach_dir / "sequences").rglob("*.json")):
        if path.name in {"universal-branches.json", "sequence-index.json"}:
            continue
        out[path.stem] = _read_json(path)
    return out


def lead_public_contact(lead: dict) -> str:
    for key in ("public_contact", "public_email", "contact_url", "public_phone"):
        value = lead.get(key)
        if value:
            return str(value)
    return ""


def _campaign_sequence_ids(campaign: dict, seqs: dict[str, dict]) -> dict[str, str]:
    """Map lead strategy/sequence_id to the concrete sequence file stem."""
    mapping: dict[str, str] = {}
    for seq_id in campaign.get("sequence_ids", []):
        stem = seq_id.removeprefix("scryr-")
        if stem in seqs:
            mapping[seq_id] = stem
    return mapping


def sync_registry(conn: sqlite3.Connection, outreach_dir: Path = OUTREACH) -> dict[str, int]:
    """Upsert reviewable JSON registry into the store. Operational state is preserved."""
    ensure_db(conn)
    now = utcnow()
    campaigns = load_campaigns_dir(outreach_dir)
    seqs = load_sequences_dir(outreach_dir)
    counts = {"campaigns": 0, "leads": 0, "sequences": 0, "states": 0, "suppressions": 0}

    for cid, campaign in campaigns.items():
        raw_path = outreach_dir / "campaigns" / f"{cid}.json"
        conn.execute(
            """INSERT INTO campaigns(id, line, project, title, status, offer_json, audience_json,
                   approval_json, sequence_ids_json, source_log_json, evidence_refs_json,
                   proof_assets_json, qualification_json, origin_policy, raw_sha256, imported_at)
               VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
               ON CONFLICT(id) DO UPDATE SET
                   line=excluded.line, project=excluded.project, title=excluded.title,
                   status=excluded.status, offer_json=excluded.offer_json,
                   audience_json=excluded.audience_json, approval_json=excluded.approval_json,
                   sequence_ids_json=excluded.sequence_ids_json, source_log_json=excluded.source_log_json,
                   evidence_refs_json=excluded.evidence_refs_json, proof_assets_json=excluded.proof_assets_json,
                   qualification_json=excluded.qualification_json,
                   origin_policy=excluded.origin_policy, raw_sha256=excluded.raw_sha256,
                   imported_at=excluded.imported_at""",
            (
                cid,
                campaign.get("line"),
                campaign.get("project"),
                campaign.get("title"),
                campaign.get("status", "unknown"),
                _json_dump(campaign.get("offer")),
                _json_dump(campaign.get("audience")),
                _json_dump(campaign.get("approval")),
                _json_dump(campaign.get("sequence_ids", [])),
                _json_dump(campaign.get("source_log", [])),
                _json_dump(campaign.get("evidence_refs", [])),
                _json_dump(campaign.get("proof_assets", [])),
                _json_dump(campaign.get("qualification")),
                campaign.get("origin_policy", "public_business_only"),
                sha256_bytes(raw_path.read_bytes()),
                now,
            ),
        )
        counts["campaigns"] += 1
        for lead in campaign.get("leads", []):
            lid = lead.get("lead_id")
            if not lid:
                continue
            is_scryr = cid == "scryr-fence-south-jersey"
            contact = "" if is_scryr else lead_public_contact(lead)
            display = f"lead {lid}" if is_scryr else (lead.get("organization") or f"lead {lid}")
            origin = lead.get("origin") or "unknown"
            source_family = lead.get("source_family") or lead.get("route_type") or lead.get("organization_type") or ""
            score = lead.get("score", lead.get("fit_score"))
            gates = lead.get("gates") or {}
            audience_profile = lead.get("audience_profile")
            if isinstance(audience_profile, dict):
                # Keep recipient audience facts separate from qualification gate statuses.
                gates = dict(gates)
                gates["audience_profile_json"] = _json_dump(audience_profile)
            conn.execute(
                """INSERT INTO leads(campaign_id, lead_id, identity_ref, display_label, organization,
                       county, towns_json, tier, score, score_components_json, score_basis, strategy,
                       gates_json, status, origin, source_family, source_date, public_contact, notes,
                       imported_at, updated_at)
                   VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
                   ON CONFLICT(campaign_id, lead_id) DO UPDATE SET
                       identity_ref=excluded.identity_ref, display_label=excluded.display_label,
                       organization=excluded.organization, county=excluded.county,
                       towns_json=excluded.towns_json, tier=excluded.tier, score=excluded.score,
                       score_components_json=excluded.score_components_json,
                       score_basis=excluded.score_basis, strategy=excluded.strategy,
                       gates_json=excluded.gates_json, status=excluded.status, origin=excluded.origin,
                       source_family=excluded.source_family, source_date=excluded.source_date,
                       public_contact=excluded.public_contact, notes=excluded.notes,
                       updated_at=excluded.updated_at""",
                (
                    cid,
                    lid,
                    lead.get("private_record") or ("" if is_scryr else contact),
                    display,
                    "" if is_scryr else lead.get("organization", ""),
                    lead.get("county"),
                    _json_dump(lead.get("towns", [])),
                    lead.get("tier"),
                    int(score) if isinstance(score, (int, float)) else None,
                    _json_dump(lead.get("score_components", {})),
                    lead.get("score_basis", ""),
                    lead.get("strategy"),
                    _json_dump(gates),
                    lead.get("status", "prepared_not_approved"),
                    origin,
                    source_family,
                    lead.get("source_date"),
                    contact,
                    lead.get("notes", ""),
                    now,
                    now,
                ),
            )
            counts["leads"] += 1
            exists = conn.execute(
                "SELECT 1 FROM conversation_state WHERE campaign_id=? AND lead_id=?",
                (cid, lid),
            ).fetchone()
            if not exists:
                phase = "prepared_not_approved"
                if campaign.get("status") in {"prepared_held", "prepared_awaiting_offer_release"}:
                    phase = "held"
                conn.execute(
                    """INSERT INTO conversation_state(campaign_id, lead_id, strategy, sequence_id,
                           phase, updated_at) VALUES (?,?,?,?,?,?)""",
                    (cid, lid, lead.get("strategy"), _sequence_for_lead(cid, lead, campaign, seqs), phase, now),
                )
                counts["states"] += 1

    seq_to_campaign = {}
    for cid, campaign in campaigns.items():
        for sid in campaign.get("sequence_ids", []):
            seq_to_campaign[sid.removeprefix("scryr-")] = cid

    for sid, seq in seqs.items():
        raw_path = next(
            (p for p in (outreach_dir / "sequences").rglob(f"{sid}.json")),
            None,
        )
        raw = raw_path.read_text() if raw_path else _json_dump(seq)
        digest = sha256_text(raw)
        conn.execute(
            """INSERT INTO sequences(id, campaign_id, title, schema_variant, status, channel,
                   sha256, raw_json, imported_at) VALUES (?,?,?,?,?,?,?,?,?)
               ON CONFLICT(id) DO UPDATE SET
                   campaign_id=excluded.campaign_id, title=excluded.title,
                   schema_variant=excluded.schema_variant, status=excluded.status,
                   channel=excluded.channel, sha256=excluded.sha256, raw_json=excluded.raw_json,
                   imported_at=excluded.imported_at""",
            (
                sid,
                seq_to_campaign.get(sid),
                seq.get("title") or seq.get("strategy") or sid,
                seq.get("schema_version") or seq.get("schema") or "unknown",
                seq.get("status"),
                seq.get("channel"),
                digest,
                raw,
                now,
            ),
        )
        conn.execute(
            "INSERT OR IGNORE INTO sequence_versions(sequence_id, sha256, raw_json, recorded_at, note) VALUES (?,?,?,?,?)",
            (sid, digest, raw, now, "imported from reviewable sequence JSON"),
        )
        counts["sequences"] += 1

    # Suppressions JSON is a portable export; DB is canonical once it has rows.
    supp_path = outreach_dir / "suppressions.json"
    if supp_path.exists():
        data = _read_json(supp_path)
        for entry in data.get("entries", []):
            kind = entry.get("kind")
            value = entry.get("value")
            if kind not in {"email", "domain", "lead_id", "campaign"} or not value:
                continue
            cur = conn.execute(
                """INSERT OR IGNORE INTO suppressions(kind, value, reason, source, permanent,
                       created_at, created_by) VALUES (?,?,?,?,?,?,?)""",
                (
                    kind,
                    _normalize_suppression_value(kind, value),
                    entry.get("reason", "imported from suppressions.json"),
                    entry.get("source", "suppressions_json"),
                    1 if entry.get("permanent", True) else 0,
                    entry.get("created_at") or now,
                    entry.get("created_by") or "import",
                ),
            )
            if cur.rowcount:
                counts["suppressions"] += 1
    conn.commit()
    return counts


def _sequence_for_lead(campaign_id: str, lead: dict, campaign: dict, seqs: dict[str, dict]) -> str | None:
    strategy = lead.get("strategy")
    if campaign_id == "scryr-fence-south-jersey":
        mapping = {
            "A": "a-diagnostic",
            "B": "b-neighbourhood",
            "C": "c-capacity-season",
            "D": "d-bounded-pilot",
            "E": "e-partner-referral",
        }
        stem = mapping.get(strategy or "")
        if stem and stem in seqs:
            return stem
        return None
    for sid in campaign.get("sequence_ids", []):
        if sid in seqs:
            return sid
    return None


def _normalize_suppression_value(kind: str, value: str) -> str:
    value = value.strip()
    if kind == "email":
        return value.lower()
    if kind == "domain":
        value = value.lower().lstrip("@")
        if value.startswith("www."):
            value = value[4:]
        return value
    return value


# ---------------------------------------------------------------------------
# Operator setup
# ---------------------------------------------------------------------------

SETUP_REQUIRED_FIELDS = (
    "display_name",
    "business_name",
    "postal_address",
    "sending_address",
    "mail_account_id",
    "footer",
)


def load_operator_setup(path: Path | None = None) -> dict | None:
    path = path or PRIVATE_OPERATOR_SETUP
    if not path.exists():
        return None
    try:
        return _read_json(path)
    except Exception:
        return None


def resolve_operator_identity(
    setup: dict | None,
    *,
    campaign_id: str | None = None,
    identity: str | None = None,
) -> tuple[str | None, dict]:
    """Resolve the sending identity for a campaign.

    The original flat single-identity shape remains supported. A setup with
    ``identities`` selects an identity by explicit name, campaign mapping, or
    default; top-level status and confirmation still gate all identities.
    """
    if not setup:
        return None, {}
    identities = setup.get("identities")
    if isinstance(identities, dict) and identities:
        name = identity
        if not name and campaign_id:
            name = (setup.get("campaign_identities") or {}).get(campaign_id)
        if not name:
            name = setup.get("default_identity") or next(iter(identities))
        raw = identities.get(name)
        resolved = dict(raw) if isinstance(raw, dict) else {}
        resolved["_identity"] = name
        resolved["status"] = setup.get("status", resolved.get("status", ""))
        resolved["operator_confirmed_at"] = setup.get("operator_confirmed_at", resolved.get("operator_confirmed_at", ""))
        return name, resolved
    return None, setup


def _identity_missing(setup: dict, data: dict) -> list[str]:
    missing: list[str] = []
    for field in SETUP_REQUIRED_FIELDS:
        value = str(data.get(field) or "").strip()
        if not value or "__" in value:
            missing.append(field)
    if not setup.get("operator_confirmed_at"):
        missing.append("operator_confirmed_at")
    if str(setup.get("status", "")).lower() in {"template_incomplete", "incomplete"}:
        if "status" not in missing:
            missing.append("status")
    return missing


def operator_setup_status(
    setup: dict | None,
    *,
    campaign_id: str | None = None,
    identity: str | None = None,
) -> dict:
    missing: list[str] = []
    if not setup:
        missing = list(SETUP_REQUIRED_FIELDS) + ["operator_confirmed_at"]
        return {"present": False, "ready": False, "missing": missing}
    identities = setup.get("identities")
    if isinstance(identities, dict) and identities:
        if campaign_id or identity:
            name, data = resolve_operator_identity(setup, campaign_id=campaign_id, identity=identity)
            missing = _identity_missing(setup, data)
            return {"present": True, "ready": not missing, "missing": missing, "identity": name}
        per_identity = {}
        all_missing: list[str] = []
        for name in identities:
            _, data = resolve_operator_identity(setup, identity=name)
            per_missing = _identity_missing(setup, data)
            per_identity[name] = {"ready": not per_missing, "missing": per_missing}
            all_missing.extend(f"{name}.{item}" for item in per_missing)
        return {"present": True, "ready": not all_missing, "missing": all_missing, "identities": per_identity}
    missing = _identity_missing(setup, setup)
    return {"present": True, "ready": not missing, "missing": missing}


def setup_tokens(
    setup: dict | None,
    *,
    campaign_id: str | None = None,
    identity: str | None = None,
) -> dict[str, str]:
    if not setup:
        return {}
    _, data = resolve_operator_identity(setup, campaign_id=campaign_id, identity=identity)
    out = {}
    if data.get("display_name") and "__" not in str(data.get("display_name")):
        out["sender_name"] = str(data["display_name"])
    if data.get("business_name") and "__" not in str(data.get("business_name")):
        out["business_name"] = str(data["business_name"])
    if data.get("postal_address") and "__" not in str(data.get("postal_address")):
        out["postal_address"] = str(data["postal_address"])
    return out


# ---------------------------------------------------------------------------
# Suppressions
# ---------------------------------------------------------------------------

def add_suppression(
    conn: sqlite3.Connection,
    kind: str,
    value: str,
    reason: str,
    source: str = "operator_or_reply",
    actor: str = "agent",
    export_path: Path | None = None,
) -> dict:
    ensure_db(conn)
    if kind not in {"email", "domain", "lead_id", "campaign"}:
        raise ValueError(f"unsupported suppression kind: {kind}")
    if not value or not value.strip():
        raise ValueError("suppression value is required")
    norm = _normalize_suppression_value(kind, value)
    now = utcnow()
    cur = conn.execute(
        """INSERT OR IGNORE INTO suppressions(kind, value, reason, source, permanent, created_at, created_by)
           VALUES (?,?,?,?,1,?,?)""",
        (kind, norm, reason or "unspecified", source, now, actor),
    )
    new = cur.rowcount > 0
    row = conn.execute("SELECT * FROM suppressions WHERE kind=? AND value=?", (kind, norm)).fetchone()
    if new:
        record_event(conn, "suppressed", actor, campaign_id=norm if kind == "campaign" else None,
                     lead_id=norm if kind == "lead_id" else None,
                     payload={"kind": kind, "value": norm, "reason": reason, "source": source})
        log_audit(conn, actor, "suppression.add", "suppression", f"{kind}:{norm}",
                  {"reason": reason, "source": source})
    conn.commit()
    export_suppressions(conn, export_path or SUPPRESSIONS_PATH)
    return dict(row)


def export_suppressions(conn: sqlite3.Connection, path: Path | None = None) -> None:
    path = path or SUPPRESSIONS_PATH
    rows = conn.execute(
        """SELECT kind, value, reason, source, permanent, created_at, created_by
           FROM suppressions ORDER BY kind, value"""
    ).fetchall()
    entries = [dict(row) for row in rows]
    payload = {
        "schema": "vrooli.outreach.suppressions/v1",
        "updated": today().isoformat(),
        "entries": entries,
        "note": (
            "Permanent global suppression list exported from outreach.db. Add an email, "
            "domain, campaign or lead ID only from an actual opt-out/complaint or operator "
            "decision; never remove except by operator correction."
        ),
    }
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(payload, indent=2, ensure_ascii=False) + "\n")


def suppression_matches(
    conn: sqlite3.Connection,
    *,
    email: str | None = None,
    domain: str | None = None,
    lead_id: str | None = None,
    campaign_id: str | None = None,
) -> list[dict]:
    ensure_db(conn)
    email_norm = (email or "").strip().lower() or None
    domain_norm = (domain or "").strip().lower() or None
    if email_norm and "@" in email_norm:
        email_domain = email_norm.split("@", 1)[1]
    else:
        email_domain = None
    rows = conn.execute("SELECT * FROM suppressions").fetchall()
    hits: list[dict] = []
    for row in rows:
        kind, value = row["kind"], str(row["value"]).lower()
        if kind == "email" and email_norm and value == email_norm:
            hits.append(dict(row))
        elif kind == "domain":
            if domain_norm and value == domain_norm.lstrip("@"):
                hits.append(dict(row))
            elif email_domain and value == email_domain:
                hits.append(dict(row))
        elif kind == "lead_id" and lead_id and str(row["value"]) == lead_id:
            hits.append(dict(row))
        elif kind == "campaign" and campaign_id and str(row["value"]) == campaign_id:
            hits.append(dict(row))
    return hits


# ---------------------------------------------------------------------------
# Qualification evidence ledger
# ---------------------------------------------------------------------------

QUALIFICATION_STATUSES = ("pass", "fail", "unknown")


def required_gates(conn: sqlite3.Connection, campaign_id: str) -> list[str]:
    row = conn.execute("SELECT qualification_json FROM campaigns WHERE id=?", (campaign_id,)).fetchone()
    if not row or not row["qualification_json"]:
        return []
    try:
        cfg = json.loads(row["qualification_json"]) or {}
    except Exception:
        return []
    return [str(g) for g in (cfg.get("required_gates") or [])]


def _qualification_from_legacy(lead: sqlite3.Row) -> dict:
    try:
        gates = json.loads(lead["gates_json"] or "{}")
    except Exception:
        gates = {}
    gates = {g: v for g, v in gates.items() if g != "audience_profile_json"}
    passed = [g for g, v in gates.items() if v == "pass"]
    failed = [g for g, v in gates.items() if v == "fail"]
    other = [g for g, v in gates.items() if v not in {"pass", "fail"}]
    qualified = lead["status"] == "qualified" and not failed and not other
    return {
        "qualified": qualified,
        "required_gates": sorted(gates),
        "passed": sorted(passed),
        "missing": [] if gates else ["qualification_config_missing"],
        "unknown": sorted(other),
        "failed": sorted(failed),
        "evidence": {},
        "status": "qualified" if qualified else ("failed" if failed else "held"),
    }


def lead_qualification(conn: sqlite3.Connection, campaign_id: str, lead_id: str) -> dict:
    ensure_db(conn)
    lead = get_lead(conn, campaign_id, lead_id)
    if not lead:
        raise ValueError(f"unknown lead {campaign_id}/{lead_id}")
    required = required_gates(conn, campaign_id)
    if not required:
        return _qualification_from_legacy(lead)
    rows = conn.execute(
        "SELECT * FROM lead_gate_evidence WHERE campaign_id=? AND lead_id=? ORDER BY gate",
        (campaign_id, lead_id),
    ).fetchall()
    evidence = {r["gate"]: dict(r) for r in rows}
    missing = [g for g in required if g not in evidence]
    unknown = [g for g in required if g in evidence and evidence[g]["status"] == "unknown"]
    failed = [g for g in required if g in evidence and evidence[g]["status"] == "fail"]
    passed = [g for g in required if g in evidence and evidence[g]["status"] == "pass"]
    qualified = len(passed) == len(required)
    return {
        "qualified": qualified,
        "required_gates": required,
        "passed": passed,
        "missing": missing,
        "unknown": unknown,
        "failed": failed,
        "evidence": evidence,
        "status": "qualified" if qualified else ("failed" if failed else "held"),
    }


def record_gate_evidence(
    conn: sqlite3.Connection,
    campaign_id: str,
    lead_id: str,
    gate: str,
    status: str,
    evidence_ref: str,
    evidence_date: str,
    *,
    note: str = "",
    actor: str = "agent",
) -> dict:
    ensure_db(conn)
    if not get_campaign(conn, campaign_id):
        raise ValueError(f"unknown campaign {campaign_id}")
    if not get_lead(conn, campaign_id, lead_id):
        raise ValueError(f"unknown lead {campaign_id}/{lead_id}")
    required = required_gates(conn, campaign_id)
    if required and gate not in required:
        raise ValueError(f"gate {gate} is not required for {campaign_id} (required: {', '.join(required)})")
    if status not in QUALIFICATION_STATUSES:
        raise ValueError(f"status must be one of {', '.join(QUALIFICATION_STATUSES)}")
    if not str(evidence_ref or "").strip():
        raise ValueError("evidence_ref is required")
    if not re.match(r"^\d{4}-\d{2}-\d{2}", str(evidence_date or "")):
        raise ValueError("evidence_date must start with YYYY-MM-DD")
    before = lead_qualification(conn, campaign_id, lead_id)
    now = utcnow()
    conn.execute(
        """INSERT INTO lead_gate_evidence(campaign_id, lead_id, gate, status, evidence_ref, evidence_date,
               note, recorded_by, recorded_at) VALUES (?,?,?,?,?,?,?,?,?)
           ON CONFLICT(campaign_id, lead_id, gate) DO UPDATE SET
               status=excluded.status, evidence_ref=excluded.evidence_ref,
               evidence_date=excluded.evidence_date, note=excluded.note,
               recorded_by=excluded.recorded_by, recorded_at=excluded.recorded_at""",
        (campaign_id, lead_id, gate, status, str(evidence_ref), str(evidence_date), note or "", actor, now),
    )
    after = lead_qualification(conn, campaign_id, lead_id)
    record_event(conn, "gate_evidence_recorded", actor, campaign_id=campaign_id, lead_id=lead_id,
                 payload={"gate": gate, "status": status, "evidence_ref": str(evidence_ref),
                          "evidence_date": str(evidence_date)})
    log_audit(conn, actor, "qualification.gate_evidence", "lead", f"{campaign_id}/{lead_id}",
              {"gate": gate, "status": status, "evidence_ref": str(evidence_ref)})
    if after["qualified"] and not before["qualified"]:
        record_event(conn, "lead_qualified", actor, campaign_id=campaign_id, lead_id=lead_id,
                     payload={"required_gates": after["required_gates"]})
        log_audit(conn, actor, "qualification.qualified", "lead", f"{campaign_id}/{lead_id}",
                  {"required_gates": after["required_gates"]})
    conn.commit()
    return {"campaign_id": campaign_id, "lead_id": lead_id, "gate": gate, "status": status,
            "qualified": after["qualified"], "qualification": after}


def qualification_summary(conn: sqlite3.Connection, campaign_id: str | None = None) -> dict:
    ensure_db(conn)
    q = "SELECT id FROM campaigns"
    params: list = []
    if campaign_id:
        q += " WHERE id=?"
        params.append(campaign_id)
    campaigns = conn.execute(q + " ORDER BY id", params).fetchall()
    out = {}
    for c in campaigns:
        cid = c["id"]
        leads = conn.execute("SELECT lead_id FROM leads WHERE campaign_id=? ORDER BY lead_id", (cid,)).fetchall()
        rows = []
        counts = {"qualified": 0, "held": 0, "failed": 0}
        for lrow in leads:
            qual = lead_qualification(conn, cid, lrow["lead_id"])
            counts[qual["status"]] = counts.get(qual["status"], 0) + 1
            rows.append({
                "lead_id": lrow["lead_id"],
                "status": qual["status"],
                "qualified": qual["qualified"],
                "passed": qual["passed"],
                "missing": qual["missing"],
                "unknown": qual["unknown"],
                "failed": qual["failed"],
            })
        out[cid] = {"required_gates": required_gates(conn, cid), "counts": counts, "leads": rows}
    return {"schema": "vrooli.outreach.qualification-summary/v1", "generated_at": utcnow(),
            "campaigns": out, "external_effects": "none"}


# ---------------------------------------------------------------------------
# Events / audit / state helpers
# ---------------------------------------------------------------------------

def record_event(
    conn: sqlite3.Connection,
    kind: str,
    actor: str,
    *,
    campaign_id: str | None = None,
    lead_id: str | None = None,
    payload: dict | None = None,
) -> int:
    cur = conn.execute(
        """INSERT INTO events(campaign_id, lead_id, kind, actor, payload_json, created_at)
           VALUES (?,?,?,?,?,?)""",
        (campaign_id, lead_id, kind, actor, _json_dump(payload or {}), utcnow()),
    )
    return int(cur.lastrowid)


def log_audit(
    conn: sqlite3.Connection,
    actor: str,
    action: str,
    entity: str | None = None,
    entity_id: str | None = None,
    details: dict | None = None,
) -> None:
    conn.execute(
        """INSERT INTO audit_log(at, actor, action, entity, entity_id, details_json)
           VALUES (?,?,?,?,?,?)""",
        (utcnow(), actor, action, entity, entity_id, _json_dump(details or {})),
    )


def get_lead(conn: sqlite3.Connection, campaign_id: str, lead_id: str) -> sqlite3.Row | None:
    return conn.execute(
        "SELECT * FROM leads WHERE campaign_id=? AND lead_id=?",
        (campaign_id, lead_id),
    ).fetchone()


def get_campaign(conn: sqlite3.Connection, campaign_id: str) -> sqlite3.Row | None:
    return conn.execute("SELECT * FROM campaigns WHERE id=?", (campaign_id,)).fetchone()


def get_state(conn: sqlite3.Connection, campaign_id: str, lead_id: str) -> sqlite3.Row | None:
    return conn.execute(
        "SELECT * FROM conversation_state WHERE campaign_id=? AND lead_id=?",
        (campaign_id, lead_id),
    ).fetchone()


def set_state(
    conn: sqlite3.Connection,
    campaign_id: str,
    lead_id: str,
    *,
    phase: str | None = None,
    branch_state: str | None = None,
    current_node_id: str | None = None,
    last_reply_class: str | None = None,
) -> None:
    state = get_state(conn, campaign_id, lead_id)
    if not state:
        raise StateTransitionError(f"no conversation state for {campaign_id}/{lead_id}")
    conn.execute(
        """UPDATE conversation_state SET
               phase=COALESCE(?, phase),
               branch_state=COALESCE(?, branch_state),
               current_node_id=COALESCE(?, current_node_id),
               last_reply_class=COALESCE(?, last_reply_class),
               updated_at=?
           WHERE campaign_id=? AND lead_id=?""",
        (phase, branch_state, current_node_id, last_reply_class, utcnow(), campaign_id, lead_id),
    )


def add_outcome(
    conn: sqlite3.Connection,
    campaign_id: str,
    lead_id: str | None,
    kind: str,
    value: float | None,
    evidence: str,
    actor: str = "agent",
) -> int:
    ensure_db(conn)
    if kind not in {"meeting", "proposal", "win", "operator_minutes", "agent_minutes", "note"}:
        raise ValueError(f"unsupported outcome kind: {kind}")
    cur = conn.execute(
        """INSERT INTO outcomes(campaign_id, lead_id, kind, value, evidence, actor, created_at)
           VALUES (?,?,?,?,?,?,?)""",
        (campaign_id, lead_id, kind, value, evidence, actor, utcnow()),
    )
    record_event(conn, "outcome_recorded", actor, campaign_id=campaign_id, lead_id=lead_id,
                 payload={"kind": kind, "value": value, "evidence": evidence})
    log_audit(conn, actor, "outcome.add", "outcome", str(cur.lastrowid),
              {"kind": kind, "value": value})
    conn.commit()
    return int(cur.lastrowid)


# ---------------------------------------------------------------------------
# Approval / delivery receipt state machine
# ---------------------------------------------------------------------------

def _receipt_text(receipt: dict, *fields: str) -> tuple[str | None, list[str]]:
    missing = [f for f in fields if not str(receipt.get(f) or "").strip()]
    return (None if missing else "ok"), missing


def _approval_row(conn: sqlite3.Connection, proposal_id: str) -> sqlite3.Row | None:
    return conn.execute("SELECT * FROM approvals WHERE proposal_id=?", (proposal_id,)).fetchone()


def _refuse(conn: sqlite3.Connection, receipt: dict, reason: str, actor: str = "system") -> None:
    try:
        record_event(
            conn,
            "transition_refused",
            actor,
            campaign_id=receipt.get("campaign_id"),
            lead_id=receipt.get("lead_id"),
            payload={"kind": receipt.get("kind"), "reason": reason, "source": receipt.get("source")},
        )
        conn.commit()
    except Exception:
        pass
    raise StateTransitionError(reason)


def apply_mail_receipt(conn: sqlite3.Connection, receipt: dict, *, actor: str = "vrooli-mail-adapter") -> dict:
    """Apply a Vrooli Mail / Notification Hub receipt.

    Only valid, exact-revision receipts advance approval/delivery state. Anything
    else is refused and leaves state unchanged. This function never sends.
    """
    ensure_db(conn)
    if not isinstance(receipt, dict):
        _refuse(conn, {"kind": "unknown"}, "receipt must be a JSON object")
    source = str(receipt.get("source") or "")
    kind = str(receipt.get("kind") or "")
    if source not in {"vrooli-mail", "notification-hub"}:
        _refuse(conn, receipt, "receipt source must be vrooli-mail or notification-hub")
    if "receipt_ref" in receipt and not str(receipt.get("receipt_ref") or "").strip():
        _refuse(conn, receipt, "receipt_ref, when present, must be non-empty")

    if kind == "review_submitted":
        _, missing = _receipt_text(
            receipt,
            "campaign_id", "lead_id", "proposal_id", "draft_id", "draft_revision",
            "submitted_at", "receipt_ref",
        )
        if missing:
            _refuse(conn, receipt, f"review_submitted missing fields: {', '.join(missing)}")
        cid, lid = receipt["campaign_id"], receipt["lead_id"]
        if not get_campaign(conn, cid):
            _refuse(conn, receipt, f"unknown campaign {cid}")
        lead = get_lead(conn, cid, lid)
        if not lead:
            _refuse(conn, receipt, f"unknown lead {cid}/{lid}")
        campaign = get_campaign(conn, cid)
        if campaign["status"] in {"prepared_held", "prepared_awaiting_offer_release"}:
            _refuse(conn, receipt, f"campaign {cid} is {campaign['status']}; release gate not open")
        if suppression_matches(conn, lead_id=lid, campaign_id=cid,
                               email=lead["public_contact"] if lead["public_contact"] and "@" in lead["public_contact"] else None):
            _refuse(conn, receipt, "suppression hit")
        existing = _approval_row(conn, receipt["proposal_id"])
        if existing:
            if existing["state"] == "submitted_for_review" and existing["draft_revision"] == str(receipt["draft_revision"]) and existing["draft_id"] == str(receipt["draft_id"]):
                return {"status": "idempotent", "proposal_id": existing["proposal_id"], "state": existing["state"]}
            if existing["state"] == "prepared_not_submitted":
                if existing["draft_id"] and existing["draft_id"] != str(receipt["draft_id"]):
                    _refuse(conn, receipt, "draft id mismatch for prepared approval")
            else:
                _refuse(conn, receipt, f"proposal {receipt['proposal_id']} already exists in state {existing['state']} with revision {existing['draft_revision']}")
        state = get_state(conn, cid, lid)
        allowed_phases = {"prepared_not_approved", "packet_prepared", "reply_packet_prepared", "reply_prepared_not_approved"}
        if not state or state["phase"] not in allowed_phases:
            _refuse(conn, receipt, f"lead {cid}/{lid} phase is {state['phase'] if state else 'missing'}, not prepared")
        now = utcnow()
        if existing:
            conn.execute(
                """UPDATE approvals SET draft_id=?, draft_revision=?, state='submitted_for_review',
                       source_receipt=?, updated_at=? WHERE proposal_id=?""",
                (str(receipt["draft_id"]), str(receipt["draft_revision"]),
                 str(receipt["receipt_ref"]), now, receipt["proposal_id"]),
            )
        else:
            conn.execute(
                """INSERT INTO approvals(proposal_id, campaign_id, lead_id, draft_id, draft_revision, state,
                       source_receipt, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?)""",
                (receipt["proposal_id"], cid, lid, str(receipt["draft_id"]), str(receipt["draft_revision"]),
                 "submitted_for_review", str(receipt["receipt_ref"]), now, now),
            )
        set_state(conn, cid, lid, phase="submitted_for_review")
        record_event(conn, "review_submitted", actor, campaign_id=cid, lead_id=lid,
                     payload={"proposal_id": receipt["proposal_id"], "draft_id": receipt["draft_id"],
                              "draft_revision": str(receipt["draft_revision"]), "receipt_ref": receipt["receipt_ref"]})
        log_audit(conn, actor, "approval.submitted", "approval", receipt["proposal_id"],
                  {"campaign_id": cid, "lead_id": lid, "draft_revision": str(receipt["draft_revision"])})
        conn.commit()
        return {"status": "applied", "proposal_id": receipt["proposal_id"], "state": "submitted_for_review"}

    if kind == "approval_decision":
        _, missing = _receipt_text(
            receipt,
            "proposal_id", "draft_revision", "decision", "decided_at", "decision_ref", "decided_by",
        )
        if missing:
            _refuse(conn, receipt, f"approval_decision missing fields: {', '.join(missing)}")
        if receipt["decision"] not in {"approved", "declined"}:
            _refuse(conn, receipt, "decision must be approved or declined")
        row = _approval_row(conn, receipt["proposal_id"])
        if not row:
            _refuse(conn, receipt, "no submitted review for proposal")
        if str(row["draft_revision"]) != str(receipt["draft_revision"]):
            _refuse(conn, receipt, "draft revision mismatch")
        if row["state"] == receipt["decision"] and row["decision_ref"] == receipt["decision_ref"]:
            return {"status": "idempotent", "proposal_id": row["proposal_id"], "state": row["state"]}
        if row["state"] != "submitted_for_review":
            _refuse(conn, receipt, f"proposal state is {row['state']}, not submitted_for_review")
        now = utcnow()
        conn.execute(
            """UPDATE approvals SET state=?, decision_ref=?, decided_by=?, decided_at=?, updated_at=?,
                   source_receipt=? WHERE proposal_id=?""",
            (receipt["decision"], str(receipt["decision_ref"]), str(receipt["decided_by"]),
             str(receipt["decided_at"]), now, str(receipt.get("receipt_ref") or receipt["decision_ref"]),
             row["proposal_id"]),
        )
        set_state(conn, row["campaign_id"], row["lead_id"], phase=receipt["decision"])
        record_event(conn, receipt["decision"], actor, campaign_id=row["campaign_id"], lead_id=row["lead_id"],
                     payload={"proposal_id": row["proposal_id"], "decision_ref": receipt["decision_ref"],
                              "decided_by": receipt["decided_by"], "draft_revision": str(receipt["draft_revision"])})
        log_audit(conn, actor, f"approval.{receipt['decision']}", "approval", row["proposal_id"],
                  {"decision_ref": receipt["decision_ref"]})
        conn.commit()
        return {"status": "applied", "proposal_id": row["proposal_id"], "state": receipt["decision"]}

    if kind == "delivery_result":
        if source != "vrooli-mail":
            _refuse(conn, receipt, "delivery_result must come from vrooli-mail")
        _, missing = _receipt_text(
            receipt,
            "proposal_id", "draft_revision", "command_id", "state", "receipt_ref",
        )
        if missing:
            _refuse(conn, receipt, f"delivery_result missing fields: {', '.join(missing)}")
        if receipt["state"] not in {"delivered", "failed", "uncertain"}:
            _refuse(conn, receipt, "delivery state must be delivered, failed or uncertain")
        row = _approval_row(conn, receipt["proposal_id"])
        if not row:
            _refuse(conn, receipt, "no review/approval for proposal")
        if row["state"] != "approved":
            _refuse(conn, receipt, f"proposal state is {row['state']}, not approved")
        if str(row["draft_revision"]) != str(receipt["draft_revision"]):
            _refuse(conn, receipt, "draft revision mismatch")
        existing = conn.execute("SELECT * FROM deliveries WHERE command_id=?", (receipt["command_id"],)).fetchone()
        if existing:
            if existing["state"] == receipt["state"] and existing["proposal_id"] == receipt["proposal_id"]:
                return {"status": "idempotent", "command_id": existing["command_id"], "state": existing["state"]}
            _refuse(conn, receipt, "conflicting result for existing command_id")
        now = utcnow()
        conn.execute(
            """INSERT INTO deliveries(command_id, proposal_id, campaign_id, lead_id, draft_revision,
                   state, source_receipt, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?)""",
            (receipt["command_id"], row["proposal_id"], row["campaign_id"], row["lead_id"],
             str(receipt["draft_revision"]), receipt["state"], str(receipt["receipt_ref"]), now, now),
        )
        phase = {"delivered": "delivered", "uncertain": "delivery_uncertain", "failed": "delivery_failed"}[receipt["state"]]
        set_state(conn, row["campaign_id"], row["lead_id"], phase=phase)
        record_event(conn, "delivery_" + receipt["state"], actor, campaign_id=row["campaign_id"],
                     lead_id=row["lead_id"], payload={"command_id": receipt["command_id"],
                                                      "proposal_id": row["proposal_id"],
                                                      "receipt_ref": receipt["receipt_ref"]})
        log_audit(conn, actor, "delivery." + receipt["state"], "delivery", receipt["command_id"],
                  {"proposal_id": row["proposal_id"]})
        conn.commit()
        return {"status": "applied", "command_id": receipt["command_id"], "state": receipt["state"]}

    _refuse(conn, receipt, f"unsupported receipt kind: {kind}")
    raise AssertionError("unreachable")


# ---------------------------------------------------------------------------
# Metrics / stop rule
# ---------------------------------------------------------------------------

ENGAGED_REPLY_CLASSES = {
    "positive", "curious", "send_info", "price", "call_requested", "referral",
    "after_call", "proposal_sent", "won", "reengage",
}


def metrics(conn: sqlite3.Connection) -> dict:
    ensure_db(conn)
    campaigns = conn.execute("SELECT id, line, project, status FROM campaigns ORDER BY id").fetchall()
    rows = []
    for c in campaigns:
        cid = c["id"]
        leads = conn.execute("SELECT lead_id, strategy FROM leads WHERE campaign_id=?", (cid,)).fetchall()
        strategies = sorted({l["strategy"] or "unassigned" for l in leads})
        for strategy in strategies:
            lead_ids = [l["lead_id"] for l in leads if (l["strategy"] or "unassigned") == strategy]
            placeholders = ",".join("?" for _ in lead_ids)
            sends = conn.execute(
                f"""SELECT COUNT(*) AS n FROM deliveries
                    WHERE campaign_id=? AND state='delivered' AND lead_id IN ({placeholders})""",
                (cid, *lead_ids),
            ).fetchone()["n"] if lead_ids else 0
            reply_rows = conn.execute(
                f"""SELECT payload_json FROM events
                    WHERE campaign_id=? AND kind='reply_classified' AND lead_id IN ({placeholders})""",
                (cid, *lead_ids),
            ).fetchall() if lead_ids else []
            replies = len(reply_rows)
            engaged = 0
            optouts = 0
            for r in reply_rows:
                try:
                    cls = json.loads(r["payload_json"]).get("class")
                except Exception:
                    cls = None
                if cls in ENGAGED_REPLY_CLASSES:
                    engaged += 1
                if cls == "opt_out":
                    optouts += 1
            outcome_rows = conn.execute(
                f"SELECT kind, COUNT(*) AS n, SUM(COALESCE(value,0)) AS total FROM outcomes WHERE campaign_id=? AND lead_id IN ({placeholders}) GROUP BY kind",
                (cid, *lead_ids),
            ).fetchall() if lead_ids else []
            outcomes = {r["kind"]: {"count": r["n"], "total": r["total"]} for r in outcome_rows}
            if sends == 0:
                stop_rule = "no_sends"
            elif sends < 30:
                stop_rule = "insufficient_volume"
            elif replies < 2:
                stop_rule = "stop_and_review"
            else:
                stop_rule = "continue_monitoring"
            rows.append({
                "campaign": cid,
                "line": c["line"],
                "strategy": strategy,
                "sends": sends,
                "replies": replies,
                "engaged_replies": engaged,
                "optouts": optouts,
                "meetings": outcomes.get("meeting", {}).get("count", 0),
                "proposals": outcomes.get("proposal", {}).get("count", 0),
                "wins": outcomes.get("win", {}).get("count", 0),
                "operator_minutes": outcomes.get("operator_minutes", {}).get("total", 0.0),
                "agent_minutes": outcomes.get("agent_minutes", {}).get("total", 0.0),
                "stop_rule": stop_rule,
                "stop_rule_note": (
                    "No sends recorded; metrics are unavailable, not zero-performance evidence."
                    if sends == 0 else
                    "Fewer than 30 sends; stop rule is not yet determinable."
                    if sends < 30 else
                    "Fewer than 2 answers in the first 30 sends; stop and review."
                    if replies < 2 else
                    "At least 2 answers in the first 30 sends; monitoring may continue."
                ),
            })
    return {
        "generated_at": utcnow(),
        "external_effects": "disabled",
        "send_credential": "none",
        "definitions": {
            "send": "Vrooli Mail delivery receipt with state=delivered",
            "reply": "a human reply classified by the reply router (holds excluded)",
            "engaged_reply": "reply in an interested or advancing class",
            "stop_rule": "a route with fewer than 2 answers in its first 30 sends stops and is reviewed",
        },
        "strategies": rows,
    }


def _validate_arms(mode: str, arms: list[dict]) -> list[dict]:
    if not arms:
        raise ValueError("experiment needs at least one arm")
    names = []
    out = []
    for arm in arms:
        name = str(arm.get("arm") or "").strip()
        if not name:
            raise ValueError("arm name required")
        if name in names:
            raise ValueError(f"duplicate arm {name}")
        names.append(name)
        weight = arm.get("weight", 1)
        try:
            weight = int(weight)
        except Exception:
            raise ValueError(f"arm {name} weight must be integer >= 0")
        if weight < 0:
            raise ValueError(f"arm {name} weight must be >= 0")
        if mode == "observational_strategy":
            strategy = str(arm.get("strategy") or "").strip()
            if not strategy:
                raise ValueError(f"observational arm {name} needs strategy")
            out.append({"arm": name, "strategy": strategy, "weight": weight or 1})
        else:
            seq = str(arm.get("sequence_id") or arm.get("strategy") or "").strip()
            if not seq:
                raise ValueError(f"randomized arm {name} needs sequence_id")
            out.append({"arm": name, "sequence_id": seq, "weight": weight})
    if mode == "randomized_sequence" and sum(a["weight"] for a in out) <= 0:
        raise ValueError("randomized experiment needs positive weight")
    return out


def create_experiment(
    conn: sqlite3.Connection,
    experiment_id: str,
    campaign_id: str,
    name: str,
    mode: str,
    arms: list[dict],
    actor: str = "agent",
) -> dict:
    ensure_db(conn)
    if not get_campaign(conn, campaign_id):
        raise ValueError(f"unknown campaign {campaign_id}")
    if not experiment_id:
        raise ValueError("experiment id required")
    clean = _validate_arms(mode, arms)
    now = utcnow()
    exists = conn.execute("SELECT * FROM experiments WHERE id=?", (experiment_id,)).fetchone()
    if exists and exists["campaign_id"] != campaign_id:
        raise ValueError("experiment id already belongs to another campaign")
    conn.execute(
        """INSERT INTO experiments(id, campaign_id, name, mode, arms_json, status, created_at, updated_at)
           VALUES (?,?,?,?,?,?,?,?)
           ON CONFLICT(id) DO UPDATE SET name=excluded.name, mode=excluded.mode,
               arms_json=excluded.arms_json, updated_at=excluded.updated_at""",
        (experiment_id, campaign_id, name, mode, _json_dump(clean), "prepared", now, now),
    )
    log_audit(conn, actor, "experiment.create", "experiment", experiment_id,
              {"campaign_id": campaign_id, "mode": mode, "arms": clean})
    conn.commit()
    return {"id": experiment_id, "campaign": campaign_id, "name": name, "mode": mode, "arms": clean}


def _bucket_for(experiment_id: str, lead_id: str, arms: list[dict]) -> dict:
    import hashlib
    total = sum(int(a.get("weight", 0)) for a in arms)
    if total <= 0:
        raise ValueError("arms have no positive weight")
    digest = hashlib.sha256(f"{experiment_id}:{lead_id}".encode("utf-8")).hexdigest()
    point = int(digest[:12], 16) % total
    running = 0
    for arm in arms:
        running += int(arm.get("weight", 0))
        if point < running:
            return arm
    return arms[-1]


def assign_experiment(
    conn: sqlite3.Connection,
    experiment_id: str,
    *,
    actor: str = "agent",
    lead_ids: list[str] | None = None,
) -> dict:
    ensure_db(conn)
    exp = conn.execute("SELECT * FROM experiments WHERE id=?", (experiment_id,)).fetchone()
    if not exp:
        raise ValueError(f"unknown experiment {experiment_id}")
    arms = json.loads(exp["arms_json"] or "[]")
    campaign_id = exp["campaign_id"]
    leads = conn.execute("SELECT * FROM leads WHERE campaign_id=? ORDER BY lead_id", (campaign_id,)).fetchall()
    if lead_ids is not None:
        wanted = set(lead_ids)
        leads = [l for l in leads if l["lead_id"] in wanted]
    assigned = []
    skipped = []
    now = utcnow()
    for lead in leads:
        lid = lead["lead_id"]
        if exp["mode"] == "observational_strategy":
            arm = next((a for a in arms if a.get("strategy") == lead["strategy"]), None)
            if not arm:
                skipped.append({"lead_id": lid, "reason": f"no arm for strategy {lead['strategy']}"})
                continue
            arm_name = arm["arm"]
            seq_id = None
            state = get_state(conn, campaign_id, lid)
            if state and state["sequence_id"]:
                seq_id = state["sequence_id"]
        else:
            arm = _bucket_for(experiment_id, lid, arms)
            arm_name = arm["arm"]
            seq_id = arm["sequence_id"]
        conn.execute(
            """INSERT INTO experiment_assignments(experiment_id, campaign_id, lead_id, arm, strategy, sequence_id, assigned_at)
               VALUES (?,?,?,?,?,?,?)
               ON CONFLICT(experiment_id, lead_id) DO UPDATE SET
                   arm=excluded.arm, strategy=excluded.strategy, sequence_id=excluded.sequence_id,
                   assigned_at=excluded.assigned_at""",
            (experiment_id, campaign_id, lid, arm_name, lead["strategy"], seq_id, now),
        )
        if exp["mode"] == "randomized_sequence" and seq_id:
            if not conn.execute("SELECT 1 FROM sequences WHERE id=?", (seq_id,)).fetchone():
                raise ValueError(f"sequence {seq_id} not found for arm {arm_name}")
            # update the sequence used by routing/packets for this assigned lead
            conn.execute(
                "UPDATE conversation_state SET sequence_id=?, updated_at=? WHERE campaign_id=? AND lead_id=?",
                (seq_id, now, campaign_id, lid),
            )
        assigned.append({"lead_id": lid, "arm": arm_name, "strategy": lead["strategy"], "sequence_id": seq_id})
    conn.execute("UPDATE experiments SET status='assigned', updated_at=? WHERE id=?", (now, experiment_id))
    record_event(conn, "experiment_assigned", actor, campaign_id=campaign_id,
                 payload={"experiment_id": experiment_id, "assigned": len(assigned), "skipped": len(skipped)})
    log_audit(conn, actor, "experiment.assign", "experiment", experiment_id,
              {"assigned": len(assigned), "skipped": len(skipped)})
    conn.commit()
    return {"experiment": experiment_id, "assigned": assigned, "skipped": skipped}


def experiment_report(conn: sqlite3.Connection, experiment_id: str) -> dict:
    ensure_db(conn)
    exp = conn.execute("SELECT * FROM experiments WHERE id=?", (experiment_id,)).fetchone()
    if not exp:
        raise ValueError(f"unknown experiment {experiment_id}")
    arms = json.loads(exp["arms_json"] or "[]")
    assignments = conn.execute(
        "SELECT * FROM experiment_assignments WHERE experiment_id=? ORDER BY lead_id", (experiment_id,)
    ).fetchall()
    by_arm: dict[str, list[sqlite3.Row]] = {a["arm"]: [] for a in arms}
    for row in assignments:
        by_arm.setdefault(row["arm"], []).append(row)
    rows = []
    for arm in arms:
        name = arm["arm"]
        lead_ids = [r["lead_id"] for r in by_arm.get(name, [])]
        sends = replies = engaged = optouts = 0
        if lead_ids:
            ph = ",".join("?" for _ in lead_ids)
            sends = conn.execute(
                f"SELECT COUNT(*) FROM deliveries WHERE campaign_id=? AND state='delivered' AND lead_id IN ({ph})",
                (exp["campaign_id"], *lead_ids),
            ).fetchone()[0]
            reply_rows = conn.execute(
                f"SELECT payload_json FROM events WHERE campaign_id=? AND kind='reply_classified' AND lead_id IN ({ph})",
                (exp["campaign_id"], *lead_ids),
            ).fetchall()
            replies = len(reply_rows)
            for rr in reply_rows:
                try:
                    cls = json.loads(rr["payload_json"]).get("class")
                except Exception:
                    cls = None
                if cls in ENGAGED_REPLY_CLASSES:
                    engaged += 1
                if cls == "opt_out":
                    optouts += 1
        outcomes = {}
        if lead_ids:
            ph = ",".join("?" for _ in lead_ids)
            for r in conn.execute(
                f"SELECT kind, COUNT(*) AS n, SUM(COALESCE(value,0)) AS total FROM outcomes WHERE campaign_id=? AND lead_id IN ({ph}) GROUP BY kind",
                (exp["campaign_id"], *lead_ids),
            ).fetchall():
                outcomes[r["kind"]] = {"count": r["n"], "total": r["total"]}
        if sends == 0:
            stop_rule = "no_sends"
            note = "No sends recorded; metrics are unavailable, not zero-performance evidence."
        elif sends < 30:
            stop_rule = "insufficient_volume"
            note = "Fewer than 30 sends; stop rule is not yet determinable."
        elif replies < 2:
            stop_rule = "stop_and_review"
            note = "Fewer than 2 answers in the first 30 sends; stop and review this arm."
        else:
            stop_rule = "continue_monitoring"
            note = "At least 2 answers in the first 30 sends; monitoring may continue."
        rows.append({
            "arm": name,
            "assignment": arm,
            "assigned_leads": len(lead_ids),
            "lead_ids": lead_ids,
            "sends": sends,
            "replies": replies,
            "engaged_replies": engaged,
            "optouts": optouts,
            "meetings": outcomes.get("meeting", {}).get("count", 0),
            "proposals": outcomes.get("proposal", {}).get("count", 0),
            "wins": outcomes.get("win", {}).get("count", 0),
            "operator_minutes": outcomes.get("operator_minutes", {}).get("total", 0.0),
            "agent_minutes": outcomes.get("agent_minutes", {}).get("total", 0.0),
            "stop_rule": stop_rule,
            "stop_rule_note": note,
        })
    return {
        "schema": "vrooli.outreach.experiment-report/v1",
        "generated_at": utcnow(),
        "experiment": experiment_id,
        "campaign": exp["campaign_id"],
        "name": exp["name"],
        "mode": exp["mode"],
        "status": exp["status"],
        "arms": rows,
        "external_effects": "disabled",
        "send_credential": "none",
        "note": "Observational assignments use each lead's existing strategy and do not randomize; randomized_sequence assigns sequence variants deterministically by hash. No arm result is claimed before sends/replies exist.",
    }


def experiment_summary(conn: sqlite3.Connection) -> list[dict]:
    ensure_db(conn)
    rows = conn.execute("SELECT * FROM experiments ORDER BY id").fetchall()
    out = []
    for r in rows:
        count = conn.execute(
            "SELECT COUNT(*) FROM experiment_assignments WHERE experiment_id=?", (r["id"],)
        ).fetchone()[0]
        out.append({
            "id": r["id"], "campaign": r["campaign_id"], "name": r["name"],
            "mode": r["mode"], "status": r["status"], "arms": json.loads(r["arms_json"] or "[]"),
            "assignments": count,
        })
    return out


def db_status(conn: sqlite3.Connection, outreach_dir: Path = OUTREACH) -> dict:
    ensure_db(conn)
    def count(table: str) -> int:
        return int(conn.execute(f"SELECT COUNT(*) FROM {table}").fetchone()[0])

    approval_rows = conn.execute(
        "SELECT state, COUNT(*) AS n FROM approvals GROUP BY state ORDER BY state"
    ).fetchall()
    delivery_rows = conn.execute(
        "SELECT state, COUNT(*) AS n FROM deliveries GROUP BY state ORDER BY state"
    ).fetchall()
    phase_rows = conn.execute(
        "SELECT phase, COUNT(*) AS n FROM conversation_state GROUP BY phase ORDER BY phase"
    ).fetchall()
    packets = len(list((outreach_dir / "prepared").glob("*/*/packet.md"))) if (outreach_dir / "prepared").exists() else 0
    qual = qualification_summary(conn)
    qual_counts = {cid: data["counts"] for cid, data in qual["campaigns"].items()}
    return {
        "schema": "vrooli.outreach.store-summary/v1",
        "generated_at": utcnow(),
        "external_effects": "disabled",
        "send_credential": "none",
        "campaigns": count("campaigns"),
        "leads": count("leads"),
        "sequences": count("sequences"),
        "sequence_versions": count("sequence_versions"),
        "suppressions": count("suppressions"),
        "events": count("events"),
        "response_drafts": count("response_drafts"),
        "outcomes": count("outcomes"),
        "experiments": count("experiments"),
        "experiment_assignments": count("experiment_assignments"),
        "approvals": {r["state"]: r["n"] for r in approval_rows},
        "deliveries": {r["state"]: r["n"] for r in delivery_rows},
        "conversation_phases": {r["phase"]: r["n"] for r in phase_rows},
        "prepared_packets": packets,
        "operator_setup": operator_setup_status(load_operator_setup()),
        "rules_register_present": RULES_PATH.exists(),
        "qualification": qual_counts,
    }
