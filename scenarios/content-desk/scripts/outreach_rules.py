#!/usr/bin/env python3
"""Dated rule register and fail-closed readiness checks for outreach."""
from __future__ import annotations

import datetime as dt
import json
import re
from pathlib import Path

import outreach_store as store

TOKEN_RE = re.compile(r"\{\{([a-z_]+)\}\}")
OPT_OUT_RE = re.compile(r"\b(stop|unsubscribe|opt[\s-]?out|remove)\b", re.I)
ALLOWED_FINAL_SEQUENCE_STATUSES = {"active", "approved", "final"}
PLATFORM_RULE_TARGETS = {
    "Upwork", "Freelancer.com", "Fiverr", "Contra", "LinkedIn", "HN",
    "Reddit", "n8n forum", "Make forum", "Wellfound", "CAN-SPAM", "TCPA",
}
ROUTE_GATED_PLATFORMS = PLATFORM_RULE_TARGETS - {"CAN-SPAM", "TCPA"}


def load_register(path: Path | None = None) -> dict:
    path = path or store.RULES_PATH
    if not path.exists():
        raise FileNotFoundError(f"rule register not found: {path}")
    register = json.loads(path.read_text())
    problems = register_problems(register)
    if problems:
        raise ValueError("invalid outreach rule register: " + "; ".join(problems))
    return register


def register_problems(register: dict, *, today: dt.date | None = None) -> list[str]:
    """Reject incomplete or malformed source rules before the data can open an outreach route."""
    today = today or dt.date.today()
    if not isinstance(register, dict) or register.get("workstream") != "OE1":
        return ["workstream must be OE1"]
    audience_gate = register.get("audience_gate")
    if (not isinstance(audience_gate, dict) or audience_gate.get("enabled") is not True
            or set(audience_gate.get("allowed_languages") or []) != {"en", "en-US"}
            or set(audience_gate.get("allowed_recipient_types") or []) != {"business"}):
        return ["audience_gate must allow only evidenced English and business recipients"]
    rows = register.get("platform_clauses") if isinstance(register, dict) else None
    if not isinstance(rows, list):
        return ["platform_clauses must be a list"]
    by_platform: dict[str, list[dict]] = {}
    problems: list[str] = []
    for index, row in enumerate(rows):
        if not isinstance(row, dict):
            problems.append(f"platform clause {index} must be an object")
            continue
        platform = row.get("platform")
        by_platform.setdefault(platform, []).append(row)
        try:
            checked = dt.date.fromisoformat(row.get("checked_on", ""))
        except (TypeError, ValueError):
            checked = None
        if not isinstance(row.get("id"), str) or not row["id"].strip():
            problems.append(f"platform clause {index} has no id")
        if not isinstance(row.get("source"), str) or not row["source"].startswith("https://"):
            problems.append(f"platform clause {platform!r} has no HTTPS source")
        if not checked or checked > today:
            problems.append(f"platform clause {platform!r} has an invalid checked_on date")
        if not isinstance(row.get("clause"), str) or len(row["clause"].strip()) < 12:
            problems.append(f"platform clause {platform!r} has no actual clause text")
        if platform in ROUTE_GATED_PLATFORMS:
            gate = row.get("route_gate")
            if (not isinstance(gate, dict) or not gate.get("source_markers")
                    or not isinstance(gate.get("allowed_channels"), list)):
                problems.append(f"platform clause {platform!r} has no route gate data")
    missing = sorted(PLATFORM_RULE_TARGETS - set(by_platform))
    duplicate = sorted(name for name, entries in by_platform.items() if name in PLATFORM_RULE_TARGETS and len(entries) != 1)
    if missing:
        problems.append("missing platform clauses: " + ", ".join(missing))
    if duplicate:
        problems.append("duplicate platform clauses: " + ", ".join(duplicate))
    return problems


def _add(checks: list[dict], check_id: str, status: str, detail: str,
         sources: list[dict] | None = None) -> None:
    row = {"id": check_id, "status": status, "detail": detail}
    if sources:
        row["sources"] = sources
    checks.append(row)


def _clause_source(row: dict | None) -> dict | None:
    if not row:
        return None
    return {"label": row.get("source_title") or row.get("platform") or "Rule source",
            "url": row.get("source"), "checked_on": row.get("checked_on"),
            "clause_id": row.get("id"), "clause": row.get("clause")}


