"""Render an organized, format-specific proof presentation from a proof index and evidence groups.

The index joins scenario-owned stores and deliverable records by ownership/hash. The groups file is
the explicit, reviewable catalog for evidence that does not yet have its own store adapter (for
example UX proposed-vs-in-flight comparisons and website/POC artifacts). This module only reads
those sources and writes one self-contained HTML page plus lightweight preview assets supplied
alongside it; it never copies book or video bytes.
"""
from __future__ import annotations

import argparse
import datetime as dt
import html
import json
import re
import subprocess
from collections import Counter, defaultdict
from pathlib import Path

HERE = Path(__file__).resolve().parent


def _esc(value):
    return html.escape(str(value if value is not None else ""), quote=True)


def _slug(text):
    return re.sub(r"[^a-z0-9]+", "-", str(text or "").lower()).strip("-")[:60]


def _resolve(path, repo_root):
    if not path:
        return None
    text = str(path)
    if text.startswith("http://") or text.startswith("https://"):
        return text
    p = Path(text).expanduser()
    if not p.is_absolute():
        p = Path(repo_root) / p
    return p


def _href(path, repo_root):
    if not path:
        return ""
    text = str(path)
    if text.startswith("http://") or text.startswith("https://"):
        return text
    p = _resolve(text, repo_root)
    try:
        return p.resolve().as_uri()
    except (OSError, ValueError):
        return text


def _link(label, path, repo_root):
    href = _href(path, repo_root)
    if not href:
        return f"<span>{_esc(label)}</span>"
    return f'<a href="{_esc(href)}" target="_blank" rel="noopener">{_esc(label)}</a>'


def _fmt_duration(seconds):
    try:
        value = float(seconds)
    except (TypeError, ValueError):
        return ""
    mins, secs = divmod(int(round(value)), 60)
    return f"{mins}:{secs:02d}"


def _fmt_int(value):
    try:
        return f"{int(value):,}"
    except (TypeError, ValueError):
        return "0"


def _git_commit(repo_root, sha):
    try:
        line = subprocess.check_output(
            ["git", "log", "-1", "--format=%ad|%s", "--date=short", sha],
            cwd=repo_root, text=True, stderr=subprocess.DEVNULL).strip()
        date, subject = (line.split("|", 1) + [""])[:2]
        stat = subprocess.check_output(
            ["git", "show", "--shortstat", "--format=", "--no-renames", sha],
            cwd=repo_root, text=True, stderr=subprocess.DEVNULL).strip()
        m = re.search(r"(\d+) files? changed(?:, (\d+) insertions?\(\+\))?(?:, (\d+) deletions?\(-\))?", stat)
        return {
            "sha": sha, "short": sha[:11], "date": date, "subject": subject,
            "files": int(m.group(1)) if m else 0,
            "insertions": int(m.group(2) or 0) if m else 0,
            "deletions": int(m.group(3) or 0) if m else 0,
        }
    except (OSError, subprocess.SubprocessError):
        return {"sha": sha, "short": sha[:11], "date": "", "subject": "", "files": 0, "insertions": 0, "deletions": 0}


def _total_commits(repo_root, since):
    try:
        out = subprocess.check_output(
            ["git", "log", "--since", since, "--format=%h"],
            cwd=repo_root, text=True, stderr=subprocess.DEVNULL).strip()
        return len([line for line in out.splitlines() if line.strip()])
    except (OSError, subprocess.SubprocessError):
        return 0


