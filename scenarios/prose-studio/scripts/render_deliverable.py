#!/usr/bin/env python3
"""Render a Prose Studio document into a durable, self-contained deliverable.

Prose is text *and* presentation. A finished document is rarely just a string:
it is a blog with an embedded chart, a script with a storyboard image, a report
with a diagram. This tool renders one document (or one text file) into a
deliverable directory under the scenario's declared `deliverables` storage:

    <owner>/deliverables/<id>/
        index.html        self-contained (images/charts embedded), ready to view
        index.md          the Markdown source, assets referenced alongside
        index.pdf         optional, from headless Chrome
        assets/           the copied raster assets
        deliverable.json  a manifest of what was written

The owner path is never hardcoded: pass `--owner <scenario data dir>` or
`--runtime-home <runtime home>` (which resolves `<home>/data/vrooli/prose-studio`),
exactly as `tools/deliverable-records` does. This keeps the artifact location a
runtime argument, not a literal in scenario code.
"""

from __future__ import annotations

import argparse
import base64
import json
import mimetypes
import shutil
import subprocess
import sys
import tempfile
import urllib.request
from pathlib import Path

CHROME_CANDIDATES = ("google-chrome", "chromium", "chromium-browser")
RASTER = {".png", ".jpg", ".jpeg", ".gif", ".webp"}
SCENARIO = "prose-studio"


class DeliverableError(RuntimeError):
    """A user-facing deliverable contract failure."""


def paragraphs(text: str) -> list[str]:
    return [p.strip() for p in text.replace("\r\n", "\n").split("\n\n") if p.strip()]


