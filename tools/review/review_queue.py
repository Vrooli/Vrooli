#!/usr/bin/env python3
"""Render the operator's whole portfolio as one unified review desk (a self-contained HTML page).

Reads [`review_reader.build_portfolio`](review_reader.py) — every operator-reviewable deliverable across every studio,
with its number and what is still open — and writes one page that shows each deliverable type in its own way: a book or
cover shows its art, a film shows a play tile, a page shows a link, prose shows its opening lines. Search, kind filter,
sort and an "only open" toggle are inline; nothing loads from the network.

Usage:
  python3 tools/review/review_queue.py [--runtime-home ~/.vrooli] [--out review-desk.html] [--kind copy]... [--no-embed]
"""
from __future__ import annotations

import argparse
import base64
import html
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import review_reader  # noqa: E402

BASIS_LABEL = {"operator": "you", "critic": "AI critic", "check": "check"}
IMAGE_EXT = {".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".webp": "image/webp",
             ".gif": "image/gif", ".avif": "image/avif", ".svg": "image/svg+xml"}
VIDEO_EXT = {".mp4", ".webm", ".mov"}
TEXT_EXT = {".md", ".txt", ".markdown"}
# Kinds whose card leads with an image when the primary or preview file is one.
IMAGE_KINDS = {"cover", "cover-set", "illustration", "image", "postcard", "book-page", "ux-preview", "image-set"}
VIDEO_KINDS = {"film", "video", "animatic"}
TEXT_KINDS = {"copy", "proposal-register", "offer", "documentation", "strategy-memo", "strategy"}
# A pleasant order for the desk; unknown kinds sort after these, alphabetically.
KIND_ORDER = ["book", "cover", "cover-set", "workbook", "illustration", "book-page", "film", "video", "animatic",
              "landing-page", "prototype", "ux-preview", "walkthrough", "copy", "proposal-register", "offer",
              "documentation", "image", "postcard", "demo", "packet", "private-packet", "review-document", "strategy",
              "review-set", "sample-set"]

_EMBED_BUDGET = [0]  # mutable remaining bytes for inline previews


def _chip(value: dict | None) -> str:
    if not value or value.get("n") is None:
        return '<span class="num none">unscored</span>'
    basis = value.get("basis") or "none"
    label = BASIS_LABEL.get(basis, basis)
    provisional = "" if value.get("confident") else " · provisional"
    return f'<span class="num {html.escape(basis)}">{value["n"]}/10 · {html.escape(label)}{provisional}</span>'


def _read_text(path: Path, limit: int) -> str:
    try:
        return path.read_text(encoding="utf-8", errors="replace")[:limit]
    except OSError:
        return ""


def _preview(kind: str, path: Path | None, preview: Path | None, embed: bool) -> str:
    """A type-appropriate preview tile: art inline, a play/link tile, or the opening lines of prose."""
    candidate = preview if (preview and preview.is_file()) else (path if (path and path.is_file()) else None)
    if candidate is None:
        return '<div class="tile empty">no file</div>'
    ext = candidate.suffix.lower()
    if kind in VIDEO_KINDS or ext in VIDEO_EXT:
        return f'<a class="tile video" href="{html.escape(candidate.as_uri())}" target="_blank" rel="noreferrer"><span class="play" aria-hidden="true">▶</span><span>Open film</span></a>'
    if ext in IMAGE_EXT:
        if embed and _EMBED_BUDGET[0] > 0 and candidate.stat().st_size <= 1_500_000:
            data = candidate.read_bytes()
            _EMBED_BUDGET[0] -= len(data)
            mime = IMAGE_EXT[ext]
            return f'<div class="tile art"><img alt="{html.escape(candidate.name)}" loading="lazy" src="data:{mime};base64,{base64.b64encode(data).decode()}"></div>'
        return f'<a class="tile art link" href="{html.escape(candidate.as_uri())}" target="_blank" rel="noreferrer"><span>Open image</span></a>'
    if kind in TEXT_KINDS or ext in TEXT_EXT:
        text = _read_text(candidate, 420).strip()
        return f'<blockquote class="tile prose">{html.escape(text[:420])}{"…" if len(text) >= 420 else ""}</blockquote>'
    icon = "📄" if ext == ".pdf" else ("🖥" if ext in {".html", ".htm"} else "📎")
    label = "Open PDF" if ext == ".pdf" else ("Open page" if ext in {".html", ".htm"} else f"Open {ext.lstrip('.') or 'file'}")
    return f'<a class="tile link" href="{html.escape(candidate.as_uri())}" target="_blank" rel="noreferrer"><span class="glyph" aria-hidden="true">{icon}</span><span>{html.escape(label)}</span></a>'


