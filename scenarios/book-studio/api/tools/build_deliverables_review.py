#!/usr/bin/env python3
"""Legacy offline export helper for retained book deliverables.

Book Studio's live review surface is the project-owned `/review` workspace
(production snapshots, whole-book reader, structured findings and propagation).
This script can still build a self-contained HTML snapshot/export of the proof
library cache and catalog when an offline fallback is needed; feedback JSON
exported from it imports into the durable quality ledger through
``python3 -m book_studio.quality import-review``.
"""
from __future__ import annotations

import argparse
import base64
import html
import io
import json
import re
from datetime import date
from pathlib import Path
from typing import Any

from PIL import Image

REPO_ROOT = Path(__file__).resolve().parents[4]
PROOF_CACHE_DEFAULT = Path.home() / ".vrooli" / "cache" / "vrooli" / "book-studio" / "proofs"
CATALOG_DEFAULT = REPO_ROOT / "scenarios" / "book-studio" / "docs" / "library" / "catalog.json"
INTERACTIVE_SOURCES_DEFAULT = REPO_ROOT / "scenarios" / "book-studio" / "api" / "tools" / "interactive_review_sources.json"
NEW_PROOF_IDS = {
    "b2adb8acb67c4ed515a281254291b1775447bd7bb74eebe2dea108705732721d",
    "9ca1603b9d4d4467bcda101743c6cac6722160c0c5558aabcc16b45d306be879",
    "b6fc0e699bf66682bb0710596173bb6ef93fae9e6139f019498d17e25a1e3406",
    "e5e307cbd6d7d8d4fb19346cf915a299165f71f8c1e365894048c9e9a860cf8c",
}
TEMPLATE_NOTES = {
    "picture-book": "Picture book: check cover directions at thumbnail size, full-spread art rhythm, text/art separation and quiet zones.",
    "board-book": "Board book: check 7x7 simplicity, alternating art/paper page turns, short text and cover legibility.",
    "exercise-workbook": "Exercise workbook: check lesson/review/puzzle/answer rhythm, writing space, typography, diagrams and answer-key usability.",
    "novel": "Literary novel: check title page, chapter openers, scene breaks, line length, plate placement, back matter and ending.",
    "illustrated-nonfiction": "Illustrated nonfiction: check landmark claim scale, hero/map spreads, diagram legibility, glossary/reference pages and source honesty.",
}


def data_uri(path: Path, *, max_width: int | None = None, max_height: int | None = None, quality: int = 82) -> str | None:
    if not path.is_file():
        return None
    with Image.open(path) as source:
        image = source.convert("RGB")
        if max_width or max_height:
            image.thumbnail((max_width or 100000, max_height or 100000), Image.Resampling.LANCZOS)
        buffer = io.BytesIO()
        image.save(buffer, format="WEBP", quality=quality, method=4)
    return "data:image/webp;base64," + base64.b64encode(buffer.getvalue()).decode("ascii")


def esc(value: Any) -> str:
    return html.escape("" if value is None else str(value), quote=True)


def bytes_label(value: Any) -> str:
    if not isinstance(value, (int, float)):
        return "—"
    size = float(value)
    for unit in ("B", "KB", "MB", "GB"):
        if size < 1024 or unit == "GB":
            return f"{size:.1f} {unit}" if unit != "B" else f"{int(size)} B"
        size /= 1024
    return "—"


def file_link(path: Path, label: str) -> str:
    if not path.is_file():
        return ""
    return (
        f'<a class="file-link" href="{esc(path.resolve().as_uri())}" target="_blank" rel="noopener">'
        f"{esc(label)}</a>"
    )


def proof_links(edition_dir: Path, proof: dict[str, Any]) -> str:
    links: list[str] = []
    for name, label in (("interior.pdf", "Interior PDF"), ("interior.epub", "Interior EPUB"),
                        ("proof-audit.json", "Proof audit JSON"), ("BOOK-PROOF.md", "Proof notes")):
        links.append(file_link(edition_dir / name, label))
    for cover in proof.get("covers") or []:
        style = cover.get("style_name") or cover.get("style_id") or cover.get("name")
        pdf = cover.get("pdf_asset")
        if pdf:
            links.append(file_link(proof_cache_root_for(proof) / "assets" / pdf, f"Cover PDF — {style}"))
    return " ".join(link for link in links if link)


def proof_cache_root_for(proof: dict[str, Any]) -> Path:
    return Path(proof["_cache_dir"])


def resolve_review_path(raw: str, base: Path = REPO_ROOT) -> Path:
    path = Path(str(raw)).expanduser()
    return path if path.is_absolute() else (base / path)


def _interactive_links(links: list[tuple[str, Path]]) -> str:
    return " ".join(
        link for label, path in links
        if (link := file_link(path, label))
    )


def _preview_grid(previews: list[tuple[Path, str]]) -> str:
    figures = []
    for path, label in previews:
        if not path.is_file():
            continue
        uri = data_uri(path, max_width=620, max_height=700, quality=78)
        if not uri:
            continue
        figures.append(
            f'<figure class="interactive-preview"><button class="media-button" type="button" data-lightbox '
            f'data-lightbox-src="{uri}" data-lightbox-label="{esc(label)}">'
            f'<img src="{uri}" alt="{esc(label)}" loading="lazy"></button>'
            f'<figcaption>{esc(label)}</figcaption></figure>'
        )
    return f'<div class="interactive-previews">{"".join(figures)}</div>' if figures else ""


def interactive_feedback_block(interactive_id: str) -> str:
    return f'''<section class="feedback-block" data-feedback="interactive" data-interactive-id="{esc(interactive_id)}">
    <h3>Your feedback on this interactive edition</h3>
    <div class="feedback-grid">
      <label>Decision
        <select data-interactive-field="decision">
          <option value="">Not decided</option>
          <option value="keep">Keep</option>
          <option value="revise">Revise</option>
          <option value="reject">Reject</option>
          <option value="discuss">Needs discussion</option>
        </select>
      </label>
      <label>Score (0–10)
        <select data-interactive-field="rating">
          <option value="">Not scored</option>
          {''.join(f'<option value="{score}">{score}</option>' for score in range(11))}
        </select>
      </label>
    </div>
    <label>Worst defects / direction (name the exact edition/variant above)
      <textarea data-interactive-field="notes" rows="3" placeholder="What should change before this interactive edition is acceptable?"></textarea>
    </label>
  </section>'''


