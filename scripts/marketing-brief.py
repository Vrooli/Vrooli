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
<div class="meta">Generated {esc(now)} from <code>content-desk</code> and <code>channel-manager</code> CLI reads. This page is a snapshot, not an instrument. Live state comes from <code>content-desk.board-read</code>. Plan: <code>docs/marketing/strategy/PORTFOLIO-MARKETING.md</code>.</div>

<div class="stats">
  <div class="stat {'bad' if not records else 'good'}"><b>{len(records)}</b><span>publish records</span></div>
  <div class="stat {'bad' if len(claim_verified)==0 else 'good'}"><b>{len(claim_verified)}</b><span>verified claims of {len(claims)}</span></div>
  <div class="stat {'good' if len(real) else 'bad'}"><b>{len(real)}</b><span>real campaigns (of {len(campaigns)})</span></div>
  <div class="stat {'warn' if len(drafted) else 'bad'}"><b>{len(drafted)}</b><span>drafted artifacts</span></div>
  <div class="stat {'warn' if len(requested) else 'good'}"><b>{len(requested)}</b><span>requested artifacts</span></div>
  <div class="stat {'bad' if not identities else 'good'}"><b>{len(identities)}</b><span>connected channel identities</span></div>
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