def _book_cards(index, repo_root, assets_dir):
    since = index.get("_since", "0000-00-00")
    all_recent = [e for e in index.get("book_studio", {}).get("editions", [])
                  if (e.get("at") or "") >= since]
    editions = [e for e in all_recent if e.get("proof")]
    book_review = index.get("_groups", {}).get("book_detail_page")
    by_book = {}
    for e in editions:
        key = e.get("book_key") or e.get("title") or e.get("source_id")
        proof = e.get("proof") or {}
        # Prefer the latest linked, audit-passed proof for the shelf; newer unlinked/in-flight
        # editions are listed separately below so progress is not hidden behind a failed draft.
        if not (proof.get("audit_passed") is True and e.get("deliverable_refs")):
            continue
        if key not in by_book or (e.get("version") or "") > (by_book[key].get("version") or ""):
            by_book[key] = e
    cards = []
    for key, e in sorted(by_book.items(), key=lambda kv: (kv[1].get("at") or "", kv[1].get("title") or ""), reverse=True):
        slug = _slug(key)
        cover = assets_dir / "books" / f"{slug}-cover.jpg"
        contact = assets_dir / "books" / f"{slug}-contact.jpg"
        proof = e.get("proof") or {}
        edition_dir = Path(e.get("path") or "")
        whole = edition_dir / "whole-book.pdf"
        walk = edition_dir / "presentation/walkthrough.html"
        walk_video = edition_dir / "presentation/walkthrough.mp4"
        version_rows = sorted([r for r in editions if (r.get("book_key") or r.get("title")) == (e.get("book_key") or e.get("title"))],
                              key=lambda r: r.get("version") or "", reverse=True)
        refs = e.get("deliverable_refs") or []
        links = []
        if whole.is_file():
            links.append(_link("Whole-book PDF", whole, repo_root))
        if walk.is_file():
            links.append(_link("Visual walkthrough", walk, repo_root))
        if walk_video.is_file():
            links.append(_link("Walkthrough video", walk_video, repo_root))
        if refs:
            links.append(f'<span class="pill good">{_esc(len(refs))} linked record{"" if len(refs) == 1 else "s"}</span>')
        return_links = " · ".join(links)
        newer = sorted([r for r in all_recent
                        if (r.get("book_key") or r.get("title")) == (e.get("book_key") or e.get("title"))
                        and r.get("source_id") != e.get("source_id")],
                       key=lambda r: r.get("version") or "", reverse=True)
        newer_html = ""
        if newer:
            items = "".join(
                f'<li>{_esc(r.get("version"))} · {_esc("audit pass" if (r.get("proof") or {}).get("audit_passed") is True else ("audit fail" if (r.get("proof") or {}).get("audit_passed") is False else "no proof audit"))} · {"linked" if r.get("deliverable_refs") else "unlinked"} · {_link("open edition", r.get("path"), repo_root)}</li>'
                for r in newer)
            newer_html = f'<details class="newer-editions"><summary>Also new this window ({len(newer)})</summary><ul>{items}</ul></details>'
        cards.append(f'''
<article class="proof-card book-card" data-kind="book">
  <div class="book-art">
    {f'<img class="cover" loading="lazy" src="{_esc(cover.relative_to(assets_dir.parent))}" alt="Cover preview for {_esc(e.get("title"))}">' if cover.is_file() else '<div class="art-placeholder">Book cover</div>'}
  </div>
  <div class="book-body">
    <div class="card-head">
      <div>
        <p class="eyebrow">{_esc(proof.get("page_count") or "?")} pages · {_esc(proof.get("cover_count") or 0)} cover direction{"" if proof.get("cover_count") == 1 else "s"} · {_esc(e.get("at"))}</p>
        <h3>{_esc(e.get("title"))}</h3>
        <p class="meta">Version {_esc(e.get("version"))} · audit {"PASS" if proof.get("audit_passed") else "FAIL"} · {_esc(e.get("storage_uri"))}</p>
      </div>
      <span class="pill {'good' if refs else 'warn'}">{'Linked to deliverable record' if refs else 'Not linked'}</span>
    </div>
    {f'<img class="spread" loading="lazy" src="{_esc(contact.relative_to(assets_dir.parent))}" alt="Interior contact sheet for {_esc(e.get("title"))}">' if contact.is_file() else ''}
    <p class="summary">{_esc(e.get("title"))} is retained in Book Studio’s owned edition store. {_esc(len(version_rows))} recent version{"" if len(version_rows) == 1 else "s"} exist for this book; exact bytes stay in the scenario store.</p>
    <p class="linkline">{return_links}</p>
    {newer_html}
    <p class="fine">Record: <code>{_esc(", ".join(refs) or "unlinked")}</code> · Storage: <code>{_esc(e.get("storage_uri"))}</code></p>
  </div>
</article>''')
    unlinked_recent = [e for e in all_recent
                       if not (e.get("proof") and (e.get("proof") or {}).get("audit_passed") is True and e.get("deliverable_refs"))]
    extra = ""
    if unlinked_recent:
        rows = "".join(
            f'<li><strong>{_esc(e.get("title"))}</strong> · {_esc(e.get("version"))} · {_esc("audit pass" if (e.get("proof") or {}).get("audit_passed") is True else ("audit fail" if (e.get("proof") or {}).get("audit_passed") is False else "no proof audit"))} · {_link("open edition", e.get("path"), repo_root)}</li>'
            for e in sorted(unlinked_recent, key=lambda r: (r.get("title") or "", r.get("version") or "")))
        extra = f'<div class="health-card warn-card"><h3>Also new this window — not yet on the shelf</h3><p>These editions were created today but have not yet passed the same audit + deliverable-link bar. They are real in-flight work, not hidden.</p><ul class="tight-list">{rows}</ul></div>'
    detail = f'<p class="section-link">{_link("Open the deep book deliverables review (covers, spreads, per-book feedback) →", book_review, repo_root)}</p>' if book_review else ""
    return detail + "\n".join(cards) + (("\n" + extra) if extra else "")


def _video_cards(index, repo_root, assets_dir, titles):
    entries = index.get("video_studio", {}).get("entries", [])
    since = index.get("_since") or ""
    cards = []
    used = set()
    for title in titles:
        rows = [v for v in entries if v.get("title") == title and v.get("scope") == "project" and (v.get("at") or "") >= since]
        if not rows:
            rows = [v for v in entries if v.get("title") == title and v.get("scope") == "project"]
        if not rows:
            continue
        rows.sort(key=lambda v: (0 if str(v.get("path") or "").lower().endswith(".mp4") else 1, -(v.get("bytes") or 0)))
        v = rows[0]
        used.add(v.get("source_id"))
        slug = _slug(title)
        poster = assets_dir / "videos" / f"{slug}.jpg"
        path = _resolve(v.get("path"), repo_root)
        href = _href(path, repo_root)
        refs = v.get("deliverable_refs") or []
        dur = _fmt_duration(v.get("duration_seconds"))
        resolution = f'{v.get("width") or "?"}×{v.get("height") or "?"}'
        review = v.get("review") or {}
        rating = ""
        if review.get("rating") is not None:
            rating = f' · rated {review.get("rating")}/10'
        linked = (f'<span class="pill good">{_esc(", ".join(refs))}</span>' if refs
                  else '<span class="pill warn">Stored, not linked to a deliverable record</span>')
        media = (f'<video controls preload="metadata" poster="{_esc(poster.relative_to(assets_dir.parent))}" '
                 f'src="{_esc(href)}"></video>'
                 + (f'<a class="video-viewer-link" href="{_esc(href)}" target="_blank" rel="noopener">Open in viewer ↗</a>' if href else '')
                 if path and path.is_file() and href
                 else '<div class="art-placeholder">Video preview</div>')
        cards.append(f'''
<article class="proof-card video-card" data-kind="video">
  <div class="video-media">{media}</div>
  <div class="card-head">
    <div>
      <p class="eyebrow">{_esc(v.get("at"))} · {_esc(v.get("lane") or v.get("category") or "project video")} · {_esc(dur)} · {_esc(resolution)}</p>
      <h3>{_esc(title)}</h3>
    </div>
    {linked}
  </div>
  <p class="summary">{_esc(v.get("summary") or "Managed Video Studio version.")}</p>
  <p class="fine">Storage: <code>{_esc(v.get("storage_uri") or "unmanaged")}</code> · Version: <code>{_esc(v.get("version") or "—")}</code>{_esc(rating)}</p>
  <p class="linkline">{_link("Open video file", path, repo_root) if path and path.is_file() else ""} {_link("Open version record", v.get("manifest_path"), repo_root) if v.get("manifest_path") else ""}</p>
</article>''')
    return "\n".join(cards)