def build_interactive_section(store_dir: Path, catalog: dict[str, Any], registry: dict[str, Any]) -> tuple[str, int]:
    cards: list[str] = []
    for book in catalog.get("books") or []:
        for edition in book.get("editions") or []:
            edition_dir = store_dir / edition["edition_id"]
            manifest_path = edition_dir / ".edition.json"
            if not manifest_path.is_file():
                continue
            try:
                manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
            except (OSError, json.JSONDecodeError):
                continue
            meta = manifest.get("interactive")
            files = manifest.get("files") or {}
            if not isinstance(meta, dict) and "interactive.html" not in files:
                continue
            files = manifest.get("files") or {}
            variant = (meta or {}).get("variant") or {}
            variant_label = variant.get("label") or variant.get("slug") or "Interactive"
            lesson_title = (meta or {}).get("lesson_title") or manifest.get("book") or "Interactive edition"
            style_id = (meta or {}).get("style_id") or "interactive"
            layout = (meta or {}).get("layout") or "staged"
            audit_ok = (meta or {}).get("audit_passed", True)
            browser_ok = (meta or {}).get("browser_checks_passed", True)
            badges = [
                f'<span class="badge badge-new">Retained this round</span>',
                f'<span class="badge">interactive-lesson</span>',
                f'<span class="badge">{esc(layout)}</span>',
                f'<span class="badge">{esc(style_id)}</span>',
                f'<span class="badge">{esc(variant_label)}</span>',
                f'<span class="badge">v{esc(edition.get("version") or manifest.get("version") or "—")}</span>',
                f'<span class="audit-badge {"audit-pass" if audit_ok else "audit-fail"}">Structure {"PASS" if audit_ok else "FAIL"}</span>',
                f'<span class="audit-badge {"audit-pass" if browser_ok is not False else "audit-fail"}">Browser {"PASS" if browser_ok is not False else "FAIL"}</span>',
            ]
            links = _interactive_links([
                ("Open playable interactive HTML", edition_dir / "interactive.html"),
                ("Print companion PDF", edition_dir / "interior.pdf"),
                ("Companion EPUB", edition_dir / "interior.epub"),
                ("Interactive manifest JSON", edition_dir / "interactive-manifest.json"),
            ])
            previews = _preview_grid([
                (edition_dir / "phone.png", f"{lesson_title} — phone view"),
                (edition_dir / "keys.png", f"{lesson_title} — answer/model page"),
                (edition_dir / "print-proof.png", f"{lesson_title} — print companion pages"),
            ])
            limits = []
            manifest_detail = edition_dir / "interactive-manifest.json"
            if manifest_detail.is_file():
                try:
                    limits = json.loads(manifest_detail.read_text(encoding="utf-8")).get("limits") or []
                except (OSError, json.JSONDecodeError):
                    limits = []
            limit_html = "".join(f"<li>{esc(item)}</li>" for item in limits)
            cards.append(f'''<article class="interactive-card" data-interactive-id="{esc(edition["edition_id"])}" data-interactive-title="{esc(lesson_title)} — {esc(variant_label)}" data-interactive-kind="retained">
  <header class="card-head">
    <div>
      <p class="eyebrow">Retained interactive / web edition</p>
      <h3>{esc(lesson_title)} <span class="muted">· {esc(variant_label)}</span></h3>
      <p class="muted small">{esc(book.get("title"))} · {esc(meta.get("lesson_slug") if isinstance(meta, dict) else "")}</p>
      <div class="badge-row">{"".join(badges)}</div>
    </div>
    <div class="hash-box"><span class="muted small">Exact edition ID</span><code class="selectable">{esc(edition["edition_id"])}</code></div>
  </header>
  <p class="context-note">Project-owned edition in the Book Studio store. The web edition is self-contained offline HTML; the print PDF and EPUB are derived from the same lesson JSON and style (no second authoring pass).</p>
  {previews}
  <div class="link-row">{links}</div>
  <details class="interactive-details"><summary>Limits, provenance and exact path</summary>
    <p class="small">{esc(manifest.get("notes") or "")}</p>
    {f'<ul class="capability-list">{limit_html}</ul>' if limit_html else ''}
    <p class="path-line mono selectable">{esc(edition_dir)}</p>
  </details>
  {interactive_feedback_block(edition["edition_id"])}
</article>''')
    for item in registry.get("recovered") or []:
        item_id = str(item.get("id"))
        title = str(item.get("title") or item_id)
        previews = []
        for key in ("preview", "preview_secondary"):
            if item.get(key):
                previews.append((resolve_review_path(item[key]), f"{title} — {'preview' if key == 'preview' else 'detail'}"))
        links = _interactive_links([(str(link.get("label")), resolve_review_path(link.get("path"))) for link in item.get("links") or []])
        cards.append(f'''<article class="interactive-card" data-interactive-id="{esc(item_id)}" data-interactive-title="{esc(title)}" data-interactive-kind="recovered">
  <header class="card-head">
    <div>
      <p class="eyebrow">Recovered earlier proof · provenance</p>
      <h3>{esc(title)}</h3>
      <p class="muted small">{esc(item.get("subtitle") or "")}</p>
      <div class="badge-row"><span class="badge badge-latest">Recovered</span><span class="badge">source: output/portfolio-2026-12-08/books</span></div>
    </div>
    <div class="hash-box"><span class="muted small">Registry id</span><code class="selectable">{esc(item_id)}</code></div>
  </header>
  <p class="context-note">{esc(item.get("status") or "")} · source: <span class="mono selectable">{esc(item.get("source") or "")}</span></p>
  {_preview_grid(previews)}
  <div class="link-row">{links}</div>
  <details class="interactive-details"><summary>What was learned, provenance and limits</summary>
    <p class="small">{esc(item.get("notes") or "")}</p>
    <p class="small muted">{esc(item.get("limits") or "")}</p>
    <p class="path-line mono selectable">{esc(resolve_review_path(item.get("source") or ""))}</p>
  </details>
  {interactive_feedback_block(item_id)}
</article>''')
    feedback = registry.get("operator_feedback") or []
    feedback_html = ""
    if feedback:
        items = []
        for row in feedback:
            choice = f' · <strong>{esc(row.get("choice"))}</strong>' if row.get("choice") else ""
            items.append(
                f'<li><span class="muted small">{esc(row.get("date"))}{choice}</span><br>'
                f'“{esc(row.get("quote"))}”<br><span class="muted small">Source: {esc(row.get("source"))}</span></li>'
            )
        feedback_html = (
            '<div class="group-card"><h3>What the operator said about the earlier interactive editions</h3>'
            '<p class="small muted">Recovered from the portfolio review feedback and session history; this is the direction carried into the shared engine, styles, template and default two-variant rule.</p>'
            f'<ul class="capability-list">{"".join(items)}</ul></div>'
        )
    retained_count = sum(1 for card in cards if 'data-interactive-kind="retained"' in card)
    recovered_chunk = ""
    if cards and retained_count:
        retained_cards = [card for card in cards if 'data-interactive-kind="retained"' in card]
        recovered_cards = [card for card in cards if 'data-interactive-kind="recovered"' in card]
        retained_html = f'<div class="interactive-grid">{"".join(retained_cards)}</div>'
        archive = feedback_html + (f'<div class="interactive-grid">{"".join(recovered_cards)}</div>' if recovered_cards else '')
        recovered_chunk = retained_html + (f'<details class="recovered-archive"><summary>Recovered earlier proof-of-concept artifacts and operator direction ({len(recovered_cards)}) — provenance only, including the math learning-playground experiment</summary>{archive}</details>' if archive else '')
    else:
        recovered_chunk = feedback_html + (f'<div class="interactive-grid">{"".join(cards)}</div>' if cards else '<p class="muted">No interactive editions found.</p>')
    return recovered_chunk, len(cards)


def cover_vote_key(cover: dict[str, Any]) -> str:
    return str(cover.get("slug") or cover.get("name") or cover.get("style_id") or "cover")


def gate_class(status: str) -> str:
    return {"pass": "gate-pass", "fail": "gate-fail", "notice": "gate-notice"}.get(status, "gate-notice")


def build_proof_card(proof: dict[str, Any], cache_dir: Path, edition_dir: Path) -> str:
    proof_id = proof["proof_id"]
    template_id = proof.get("template_id") or ""
    is_new = proof_id in NEW_PROOF_IDS
    badges = []
    if is_new:
        badges.append('<span class="badge badge-new">New this round</span>')
    if proof_id == "8ef6a07314ac59388863be763e05b63b568b3549b054c4eb662c036a0fec40b8":
        badges.append('<span class="badge badge-latest">Latest retained</span>')
    badges.append(f'<span class="badge">{esc(template_id)}</span>')
    badges.append(f'<span class="badge">v{esc(proof.get("version"))}</span>')
    badges.append(f'<span class="badge">{esc(proof.get("page_count"))} pages</span>')
    audit = proof.get("audit") or {}
    audit_badge = (
        '<span class="audit-badge audit-pass">Audit PASS</span>'
        if audit.get("passed")
        else '<span class="audit-badge audit-fail">Audit FAIL</span>'
    )
    covers_html = []
    for cover in proof.get("covers") or []:
        cover_key = cover_vote_key(cover)
        front_asset = cover.get("front_asset")
        uri = data_uri(cache_dir / "assets" / front_asset, max_height=520, quality=83) if front_asset else None
        if not uri:
            continue
        style_name = cover.get("style_name") or cover.get("style_id") or cover_key
        details = []
        if cover.get("zone"):
            details.append(f"zone {cover['zone']}")
        if cover.get("contrast") is not None:
            details.append(f"contrast {cover['contrast']}:1")
        if cover.get("wash"):
            details.append("title wash")
        cover_pdf_uri = file_link(cache_dir / "assets" / cover.get("pdf_asset", ""), "Wrap PDF") if cover.get("pdf_asset") else ""
        covers_html.append(
            f'''<figure class="cover-option" data-cover-key="{esc(cover_key)}">
  <button class="media-button" type="button" data-lightbox data-lightbox-src="{uri}" data-lightbox-label="{esc(proof.get("title"))} — {esc(style_name)}">
    <img src="{uri}" alt="{esc(proof.get("title"))} cover direction: {esc(style_name)}" loading="lazy">
  </button>
  <figcaption>
    <strong>{esc(style_name)}</strong>
    <span class="muted small">{esc(" · ".join(details))}</span>
    <div class="vote-row" role="group" aria-label="Rate cover direction {esc(style_name)}">
      <button type="button" class="vote" data-cover-vote="up">Good</button>
      <button type="button" class="vote" data-cover-vote="maybe">Maybe</button>
      <button type="button" class="vote" data-cover-vote="down">No</button>
    </div>
    <span class="small">{cover_pdf_uri}</span>
  </figcaption>
</figure>'''
        )
    cover_options = "".join(
        f'<option value="{esc(cover_vote_key(c))}">{esc(c.get("style_name") or c.get("style_id") or cover_vote_key(c))}</option>'
        for c in (proof.get("covers") or [])
    )
    spread_rows = []
    for spread in proof.get("spreads") or []:
        asset = spread.get("asset")
        uri = data_uri(cache_dir / "assets" / asset, max_width=760, quality=78) if asset else None
        if not uri:
            continue
        pages = spread.get("pages") or []
        caption = f"Spread {spread.get('spread')}"
        if len(pages) == 2:
            caption += f" · pages {pages[0]}–{pages[1]}"
        spread_rows.append(
            f'''<figure class="spread-option">
  <button class="media-button" type="button" data-lightbox data-lightbox-src="{uri}" data-lightbox-label="{esc(proof.get("title"))} — {esc(caption)}">
    <img src="{uri}" alt="{esc(proof.get("title"))} {esc(caption)}" loading="lazy">
  </button>
  <figcaption>{esc(caption)}</figcaption>
</figure>'''
        )
    contact_uri = data_uri(cache_dir / "assets" / (proof.get("preview") or {}).get("contact_sheet", ""), max_width=1400, quality=80) if (proof.get("preview") or {}).get("contact_sheet") else None
    contact_html = ""
    if contact_uri:
        contact_html = (
            f'<button class="media-button contact-button" type="button" data-lightbox '
            f'data-lightbox-src="{contact_uri}" data-lightbox-label="{esc(proof.get("title"))} — all {esc(proof.get("page_count"))} pages">'
            f'<img src="{contact_uri}" alt="{esc(proof.get("title"))} contact sheet of every page" loading="lazy"></button>'
        )
    gates_html = []
    for gate in audit.get("gates") or []:
        gates_html.append(
            f'<li class="{gate_class(gate.get("status", ""))}"><span class="gate-dot"></span>'
            f'<strong>{esc(gate.get("label"))}</strong><span class="muted">{esc(gate.get("detail") or "")}</span></li>'
        )
    warnings = audit.get("warnings") or []
    failures = audit.get("failures") or []
    scenes = proof.get("scenes") or []
    scenes_note = ""
    if scenes:
        styles = sorted({str(s.get("style_id") or "") for s in scenes if s.get("style_id")})
        models = sorted({str(s.get("model") or "") for s in scenes if s.get("model")})
        scenes_note = (
            f"<p class=\"small\">{len(scenes)} unique scene asset(s) across {len(proof.get('spreads') or [])} spreads · "
            f"styles: {esc(', '.join(styles) or '—')} · models: {esc(', '.join(models) or '—')}</p>"
        )
    file_paths = f"{edition_dir} · proof cache: {cache_dir}"
    context = TEMPLATE_NOTES.get(template_id, "Inspect cover directions, interior contact sheet and spreads; record exact-version feedback.")
    package = proof.get("package") or {}
    return f'''<article class="proof-card" data-proof-id="{esc(proof_id)}" data-proof-title="{esc(proof.get("title"))}">
  <header class="card-head">
    <div>
      <p class="eyebrow">{esc("Generated proof" if is_new else "Proof library")}</p>
      <h2>{esc(proof.get("title"))}</h2>
      <div class="badge-row">{"".join(badges)}{audit_badge}</div>
    </div>
    <div class="hash-box">
      <span class="muted small">Exact proof / edition ID</span>
      <code class="selectable">{esc(proof_id)}</code>
    </div>
  </header>
  <p class="context-note">{esc(context)}</p>
  <div class="proof-meta">
    <span>PDF <code class="selectable">{esc(str(package.get("pdf_sha256") or "")[:16])}…</code></span>
    <span>EPUB <code class="selectable">{esc(str(package.get("epub_sha256") or "")[:16])}…</code></span>
    <span>Proof updated {esc(proof.get("updated_at"))}</span>
  </div>
  <section class="subsection">
    <h3>Cover directions</h3>
    <div class="cover-grid">{''.join(covers_html) or '<p class="muted">No cover previews retained.</p>'}</div>
  </section>
  <section class="subsection">
    <h3>Interior</h3>
    {contact_html}
    <details class="spread-details">
      <summary>Show all {len(spread_rows)} spreads · {len(scenes)} scene assets</summary>
      {scenes_note}
      <div class="spread-grid">{''.join(spread_rows)}</div>
    </details>
  </section>
  <section class="subsection">
    <details class="audit-details">
      <summary>Audit gates, exact files & provenance</summary>
      <ul class="gate-list">{''.join(gates_html)}</ul>
      <p class="small">Failures: {esc(failures or 'none')} · Warnings: {esc(warnings or 'none')}</p>
      <p class="small">Files and paths:</p>
      <p class="path-line mono selectable">{esc(file_paths)}</p>
      <div class="link-row">{proof_links(edition_dir, proof)}</div>
      <p class="small">Exact package directory and cover/spread assets stay in the project edition/proof stores. Cover legibility is a recorded notice (extreme-blur / 100px x-height calibration debt).</p>
    </details>
  </section>
  <section class="feedback-block" data-feedback="proof" data-proof-id="{esc(proof_id)}">
    <h3>Your feedback on this exact edition</h3>
    <div class="feedback-grid">
      <label>Decision
        <select data-proof-field="decision">
          <option value="">Not decided</option>
          <option value="keep">Keep</option>
          <option value="revise">Revise</option>
          <option value="reject">Reject</option>
          <option value="discuss">Needs discussion</option>
        </select>
      </label>
      <label>Score (0–10)
        <select data-proof-field="rating">
          <option value="">Not scored</option>
          {''.join(f'<option value="{score}">{score}</option>' for score in range(11))}
        </select>
      </label>
      <label>Best cover direction
        <select data-proof-field="bestCover">
          <option value="">Not chosen</option>
          {cover_options}
        </select>
      </label>
    </div>
    <label>Worst defects / notes (page numbers, cover IDs, exact issues)
      <textarea data-proof-field="notes" rows="3" placeholder="What should change before this exact version is acceptable?"></textarea>
    </label>
  </section>
</article>'''