def _platform_clause(register: dict, platform: str) -> dict | None:
    return next((row for row in register.get("platform_clauses") or []
                 if row.get("platform") == platform), None)


def _source_marker_matches(source_family: str, marker: str) -> bool:
    source = str(source_family or "").strip().lower()
    marker = str(marker or "").strip().lower()
    if not source or not marker:
        return False
    if "." in marker:
        return marker in source
    return marker in re.findall(r"[a-z0-9]+", source)


def _audience_profile(lead: object) -> dict:
    """Read explicit, source-backed recipient attributes stored with the lead gates."""
    try:
        gates = json.loads(lead["gates_json"] or "{}")
        value = json.loads(gates.get("audience_profile_json") or "{}") if isinstance(gates, dict) else {}
    except (KeyError, TypeError, ValueError):
        return {}
    return value if isinstance(value, dict) else {}


def _first_outbound_tokens(conn, campaign_id: str, lead_id: str) -> tuple[list[str], str | None, str | None]:
    state = store.get_state(conn, campaign_id, lead_id)
    if not state or not state["sequence_id"]:
        return [], None, "sequence missing for lead"
    seq_row = conn.execute("SELECT raw_json, status FROM sequences WHERE id=?", (state["sequence_id"],)).fetchone()
    if not seq_row:
        return [], None, "sequence not found in store"
    seq = json.loads(seq_row["raw_json"])
    nodes = seq.get("nodes") or []
    node = next((n for n in nodes if n.get("kind") == "outbound"), None)
    if node is None and nodes:
        node = nodes[0]
    if node is None:
        return [], seq_row["status"], "sequence has no outbound node"
    text = " ".join(node.get("subject_options", []) or []) + " " + (node.get("body") or "")
    tokens = sorted(set(TOKEN_RE.findall(text)))
    return tokens, seq_row["status"], None


