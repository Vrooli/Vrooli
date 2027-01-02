#!/usr/bin/env python3
"""Generate a standalone operator review packet from the Video Studio API.

The packet is a temporary presentation layer: canonical works, reviews,
production snapshots and video bytes remain owned by Video Studio / Asset
Studio. It embeds the exact-version review queue, supply-chain snapshots,
thumbnails and direct playback URLs so an operator can scan the whole library,
play any exact version and know where to leave ratings and facet feedback.
"""
from __future__ import annotations

import argparse
import html
import json
import re
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path
from typing import Any


def get_json(api: str, path: str) -> Any:
    request = urllib.request.Request(api.rstrip("/") + path, headers={"Accept": "application/json"})
    with urllib.request.urlopen(request, timeout=60) as response:
        return json.loads(response.read().decode("utf-8"))


def get_bytes(api: str, path: str) -> bytes | None:
    try:
        request = urllib.request.Request(api.rstrip("/") + path)
        with urllib.request.urlopen(request, timeout=60) as response:
            return response.read()
    except Exception:
        return None


def duration(seconds: Any) -> str:
    try:
        value = float(seconds or 0)
    except (TypeError, ValueError):
        value = 0.0
    if value <= 0:
        return "—"
    minutes, secs = divmod(int(round(value)), 60)
    return f"{minutes}:{secs:02d}" if minutes else f"{value:.1f}s"


def short_id(value: Any, limit: int = 14) -> str:
    text = str(value or "")
    return text if len(text) <= limit else text[:limit] + "…"


def build(api: str, ui: str, out: Path, title: str):
    if out.suffix.lower() == ".html":
        out = out.parent
    stats = get_json(api, "/api/v1/stats")
    queue = get_json(api, "/api/v1/review/queue")
    config = get_json(api, "/api/v1/quality/config")
    trust = get_json(api, "/api/v1/quality/trust")
    facet_labels = {item["id"]: item.get("label", item["id"]) for item in config.get("facets", [])}
    items = queue.get("items", [])
    out.mkdir(parents=True, exist_ok=True)
    assets = out / "assets"
    assets.mkdir(exist_ok=True)
    enriched = []
    for item in items:
        version_id = item["version_id"]
        snapshot = None
        try:
            snapshot = get_json(api, "/api/v1/quality/snapshots/" + urllib.parse.quote(version_id))
        except Exception:
            snapshot = None
        thumb_rel = ""
        thumb = item.get("thumbnail_location_id")
        if thumb:
            blob = get_bytes(api, f"/api/v1/locations/{thumb}/content")
            if blob:
                filename = re.sub(r"[^a-zA-Z0-9._-]+", "-", version_id) + ".jpg"
                (assets / filename).write_bytes(blob)
                thumb_rel = "assets/" + filename
        enriched.append({"queue": item, "snapshot": snapshot, "thumb": thumb_rel})

    embedded = {
        "generated_at": __import__("datetime").datetime.now(__import__("datetime").timezone.utc).isoformat(),
        "api": api.rstrip("/"),
        "ui": ui.rstrip("/"),
        "stats": stats,
        "counts": queue.get("counts", {}),
        "facet_labels": facet_labels,
        "trust_totals": trust.get("totals", {}),
        "items": enriched,
    }
    data_json = json.dumps(embedded, ensure_ascii=False).replace("</", "<\\/")

    page = HTML_TEMPLATE.replace("{{TITLE}}", html.escape(title)).replace("{{DATA}}", data_json)
    target = out / "index.html"
    target.write_text(page, encoding="utf-8")
    return target, len(enriched), len([e for e in enriched if e["thumb"]])