def build_compact_proof_card(proof: dict[str, Any], cache_dir: Path, edition_dir: Path) -> str:
    """Lightweight historical/variant proof row for collapsed history sections."""
    cover = (proof.get("covers") or [{}])[0]
    thumb_uri = ""
    if cover.get("front_asset"):
        thumb_uri = data_uri(cache_dir / "assets" / cover["front_asset"], max_height=210, quality=72) or ""
    links = []
    for name, label in (("interior.pdf", "PDF"), ("interior.epub", "EPUB"),
                        ("proof-audit.json", "Audit JSON"), ("BOOK-PROOF.md", "Proof notes")):
        link = file_link(edition_dir / name, label)
        if link:
            links.append(link)
    audit = proof.get("audit") or {}
    verdict = "Audit PASS" if audit.get("passed") else "Audit FAIL"
    thumb = (f'<button class="media-button compact-thumb" type="button" data-lightbox data-lightbox-src="{thumb_uri}" '
             f'data-lightbox-label="{esc(proof.get("title"))} — v{esc(proof.get("version"))}">{thumb_uri and f"<img src=\"{thumb_uri}\" alt=\"\" loading=\"lazy\">"}</button>') if thumb_uri else ""
    return f'''<article class="compact-proof" data-proof-id="{esc(proof["proof_id"])}">
  {thumb}
  <div><strong>{esc(proof.get("title"))}</strong> <span class="badge">v{esc(proof.get("version"))}</span>
    <span class="badge">{esc(proof.get("template_id"))}</span> <span class="small muted">{esc(proof.get("page_count"))} pp · {esc(verdict)}</span>
    <div class="small muted">ID <code class="selectable">{esc(proof["proof_id"])}</code></div>
    <div class="link-row">{" ".join(links)}</div>
  </div>
</article>'''


def edition_links(edition: dict[str, Any], store_dir: Path) -> str:
    edition_dir = store_dir / edition["edition_id"]
    candidates = [
        ("interactive.html", "Interactive HTML (playable)"),
        ("interior.pdf", "Interior PDF"), ("interior.epub", "Interior EPUB"),
        ("press-interior.pdf", "Press interior PDF"), ("press-cover.pdf", "Press cover PDF"),
        ("read-aloud-review.pdf", "Review PDF"), ("read-aloud-review.epub", "Review EPUB"),
    ]
    links = []
    seen = set()
    for name, label in candidates:
        target = edition_dir / name
        if target.is_file() and str(target) not in seen:
            seen.add(str(target))
            links.append(file_link(target, label))
    for name in edition.get("files") or []:
        if name.endswith((".pdf", ".epub")) and name not in {c[0] for c in candidates}:
            links.append(file_link(edition_dir / name, name))
    return " ".join(link for link in links if link)


def build_group_card(group: dict[str, Any], store_dir: Path) -> str:
    editions = group.get("editions") or []
    ratings = group.get("ratings") or []
    partial = group.get("partial_material") or []
    latest_id = group.get("latest_edition_id")
    if not editions:
        return f'''<article class="group-card group-empty">
  <header class="card-head"><div><h3>{esc(group.get("title"))}</h3><span class="muted small">No retained editions · {len(partial)} partial asset(s)</span></div></header>
  <p class="small">This group contains project partial material only. No edition feedback is needed.</p>
</article>'''
    edition_options = "".join(
        f'<option value="{esc(edition["edition_id"])}"{" selected" if edition["edition_id"] == latest_id else ""}>'
        f'{esc(edition.get("label") or edition.get("version") or edition["edition_id"][:12])}'
        f'{" · " + esc(edition.get("version")) if edition.get("version") else ""}'
        f'{" · " + esc(str(edition.get("pages"))) + " pp" if edition.get("pages") else ""}</option>'
        for edition in editions
    )
    edition_rows = []
    for edition in editions:
        links = edition_links(edition, store_dir)
        edition_rows.append(
            f'''<tr>
  <td><code class="selectable" title="{esc(edition["edition_id"])}">{esc(edition["edition_id"][:12])}…</code></td>
  <td>{esc(edition.get("version") or "—")}</td>
  <td>{esc(edition.get("pages") if edition.get("pages") is not None else "—")}</td>
  <td>{esc(edition.get("kind") or "—")}</td>
  <td>{esc(", ".join(edition.get("formats") or []))}</td>
  <td>{esc(bytes_label(edition.get("bytes")))}</td>
  <td class="link-cell">{links or '<span class="muted small">stored</span>'}</td>
</tr>'''
        )
    rating_items = []
    for rating in ratings:
        score = rating.get("score")
        score_label = f"{score}/10" if isinstance(score, (int, float)) else "—"
        rating_items.append(
            f'<li><strong>{esc(score_label)}</strong> · {esc(rating.get("decision") or "record")}'
            f'{" · " + esc(rating.get("judge")) if rating.get("judge") else ""}'
            f'{" · " + esc(rating.get("at")) if rating.get("at") else ""}'
            f'{"<br><span class=\"muted small\">" + esc(rating.get("note")) + "</span>" if rating.get("note") else ""}</li>'
        )
    rating_html = (
        f'<div class="rating-history"><h4>Existing exact ratings / context</h4><ul>{"".join(rating_items)}</ul></div>'
        if rating_items else '<p class="muted small">No exact ratings recorded yet.</p>'
    )
    return f'''<article class="group-card" data-group-key="{esc(group["key"])}" data-group-title="{esc(group["title"])}">
  <header class="card-head">
    <div>
      <h3>{esc(group["title"])}</h3>
      <span class="muted small">{len(editions)} retained edition(s) · {len(ratings)} rating(s) · latest {esc(group.get("latest_version") or "—")}</span>
    </div>
    <span class="badge">{len(partial)} partial asset(s)</span>
  </header>
  {rating_html}
  <details class="group-details">
    <summary>Show all {len(editions)} retained edition(s) + exact paths</summary>
    <div class="table-wrap"><table class="edition-table">
      <thead><tr><th>Edition ID</th><th>Version</th><th>Pages</th><th>Kind</th><th>Formats</th><th>Bytes</th><th>Files</th></tr></thead>
      <tbody>{''.join(edition_rows)}</tbody>
    </table></div>
    <p class="path-line mono selectable">Store directory: {esc(store_dir / (latest_id or ""))}</p>
  </details>
  <section class="feedback-block" data-feedback="group" data-group-key="{esc(group["key"])}">
    <h3>Feedback on this book group</h3>
    <div class="feedback-grid">
      <label>Exact edition to judge
        <select data-group-field="edition_id">{edition_options}</select>
      </label>
      <label>Decision
        <select data-group-field="decision">
          <option value="">Not decided</option>
          <option value="keep">Keep</option>
          <option value="revise">Revise</option>
          <option value="reject">Reject</option>
          <option value="discuss">Needs discussion</option>
        </select>
      </label>
      <label>Score (0–10)
        <select data-group-field="rating">
          <option value="">Not scored</option>
          {''.join(f'<option value="{score}">{score}</option>' for score in range(11))}
        </select>
      </label>
    </div>
    <label>Worst defects / direction (bind comments to the exact edition above)
      <textarea data-group-field="notes" rows="3" placeholder="What should change, and against which exact version?"></textarea>
    </label>
  </section>
</article>'''


