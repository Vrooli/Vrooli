"""Render durable per-group evidence pages from an evidence-groups catalog.

The portfolio proof presentation gives one overview of many groups. This command writes a small,
self-contained review page per group item (with relative preview assets) into an owner directory,
so each UX or website proof can be registered as an exact-version deliverable and opened directly
from the proof review queue without copying canonical scenario-owned bytes.
"""
from __future__ import annotations

import argparse
import html
import json
import shutil
from pathlib import Path


def _esc(value):
    return html.escape(str(value if value is not None else ""), quote=True)


def _resolve(path, repo_root):
    text = str(path)
    if text.startswith(("http://", "https://")):
        return text
    p = Path(text).expanduser()
    if not p.is_absolute():
        p = Path(repo_root) / p
    return p


def _href(path, repo_root):
    if not path:
        return ""
    text = str(path)
    if text.startswith(("http://", "https://")):
        return text
    p = _resolve(text, repo_root)
    try:
        return p.resolve().as_uri()
    except (OSError, ValueError):
        return text


def _link(label, path, repo_root):
    href = _href(path, repo_root)
    return f'<a href="{_esc(href)}" target="_blank" rel="noopener">{_esc(label)}</a>' if href else _esc(label)


CSS = r"""
:root{--paper:#f4f1e9;--ink:#1d2a2f;--muted:#627077;--accent:#a04a2f;--accent2:#1f6f78;--card:#fffdf8;--line:#d9d1c2}
*{box-sizing:border-box}body{margin:0;background:var(--paper);color:var(--ink);font:16px/1.55 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,Helvetica,Arial,sans-serif}
main{max-width:1120px;margin:auto;padding:1.6rem 1.1rem 4rem}a{color:var(--accent)}code{font:.82em ui-monospace,Menlo,monospace;background:#ece7dc;padding:.1em .3em;border-radius:4px;overflow-wrap:anywhere}
.kicker{font-size:.72rem;text-transform:uppercase;letter-spacing:.12em;font-weight:800;color:var(--accent);margin:.2rem 0}
h1{font-family:Georgia,serif;font-size:clamp(2rem,5vw,3.3rem);line-height:1;letter-spacing:-.03em;margin:.2rem 0 .6rem}
.lede{color:#34474d;max-width:850px}.objective{background:#f6f1e4;border-left:3px solid var(--accent);padding:.6rem .75rem;border-radius:0 8px 8px 0;margin:.9rem 0}
.compare{display:grid;grid-template-columns:1fr 1fr;gap:.85rem;margin:.9rem 0}.panel{background:var(--card);border:1px solid var(--line);border-radius:12px;overflow:hidden}.panel.proposed{border-top:4px solid var(--accent)}.panel.inflight{border-top:4px solid var(--accent2)}
.panel img{display:block;width:100%;max-height:520px;object-fit:contain;object-position:top center;background:#e9e4d9}.panel figcaption{padding:.55rem .7rem;font-size:.82rem;display:grid;gap:.15rem}.panel span,.panel small{color:var(--muted);overflow-wrap:anywhere}
.images{display:grid;grid-template-columns:repeat(auto-fit,minmax(260px,1fr));gap:.8rem;margin:.9rem 0}.images figure{margin:0;background:var(--card);border:1px solid var(--line);border-radius:12px;padding:.45rem}.images img{display:block;width:100%;max-height:420px;object-fit:contain;object-position:top center;background:#fff;border-radius:6px}.images figcaption{font-size:.78rem;color:var(--muted);padding-top:.25rem}
.proves{background:var(--card);border:1px dashed #cfc4b0;border-radius:10px;padding:.7rem .85rem;margin:.9rem 0}.proves ul{margin:.35rem 0 0;padding-left:1.2rem}.links{line-height:1.8;font-size:.9rem}.back{font-size:.85rem}
@media(max-width:720px){.compare{grid-template-columns:1fr}}
"""


def _page(title, kicker, objective, summary, media_html, proves, links, back, repo_root):
    prove_html = "".join(f"<li>{_esc(p)}</li>" for p in proves or [])
    link_html = " · ".join(_link(l.get("label"), l.get("path"), repo_root) for l in links or [])
    return f'''<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>{_esc(title)}</title><style>{CSS}</style></head><body><main>
<p class="back">{_link("← Back to evidence index", back, repo_root)}</p>
<p class="kicker">{_esc(kicker)}</p><h1>{_esc(title)}</h1>
<p class="objective"><strong>Why it matters:</strong> {_esc(objective)}</p>
<p class="lede">{_esc(summary)}</p>
{media_html}
<div class="proves"><strong>What this proves right now</strong><ul>{prove_html}</ul></div>
<p class="links">{link_html}</p>
</main></body></html>'''


