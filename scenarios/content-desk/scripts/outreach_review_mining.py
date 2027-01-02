#!/usr/bin/env python3
"""Validate and report public review-mining datasets for product-gap research.

A dataset is a curated set of short paraphrased observations from public,
permitted sources with theme coding, limits and product hypotheses. This module
never scrapes login-walled or personal data, never stores usernames or full
comment copies, and never asserts that a qualitative sample is demand proof.
"""
from __future__ import annotations

import html
import json
from collections import Counter
from pathlib import Path

HERE = Path(__file__).resolve()
SCENARIO = HERE.parents[1]
REVIEW_DIR = SCENARIO / "outreach" / "review-mining"

REQUIRED_TOP = ("schema", "project", "title", "collected_at", "method", "limits", "themes", "sources", "observations")
REQUIRED_OBS = ("id", "source_id", "segment", "theme", "evidence_kind", "confidence", "paraphrase", "workaround", "implication")
CONFIDENCE_ORDER = {"high": 3, "medium": 2, "low": 1}


def load_dataset(path: Path) -> dict:
    return json.loads(Path(path).read_text())


def validate_dataset(dataset: dict) -> list[str]:
    errors: list[str] = []
    if not isinstance(dataset, dict):
        return ["dataset must be an object"]
    for field in REQUIRED_TOP:
        if not dataset.get(field):
            errors.append(f"missing top-level field: {field}")
    if dataset.get("schema") != "vrooli.outreach.review-mining/v1":
        errors.append("wrong schema")
    themes = dataset.get("themes") or {}
    sources = dataset.get("sources") or []
    source_ids = set()
    for src in sources:
        sid = src.get("id")
        if not sid:
            errors.append("source missing id")
            continue
        if sid in source_ids:
            errors.append(f"duplicate source id {sid}")
        source_ids.add(sid)
        url = src.get("url") or ""
        if not url.startswith(("http://", "https://")):
            errors.append(f"source {sid} url must be http(s)")
        if "username" in src or "author" in src:
            errors.append(f"source {sid} must not store personal usernames/authors")
        if not src.get("title") or not src.get("date"):
            errors.append(f"source {sid} missing title or date")
    obs_ids = set()
    for obs in dataset.get("observations") or []:
        oid = obs.get("id")
        if not oid:
            errors.append("observation missing id")
            continue
        if oid in obs_ids:
            errors.append(f"duplicate observation id {oid}")
        obs_ids.add(oid)
        for field in REQUIRED_OBS:
            if not obs.get(field):
                errors.append(f"{oid}: missing {field}")
        if obs.get("source_id") not in source_ids:
            errors.append(f"{oid}: unknown source_id {obs.get('source_id')}")
        if obs.get("theme") not in themes:
            errors.append(f"{oid}: unknown theme {obs.get('theme')}")
        if obs.get("confidence") not in CONFIDENCE_ORDER:
            errors.append(f"{oid}: confidence must be high/medium/low")
        if len(obs.get("paraphrase") or "") > 420:
            errors.append(f"{oid}: paraphrase too long; store a short paraphrase or coded summary")
        if "username" in obs or "author" in obs:
            errors.append(f"{oid}: must not store personal usernames/authors")
    for hid in [h.get("id") for h in dataset.get("offer_hypotheses") or []]:
        if not hid:
            errors.append("hypothesis missing id")
    for hyp in dataset.get("offer_hypotheses") or []:
        for ref in hyp.get("evidence") or []:
            if ref not in obs_ids:
                errors.append(f"hypothesis {hyp.get('id')}: unknown evidence observation {ref}")
    if not dataset.get("limits"):
        errors.append("limits are required")
    return errors