CSS = r'''
:root{--paper:#f4f1e9;--ink:#1d2a2f;--muted:#627077;--accent:#a04a2f;--accent-2:#1f6f78;--card:#fffdf8;--line:#d9d1c2;--soft:#ece7dc;--good:#246b3c;--warn:#8a5a1f;--bad:#a12626}
*{box-sizing:border-box}
html{scroll-behavior:smooth}
body{margin:0;background:var(--paper);color:var(--ink);font:16px/1.55 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,Helvetica,Arial,sans-serif}
a{color:var(--accent)}
button,select,textarea,input{font:inherit}
button{cursor:pointer}
.skip{position:absolute;left:-9999px;top:0;background:#fff;padding:.6rem 1rem;z-index:1000}
.skip:focus{left:1rem;top:1rem}
.topbar{position:sticky;top:0;z-index:50;background:rgba(244,241,233,.96);backdrop-filter:blur(8px);border-bottom:1px solid var(--line);padding:.55rem 1rem;display:flex;gap:.75rem;align-items:center;flex-wrap:wrap}
.topbar .brand{font-weight:700;color:var(--ink);text-decoration:none;margin-right:auto;white-space:nowrap}
.topbar .actions{display:flex;gap:.4rem;flex-wrap:wrap}
.btn{border:1px solid var(--line);background:var(--card);color:var(--ink);border-radius:999px;padding:.36rem .72rem;font-size:.85rem}
.btn:hover{border-color:#b9ac97}
.btn-primary{background:var(--ink);color:#fff;border-color:var(--ink)}
.btn-primary:hover{background:#2c3e45}
.save-state,.progress{font-size:.78rem;color:var(--muted)}
.hero{max-width:1180px;margin:0 auto;padding:2.2rem 1.1rem 1rem}
.eyebrow{margin:0 0 .3rem;text-transform:uppercase;letter-spacing:.12em;font-size:.72rem;font-weight:700;color:var(--accent)}
.hero h1{font-family:Georgia,"Times New Roman",serif;font-size:clamp(2rem,5vw,3.4rem);line-height:1.02;letter-spacing:-.02em;margin:0 0 .6rem}
.hero .lede{max-width:780px;font-size:1.04rem;color:#314147;margin:0 0 1.1rem}
.stats{display:flex;gap:.5rem;flex-wrap:wrap;margin:.8rem 0}
.stat{background:var(--card);border:1px solid var(--line);border-radius:10px;padding:.5rem .7rem;min-width:105px}
.stat strong{display:block;font-size:1.15rem}
.stat span{font-size:.78rem;color:var(--muted)}
.howto{background:#fff7df;border:1px solid #d9c48d;border-radius:10px;padding:.75rem .9rem;max-width:920px;font-size:.9rem}
.interactive-preview .media-button img{width:auto;max-width:100%;margin:0 auto}
.howto ol{margin:.35rem 0 0;padding-left:1.2rem}
nav.toc{max-width:1180px;margin:0 auto;padding:.5rem 1.1rem;display:flex;gap:.45rem;flex-wrap:wrap}
nav.toc a{color:var(--ink);text-decoration:none;border:1px solid var(--line);background:var(--card);border-radius:999px;padding:.3rem .7rem;font-size:.82rem}
main{max-width:1180px;margin:0 auto;padding:.5rem 1.1rem 5rem}
section{padding-top:1.6rem}
h2{font-family:Georgia,"Times New Roman",serif;font-size:clamp(1.5rem,3.5vw,2.15rem);line-height:1.08;margin:.2rem 0 .4rem}
h3{font-size:1.08rem;margin:0 0 .5rem}
h4{font-size:.9rem;margin:0 0 .3rem}
.proof-card,.group-card,.interactive-card{background:var(--card);border:1px solid var(--line);border-radius:14px;padding:1rem;margin:0 0 1.15rem;box-shadow:0 1px 2px rgba(0,0,0,.03)}
.interactive-grid{display:grid;gap:1rem}
.interactive-card{border-left:4px solid var(--accent-2)}
.interactive-card[data-interactive-kind="recovered"]{border-left-color:var(--accent)}
.interactive-previews{display:grid;grid-template-columns:repeat(auto-fit,minmax(150px,1fr));gap:.6rem;margin:.7rem 0}
.interactive-preview{margin:0;background:#fbf8f1;border:1px solid var(--line);border-radius:8px;padding:.4rem}
.interactive-preview img{max-height:340px;width:auto;max-width:100%;margin:0 auto;display:block;border-radius:4px;box-shadow:0 2px 7px rgba(0,0,0,.1)}
.interactive-preview figcaption{font-size:.72rem;color:var(--muted);margin-top:.25rem}
.interactive-details{margin:.55rem 0;border-top:1px dashed var(--line);padding-top:.55rem}
.interactive-details .capability-list{font-size:.82rem}
.earlier-proofs,.recovered-archive{margin:1rem 0;background:#f7f3ea;border:1px dashed #c9bea9;border-radius:12px;padding:.7rem .9rem}
.earlier-proofs>summary,.recovered-archive>summary{cursor:pointer;font-weight:700;color:#314147;font-size:.92rem}
.earlier-proofs .proof-card,.recovered-archive .interactive-card{margin-top:.8rem;background:#fffdf8}
.earlier-proofs .proof-card .eyebrow::after{content:" · earlier/variant"}
.compact-proof{display:flex;gap:.7rem;align-items:center;background:#fffdf8;border:1px solid var(--line);border-radius:8px;padding:.5rem .6rem;margin-top:.55rem;font-size:.84rem}
.compact-thumb{flex:0 0 auto;width:82px}
.compact-thumb img{width:100%;height:auto;display:block;border-radius:4px}
.card-head{display:flex;justify-content:space-between;gap:1rem;align-items:flex-start;flex-wrap:wrap}
.card-head h2,.card-head h3{margin:0 0 .25rem}
.badge-row{display:flex;gap:.35rem;flex-wrap:wrap;align-items:center;margin-top:.25rem}
.badge{font-size:.72rem;border:1px solid var(--line);border-radius:999px;padding:.18rem .55rem;background:#f9f6ef;color:#39474c;white-space:nowrap}
.badge-new{background:#e8f3ec;border-color:#a9d3b8;color:#1f5932}
.badge-latest{background:#eef3f8;border-color:#b8cbdd;color:#244b6c}
.audit-badge{font-size:.75rem;font-weight:700;border-radius:999px;padding:.2rem .6rem;margin-left:.15rem}
.audit-pass{background:#e8f3ec;color:#1f5932;border:1px solid #a9d3b8}
.audit-fail{background:#f7e7e7;color:#8c1f1f;border:1px solid #d7a9a9}
.hash-box{max-width:100%;display:flex;flex-direction:column;gap:.2rem;background:#f7f3ea;border:1px solid var(--line);border-radius:8px;padding:.45rem .6rem}
code,.mono{font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace}
code{font-size:.76rem}
.selectable{user-select:all;overflow-wrap:anywhere}
.context-note{background:#f7f3ea;border-left:3px solid var(--accent-2);padding:.5rem .7rem;border-radius:0 6px 6px 0;margin:.55rem 0;font-size:.9rem}
.proof-meta{display:flex;gap:.75rem;flex-wrap:wrap;font-size:.8rem;color:var(--muted);margin:.45rem 0 .2rem}
.subsection{margin:.9rem 0}
.cover-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(175px,1fr));gap:.8rem;align-items:start}
.cover-option{margin:0;background:#fbf8f1;border:1px solid var(--line);border-radius:10px;padding:.5rem;display:flex;flex-direction:column;gap:.35rem}
.media-button{border:0;padding:0;background:none;display:block;width:100%;text-align:left}
.media-button img{width:100%;height:auto;display:block;border-radius:6px;box-shadow:0 3px 9px rgba(0,0,0,.12)}
.cover-option img{max-height:330px;width:auto;max-width:100%;margin:0 auto}
.vote-row{display:flex;gap:.25rem;margin:.25rem 0}
.vote{border:1px solid var(--line);background:#fff;border-radius:999px;padding:.15rem .48rem;font-size:.75rem}
.vote.active[data-cover-vote="up"]{background:#e8f3ec;border-color:#6aa77e;color:#1f5932;font-weight:700}
.vote.active[data-cover-vote="maybe"]{background:#fff4dc;border-color:#c8a85a;color:#7a5418;font-weight:700}
.vote.active[data-cover-vote="down"]{background:#f7e7e7;border-color:#c98383;color:#8c1f1f;font-weight:700}
.contact-button{border:1px solid var(--line);border-radius:10px;padding:.35rem;background:#fbf8f1}
.spread-details,.audit-details,.group-details{margin-top:.55rem;border-top:1px dashed var(--line);padding-top:.55rem}
summary{cursor:pointer;font-weight:600;color:#2f444c;padding:.15rem 0}
.spread-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(230px,1fr));gap:.7rem;margin-top:.6rem}
.spread-option{margin:0;background:#fbf8f1;border:1px solid var(--line);border-radius:8px;padding:.4rem}
.spread-option img{width:100%;height:auto;display:block;border-radius:4px}
.spread-option figcaption{font-size:.75rem;color:var(--muted);margin-top:.25rem}
.gate-list{list-style:none;padding:0;margin:.5rem 0;display:grid;gap:.3rem}
.gate-list li{display:flex;gap:.45rem;align-items:baseline;flex-wrap:wrap;background:#f9f6ef;border:1px solid var(--line);border-radius:8px;padding:.35rem .5rem;font-size:.85rem}
.gate-dot{width:.5rem;height:.5rem;border-radius:50%;flex:0 0 auto;background:#9a9485}
.gate-pass .gate-dot{background:#3f8c58}
.gate-fail .gate-dot{background:#b33a3a}
.gate-notice .gate-dot{background:#c08a2b}
.path-line{background:#f7f3ea;border:1px solid var(--line);border-radius:7px;padding:.45rem .55rem;margin:.3rem 0;font-size:.75rem;overflow-wrap:anywhere}
.link-row{display:flex;gap:.4rem;flex-wrap:wrap;margin:.45rem 0}
.file-link{font-size:.76rem;border:1px solid var(--line);border-radius:999px;padding:.18rem .5rem;background:#fff;text-decoration:none}
.feedback-block{margin-top:.9rem;background:#f4efe3;border:1px solid #d9cdb6;border-radius:10px;padding:.75rem}
.feedback-block h3{font-size:.98rem;margin-bottom:.45rem}
.feedback-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(170px,1fr));gap:.55rem;margin-bottom:.5rem}
label{display:flex;flex-direction:column;gap:.18rem;font-size:.8rem;font-weight:600;color:#3c4c53}
select,textarea,input[type=text]{border:1px solid #c9bea9;border-radius:7px;padding:.4rem .45rem;background:#fff;color:var(--ink);font-size:.86rem;font-weight:400;width:100%}
textarea{resize:vertical;min-height:68px}
.rating-history{background:#f9f6ef;border:1px solid var(--line);border-radius:8px;padding:.5rem .65rem;margin:.5rem 0;font-size:.84rem}
.rating-history ul{margin:.25rem 0 0;padding-left:1.1rem}
.rating-history li{margin:.18rem 0}
.table-wrap{overflow-x:auto;margin:.55rem 0}
.edition-table{width:100%;border-collapse:collapse;font-size:.78rem;background:#fff;border:1px solid var(--line)}
.edition-table th,.edition-table td{border-bottom:1px solid #e8e0d2;padding:.35rem .4rem;text-align:left;vertical-align:top}
.edition-table th{background:#f1ecdf;font-size:.72rem;text-transform:uppercase;letter-spacing:.04em}
.link-cell{white-space:normal;min-width:130px}
.group-empty{opacity:.86}
.capability-list{margin:.4rem 0 0;padding-left:1.1rem;font-size:.9rem}
.capability-list li{margin:.25rem 0}
.overall-card{background:var(--card);border:1px solid var(--line);border-radius:14px;padding:1rem}
.overall-grid{display:grid;grid-template-columns:2fr 1fr;gap:.6rem;margin-bottom:.55rem}
@media(max-width:700px){.overall-grid{grid-template-columns:1fr}.topbar .brand{width:100%}.hero{padding-top:1.3rem}}
#lightbox{position:fixed;inset:0;background:rgba(20,26,29,.9);display:none;align-items:center;justify-content:center;z-index:100;padding:1rem}
#lightbox.open{display:flex}
#lightbox-inner{max-width:min(1400px,96vw);max-height:94vh;display:flex;flex-direction:column;gap:.5rem;align-items:center}
#lightbox img{max-width:100%;max-height:84vh;width:auto;height:auto;background:#fff;border-radius:6px;box-shadow:0 12px 40px rgba(0,0,0,.45)}
#lightbox-caption{color:#f5f0e4;font-size:.85rem;text-align:center}
#lightbox-close{position:absolute;top:1rem;right:1rem;background:#fff;border:0;border-radius:999px;padding:.45rem .75rem;font-weight:700}
#toast{position:fixed;bottom:1.2rem;left:50%;transform:translateX(-50%);background:#1d2a2f;color:#fff;border-radius:999px;padding:.5rem 1rem;font-size:.85rem;z-index:120;opacity:0;pointer-events:none;transition:opacity .2s}
#toast.show{opacity:1}
.footer{color:var(--muted);font-size:.78rem;margin-top:2rem;border-top:1px solid var(--line);padding-top:.8rem}
@media print{.topbar,nav.toc,.btn,.vote-row,.feedback-block,.howto,#lightbox,#toast{display:none!important}body{background:#fff}.proof-card,.group-card{break-inside:avoid;box-shadow:none}.proof-card{page-break-after:always}}
'''