def _copy_asset(asset, asset_root, out_dir, repo_root):
    src = _resolve(asset, repo_root)
    if not src.is_absolute():
        src = Path(asset_root) / asset
    elif not src.exists() and str(asset).startswith("assets/"):
        src = Path(asset_root) / asset
    if not src.is_file() and not Path(asset).is_absolute():
        candidate = Path(asset_root) / asset
        if candidate.is_file():
            src = candidate
    if not src.is_file():
        return None
    dest = out_dir / "assets" / src.name
    dest.parent.mkdir(parents=True, exist_ok=True)
    if src.resolve() != dest.resolve():
        shutil.copy2(src, dest)
    return dest.relative_to(out_dir).as_posix()


def render_group(kind, items, asset_root, out_dir, repo_root, heading, kicker_label):
    out_dir = Path(out_dir).expanduser()
    out_dir.mkdir(parents=True, exist_ok=True)
    index_rows = []
    outputs = []
    for item in items:
        item_id = item["id"]
        media_parts = []
        preview = None
        if kind == "ux":
            panels = []
            for role, label in (("proposed", "Proposed"), ("inflight", "In flight")):
                block = item.get(role)
                if not block:
                    continue
                rel = _copy_asset(block.get("asset"), asset_root, out_dir, repo_root)
                preview = preview or rel
                if not rel:
                    continue
                source = block.get("source") or ""
                source_html = _link(source, source, repo_root) if source.startswith(("http://", "https://")) else _esc(source)
                panels.append(f'''<figure class="panel {role}"><img loading="lazy" src="{_esc(rel)}" alt="{_esc(block.get("label"))}"><figcaption><strong>{_esc(block.get("label") or label)}</strong><span>{_esc(block.get("note") or "")}</span><small>Source: {source_html}</small></figcaption></figure>''')
            extra = item.get("extra")
            if extra:
                rel = _copy_asset(extra.get("asset"), asset_root, out_dir, repo_root)
                if rel:
                    media_parts.append(f'<div class="images"><figure><img loading="lazy" src="{_esc(rel)}" alt="{_esc(extra.get("label"))}"><figcaption>{_esc(extra.get("label"))}</figcaption></figure></div>')
            media_parts.insert(0, f'<div class="compare">{"".join(panels)}</div>')
        else:
            figures = []
            for img in item.get("images") or []:
                rel = _copy_asset(img.get("asset"), asset_root, out_dir, repo_root)
                preview = preview or rel
                if rel:
                    figures.append(f'<figure><img loading="lazy" src="{_esc(rel)}" alt="{_esc(img.get("label"))}"><figcaption>{_esc(img.get("label"))}</figcaption></figure>')
            if figures:
                media_parts.append(f'<div class="images">{"".join(figures)}</div>')
        page_name = f"{item_id}.html"
        body = _page(item.get("title"), f"{kicker_label} · {item.get('status')}", item.get("objective"), item.get("summary"),
                     "\n".join(media_parts), item.get("proves"), item.get("links"), "index.html", repo_root)
        (out_dir / page_name).write_text(body, encoding="utf-8")
        index_rows.append(f'<li><strong><a href="{_esc(page_name)}">{_esc(item.get("title"))}</a></strong> — {_esc(item.get("status"))}<br><small>{_esc(item.get("objective"))}</small></li>')
        outputs.append({"id": item_id, "page": page_name, "preview": preview, "title": item.get("title"), "item": item})
    index = f'''<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>{_esc(heading)}</title><style>{CSS}</style></head><body><main>
<p class="kicker">{_esc(kicker_label)}</p><h1>{_esc(heading)}</h1>
<ul>{''.join(index_rows)}</ul></main></body></html>'''
    (out_dir / "index.html").write_text(index, encoding="utf-8")
    return outputs


def main(argv=None):
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--groups", required=True)
    p.add_argument("--asset-root", default="artifacts/proof-progress-review-2026-12-15")
    p.add_argument("--repo-root", default=".")
    p.add_argument("--ux-out", required=True)
    p.add_argument("--websites-out", required=True)
    a = p.parse_args(argv)
    groups = json.loads(Path(a.groups).read_text())
    repo_root = Path(a.repo_root).expanduser().resolve()
    asset_root = Path(a.asset_root)
    if not asset_root.is_absolute():
        asset_root = repo_root / asset_root
    ux = render_group("ux", groups.get("ux_groups", []), asset_root, Path(a.ux_out), repo_root,
                      "UX maturity evidence · proposed vs in flight", "UX maturity · line O5")
    sites = render_group("site", groups.get("websites", []), asset_root, Path(a.websites_out), repo_root,
                         "Website and POC presentation evidence", "Website / POC · presentation proof")
    print(json.dumps({"ux": [{"id": x["id"], "page": x["page"], "preview": x["preview"]} for x in ux],
                      "websites": [{"id": x["id"], "page": x["page"], "preview": x["preview"]} for x in sites]}, indent=2))


if __name__ == "__main__":
    main()