def build_report(dataset: dict, *, path: Path | None = None) -> dict:
    errors = validate_dataset(dataset)
    if errors:
        raise ValueError("review-mining dataset invalid: " + "; ".join(errors))
    themes_def = dataset.get("themes") or {}
    source_map = {s["id"]: s for s in dataset.get("sources") or []}
    observations = dataset.get("observations") or []

    by_theme: dict[str, list[dict]] = {tid: [] for tid in themes_def}
    for obs in observations:
        by_theme[obs["theme"]].append(obs)

    theme_rows = []
    for tid, definition in themes_def.items():
        obs_rows = by_theme.get(tid, [])
        if not obs_rows:
            continue
        source_counts = Counter(o["source_id"] for o in obs_rows)
        confidence_counts = Counter(o["confidence"] for o in obs_rows)
        evidence_counts = Counter(o["evidence_kind"] for o in obs_rows)
        segments = sorted({o["segment"] for o in obs_rows})
        implications = []
        for o in obs_rows:
            if o["implication"] not in implications:
                implications.append(o["implication"])
        theme_rows.append({
            "theme": tid,
            "label": definition.get("label") or tid,
            "observations": len(obs_rows),
            "distinct_sources": len(source_counts),
            "source_ids": sorted(source_counts),
            "confidence": dict(confidence_counts),
            "evidence_kinds": dict(evidence_counts),
            "segments": segments,
            "capability": definition.get("capability", ""),
            "verification_question": definition.get("verification_question", ""),
            "implications": implications,
            "observation_ids": [o["id"] for o in obs_rows],
        })
    theme_rows.sort(key=lambda r: (-r["observations"], -r["distinct_sources"], r["theme"]))

    source_rows = []
    for sid, src in source_map.items():
        count = sum(1 for o in observations if o["source_id"] == sid)
        source_rows.append({
            "id": sid, "title": src.get("title"), "platform": src.get("platform"),
            "url": src.get("url"), "date": src.get("date"), "kind": src.get("kind"),
            "observations": count,
        })
    source_rows.sort(key=lambda r: (-r["observations"], r["id"]))

    hypotheses = []
    obs_by_id = {o["id"]: o for o in observations}
    for hyp in dataset.get("offer_hypotheses") or []:
        evidence = hyp.get("evidence") or []
        hyp_sources = sorted({obs_by_id[e]["source_id"] for e in evidence if e in obs_by_id})
        hypotheses.append({
            **hyp,
            "evidence_count": len(evidence),
            "distinct_sources": len(hyp_sources),
            "source_ids": hyp_sources,
        })

    return {
        "schema": "vrooli.outreach.review-mining-report/v1",
        "project": dataset.get("project"),
        "title": dataset.get("title"),
        "category": dataset.get("category"),
        "for_projects": dataset.get("for_projects") or [],
        "collected_at": dataset.get("collected_at"),
        "method": dataset.get("method"),
        "limits": dataset.get("limits") or [],
        "observation_count": len(observations),
        "source_count": len(source_map),
        "theme_count": len(theme_rows),
        "theme_gap_matrix": theme_rows,
        "sources": source_rows,
        "observations": observations,
        "offer_hypotheses": hypotheses,
        "design_experiments": dataset.get("design_experiments") or [],
        "external_effects": "none",
        "note": "Qualitative public-evidence scan for product/offer hypotheses; not demand proof, market sizing or a statistical survey.",
    }


