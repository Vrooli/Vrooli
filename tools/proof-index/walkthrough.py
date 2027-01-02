"""Build a simple visual + video walkthrough for an exact book proof.

The walkthrough is a reviewer aid, not a new canonical artifact: the Book Studio
edition still owns the book bytes. It renders one cover-first HTML deck and one
short MP4 from the retained proof spreads, plus a plain-language "what to look
for / how to rate" guide based on the book type. Captions are pulled from the
edition source, so the walkthrough shows the actual submitted book, not a mockup.

Usage:
  python3 tools/proof-index/walkthrough.py \
    --index output/proof-index.json --ref clear-notes-at-work@v0.1.0 \
    --out-dir ~/.vrooli/data/vrooli/book-studio/editions/<edition-id>/presentation
"""
from __future__ import annotations

import argparse
import html
import json
import shutil
import subprocess
import tempfile
from pathlib import Path


RATING_GUIDE = (
    "Rate production readiness 1–10 against a publishable version, not against earlier versions. "
    "10 = ready to publish; 7–9 = close, with fixable issues; 4–6 = substantial revision needed; "
    "1–3 = rework. Use the feedback box for concrete defects, not just a number."
)


def _load(path):
    try:
        return json.loads(Path(path).read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError):
        return None


def _text_from_blocks(blocks, limit=260):
    pieces = []

    def walk(value):
        if len(" ".join(pieces)) >= limit:
            return
        if isinstance(value, str):
            text = value.strip()
            if text and text not in pieces:
                pieces.append(text)
        elif isinstance(value, list):
            for item in value:
                walk(item)
        elif isinstance(value, dict):
            for key in ("text", "title", "heading", "label"):
                if isinstance(value.get(key), str):
                    walk(value[key])
                    break
            if len(" ".join(pieces)) < limit and isinstance(value.get("items"), list):
                walk(value["items"][:4])
    walk(blocks)
    text = " ".join(" ".join(pieces).split())
    return text if len(text) <= limit else text[: limit - 1].rstrip() + "…"


def _spread_caption(spread):
    if isinstance(spread.get("copy"), str) and spread["copy"].strip():
        text = " ".join(spread["copy"].split())
    else:
        pages = spread.get("pages") if isinstance(spread.get("pages"), dict) else {}
        chunks = []
        if spread.get("heading"):
            chunks.append(str(spread["heading"]))
        for side in ("left", "right"):
            page = pages.get(side)
            if isinstance(page, dict):
                if page.get("heading"):
                    chunks.append(str(page["heading"]))
                if page.get("blocks"):
                    chunks.append(_text_from_blocks(page["blocks"]))
        if not chunks and spread.get("blocks"):
            chunks.append(_text_from_blocks(spread["blocks"]))
        if not chunks and spread.get("art_reference"):
            chunks.append(str((spread["art_reference"] or {}).get("alt") or ""))
        text = " ".join(" ".join(chunks).split())
    return text if len(text) <= 320 else text[:319].rstrip() + "…"