def _card(item: dict, embed: bool) -> str:
    number = item.get("number") or {}
    confident = bool(number.get("confident"))
    open_rows = "".join(
        f'<li data-severity="{html.escape(row["severity"])}">{html.escape(row["finding"])}'
        f'<span class="of-meta"> · {html.escape(row.get("owner") or "unrouted")}</span></li>'
        for row in item["open"]
    )
    path = Path(item["artifact_path"]) if item.get("artifact_path") else None
    preview = Path(item["preview_path"]) if item.get("preview_path") else None
    search = " ".join(str(item.get(key) or "") for key in ("title", "summary", "deliverable_id", "kind", "line", "owner")).lower()
    return (
        f'<article class="card" data-kind="{html.escape(item["kind"] or "")}" data-open="{"1" if item["open"] else "0"}"'
        f' data-confidence="{"1" if confident else "0"}" data-at="{html.escape(item.get("at") or "")}"'
        f' data-name="{html.escape((item.get("title") or item["deliverable_id"]).lower())}" data-search="{html.escape(search)}">'
        f'{_preview(item["kind"] or "", path, preview, embed)}'
        f'<div class="card-body">'
        f'<div class="card-head"><h3>{html.escape(item.get("title") or item["deliverable_id"])}</h3>{_chip(item.get("number"))}</div>'
        f'<div class="card-meta">{html.escape(item["kind"] or "")} · <span class="mono">{html.escape(item["deliverable_id"])}@{html.escape(item["version"])}</span>'
        f'{" · line " + html.escape(item["line"]) if item.get("line") else ""}</div>'
        f'<p class="card-summary">{html.escape(item.get("summary") or "")}</p>'
        f'{"<ul class=findings>" + open_rows + "</ul>" if open_rows else ""}'
        f'<div class="card-owner">{html.escape(item["owner"])}</div>'
        f'</div></article>'
    )


def _kind_rank(kind: str) -> tuple[int, str]:
    return (KIND_ORDER.index(kind), "") if kind in KIND_ORDER else (len(KIND_ORDER), kind)