def render_markdown(report: dict) -> str:
    lines = [
        f"# {report['title']}",
        "",
        f"**Project:** `{report['project']}` · **Collected:** {report['collected_at']} · **For:** {', '.join(report['for_projects'])}",
        f"**Category:** {report['category']}",
        "",
        "**Status:** qualitative public-evidence scan for product-gap and offer hypotheses — not demand proof or a statistical survey. No external contact occurred.",
        "",
        "## Method",
        "",
        report["method"],
        "",
        "## Limits (read before reuse)",
        "",
    ]
    for limit in report["limits"]:
        lines.append(f"- {limit}")
    lines += [
        "",
        "## Gap matrix",
        "",
        "| Theme | Observations | Distinct sources | High/Med/Low | Capability to test | Verification question |",
        "|---|---:|---:|---|---|---|",
    ]
    for row in report["theme_gap_matrix"]:
        conf = row["confidence"]
        conf_txt = f"{conf.get('high',0)}/{conf.get('medium',0)}/{conf.get('low',0)}"
        lines.append(
            f"| {row['label']} (`{row['theme']}`) | {row['observations']} | {row['distinct_sources']} | {conf_txt} | {row['capability']} | {row['verification_question']} |"
        )
    lines += ["", "## Themes and observations", ""]
    obs_by_theme: dict[str, list[dict]] = {}
    for obs in report["observations"]:
        obs_by_theme.setdefault(obs["theme"], []).append(obs)
    source_by_id = {s["id"]: s for s in report["sources"]}
    for row in report["theme_gap_matrix"]:
        lines += [f"### {row['label']} (`{row['theme']}`)", ""]
        lines.append(f"**Implications:** " + " ".join(row["implications"]))
        lines.append("")
        for obs in obs_by_theme.get(row["theme"], []):
            src = source_by_id.get(obs["source_id"], {})
            lines.append(
                f"- **{obs['id']}** ({obs['confidence']} confidence, {obs['evidence_kind']}, source [{obs['source_id']}]({src.get('url','')}) {src.get('date','')}): {obs['paraphrase']} *Workaround:* {obs['workaround']} *Implication:* {obs['implication']}"
            )
        lines.append("")
    lines += [
        "## Offer hypotheses",
        "",
        "| ID | Project | Hypothesis | Evidence | Sources | Status |",
        "|---|---|---|---|---:|---|",
    ]
    for hyp in report["offer_hypotheses"]:
        lines.append(
            f"| {hyp['id']} | {hyp['project']} | {hyp['hypothesis']} | {', '.join(hyp.get('evidence') or [])} | {hyp.get('distinct_sources', 0)} | `{hyp.get('status','')}` |"
        )
    lines += ["", "## What to test next", ""]
    for exp in report["design_experiments"]:
        lines += [
            f"### {exp['id']} — {exp['name']}",
            "",
            f"- **Question:** {exp.get('question','')}",
            f"- **Method:** {exp.get('method','')}",
            f"- **Evidence needed:** {', '.join(exp.get('evidence_needed') or [])}",
            f"- **Status:** `{exp.get('status','proposed')}`",
            "",
        ]
    lines += [
        "## Source table",
        "",
        "| ID | Platform | Date | Title | Observations |",
        "|---|---|---|---|---:|",
    ]
    for s in report["sources"]:
        lines.append(f"| {s['id']} | {s['platform']} | {s['date']} | [{s['title']}]({s['url']}) | {s['observations']} |")
    lines += [
        "",
        "## Boundaries",
        "",
        "- No usernames, full comment copies, emails, login-walled pages or private messages are included.",
        "- A public complaint is a hypothesis source, not demand, conversion or market size.",
        "- Before using a claim publicly, re-check the linked source and the pinned product build.",
        "- Product work and launch decisions remain with the owning line and operator; this report does not authorize outreach, spending or publication.",
        "",
    ]
    return "\n".join(lines)