def _guidance(template_id, title=""):
    tid = (template_id or "").casefold()
    if tid in {"picture-book", "board-book", "early-reader"}:
        focus = [
            "Story: a clear beginning, middle, and satisfying ending; read-aloud rhythm; the last page closes the promise of the first.",
            "Text and art: large comfortable type designed into the page (not pasted onto blank white), illustrations that carry the story, and words a child can follow.",
            "Book feel: spread-by-spread pacing and page turns, complete front and back matter, and the cover doing real work.",
            "Cover: one legible focal image, title readable at thumbnail size, style matches the interior.",
            "Production: trim, margins, gutter, colour, no clipped or overlapping text; whole-book PDF is the exact thing to review.",
        ]
    elif tid in {"novel", "chapter-book", "comics-graphic-novel", "manga", "webtoon"}:
        focus = [
            "Narrative: opening hook, momentum through chapters, scene breaks that read cleanly, and an ending that pays off the story.",
            "Typography: comfortable measure and leading, consistent margins, running heads/folios, chapter openers.",
            "Plates/art: placed where the story earns them, clearly reproduced, consistent with the book's tone.",
            "Book feel: front matter, credits, back matter and author notes feel like a real published edition.",
            "Cover: genre and tone are clear at thumbnail size; title and author are legible.",
        ]
    elif tid in {"exercise-workbook", "activity-workbook", "workbook", "prompt-journal", "journal"}:
        focus = [
            "Promise: one clear job the workbook helps the reader do; the 'how to use' page sets honest expectations.",
            "Lesson sequence: explanation, worked example, practice, review/answer key. Each spread should have an obvious next action.",
            "Usability: enough writing/working space, readable type, answer key easy to find, labels clear when printed.",
            "Diagrams: each visual teaches the lesson; no decorative filler and no tiny unreadable labels.",
            "Cover and production: cover clearly says what the workbook is and who it serves; print/binding margins hold up.",
        ]
    elif tid in {"illustrated-nonfiction", "nonfiction"}:
        focus = [
            "Explanation: a clear question/thesis, logical sequence, and a concrete takeaway the reader can use.",
            "Accuracy and sources: claims match the supplied sources; caveats are honest; no misleading diagram.",
            "Visuals: diagrams/illustrations teach the concept and integrate with the typography.",
            "Reader action: field notes or activities are practical, safe, and clearly explained.",
            "Cover and production: cover communicates the subject and audience; print type, margins, and colour hold up.",
        ]
    else:
        focus = [
            "Does the piece deliver its promised outcome in the form a real reader could use?",
            "Are typography, layout, and illustration integrated rather than pasted on?",
            "Does the cover or first screen make the subject and audience clear?",
            "Are sources, rights, and caveats honest and complete?",
            "Open the whole-book file: print geometry, margins, and page flow must hold up.",
        ]
    return focus


def _chrome_screenshot(source_html, output_png, window="1280,720"):
    chrome = shutil.which("google-chrome") or shutil.which("chromium") or shutil.which("chromium-browser")
    if not chrome:
        return False
    with tempfile.TemporaryDirectory(prefix="proof-walk-chrome-") as profile:
        command = [
            chrome, "--headless", "--no-sandbox", "--disable-gpu", "--disable-dev-shm-usage",
            "--hide-scrollbars", "--force-device-scale-factor=1", f"--window-size={window}",
            "--default-background-color=00000000", f"--user-data-dir={profile}",
            f"--screenshot={output_png}", Path(source_html).resolve().as_uri(),
        ]
        result = subprocess.run(command, capture_output=True, text=True)
        return result.returncode == 0 and Path(output_png).is_file()


def _slide_html(slide, css):
    return f"""<!doctype html><html><head><meta charset="utf-8"><style>{css}</style></head>
<body><section class="slide {html.escape(slide.get('kind') or '')}">{slide['body']}</section></body></html>"""


def _deck_css():
    return """
*{box-sizing:border-box}
html,body{margin:0;padding:0;background:#17231f;font-family:'DejaVu Sans',system-ui,sans-serif;color:#18332b}
.slide{width:1280px;height:720px;padding:44px 56px;background:#f6f3ea;position:relative;overflow:hidden;display:flex;flex-direction:column}
.slide.cover{background:#183b34;color:#f6f3ea}
.eyebrow{font-size:17px;letter-spacing:.14em;text-transform:uppercase;opacity:.72;margin:0 0 8px}
h1{font-size:46px;line-height:1.08;margin:0 0 14px;font-weight:700}
h2{font-size:30px;line-height:1.15;margin:0 0 10px}
.meta{font-size:18px;opacity:.82;margin:0 0 10px}
.cover-grid{display:grid;grid-template-columns:470px 1fr;gap:38px;flex:1;align-items:center}
.cover img{width:100%;height:590px;object-fit:contain;border-radius:8px;box-shadow:0 16px 36px rgba(0,0,0,.35);background:#fff}
.cover-points{font-size:20px;line-height:1.45}
.cover-points li{margin:0 0 12px}
.split{display:grid;grid-template-columns:1.35fr 1fr;gap:28px;flex:1;align-items:center;min-height:0}
.shot{width:100%;height:560px;object-fit:contain;background:#fff;border:1px solid #c4d1c5;border-radius:8px;padding:6px}
.caption{font-size:22px;line-height:1.42}
.caption p{margin:0 0 16px}
.spread-no{font-size:17px;letter-spacing:.12em;text-transform:uppercase;color:#5a7367;margin-bottom:10px}
.footer{position:absolute;left:56px;right:56px;bottom:22px;font-size:15px;color:#4c6559;display:flex;justify-content:space-between;gap:20px}
.slide.cover .footer{color:#c9dcd1}
.covers-row{display:flex;gap:22px;flex:1;align-items:center}
.cover-card{flex:1;min-width:0;text-align:center}
.cover-card img{width:100%;height:500px;object-fit:contain;background:#fff;border-radius:8px;box-shadow:0 10px 24px rgba(0,0,0,.22)}
.cover-card strong{display:block;margin-top:12px;font-size:20px}
.rating-grid{display:grid;grid-template-columns:1.25fr 1fr;gap:30px;flex:1;align-items:start}
.focus{font-size:21px;line-height:1.42;margin:0;padding-left:22px}
.focus li{margin:0 0 13px}
.scale{background:#fff;border:2px solid #b9cabd;border-radius:12px;padding:22px;font-size:20px;line-height:1.45}
.scale strong{display:block;font-size:23px;margin-bottom:11px}
"""