JS = r'''
(function(){
  const STORAGE_KEY = 'book-deliverables-review-2026-12-15-v2';
  const state = {
    schema: 'book-review-feedback/v1',
    updatedAt: null,
    overall: { reviewer: '', priorities: '', notes: '', systemNotes: '' },
    proofs: {},
    groups: {},
    interactive: {}
  };

  function proofState(id) {
    if (!state.proofs[id]) state.proofs[id] = { decision: '', rating: '', bestCover: '', notes: '', covers: {} };
    return state.proofs[id];
  }
  function groupState(key) {
    if (!state.groups[key]) state.groups[key] = { edition_id: '', decision: '', rating: '', notes: '' };
    return state.groups[key];
  }
  function interactiveState(id) {
    if (!state.interactive[id]) state.interactive[id] = { decision: '', rating: '', notes: '' };
    return state.interactive[id];
  }
  function save() {
    state.updatedAt = new Date().toISOString();
    localStorage.setItem(STORAGE_KEY, JSON.stringify(state));
    document.querySelectorAll('.save-state').forEach(el => { el.textContent = 'Saved locally ✓'; });
  }
  function toast(message) {
    const el = document.getElementById('toast');
    el.textContent = message;
    el.classList.add('show');
    clearTimeout(window.__toastTimer);
    window.__toastTimer = setTimeout(() => el.classList.remove('show'), 2200);
  }
  function load() {
    try {
      const saved = JSON.parse(localStorage.getItem(STORAGE_KEY) || 'null');
      if (saved && saved.schema === state.schema) {
        Object.assign(state.overall, saved.overall || {});
        state.proofs = saved.proofs || {};
        state.groups = saved.groups || {};
        state.interactive = saved.interactive || {};
        state.updatedAt = saved.updatedAt || null;
      }
    } catch(e) {}
  }
  function hydrate() {
    document.querySelectorAll('[data-proof-id]').forEach(card => {
      if (card.tagName !== 'ARTICLE') return;
      const id = card.getAttribute('data-proof-id');
      const data = proofState(id);
      card.querySelectorAll('[data-proof-field]').forEach(field => {
        const key = field.getAttribute('data-proof-field');
        if (field.tagName === 'SELECT') field.value = data[key] || '';
        else field.value = data[key] || '';
      });
      if (data.bestCover) {
        const sel = card.querySelector('[data-proof-field="bestCover"]');
        if (sel) sel.value = data.bestCover;
      }
      card.querySelectorAll('.cover-option').forEach(fig => {
        const key = fig.getAttribute('data-cover-key');
        const vote = (data.covers || {})[key] || '';
        fig.querySelectorAll('[data-cover-vote]').forEach(btn => {
          btn.classList.toggle('active', btn.getAttribute('data-cover-vote') === vote);
        });
      });
    });
    document.querySelectorAll('[data-group-key]').forEach(card => {
      if (card.tagName !== 'ARTICLE') return;
      const key = card.getAttribute('data-group-key');
      const data = groupState(key);
      card.querySelectorAll('[data-group-field]').forEach(field => {
        const name = field.getAttribute('data-group-field');
        if (field.tagName === 'SELECT') {
          if (name === 'edition_id') {
            if (data.edition_id && [...field.options].some(o => o.value === data.edition_id)) field.value = data.edition_id;
          } else field.value = data[name] || '';
        } else field.value = data[name] || '';
      });
    });
    document.querySelectorAll('.interactive-card').forEach(card => {
      const id = card.getAttribute('data-interactive-id');
      const data = interactiveState(id);
      card.querySelectorAll('[data-interactive-field]').forEach(field => {
        if (field.tagName === 'SELECT') field.value = data[field.getAttribute('data-interactive-field')] || '';
        else field.value = data[field.getAttribute('data-interactive-field')] || '';
      });
    });
    const mapping = {
      reviewer: 'reviewer', priorities: 'priorities', notes: 'notes', systemNotes: 'systemNotes'
    };
    Object.entries(mapping).forEach(([id, key]) => {
      const el = document.getElementById('overall-' + id);
      if (el) el.value = state.overall[key] || '';
    });
    updateProgress();
  }
  function updateProgress() {
    const proofCards = [...document.querySelectorAll('.proof-card')];
    const scored = proofCards.filter(card => {
      const data = state.proofs[card.getAttribute('data-proof-id')] || {};
      return data.decision || data.rating;
    }).length;
    const groupCards = [...document.querySelectorAll('[data-feedback="group"]')];
    const reviewed = groupCards.filter(section => {
      const key = section.getAttribute('data-group-key');
      const data = state.groups[key] || {};
      return data.decision || data.rating || (data.notes || '').trim();
    }).length;
    const interactiveCards = [...document.querySelectorAll('.interactive-card')];
    const interactiveTouched = interactiveCards.filter(card => {
      const data = state.interactive[card.getAttribute('data-interactive-id')] || {};
      return data.decision || data.rating || (data.notes || '').trim();
    }).length;
    const progress = document.getElementById('progress');
    if (progress) progress.textContent = proofCards.length + ' proofs (' + scored + ' touched) · ' + interactiveCards.length + ' interactive (' + interactiveTouched + ' touched) · ' + groupCards.length + ' groups (' + reviewed + ' touched)';
    document.querySelectorAll('.save-state').forEach(el => { el.textContent = state.updatedAt ? 'Saved locally ✓' : 'Saves locally as you type'; });
  }

  load();
  hydrate();

  document.addEventListener('change', event => {
    const interactiveChange = event.target.closest('.interactive-card');
    if (interactiveChange && event.target.matches('[data-interactive-field]')) {
      const data = interactiveState(interactiveChange.getAttribute('data-interactive-id'));
      data[event.target.getAttribute('data-interactive-field')] = event.target.value;
      save(); updateProgress(); return;
    }
    const proofCard = event.target.closest('.proof-card');
    if (proofCard && event.target.matches('[data-proof-field]')) {
      const data = proofState(proofCard.getAttribute('data-proof-id'));
      data[event.target.getAttribute('data-proof-field')] = event.target.value;
      save(); updateProgress(); return;
    }
    const groupBlock = event.target.closest('[data-feedback="group"]');
    if (groupBlock && event.target.matches('[data-group-field]')) {
      const data = groupState(groupBlock.getAttribute('data-group-key'));
      data[event.target.getAttribute('data-group-field')] = event.target.value;
      save(); updateProgress(); return;
    }
    if (event.target.id && event.target.id.startsWith('overall-')) {
      const key = event.target.id.replace('overall-', '');
      if (key in state.overall) { state.overall[key] = event.target.value; save(); }
    }
  });
  document.addEventListener('input', event => {
    if (event.target.matches('.feedback-block textarea')) {
      const interactiveCard = event.target.closest('.interactive-card');
      const proofCard = event.target.closest('.proof-card');
      const groupBlock = event.target.closest('[data-feedback="group"]');
      if (interactiveCard) {
        const data = interactiveState(interactiveCard.getAttribute('data-interactive-id'));
        data[event.target.getAttribute('data-interactive-field')] = event.target.value;
        save(); updateProgress();
      } else if (proofCard) {
        const data = proofState(proofCard.getAttribute('data-proof-id'));
        data[event.target.getAttribute('data-proof-field')] = event.target.value;
        save(); updateProgress();
      } else if (groupBlock) {
        const data = groupState(groupBlock.getAttribute('data-group-key'));
        data[event.target.getAttribute('data-group-field')] = event.target.value;
        save(); updateProgress();
      } else if (event.target.id && event.target.id.startsWith('overall-')) {
        const key = event.target.id.replace('overall-', '');
        if (key in state.overall) { state.overall[key] = event.target.value; save(); }
      }
    }
  });

  document.addEventListener('click', event => {
    const voteButton = event.target.closest('[data-cover-vote]');
    if (voteButton) {
      const fig = voteButton.closest('.cover-option');
      const card = voteButton.closest('.proof-card');
      const key = fig.getAttribute('data-cover-key');
      const data = proofState(card.getAttribute('data-proof-id'));
      const value = voteButton.getAttribute('data-cover-vote');
      data.covers[key] = data.covers[key] === value ? '' : value;
      fig.querySelectorAll('[data-cover-vote]').forEach(btn => {
        btn.classList.toggle('active', btn.getAttribute('data-cover-vote') === data.covers[key]);
      });
      save(); updateProgress(); return;
    }
    const lightboxTrigger = event.target.closest('[data-lightbox]');
    if (lightboxTrigger) {
      const modal = document.getElementById('lightbox');
      document.getElementById('lightbox-img').src = lightboxTrigger.getAttribute('data-lightbox-src');
      document.getElementById('lightbox-caption').textContent = lightboxTrigger.getAttribute('data-lightbox-label') || '';
      modal.classList.add('open');
      document.getElementById('lightbox-close').focus();
      return;
    }
    if (event.target.id === 'lightbox' || event.target.id === 'lightbox-close') {
      document.getElementById('lightbox').classList.remove('open');
    }
  });
  document.addEventListener('keydown', event => {
    if (event.key === 'Escape') document.getElementById('lightbox').classList.remove('open');
  });

  function proofMetadata(id) {
    const card = document.querySelector('.proof-card[data-proof-id="' + CSS.escape(id) + '"]');
    if (!card) return {};
    const badges = [...card.querySelectorAll('.badge')].map(b => b.textContent.trim());
    return { title: card.getAttribute('data-proof-title'), badges };
  }
  function groupMetadata(key) {
    const card = document.querySelector('.group-card[data-group-key="' + CSS.escape(key) + '"]');
    if (!card) return {};
    const sel = card.querySelector('[data-group-field="edition_id"]');
    return { title: card.getAttribute('data-group-title'), edition_id: sel ? sel.value : '' };
  }
  function exportObject() {
    const proofs = {};
    document.querySelectorAll('.proof-card').forEach(card => {
      const id = card.getAttribute('data-proof-id');
      const data = proofState(id);
      const meta = proofMetadata(id);
      proofs[id] = { ...data, ...meta, proof_id: id };
    });
    const groups = {};
    document.querySelectorAll('[data-feedback="group"]').forEach(section => {
      const key = section.getAttribute('data-group-key');
      const data = groupState(key);
      const meta = groupMetadata(key);
      groups[key] = { ...data, ...meta, group_key: key };
    });
    const interactive = {};
    document.querySelectorAll('.interactive-card').forEach(card => {
      const id = card.getAttribute('data-interactive-id');
      const data = interactiveState(id);
      interactive[id] = { ...data, interactive_id: id, title: card.getAttribute('data-interactive-title'),
        kind: card.getAttribute('data-interactive-kind') };
    });
    return {
      schema: 'book-review-feedback/v1',
      review: 'Book deliverables review — ' + document.body.getAttribute('data-review-date'),
      exported_at: new Date().toISOString(),
      overall: state.overall,
      proofs,
      interactive,
      catalog_groups: groups
    };
  }
  function markdown() {
    const out = exportObject();
    const lines = [];
    const reviewDate = document.body.getAttribute('data-review-date');
    lines.push('# Book deliverables feedback — ' + reviewDate);
    lines.push('');
    if (out.overall.reviewer) lines.push('- Reviewer: ' + out.overall.reviewer);
    if (out.overall.priorities) lines.push('- Priorities: ' + out.overall.priorities.replace(/\n+/g, ' '));
    lines.push('');
    if (out.overall.notes) { lines.push('## Overall notes'); lines.push(''); lines.push(out.overall.notes); lines.push(''); }
    lines.push('## Proof editions');
    for (const [id, item] of Object.entries(out.proofs)) {
      const hasAny = item.decision || item.rating || item.bestCover || (item.notes || '').trim() || Object.values(item.covers || {}).some(Boolean);
      if (!hasAny) continue;
      lines.push('');
      lines.push('### ' + item.title + ' — ' + id);
      const parts = [];
      if (item.decision) parts.push('Decision: ' + item.decision);
      if (item.rating !== '') parts.push('Score: ' + item.rating + '/10');
      if (item.bestCover) parts.push('Best cover: ' + item.bestCover);
      if (parts.length) lines.push(parts.join(' · '));
      const votes = Object.entries(item.covers || {}).filter(([, v]) => v);
      if (votes.length) lines.push('Cover votes: ' + votes.map(([k, v]) => k + '=' + v).join(', '));
      if ((item.notes || '').trim()) lines.push('Worst defects / notes: ' + item.notes.trim());
    }
    lines.push('');
    lines.push('## Interactive / web editions');
    for (const [id, item] of Object.entries(out.interactive || {})) {
      const hasAny = item.decision || item.rating !== '' || (item.notes || '').trim();
      if (!hasAny) continue;
      lines.push('');
      lines.push('### ' + item.title + ' — ' + id + ' (' + item.kind + ')');
      const parts = [];
      if (item.decision) parts.push('Decision: ' + item.decision);
      if (item.rating !== '') parts.push('Score: ' + item.rating + '/10');
      if (parts.length) lines.push(parts.join(' · '));
      if ((item.notes || '').trim()) lines.push('Worst defects / notes: ' + item.notes.trim());
    }
    lines.push('');
    lines.push('## Catalog group feedback');
    for (const [key, item] of Object.entries(out.catalog_groups)) {
      const hasAny = item.decision || item.rating || (item.notes || '').trim();
      if (!hasAny) continue;
      lines.push('');
      lines.push('### ' + item.title);
      lines.push('Exact edition: ' + (item.edition_id || '—'));
      const parts = [];
      if (item.decision) parts.push('Decision: ' + item.decision);
      if (item.rating !== '') parts.push('Score: ' + item.rating + '/10');
      if (parts.length) lines.push(parts.join(' · '));
      if ((item.notes || '').trim()) lines.push('Notes: ' + item.notes.trim());
    }
    if ((out.overall.systemNotes || '').trim()) { lines.push(''); lines.push('## System / tooling feedback'); lines.push(''); lines.push(out.overall.systemNotes); }
    return lines.join('\n').trim() + '\n';
  }
  async function copyText(text) {
    try {
      await navigator.clipboard.writeText(text);
      toast('Copied to clipboard');
    } catch (e) {
      const ta = document.createElement('textarea');
      ta.value = text; document.body.appendChild(ta); ta.select();
      try { document.execCommand('copy'); toast('Copied to clipboard'); } catch (err) { toast('Copy failed — use Download JSON'); }
      ta.remove();
    }
  }
  document.getElementById('export-markdown').addEventListener('click', () => copyText(markdown()));
  document.getElementById('export-json-copy').addEventListener('click', () => copyText(JSON.stringify(exportObject(), null, 2)));
  document.getElementById('export-json-download').addEventListener('click', () => {
    const blob = new Blob([JSON.stringify(exportObject(), null, 2)], { type: 'application/json' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url; a.download = 'book-review-feedback-' + document.body.getAttribute('data-review-date') + '.json';
    document.body.appendChild(a); a.click(); a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
    toast('Downloaded feedback JSON');
  });
  document.getElementById('import-json').addEventListener('change', event => {
    const file = event.target.files && event.target.files[0];
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => {
      try {
        const imported = JSON.parse(reader.result);
        if (!imported || imported.schema !== state.schema) throw new Error('bad schema');
        state.overall = Object.assign({ reviewer: '', priorities: '', notes: '', systemNotes: '' }, imported.overall || {});
        state.proofs = imported.proofs || {};
        state.groups = imported.catalog_groups || imported.groups || {};
        state.interactive = imported.interactive || {};
        save(); hydrate(); toast('Imported feedback JSON');
      } catch (e) { toast('Could not import that JSON'); }
    };
    reader.readAsText(file);
    event.target.value = '';
  });
  document.getElementById('reset-feedback').addEventListener('click', () => {
    if (!confirm('Clear all feedback saved in this browser? Export first if you want a copy.')) return;
    localStorage.removeItem(STORAGE_KEY);
    document.querySelectorAll('[data-proof-field],[data-group-field],.feedback-block textarea').forEach(el => { el.value = ''; });
    document.querySelectorAll('.vote.active').forEach(el => el.classList.remove('active'));
    state.overall = { reviewer: '', priorities: '', notes: '', systemNotes: '' };
    state.proofs = {}; state.groups = {}; state.interactive = {}; state.updatedAt = null;
    document.querySelectorAll('[data-interactive-field]').forEach(el => { el.value = ''; });
    hydrate(); toast('Feedback cleared');
  });
})();
'''


