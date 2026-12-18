#!/usr/bin/env python3
"""Generate exact-revision outreach approval packets from the store.

Packets are prepared_not_submitted request templates plus a human-readable
packet. Nothing here submits to Vrooli Mail, requests review or sends.
"""
from __future__ import annotations

import json
import re
from pathlib import Path

import outreach_reply as reply
import outreach_rules as rules
import outreach_store as store

TOKEN_RE = re.compile(r"\{\{([a-z_]+)\}\}")


def sequence_row(conn, campaign_id: str, lead_id: str):
    state = store.get_state(conn, campaign_id, lead_id)
    seq_id = state["sequence_id"] if state else None
    if not seq_id:
        # Derive from campaign strategy mapping when state has no sequence.
        campaign = store.get_campaign(conn, campaign_id)
        lead = store.get_lead(conn, campaign_id, lead_id)
        if campaign and lead:
            campaigns = {campaign["id"]: {
                "sequence_ids": json.loads(campaign["sequence_ids_json"] or "[]"),
            }}
            seqs = {
                r["id"]: json.loads(r["raw_json"])
                for r in conn.execute("SELECT id, raw_json FROM sequences").fetchall()
            }
            seq_id = store._sequence_for_lead(campaign_id, {
                "strategy": lead["strategy"],
            }, campaigns[campaign_id], seqs)
    if not seq_id:
        return None
    return conn.execute("SELECT * FROM sequences WHERE id=?", (seq_id,)).fetchone()


def first_outbound_node(seq: dict) -> dict | None:
    nodes = seq.get("nodes") or []
    node = next((n for n in nodes if n.get("kind") == "outbound"), None)
    if node is None and nodes:
        node = nodes[0]
    return node


def _recipient(campaign_id: str, lead) -> dict:
    if campaign_id == "scryr-fence-south-jersey":
        return {
            "display": f"lead {lead['lead_id']} (public business identity retained in private store)",
            "template_to": "__RECIPIENT_EMAIL_FROM_PRIVATE_STORE__",
            "email_known": False,
        }
    contact = lead["public_contact"] or ""
    org = lead["organization"] or lead["display_label"] or f"lead {lead['lead_id']}"
    if contact and "@" in contact and " " not in contact:
        return {
            "display": f"{org} <{contact}>",
            "template_to": contact,
            "email_known": True,
        }
    return {
        "display": f"{org} ({contact or 'contact route requires verification'})",
        "template_to": "__RECIPIENT_ROUTE_FROM_PUBLIC_SOURCE__",
        "email_known": False,
    }