def build_walkthrough(index, ref, out_dir, *, build_video=True):
    """Create walkthrough.html, slide PNGs and walkthrough.mp4 from one linked Book Studio proof."""
    if "@" not in ref:
        raise ValueError("ref must be deliverable_id@version")
    deliverable_id, version = ref.split("@", 1)
    entry = next((row for row in index["deliverables"]["entries"]
                  if row.get("deliverable_id") == deliverable_id and row.get("version") == version
                  and row.get("status") == "verified"), None)
    if entry is None:
        raise ValueError(f"no verified deliverable record for {ref}")
    home = Path(index.get("runtime_home") or Path.home() / ".vrooli").expanduser()
    cache_root = home / "cache/vrooli/book-studio/proofs"
    edition_id = None
    book_row = None
    for row in index.get("book_studio", {}).get("editions", []):
        refs = row.get("deliverable_refs") or []
        if ref in refs or deliverable_id in refs:
            edition_id = row.get("source_id") or row.get("edition_id")
            book_row = row
            break
    if edition_id is None:
        parts = Path(entry.get("path") or "").parts
        if parts and len(parts[0]) == 64:
            edition_id = parts[0]
            book_row = {"source_id": edition_id}
    if not edition_id:
        raise ValueError(f"{ref} is not linked to a Book Studio proof edition")
    proof_path = cache_root / edition_id / "proof.json"
    proof = _load(proof_path)
    if not proof:
        raise ValueError(f"Book Studio proof record missing: {proof_path}")
    assets_dir = cache_root / edition_id / "assets"
    owner = Path(entry.get("owner") or "")
    edition_dir = owner / edition_id if owner.name == "editions" else Path(entry.get("path") or "").parent.parent
    source = _load(edition_dir / "source.json") or {}
    source_spreads = source.get("spreads") or []
    captions = {str(s.get("id")): _spread_caption(s) for s in source_spreads if isinstance(s, dict)}
    template_id = proof.get("template_id") or entry.get("template_id")
    title = proof.get("title") or entry.get("title") or deliverable_id
    page_count = proof.get("page_count") or source.get("page_count")
    audit = proof.get("audit") or {}
    audit_ok = audit.get("passed") if isinstance(audit, dict) else None
    focus = _guidance(template_id, title)
    out = Path(out_dir).expanduser()
    out.mkdir(parents=True, exist_ok=True)
    assets_out = out / "assets"
    assets_out.mkdir(exist_ok=True)

    def copy_asset(source_path, name):
        source_path = Path(source_path)
        target = assets_out / name
        if source_path.is_file():
            if not target.exists() or target.stat().st_size != source_path.stat().st_size:
                shutil.copyfile(source_path, target)
            return f"assets/{name}"
        return None

    covers = proof.get("covers") or []
    cover_assets = []
    for i, cover in enumerate(covers, 1):
        front = copy_asset(assets_dir / str(cover.get("front_asset") or ""), f"cover-{i:02d}.png")
        if front:
            cover_assets.append({"asset": front, "name": cover.get("style_name") or cover.get("style_id") or f"Cover {i}"})
    spread_specs = []
    for spread in proof.get("spreads") or []:
        asset = spread.get("asset")
        if not asset:
            continue
        copied = copy_asset(assets_dir / asset, f"spread-{len(spread_specs)+1:02d}.png")
        if not copied:
            continue
        number = spread.get("spread") or len(spread_specs) + 1
        spread_id = spread.get("id") or f"spread-{number}"
        caption = captions.get(str(spread_id))
        if not caption:
            candidates = [s.get("id") for s in source_spreads]
            if len(candidates) >= number:
                caption = captions.get(str(candidates[number - 1]))
        if not caption:
            for scene in proof.get("scenes") or []:
                if isinstance(scene, dict) and scene.get("alt"):
                    caption = str(scene["alt"])
                    break
        pages = spread.get("pages") or []
        page_label = f"pages {pages[0]}–{pages[-1]}" if isinstance(pages, list) and pages else ""
        spread_specs.append({"asset": copied, "number": number, "caption": caption or f"Spread {number}",
                             "page_label": page_label})
    if not cover_assets:
        for cover in proof.get("scenes") or []:
            asset = copy_asset(assets_dir / str(cover.get("asset") or ""), "cover-01.jpg")
            if asset:
                cover_assets.append({"asset": asset, "name": "Interior scene"})
                break
    whole_book = edition_dir / "whole-book.pdf"
    if not whole_book.is_file():
        candidate = assets_dir / "whole-book.pdf"
        if candidate.is_file():
            whole_book = candidate
    whole_book_href = whole_book.as_uri() if whole_book.is_file() else Path(entry.get("path") or "").as_uri()
    audit_text = "audit passed" if audit_ok else ("audit failed" if audit_ok is False else "audit not available")
    footer = "Vrooli proof walkthrough · whole-book review · rate production readiness, not prior versions"

    slides = []
    cover_img = f'<img src="{html.escape(cover_assets[0]["asset"])}" alt="Book cover">' if cover_assets else ""
    points = "".join(f"<li>{html.escape(item)}</li>" for item in focus[:3])
    slides.append({
        "kind": "cover",
        "caption": f"{title} {version}",
        "body": (
            f'<p class="eyebrow">Whole-book proof walkthrough · {html.escape(str(template_id or "book"))}</p>'
            f'<div class="cover-grid"><div class="cover">{cover_img}</div><div>'
            f'<h1>{html.escape(title)}</h1><p class="meta">{html.escape(version)} · {html.escape(str(page_count or "?"))} pages · '
            f'{html.escape(audit_text)}</p><p class="meta">What this video shows: the cover, interior spreads in reading order, and the rating guide.</p>'
            f'<ul class="cover-points">{points}</ul></div></div>'
            f'<div class="footer"><span>{html.escape(footer)}</span><span>1 / {{total}}</span></div>'
        ),
    })
    if len(cover_assets) > 1:
        cards = "".join(
            f'<div class="cover-card"><img src="{html.escape(c["asset"])}" alt=""><strong>{html.escape(c["name"])}</strong></div>'
            for c in cover_assets[:4])
        slides.append({
            "kind": "covers",
            "caption": "Cover options",
            "body": (
                f'<p class="eyebrow">Cover options</p><h2>Pick one cover direction; the operator chooses if any is publication-ready</h2>'
                f'<div class="covers-row">{cards}</div>'
                f'<div class="footer"><span>Check title legibility at thumbnail size and match to the interior.</span><span>2 / {{total}}</span></div>'
            ),
        })
    for spec in spread_specs:
        page_note = f" · {spec['page_label']}" if spec["page_label"] else ""
        slides.append({
            "kind": "spread",
            "caption": spec["caption"],
            "body": (
                f'<p class="eyebrow">Spread {spec["number"]}{page_note}</p>'
                f'<div class="split"><img class="shot" src="{html.escape(spec["asset"])}" alt="Book spread {spec["number"]}">'
                f'<div class="caption"><div class="spread-no">What you are seeing</div><p>{html.escape(spec["caption"])}</p>'
                f'<div class="scale"><strong>Look for</strong>{html.escape(focus[1] if len(focus) > 1 else focus[0])}</div></div></div>'
                f'<div class="footer"><span>{html.escape(footer)}</span><span>{{page}} / {{total}}</span></div>'
            ),
        })
    focus_items = "".join(f"<li>{html.escape(item)}</li>" for item in focus)
    slides.append({
        "kind": "rating",
        "caption": "What to look for and how to rate",
        "body": (
            f'<p class="eyebrow">What to look for · how to rate</p>'
            f'<div class="rating-grid"><div><h2>Reviewer checklist</h2><ul class="focus">{focus_items}</ul></div>'
            f'<div class="scale"><strong>Production-readiness rating (1–10)</strong>'
            f'<p>{html.escape(RATING_GUIDE)}</p>'
            f'<p><b>Decision:</b> show in partner view only after an explicit operator approval; otherwise keep private or send back for revision.</p></div></div>'
            f'<div class="footer"><span>Open the whole-book PDF after this walkthrough to check pages at full size.</span><span>{{page}} / {{total}}</span></div>'
        ),
    })
    total = len(slides)
    for i, slide in enumerate(slides, 1):
        slide["body"] = slide["body"].replace("{total}", str(total)).replace("{page}", str(i))

    css = _deck_css()
    deck = [
        "<!doctype html><html lang=\"en\"><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">",
        f"<title>{html.escape(title)} {html.escape(version)} · proof walkthrough</title><style>{css}"
        "body{background:#eef2eb;padding:24px}.slide{margin:0 auto 24px;box-shadow:0 8px 24px rgba(0,0,0,.18);border-radius:10px}"
        "a{color:#195c47}</style></head><body>",
        f'<p style="max-width:1280px;margin:0 auto 16px;font:18px system-ui;color:#18332b">'
        f'<b>{html.escape(title)} {html.escape(version)}</b> · {len(spread_specs)} spreads · '
        f'<a href="{html.escape(whole_book_href)}">Open the whole-book PDF (cover + interior, {page_count or "?"} pages) ↗</a> · '
        f'<a href="walkthrough.mp4">Download walkthrough video</a></p>',
    ]
    for slide in slides:
        deck.append(f'<section class="slide {html.escape(slide["kind"])}">{slide["body"]}</section>')
    deck.append("</body></html>")
    html_path = out / "walkthrough.html"
    html_path.write_text("\n".join(deck), encoding="utf-8")

    video_path = out / "walkthrough.mp4"
    video_built = False
    if build_video and slides and shutil.which("ffmpeg"):
        slide_dir = out / "slides"
        if slide_dir.exists():
            shutil.rmtree(slide_dir)
        slide_dir.mkdir()
        rendered = []
        for i, slide in enumerate(slides, 1):
            slide_file = slide_dir / f"slide-{i:02d}.html"
            screenshot_slide = dict(slide)
            screenshot_slide["body"] = slide["body"].replace(
                'src="assets/', f'src="{assets_out.resolve().as_uri()}/')
            slide_file.write_text(_slide_html(screenshot_slide, css), encoding="utf-8")
            png = slide_dir / f"slide-{i:02d}.png"
            if _chrome_screenshot(slide_file, png):
                rendered.append(png)
        if rendered:
            list_file = slide_dir / "concat.txt"
            lines = []
            for png in rendered:
                lines.append(f"file '{png.resolve().as_posix()}'")
                lines.append("duration 5")
            # ffmpeg concat ignores the final duration unless the file is repeated.
            lines.append(f"file '{rendered[-1].resolve().as_posix()}'")
            list_file.write_text("\n".join(lines) + "\n", encoding="utf-8")
            command = [
                "ffmpeg", "-y", "-loglevel", "error", "-f", "concat", "-safe", "0", "-i", str(list_file),
                "-vf", "fps=30,format=yuv420p", "-c:v", "libx264", "-preset", "veryfast", "-crf", "25",
                "-movflags", "+faststart", str(video_path),
            ]
            result = subprocess.run(command, capture_output=True, text=True)
            video_built = result.returncode == 0 and video_path.is_file()
    return {
        "ref": ref,
        "edition_id": edition_id,
        "template_id": template_id,
        "title": title,
        "html": str(html_path),
        "video": str(video_path) if video_built else None,
        "whole_book": str(whole_book) if whole_book.is_file() else None,
        "covers": [c["asset"] for c in cover_assets],
        "spreads": len(spread_specs),
        "slides": len(slides),
    }


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--index", required=True)
    parser.add_argument("--ref", required=True, help="deliverable_id@version")
    parser.add_argument("--out-dir", required=True)
    parser.add_argument("--no-video", action="store_true")
    args = parser.parse_args(argv)
    index = _load(args.index)
    if not isinstance(index, dict):
        raise SystemExit(f"cannot read proof index: {args.index}")
    result = build_walkthrough(index, args.ref, args.out_dir, build_video=not args.no_video)
    print(json.dumps(result, indent=2))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