def canonical_proof_title(title: str) -> str:
    return str(title or "").split(" — ")[0].strip()


def version_key(proof: dict[str, Any]) -> tuple:
    raw = str(proof.get("version") or "")
    numbers = tuple(int(item) for item in re.findall(r"\d+", raw.split("-")[0])[:3])
    return (*numbers, 1 if "collage" in raw.lower() else 0, raw)


def group_proofs(proofs: list[dict[str, Any]]) -> list[tuple[str, dict[str, Any], list[dict[str, Any]]]]:
    grouped: dict[str, list[dict[str, Any]]] = {}
    for proof in proofs:
        grouped.setdefault(canonical_proof_title(proof.get("title") or ""), []).append(proof)
    rows = []
    for title, items in grouped.items():
        ordered = sorted(items, key=lambda item: (version_key(item), item.get("updated_at") or ""), reverse=True)
        primary = ordered[0]
        rows.append((title, primary, ordered[1:]))
    rows.sort(key=lambda row: (0 if row[1]["proof_id"] in NEW_PROOF_IDS else 1, row[0].lower()))
    return rows


def review_catalog_groups(catalog: dict[str, Any]) -> tuple[list[dict[str, Any]], list[dict[str, Any]]]:
    books = [dict(book) for book in (catalog.get("books") or [])]
    by_key = {book.get("key"): book for book in books}
    board = by_key.pop("a-place-out-of-the-rain-board-book", None)
    main = by_key.get("a-place-out-of-the-rain")
    if main and board:
        editions = list(main.get("editions") or []) + list(board.get("editions") or [])
        editions.sort(key=lambda row: (str(row.get("version") or ""), row["edition_id"]))
        main["editions"] = editions
        main["ratings"] = sorted(list(main.get("ratings") or []) + list(board.get("ratings") or []), key=lambda row: str(row.get("at") or ""))
        main["partial_material"] = list(main.get("partial_material") or []) + list(board.get("partial_material") or [])
        main["latest_edition_id"] = editions[-1]["edition_id"] if editions else None
        main["latest_version"] = editions[-1].get("version") if editions else None
        books = [book for book in books if book.get("key") != "a-place-out-of-the-rain-board-book"]
    main_groups = [book for book in books if book.get("editions") or book.get("ratings")]
    fixture_groups = [book for book in books if not book.get("editions") and not book.get("ratings")]
    return main_groups, fixture_groups


