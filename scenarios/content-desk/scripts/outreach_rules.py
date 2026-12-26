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


def load_register(path: Path | None = None) -> dict:
    path = path or store.RULES_PATH
    if not path.exists():
        raise FileNotFoundError(f"rule register not found: {path}")
    return json.loads(path.read_text())


def _add(checks: list[dict], check_id: str, status: str, detail: str) -> None:
    checks.append({"id": check_id, "status": status, "detail": detail})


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
    register = register or load_register()
    today_date = today_date or store.today()
    setup = setup if setup is not None else store.load_operator_setup()
    checks: list[dict] = []
    blocks: list[str] = []
    pending: list[str] = []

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

    # 1. Jurisdiction and channel fail closed.
    j = (register.get("jurisdictions") or {}).get(jurisdiction)
    if not j:
        j = (register.get("jurisdictions") or {}).get("default") or {"status": "blocked", "conditions": ["unregistered"]}
    if j.get("status") == "blocked":
        _add(checks, "jurisdiction", "blocked",
             f"{jurisdiction} is blocked: {'; '.join(j.get('conditions', [])) or j.get('reason', 'not allowed')}")
        blocks.append("jurisdiction_blocked")
    else:
        _add(checks, "jurisdiction", "pass", f"{jurisdiction}: {j.get('status')}")

    ch = (register.get("channels") or {}).get(channel)
    if not ch:
        _add(checks, "channel", "blocked", f"channel {channel} is not in the register")
        blocks.append("channel_unregistered")
    elif ch.get("status") == "blocked":
        _add(checks, "channel", "blocked", f"{channel} is blocked: {ch.get('reason', 'not allowed')}")
        blocks.append("channel_blocked")
    else:
        _add(checks, "channel", "pass", f"{channel}: {ch.get('status')}")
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
    }