def html_escape(text: str) -> str:
    return (text.replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;"))


def read_asset(path: Path) -> tuple[str, str]:
    """Return (kind, payload): kind is 'svg' with inline markup, or 'data' with a data URI."""
    suffix = path.suffix.lower()
    if suffix == ".svg":
        return "svg", path.read_text()
    if suffix in RASTER:
        mime = mimetypes.guess_type(path.name)[0] or "application/octet-stream"
        return "data", f"data:{mime};base64,{base64.b64encode(path.read_bytes()).decode()}"
    raise DeliverableError(f"unsupported asset type {suffix!r} (svg or a raster image)")


def figure(kind: str, payload: str, caption: str) -> str:
    if kind == "svg":
        body = payload
    else:
        body = f'<img src="{payload}" alt="{html_escape(caption)}">'
    cap = f'<figcaption>{html_escape(caption)}</figcaption>' if caption else ""
    return f"<figure>{body}{cap}</figure>"


def render_html(title: str, byline: str, text: str, assets: list[tuple[Path, str]]) -> str:
    parts = [
        "<!doctype html>",
        '<html lang="en"><head><meta charset="utf-8">',
        f"<title>{html_escape(title)}</title>",
        "<style>body{max-width:44rem;margin:3rem auto;padding:0 1rem;font:18px/1.6 Georgia,serif;color:#1a1a1a}"
        "h1{font-size:2rem;line-height:1.2}.byline{color:#666;margin:.2rem 0 2rem}"
        "figure{margin:2rem 0}figure svg,figure img{max-width:100%;height:auto}"
        "figcaption{color:#666;font-size:.9rem;margin-top:.4rem}</style>",
        "</head><body>",
        f"<h1>{html_escape(title)}</h1>",
    ]
    if byline:
        parts.append(f'<p class="byline">{html_escape(byline)}</p>')
    for para in paragraphs(text):
        parts.append(f"<p>{html_escape(para)}</p>")
    for path, caption in assets:
        kind, payload = read_asset(path)
        parts.append(figure(kind, payload, caption))
    parts.append("</body></html>")
    return "\n".join(parts)


def render_markdown(title: str, byline: str, text: str, assets: list[tuple[str, str]]) -> str:
    lines = [f"# {title}", ""]
    if byline:
        lines += [f"*{byline}*", ""]
    lines += [text.strip(), ""]
    for name, caption in assets:
        lines += [f"![{caption}](assets/{name})", ""]
        if caption:
            lines += [f"*{caption}*", ""]
    return "\n".join(lines).strip() + "\n"


def to_pdf(html_path: Path, pdf_path: Path) -> bool:
    chrome = next((shutil.which(c) for c in CHROME_CANDIDATES if shutil.which(c)), None)
    if not chrome:
        return False
    with tempfile.TemporaryDirectory() as profile:
        result = subprocess.run(
            [chrome, "--headless", "--no-sandbox", "--disable-gpu",
             f"--user-data-dir={profile}", "--no-pdf-header-footer",
             f"--print-to-pdf={pdf_path}", html_path.as_uri()],
            capture_output=True, text=True, timeout=180)
    return result.returncode == 0 and pdf_path.exists()


def resolve_owner(args: argparse.Namespace) -> Path:
    if args.owner:
        return Path(args.owner).expanduser()
    if args.runtime_home:
        return Path(args.runtime_home).expanduser() / "data" / "vrooli" / SCENARIO
    raise DeliverableError("pass --owner <scenario data dir> or --runtime-home <runtime home>")


def fetch_document(document_id: str) -> tuple[str, str]:
    """Return (title, assembled_text) from the running service via its API."""
    payload = json.dumps({"id": document_id}).encode()
    request = urllib.request.Request(
        "http://localhost:19323/vrooli.prose_studio.v1.prose.ProseStudioService/GetDocument",
        data=payload, headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(request, timeout=60) as response:
        body = json.load(response)
    doc = body.get("document", body)
    if body.get("code"):
        raise DeliverableError(f"{body['code']}: {body.get('message')}")
    return doc.get("title", document_id), doc.get("assembledText", "") or ""


def render(args: argparse.Namespace) -> dict:
    if args.document_id:
        title, text = fetch_document(args.document_id)
        ident = args.document_id
    elif args.text_file:
        text = Path(args.text_file).read_text()
        ident = Path(args.text_file).stem
    else:
        raise DeliverableError("pass --document-id or --text-file")
    if args.title:
        title = args.title
    elif not args.document_id:
        title = ident

    assets: list[tuple[Path, str]] = []
    for spec in args.asset or []:
        path_str, _, caption = spec.partition("::")
        path = Path(path_str)
        if not path.exists():
            raise DeliverableError(f"asset not found: {path}")
        assets.append((path, caption.strip()))

    owner = resolve_owner(args)
    outdir = owner / "deliverables" / ident
    (outdir / "assets").mkdir(parents=True, exist_ok=True)

    html = render_html(title, args.byline or "", text, assets)
    (outdir / "index.html").write_text(html)
    md_assets: list[tuple[str, str]] = []
    for path, caption in assets:
        shutil.copy2(path, outdir / "assets" / path.name)
        md_assets.append((path.name, caption))
    (outdir / "index.md").write_text(render_markdown(title, args.byline or "", text, md_assets))

    pdf_written = args.pdf and to_pdf(outdir / "index.html", outdir / "index.pdf")
    manifest = {
        "document_id": ident,
        "title": title,
        "words": len(text.split()),
        "html": str(outdir / "index.html"),
        "markdown": str(outdir / "index.md"),
        "pdf": str(outdir / "index.pdf") if pdf_written else None,
        "assets": [p.name for p, _ in assets],
    }
    (outdir / "deliverable.json").write_text(json.dumps(manifest, indent=1))
    return manifest


def parse_args(argv: list[str]) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Render a document into a durable deliverable")
    parser.add_argument("--document-id", help="document id to fetch from the running service")
    parser.add_argument("--text-file", help="path to assembled text to render instead")
    parser.add_argument("--title")
    parser.add_argument("--byline")
    parser.add_argument("--asset", action="append", help="PATH[::CAPTION] to embed (repeatable)")
    parser.add_argument("--owner", help="scenario data dir (deliverables/<id> is created under it)")
    parser.add_argument("--runtime-home", help="runtime home; resolves <home>/data/vrooli/prose-studio")
    parser.add_argument("--pdf", action="store_true", help="also render a PDF via headless Chrome")
    parser.add_argument("--json", action="store_true")
    return parser.parse_args(argv)


def main(argv: list[str]) -> int:
    args = parse_args(argv)
    try:
        manifest = render(args)
    except (DeliverableError, urllib.error.URLError) as exc:
        print(f"error: {exc}", file=sys.stderr)
        return 2
    print(json.dumps(manifest, indent=1) if args.json else manifest["html"])
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