def _ux_cards(groups, repo_root):
    cards = []
    for item in groups.get("ux_groups", []):
        def pair_block(block, role):
            if not block:
                return ""
            asset = block.get("asset")
            img = f'<img loading="lazy" src="{_esc(asset)}" alt="{_esc(block.get("label"))}">' if asset else '<div class="art-placeholder">No image</div>'
            source = block.get("source") or ""
            source_html = _link(source, source, repo_root) if source.startswith(("http://", "https://")) or Path(str(_resolve(source, repo_root) or "")).exists() else _esc(source)
            return f'''
<figure class="compare-panel {role}">
  <div class="compare-image">{img}</div>
  <figcaption><strong>{_esc(block.get("label") or role)}</strong><span>{_esc(block.get("note") or "")}</span><small>Source: {source_html}</small></figcaption>
</figure>'''
        lines = " · ".join(item.get("lines") or [])
        proves = "".join(f"<li>{_esc(p)}</li>" for p in item.get("proves") or [])
        links = " · ".join(_link(l.get("label"), l.get("path"), repo_root) for l in item.get("links") or [])
        extra = item.get("extra")
        extra_html = ""
        if extra:
            extra_html = f'''<figure class="extra-shot"><img loading="lazy" src="{_esc(extra.get("asset"))}" alt="{_esc(extra.get("label"))}"><figcaption>{_esc(extra.get("label"))}</figcaption></figure>'''
        cards.append(f'''
<article class="ux-card" id="ux-{_esc(item.get("id"))}">
  <div class="card-head">
    <div>
      <p class="eyebrow">UX maturity · line {_esc(lines)} · {_esc(item.get("status"))}</p>
      <h3>{_esc(item.get("title"))}</h3>
    </div>
    <span class="pill info">Proposed vs in flight</span>
  </div>
  <p class="objective"><strong>Why it matters:</strong> {_esc(item.get("objective"))}</p>
  <p class="summary">{_esc(item.get("summary"))}</p>
  <div class="compare-grid">
    {pair_block(item.get("proposed"), "proposed")}
    {pair_block(item.get("inflight"), "inflight")}
  </div>
  {extra_html}
  <div class="prove-box"><strong>What this proves right now</strong><ul>{proves}</ul></div>
  <p class="linkline">{links}</p>
</article>''')
    return "\n".join(cards)


def _website_cards(groups, repo_root):
    cards = []
    for item in groups.get("websites", []):
        images = []
        for img in item.get("images") or []:
            images.append(f'''<figure><img loading="lazy" src="{_esc(img.get("asset"))}" alt="{_esc(img.get("label"))}"><figcaption>{_esc(img.get("label"))}</figcaption></figure>''')
        images_html = "".join(images)
        if not images_html:
            images_html = '<div class="art-placeholder">No preview image</div>'
        proves = "".join(f"<li>{_esc(p)}</li>" for p in item.get("proves") or [])
        links = " · ".join(_link(l.get("label"), l.get("path"), repo_root) for l in item.get("links") or [])
        cards.append(f'''
<article class="site-card" id="site-{_esc(item.get("id"))}">
  <div class="card-head">
    <div>
      <p class="eyebrow">Website / POC · lines {_esc(" · ".join(item.get("lines") or []))} · {_esc(item.get("status"))}</p>
      <h3>{_esc(item.get("title"))}</h3>
    </div>
    <span class="pill info">Presentation proof</span>
  </div>
  <p class="objective"><strong>Why it matters:</strong> {_esc(item.get("objective"))}</p>
  <p class="summary">{_esc(item.get("summary"))}</p>
  <div class="site-images">{images_html}</div>
  <div class="prove-box"><strong>What this proves right now</strong><ul>{proves}</ul></div>
  <p class="linkline">{links}</p>
</article>''')
    return "\n".join(cards)


def _theme_cards(groups, repo_root, since):
    cards = []
    max_files = 1
    theme_rows = []
    for theme in groups.get("themes", []):
        commits = [_git_commit(repo_root, sha) for sha in theme.get("commits", [])]
        files = sum(c["files"] for c in commits)
        insertions = sum(c["insertions"] for c in commits)
        deletions = sum(c["deletions"] for c in commits)
        max_files = max(max_files, files)
        theme_rows.append((theme, commits, files, insertions, deletions))
    for theme, commits, files, insertions, deletions in theme_rows:
        width = max(3, int(round(100 * files / max_files)))
        commit_items = "".join(
            f'<li><code>{_esc(c["short"])}</code> <span>{_esc(c["date"])}</span> {_esc(c["subject"])} <small>{_esc(_fmt_int(c["files"]))} files</small></li>'
            for c in commits)
        evidence = " · ".join(_link(Path(p).name, p, repo_root) for p in theme.get("evidence") or [])
        supports = " ".join(f'<span class="tag">{_esc(s)}</span>' for s in theme.get("supports") or [])
        cards.append(f'''
<article class="theme-card">
  <div class="theme-head">
    <div>
      <p class="eyebrow">Engineering thread · {len(commits)} commit{"" if len(commits) == 1 else "s"}</p>
      <h3>{_esc(theme.get("title"))}</h3>
    </div>
    <div class="theme-stat"><strong>{_fmt_int(files)}</strong><span>files touched</span></div>
  </div>
  <div class="bars"><div class="bar" style="width:{width}%"></div></div>
  <p class="summary">{_esc(theme.get("summary"))}</p>
  <div class="tags">{supports}</div>
  <p class="fine">+{_fmt_int(insertions)} / −{_fmt_int(deletions)} lines across these commits.</p>
  <ul class="commit-list">{commit_items}</ul>
  <p class="fine">Evidence: {evidence}</p>
</article>''')
    total = _total_commits(repo_root, since)
    assigned = len({sha for t in groups.get("themes", []) for sha in t.get("commits", [])})
    other = max(0, total - assigned)
    return cards, total, assigned, other


