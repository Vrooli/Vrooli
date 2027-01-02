#!/usr/bin/env python3
"""Render a self-contained operator dashboard from the outreach store.

Read-only report: no sends, no approvals, no external scripts/CDNs, no raw reply
bodies or SCRYR private identities. Built for operator review and weekly
reporting; the live approval remains Vrooli Mail / Notification Hub.
"""
from __future__ import annotations

import html
import json
import os
from pathlib import Path

import outreach_planning as planning_mod
import outreach_rules as rules_mod
import outreach_store as store


def _esc(value) -> str:
    return html.escape("" if value is None else str(value))


def _rel(path: str | Path, base: Path) -> str:
    try:
        return os.path.relpath(str(path), str(base))
    except Exception:
        return str(path)


def build_dashboard(conn, out_dir: Path) -> dict:
    store.ensure_db(conn)
    out_dir = Path(out_dir)
    out_dir.mkdir(parents=True, exist_ok=True)
    generated_at = store.utcnow()
    status = store.db_status(conn)
    qualification = store.qualification_summary(conn)
    experiments = store.experiment_summary(conn)
    metrics = store.metrics(conn)
    register = rules_mod.load_register()
    source_reg = json.loads((store.OUTREACH / "sources" / "registry.json").read_text())
    try:
        plan_model = planning_mod.compute_model(conn)
        plan_schedule = planning_mod.load_schedule()
        plan_posts = planning_mod.load_posts()
    except Exception:
        plan_model, plan_schedule, plan_posts = {}, {}, {}

    campaigns = []
    next_actions = []
    setup_status = store.operator_setup_status(store.load_operator_setup())
    if not setup_status["ready"]:
        next_actions.append(
            "Operator setup incomplete: copy scenario operator-setup.example.json to ~/private/marketing/operator-setup.json (0600), fill sender identity/postal/footer/account, confirm, then re-run setup status."
        )
    next_actions.append(
        "Vrooli Mail is the approval/send boundary: no account/draft grant is assumed here; a draft/review request can only be submitted by an authorized caller after operator setup."
    )
    for row in conn.execute("SELECT * FROM campaigns ORDER BY id").fetchall():
        cid = row["id"]
        leads = conn.execute("SELECT COUNT(*) FROM leads WHERE campaign_id=?", (cid,)).fetchone()[0]
        seqs = json.loads(row["sequence_ids_json"] or "[]")
        proofs = json.loads(row["proof_assets_json"] or "[]")
        q = qualification["campaigns"].get(cid, {})
        counts = q.get("counts", {})
        held_ids = [l["lead_id"] for l in q.get("leads", []) if not l["qualified"]]
        campaigns.append({
            "id": cid, "line": row["line"], "project": row["project"], "title": row["title"],
            "status": row["status"], "leads": leads, "qualified": counts.get("qualified", 0),
            "held": counts.get("held", 0), "failed": counts.get("failed", 0),
            "required_gates": q.get("required_gates", []), "held_lead_ids": held_ids,
            "sequences": seqs, "proof_assets": proofs,
        })
        if row["status"] in {"prepared_held", "prepared_awaiting_offer_release"}:
            next_actions.append(f"{cid}: campaign is {row['status']}; release/offer gate must open before send.")
        if counts.get("qualified", 0) == 0:
            next_actions.append(f"{cid}: 0 qualified leads; resolve missing/unknown gates before send.")
        elif counts.get("held", 0):
            next_actions.append(f"{cid}: {counts.get('held', 0)} held lead(s) need route/gate verification: {', '.join(held_ids)}.")
    if setup_status["ready"]:
        next_actions.append(
            "Operator setup present; run rules check for a chosen qualified lead, then if draft authority is granted create an unsent Vrooli Mail draft, read back revision, request exact review."
        )

    packets = []
    for path in sorted((store.OUTREACH / "prepared").glob("*/*/packet.md")):
        cid, lid = path.parts[-3], path.parts[-2]
        approvals = conn.execute(
            "SELECT * FROM approvals WHERE campaign_id=? AND lead_id=? AND kind='first_touch' ORDER BY updated_at DESC",
            (cid, lid),
        ).fetchall()
        appr = approvals[0] if approvals else None
        packets.append({
            "campaign": cid, "lead_id": lid, "path": str(path),
            "approval_state": appr["state"] if appr else "not_recorded",
            "proposal_id": appr["proposal_id"] if appr else None,
            "updated_at": appr["updated_at"] if appr else None,
        })
    reply_packets = []
    for path in sorted((store.OUTREACH / "responses").glob("*/*/*/packet.md")):
        cid, lid, did = path.parts[-4], path.parts[-3], path.parts[-2]
        appr = conn.execute(
            "SELECT * FROM approvals WHERE campaign_id=? AND lead_id=? AND proposal_id=?",
            (cid, lid, f"outreach-reply-{cid}-{lid.lower()}-d{int(did)}-review-v1"),
        ).fetchone()
        reply_packets.append({
            "campaign": cid, "lead_id": lid, "draft_id": did, "path": str(path),
            "approval_state": appr["state"] if appr else "not_recorded",
        })
    drafts = []
    for r in conn.execute("SELECT * FROM response_drafts ORDER BY id DESC LIMIT 50").fetchall():
        drafts.append({
            "id": r["id"], "campaign": r["campaign_id"], "lead_id": r["lead_id"],
            "reply_class": r["reply_class"], "branch_node_id": r["branch_node_id"],
            "branch_state": r["branch_state"], "state": r["state"], "created_at": r["created_at"],
        })
    exp_rows = []
    for exp in experiments:
        rep = store.experiment_report(conn, exp["id"])
        exp_rows.append({**exp, "report": rep})
    phase_rows = [dict(r) for r in conn.execute("SELECT phase, COUNT(*) AS n FROM conversation_state GROUP BY phase ORDER BY phase").fetchall()]
    approval_rows = [dict(r) for r in conn.execute(
        "SELECT campaign_id, lead_id, kind, state, draft_revision, updated_at FROM approvals ORDER BY updated_at DESC LIMIT 100"
    ).fetchall()]
    delivery_rows = [dict(r) for r in conn.execute(
        "SELECT campaign_id, lead_id, proposal_id, command_id, state, updated_at FROM deliveries ORDER BY updated_at DESC LIMIT 100"
    ).fetchall()]

    dashboard = {
        "schema": "vrooli.outreach.dashboard-data/v1",
        "generated_at": generated_at,
        "external_effects": "disabled",
        "send_credential": "none",
        "status": status,
        "campaigns": campaigns,
        "next_actions": next_actions,
        "packets": packets,
        "reply_packets": reply_packets,
        "response_drafts": drafts,
        "experiments": exp_rows,
        "metrics": metrics,
        "phases": phase_rows,
        "approvals": approval_rows,
        "deliveries": delivery_rows,
        "rules_register": {"updated": register.get("updated"), "review_status": register.get("review_status"),
                           "jurisdictions": {k: v.get("status") for k, v in (register.get("jurisdictions") or {}).items()},
                           "channels": {k: v.get("status") for k, v in (register.get("channels") or {}).items()}},
        "sources_register": {"updated": source_reg.get("updated"),
                             "families": {k: v.get("status") for k, v in (source_reg.get("families") or {}).items()}},
        "planning": {
            "summary": plan_model.get("summary"),
            "opportunities": [
                {"id": r["id"], "line": r["portfolio_line"], "status": r["status"],
                 "evidence_grade": r["evidence_grade"], "price_usd": r["price_usd"],
                 "modeled_30d_net_usd": {k: r["model"]["scenarios"][k]["net_usd"] for k in ("low", "base", "high")}}
                for r in plan_model.get("opportunities") or []
            ],
            "schedule_items": [
                {"id": i.get("id"), "date": i.get("date"), "line": i.get("line"),
                 "title": i.get("title"), "status": i.get("status"), "approval_gate": i.get("approval_gate")}
                for i in plan_schedule.get("items") or []
            ],
            "proposed_posts": [
                {"id": p.get("id"), "title": p.get("title"), "line": p.get("line"),
                 "status": p.get("status"), "path": p.get("path")}
                for p in plan_posts.get("posts") or []
            ],
        },
        "proof_assets": [
            {"campaign": c["id"], "name": a.get("name"), "path": a.get("path"), "status": a.get("status")}
            for c in campaigns for a in c["proof_assets"]
        ],
    }

    def stat_card(value, label, tone="") -> str:
        return f"<div class='stat {tone}'><b>{_esc(value)}</b><span>{_esc(label)}</span></div>"

    total_leads = sum(c["leads"] for c in campaigns)
    total_qualified = sum(c["qualified"] for c in campaigns)
    campaign_rows = "".join(
        "<tr>"
        f"<td><strong>{_esc(c['title'])}</strong><br><code>{_esc(c['id'])}</code></td>"
        f"<td>{_esc(c['line'])} / {_esc(c['project'])}</td>"
        f"<td><code>{_esc(c['status'])}</code></td>"
        f"<td>{c['leads']}</td>"
        f"<td>{c['qualified']} / {c['leads']}" + (f"<br><span class='meta'>held: {_esc(', '.join(c['held_lead_ids']))}</span>" if c['held_lead_ids'] else "") + "</td>"
        f"<td>{len(c['sequences'])}</td><td>{len(c['proof_assets'])}</td>"
        "</tr>"
        for c in campaigns
    )
    next_items = "".join(f"<li>{_esc(a)}</li>" for a in next_actions)
    packet_rows = "".join(
        f"<tr><td>{_esc(p['campaign'])}</td><td>{_esc(p['lead_id'])}</td>"
        f"<td>{_esc(p['approval_state'])}</td>"
        f"<td><a href='{_esc(_rel(p['path'], out_dir))}'>packet.md</a></td></tr>"
        for p in packets
    )
    reply_packet_rows = "".join(
        f"<tr><td>{_esc(p['campaign'])}</td><td>{_esc(p['lead_id'])}</td><td>{_esc(p['draft_id'])}</td>"
        f"<td>{_esc(p['approval_state'])}</td><td><a href='{_esc(_rel(p['path'], out_dir))}'>packet.md</a></td></tr>"
        for p in reply_packets
    )
    draft_rows = "".join(
        f"<tr><td>{d['id']}</td><td>{_esc(d['campaign'])}</td><td>{_esc(d['lead_id'])}</td>"
        f"<td>{_esc(d['reply_class'])}</td><td>{_esc(d['branch_node_id'])}</td><td>{_esc(d['branch_state'])}</td>"
        f"<td>{_esc(d['state'])}</td></tr>"
        for d in drafts
    ) or "<tr><td colspan='7'>No staged reply drafts.</td></tr>"
    exp_rows_html = []
    for exp in exp_rows:
        arm_bits = []
        for arm in exp["report"]["arms"]:
            arm_bits.append(
                f"{_esc(arm['arm'])}: assigned={arm['assigned_leads']}, sends={arm['sends']}, replies={arm['replies']}, optouts={arm['optouts']}, stop={_esc(arm['stop_rule'])}"
            )
        exp_rows_html.append(
            f"<tr><td><code>{_esc(exp['id'])}</code></td><td>{_esc(exp['campaign'])}</td>"
            f"<td>{_esc(exp['mode'])}</td><td>{_esc(exp['status'])}</td><td>{exp['assignments']}</td>"
            f"<td>{'<br>'.join(arm_bits)}</td></tr>"
        )
    exp_table = "".join(exp_rows_html) or "<tr><td colspan='6'>No experiments recorded.</td></tr>"
    metric_rows = "".join(
        f"<tr><td>{_esc(r['campaign'])}</td><td>{_esc(r['strategy'])}</td><td>{r['sends']}</td>"
        f"<td>{r['replies']}</td><td>{r['engaged_replies']}</td><td>{r['optouts']}</td>"
        f"<td>{r['meetings']}</td><td>{r['proposals']}</td><td>{r['wins']}</td>"
        f"<td><code>{_esc(r['stop_rule'])}</code></td></tr>"
        for r in metrics["strategies"]
    )
    proof_rows = "".join(
        f"<tr><td>{_esc(a['campaign'])}</td><td>{_esc(a['name'])}</td><td>{_esc(a['status'])}</td>"
        f"<td><a href='{_esc(_rel(a['path'], out_dir))}'>{_esc(Path(a['path']).name)}</a></td></tr>"
        for a in dashboard["proof_assets"]
    )
    plan_opp_rows = "".join(
        f"<tr><td><code>{_esc(r['id'])}</code></td><td>{_esc(r['line'])}</td><td>{_esc(r['status'])}</td>"
        f"<td>{_esc(r['evidence_grade'])}</td>"
        f"<td>{_esc(r['modeled_30d_net_usd']['low'])} / {_esc(r['modeled_30d_net_usd']['base'])} / {_esc(r['modeled_30d_net_usd']['high'])}</td></tr>"
        for r in dashboard["planning"]["opportunities"]
    ) or "<tr><td colspan='5'>No model available.</td></tr>"
    plan_schedule_rows = "".join(
        f"<tr><td>{_esc(i['date'])}</td><td>{_esc(i['line'])}</td><td>{_esc(i['title'])}</td>"
        f"<td>{_esc(i['status'])}</td><td>{_esc(i['approval_gate'])}</td></tr>"
        for i in dashboard["planning"]["schedule_items"][:20]
    ) or "<tr><td colspan='5'>No schedule available.</td></tr>"
    plan_posts_rows = "".join(
        f"<tr><td><code>{_esc(p['id'])}</code></td><td>{_esc(p['line'])}</td><td>{_esc(p['title'])}</td><td>{_esc(p['status'])}</td></tr>"
        for p in dashboard["planning"]["proposed_posts"]
    ) or "<tr><td colspan='4'>No proposed posts.</td></tr>"
    phase_bits = ", ".join(f"{k}: {v}" for k, v in sorted({r['phase']: r['n'] for r in phase_rows}.items()))
    approval_bits = dict(status.get("approvals") or {})
    delivery_bits = dict(status.get("deliveries") or {})

    page = f"""<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Outreach operating dashboard — prepared, not sent</title>
<style>
  :root {{ --ink:#17231f; --muted:#5c6b64; --line:#dbe4df; --soft:#f4f8f6; --accent:#126b4b; --warn:#fff4dd; --bad:#8a2b2b; }}
  body {{ font:15px/1.5 system-ui, -apple-system, Segoe UI, sans-serif; color:var(--ink); max-width:1100px; margin:30px auto; padding:0 20px; }}
  h1 {{ line-height:1.15; margin-bottom:.15em; font-size:1.6rem; }}
  h2 {{ font-size:1.05rem; margin-top:1.9em; border-bottom:1px solid var(--line); padding-bottom:.25em; }}
  .kicker {{ font:600 11px/1.4 system-ui; letter-spacing:.12em; text-transform:uppercase; color:var(--accent); }}
  .meta {{ color:var(--muted); font-size:12.5px; }}
  aside {{ padding:12px 15px; background:var(--warn); border-left:4px solid #a76800; margin:14px 0; }}
  .stats {{ display:grid; grid-template-columns:repeat(auto-fit,minmax(130px,1fr)); gap:9px; margin:14px 0; }}
  .stat {{ border:1px solid var(--line); border-radius:9px; padding:9px 11px; background:var(--soft); }}
  .stat b {{ display:block; font-size:1.35rem; line-height:1.15; }}
  .stat span {{ font-size:11.5px; color:var(--muted); }}
  .stat.warn {{ border-left:3px solid #a76800; }} .stat.bad {{ border-left:3px solid var(--bad); }} .stat.good {{ border-left:3px solid var(--accent); }}
  table {{ border-collapse:collapse; width:100%; font-size:13px; margin:10px 0; }}
  th,td {{ text-align:left; vertical-align:top; padding:6px 8px; border-bottom:1px solid var(--line); }}
  th {{ background:var(--soft); font-size:11px; text-transform:uppercase; letter-spacing:.04em; color:var(--muted); }}
  a {{ color:var(--accent); }} code {{ font-size:.88em; background:var(--soft); padding:1px 4px; border-radius:3px; }}
  .scroll {{ overflow-x:auto; }}
  ul {{ margin:.4em 0 0; }}
  footer {{ margin-top:2.5em; border-top:1px solid var(--line); padding-top:1em; color:var(--muted); font-size:12.5px; }}
</style>
<main>
  <p class="kicker">Content Desk · Outreach operating dashboard</p>
  <h1>Outreach dashboard — prepared, not sent</h1>
  <p class="meta">Generated {_esc(generated_at)} · reads `scenarios/content-desk/outreach/outreach.db` and registry JSONs · read-only report</p>
  <aside><strong>Boundary.</strong> No message is sent or approved by this page. Operator exact-revision approval happens in Vrooli Mail / Notification Hub; delivery needs a current send grant. Qualification is evidence readiness only; held/unknown gates and campaign release holds remain binding.</aside>
  <div class="stats">
    {stat_card(len(campaigns), "campaigns")}
    {stat_card(total_leads, "real leads")}
    {stat_card(total_qualified, "qualified", "good" if total_qualified else "warn")}
    {stat_card(len(packets), "prepared packets", "warn")}
    {stat_card(len(reply_packets), "reply packets")}
    {stat_card(status.get("response_drafts", 0), "staged reply drafts")}
    {stat_card(len(experiments), "experiments")}
    {stat_card(0, "sends", "good")}
    {stat_card(approval_bits.get("approved", 0), "approved", "good")}
    {stat_card(delivery_bits.get("delivered", 0), "delivered", "good")}
    {stat_card(status.get("suppressions", 0), "suppressions")}
  </div>
  <p class="meta"><strong>Conversation phases:</strong> {_esc(phase_bits)} · <strong>Approvals mirror:</strong> {_esc(approval_bits)} · <strong>Deliveries:</strong> {_esc(delivery_bits)} · <strong>Events:</strong> {status.get('events', 0)}</p>

  <h2>Needs attention / next actions</h2>
  <ul>{next_items}</ul>

  <h2>Campaigns and qualification</h2>
  <div class="scroll"><table><thead><tr><th>Campaign</th><th>Line / project</th><th>Status</th><th>Leads</th><th>Qualified</th><th>Sequences</th><th>Proofs</th></tr></thead>
  <tbody>{campaign_rows}</tbody></table></div>

  <h2>Prepared first-touch packets (prepared_not_submitted)</h2>
  <div class="scroll"><table><thead><tr><th>Campaign</th><th>Lead</th><th>Approval mirror</th><th>Packet</th></tr></thead>
  <tbody>{packet_rows}</tbody></table></div>

  <h2>Reply drafts and reply packets</h2>
  <div class="scroll"><table><thead><tr><th>Id</th><th>Campaign</th><th>Lead</th><th>Reply class</th><th>Branch node</th><th>Branch state</th><th>State</th></tr></thead>
  <tbody>{draft_rows}</tbody></table></div>
  <div class="scroll"><table><thead><tr><th>Campaign</th><th>Lead</th><th>Draft id</th><th>Approval mirror</th><th>Packet</th></tr></thead>
  <tbody>{reply_packet_rows or "<tr><td colspan='5'>No reply packets prepared.</td></tr>"}</tbody></table></div>

  <h2>Experiments and cohorts</h2>
  <div class="scroll"><table><thead><tr><th>Experiment</th><th>Campaign</th><th>Mode</th><th>Status</th><th>Assignments</th><th>Arm metrics (no sends = unavailable)</th></tr></thead>
  <tbody>{exp_table}</tbody></table></div>

  <h2>Metrics and stop rule by campaign + strategy</h2>
  <div class="scroll"><table><thead><tr><th>Campaign</th><th>Strategy</th><th>Sends</th><th>Replies</th><th>Engaged</th><th>Optouts</th><th>Meetings</th><th>Proposals</th><th>Wins</th><th>Stop rule</th></tr></thead>
  <tbody>{metric_rows}</tbody></table></div>

  <h2>Opportunity model and marketing schedule (conditional; not a forecast)</h2>
  <p class="meta">Assumptions stay labelled; all 11 opportunities are assumed/inferred today. Day-7 cash stays $0 until exact approval, released offer and observed closes exist. See <a href='{_esc(_rel(store.OUTREACH / "proof" / "money-sprint-plan" / "index.html", out_dir))}'>money-sprint-plan</a>.</p>
  <div class="scroll"><table><thead><tr><th>Opportunity</th><th>Line</th><th>Status</th><th>Evidence</th><th>30d net low/base/high (USD)</th></tr></thead>
  <tbody>{plan_opp_rows}</tbody></table></div>
  <div class="scroll"><table><thead><tr><th>Date</th><th>Line</th><th>Schedule item</th><th>Status</th><th>Approval gate</th></tr></thead>
  <tbody>{plan_schedule_rows}</tbody></table></div>
  <div class="scroll"><table><thead><tr><th>Post</th><th>Line</th><th>Title</th><th>Status</th></tr></thead>
  <tbody>{plan_posts_rows}</tbody></table></div>

  <h2>Proof assets</h2>
  <div class="scroll"><table><thead><tr><th>Campaign</th><th>Asset</th><th>Status</th><th>File</th></tr></thead>
  <tbody>{proof_rows}</tbody></table></div>

  <h2>Rule and source registers</h2>
  <p class="meta"><strong>Rule register updated {_esc(dashboard['rules_register']['updated'])} ({_esc(dashboard['rules_register']['review_status'])}):</strong> jurisdictions {_esc(dashboard['rules_register']['jurisdictions'])} · channels {_esc(dashboard['rules_register']['channels'])}</p>
  <p class="meta"><strong>Source register updated {_esc(dashboard['sources_register']['updated'])}:</strong> {_esc(dashboard['sources_register']['families'])}</p>

  <h2>Recent approval/delivery mirror rows</h2>
  <p class="meta">Approval mirror rows: {len(approval_rows)} · delivery mirror rows: {len(delivery_rows)} · See `outreach.py events list` for event receipts.</p>

  <footer>Read-only prepared report. No external scripts, fonts, analytics or network requests are embedded. Raw inbound reply bodies and SCRYR identities are not stored in this dashboard. Qualification is not approval; Vrooli Mail / Notification Hub owns exact-revision approval and the send grant.</footer>
</main>
</html>
"""
    (out_dir / "index.html").write_text(page)
    (out_dir / "dashboard.json").write_text(json.dumps(dashboard, indent=2, ensure_ascii=False) + "\n")
    return {"out_dir": str(out_dir), "generated_at": generated_at, "leads": total_leads,
            "qualified": total_qualified, "packets": len(packets), "reply_packets": len(reply_packets),
            "experiments": len(experiments), "sends": 0}