def generate_packet(
    conn,
    campaign_id: str,
    lead_id: str,
    *,
    out_root: Path | None = None,
    setup: dict | None = None,
    force: bool = False,
    dry_run: bool = False,
    actor: str = "agent",
    register: dict | None = None,
) -> dict:
    store.ensure_db(conn)
    campaign = store.get_campaign(conn, campaign_id)
    lead = store.get_lead(conn, campaign_id, lead_id)
    if not campaign or not lead:
        raise ValueError(f"unknown campaign/lead {campaign_id}/{lead_id}")
    state = store.get_state(conn, campaign_id, lead_id)
    if not state:
        raise store.StateTransitionError(f"no conversation state for {campaign_id}/{lead_id}")
    seq_row = sequence_row(conn, campaign_id, lead_id)
    if not seq_row:
        raise ValueError(f"no sequence mapped for {campaign_id}/{lead_id}")
    seq = json.loads(seq_row["raw_json"])
    node = first_outbound_node(seq)
    if not node:
        raise ValueError(f"sequence {seq_row['id']} has no outbound node")
    setup = setup if setup is not None else store.load_operator_setup()
    evaluation = rules.evaluate(conn, campaign_id, lead_id, channel="email", stage="prepare",
                                setup=setup, register=register)
    if evaluation["status"] == "blocked":
        raise store.StateTransitionError(
            "packet blocked by rules: " + ", ".join(evaluation["blocks"])
        )
    subject_raw = (node.get("subject_options") or [""])[0]
    body_raw = node.get("body") or ""
    subject, missing_subject = reply.render_tokens(
        subject_raw, campaign_id=campaign_id, lead=dict(lead), setup=setup
    )
    body, missing_body = reply.render_tokens(
        body_raw, campaign_id=campaign_id, lead=dict(lead), setup=setup
    )
    missing = list(dict.fromkeys(missing_subject + missing_body))
    required = sorted(set(TOKEN_RE.findall(subject_raw + " " + body_raw)))
    recipient = _recipient(campaign_id, lead)
    offer = json.loads(campaign["offer_json"] or "{}")
    proof_assets = json.loads(campaign["proof_assets_json"] or "[]")
    slug = f"{campaign_id}-{lead_id.lower()}"
    draft_id = f"outreach-{slug}-v1"
    proposal_id = f"outreach-{slug}-review-v1"
    folder = (out_root / campaign_id / lead_id) if out_root else (store.OUTREACH / "prepared" / campaign_id / lead_id)
    packet_path = folder / "packet.md"
    if packet_path.exists() and not force and not dry_run:
        raise FileExistsError(f"packet already exists: {packet_path} (pass force to overwrite)")

    draft = {
        "id": draft_id,
        "accountId": "__BOUND_ACCOUNT_ID__",
        "content": {
            "sender": "__APPROVED_SENDING_ADDRESS__",
            "to": [recipient["template_to"]],
            "subject": subject,
            "textBody": body + "\n\n__APPROVED_FOOTER_SENDER_IDENTITY_AND_OPT_OUT__",
        },
    }
    review = {
        "accountId": "__BOUND_ACCOUNT_ID__",
        "draftId": draft_id,
        "draftRevision": "__CURRENT_DRAFT_REVISION__",
        "proposalId": proposal_id,
        "question": "Should this exact outreach message be sent to this recipient?",
        "why": f"Prepared outreach for {campaign['title']} lead {lead_id}; complete branch script and evidence are linked.",
        "verificationStatus": "unverified",
        "verificationDetails": (
            "Recipient route is from public business information (SCRYR identity stays in the private store). "
            "Personalisation tokens and operator sender identity must be filled and checked before submission."
        ),
        "followUpOwner": "operator",
        "onReply": "Operator reads reply; use the matching branch node in the sequence; no automatic reply is sent.",
        "onSilence": "No automatic follow-up. Prepare a follow-up only when due and submit a separate exact-revision review.",
        "notifyAccountOwner": True,
        "deadlineUnix": "__FUTURE_DEADLINE_WITHIN_30_DAYS__",
        "reviewFiles": [{
            "name": "Outreach approval packet",
            "ref": "__DOCUMENT_MANAGER_ORIGINAL_REF__",
            "sha256": "__DOCUMENT_SHA256__",
        }],
    }

    proof_lines = []
    for asset in proof_assets:
        if isinstance(asset, str):
            proof_lines.append(f"- `{asset}`")
            continue
        name = asset.get("name") or asset.get("path") or "proof asset"
        path = asset.get("path") or ""
        status = asset.get("status") or "prepared_proof"
        proof_lines.append(f"- **{name}** ({status}): `{path}`")
    if not proof_lines:
        proof_lines.append("- No proof asset recorded for this campaign yet.")

    pending_lines = "\n".join(f"- `{p}`" for p in evaluation["pending"]) or "- none"
    packet_md = f"""# Approval packet — {campaign['title']} — {lead_id}

**Status:** prepared_not_submitted · no send credential · no external effect
**Campaign:** `{campaign_id}` · **Line:** {campaign['line']} · **Project:** {campaign['project']}
**Lead:** {recipient['display']}
**Strategy / sequence:** `{seq_row['id']}` — first outbound node `{node.get('id')}`; full branched sequence in `scenarios/content-desk/outreach/sequences/`.
**Lead status:** `{lead['status']}` · **score:** {lead['score']} · **tier:** {lead['tier']} · **origin:** `{lead['origin']}`
**Offer:** {offer.get('summary', '')}
**Approval gate:** {json.loads(campaign['approval_json'] or '{}').get('gate', 'Vrooli Mail exact draft revision + Notification Hub operator approval; separate send grant')}

## Exact first message (draft)

**To:** {recipient['display']}
**Subject:** {subject}

```text
{body}

__APPROVED_FOOTER_SENDER_IDENTITY_AND_OPT_OUT__
```

This is the first node of a complete branching script. Every reply class (positive, curious, send-info, price, not-now, no, wrong-person, referral, already-have, busy, no-mail, call, opt-out, who-are-you, how-got-email, after-call, proposal, stall, won, lost, reengage) is present in the sequence data with explicit exits and suppression. Reply routing stages draft responses only; nothing is sent automatically.

## Proof asset(s)

{chr(10).join(proof_lines)}

## Readiness checks

- **Rule register status:** `{evaluation['status']}` (register updated `{rules.load_register().get('updated')}`)
- **Pending prerequisites:**
{pending_lines}
- **Required tokens:** {', '.join(required) or 'none'}
- **Unresolved/operator-owned tokens:** {', '.join(missing) or 'none'}
- **Source + date:** {lead['source_family'] or 'public business route'}; {lead['source_date']}
- **Suppression:** checked against `outreach.db` / `suppressions.json`; re-check immediately before submission.
- **Channel/jurisdiction:** US English B2B email only in this slice; public posts are operator-executed only.
- **Claims:** no client results, revenue, lead counts or case studies are claimed unless a registered claim exists.
- **Vrooli Mail state:** request templates staged only. Create an unsent draft with `vrooli-mail drafts create`, read back the revision, submit `vrooli-mail review request` with a Document Manager packet, and let the operator approve/decline the exact revision in Notification Hub. No send is requested by this packet.

## Files

- `draft.request.template.json` — `CreateDraftRequest` shape with placeholders that must be filled from the operator setup card and verified recipient source.
- `review.request.template.json` — `RequestReviewRequest` shape; review file must be a Document Manager original readable by the caller.
- `scenarios/content-desk/outreach/campaigns/{campaign_id}.json` — campaign, lead ID, score, source log and proof refs.
- `scenarios/content-desk/outreach/rules/register.json` — dated rule register.
"""
    result = {
        "campaign": campaign_id,
        "lead_id": lead_id,
        "sequence_id": seq_row["id"],
        "first_node_id": node.get("id"),
        "proposal_id": proposal_id,
        "draft_id": draft_id,
        "subject": subject,
        "body": body,
        "recipient_display": recipient["display"],
        "recipient_template_to": recipient["template_to"],
        "proof_assets": proof_assets,
        "missing_tokens": missing,
        "required_tokens": required,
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
    if not existing:
        conn.execute(
            """INSERT INTO approvals(proposal_id, campaign_id, lead_id, draft_id, draft_revision,
                   state, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?)""",
            (proposal_id, campaign_id, lead_id, draft_id, None, "prepared_not_submitted", now, now),
        )
    elif existing["state"] in {"approved", "declined", "submitted_for_review"}:
        result["approval_state_preserved"] = existing["state"]
    if state["phase"] in {"prepared_not_approved"}:
        store.set_state(conn, campaign_id, lead_id, phase="packet_prepared")
        result["phase_after"] = "packet_prepared"
    else:
        result["phase_after"] = state["phase"]
    store.record_event(
        conn, "packet_prepared", actor, campaign_id=campaign_id, lead_id=lead_id,
        payload={"proposal_id": proposal_id, "draft_id": draft_id,
                 "rules_status": evaluation["status"], "missing_tokens": missing},
    )
    store.log_audit(conn, actor, "packet.prepared", "lead", f"{campaign_id}/{lead_id}",
                    {"proposal_id": proposal_id, "rules_status": evaluation["status"]})
    conn.commit()
    return result