def evaluate(
    conn,
    campaign_id: str,
    lead_id: str,
    *,
    channel: str = "email",
    jurisdiction: str = "US",
    stage: str = "prepare",
    today_date: dt.date | None = None,
    setup: dict | None = None,
    register: dict | None = None,
) -> dict:
    """Evaluate a campaign/lead/channel/jurisdiction/stage against the rule register.

    Status is one of:
      blocked  - a hard policy rule fails; do not prepare or send
      not_ready - policy allows preparation but prerequisites are pending
      ready_for_approval - prerequisites are met; exact operator approval still required
      ready_for_vrooli_mail_delivery - approved exact revision and prerequisites met;
                                       Vrooli Mail still checks the current send grant
    """
    store.ensure_db(conn)
    today_date = today_date or store.today()
    checks: list[dict] = []
    blocks: list[str] = []
    pending: list[str] = []
    register = register or load_register()
    register_errors = register_problems(register, today=today_date)
    if register_errors:
        _add(checks, "platform_rule_register", "blocked", "; ".join(register_errors))
        blocks.append("platform_rule_register_invalid")
        return _result(campaign_id, lead_id, channel, jurisdiction, stage, checks, blocks, pending, "blocked")
    setup = setup if setup is not None else store.load_operator_setup()

    campaign = store.get_campaign(conn, campaign_id)
    lead = store.get_lead(conn, campaign_id, lead_id)
    if not campaign:
        _add(checks, "campaign_exists", "blocked", f"unknown campaign {campaign_id}")
        return _result(campaign_id, lead_id, channel, jurisdiction, stage, checks, blocks, pending, "blocked")
    if not lead:
        _add(checks, "lead_exists", "blocked", f"unknown lead {lead_id} in {campaign_id}")
        return _result(campaign_id, lead_id, channel, jurisdiction, stage, checks, blocks, pending, "blocked")
    _add(checks, "campaign_exists", "pass", f"{campaign_id} ({campaign['status']})")
    _add(checks, "lead_exists", "pass", f"{lead_id} ({lead['status']})")

    # Do not infer English or B2B from a campaign's general audience description.
    audience_gate = register.get("audience_gate") or {}
    if audience_gate.get("enabled"):
        profile = _audience_profile(lead)
        language = str(profile.get("recipient_language") or "").strip().lower()
        recipient_type = str(profile.get("recipient_type") or "").strip().lower()
        evidence_ref = str(profile.get("audience_evidence_ref") or "").strip()
        allowed_languages = {str(v).lower() for v in audience_gate.get("allowed_languages", [])}
        allowed_types = {str(v).lower() for v in audience_gate.get("allowed_recipient_types", [])}
        if (language not in allowed_languages or recipient_type not in allowed_types
                or not evidence_ref.startswith("https://")):
            check_status = "blocked" if stage == "send" else "pending"
            profile_source = ([{"label": "Recipient audience evidence", "url": evidence_ref}]
                              if evidence_ref.startswith("https://") else None)
            _add(checks, "audience_eligibility", check_status,
                 "recipient language, B2B type and source evidence are all required", profile_source)
            if stage == "send":
                blocks.append("audience_ineligible_or_unverified")
            else:
                pending.append("audience_profile_unverified")
        else:
            _add(checks, "audience_eligibility", "pass",
                 f"recipient language={language}; type={recipient_type}; source evidence present",
                 [{"label": "Recipient audience evidence", "url": evidence_ref}])

    # 1. Jurisdiction and channel fail closed.
    j = (register.get("jurisdictions") or {}).get(jurisdiction)
    if not j:
        j = (register.get("jurisdictions") or {}).get("default") or {"status": "blocked", "conditions": ["unregistered"]}
    jurisdiction_sources = [
        {"label": ref.get("label", "Jurisdiction source"), "url": ref.get("url")}
        for ref in j.get("references", []) if ref.get("url")
    ]
    if j.get("status") == "blocked":
        _add(checks, "jurisdiction", "blocked",
             f"{jurisdiction} is blocked: {'; '.join(j.get('conditions', [])) or j.get('reason', 'not allowed')}",
             jurisdiction_sources)
        blocks.append("jurisdiction_blocked")
    else:
        _add(checks, "jurisdiction", "pass", f"{jurisdiction}: {j.get('status')}", jurisdiction_sources)

    ch = (register.get("channels") or {}).get(channel)
    if not ch:
        _add(checks, "channel", "blocked", f"channel {channel} is not in the register")
        blocks.append("channel_unregistered")
    elif ch.get("status") == "blocked":
        source = _clause_source(_platform_clause(register, "TCPA")) if channel in {"call", "sms"} else None
        _add(checks, "channel", "blocked", f"{channel} is blocked: {ch.get('reason', 'not allowed')}",
             [source] if source else None)
        blocks.append("channel_blocked")
    else:
        channel_sources = []
        if channel == "email":
            source = _clause_source(_platform_clause(register, "CAN-SPAM"))
            if source:
                channel_sources.append(source)
        _add(checks, "channel", "pass", f"{channel}: {ch.get('status')}", channel_sources or None)
        if jurisdiction in (register.get("jurisdictions") or {}) and j.get("status") != "blocked":
            allowed_channels = j.get("channels") or []
            if channel not in allowed_channels:
                _add(checks, "jurisdiction_channel", "blocked",
                     f"{channel} is not enabled for {jurisdiction} (allowed: {', '.join(allowed_channels) or 'none'})")
                blocks.append("channel_not_allowed_in_jurisdiction")
            else:
                _add(checks, "jurisdiction_channel", "pass", f"{channel} enabled for {jurisdiction}")

    # 2. Origin and suppression.
    allowed_origins = set(register.get("allowed_origins") or [])
    origin = lead["origin"]
    if origin not in allowed_origins:
        _add(checks, "origin", "blocked", f"origin '{origin}' is not allowed (allowed: {', '.join(sorted(allowed_origins))})")
        blocks.append("origin_not_allowed")
    else:
        _add(checks, "origin", "pass", f"origin={origin}")

    source_family = lead["source_family"] or ""
    for row in register.get("platform_clauses") or []:
        gate = row.get("route_gate") or {}
        if any(_source_marker_matches(source_family, marker) for marker in gate.get("source_markers") or []):
            allowed = gate.get("allowed_channels") or []
            source = _clause_source(row)
            source_list = [source] if source else None
            if channel not in allowed:
                detail = f"{row['platform']} source family requires channel {', '.join(allowed) or '(none)'}; {channel} is held"
                _add(checks, "platform_origin_channel", "blocked", detail, source_list)
                blocks.append("marketplace_origin_channel_mismatch")
            else:
                _add(checks, "platform_origin_channel", "pass",
                     f"{row['platform']} is using an allowed channel", source_list)
            break

    email = lead["public_contact"] if lead["public_contact"] and "@" in lead["public_contact"] else None
    hits = store.suppression_matches(
        conn, email=email, lead_id=lead_id, campaign_id=campaign_id,
        domain=(email.split("@", 1)[1] if email else None),
    )
    if hits:
        _add(checks, "suppression", "blocked", "suppression hit: " + ", ".join(f"{h['kind']}={h['value']}" for h in hits))
        blocks.append("suppressed")
    else:
        _add(checks, "suppression", "pass", "no suppression match")

    # 3. Campaign release posture.
    if campaign["status"] in {"prepared_held", "prepared_awaiting_offer_release"}:
        _add(checks, "campaign_release", "pending", f"campaign status is {campaign['status']}; release gate not open")
        pending.append("campaign_release_gate")
    else:
        _add(checks, "campaign_release", "pass", f"campaign status {campaign['status']} allows preparation")

    # 4. Lead qualification gate from the evidence ledger (fail closed on missing/unknown/fail).
    qual = store.lead_qualification(conn, campaign_id, lead_id)
    if qual["qualified"]:
        _add(checks, "lead_qualification", "pass",
             f"lead qualified: all required gates pass ({', '.join(qual['required_gates'])})")
    else:
        parts = []
        if qual.get("failed"):
            parts.append("failed: " + ", ".join(qual["failed"]))
        if qual.get("missing"):
            parts.append("missing: " + ", ".join(qual["missing"]))
        if qual.get("unknown"):
            parts.append("unknown: " + ", ".join(qual["unknown"]))
        if not parts:
            parts.append(f"lead status {lead['status']}; no qualified all-gate record")
        _add(checks, "lead_qualification", "pending", "not send-eligible: " + "; ".join(parts))
        pending.append("lead_not_qualified")

    # 5. Operator setup, sender identity, footer/opt-out.
    if channel == "email":
        status = store.operator_setup_status(setup, campaign_id=campaign_id)
        if not status["ready"]:
            _add(checks, "operator_setup", "pending",
                 "operator setup incomplete; missing: " + ", ".join(status["missing"]))
            pending.append("operator_setup_incomplete")
        else:
            _, identity_setup = store.resolve_operator_identity(setup, campaign_id=campaign_id)
            identity_label = f" ({identity_setup.get('_identity')})" if identity_setup.get("_identity") else ""
            _add(checks, "operator_setup", "pass", "operator setup present and confirmed" + identity_label)
            footer = str(identity_setup.get("footer") or setup.get("footer") or "")
            if not footer.strip() or not OPT_OUT_RE.search(footer):
                _add(checks, "footer_opt_out", "blocked", "footer must include a working opt-out instruction")
                blocks.append("footer_opt_out_missing")
            else:
                _add(checks, "footer_opt_out", "pass", "footer includes opt-out instruction")
    else:
        _add(checks, "operator_setup", "pass", f"operator setup not required for {channel} route (operator executes)")
        _add(checks, "channel_operator_execution", "pending",
             "operator must read current platform rules and submit the post; agent does not post")
        pending.append("operator_executes_public_post")

    # 6. Sequence finality and tokens.
    tokens, seq_status, token_error = _first_outbound_tokens(conn, campaign_id, lead_id)
    if token_error:
        _add(checks, "sequence", "pending", token_error)
        pending.append("sequence_unavailable")
    else:
        if seq_status in ALLOWED_FINAL_SEQUENCE_STATUSES:
            _add(checks, "sequence_status", "pass", f"sequence status {seq_status}")
        else:
            _add(checks, "sequence_status", "pending", f"sequence status is {seq_status}; operator sequence review not complete")
            pending.append("sequence_not_finalized")

        setup_vals = store.setup_tokens(setup, campaign_id=campaign_id)
        unresolved: list[str] = []
        for token in tokens:
            if token in {"sender_name", "business_name", "postal_address"} and setup_vals.get(token):
                continue
            if token == "company" and campaign_id != "scryr-fence-south-jersey" and lead["organization"]:
                continue
            if token in {"first_name", "slot_1", "slot_2", "month", "sender_name", "postal_address", "business_name", "company"}:
                unresolved.append(token)
            else:
                unresolved.append(token)
        if unresolved:
            _add(checks, "personalization_tokens", "pending",
                 "unresolved tokens before send: " + ", ".join(sorted(set(unresolved))))
            pending.append("unresolved_personalization_tokens")
        else:
            _add(checks, "personalization_tokens", "pass", "all first-touch tokens resolved")

    # 7. Freshness.
    source_date = lead["source_date"]
    if not source_date:
        _add(checks, "freshness", "pending", "source_date missing")
        pending.append("source_date_missing")
    else:
        try:
            d = dt.date.fromisoformat(str(source_date)[:10])
            age = (today_date - d).days
            if age > 14:
                _add(checks, "freshness", "pending", f"source facts are {age} days old; re-check before send")
                pending.append("stale_source_facts")
            else:
                _add(checks, "freshness", "pass", f"source dated {d.isoformat()} ({age} days old)")
        except ValueError:
            _add(checks, "freshness", "pending", f"unparseable source_date {source_date}")
            pending.append("source_date_unparseable")

    # 8. Approval / send stage.
    state = store.get_state(conn, campaign_id, lead_id)
    approvals = conn.execute(
        "SELECT * FROM approvals WHERE campaign_id=? AND lead_id=? ORDER BY updated_at DESC",
        (campaign_id, lead_id),
    ).fetchall()
    approved = [a for a in approvals if a["state"] == "approved"]
    if stage != "send":
        _add(checks, "approval", "pass",
             "exact-revision operator approval is required before any send and is not granted by this check")
    else:
        if not state or state["phase"] != "approved" or not approved:
            detail = f"conversation phase is {state['phase'] if state else 'missing'}; exact operator approval not present"
            _add(checks, "approval", "pending", detail)
            pending.append("operator_approval_not_obtained")
        else:
            latest = approved[-1]
            _add(checks, "approval", "pass",
                 f"approved proposal {latest['proposal_id']} revision {latest['draft_revision']}")
        delivered = conn.execute(
            "SELECT COUNT(*) AS n FROM deliveries WHERE campaign_id=? AND lead_id=? AND state='delivered'",
            (campaign_id, lead_id),
        ).fetchone()["n"]
        if delivered:
            _add(checks, "delivery_state", "blocked", "a delivered receipt already exists for this lead; no duplicate send")
            blocks.append("already_delivered")
        else:
            _add(checks, "delivery_state", "pass", "no prior delivered receipt")
        _add(checks, "send_grant_note", "pass",
             "Vrooli Mail checks the current send grant at delivery; this store holds no send credential")

    if blocks:
        status = "blocked"
    elif pending:
        status = "not_ready"
    elif stage == "send" and approved:
        status = "ready_for_vrooli_mail_delivery"
    else:
        status = "ready_for_approval"
    return _result(campaign_id, lead_id, channel, jurisdiction, stage, checks, blocks, pending, status)


def _result(campaign_id, lead_id, channel, jurisdiction, stage, checks, blocks, pending, status) -> dict:
    return {
        "campaign": campaign_id,
        "lead_id": lead_id,
        "channel": channel,
        "jurisdiction": jurisdiction,
        "stage": stage,
        "status": status,
        "checks": checks,
        "blocks": blocks,
        "pending": pending,
        "external_effects": "disabled",
        "send_credential": "none",
    }


def register_summary(register: dict | None = None) -> dict:
    register = register or load_register()
    return {
        "schema": register.get("schema"),
        "updated": register.get("updated"),
        "review_status": register.get("review_status"),
        "jurisdictions": {k: v.get("status") for k, v in (register.get("jurisdictions") or {}).items()},
        "channels": {k: v.get("status") for k, v in (register.get("channels") or {}).items()},
        "rules": [{"id": r.get("id"), "name": r.get("name"), "status": r.get("status")}
                  for r in register.get("rules") or []],
        "allowed_origins": register.get("allowed_origins") or [],
        "platform_clause_count": len(register.get("platform_clauses") or []),
    }