STYLE = """
:root{color-scheme:light dark;--bg:#f6f6f4;--fg:#1b1d21;--mut:#6b7076;--card:#fff;--line:#e2e2dd;--accent:#2c46e0}
@media (prefers-color-scheme:dark){:root{--bg:#16181c;--fg:#eceef1;--mut:#9aa0a8;--card:#1f2228;--line:#33373d}}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--fg);font:15px/1.55 system-ui,-apple-system,Segoe UI,Roboto,sans-serif}
.wrap{max-width:1200px;margin:0 auto;padding:28px 20px 60px}
h1{font-size:1.6rem;margin:0 0 4px}
.sub{color:var(--mut);font-size:.9rem;margin:0}
.mono{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:.85em}
.toolbar{position:sticky;top:0;z-index:5;display:flex;flex-wrap:wrap;gap:10px;align-items:center;background:var(--bg);padding:14px 0;border-bottom:1px solid var(--line);margin-bottom:8px}
.toolbar input[type=search],.toolbar select{font:inherit;padding:7px 10px;border:1px solid var(--line);border-radius:9px;background:var(--card);color:var(--fg)}
.toolbar input[type=search]{min-width:240px;flex:1}
.chip-toggle{display:inline-flex;align-items:center;gap:6px;font-size:.9rem;color:var(--mut)}
section.kind{margin:26px 0 0}
section.kind>h2{font-size:1.05rem;margin:0 0 12px;text-transform:capitalize;letter-spacing:.01em}
section.kind>h2 .count{font-weight:400;color:var(--mut);font-size:.85rem;margin-left:8px}
.grid{display:grid;gap:16px;grid-template-columns:repeat(auto-fill,minmax(280px,1fr))}
.card{display:flex;flex-direction:column;background:var(--card);border:1px solid var(--line);border-radius:14px;overflow:hidden;box-shadow:0 1px 2px rgba(0,0,0,.04)}
.tile{aspect-ratio:16/10;display:flex;align-items:center;justify-content:center;background:#0000;border-bottom:1px solid var(--line);overflow:hidden;text-decoration:none;color:var(--fg)}
.tile.art img{width:100%;height:100%;object-fit:cover}
.tile.empty,.tile.link,.tile.video{flex-direction:column;gap:6px;background:linear-gradient(135deg,#00000008,#00000002);color:var(--mut);font-size:.9rem}
.tile .play{font-size:1.6rem;color:var(--accent)}
.tile .glyph{font-size:1.6rem}
.tile.prose{display:block;aspect-ratio:auto;max-height:150px;overflow:hidden;padding:12px 14px;margin:0;font-size:.86rem;color:var(--mut);background:linear-gradient(180deg,#00000000,#00000006)}
.tile.prose::before{content:'“'}
.card-body{padding:12px 14px 14px;display:flex;flex-direction:column;gap:6px}
.card-head{display:flex;justify-content:space-between;gap:10px;align-items:baseline}
.card-head h3{font-size:.98rem;margin:0;line-height:1.3}
.card-meta{color:var(--mut);font-size:.78rem}
.card-summary{margin:2px 0 0;font-size:.86rem;color:var(--fg)}
.num{font-variant-numeric:tabular-nums;font-size:.76rem;padding:.12rem .45rem;border-radius:7px;background:#8881;white-space:nowrap}
.num.operator{background:#2a7d2a2e}.num.critic{background:#2c46e02e}.num.check{background:#9d8a2a2e}.num.none{color:var(--mut)}
ul.findings{list-style:none;padding:0;margin:6px 0 0;display:grid;gap:3px;font-size:.8rem}
ul.findings li[data-severity=high]{color:#c8342b}ul.findings li[data-severity=medium]{color:#9a7a00}
.of-meta{color:var(--mut)}
.card-owner{color:var(--mut);font-size:.74rem;margin-top:4px;word-break:break-all}
.hidden{display:none!important}
.empty-note{color:var(--mut);padding:30px 0}
"""