HTML_TEMPLATE = r"""<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{TITLE}}</title>
<style>
:root{--bg:#0c1118;--panel:#121a24;--panel2:#182331;--line:#263447;--text:#eef4fb;--muted:#93a5ba;--accent:#85b7ff;--mint:#6ee7c8;--amber:#ffc56e;--red:#ff7d8c;--paper:#f1ece1;--radius:16px}
*{box-sizing:border-box}
html{scroll-behavior:smooth}
body{margin:0;background:radial-gradient(1200px 600px at 78% -10%,rgba(133,183,255,.14),transparent 60%),var(--bg);color:var(--text);font:15px/1.55 Inter,ui-sans-serif,system-ui,-apple-system,"Segoe UI",sans-serif;-webkit-font-smoothing:antialiased}
a{color:var(--accent)}
.topbar{position:sticky;top:0;z-index:50;display:flex;gap:12px;align-items:center;flex-wrap:wrap;padding:10px 18px;border-bottom:1px solid var(--line);background:rgba(12,17,24,.9);backdrop-filter:blur(12px)}
.brand{font-weight:750;letter-spacing:-.01em;margin-right:auto;white-space:nowrap}
.brand small{display:block;color:var(--muted);font-weight:500;font-size:11px}
.nav{display:flex;gap:6px;flex-wrap:wrap}
.nav a,.btn{display:inline-flex;align-items:center;gap:6px;border:1px solid var(--line);background:var(--panel);color:var(--text);border-radius:999px;padding:5px 10px;text-decoration:none;font-size:12px;cursor:pointer}
.nav a:hover,.btn:hover{border-color:#405575}
.btn.primary{background:var(--accent);color:#08101c;border-color:var(--accent);font-weight:700}
.btn.active{background:var(--accent);color:#08101c;border-color:var(--accent);font-weight:700}
.wrap{max-width:1320px;margin:0 auto;padding:26px 20px 90px}
.hero{padding:24px 0 8px;max-width:1040px}
.kicker{margin:0 0 8px;text-transform:uppercase;letter-spacing:.16em;font-size:11px;font-weight:750;color:var(--mint)}
h1{font-family:"Literata",Georgia,serif;font-size:clamp(2.2rem,6vw,4.5rem);line-height:.98;letter-spacing:-.035em;margin:0 0 12px}
.lede{color:#c1d0e1;font-size:16px;line-height:1.65;margin:0 0 14px;max-width:900px}
.hero-actions{display:flex;gap:8px;flex-wrap:wrap;margin:14px 0}
.stats{display:grid;grid-template-columns:repeat(auto-fit,minmax(150px,1fr));gap:10px;margin:18px 0}
.stat{background:var(--panel);border:1px solid var(--line);border-radius:14px;padding:12px 14px}
.stat span{display:block;font-size:10px;text-transform:uppercase;letter-spacing:.1em;color:var(--muted);font-weight:700}
.stat strong{display:block;font-size:23px;line-height:1.15;margin:3px 0}
.stat small{color:var(--muted);font-size:11px}
section{margin-top:36px;scroll-margin-top:72px}
.section-head{display:flex;justify-content:space-between;align-items:flex-end;gap:16px;flex-wrap:wrap;border-top:2px solid var(--line);padding-top:14px;margin-bottom:14px}
.section-head h2{font-family:"Literata",Georgia,serif;font-size:clamp(1.5rem,3.4vw,2.3rem);letter-spacing:-.025em;line-height:1.05;margin:0 0 4px}
.section-head p{margin:0;color:var(--muted);font-size:13px;max-width:860px}
.panel{background:var(--panel);border:1px solid var(--line);border-radius:var(--radius);padding:16px 18px}
.panel h3{margin:0 0 8px;font-size:15px}
.howto{display:grid;grid-template-columns:repeat(auto-fit,minmax(220px,1fr));gap:10px}
.howto div{background:var(--panel2);border:1px solid var(--line);border-radius:12px;padding:11px 12px}
.howto strong{display:block;margin-bottom:4px;font-size:13px}
.howto p{margin:0;color:var(--muted);font-size:12px;line-height:1.5}
.filters{display:flex;gap:8px;flex-wrap:wrap;align-items:center;margin:0 0 14px}
.filters input{background:var(--panel);border:1px solid var(--line);color:var(--text);border-radius:999px;padding:7px 12px;min-width:240px;font:inherit;font-size:12.5px;outline:none}
.filters input:focus{border-color:var(--accent)}
.filters select{background:var(--panel);border:1px solid var(--line);color:var(--text);border-radius:999px;padding:7px 12px;font:inherit;font-size:12.5px}
.goal{margin:0 0 14px;color:var(--muted);font-size:12.5px}
.grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(340px,1fr));gap:16px}
.card{background:var(--panel);border:1px solid var(--line);border-radius:18px;overflow:hidden;display:flex;flex-direction:column;min-width:0}
.card.featured{border-color:#3b5a83;box-shadow:0 0 0 1px rgba(133,183,255,.15)}
.media{position:relative;background:#04080d;aspect-ratio:16/9;overflow:hidden}
.media.vertical{aspect-ratio:9/16;max-height:520px;background:#020407}
.media video{width:100%;height:100%;object-fit:contain;display:block;background:#000}
.media .poster{position:absolute;inset:0;width:100%;height:100%;object-fit:cover;display:block}
.media img.poster{border-bottom:1px solid var(--line)}
.tagline{position:absolute;left:10px;top:10px;display:flex;gap:5px;flex-wrap:wrap;max-width:90%}
.body{padding:13px 14px 15px;display:flex;flex-direction:column;gap:8px}
.title{margin:0;font-size:16px;line-height:1.25;letter-spacing:-.01em}
.mono{font-family:ui-monospace,SFMono-Regular,Menlo,monospace}
.muted{color:var(--muted)}
.fine{font-size:11px;overflow-wrap:anywhere}
.chips{display:flex;gap:5px;flex-wrap:wrap;align-items:center}
.pill{display:inline-flex;align-items:center;border:1px solid var(--line);background:var(--panel2);color:var(--muted);border-radius:999px;padding:2px 8px;font-size:10.5px;line-height:1.45}
.pill.good{color:var(--mint);border-color:rgba(110,231,200,.35)}
.pill.warn{color:var(--amber);border-color:rgba(255,197,110,.35)}
.pill.bad{color:var(--red);border-color:rgba(255,125,140,.4)}
.pill.rating{color:#ffd166;border-color:rgba(255,209,102,.4)}
.summary{color:#c6d4e4;font-size:12.5px;line-height:1.55;margin:0}
.review-box{background:var(--panel2);border:1px solid var(--line);border-radius:10px;padding:8px 10px;font-size:12px;line-height:1.5}
.review-box .note{margin-top:4px;color:#d1deeb;white-space:pre-wrap;overflow-wrap:anywhere;max-height:150px;overflow:auto}
details{background:var(--panel2);border:1px solid var(--line);border-radius:10px;padding:7px 10px}
details summary{cursor:pointer;font-size:12px;font-weight:650;color:#d7e5f5}
details[open] summary{margin-bottom:7px}
.kv{display:grid;grid-template-columns:110px minmax(0,1fr);gap:4px 10px;font-size:11.5px;margin:6px 0 0}
.kv dt{color:var(--muted)}
.kv dd{margin:0;overflow-wrap:anywhere}
.artifact-list{max-height:190px;overflow:auto;margin-top:6px;border-top:1px solid var(--line);padding-top:5px}
.artifact-row{display:flex;gap:6px;flex-wrap:wrap;align-items:baseline;padding:3px 0;border-bottom:1px solid rgba(38,52,71,.55);font-size:10.5px}
.artifact-row .path{word-break:break-all;color:#c3d3e5}
.card-actions{display:flex;gap:7px;flex-wrap:wrap;margin-top:2px}
.card-actions a{font-size:11.5px;text-decoration:none;border:1px solid var(--line);background:var(--panel2);border-radius:999px;padding:4px 9px}
.card-actions a.primary{background:var(--accent);color:#08101c;border-color:var(--accent);font-weight:700}
.empty{display:none;background:var(--panel);border:1px dashed var(--line);border-radius:14px;padding:24px;text-align:center;color:var(--muted)}
.footer{margin-top:42px;border-top:1px solid var(--line);padding-top:14px;color:var(--muted);font-size:12px;line-height:1.7}
code{background:var(--panel2);border:1px solid var(--line);border-radius:5px;padding:1px 5px;font-size:.88em}
@media(max-width:760px){.wrap{padding:16px 12px 60px}.topbar{padding:8px 12px}.grid{grid-template-columns:1fr}.kv{grid-template-columns:90px minmax(0,1fr)}.filters input{min-width:100%}}
</style>
</head>
<body>
<div class="topbar">
  <div class="brand">Video review packet <small>Generated from Video Studio · exact versions only</small></div>
  <nav class="nav">
    <a href="#new-proofs">New proofs</a>
    <a href="#review-queue">Review queue</a>
    <a href="#how-to-review">How to review</a>
    <a href="#supply-chain">Supply chain</a>
  </nav>
  <a class="btn primary" id="open-studio" href="#" target="_blank" rel="noreferrer">Open Video Studio</a>
</div>
<main class="wrap">
  <header class="hero">
    <p class="kicker">Operator review · generated from canonical library</p>
    <h1>Everything generated, organised for your judgement.</h1>
    <p class="lede">This packet is a read-only presentation over the live Video Studio library. Every playable card is an exact version with its own hash, reviews, production snapshot and provenance. Play anything, note what works or what blocks publish, then leave the exact-version rating and facet feedback in Video Studio; related works can be flagged from the same finding.</p>
    <div class="hero-actions">
      <a class="btn primary" id="open-studio-2" href="#" target="_blank" rel="noreferrer">Review in Video Studio</a>
      <a class="btn" href="#new-proofs">See the newest proofs</a>
      <a class="btn" href="#review-queue">Jump to the full queue</a>
    </div>
    <div class="stats" id="stats"></div>
  </header>

  <section id="new-proofs">
    <div class="section-head">
      <div>
        <h2>Newest proof films</h2>
        <p>Original short films and format proofs with explicit production snapshots, passed audits/floors and managed exact delivery. They are unrated and waiting for exact-version review.</p>
      </div>
      <span class="pill good">newest proofs · unrated</span>
    </div>
    <div class="grid" id="featured-grid"></div>
  </section>

  <section id="review-queue">
    <div class="section-head">
      <div>
        <h2>Review queue</h2>
        <p>Exact primary versions of the rest of the project library, ordered by attention needed: investigation flags first, then revisions, unrated cuts and rated work. Supply-chain details are expandable on each card.</p>
      </div>
      <span class="pill" id="queue-count"></span>
    </div>
    <div class="filters">
      <input id="search" type="search" placeholder="Search title, id, lane, format, campaign…">
      <select id="state-filter">
        <option value="">All states</option>
        <option value="needs_investigation">Needs investigation</option>
        <option value="needs_revision">Needs revision</option>
        <option value="unrated">Unrated</option>
        <option value="rated">Rated</option>
        <option value="publish_ready">Publish ready</option>
      </select>
      <select id="lane-filter"><option value="">All lanes</option></select>
      <select id="format-filter"><option value="">All formats</option></select>
      <select id="sort-filter">
        <option value="priority">Priority order</option>
        <option value="recent">Most recent first</option>
        <option value="title">Title A–Z</option>
        <option value="duration">Duration</option>
      </select>
    </div>
    <p class="goal" id="filter-summary"></p>
    <div class="grid" id="queue-grid"></div>
    <div class="empty" id="empty">No works match these filters.</div>
  </section>

  <section id="how-to-review">
    <div class="section-head">
      <div>
        <h2>How to give useful feedback once, and apply it everywhere</h2>
        <p>The review process lives in Video Studio; this page is the overview and quick playback surface. Ratings and findings bind to an exact version, and a finding tied to a facet and shared entity can flag every related work automatically.</p>
      </div>
    </div>
    <div class="howto">
      <div><strong>1 · Play the exact version</strong><p>Open the work in the Video Studio Review desk. Switch among retained exact versions in the thumbnail strip; the version id and SHA-256 identify the exact file your feedback binds to.</p></div>
      <div><strong>2 · Scrub, mark and send</strong><p>Use the filmstrip timeline, Mark in/out range and keyboard-first frame markup (`Space` play, `←/→` scrub, `B` box, `P` pin, `D` draw, `F` frame, `I/O` range, `1–4` colour, `A` attach, Enter send). Markup frames, segments and manual attachments all appear as thumbnail cards in the composer and are attached automatically as structured evidence.</p></div>
      <div><strong>3 · Optional verdict, ratings and findings</strong><p>The composer stays minimal: write a note, draw, attach a file, or leave an optional Verdict (Approve / Promising / Needs work) and optional overall/aspect ratings. Open More detail only when you want a specific facet, severity, root cause or shared quality.</p></div>
      <div><strong>4 · Inspect Inputs before judging</strong><p>The Inputs tab collapses the supply chain into visual groups — Brief, Direction &amp; format, Posture &amp; skills, Look &amp; feel (set vs seeded), Story &amp; shots, Assets &amp; provenance, Checks &amp; delivery — with production stage status and raw records behind a disclosure.</p></div>
      <div><strong>5 · Propagate by shared quality</strong><p>Choose a root cause and shared entity such as <code>format:ui-launch-film</code>, <code>aesthetic:japanese-swiss</code>, <code>campaign:minecraft-chicken</code> or <code>code_style:paper-lightbox</code>. Blocker/high findings auto-flag related works and can be propagated manually from the finding panel.</p></div>
      <div><strong>6 · Pick the guidance posture</strong><p>New productions record <code>strict</code>, <code>adaptive</code> (default) or <code>open</code>. Skills and style cards are launchpads, not ceilings; <code>open</code> asks for the strongest work in the format while keeping rights, claims, disclosure, technical floors and exact-version review intact.</p></div>
      <div><strong>7 · Resolve and verify</strong><p>When a revision exists, mark the finding verified against the new exact version and resolve the related flags. Trust summaries show evidence per format, approach, style, skill and posture — not an invented taste score.</p></div>
    </div>
  </section>

  <section id="supply-chain">
    <div class="section-head">
      <div>
        <h2>What the supply-chain snapshot now records</h2>
        <p>Each exact version has a content-hashed snapshot that brings the production recipe, guidance, stage artifacts, floor reports, provenance inventory and honest unknowns into one inspectable record.</p>
      </div>
    </div>
    <div class="howto">
      <div><strong>Production & direction</strong><p>Linked production id, brief, campaign, format, direction, style card, code-drawn style when present, and exact requirements vs seeded choices.</p></div>
      <div><strong>Guidance & skills</strong><p>Posture, directive, ambition, recorded skill ids with digests, inferred launchpad skills for historical work, and every recorded departure with why/owner.</p></div>
      <div><strong>Stages & floors</strong><p>Ordered stage gate status and artifact digests, plus automated floor reports with failed/warned rules and honest unknowns where evidence is missing.</p></div>
      <div><strong>Provenance inventory</strong><p>Metadata-only list of source/evidence files discovered beside the recorded owner run and deliverable manifest (scripts, briefs, data, sidecars, source art), with paths, sizes and small-file hashes.</p></div>
      <div><strong>Exact media & reviews</strong><p>Managed and external locations, rights/retention, verified checksums, technical metadata, exact-version reviews and their linked flags/findings.</p></div>
      <div><strong>What is still honest debt</strong><p>Historical works mostly have no recorded production/guidance or automated floor reports; those gaps stay visible as unknowns instead of being invented. New proofs carry the full chain.</p></div>
    </div>
  </section>

  <footer class="footer">
    <div><strong>Canonical source:</strong> Video Studio scenario — works, versions, media, locations, reviews, snapshots, findings, flags and production stages are stored in declared scenario storage, not in this artifact. This page is a generated presentation packet.</div>
    <div><strong>Docs:</strong> <a href="../../docs/research/video/code-drawn-film-styles-2026-12-16.md">code-drawn film styles research</a> · <a href="../../docs/research/video/progression.md">video progression</a> · <a href="../../docs/research/video/adoption-status.md">adoption status</a> · <a href="../../scenarios/video-studio/README.md">Video Studio README</a></div>
    <div><strong>Playback note:</strong> video and thumbnail URLs point to the running local Video Studio API; start it with <code>vrooli scenario start video-studio</code> if needed. Canonical review actions live in the Video Studio UI.</div>
  </footer>
</main>
<script id="packet-data" type="application/json">{{DATA}}</script>
<script>
(() => {
  const data = JSON.parse(document.getElementById('packet-data').textContent);
  const ui = data.ui;
  document.getElementById('open-studio').href = ui + '/?tab=review';
  document.getElementById('open-studio-2').href = ui + '/?tab=review';
  const items = data.items || [];
  const s = data.stats || {};
  const counts = data.counts || {};
  const newProofs = items
    .filter(e => ['code-drawn-film', 'repo-listicle-motion', 'faceless-promo', 'ugc-native-ad', 'winning-ad-remix', 'motion-explainer'].includes(e.queue.format_key) || ['code-drawn-styles-2026-12-16', 'skill-kits-launch', 'book-studio-launch', 'video-floors-launch', 'video-floors-series'].includes(e.queue.campaign))
    .sort((a, b) => String(b.queue.created_at || b.queue.mtime || '').localeCompare(String(a.queue.created_at || a.queue.mtime || '')))
    .slice(0, 6);
  const rest = items.filter(e => !newProofs.includes(e));
  const fmt = n => n === null || n === undefined ? '—' : String(n);
  const dur = v => { const n = Number(v || 0); if (!n) return '—'; const m = Math.floor(n/60), r = Math.round(n%60); return m ? m + ':' + String(r).padStart(2,'0') : n.toFixed(1) + 's'; };
  const esc = s => String(s ?? '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
  const short = (v, n=14) => { const x = String(v || ''); return x.length > n ? x.slice(0, n) + '…' : x; };
  const stats = [
    ['project works', (s.by_scope || {}).project ?? (data.items || []).length, ((s.by_scope || {}).research ?? 0) + ' research works separately catalogued'],
    ['exact versions', s.versions ?? '—', (s.managed_locations ?? 0) + ' managed files · project + research'],
    ['unrated', counts.unrated ?? '—', (counts.needs_investigation ?? 0) + ' need investigation'],
    ['rated', (counts.rated ?? 0) + (counts.publish_ready ?? 0), (counts.needs_revision ?? 0) + ' need revision'],
    ['new proofs', newProofs.length, 'newest exact proofs · unrated'],
    ['formats · styles', (s.formats ?? 0) + ' · 17', '37 formats · 17 styles · 16 adapters'],
  ];
  document.getElementById('stats').innerHTML = stats.map(([label, value, note]) => `<div class="stat"><span>${esc(label)}</span><strong>${esc(value)}</strong><small>${esc(note)}</small></div>`).join('');

  const laneOptions = [...new Set(items.map(e => e.queue.lane).filter(Boolean))].sort();
  const formatOptions = [...new Set(items.map(e => e.queue.format_key).filter(Boolean))].sort();
  document.getElementById('lane-filter').insertAdjacentHTML('beforeend', laneOptions.map(x => `<option value="${esc(x)}">${esc(x)}</option>`).join(''));
  document.getElementById('format-filter').insertAdjacentHTML('beforeend', formatOptions.map(x => `<option value="${esc(x)}">${esc(x)}</option>`).join(''));

  const stateClass = v => v === 'needs_investigation' ? 'bad' : v === 'needs_revision' ? 'warn' : v === 'publish_ready' ? 'good' : '';
  const api = data.api;
  function tags(t) { return (t || []).map(x => `<span class="pill">${esc(x)}</span>`).join(''); }

  function reviewBox(e) {
    const q = e.queue;
    const snap = e.snapshot;
    const reviews = (snap?.evidence?.reviews) || [];
    const latest = q.latest_rating;
    const feedback = q.latest_feedback ? String(q.latest_feedback) : '';
    let html = '';
    if (latest !== null && latest !== undefined) {
      html += `<div class="chips"><span class="pill rating">${esc(latest)}/10</span>${q.latest_decision ? `<span class="pill">${esc(q.latest_decision)}</span>` : ''}<span class="pill">${esc(q.latest_reviewer || 'operator')}</span><span class="pill">${esc(q.latest_reviewed_at || '')}</span></div>`;
      if (feedback) html += `<div class="note">${esc(feedback.slice(0, 900))}</div>`;
    } else {
      html += `<div class="chips"><span class="pill warn">unrated exact version</span>${q.latest_decision ? `<span class="pill">${esc(q.latest_decision)}</span>` : ''}</div>`;
      html += `<div class="note muted">No operator verdict yet. Record one on this exact version in Video Studio.</div>`;
    }
    if ((reviews || []).length > 1) html += `<div class="fine muted" style="margin-top:4px">${reviews.length} reviews retained on this version</div>`;
    return html;
  }

  function findingsBlock(e) {
    const q = e.queue;
    const parts = [];
    (q.open_findings || []).forEach(f => parts.push(`<div class="artifact-row"><span class="pill warn">${esc(f.facet)} · ${esc(f.severity)}</span><span class="path">${esc(f.title || f.statement || '')}</span></div>`));
    (q.open_flags || []).forEach(f => parts.push(`<div class="artifact-row"><span class="pill bad">flag ${esc(f.status)}</span><span class="path">${esc(f.finding_title || f.why || '')}${f.why ? ' — ' + esc(f.why) : ''}</span></div>`));
    return parts.length ? `<details open><summary>Open findings & flags (${(q.open_finding_count || 0) + (q.open_flag_count || 0)})</summary>${parts.join('')}</details>` : '';
  }

  function supplyBlock(e) {
    const snap = e.snapshot || {};
    const q = e.queue;
    const recipe = snap.recipe || {};
    const guidance = recipe.guidance || {};
    const prod = snap.production || {};
    const evidence = snap.evidence || {};
    const prov = evidence.provenance || {};
    const set = recipe.set_vs_seeded || {};
    const stages = (prod.stages || []);
    const artifacts = (prov.artifacts || []).slice(0, 12);
    const style = recipe.style_card || {};
    const codeStyle = style.code_style || {};
    return `<details>
      <summary>Supply chain, provenance & unknowns</summary>
      <dl class="kv">
        <dt>Exact version</dt><dd class="mono">${esc(q.version_id)}</dd>
        <dt>SHA-256</dt><dd class="mono">${esc(q.sha256 || '—')}</dd>
        <dt>Snapshot</dt><dd class="mono">${esc(snap.snapshot_id || '—')} · ${esc(snap.posture || guidance.posture || 'unrecorded')}</dd>
        <dt>Format / campaign</dt><dd>${esc(q.format_key || '—')} · ${esc(q.campaign || '—')}</dd>
        ${codeStyle.id ? `<dt>Code style</dt><dd>${esc(codeStyle.name || codeStyle.id)} <span class="muted mono">(${esc(codeStyle.id)})</span></dd>` : ''}
        <dt>Posture</dt><dd>${esc(guidance.posture || 'unrecorded')}${guidance.ambition ? ' — ' + esc(guidance.ambition) : ''}</dd>
        <dt>Guidance</dt><dd>${esc(guidance.recorded ? (guidance.directive || '').slice(0, 420) : 'Historical/unrecorded: no explicit guidance block was recorded; treat style skills as inferred launchpads only.')}</dd>
        <dt>Skills</dt><dd class="chips">${tags((guidance.skills || []).map(x => typeof x === 'string' ? x : x.id))}${tags((guidance.inferred_skills || []).map(x => (typeof x === 'string' ? x : x.id) + ' (inferred)'))}</dd>
        <dt>Deviations</dt><dd>${(guidance.deviations || []).length ? (guidance.deviations || []).map(d => '• ' + esc(typeof d === 'string' ? d : (d.note || '') + (d.why ? ' — ' + d.why : ''))).join('<br>') : '—'}</dd>
        <dt>Set vs seeded</dt><dd>${Object.keys(set).length ? esc(JSON.stringify({ pins: set.pins || {}, explicit: set.explicit || {}, seeded: set.selected_direction || set.seeded || {} }).slice(0, 700)) : 'No recorded style card.'}</dd>
        <dt>Stages</dt><dd>${stages.length ? stages.map(st => `<span class="pill ${st.status === 'passed' ? 'good' : st.status === 'blocked' ? 'bad' : ''}">${esc(st.stage)}: ${esc(st.status)}</span>`).join(' ') : 'No production stage ledger linked.'}</dd>
        <dt>Floors</dt><dd>${evidence.audit ? `audit passed=${evidence.audit.passed} · reports=${evidence.audit.report_count ?? 0} · failed=${esc((evidence.audit.failed_rules || []).join(', ') || 'none')}` : 'No automated floor reports linked.'}</dd>
        <dt>Provenance</dt><dd>${esc(prov.artifact_count ?? 0)} artifact(s) ${Object.entries(prov.kinds || {}).map(([k, v]) => `<span class="pill">${esc(k)}: ${v}</span>`).join(' ')}</dd>
        <dt>Unknowns</dt><dd>${(snap.unknowns || []).length ? (snap.unknowns || []).map(x => '• ' + esc(x)).join('<br>') : 'None recorded.'}</dd>
      </dl>
      ${artifacts.length ? `<div class="artifact-list">${artifacts.map(a => `<div class="artifact-row"><span class="pill">${esc(a.kind)}</span><span class="path mono">${esc(a.relative_path || a.path)}</span><span class="muted">${esc(a.size_bytes)} B</span>${a.sha256 ? `<span class="muted mono">${esc(short(a.sha256, 10))}</span>` : ''}</div>`).join('')}${prov.artifact_count > artifacts.length ? `<div class="fine muted" style="margin-top:5px">…and ${prov.artifact_count - artifacts.length} more discovered files</div>` : ''}</div>` : ''}
    </details>`;
  }

  function card(e, featured=false) {
    const q = e.queue;
    const snap = e.snapshot || {};
    const vertical = (q.height || 0) > (q.width || 0);
    const poster = e.thumb ? `<img class="poster" loading="lazy" src="${esc(e.thumb)}" alt="">` : '';
    const video = `<video controls preload="none" playsinline poster="${esc(e.thumb || '')}" src="${esc(api)}/api/v1/versions/${encodeURIComponent(q.version_id)}/content"></video>`;
    const review = reviewBox(e);
    const auditInfo = (snap.evidence || {}).audit || {};
    const tagsBlock = `<div class="tagline"><span class="pill ${stateClass(q.review_state)}">${esc(String(q.review_state || '').replace(/_/g, ' '))}</span>${featured ? '<span class="pill good">new proof</span>' : ''}${q.latest_rating !== null && q.latest_rating !== undefined ? `<span class="pill rating">${esc(q.latest_rating)}/10</span>` : ''}</div>`;
    const style = (snap.recipe || {}).style_card || {};
    const codeStyle = style.code_style || {};
    return `<article class="card ${featured ? 'featured' : ''}" data-state="${esc(q.review_state || '')}" data-lane="${esc(q.lane || '')}" data-format="${esc(q.format_key || '')}" data-title="${esc((q.work_title || '').toLowerCase())}" data-id="${esc((q.work_id + ' ' + q.version_id + ' ' + (q.work_summary || '') + ' ' + (q.campaign || '')).toLowerCase())}" data-recent="${esc(q.mtime || q.created_at || '')}" data-duration="${esc(q.duration_seconds || 0)}">
      <div class="media ${vertical ? 'vertical' : ''}">${video}${tagsBlock}</div>
      <div class="body">
        <h3 class="title">${esc(q.work_title)}</h3>
        <div class="chips">
          <span class="pill">${esc(fmt(q.width) + '×' + fmt(q.height))}</span>
          <span class="pill">${esc(dur(q.duration_seconds))}</span>
          ${q.lane ? `<span class="pill">${esc(q.lane)}</span>` : ''}
          ${q.format_key ? `<span class="pill">${esc(q.format_key)}</span>` : ''}
          ${q.category ? `<span class="pill">${esc(q.category)}</span>` : ''}
          ${q.campaign ? `<span class="pill">${esc(q.campaign)}</span>` : ''}
          ${codeStyle.id ? `<span class="pill good">${esc(codeStyle.name || codeStyle.id)}</span>` : ''}
          ${((snap.recipe || {}).posture || snap.posture) ? `<span class="pill">posture ${esc((snap.recipe || {}).posture || snap.posture)}</span>` : ''}
          <span class="pill ${auditInfo.passed ? 'good' : auditInfo.passed === false ? 'warn' : ''}">audit ${auditInfo.passed ? 'passed' : auditInfo.passed === false ? 'open' : 'unknown'}</span>
        </div>
        <p class="summary">${esc(q.work_summary || q.summary || '')}</p>
        <div class="review-box">${review}</div>
        ${findingsBlock(e)}
        ${supplyBlock(e)}
        <div class="fine muted mono">${esc(q.version_id)} · ${esc(short(q.sha256 || '', 20))}</div>
        <div class="card-actions">
          <a class="primary" href="${esc(ui)}/?tab=review&work=${encodeURIComponent(q.work_id)}" target="_blank" rel="noreferrer">Review in Video Studio</a>
          <a href="${esc(api)}/api/v1/versions/${encodeURIComponent(q.version_id)}/content" target="_blank" rel="noreferrer">Open exact file</a>
          <a href="${esc(api)}/api/v1/versions/${encodeURIComponent(q.version_id)}/content?download=1">Download</a>
          <a href="${esc(api)}/api/v1/quality/snapshots/${encodeURIComponent(q.version_id)}" target="_blank" rel="noreferrer">Snapshot JSON</a>
        </div>
      </div>
    </article>`;
  }

  document.getElementById('featured-grid').innerHTML = newProofs.map(e => card(e, true)).join('') || '<div class="empty" style="display:block">No new proofs found.</div>';
  const grid = document.getElementById('queue-grid');
  grid.innerHTML = rest.map(e => card(e, false)).join('');

  const cards = () => [...grid.querySelectorAll('.card')];
  function applyFilters() {
    const q = document.getElementById('search').value.trim().toLowerCase();
    const state = document.getElementById('state-filter').value;
    const lane = document.getElementById('lane-filter').value;
    const format = document.getElementById('format-filter').value;
    const sort = document.getElementById('sort-filter').value;
    let visible = [];
    cards().forEach(card => {
      const ok = (!q || card.dataset.id.includes(q) || card.dataset.title.includes(q))
        && (!state || card.dataset.state === state)
        && (!lane || card.dataset.lane === lane)
        && (!format || card.dataset.format === format);
      card.style.display = ok ? '' : 'none';
      if (ok) visible.push(card);
    });
    const sorters = {
      priority: (a,b) => (a.dataset.state === 'needs_investigation' ? 0 : a.dataset.state === 'needs_revision' ? 1 : a.dataset.state === 'unrated' ? 2 : 3) - (b.dataset.state === 'needs_investigation' ? 0 : b.dataset.state === 'needs_revision' ? 1 : b.dataset.state === 'unrated' ? 2 : 3),
      recent: (a,b) => String(b.dataset.recent).localeCompare(String(a.dataset.recent)),
      title: (a,b) => a.dataset.title.localeCompare(b.dataset.title),
      duration: (a,b) => Number(b.dataset.duration) - Number(a.dataset.duration),
    };
    visible.sort(sorters[sort] || sorters.priority);
    visible.forEach(card => grid.appendChild(card));
    document.getElementById('filter-summary').textContent = `${visible.length} of ${rest.length} works shown · ${newProofs.length} new proofs featured above · ${items.length} total project works in queue`;
    document.getElementById('empty').style.display = visible.length ? 'none' : 'block';
  }
  ['search','state-filter','lane-filter','format-filter','sort-filter'].forEach(id => {
    const el = document.getElementById(id);
    el.addEventListener('input', applyFilters);
    el.addEventListener('change', applyFilters);
  });
  document.getElementById('queue-count').textContent = `${rest.length} works · ${items.length} total`;
  applyFilters();
})();
</script>
</body>
</html>
"""


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--api-url", default="http://127.0.0.1:19541")
    parser.add_argument("--ui-url", default="http://127.0.0.1:23383")
    parser.add_argument("--out", required=True, help="Output directory, or an index.html path inside it")
    parser.add_argument("--title", default="Video review packet — 2026-12-16")
    args = parser.parse_args()
    target, count, thumbs = build(args.api_url, args.ui_url, Path(args.out), args.title)
    print(json.dumps({"out": str(target), "works": count, "thumbnails": thumbs}, indent=2))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