def _health_section(index, groups, repo_root, since):
    summary = index.get("summary") or {}
    d = summary.get("deliverables") or {}
    b = summary.get("book_studio") or {}
    v = summary.get("video_studio") or {}
    entries = index.get("deliverables", {}).get("entries", [])
    recent_outcomes = [e for e in entries if (e.get("at") or "") >= since and e.get("group") == "outcome"]
    missing_weekly = [e for e in recent_outcomes if not e.get("weekly_outcome")]
    recent_videos = [x for x in index.get("video_studio", {}).get("entries", [])
                     if (x.get("at") or "") >= since and x.get("scope") == "project"]
    unlinked_videos = [x for x in recent_videos if not x.get("deliverable_refs")]
    video_works = defaultdict(list)
    for x in recent_videos:
        video_works[x.get("title") or "Untitled"].append(x)
    unlinked_titles = [title for title, rows in sorted(video_works.items(), key=lambda kv: max(r.get("at") or "" for r in kv[1]), reverse=True)
                       if not any(r.get("deliverable_refs") for r in rows)]
    drift = summary.get("drift") or []
    drift_html = "".join(f"<li>{_esc(item)}</li>" for item in drift) or "<li>No index drift reported.</li>"
    unlinked_html = "".join(f"<li>{_esc(t)}</li>" for t in unlinked_titles[:12])
    more = f"<li>…and {len(unlinked_titles) - 12} more</li>" if len(unlinked_titles) > 12 else ""
    return f'''
<div class="stat-grid wide">
  <div class="stat-card"><span>Exact-version deliverable records</span><strong>{_fmt_int(d.get("total"))}</strong><small>{_fmt_int(d.get("verified"))} verified · {_fmt_int(d.get("issues"))} audit issues</small></div>
  <div class="stat-card"><span>Recent records since {_esc(since)}</span><strong>{_fmt_int(d.get("recent"))}</strong><small>{_fmt_int(d.get("recent_outcomes"))} outcome · {_fmt_int(d.get("recent_process"))} process</small></div>
  <div class="stat-card"><span>Recent with weekly outcome</span><strong>{_fmt_int(d.get("recent_with_weekly_outcome"))}</strong><small>{_fmt_int(d.get("recent_outcomes_with_weekly_outcome"))} outcome-kind</small></div>
  <div class="stat-card"><span>Recent requesting review</span><strong>{_fmt_int(d.get("recent_review_requested"))}</strong><small>{_fmt_int(d.get("recent_outcomes_review_requested"))} outcome-kind</small></div>
  <div class="stat-card"><span>Book Studio</span><strong>{_fmt_int(b.get("editions"))} editions</strong><small>{_fmt_int(b.get("books"))} books · {_fmt_int(b.get("linked"))} linked · {_fmt_int(b.get("unlinked"))} unlinked</small></div>
  <div class="stat-card"><span>Video Studio</span><strong>{_fmt_int(v.get("managed_locations"))} managed refs</strong><small>{_fmt_int(v.get("project_versions"))} project / {_fmt_int(v.get("research_versions"))} research versions</small></div>
</div>
<div class="health-grid">
  <div class="health-card">
    <h3>Ownership and storage</h3>
    <p>The index proves the boundary: <strong>Book Studio</strong> owns retained editions and proof-library previews; <strong>Video Studio</strong> owns works, versions and managed <code>storage://</code> bytes; <strong>deliverable records</strong> own exact-version judgements and partner answers. This presentation copies none of those bytes.</p>
    <p class="fine">Book store: <code>{_esc(index.get("book_studio", {}).get("store"))}</code><br>Video database: <code>{_esc(index.get("video_studio", {}).get("db"))}</code></p>
  </div>
  <div class="health-card warn-card">
    <h3>What the queue was not showing</h3>
    <p><strong>{_fmt_int(len(unlinked_titles))} recent project work{"" if len(unlinked_titles) == 1 else "s"}</strong> ha{"" if len(unlinked_titles) == 1 else "ve"} no linked deliverable version at all; <strong>{_fmt_int(len(unlinked_videos))} version{"" if len(unlinked_videos) == 1 else "s"}</strong> remain unlinked in total (including alternate formats such as webm). Those works are already in managed storage but do not appear as reviewable proof.</p>
    <ul class="tight-list">{unlinked_html}{more}</ul>
    <p class="fine">Also: {_fmt_int(len(missing_weekly))} recent outcome record{"" if len(missing_weekly) == 1 else "s"} lack a partner-facing <code>weekly_outcome</code>.</p>
  </div>
  <div class="health-card">
    <h3>Index drift to repair</h3>
    <ul class="tight-list">{drift_html}</ul>
  </div>
</div>'''


