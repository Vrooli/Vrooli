#!/usr/bin/env python3
"""Generate an operator decision-card preview for a prepared outreach packet.

The preview shows what the operator would need to judge an exact recipient,
message, rule verdict, evidence/proof and consequence of silence. It is a
static preparation artifact only: it cannot approve, edit in Vrooli Mail, send
or record a decision. Real approval remains in Notification Hub / Vrooli Mail.
"""
from __future__ import annotations

import html
import json
import re
from pathlib import Path

import outreach_packet as packet_mod
import outreach_rules as rules_mod
import outreach_store as store


def _esc(value) -> str:
    return html.escape("" if value is None else str(value))


def build_preview(
    conn,
    campaign_id: str,
    lead_id: str,
    *,
    setup: dict | None = None,
    register: dict | None = None,
) -> dict:
    store.ensure_db(conn)
    campaign = store.get_campaign(conn, campaign_id)
    lead = store.get_lead(conn, campaign_id, lead_id)
    if not campaign or not lead:
        raise ValueError(f"unknown campaign/lead {campaign_id}/{lead_id}")
    state = store.get_state(conn, campaign_id, lead_id)
    evaluation = rules_mod.evaluate(
        conn, campaign_id, lead_id, channel="email", stage="prepare", setup=setup, register=register
    )
    hold_card = evaluation["status"] == "blocked"
    if hold_card:
        # A blocked/legal-doubt case must still reach a human as a hold card, without
        # generating or exposing a contact route or message draft.
        packet = {
            "recipient_display": "Withheld while the route is blocked",
            "subject": "No message prepared",
            "body": "No message was prepared because a rule blocks this route.",
            "missing_tokens": [],
            "required_tokens": [],
        }
    else:
        packet = packet_mod.generate_packet(
            conn, campaign_id, lead_id, setup=setup, dry_run=True, register=register
        )
    qual = store.lead_qualification(conn, campaign_id, lead_id)
    approvals = conn.execute(
        "SELECT * FROM approvals WHERE campaign_id=? AND lead_id=? ORDER BY updated_at DESC",
        (campaign_id, lead_id),
    ).fetchall()
    approval_state = approvals[0]["state"] if approvals else "not_created"
    offer = json.loads(campaign["offer_json"] or "{}")
    audience = json.loads(campaign["audience_json"] or "{}")
    proof_assets = json.loads(campaign["proof_assets_json"] or "[]")
    evidence_refs = json.loads(campaign["evidence_refs_json"] or "[]")
    state_phase = state["phase"] if state else "missing"
    is_scryr = campaign_id == "scryr-fence-south-jersey"
    recipient_note = (
        "SCRYR prospect identity is retained in ~/private/scryr/prospects/; this preview and repo packet use lead ID only."
        if is_scryr else
        "Recipient route comes from the public business/channel page recorded in the campaign source log."
    )
    why_now = (
        f"{offer.get('summary', '')} Audience: {audience.get('who', '')}. "
        f"Lead fit: score={lead['score']}, tier={lead['tier']}, strategy={lead['strategy']}. "
        f"Recorded note: {(lead['notes'] or '')[:220]}"
    )
    return {
        "campaign": campaign_id,
        "lead_id": lead_id,
        "campaign_title": campaign["title"],
        "line": campaign["line"],
        "project": campaign["project"],
        "campaign_status": campaign["status"],
        "state_phase": state_phase,
        "approval_state": approval_state,
        "packet": packet,
        "rules": evaluation,
        "hold_card": hold_card,
        "qualification": qual,
        "proof_assets": proof_assets,
        "evidence_refs": evidence_refs,
        "recipient_note": recipient_note,
        "why_now": why_now,
        "offer": offer,
        "audience": audience,
    }


