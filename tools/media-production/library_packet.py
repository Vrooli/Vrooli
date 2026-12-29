#!/usr/bin/env python3
"""Generate a standalone 'Library references & commissioning' packet.

Reads the live Video Studio API and renders, for every format, style, production
kit and capability, its reference evidence (works attached and their best
operator rating) plus a ready-to-hand commission brief for anything with no
reference. Canonical state stays in Video Studio / Asset Studio; this is a
temporary presentation layer like the review packet.

Usage:
    python3 tools/media-production/library_packet.py --out artifacts/video-library-references
"""
from __future__ import annotations

import argparse
import html
import json
import os
import urllib.parse
import urllib.request
from pathlib import Path
from typing import Any

KINDS = [
    ("format", "Formats", "The job + hook + beat structure a film is built from."),
    ("style", "Styles", "A fixed code-drawn visual grammar."),
    ("kit", "Production kits", "The environment for a class of film."),
    ("caption", "Caption kits", "A caption/overlay/title grammar (word-rise, fast-chunk-pop, broadcast-subtitle...)."),
    ("capability", "Capabilities", "A production concern and its routes."),
]


def get_json(api: str, path: str) -> Any:
    request = urllib.request.Request(api.rstrip("/") + path, headers={"Accept": "application/json"})
    with urllib.request.urlopen(request, timeout=60) as response:
        return json.loads(response.read().decode("utf-8"))


def esc(value: Any) -> str:
    return html.escape(str(value if value is not None else ""))


