#!/usr/bin/env python3
"""Render a compact marketing board snapshot from the Content Desk and Channel Manager CLIs.

This is a report, not an instrument. It reads the supported CLIs, writes one self-contained
HTML page, and states anything it cannot read. Run it from the repository root:

    python3 scripts/marketing-brief.py [--out output/marketing-current-brief.html]

The canonical plan is docs/marketing/strategy/PORTFOLIO-MARKETING.md.
"""
from __future__ import annotations

import argparse
import datetime as dt
import html
import json
import subprocess
import sys
from pathlib import Path

TEST_MARKERS = ("prose studio eval", "custody fixture", "test", "fixture", "eval")


def read_json(cmd: list[str]) -> dict:
    try:
        out = subprocess.run(cmd, capture_output=True, text=True, timeout=60, check=False)
        if not out.stdout.strip():
            return {}
        return json.loads(out.stdout)
    except Exception:
        return {}


def read_outreach() -> dict:
    """Read durable Content Desk outreach packs and store; never conflate prepared with approved/sent."""
    import sqlite3

    base = Path(__file__).resolve().parent.parent / "scenarios" / "content-desk" / "outreach"
    campaigns = []
    proof_assets = 0
    required_gates = {}
    for path in sorted((base / "campaigns").glob("*.json")):
        try:
            data = json.loads(path.read_text())
        except Exception:
            continue
        proof_assets += len(data.get("proof_assets") or [])
        required_gates[data.get("id") or path.stem] = list((data.get("qualification") or {}).get("required_gates") or [])
        campaigns.append({
            "id": data.get("id") or path.stem,
            "line": data.get("line"),
            "project": data.get("project"),
            "status": data.get("status"),
            "leads": len(data.get("leads", [])),
            "sequences": len(data.get("sequence_ids", [])),
            "approved": (data.get("approval") or {}).get("approved_count", 0),
            "submitted": (data.get("approval") or {}).get("submitted_to_mail_count", 0),
            "source_log": len(data.get("source_log", [])),
        })
    packets = len(list((base / "prepared").glob("*/*/packet.md"))) if (base / "prepared").exists() else 0
    suppressions = 0
    try:
        suppressions = len(json.loads((base / "suppressions.json").read_text()).get("entries", []))
    except Exception:
        pass
    rules_updated = None
    try:
        rules_updated = json.loads((base / "rules" / "register.json").read_text()).get("updated")
    except Exception:
        pass
    store_info = {"initialized": False, "events": 0, "response_drafts": 0,
                  "approvals": {}, "deliveries": {}, "conversation_phases": {}}
    db_path = base / "outreach.db"
    if db_path.exists():
        try:
            conn = sqlite3.connect(f"file:{db_path}?mode=ro", uri=True)
            conn.row_factory = sqlite3.Row
            def count(table):
                return int(conn.execute(f"SELECT COUNT(*) FROM {table}").fetchone()[0])
            base_counts = {
                "campaigns": count("campaigns"), "leads": count("leads"),
                "sequences": count("sequences"),
            }
            store_info = {
                "initialized": True,
                **base_counts,
                "suppressions": count("suppressions"),
                "events": count("events"),
                "response_drafts": count("response_drafts"),
                "experiments": count("experiments"),
                "experiment_assignments": count("experiment_assignments"),
                "approvals": {r["state"]: r["n"] for r in conn.execute("SELECT state, COUNT(*) AS n FROM approvals GROUP BY state")},
                "deliveries": {r["state"]: r["n"] for r in conn.execute("SELECT state, COUNT(*) AS n FROM deliveries GROUP BY state")},
                "conversation_phases": {r["phase"]: r["n"] for r in conn.execute("SELECT phase, COUNT(*) AS n FROM conversation_state GROUP BY phase")},
            }
            qualification = {}
            evidence = {}
            for row in conn.execute("SELECT campaign_id, lead_id, gate, status FROM lead_gate_evidence"):
                evidence.setdefault((row["campaign_id"], row["lead_id"]), {})[row["gate"]] = row["status"]
            for cid in required_gates:
                required = required_gates[cid]
                leads = [r["lead_id"] for r in conn.execute("SELECT lead_id FROM leads WHERE campaign_id=?", (cid,))]
                qualified = 0
                if required:
                    for lid in leads:
                        ev = evidence.get((cid, lid), {})
                        if all(ev.get(g) == "pass" for g in required):
                            qualified += 1
                qualification[cid] = {"qualified": qualified, "total": len(leads)}
            store_info["qualification"] = qualification
            conn.close()
        except Exception:
            pass
    discovery_receipts = len([p for p in (base / "discovery").glob("*.json") if p.name != "queries.json"]) if (base / "discovery").exists() else 0
    review_mining_reports = len(list((base / "review-mining").glob("*/report.json"))) if (base / "review-mining").exists() else 0
    directory_assets = len(list((base / "proof").glob("*/directory.json"))) if (base / "proof").exists() else 0
    reply_packets = len(list((base / "responses").glob("*/*/*/packet.md"))) if (base / "responses").exists() else 0
    operator_decisions = []
    decisions_dir = base / "operator-decisions"
    if decisions_dir.exists():
        for result_path in sorted(decisions_dir.glob("*/ask-result.json")):
            try:
                result = json.loads(result_path.read_text())
            except Exception:
                continue
            operator_decisions.append({
                "subject_key": result.get("subject_key") or result_path.parent.name,
                "state": result.get("state") or "unknown",
                "ask_id": result.get("ask_id"),
                "submitted_at": result.get("submitted_at"),
                "path": str(result_path.relative_to(base.parent.parent.parent)),
            })
    planning = {}
    try:
        planning["model"] = json.loads((base / "planning" / "model.json").read_text())
    except Exception:
        planning["model"] = {}
    try:
        planning["schedule"] = json.loads((base / "planning" / "schedule.json").read_text())
    except Exception:
        planning["schedule"] = {}
    try:
        planning["posts"] = json.loads((base / "proof" / "proposed-posts" / "posts.json").read_text())
    except Exception:
        planning["posts"] = {}
    return {
        "campaigns": campaigns, "packets": packets, "suppressions": suppressions,
        "proof_assets": proof_assets, "rules_updated": rules_updated, "store": store_info,
        "discovery_receipts": discovery_receipts, "review_mining_reports": review_mining_reports,
        "directory_assets": directory_assets, "reply_packets": reply_packets,
        "operator_decisions": operator_decisions, "planning": planning,
    }