def build_html(proofs: list[dict[str, Any]], catalog: dict[str, Any], store_dir: Path, cache_root: Path,
               interactive_registry: dict[str, Any] | None = None) -> str:
    review_date = str(date.today())
    counts = catalog.get("counts") or {}
    proof_groups = group_proofs(proofs)
    proof_cards_parts = []
    earlier_count = 0
    for _title, primary, others in proof_groups:
        proof_cards_parts.append(build_proof_card(primary, Path(primary["_cache_dir"]), store_dir / primary["proof_id"]))
        if others:
            earlier_count += len(others)
            earlier_cards = "".join(
                build_compact_proof_card(item, Path(item["_cache_dir"]), store_dir / item["proof_id"])
                for item in others
            )
            proof_cards_parts.append(
                f'<details class="earlier-proofs"><summary>Earlier versions &amp; variants of {esc(_title)} ({len(others)}) — kept as history, not the current primary deliverable</summary>{earlier_cards}</details>'
            )
    proof_cards = "".join(proof_cards_parts)
    main_groups, fixture_groups = review_catalog_groups(catalog)
    group_cards = "".join(build_group_card(group, store_dir) for group in main_groups)
    fixture_cards = "".join(build_group_card(group, store_dir) for group in fixture_groups)
    interactive_html, interactive_count = build_interactive_section(store_dir, catalog, interactive_registry or {})
    return f'''<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Book deliverables review — {esc(review_date)}</title>
<style>{CSS}</style>
</head>
<body data-review-date="{esc(review_date)}">
<a class="skip" href="#proofs">Skip to proof deliverables</a>
<div class="topbar">
  <a class="brand" href="#top">Book deliverables review</a>
  <span class="save-state">Saves locally as you type</span>
  <span class="progress" id="progress"></span>
  <div class="actions">
    <button class="btn" type="button" id="export-markdown">Copy feedback for chat</button>
    <button class="btn btn-primary" type="button" id="export-json-download">Download feedback JSON</button>
    <button class="btn" type="button" id="export-json-copy">Copy JSON</button>
    <label class="btn" style="margin:0">Import JSON<input type="file" id="import-json" accept="application/json" style="display:none"></label>
    <button class="btn" type="button" id="reset-feedback">Reset</button>
  </div>
</div>
<header class="hero" id="top">
  <p class="eyebrow">Book Studio · operator review</p>
  <h1>Book deliverables review</h1>
  <p class="lede">One page to inspect every generated proof and retained edition, record exact-version feedback, and hand it back easily. Every rating and note is tied to the exact edition/proof ID shown.</p>
  <div class="stats">
    <div class="stat"><strong>{len(proof_groups)}</strong><span>proof sets ({len(proofs)} proofs incl. history)</span></div>
    <div class="stat"><strong>{interactive_count}</strong><span>interactive / web editions</span></div>
    <div class="stat"><strong>{len(main_groups)}</strong><span>book groups ({len(fixture_groups)} partial/fixture)</span></div>
    <div class="stat"><strong>{esc(counts.get("editions", 0))}</strong><span>retained editions</span></div>
    <div class="stat"><strong>{esc(counts.get("ratings", 0))}</strong><span>existing ratings</span></div>
    <div class="stat"><strong>24 + 24 + 3</strong><span>cover + illustration + interactive styles</span></div>
  </div>
  <div class="howto"><strong>How to review:</strong>
    <ol>
      <li>In each proof card, click a cover to enlarge it; use <em>Good / Maybe / No</em> and choose the best cover direction.</li>
      <li>Inspect the contact sheet and expand spreads; set a decision and 0–10 score and list the worst defects with page/cover references.</li>
      <li>Scroll to the catalog to judge older retained editions by book group; then add overall priorities and click <em>Copy feedback for chat</em> or <em>Download feedback JSON</em>.</li>
      <li>Feedback is saved in this browser only; nothing is sent automatically. Copy/download it before closing the file or switching browsers.</li>
    </ol>
  </div>
</header>
<nav class="toc" aria-label="Sections">
  <a href="#proofs">Proof library ({len(proof_groups)} sets)</a>
  <a href="#interactive">Interactive / web editions ({interactive_count})</a>
  <a href="#catalog">All book groups ({len(main_groups)})</a>
  <a href="#capabilities">System deliverables</a>
  <a href="#overall">Overall feedback</a>
</nav>
<main>
  <section id="proofs">
    <h2>Proof library</h2>
    <p class="muted">One primary card per book, with earlier versions, alternate interiors and format variants grouped below it. New proofs this round are marked. All exact bytes live in the project edition store; previews shown here are embedded for offline review.</p>
    {proof_cards}
  </section>

  <section id="interactive">
    <h2>Interactive / web editions</h2>
    <p class="muted">Self-contained web-first lessons and readers with print companions, plus the recovered earlier proofs that established the pattern. New retained editions are project-owned in the Book Studio store; recovered artifacts remain source provenance in <code>output/portfolio-2026-12-08/books</code>. Open the playable HTML to judge the interaction, phone layout, answer routing and writing/printing behaviour.</p>
    {interactive_html}
  </section>

  <section id="catalog">
    <h2>All retained books &amp; editions</h2>
    <p class="muted">Every book group in the project catalog. Existing ratings are included as context; choose the exact edition you are judging before adding feedback. Historical editions stay inside each group table rather than appearing as separate deliverables.</p>
    {group_cards}
    <details class="earlier-proofs"><summary>Partial material and production fixtures ({len(fixture_groups)}) — not book deliverables</summary>{fixture_cards}</details>
  </section>

  <section id="capabilities">
    <h2>System &amp; infrastructure deliverables</h2>
    <div class="group-card">
      <ul class="capability-list">
        <li><strong>Review round 3 — Rain illustrations back on AI image generation:</strong> replaced the rejected vector/SVG interior with twelve new local image-tools cut-paper collage scenes, upscaled with Real-ESRGAN; text pages now use an arch-window illustration and storybook typography, soft/spacious full-spread text only where measured contrast allows, native front/back matter (dedication, about the story, read-aloud questions, grown-ups note) and a full-bleed closing illustration. Retained audit-PASS <em>A Place Out of the Rain</em> v0.6.0 <code>e5e307cb…</code>.</li>
        <li><strong>Weather — technical atlas interior matching cover 3:</strong> new natural-history-atlas theme (Literata display, fine frame, plates, captions, folios), eight new local image-tools atlas-plate illustrations, live-type programmatic SVG data diagrams (water cycle, rising-air cooling, cloud families) with captions and printed sources, checked technical text/glossary/further-reading, scale/evidence note, clean author/illustrator note. Cover 2 regenerated with richer deep-teal/amber colour (no longer washed out). Retained audit-PASS <em>The Small Weather Book</em> v0.3.0 <code>b2adb8ac…</code>.</li>
        <li><strong>Clear Notes — workbook curriculum + covers:</strong> restructured print interior into Part 1 lessons, Part 2 reviews/puzzle/writing practice and Part 3 answer key, with richer designed pages and native front/back matter; Swiss cover art regenerated as a clear intentional navy-folder/cards/pencil/sticky-note still life using poster discipline. Retained audit-PASS <em>Clear Notes at Work</em> v0.3.0 <code>9ca1603b…</code>.</li>
        <li><strong>Keeper cover refinement:</strong> landscape cover v2 now sets a two-line right-aligned serif title in the calm sky (no opaque panel), with aligned rule/subtitle/byline; retained audit-PASS <em>The Keeper of Small Rooms</em> v0.2.1 <code>b6fc0e69…</code>.</li>
        <li><strong>Interactive/web workbooks — proper curriculum &amp; print companion:</strong> <code>interactive_book.py</code> adds <code>quiz</code> pages with options whose answers live only in a separate Part 3 answer key; cover/header repeat slop removed; 8.5×11 print companion CSS with compact quiz pages, ruled writing lines and two-column answer-key pages. <em>Clear Notes at Work</em> v0.3.0 retained: lesson-first <code>8b00b3f5…</code> / practice-first <code>e5439eff…</code>; <em>Say It Clearly at Work</em> v1.0.0 (Unit 2 · Six for the road) retained: interleaved-practice <code>35b3d7db…</code> / lessons-then-practice <code>1bbbe834…</code>.</li>
        <li><strong>Skills and tooling matured:</strong> book-design/illustration/cover/interactive skills now encode native book matter, AI-raster illustrations vs live-type diagrams, <code>diagrams</code> block support and source/caption validation, poster-disciplined cover review, workbook curriculum/answer-key separation, and the weather technical-nonfiction process reference. Template renderer adds a <code>diagram</code> block, atlas/storybook/workbook themes, full-page matter layouts, opaque text panels only where measured contrast requires, and improved closing pages.</li>
        <li><strong>Review organization:</strong> one primary proof card per book with earlier versions/variants collapsed; removed the rejected vector Rain proof and superseded interactive editions; recovered interactive proofs remain collapsed as provenance; board-book editions merge under <em>A Place Out of the Rain</em>; partial/fixture groups stay out of the main deliverable list.</li>
        <li><strong>Research/portfolio links:</strong> <code>~/.vrooli/research/topics/niche-book-production/runs/book-corpus-expansion-20261215/RESULTS.md</code>, <code>knowledge/BOOK-CORPUS-2026-12-15.md</code>, <code>knowledge/INTERACTIVE-BOOK-STRATEGY.md</code>.</li>
        <li><strong>Review file generator:</strong> <code>scenarios/book-studio/api/tools/build_deliverables_review.py</code> (regenerate this page as the corpus grows).</li>
      </ul>
    </div>
  </section>

  <section id="overall">
    <h2>Overall feedback</h2>
    <div class="overall-card">
      <div class="overall-grid">
        <label>Reviewer / context
          <input type="text" id="overall-reviewer" placeholder="Optional name or context">
        </label>
        <label>Overall readiness
          <span class="muted small" style="font-weight:400">Use the per-proof and per-group forms above for decisions. Use the space below for cross-cutting priorities.</span>
        </label>
      </div>
      <label>Priority fixes / direction for the next round
        <textarea id="overall-priorities" rows="3" placeholder="What should the team focus on next? Which categories or exact cover IDs matter most?"></textarea>
      </label>
      <label style="margin-top:.55rem">Anything else (general notes)
        <textarea id="overall-notes" rows="3" placeholder="Ideas, boundaries, references to compare against, or decisions for other books."></textarea>
      </label>
      <label style="margin-top:.55rem">Feedback on system / tooling deliverables
        <textarea id="overall-systemNotes" rows="3" placeholder="Comments on styles, proof builder, renderer, cover composer, workflow or evidence."></textarea>
      </label>
      <p class="small muted" style="margin:.7rem 0 0">When finished, click <strong>Copy feedback for chat</strong> or <strong>Download feedback JSON</strong> in the top bar.</p>
    </div>
    <p class="footer">Generated {esc(review_date)} from the Book Studio edition catalog ({esc(store_dir)}) and proof library cache ({esc(cache_root)}). Unrated proofs are not approved releases; calibrated critic/peer review and physical proofs remain open.</p>
  </section>
</main>
<div id="lightbox" role="dialog" aria-modal="true" aria-label="Image preview">
  <button id="lightbox-close" type="button">Close ×</button>
  <div id="lightbox-inner"><img id="lightbox-img" src="" alt=""><div id="lightbox-caption"></div></div>
</div>
<div id="toast" role="status" aria-live="polite"></div>
<script>{JS}</script>
</body>
</html>'''