SCRIPT = """
(function(){
  var q=document.getElementById('q'), k=document.getElementById('kindf'), s=document.getElementById('sort'), o=document.getElementById('onlyopen');
  function apply(){
    var needle=(q.value||'').toLowerCase(), kind=k.value, open=o.checked, cards=[].slice.call(document.querySelectorAll('.card'));
    cards.forEach(function(c){
      var ok=true;
      if(needle && (c.dataset.search||'').indexOf(needle)===-1) ok=false;
      if(kind && c.dataset.kind!==kind) ok=false;
      if(open && c.dataset.open!=='1') ok=false;
      c.classList.toggle('hidden',!ok);
    });
    [].slice.call(document.querySelectorAll('section.kind')).forEach(function(sec){
      var visible=sec.querySelectorAll('.card:not(.hidden)').length;
      sec.classList.toggle('hidden',visible===0);
      var c=sec.querySelector('.count'); if(c) c.textContent='('+visible+')';
    });
  }
  function sort(){
    var mode=s.value;
    [].slice.call(document.querySelectorAll('section.kind')).forEach(function(sec){
      var grid=sec.querySelector('.grid'); if(!grid) return;
      var cards=[].slice.call(grid.children);
      cards.sort(function(a,b){
        if(mode==='name') return (a.dataset.name||'').localeCompare(b.dataset.name||'');
        if(mode==='open') return (b.dataset.open||'').localeCompare(a.dataset.open||'')||((b.dataset.at||'').localeCompare(a.dataset.at||''));
        return (b.dataset.at||'').localeCompare(a.dataset.at||'');
      });
      cards.forEach(function(c){grid.appendChild(c);});
    });
  }
  [q,k,o].forEach(function(el){if(el) el.addEventListener('input',apply);});
  if(k) k.addEventListener('change',apply);
  if(o) o.addEventListener('change',apply);
  if(s) s.addEventListener('change',function(){sort();apply();});
})();
"""


def render(payload: dict, embed: bool = True) -> str:
    _EMBED_BUDGET[0] = 40 * 1024 * 1024 if embed else 0
    items = sorted(payload["items"], key=lambda item: (item["kind"] or "", item.get("at") or ""), reverse=False)
    by_kind: dict[str, list[dict]] = {}
    for item in items:
        by_kind.setdefault(item["kind"] or "other", []).append(item)
    kinds = sorted(by_kind, key=_kind_rank)
    open_total = sum(1 for item in payload["items"] if item["open"])
    sections = []
    for kind in kinds:
        group = by_kind[kind]
        rows = "".join(_card(item, embed) for item in group)
        opened = sum(1 for item in group if item["open"])
        sections.append(
            f'<section class="kind" data-kind="{html.escape(kind)}"><h2>{html.escape(kind)} '
            f'<span class="count">({len(group)})</span>'
            f'<span class="count"> · {opened} with something open</span></h2>'
            f'<div class="grid">{rows}</div></section>'
        )
    kind_options = "".join(f'<option value="{html.escape(kind)}">{html.escape(kind)} ({len(by_kind[kind])})</option>' for kind in kinds)
    return (
        "<!doctype html><html lang=en><head><meta charset=utf-8>"
        "<meta name=viewport content='width=device-width,initial-scale=1'>"
        "<title>Review desk</title><style>" + STYLE + "</style></head><body><div class=wrap>"
        "<h1>Review desk</h1>"
        f"<p class=sub>{payload['count']} reviewable deliverables · {open_total} with something open · "
        f"{html.escape(str(payload['scope']))} · generated {html.escape(payload['generated_at'])}</p>"
        '<div class=toolbar>'
        '<input id=q type=search placeholder="Search title, id or owner…" aria-label="Search deliverables">'
        f'<select id=kindf aria-label="Filter by kind"><option value="">All kinds</option>{kind_options}</select>'
        '<select id=sort aria-label="Sort"><option value=recent>Recent first</option><option value=name>Name</option><option value=open>Open first</option></select>'
        '<label class=chip-toggle><input id=onlyopen type=checkbox> Only with something open</label>'
        '</div>'
        + "".join(sections) +
        f'<script>{SCRIPT}</script></div></body></html>'
    )


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--runtime-home", type=Path, default=Path.home() / ".vrooli")
    parser.add_argument("--out", type=Path, help="write here (default stdout)")
    parser.add_argument("--kind", action="append", help="only this deliverable kind (repeatable)")
    parser.add_argument("--no-embed", action="store_true", help="link previews instead of inlining images")
    args = parser.parse_args(argv)
    payload = review_reader.build_portfolio(args.runtime_home, kinds=args.kind)
    page = render(payload, embed=not args.no_embed)
    if args.out:
        args.out.write_text(page, encoding="utf-8")
        print(f"wrote {args.out} · {payload['count']} items")
    else:
        print(page)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