def is_test_campaign(name: str) -> bool:
    low = (name or "").lower()
    return any(marker in low for marker in TEST_MARKERS)


def next_action(status: str) -> str:
    return {
        "requested": "Draft the artifact",
        "drafted": "Verify claims, then review",
        "in_review": "Resolve review findings",
        "approved": "Submit to the release queue",
        "submitted": "Record the publish receipt",
        "released": "Record a metric sample",
        "published": "Record a metric sample",
        "rejected": "Record the reason and revise or kill",
        "archived": "None",
    }.get(status, "Inspect the draft state")


def esc(value) -> str:
    return html.escape("" if value is None else str(value))


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--out", default="output/marketing-current-brief.html")
    args = ap.parse_args()

    campaigns = read_json(["content-desk", "campaigns", "list", "--json"]).get("campaigns", [])
    drafts = read_json(["content-desk", "artifacts", "list", "--json"]).get("drafts", [])
    claims = read_json(["content-desk", "claims", "list", "--json"]).get("claims", [])
    ledger = read_json(["content-desk", "ledger", "list", "--json"])
    channel = read_json(["channel-manager", "channel", "overview", "--json"])
    outreach = read_outreach()

    records = ledger if isinstance(ledger, list) else ledger.get("records", []) or ledger.get("publish_records", []) or []
    identities = channel.get("identities", []) if isinstance(channel, dict) else []
    claim_verified = [c for c in claims if c.get("verification_status") == "verified"]
    claim_supported = [c for c in claims if c.get("verification_status") == "supported"]
    claim_asserted = [c for c in claims if c.get("verification_status") == "asserted"]

    real = [c for c in campaigns if not is_test_campaign(c.get("name"))]
    tests = [c for c in campaigns if is_test_campaign(c.get("name"))]
    campaign_name = {c.get("id"): c.get("name") for c in campaigns}
    drafted = [d for d in drafts if d.get("status") == "drafted"]
    requested = [d for d in drafts if d.get("status") == "requested"]
    others = [d for d in drafts if d.get("status") not in {"drafted", "requested"}]

    now = dt.datetime.now(dt.timezone.utc).strftime("%Y-%m-%d %H:%M UTC")
    pct = lambda n, d: (100 * n // d) if d else 0

    rows = []
    for d in sorted(drafts, key=lambda x: (x.get("status", ""), campaign_name.get(x.get("campaign_id"), "")))[:40]:
        label = (d.get("body") or "").strip().replace("\n", " ")
        label = (label[:90] + "…") if len(label) > 90 else label
        rows.append(
            "<tr>"
            f"<td><span class='tag {esc(d.get('status'))}'>{esc(d.get('status'))}</span></td>"
            f"<td>{esc(campaign_name.get(d.get('campaign_id'), 'unassigned'))}</td>"
            f"<td>{esc(d.get('post_type_id'))}</td>"
            f"<td>{esc(d.get('channel'))} / {esc(d.get('format'))}</td>"
            f"<td>{esc(next_action(d.get('status', '')))}</td>"
            f"<td class='muted'>{esc(label)}</td>"
            "</tr>"
        )

    campaign_rows = []
    for c in sorted(campaigns, key=lambda x: (is_test_campaign(x.get("name")), x.get("name", ""))):
        kind = "test / eval" if is_test_campaign(c.get("name")) else "real"
        campaign_rows.append(
            "<tr>"
            f"<td>{esc(c.get('name'))}</td>"
            f"<td><span class='tag {'bad' if kind != 'real' else 'good'}'>{esc(kind)}</span></td>"
            f"<td>{esc(c.get('status'))}</td>"
            f"<td>{esc(', '.join(c.get('scenario_names') or []) or '—')}</td>"
            "</tr>"
        )

    outreach_rows = []
    for c in outreach["campaigns"]:
        state_cls = "warn" if c["status"].startswith("prepared") else "bad"
        outreach_rows.append(
            "<tr>"
            f"<td>{esc(c['id'])}</td>"
            f"<td>{esc(c['line'])} / {esc(c['project'])}</td>"
            f"<td>{esc(c['leads'])}</td>"
            f"<td>{esc(c['sequences'])}</td>"
            f"<td><span class='tag {state_cls}'>{esc(c['status'])}</span></td>"
            f"<td>{esc(c['approved'])}</td>"
            f"<td>{esc(c['submitted'])}</td>"
            "</tr>"
        )

    planning = outreach.get("planning") or {}
    plan_model = planning.get("model") or {}
    plan_summary = plan_model.get("summary") or {}
    plan_sched = planning.get("schedule") or {}
    plan_posts = planning.get("posts") or {}
    money = lambda bits: "—" if not bits else f"${bits.get('low', 0):,.0f} – ${bits.get('high', 0):,.0f} (base ${bits.get('base', 0):,.0f})"
    plan_opp_rows = "".join(
        "<tr>"
        f"<td><code>{esc(r.get('id'))}</code><br>{esc(r.get('title'))}</td>"
        f"<td>{esc(r.get('portfolio_line'))}</td>"
        f"<td>{esc(r.get('status'))}</td>"
        f"<td>{esc(r.get('evidence_grade'))}</td>"
        f"<td>{esc(money({k: r.get('model', {}).get('scenarios', {}).get(k, {}).get('net_usd', 0) for k in ('low', 'base', 'high')}))}</td>"
        f"<td>{esc((r.get('campaign_state') or {}).get('qualified', '—'))}/{esc((r.get('campaign_state') or {}).get('leads', '—'))}</td>"
        f"<td>{esc(r.get('next_gate'))}</td>"
        "</tr>"
        for r in plan_model.get("opportunities") or []
    ) or "<tr><td colspan='7'>No planning model available.</td></tr>"
    plan_sched_rows = "".join(
        "<tr>"
        f"<td>{esc(i.get('date'))}</td>"
        f"<td><span class='tag {'warn' if i.get('status') == 'planned' else 'bad' if i.get('status') == 'blocked' else 'good'}'>{esc(i.get('status'))}</span></td>"
        f"<td>{esc(i.get('line'))}</td><td>{esc(i.get('title'))}</td>"
        f"<td>{esc(i.get('approval_gate'))}</td>"
        "</tr>"
        for i in (plan_sched.get("items") or [])
    ) or "<tr><td colspan='5'>No schedule available.</td></tr>"
    plan_post_rows = "".join(
        "<tr>"
        f"<td><strong>{esc(p.get('title'))}</strong><br><code>{esc(p.get('id'))}</code></td>"
        f"<td>{esc(p.get('line'))} / {esc(p.get('channel'))}</td>"
        f"<td><span class='tag warn'>{esc(p.get('status'))}</span><br><span class='muted'>{esc(p.get('claims_status'))}</span></td>"
        f"<td>{esc(p.get('next_gate'))}</td>"
        f"<td><a href='../{esc(p.get('path'))}'>{esc(Path(p.get('path') or '').name)}</a></td>"
        "</tr>"
        for p in (plan_posts.get("posts") or [])
    ) or "<tr><td colspan='5'>No proposed posts available.</td></tr>"
    operator_decision_rows = "".join(
        "<tr>"
        f"<td><code>{esc(d['subject_key'])}</code></td>"
        f"<td><span class='tag {'warn' if d['state'] == 'pending' else 'good'}'>{esc(d['state'])}</span></td>"
        f"<td>{esc(d['submitted_at'] or '—')}</td>"
        f"<td><a href='../{esc(d['path'])}'>{esc(d['path'])}</a></td>"
        "</tr>"
        for d in outreach.get("operator_decisions") or []
    ) or "<tr><td colspan='4'>No operator decisions recorded.</td></tr>"

    page = f"""<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Marketing board — current snapshot</title>
<style>
:root{{--ink:#1d2430;--muted:#5b6575;--line:#d9dee6;--bg:#fff;--soft:#f5f7fb;--accent:#2f5d8a;--good:#2e6b4f;--warn:#9a6a1f;--bad:#a23b2a}}
@media(prefers-color-scheme:dark){{:root{{--ink:#e8ecf3;--muted:#a7b1c0;--line:#33404f;--bg:#11161d;--soft:#171e27;--accent:#8db6df;--good:#7fc39b;--warn:#e0b36a;--bad:#e08d7d}}}}
*{{box-sizing:border-box}}body{{margin:0;background:var(--bg);color:var(--ink);font:16px/1.6 Georgia,serif}}
main{{max-width:1080px;margin:0 auto;padding:36px 20px 70px}}
h1{{font-size:clamp(1.5rem,3.5vw,2.1rem);line-height:1.15;margin:.2em 0}}
h2{{font-size:1.15rem;margin:2em 0 .5em;border-bottom:1px solid var(--line);padding-bottom:.25em}}
.kicker{{font:600 12px/1.4 system-ui,sans-serif;letter-spacing:.12em;text-transform:uppercase;color:var(--accent)}}
.meta{{font:12.5px/1.55 system-ui,sans-serif;color:var(--muted);margin:10px 0 22px}}
.stats{{display:grid;grid-template-columns:repeat(auto-fit,minmax(150px,1fr));gap:10px;margin:18px 0}}
.stat{{border:1px solid var(--line);border-radius:10px;padding:10px 12px;background:var(--soft)}}
.stat b{{display:block;font-size:1.5rem;line-height:1.1}}.stat span{{font:11.5px/1.4 system-ui,sans-serif;color:var(--muted)}}
.stat.bad{{border-left:3px solid var(--bad)}}.stat.warn{{border-left:3px solid var(--warn)}}.stat.good{{border-left:3px solid var(--good)}}
.note{{background:var(--soft);border-left:3px solid var(--accent);padding:12px 16px;margin:16px 0;border-radius:0 10px 10px 0}}
table{{border-collapse:collapse;width:100%;font-size:.86rem;margin:10px 0}}
th,td{{text-align:left;vertical-align:top;padding:7px 9px;border-bottom:1px solid var(--line)}}
th{{font:600 11px/1.3 system-ui,sans-serif;text-transform:uppercase;letter-spacing:.04em;color:var(--muted);background:var(--soft)}}
.scroll{{overflow-x:auto;border:1px solid var(--line);border-radius:10px}}
.tag{{font:11px/1.4 system-ui,sans-serif;padding:1px 7px;border-radius:999px;border:1px solid var(--line);white-space:nowrap}}
.tag.good{{color:var(--good);border-color:var(--good)}}.tag.bad{{color:var(--bad);border-color:var(--bad)}}.tag.warn{{color:var(--warn);border-color:var(--warn)}}
.muted{{color:var(--muted)}}ol li{{margin:.35em 0}}footer{{margin-top:40px;padding-top:14px;border-top:1px solid var(--line);font:12.5px/1.6 system-ui,sans-serif;color:var(--muted)}}
</style></head><body><main>
<div class="kicker">Marketing board · snapshot</div>
<h1>What the marketing system can actually ship today</h1>
<div class="meta">Generated {esc(now)} from <code>content-desk</code>, <code>channel-manager</code> and durable outreach pack reads. This page is a snapshot, not an instrument. Live state comes from <code>content-desk.board-read</code>. Plan: <code>docs/marketing/strategy/PORTFOLIO-MARKETING.md</code>.</div>

<div class="stats">
  <div class="stat {'bad' if not records else 'good'}"><b>{len(records)}</b><span>publish records</span></div>
  <div class="stat {'bad' if len(claim_verified)==0 else 'good'}"><b>{len(claim_verified)}</b><span>verified claims of {len(claims)}</span></div>
  <div class="stat {'good' if len(real) else 'bad'}"><b>{len(real)}</b><span>real campaigns (of {len(campaigns)})</span></div>
  <div class="stat {'warn' if len(drafted) else 'bad'}"><b>{len(drafted)}</b><span>drafted artifacts</span></div>
  <div class="stat {'warn' if len(requested) else 'good'}"><b>{len(requested)}</b><span>requested artifacts</span></div>
  <div class="stat {'bad' if not identities else 'good'}"><b>{len(identities)}</b><span>connected channel identities</span></div>
  <div class="stat {'warn' if outreach['packets'] else 'bad'}"><b>{outreach['packets']}</b><span>prepared outreach packets</span></div>
</div>

<div class="note"><b>The first loop is not proven.</b> There is no publish record, no verified claim, and no connected channel identity. Drafts and campaign records exist; the path from an approved artifact to a receipt and a measured result has never run. The plan's Phase 1 gate is exactly that run.</div>

<h2>Campaign board</h2>
<div class="scroll"><table><thead><tr><th>Campaign</th><th>Kind</th><th>Status</th><th>Scenario</th></tr></thead><tbody>
{''.join(campaign_rows)}
</tbody></table></div>
<p class="muted">Test, fixture, and evaluation campaigns remain active because the campaign state model declares <code>closed</code> but no supported Content Desk command implements it. The board cannot become honest until that close action exists; this is a named structural gap in the operating model.</p>

<h2>Artifact queue</h2>
<p class="muted">Showing up to 40 of {len(drafts)} artifacts. Status → next action is the deterministic path from the plan; the instrument owns the authoritative version.</p>
<div class="scroll"><table><thead><tr><th>Status</th><th>Campaign</th><th>Post type</th><th>Channel / format</th><th>Next action</th><th>Body opening</th></tr></thead><tbody>
{''.join(rows)}
</tbody></table></div>

<h2>Claims</h2>
<p><b>{len(claim_verified)}</b> verified, <b>{len(claim_supported)}</b> supported, <b>{len(claim_asserted)}</b> still merely asserted, out of <b>{len(claims)}</b> total. A draft cannot be approved while it cites an unverified claim, so claim verification is the first substantive unblocker.</p>

<h2>Outreach packs (approval-gated)</h2>
<p class="muted">Durable records from <code>scenarios/content-desk/outreach/</code>. Prepared means a complete campaign, real leads, full branching sequences, proof assets and exact request templates exist. It is <b>not</b> approval: an operator approves the exact revision in Vrooli Mail / Notification Hub, then a separate send grant permits delivery. Current sends: <b>0</b>. Prepared packets: <b>{outreach['packets']}</b>. Suppression entries: <b>{outreach['suppressions']}</b>. Proof assets: <b>{outreach['proof_assets']}</b>. Discovery receipts: <b>{outreach['discovery_receipts']}</b>. Review-mining reports: <b>{outreach['review_mining_reports']}</b>. Directory assets: <b>{outreach['directory_assets']}</b>. Rule register updated: <b>{esc(outreach['rules_updated'] or 'unavailable')}</b>.</p>
<p class="muted">Operational store: events <b>{esc(outreach['store'].get('events', 0))}</b> · staged reply drafts <b>{esc(outreach['store'].get('response_drafts', 0))}</b> · reply packets <b>{outreach['reply_packets']}</b> · experiments <b>{esc(outreach['store'].get('experiments', 0))}</b> ({esc(outreach['store'].get('experiment_assignments', 0))} assignments) · conversation phases <b>{esc(outreach['store'].get('conversation_phases', {}))}</b> · qualification <b>{esc(outreach['store'].get('qualification', {}))}</b> · approval mirror <b>{esc(outreach['store'].get('approvals', {}))}</b> · deliveries <b>{esc(outreach['store'].get('deliveries', {}))}</b>. Qualification is evidence-ledger readiness only, not approval or send permission. No raw reply bodies or SCRYR identities are stored in the repo store.</p>
<div class="scroll"><table><thead><tr><th>Campaign</th><th>Line / project</th><th>Real leads</th><th>Sequences</th><th>Status</th><th>Approved</th><th>Submitted to Mail</th></tr></thead><tbody>
{''.join(outreach_rows)}
</tbody></table></div>
<h2>Operator decisions (outreach)</h2>
<p class="muted">Decision asks submitted through Notification Hub. Pending means no answer yet; it is not approval and does not change any campaign state.</p>
<table><thead><tr><th>Subject</th><th>State</th><th>Submitted</th><th>Record</th></tr></thead><tbody>{operator_decision_rows}</tbody></table>
<div class="note"><b>Outreach is prepared, not sent.</b> {esc(' · '.join(f"{c['id']} ({c['line']}): {c['leads']} leads, {c['status']}" for c in outreach['campaigns']))}. Every campaign carries complete branch scripts including positive, price, not-now, no, wrong-person, referral, already-have, busy, no-mail, call, opt-out, proposal, stall, won, lost and reengage. The reply router classifies those branches, stages draft responses for operator review and records opt-outs permanently; active branch replies can become exact Vrooli Mail reply packets; the state machine only advances approval/delivery from exact Vrooli Mail receipts. A synthetic rehearsal proves first-touch and reply lifecycle in a temporary store, and the generated operator dashboard is at <a href="../scenarios/content-desk/outreach/dashboard/index.html">outreach/dashboard/index.html</a> (read-only, no scripts/emails). Real discovery expanded the campaigns above; proof assets include public-safe directories, a free browser-only outreach checker, a review-mining gap scan, a content sample month and proposed posts. Process: <code>docs/marketing/playbooks/</code>; canonical data: <code>scenarios/content-desk/docs/domains/outreach/README.md</code>.</div>

<h2>Money-sprint model and marketing schedule (conditional; not a forecast)</h2>
<p class="muted">All opportunity ranges are computed from labelled assumptions; <b>{esc(plan_summary.get('assumed_evidence_opportunities', '—'))}</b> assumed/inferred and <b>{esc(plan_summary.get('observed_evidence_opportunities', '—'))}</b> observed opportunities. Modeled 7-day cash is <b>${plan_summary.get('modeled_cash_by_day7_usd', 0):,.0f}</b> until exact approval, released paid offers and observed closes exist. Sum of modeled 30-day alternative nets: <b>{esc(money(plan_summary.get('modeled_30d_net_usd')))}</b>; repeatable monthly: <b>{esc(money(plan_summary.get('modeled_monthly_repeatable_net_usd')))}</b>. See the full report at <a href="../scenarios/content-desk/outreach/proof/money-sprint-plan/index.html">money-sprint-plan/index.html</a>.</p>
<p class="muted">{esc(plan_summary.get('portfolio_note'))}</p>
<div class="scroll"><table><thead><tr><th>Opportunity</th><th>Line</th><th>Status</th><th>Evidence</th><th>30d net low–high</th><th>Live qualified/leads</th><th>Next gate</th></tr></thead><tbody>
{plan_opp_rows}
</tbody></table></div>

<h3>Dated marketing schedule</h3>
<p class="muted"><b>Send policy:</b> {esc(plan_sched.get('send_policy'))}</p>
<div class="scroll"><table><thead><tr><th>Date</th><th>Status</th><th>Line</th><th>Work item</th><th>Approval gate</th></tr></thead><tbody>
{plan_sched_rows}
</tbody></table></div>

<h3>Proposed posts and articles (drafted for review, not published)</h3>
<div class="scroll"><table><thead><tr><th>Post</th><th>Line / channel</th><th>Status / claims</th><th>Next gate</th><th>File</th></tr></thead><tbody>
{plan_post_rows}
</tbody></table></div>

<h2>What to do next</h2>
<ol>
  <li><b>Implement the declared campaign close transition.</b> Until test and evaluation campaigns can leave the active set through a supported command, every board read overstates the work. Owner: <code>content-desk</code>.</li>
  <li><b>Verify the claims on one artifact.</b> Pick the strongest drafted Aquila artifact and verify every claim it cites. A verified claim is the entry ticket to review. Owner: marketing loop owner.</li>
  <li><b>Approve one exact version.</b> Send it as an HTML decision page with the question, evidence, options, and consequence of silence. Owner: operator.</li>
  <li><b>Connect one channel identity.</b> Without an attributable account there is no release queue, receipt, or metric. Owner: <code>channel-manager</code> plus the operator's account action.</li>
  <li><b>Release, record the receipt, and measure.</b> That is the Phase 1 landing: one artifact, one receipt, one measured result, in 45 operator minutes or less. Owner: marketing loop owner.</li>
</ol>

<h2>What is already working</h2>
<ul>
  <li>The marketing board is readable: campaigns, artifact states, and claim states come from supported CLI reads.</li>
  <li>The campaign and artifact model exists, with post types, channels, formats, and a claim ledger.</li>
  <li>The HTML weekly brief and decision-page machinery already exist at the portfolio level; they need marketing inputs and a cadence.</li>
  <li>The canonical plan now names the layers, loop, demand motions, end states, and phase gates.</li>
</ul>

<footer>Snapshot only. Rerun <code>python3 scripts/marketing-brief.py</code>. The map is <code>output/marketing-portfolio-map.html</code>; the plan is <code>docs/marketing/strategy/PORTFOLIO-MARKETING.md</code>.</footer>
</main></body></html>"""

    out = Path(args.out)
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(page, encoding="utf-8")
    print(f"wrote {out} ({len(page.encode())} bytes)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