def load_proofs(cache_root: Path) -> list[dict[str, Any]]:
    index_path = cache_root / "index.json"
    if not index_path.is_file():
        raise SystemExit(f"proof library index missing: {index_path}")
    index = json.loads(index_path.read_text(encoding="utf-8"))
    proofs = []
    for summary in index.get("proofs") or []:
        proof_id = summary.get("proof_id")
        if not proof_id:
            continue
        proof_path = cache_root / proof_id / "proof.json"
        if not proof_path.is_file():
            continue
        proof = json.loads(proof_path.read_text(encoding="utf-8"))
        proof["_cache_dir"] = str(cache_root / proof_id)
        proofs.append(proof)

    def order_key(proof: dict[str, Any]) -> tuple[int, str, str]:
        new_rank = 0 if proof["proof_id"] in NEW_PROOF_IDS else 1
        return (new_rank, str(proof.get("title") or ""), str(proof.get("version") or ""))

    # Preferred review order: new cross-category proofs first, then latest picture
    # book, earlier picture book and board book.
    preferred = [
        "087052228b3d3933a13f94124f81889cc3214ef4bc8067e5da21aaeefedc4362",
        "0a96df98347bbed758dd6b17eaf5e1e6db2496d2ab658422277b3ba126bf68e8",
        "4cfa88b037305c22b2ce185d286f7052c68555620290a04ca992a06fa0fdc408",
        "8ef6a07314ac59388863be763e05b63b568b3549b054c4eb662c036a0fec40b8",
        "bf548b11a674cddec57408a37382a554ff8f403a4fb6083e2320720488575523",
        "3589d0bdd118544b6906b9138ab9f5a873537fbfab0525788df5b8652328a558",
    ]
    rank = {proof_id: index for index, proof_id in enumerate(preferred)}
    proofs.sort(key=lambda proof: (rank.get(proof["proof_id"], len(preferred)), *order_key(proof)))
    return proofs


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--proofs-dir", type=Path, default=PROOF_CACHE_DEFAULT)
    parser.add_argument("--store-dir", type=Path, default=Path.home() / ".vrooli" / "data" / "vrooli" / "book-studio" / "editions")
    parser.add_argument("--catalog", type=Path, default=CATALOG_DEFAULT)
    parser.add_argument("--interactive-sources", type=Path, default=INTERACTIVE_SOURCES_DEFAULT)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    cache_root = args.proofs_dir.expanduser().resolve()
    store_dir = args.store_dir.expanduser().resolve()
    catalog_path = args.catalog.expanduser().resolve()
    if not catalog_path.is_file():
        raise SystemExit(f"catalog missing: {catalog_path}")
    catalog = json.loads(catalog_path.read_text(encoding="utf-8"))
    proofs = load_proofs(cache_root)
    sources_path = args.interactive_sources.expanduser().resolve()
    registry = json.loads(sources_path.read_text(encoding="utf-8")) if sources_path.is_file() else {}
    document = build_html(proofs, catalog, store_dir, cache_root, registry)
    output = args.output.expanduser().resolve()
    output.parent.mkdir(parents=True, exist_ok=True)
    output.write_text(document, encoding="utf-8")
    print(f"wrote {output} ({output.stat().st_size / 1024 / 1024:.1f} MB, {len(proofs)} proofs)")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