CSS = r"""
:root{--paper:#f4f1e9;--ink:#1d2a2f;--muted:#627077;--accent:#a04a2f;--accent2:#1f6f78;--card:#fffdf8;--line:#d9d1c2;--soft:#ece7dc;--good:#246b3c;--warn:#8a5a1f;--bad:#a12626;--blue:#295f8a}
*{box-sizing:border-box}
html{scroll-behavior:smooth}
body{margin:0;background:var(--paper);color:var(--ink);font:16px/1.55 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,Helvetica,Arial,sans-serif}
a{color:var(--accent);text-decoration-thickness:.06em;text-underline-offset:.15em}
a:hover{color:#7d311b}
.topbar{position:sticky;top:0;z-index:100;background:rgba(244,241,233,.94);backdrop-filter:blur(10px);border-bottom:1px solid var(--line);padding:.55rem 1rem;display:flex;gap:.55rem;align-items:center;flex-wrap:wrap}
.brand{font-weight:800;color:var(--ink);text-decoration:none;margin-right:auto;letter-spacing:-.01em;white-space:nowrap}
.nav-links{display:flex;gap:.3rem;flex-wrap:wrap}
.nav-links a{font-size:.78rem;color:var(--ink);text-decoration:none;border:1px solid var(--line);background:var(--card);border-radius:999px;padding:.25rem .58rem}
.nav-links a:hover{border-color:#b9ac97}
.hero{max-width:1240px;margin:0 auto;padding:3.2rem 1.2rem 1.5rem;position:relative;overflow:hidden}
.hero:before{content:"";position:absolute;inset:0;background:radial-gradient(circle at 92% 12%,rgba(31,111,120,.13),transparent 35%),radial-gradient(circle at 10% 0,rgba(160,74,47,.10),transparent 32%);pointer-events:none}
.hero>*{position:relative}
.kicker{margin:0 0 .5rem;text-transform:uppercase;letter-spacing:.15em;font-size:.74rem;font-weight:800;color:var(--accent)}
h1{font-family:Georgia,"Times New Roman",serif;font-size:clamp(2.2rem,6vw,4.6rem);line-height:.95;letter-spacing:-.035em;margin:0 0 .7rem;max-width:960px}
.lede{max-width:850px;font-size:1.12rem;color:#314147;margin:0 0 1.1rem}
.hero-actions{display:flex;gap:.55rem;flex-wrap:wrap;margin:1rem 0 1.3rem}
.btn{display:inline-flex;align-items:center;gap:.4rem;border:1px solid var(--ink);background:var(--ink);color:#fff;border-radius:999px;padding:.48rem .85rem;text-decoration:none;font-size:.88rem;font-weight:650}
.btn.secondary{background:var(--card);color:var(--ink);border-color:var(--line)}
.stat-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(165px,1fr));gap:.7rem;margin:1rem 0 .4rem}
.stat-card{background:var(--card);border:1px solid var(--line);border-radius:14px;padding:.8rem .9rem;box-shadow:0 1px 2px rgba(0,0,0,.03)}
.stat-card span{display:block;font-size:.74rem;text-transform:uppercase;letter-spacing:.07em;color:var(--muted);font-weight:700}
.stat-card strong{display:block;font-size:1.35rem;line-height:1.2;margin:.18rem 0}
.stat-card small{color:var(--muted);font-size:.78rem}
.util{max-width:1240px;margin:0 auto;padding:.5rem 1.2rem 2rem}
section{max-width:1240px;margin:0 auto;padding:2.2rem 1.2rem .4rem;scroll-margin-top:4rem}
.section-head{display:flex;gap:1rem;align-items:flex-start;justify-content:space-between;border-top:2px solid var(--ink);padding-top:.85rem;margin-bottom:.9rem}
.section-head h2{font-family:Georgia,"Times New Roman",serif;font-size:clamp(1.65rem,4vw,2.7rem);line-height:1;letter-spacing:-.025em;margin:.1rem 0 .35rem}
.section-head p{max-width:820px;margin:0;color:#40525a}
.section-tag{font-size:.72rem;text-transform:uppercase;letter-spacing:.12em;font-weight:800;color:var(--accent);margin:0 0 .25rem}
.proof-card,.ux-card,.site-card,.theme-card,.health-card,.action-card{background:var(--card);border:1px solid var(--line);border-radius:16px;padding:1rem 1.05rem;margin:0 0 1.1rem;box-shadow:0 1px 2px rgba(0,0,0,.03)}
.book-card{display:grid;grid-template-columns:190px 1fr;gap:1rem;align-items:start}
.book-art{background:#fff;border:1px solid var(--line);border-radius:10px;padding:.35rem;display:grid;place-items:center;min-height:260px}
.book-art .cover{max-width:100%;max-height:350px;width:auto;display:block;border-radius:4px;box-shadow:0 3px 12px rgba(0,0,0,.14)}
.spread{max-width:100%;max-height:340px;width:auto;display:block;border:1px solid var(--line);border-radius:8px;margin:.65rem 0;background:#fff}
.card-head{display:flex;gap:.9rem;align-items:flex-start;justify-content:space-between}
.card-head h3{margin:.1rem 0 .2rem;font-size:1.22rem;line-height:1.15;letter-spacing:-.01em}
.eyebrow{margin:0;font-size:.72rem;text-transform:uppercase;letter-spacing:.085em;font-weight:800;color:var(--muted)}
.meta,.fine{font-size:.77rem;color:var(--muted);margin:.25rem 0;overflow-wrap:anywhere}
.meta{font-weight:600}
.newer-editions{margin:.4rem 0;font-size:.8rem;color:var(--muted)}
.newer-editions summary{cursor:pointer;font-weight:600}
.newer-editions ul{margin:.3rem 0 0;padding-left:1.1rem}
.summary{margin:.55rem 0;color:#34474d}
.objective{background:#f6f1e4;border-left:3px solid var(--accent);padding:.5rem .65rem;border-radius:0 8px 8px 0;font-size:.92rem;margin:.5rem 0}
.pill{display:inline-flex;align-items:center;border-radius:999px;padding:.25rem .55rem;font-size:.72rem;font-weight:700;line-height:1.2;white-space:normal;max-width:280px}
.pill.good{background:#e4f1e6;color:var(--good);border:1px solid #b9d8bf}
.pill.warn{background:#fff2da;color:var(--warn);border:1px solid #e5c997}
.pill.info{background:#e7f0f4;color:var(--blue);border:1px solid #c1d5e1}
.linkline{margin:.55rem 0 .2rem;font-size:.86rem;line-height:1.7}
code{font:.8em/1.4 ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;background:var(--soft);padding:.1em .3em;border-radius:4px;overflow-wrap:anywhere}
.video-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(320px,1fr));gap:1rem}
.video-card{margin:0;display:flex;flex-direction:column}
.video-media{position:relative;background:#0e1718;border-radius:10px;overflow:hidden;aspect-ratio:16/9;margin-bottom:.7rem;display:grid;place-items:center}.video-viewer-link{position:absolute;right:.45rem;top:.45rem;background:rgba(255,253,248,.94);color:var(--ink);text-decoration:none;border:1px solid var(--line);border-radius:999px;padding:.18rem .55rem;font-size:.72rem;font-weight:700;box-shadow:0 1px 4px rgba(0,0,0,.2)}.embedded .video-viewer-link{inset:0;display:flex;align-items:center;justify-content:center;border-radius:0;padding:1rem;font-size:.95rem;background:linear-gradient(180deg,rgba(14,23,24,.15),rgba(14,23,24,.68));color:#fff;border:0;box-shadow:none}.embedded .video-viewer-link:hover{background:linear-gradient(180deg,rgba(14,23,24,.25),rgba(14,23,24,.8));color:#fff}
.video-media video{width:100%;height:100%;object-fit:contain;display:block;background:#0e1718}
.art-placeholder{display:grid;place-items:center;min-height:140px;color:var(--muted);background:repeating-linear-gradient(45deg,#f4f0e6,#f4f0e6 8px,#ece7dc 8px,#ece7dc 16px);border-radius:8px;font-size:.8rem}
.compare-grid{display:grid;grid-template-columns:1fr 1fr;gap:.85rem;margin:.8rem 0}
.compare-panel{margin:0;background:#fbf8f1;border:1px solid var(--line);border-radius:12px;overflow:hidden}
.compare-panel.proposed{border-top:4px solid var(--accent)}
.compare-panel.inflight{border-top:4px solid var(--accent2)}
.compare-image{background:#e9e4d9;display:grid;place-items:center;min-height:220px}
.compare-image img{display:block;width:100%;max-height:470px;object-fit:contain;object-position:top center}
.compare-panel figcaption{padding:.55rem .65rem;display:grid;gap:.15rem;font-size:.82rem}
.compare-panel figcaption span{color:var(--muted)}
.compare-panel figcaption small{color:var(--muted);overflow-wrap:anywhere}
.extra-shot{margin:.5rem 0 0;display:flex;gap:.7rem;align-items:flex-end;background:#fbf8f1;border:1px solid var(--line);border-radius:10px;padding:.5rem}
.extra-shot img{width:110px;max-height:230px;object-fit:contain;border-radius:6px;border:1px solid var(--line);background:#fff}
.extra-shot figcaption{font-size:.78rem;color:var(--muted)}
.prove-box{background:#f7f4eb;border:1px dashed #cfc4b0;border-radius:10px;padding:.55rem .7rem;margin:.65rem 0;font-size:.88rem}
.prove-box ul{margin:.35rem 0 0;padding-left:1.15rem}
.prove-box li{margin:.15rem 0}
.site-images{display:grid;grid-template-columns:repeat(auto-fit,minmax(260px,1fr));gap:.7rem;margin:.65rem 0}
.site-images figure{margin:0;background:#fbf8f1;border:1px solid var(--line);border-radius:10px;padding:.4rem}
.site-images img{display:block;width:100%;max-height:380px;object-fit:contain;object-position:top center;border-radius:6px;background:#fff}
.site-images figcaption{font-size:.75rem;color:var(--muted);padding:.3rem .1rem 0}
.theme-head{display:flex;gap:1rem;align-items:flex-start;justify-content:space-between}
.theme-head h3{margin:.1rem 0;font-size:1.18rem}
.theme-stat{text-align:right;min-width:90px}
.theme-stat strong{display:block;font-size:1.3rem}
.theme-stat span{font-size:.72rem;color:var(--muted)}
.bars{height:8px;background:var(--soft);border-radius:999px;overflow:hidden;margin:.5rem 0 .65rem}
.bar{height:100%;background:linear-gradient(90deg,var(--accent),var(--accent2));border-radius:999px}
.tags{display:flex;gap:.35rem;flex-wrap:wrap;margin:.4rem 0}
.tag{font-size:.72rem;border:1px solid var(--line);background:#f8f4ea;border-radius:999px;padding:.18rem .5rem}
.commit-list{list-style:none;padding:0;margin:.5rem 0;display:grid;gap:.25rem;font-size:.82rem}
.commit-list li{display:flex;gap:.4rem;flex-wrap:wrap;align-items:baseline;background:#f8f5ed;border-radius:7px;padding:.3rem .5rem}
.commit-list span{color:var(--muted)}
.commit-list small{color:var(--muted);margin-left:auto}
.stat-grid.wide{grid-template-columns:repeat(auto-fit,minmax(190px,1fr));margin-bottom:1rem}
.health-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(290px,1fr));gap:.85rem}
.health-card{margin:0}
.health-card h3{margin:.1rem 0 .5rem;font-size:1.08rem}
.warn-card{border-left:4px solid var(--warn)}
.tight-list{margin:.35rem 0 .5rem;padding-left:1.15rem;font-size:.85rem}
.tight-list li{margin:.2rem 0}
.action-list{counter-reset:act;display:grid;gap:.85rem}
.action-card{position:relative;padding-left:3.4rem}
.action-card:before{counter-increment:act;content:counter(act);position:absolute;left:1rem;top:1rem;width:1.8rem;height:1.8rem;border-radius:999px;background:var(--ink);color:#fff;display:grid;place-items:center;font-weight:800;font-size:.85rem}
.action-card h3{margin:.05rem 0 .35rem;font-size:1.08rem}
.action-card p{margin:.25rem 0;font-size:.9rem}
.action-card .next{color:#31484f}
.section-link{font-size:.9rem;margin:0 0 .85rem}
.footer{max-width:1240px;margin:2rem auto 0;padding:1.4rem 1.2rem 4rem;border-top:1px solid var(--line);color:var(--muted);font-size:.8rem}
@media(max-width:760px){
  .hero{padding-top:2.2rem}
  .book-card{grid-template-columns:1fr}
  .book-art{min-height:0}
  .book-art .cover{max-height:320px}
  .compare-grid{grid-template-columns:1fr}
  .card-head{display:block}
  .pill{margin-top:.35rem}
  .stat-grid{grid-template-columns:1fr 1fr}
  .nav-links{display:none}
}
@media(max-width:430px){.stat-grid{grid-template-columns:1fr}.stat-grid.wide{grid-template-columns:1fr}}
@media print{.topbar{position:static}.hero:before{display:none}body{background:#fff}.proof-card,.ux-card,.site-card,.theme-card,.health-card,.action-card{break-inside:avoid}}
"""