def render_preview_html(preview: dict) -> str:
    pkt = preview["packet"]
    rules = preview["rules"]
    qual = preview["qualification"]

    def sources_html(check: dict) -> str:
        parts = []
        for source in check.get("sources", []):
            url = source.get("url")
            if not url:
                continue
            label = _esc(source.get("label") or "Rule source")
            extra = (" · " + _esc(source["checked_on"]) if source.get("checked_on") else "")
            clause = (" — " + _esc(source["clause"]) if source.get("clause") else "")
            parts.append(f'<br><a rel="noreferrer" target="_blank" href="{_esc(url)}">{label}</a>{extra}{clause}')
        return "".join(parts)

    check_rows = "".join(
        f"<tr><td><span class='pill {c['status']}'>{_esc(c['status'])}</span></td>"
        f"<td><code>{_esc(c['id'])}</code></td><td>{_esc(c['detail'])}{sources_html(c)}</td></tr>"
        for c in rules["checks"]
    )
    proof_items = "".join(
        f"<li><strong>{_esc(a.get('name','proof'))}</strong> "
        f"({_esc(a.get('status',''))}): <code>{_esc(a.get('path',''))}</code></li>"
        for a in preview["proof_assets"]
    ) or "<li>No proof asset recorded.</li>"
    evidence_items = "".join(f"<li><code>{_esc(ref)}</code></li>" for ref in preview["evidence_refs"]) or "<li>None recorded.</li>"
    pending = ", ".join(rules["pending"]) or "none"
    blocks = ", ".join(rules["blocks"]) or "none"
    missing = ", ".join(pkt["missing_tokens"]) or "none"
    q = qual
    is_hold = preview.get("hold_card", False)
    choices_html = (
        "<aside><strong>Route blocked.</strong> This is a hold card for human review. It has no recipient address or message, cannot approve anything, and authorizes no contact or send.</aside>"
        if is_hold else """<h2>Operator choices (in real Vrooli Mail / Notification Hub)</h2>
  <div class="option"><strong>Approve exact revision</strong> — records approval bound to the current draft revision. An authorized caller may then deliver only with a current send grant; delivery is mirrored by receipt.</div>
  <div class="option"><strong>Edit and resubmit</strong> — changes create a new draft revision; previous approval never carries forward. A new review is required.</div>
  <div class="option"><strong>Decline</strong> — no send; close this packet for this strategy unless the operator reopens it with reasons.</div>
  <div class="option"><strong>Do nothing</strong> — nothing is sent; the request waits. Silence is not approval and triggers no automatic follow-up.</div>"""
    )
    what_approving = (
        "<p>No contact or message is prepared for approval while this route is blocked.</p>"
        if is_hold else """<ol>
    <li>The exact recipient route shown above (SCRYR identity verified from the private store, never printed here).</li>
    <li>The exact subject and message body plus the operator-approved sender identity, business name, postal address and working opt-out footer.</li>
    <li>The dated rule-register verdict, qualification evidence and linked proof asset(s).</li>
    <li>A one-to-one outreach message — not a publication, bulk campaign, call, SMS or postcard; no automatic follow-up is authorized.</li>
  </ol>"""
    )
    card_intro = (
        "A static hold card for a blocked route. It cannot approve, edit, send or record anything. No message or contact details are prepared."
        if is_hold else
        "A static preview of the exact-revision decision the operator would see. It cannot approve, edit, send or record anything. Real approval happens only in Vrooli Mail / Notification Hub; delivery additionally requires a current send grant and an authorized caller. This preview does not mean a draft was submitted."
    )
    content_heading = "Held route" if is_hold else "Exact recipient and message"
    footer_consequence = (
        "The route stays blocked; no contact, message approval or send occurs."
        if is_hold else
        "The packet remains prepared_not_submitted; no send, no follow-up, no record of approval."
    )
    return f"""<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Operator decision preview — {_esc(preview['campaign'])} / {_esc(preview['lead_id'])}</title>
<style>
  :root {{ --ink:#17231f; --muted:#5c6b64; --line:#dbe4df; --soft:#f4f8f6; --accent:#126b4b; --warn:#fff4dd; --bad:#8a2b2b; }}
  body {{ font:15px/1.55 system-ui, -apple-system, Segoe UI, sans-serif; color:var(--ink); max-width:900px; margin:32px auto; padding:0 20px; }}
  h1 {{ line-height:1.15; margin-bottom:.2em; font-size:1.55rem; }}
  h2 {{ font-size:1.05rem; margin-top:1.8em; border-bottom:1px solid var(--line); padding-bottom:.25em; }}
  .kicker {{ font:600 11px/1.4 system-ui; letter-spacing:.12em; text-transform:uppercase; color:var(--accent); }}
  .meta {{ color:var(--muted); font-size:13px; }}
  aside {{ padding:12px 15px; background:var(--warn); border-left:4px solid #a76800; margin:14px 0; }}
  .message {{ border:1px solid var(--line); border-radius:10px; padding:14px 16px; background:var(--soft); white-space:pre-wrap; font:14px/1.55 ui-monospace, monospace; }}
  table {{ border-collapse:collapse; width:100%; font-size:13px; margin:10px 0; }}
  th,td {{ text-align:left; vertical-align:top; padding:6px 8px; border-bottom:1px solid var(--line); }}
  th {{ background:var(--soft); font-size:11px; text-transform:uppercase; letter-spacing:.04em; color:var(--muted); }}
  .pill {{ font-size:11px; font-weight:700; border-radius:999px; padding:2px 7px; text-transform:uppercase; }}
  .pill.pass {{ background:#e3f5ec; color:#0f6b4b; }}
  .pill.pending {{ background:#fff1d6; color:#8a5a00; }}
  .pill.blocked {{ background:#fde8e8; color:var(--bad); }}
  ul,ol {{ margin:.4em 0 1em; }}
  li {{ margin:.35em 0; }}
  code {{ font-size:.88em; background:var(--soft); padding:1px 4px; border-radius:3px; }}
  .option {{ border:1px solid var(--line); border-radius:8px; padding:10px 12px; margin:8px 0; }}
  .footer {{ margin-top:24px; border-top:1px solid var(--line); padding-top:12px; color:var(--muted); font-size:12.5px; }}
</style>
<main>
  <p class="kicker">Operator decision preview · prepared artifact · not a live approval</p>
  <h1>{_esc(preview['campaign_title'])} — {_esc(preview['lead_id'])}</h1>
  <p class="meta">Campaign <code>{_esc(preview['campaign'])}</code> · Line {_esc(preview['line'])} · Project {_esc(preview['project'])} · Campaign status <code>{_esc(preview['campaign_status'])}</code> · Conversation phase <code>{_esc(preview['state_phase'])}</code> · Approval mirror <code>{_esc(preview['approval_state'])}</code></p>

  <aside><strong>What this page is.</strong> {_esc(card_intro)}</aside>

  <h2>{_esc(content_heading)}</h2>
  <p><strong>To:</strong> {_esc(pkt['recipient_display'])}<br>
  <span class="meta">{_esc(preview['recipient_note'])}</span></p>
  <p><strong>Subject:</strong> {_esc(pkt['subject'])}</p>
  <div class="message">{_esc(pkt['body'])}

__APPROVED_FOOTER_SENDER_IDENTITY_AND_OPT_OUT__</div>
  <p class="meta">Missing/operator-owned tokens: <strong>{_esc(missing)}</strong>. Required tokens: {_esc(', '.join(pkt['required_tokens']) or 'none')}. Resolve missing tokens from verified public business facts or the operator setup card before submission; a missing token blocks send.</p>

  <h2>Why this recipient / why now</h2>
  <p>{_esc(preview['why_now'])}</p>

  <h2>Qualification evidence</h2>
  <p><strong>Qualification status:</strong> <code>{_esc(q['status'])}</code> · required gates: {_esc(', '.join(q['required_gates']) or 'none')} · missing: {_esc(', '.join(q['missing']) or 'none')} · unknown: {_esc(', '.join(q['unknown']) or 'none')} · failed: {_esc(', '.join(q['failed']) or 'none')}</p>

  <h2>Rule verdict (prepare stage)</h2>
  <p><strong>Status:</strong> <code>{_esc(rules['status'])}</code> · blocks: {_esc(blocks)} · pending: {_esc(pending)}</p>
  <table><thead><tr><th>Check</th><th>ID</th><th>Detail</th></tr></thead><tbody>{check_rows}</tbody></table>

  <h2>Proof and evidence</h2>
  <p><strong>Proof assets:</strong></p><ul>{proof_items}</ul>
  <p><strong>Campaign evidence refs:</strong></p><ul>{evidence_items}</ul>
  <p><strong>Complete branch script:</strong> <code>scenarios/content-desk/outreach/sequences/</code> — every reply class, exits and suppression are defined; reply routing stages drafts only.</p>

  {choices_html}

  <h2>{'Next action' if is_hold else 'What the operator is approving (when they approve)'}</h2>
  {what_approving}

  <div class="footer">
    <p><strong>Hard boundary.</strong> Agents never approve and never hold a send credential. Approval is bound to the exact draft revision in Vrooli Mail; a revision mismatch is refused by the receipt state machine. No recipient was contacted in creating this preview.</p>
    <p><strong>Consequence of silence:</strong> {_esc(footer_consequence)} <strong>Consequence of decline:</strong> no send and no further contact on this strategy unless operator-reopened.</p>
  </div>
</main>
</html>
"""


def write_preview(conn, campaign_id: str, lead_id: str, out_path: Path, *, setup=None) -> Path:
    preview = build_preview(conn, campaign_id, lead_id, setup=setup)
    html_text = render_preview_html(preview)
    out_path.parent.mkdir(parents=True, exist_ok=True)
    out_path.write_text(html_text)
    return out_path