def build(api: str, out: Path, title: str) -> Path:
    if out.suffix.lower() == ".html":
        out = out.parent
    out.mkdir(parents=True, exist_ok=True)

    coverage: dict[str, Any] = {}
    prompts: dict[str, str] = {}
    for kind, _, _ in KINDS:
        data = get_json(api, f"/api/v1/library/coverage?kind={kind}")
        coverage[kind] = data
        for item in data.get("items", []):
            if item.get("has_reference"):
                continue
            try:
                p = get_json(api, f"/api/v1/library/prompt?kind={kind}&id={urllib.parse.quote(item['item_id'])}")
                prompts[f"{kind}:{item['item_id']}"] = p.get("prompt", "")
            except Exception:  # noqa: BLE001
                prompts[f"{kind}:{item['item_id']}"] = ""

    sections_html = []
    nav = []
    for kind, label, blurb in KINDS:
        data = coverage[kind]
        summary = data.get("summary", {})
        nav.append(f"<a href='#{kind}'>{esc(label)} <span class='muted'>{summary.get('with_reference', 0)}/{summary.get('items', 0)}</span></a>")
        rows = []
        # missing first, then by rating
        items = sorted(data.get("items", []), key=lambda i: (i.get("has_reference"), -(i.get("best_rating") or 0), i.get("item_id", "")))
        for item in items:
            key = f"{kind}:{item['item_id']}"
            refs = item.get("reference_works", [])
            ref_html = "".join(
                f"<span class='ref {'rated' if r.get('rated_versions') else ''}'>{esc(r.get('title'))}"
                f"{' <b>★%s</b>' % ('%.1f' % r['best_rating']) if r.get('best_rating') else ''}"
                f" <span class='muted'>{esc(r.get('source'))}</span></span>"
                for r in refs[:8]
            ) or "<span class='none'>none</span>"
            badge = (
                f"<span class='badge good'>{item.get('references', 0)} ref · best {('%.1f' % (item.get('best_rating') or 0))}</span>"
                if item.get("has_reference")
                else "<span class='badge bad'>no reference</span>"
            )
            prompt = prompts.get(key, "")
            prompt_html = (
                f"<details><summary>Commission brief</summary><textarea readonly rows='6'>{esc(prompt)}</textarea>"
                f"<button onclick=\"copyBrief(this)\">Copy brief</button></details>"
                if prompt else ""
            )
            rows.append(
                f"<article class='card' data-search='{esc((item.get('item_id') or '') + ' ' + (item.get('name') or ''))}'>"
                f"<div class='row'><code>{esc(item.get('item_id'))}</code>{badge}</div>"
                f"<h3>{esc(item.get('name'))}</h3>"
                f"<p class='muted'>{esc(item.get('category'))}</p>"
                f"<div class='refs'>{ref_html}</div>{prompt_html}</article>"
            )
        sections_html.append(
            f"<section id='{kind}'><h2>{esc(label)} <span class='muted'>"
            f"{summary.get('with_reference', 0)} with reference · {summary.get('rated', 0)} rated · "
            f"{summary.get('missing', 0)} missing</span></h2><p class='muted'>{esc(blurb)}</p>"
            f"<div class='grid'>{''.join(rows)}</div></section>"
        )

    doc = f"""<!doctype html><html lang=en><head><meta charset=utf-8><title>{esc(title)}</title>
<meta name=viewport content="width=device-width,initial-scale=1">
<style>
:root{{--bg:#0b1219;--panel:#111c27;--line:#22303f;--text:#dfe9f3;--muted:#8ea3b8;--accent:#58c4dd;--good:#83c167;--bad:#e5704d}}
*{{box-sizing:border-box}}body{{margin:0;background:var(--bg);color:var(--text);font:14px/1.5 Inter,system-ui,sans-serif}}
header{{padding:28px 32px 10px}}h1{{margin:0 0 6px;font-size:24px}}h2{{margin:0 0 4px}}h3{{margin:2px 0 2px;font-size:15px}}
.muted{{color:var(--muted);font-size:12.5px}}nav{{display:flex;gap:16px;flex-wrap:wrap;padding:8px 32px}}nav a{{color:var(--accent);text-decoration:none;font-size:13px}}
main{{padding:8px 32px 60px}}section{{margin:22px 0}}code{{color:#c3d3e5;font-size:12px}}
.grid{{display:grid;grid-template-columns:repeat(auto-fill,minmax(320px,1fr));gap:12px;margin-top:10px}}
.card{{background:var(--panel);border:1px solid var(--line);border-radius:10px;padding:12px}}
.row{{display:flex;justify-content:space-between;align-items:center;gap:8px;flex-wrap:wrap}}
.badge{{font-size:11px;padding:2px 8px;border-radius:999px;border:1px solid var(--line)}}.badge.good{{color:var(--good)}}.badge.bad{{color:var(--bad)}}
.refs{{display:flex;flex-wrap:wrap;gap:6px;margin:6px 0}}
.ref{{font-size:11px;background:#0e1720;border:1px solid var(--line);border-radius:6px;padding:2px 7px}}.ref.rated{{border-color:var(--good)}}
.none{{color:var(--muted);font-size:11px}}
details{{margin-top:8px}}summary{{cursor:pointer;color:var(--accent);font-size:12.5px}}
textarea{{width:100%;margin-top:6px;background:#0e1720;color:var(--text);border:1px solid var(--line);border-radius:8px;padding:8px;font:12px/1.4 ui-monospace,monospace}}
button{{margin-top:6px;background:var(--accent);color:#05121a;border:0;border-radius:8px;padding:6px 12px;cursor:pointer;font-weight:600}}
footer{{padding:20px 32px 60px;color:var(--muted);font-size:12.5px}}
</style></head><body>
<header><h1>{esc(title)}</h1>
<p class="muted">Every library item, its reference evidence and its best operator rating. Items with no reference carry a ready-to-hand commission brief. Reference ratings are exact-version operator reviews; findings attached to an item's shared entity route back to its owner.</p></header>
<nav>{''.join(nav)}</nav>
<main>{''.join(sections_html)}</main>
<footer>Canonical state (works, versions, reviews, references, ratings) lives in the Video Studio scenario. Regenerate with <code>python3 tools/media-production/library_packet.py --out artifacts/video-library-references</code>.</footer>
<script>
function copyBrief(btn){{const ta=btn.previousElementSibling;ta.select();navigator.clipboard.writeText(ta.value);btn.textContent="Copied";setTimeout(()=>btn.textContent="Copy brief",1200);}}
</script></body></html>"""
    out.joinpath("index.html").write_text(doc, encoding="utf-8")
    return out / "index.html"


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--api", default=os.environ.get("VIDEO_STUDIO_API_URL", "http://127.0.0.1:19541"))
    parser.add_argument("--out", default="artifacts/video-library-references")
    parser.add_argument("--title", default="Video Studio · Library references & commissioning")
    args = parser.parse_args()
    target = build(args.api, Path(args.out), args.title)
    print(f"wrote {target}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