def build_presentation(index_path, groups_path, repo_root, out_path, title=None, since=None):
    index_path = Path(index_path).expanduser()
    groups_path = Path(groups_path).expanduser()
    repo_root = Path(repo_root).expanduser().resolve()
    out_path = Path(out_path).expanduser()
    out_path.parent.mkdir(parents=True, exist_ok=True)
    assets_dir = out_path.parent / "assets"
    index = json.loads(index_path.read_text(encoding="utf-8"))
    groups = json.loads(groups_path.read_text(encoding="utf-8"))
    since = since or groups.get("since") or (index.get("summary") or {}).get("since") or "0000-00-00"
    index["_since"] = since
    index["_groups"] = groups
    title = title or f"Proof & progress review — {groups.get('date') or dt.date.today().isoformat()}"
    generated = dt.datetime.now(dt.timezone.utc).strftime("%Y-%m-%d %H:%M UTC")
    books = _book_cards(index, repo_root, assets_dir)
    videos = _video_cards(index, repo_root, assets_dir, groups.get("video_titles") or [])
    ux = _ux_cards(groups, repo_root)
    sites = _website_cards(groups, repo_root)
    themes, total_commits, assigned, other = _theme_cards(groups, repo_root, since)
    health = _health_section(index, groups, repo_root, since)
    actions = []
    for item in groups.get("actions") or []:
        actions.append(f'''<article class="action-card"><h3>{_esc(item.get("title"))}</h3><p><strong>Why it compounds:</strong> {_esc(item.get("why"))}</p><p class="next"><strong>Next move:</strong> {_esc(item.get("next"))}</p></article>''')
    actions_html = "".join(actions)
    b_sum = (index.get("summary") or {}).get("book_studio") or {}
    v_sum = (index.get("summary") or {}).get("video_studio") or {}
    video_works = defaultdict(list)
    for x in index.get("video_studio", {}).get("entries", []):
        if (x.get("at") or "") >= since and x.get("scope") == "project":
            video_works[x.get("title") or "Untitled"].append(x)
    values = {
        "book_linked": b_sum.get("linked", 0), "book_recent": b_sum.get("recent", 0),
        "book_recent_unlinked": b_sum.get("recent_unlinked", 0),
        "video_managed": v_sum.get("managed_locations", 0), "video_project_linked": v_sum.get("project_linked", 0),
        "video_project_unlinked": v_sum.get("project_unlinked", 0),
        "video_unlinked_works": sum(1 for rows in video_works.values() if not any(r.get("deliverable_refs") for r in rows)),
        "ux_count": len(groups.get("ux_groups") or []), "site_count": len(groups.get("websites") or []),
        "commits": total_commits, "since": since,
    }
    def _fmt_summary(text):
        try:
            return str(text).format(**values)
        except (KeyError, ValueError):
            return str(text)
    summary_cards = "".join(
        f'''<div class="stat-card"><span>{_esc(_fmt_summary(c.get("label")))}</span><strong>{_esc(_fmt_summary(c.get("value")))}</strong><small>{_esc(_fmt_summary(c.get("note")))}</small></div>'''
        for c in groups.get("summary_cards") or [])
    latest_report = Path("~/.vrooli/portfolio/pages/latest.html").expanduser()
    queue = Path("~/.vrooli/portfolio/pages/proof-review.html").expanduser()
    book_review = groups.get("book_detail_page")
    hero_actions = [
        f'<a class="btn" href="{_esc(_href(latest_report, repo_root))}" target="_blank" rel="noopener">Open latest weekly report ↗</a>',
        f'<a class="btn secondary" href="{_esc(_href(queue, repo_root))}" target="_blank" rel="noopener">Open proof review queue ↗</a>',
    ]
    if book_review:
        hero_actions.append(f'<a class="btn secondary" href="{_esc(_href(book_review, repo_root))}" target="_blank" rel="noopener">Open book deliverables review ↗</a>')
    other_note = f" {other} other integration/cleanup commit{'' if other == 1 else 's'} are not grouped above." if other else ""
    document = f'''<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>{_esc(title)}</title>
<style>{CSS}</style>
</head>
<body>
<header class="topbar" aria-label="Page navigation">
  <a class="brand" href="#top">Proof &amp; progress · {_esc(groups.get("date"))}</a>
  <nav class="nav-links" aria-label="Sections">
    <a href="#books">Books</a><a href="#videos">Video</a><a href="#ux">UX maturity</a><a href="#websites">Websites</a><a href="#narrative">Engineering</a><a href="#health">Proof health</a><a href="#actions">Opportunities</a>
  </nav>
</header>
<main id="top">
  <div class="hero">
    <p class="kicker">Proof &amp; progress review · {_esc(groups.get("date"))} · window since {_esc(since)}</p>
    <h1>Everything that moved — and how to show it</h1>
    <p class="lede">One organized view of the portfolio’s real proof: books and video already in scenario-owned storage, proposed-vs-in-flight UX maturity, website/POC artifacts, and the engineering threads that connect them to the business objectives. Generated {_esc(generated)} from <code>{_esc(index_path.name)}</code> + <code>{_esc(groups_path.name)}</code>.</p>
    <div class="hero-actions">{''.join(hero_actions)}</div>
    <div class="stat-grid">{summary_cards}</div>
  </div>

  <section id="books">
    <div class="section-head">
      <div><p class="section-tag">01 · Format-specific presentation</p><h2>Books &amp; classroom proofs</h2>
      <p>The deep book review is already the right model: cover first, spreads, exact version, clear feedback. These cards show the recent BOOK STUDIO proofs that passed audit and are linked to exact-version deliverable records — without moving their bytes out of scenario storage.</p></div>
    </div>
    {books}
  </section>

  <section id="videos">
    <div class="section-head">
      <div><p class="section-tag">02 · Video needs its own shelf</p><h2>Videos &amp; motion proofs</h2>
      <p>Real playable files stored under Video Studio’s managed <code>storage://</code> locations, with duration, storage reference and linking state visible. A video is not just another document row; it should be shown as a video.</p></div>
    </div>
    <div class="video-grid">{videos}</div>
  </section>

  <section id="ux">
    <div class="section-head">
      <div><p class="section-tag">03 · Evidence group · UX maturity</p><h2>Proposed vs in-flight UX</h2>
      <p>UX progress becomes legible when the proposed direction and the live/in-flight surface sit side by side. Each card names the objective it moves, the exact evidence, and what is still open — this is the group that supports the Business Suite and the shared “agents can make any scenario UX good” capability.</p></div>
    </div>
    {ux}
  </section>

  <section id="websites">
    <div class="section-head">
      <div><p class="section-tag">04 · Evidence group · Websites, storefronts and POC surfaces</p><h2>Client-facing and one-off presentation proof</h2>
      <p>Landing pages, account/plan flows, launch/workspace studies, freelance offers and visual posters are concrete proof of presentation and product capability. They are grouped here instead of drifting across artifact folders.</p></div>
    </div>
    {sites}
  </section>

  <section id="narrative">
    <div class="section-head">
      <div><p class="section-tag">05 · Narrative from the repo</p><h2>Engineering threads since {_esc(since)}</h2>
      <p>Commit messages and code already contain a story of real movement that does not fit neatly into a single deliverable. These threads are computed from <code>git</code> and linked to the owning code/evidence, so the narrative stays anchored to actual changes.{_esc(other_note)}</p></div>
    </div>
    {''.join(themes)}
  </section>

  <section id="health">
    <div class="section-head">
      <div><p class="section-tag">06 · Organization of underlying proof data</p><h2>Ownership, coverage and drift</h2>
      <p>What is actually stored where, what is already owned by scenario stores, and what is still missing from the review surface. This is deliberately separated from proof of progress so fixing data hygiene does not get confused with shipping work.</p></div>
    </div>
    {health}
  </section>

  <section id="actions">
    <div class="section-head">
      <div><p class="section-tag">07 · Opportunities</p><h2>Highest-leverage moves that compound</h2>
      <p>These improve the underlying system, not just this week’s page: register existing owned work, give each format its best presentation, surface proposed-vs-in-flight evidence, and keep links pointed at canonical storage instead of drifting copies.</p></div>
    </div>
    <div class="action-list">{actions_html}</div>
  </section>

  <footer class="footer">
    <p>Generated by <code>tools/proof-index/presentation.py</code> from <code>{_esc(index_path)}</code> and <code>{_esc(groups_path)}</code>. Preview images are lightweight derived copies; canonical book editions and video masters remain in their scenario-owned locations and are linked by exact reference.</p>
    <p>Reproduce: <code>python3 tools/proof-index/proof_index.py present --index {_esc(index_path)} --groups {_esc(groups_path)} --repo-root . --out {_esc(out_path)}</code></p>
  </footer>
</main>
<script>
if (window.self !== window.top) {{
  document.documentElement.classList.add('embedded');
  document.querySelectorAll('.video-media video').forEach(video => {{ video.style.pointerEvents = 'none'; }});
}}
</script>
</body>
</html>'''
    out_path.write_text(document, encoding="utf-8")
    return out_path, {"books": books.count('class="proof-card book-card"'), "videos": videos.count('class="proof-card video-card"'),
                      "ux": ux.count('class="ux-card"'), "websites": sites.count('class="site-card"'),
                      "themes": len(themes), "commits": total_commits}


def main(argv=None):
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--index", required=True)
    p.add_argument("--groups", required=True)
    p.add_argument("--repo-root", default=".")
    p.add_argument("--out", required=True)
    p.add_argument("--title")
    p.add_argument("--since")
    a = p.parse_args(argv)
    path, stats = build_presentation(a.index, a.groups, a.repo_root, a.out, a.title, a.since)
    print(f"wrote {path} ({stats})")


if __name__ == "__main__":
    main()