def render_html(report: dict) -> str:
    def esc(value) -> str:
        return html.escape("" if value is None else str(value))

    rows = []
    for row in report["theme_gap_matrix"]:
        conf = row["confidence"]
        rows.append(
            "<tr>"
            f"<td><strong>{esc(row['label'])}</strong><br><code>{esc(row['theme'])}</code></td>"
            f"<td>{row['observations']}</td><td>{row['distinct_sources']}</td>"
            f"<td>{conf.get('high',0)}/{conf.get('medium',0)}/{conf.get('low',0)}</td>"
            f"<td>{esc(row['capability'])}</td>"
            f"<td>{esc(row['verification_question'])}</td>"
            "</tr>"
        )
    hyp_rows = []
    for hyp in report["offer_hypotheses"]:
        hyp_rows.append(
            "<tr>"
            f"<td>{esc(hyp['id'])}</td><td>{esc(hyp['project'])}</td>"
            f"<td>{esc(hyp['hypothesis'])}</td>"
            f"<td>{esc(', '.join(hyp.get('evidence') or []))}</td>"
            f"<td><code>{esc(hyp.get('status',''))}</code></td>"
            "</tr>"
        )
    exp_items = []
    for exp in report["design_experiments"]:
        exp_items.append(
            f"<li><strong>{esc(exp['id'])} — {esc(exp['name'])}</strong><br>"
            f"<em>Question:</em> {esc(exp.get('question',''))}<br>"
            f"<em>Method:</em> {esc(exp.get('method',''))}<br>"
            f"<em>Evidence needed:</em> {esc(', '.join(exp.get('evidence_needed') or []))}</li>"
        )
    source_rows = []
    for s in report["sources"]:
        source_rows.append(
            f"<tr><td>{esc(s['id'])}</td><td>{esc(s['platform'])}</td><td>{esc(s['date'])}</td>"
            f"<td><a href=\"{esc(s['url'])}\" rel=\"noopener noreferrer\">{esc(s['title'])}</a></td>"
            f"<td>{s['observations']}</td></tr>"
        )
    return f"""<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>{esc(report['title'])}</title>
<style>
  :root {{ --ink:#17231f; --muted:#5c6b64; --line:#dbe4df; --soft:#f4f8f6; --accent:#126b4b; --warn:#fff4dd; }}
  body {{ font:16px/1.55 system-ui, sans-serif; color:var(--ink); max-width:1000px; margin:34px auto; padding:0 20px; }}
  h1 {{ line-height:1.15; }} h2 {{ margin-top:2em; border-bottom:1px solid var(--line); padding-bottom:.25em; font-size:1.15rem; }}
  table {{ border-collapse:collapse; width:100%; font-size:.88rem; margin:12px 0; }}
  th,td {{ text-align:left; vertical-align:top; padding:7px 9px; border-bottom:1px solid var(--line); }}
  th {{ background:var(--soft); font-size:12px; text-transform:uppercase; letter-spacing:.04em; color:var(--muted); }}
  aside {{ background:var(--warn); border-left:4px solid #a76800; padding:12px 15px; margin:16px 0; }}
  code {{ font-size:.88em; background:var(--soft); padding:1px 4px; border-radius:3px; }}
  .meta {{ color:var(--muted); font-size:13px; }}
  li {{ margin:.5em 0; }}
</style>
<main>
  <p class="meta">Prepared review-mining report · qualitative public evidence · not demand proof</p>
  <h1>{esc(report['title'])}</h1>
  <p class="meta"><strong>Project:</strong> {esc(report['project'])} · <strong>Collected:</strong> {esc(report['collected_at'])} · <strong>For:</strong> {esc(', '.join(report['for_projects']))}</p>
  <aside><strong>Read the limits first.</strong> {esc(' '.join(report['limits']))}</aside>
  <h2>Method</h2><p>{esc(report['method'])}</p>
  <h2>Gap matrix</h2>
  <table><thead><tr><th>Theme</th><th>Obs</th><th>Sources</th><th>H/M/L</th><th>Capability to test</th><th>Verification question</th></tr></thead>
  <tbody>{''.join(rows)}</tbody></table>
  <h2>Offer hypotheses</h2>
  <table><thead><tr><th>ID</th><th>Project</th><th>Hypothesis</th><th>Evidence</th><th>Status</th></tr></thead>
  <tbody>{''.join(hyp_rows)}</tbody></table>
  <h2>What to test next</h2><ul>{''.join(exp_items)}</ul>
  <h2>Sources</h2>
  <table><thead><tr><th>ID</th><th>Platform</th><th>Date</th><th>Title</th><th>Obs</th></tr></thead>
  <tbody>{''.join(source_rows)}</tbody></table>
  <p class="meta">No usernames, full comment copies, emails or login-walled pages are stored. Re-check linked sources and the pinned product build before public reuse. This report does not authorize outreach, spending or publication.</p>
</main>
</html>
"""


def build_project(path: Path, out_dir: Path | None = None) -> dict:
    dataset = load_dataset(path)
    report = build_report(dataset, path=path)
    out = out_dir or path.parent
    out.mkdir(parents=True, exist_ok=True)
    (out / "report.md").write_text(render_markdown(report))
    (out / "report.json").write_text(json.dumps(report, indent=2, ensure_ascii=False) + "\n")
    (out / "index.html").write_text(render_html(report))
    return {"out_dir": str(out), "observation_count": report["observation_count"],
            "source_count": report["source_count"], "theme_count": report["theme_count"]}
