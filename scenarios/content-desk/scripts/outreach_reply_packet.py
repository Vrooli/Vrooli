#!/usr/bin/env python3
"""Generate exact-revision Vrooli Mail approval packets for staged reply drafts.

Closes the branch loop: a reply draft staged by outreach_reply.py can become
packet.md + draft.request.template.json + review.request.template.json under
outreach/responses/<campaign>/<lead>/<draft_id>/, carrying the same approval /
delivery receipt state machine. It never sends, never approves and refuses
packets for closed/suppressed/held branches.
"""
from __future__ import annotations

import json
from pathlib import Path

import outreach_packet as packet_mod
import outreach_reply as reply_mod
import outreach_rules as rules_mod
import outreach_store as store

BLOCKED_CLASSES = {"opt_out", "no_mail", "no", "lost"}


def generate_reply_packet(
    conn,
    campaign_id: str,
    lead_id: str,
    *,
    draft_id: int | None = None,
    setup: dict | None = None,
    force: bool = False,
    dry_run: bool = False,
    out_root: Path | None = None,
    register: dict | None = None,
    actor: str = "agent",
) -> dict:
    store.ensure_db(conn)
    campaign = store.get_campaign(conn, campaign_id)
    lead = store.get_lead(conn, campaign_id, lead_id)
    state = store.get_state(conn, campaign_id, lead_id)
    if not campaign or not lead:
        raise ValueError(f"unknown campaign/lead {campaign_id}/{lead_id}")
    if not state:
        raise store.StateTransitionError(f"no conversation state for {campaign_id}/{lead_id}")
    if state["phase"] in {"suppressed", "closed", "held"}:
        raise store.StateTransitionError(
            f"conversation phase is {state['phase']}; no reply packet can be prepared"
        )
    if state["phase"] not in {"replied", "reply_packet_prepared"}:
        raise store.StateTransitionError(
            f"conversation phase is {state['phase']}; route a reply first"
        )
    if draft_id is not None:
        draft_row = conn.execute(
            "SELECT * FROM response_drafts WHERE id=? AND campaign_id=? AND lead_id=?",
            (draft_id, campaign_id, lead_id),
        ).fetchone()
    else:
        draft_row = conn.execute(
            "SELECT * FROM response_drafts WHERE campaign_id=? AND lead_id=? ORDER BY id DESC LIMIT 1",
            (campaign_id, lead_id),
        ).fetchone()
    if not draft_row:
        raise ValueError(f"no staged reply draft found for {campaign_id}/{lead_id}")
    did = int(draft_row["id"])
    cls = draft_row["reply_class"]
    if cls in BLOCKED_CLASSES:
        raise store.StateTransitionError(
            f"reply class {cls} closes/suppresses the thread; no outbound packet is prepared"
        )
    setup = setup if setup is not None else store.load_operator_setup()
    evaluation = rules_mod.evaluate(
        conn, campaign_id, lead_id, channel="email", stage="prepare", setup=setup, register=register
    )
    if evaluation["status"] == "blocked":
        raise store.StateTransitionError("reply packet blocked by rules: " + ", ".join(evaluation["blocks"]))
    seq_row = packet_mod.sequence_row(conn, campaign_id, lead_id)
    if not seq_row:
        raise ValueError(f"no sequence mapped for {campaign_id}/{lead_id}")
    seq = json.loads(seq_row["raw_json"])
    first = packet_mod.first_outbound_node(seq)
    base_subject = (first.get("subject_options") or [""])[0] if first else campaign["title"]
    subject, missing_subject = reply_mod.render_tokens(
        base_subject, campaign_id=campaign_id, lead=dict(lead), setup=setup
    )
    subject = subject if subject.lower().startswith("re:") else "Re: " + subject
    body = draft_row["body"] + "\n\n__APPROVED_FOOTER_SENDER_IDENTITY_AND_OPT_OUT__"
    try:
        missing = list(json.loads(draft_row["missing_tokens_json"] or "[]"))
    except Exception:
        missing = []
    missing = list(dict.fromkeys(missing + missing_subject))
    recipient = packet_mod._recipient(campaign_id, lead)
    proof_assets = json.loads(campaign["proof_assets_json"] or "[]")
    draft_mail_id = f"outreach-reply-{campaign_id}-{lead_id.lower()}-d{did}-v1"
    proposal_id = f"outreach-reply-{campaign_id}-{lead_id.lower()}-d{did}-review-v1"
    folder = (out_root / campaign_id / lead_id / f"{did:04d}") if out_root else (
        store.OUTREACH / "responses" / campaign_id / lead_id / f"{did:04d}"
    )
    packet_path = folder / "packet.md"
    if packet_path.exists() and not force and not dry_run:
        raise FileExistsError(f"reply packet already exists: {packet_path} (pass force to overwrite)")
    draft = {
        "id": draft_mail_id,
        "accountId": "__BOUND_ACCOUNT_ID__",
        "content": {
            "sender": "__APPROVED_SENDING_ADDRESS__",
            "to": [recipient["template_to"]],
            "subject": subject,
            "textBody": body,
        },
    }
    review = {
        "accountId": "__BOUND_ACCOUNT_ID__",
        "draftId": draft_mail_id,
        "draftRevision": "__CURRENT_DRAFT_REVISION__",
        "proposalId": proposal_id,
        "question": "Should this exact reply message be sent to this recipient?",
        "why": f"Staged reply for {campaign['title']} lead {lead_id}: class {cls}, branch {draft_row['branch_node_id']} ({draft_row['branch_state']}).",
        "verificationStatus": "unverified",
        "verificationDetails": (
            "Reply draft was staged by the deterministic router; classification and branch are recorded in outreach.db. "
            "Personalisation tokens and operator sender identity must be resolved and checked before submission."
        ),
        "followUpOwner": "operator",
        "onReply": "Operator reads the reply; route using outreach.py reply route; no automatic reply is sent.",
        "onSilence": "No automatic follow-up. A new exact-revision review is required for any further message.",
        "notifyAccountOwner": True,
        "deadlineUnix": "__FUTURE_DEADLINE_WITHIN_30_DAYS__",
        "reviewFiles": [{
            "name": "Reply approval packet",
            "ref": "__DOCUMENT_MANAGER_ORIGINAL_REF__",
            "sha256": "__DOCUMENT_SHA256__",
        }],
    }
    proof_lines = []
    for asset in proof_assets:
        if isinstance(asset, str):
            proof_lines.append(f"- `{asset}`")
        else:
            proof_lines.append(
                f"- **{asset.get('name','proof')}** ({asset.get('status','')}): `{asset.get('path','')}`"
            )
    pending_lines = "\n".join(f"- `{p}`" for p in evaluation["pending"]) or "- none"
    rule_sources = []
    seen_sources = set()
    for check in evaluation["checks"]:
        for source in check.get("sources", []):
            if source.get("url") and source["url"] not in seen_sources:
                seen_sources.add(source["url"])
                label = source.get("label") or "Rule source"
                clause = f" — {source['clause']}" if source.get("clause") else ""
                checked = f" ({source['checked_on']})" if source.get("checked_on") else ""
                rule_sources.append(f"- [{label}]({source['url']}){checked}{clause}")
    rule_source_lines = "\n".join(rule_sources) or "- none recorded"
    packet_md = f"""# Reply approval packet — {campaign['title']} — {lead_id} — draft {did}

**Status:** prepared_not_submitted · no send credential · no external effect
**Campaign:** `{campaign_id}` · **Line:** {campaign['line']} · **Project:** {campaign['project']}
**Lead:** {recipient['display']}
**Reply class / branch:** `{cls}` · branch node `{draft_row['branch_node_id']}` · next state `{draft_row['branch_state']}`
**Sequence:** `{seq_row['id']}` — full branch script under `scenarios/content-desk/outreach/sequences/`
**Rule verdict:** `{evaluation['status']}` · pending: {', '.join(evaluation['pending']) or 'none'}

**Rule sources:**
{rule_source_lines}

## Exact reply message (draft)

**To:** {recipient['display']}
**Subject:** {subject}

```text
{body}
```

## Readiness checks

- **Pending prerequisites:**
{pending_lines}
- **Missing/operator-owned tokens:** {', '.join(missing) or 'none'}
- **Raw inbound reply:** not stored here; Vrooli Mail owns message content. Classification/branch state and a SHA-256 receipt are in `outreach.db`.
- **Suppression / opt-out:** checked against the store; re-check immediately before submission. Closed/suppressed classes (`no`, `lost`, `opt_out`, `no_mail`) never generate a send packet.
- **Proof assets:**
{chr(10).join(proof_lines) or '- none recorded'}
- **Approval:** create an unsent draft with `vrooli-mail drafts create`, read back revision, submit `vrooli-mail review request` with a Document Manager original, and let the operator approve/decline the exact revision in Notification Hub. No send is requested by this packet.

## Files

- `draft.request.template.json` — reply draft request template with placeholders.
- `review.request.template.json` — review request template; review file must be a Document Manager original.
- `scenarios/content-desk/outreach/responses/{campaign_id}/{lead_id}/{did:04d}-{cls}.md` — staged draft copy (if written by router).
"""
    result = {
        "campaign": campaign_id,
        "lead_id": lead_id,
        "response_draft_id": did,
        "reply_class": cls,
        "branch_node_id": draft_row["branch_node_id"],
        "proposal_id": proposal_id,
        "draft_id": draft_mail_id,
        "subject": subject,
        "body": draft_row["body"],
        "missing_tokens": missing,
        "rules_status": evaluation["status"],
        "pending": evaluation["pending"],
        "dry_run": dry_run,
        "external_effects": "disabled",
    }
    if dry_run:
        result["packet_md"] = packet_md
        result["draft_request"] = draft
        result["review_request"] = review
        return result

    folder.mkdir(parents=True, exist_ok=True)
    (folder / "draft.request.template.json").write_text(json.dumps(draft, indent=2, ensure_ascii=False) + "\n")
    (folder / "review.request.template.json").write_text(json.dumps(review, indent=2, ensure_ascii=False) + "\n")
    (folder / "packet.md").write_text(packet_md)
    result["packet_path"] = str(packet_path)
    now = store.utcnow()
    existing = conn.execute("SELECT * FROM approvals WHERE proposal_id=?", (proposal_id,)).fetchone()
    if existing and existing["state"] in {"submitted_for_review", "approved", "declined", "expired"}:
        raise store.StateTransitionError(
            f"approval {proposal_id} already in state {existing['state']}; cannot overwrite packet"
        )
    if not existing:
        conn.execute(
            """INSERT INTO approvals(proposal_id, campaign_id, lead_id, draft_id, draft_revision,
                   state, kind, response_draft_id, created_at, updated_at)
               VALUES (?,?,?,?,?,?,?,?,?,?)""",
            (proposal_id, campaign_id, lead_id, draft_mail_id, None,
             "prepared_not_submitted", "reply", did, now, now),
        )
    conn.execute("UPDATE response_drafts SET state='packet_prepared' WHERE id=?", (did,))
    store.set_state(conn, campaign_id, lead_id, phase="reply_packet_prepared")
    store.record_event(
        conn, "reply_packet_prepared", actor, campaign_id=campaign_id, lead_id=lead_id,
        payload={"response_draft_id": did, "proposal_id": proposal_id, "draft_id": draft_mail_id,
                 "reply_class": cls, "rules_status": evaluation["status"], "missing_tokens": missing},
    )
    store.log_audit(conn, actor, "reply_packet.prepared", "lead", f"{campaign_id}/{lead_id}",
                    {"response_draft_id": did, "proposal_id": proposal_id})
    conn.commit()
    result["phase_after"] = "reply_packet_prepared"
    result["approval_state"] = "prepared_not_submitted"
    return result
