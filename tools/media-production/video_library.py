#!/usr/bin/env python3
"""Legacy catalog discovery helpers for the Video Studio migration.

Video Studio (`scenarios/video-studio/`) is now the canonical video library,
location registry, review ledger and UI. Media binaries no longer belong in
`docs/videos/`; they live in declared scenario storage or registered external
locations per `docs/scenarios/storage.md`.

The discovery/classification helpers below are retained as reference for how
the archived seed catalog (`scenarios/video-studio/seeds/video-library-catalog.json`)
was produced. `build` is intentionally disabled because it copied media into
the repository source tree. Register new media through the scenario instead:

  video-studio create-work ...
  video-studio register-location <version-id> --uri file:///...
  video-studio promote <location-id>
"""
from __future__ import annotations

import argparse
import concurrent.futures
import datetime as dt
import hashlib
import html
import json
import os
import re
import shutil
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
VIDEOS_DIR = ROOT / "docs" / "videos"
THUMBS_DIR = VIDEOS_DIR / "thumbnails"
CATALOG = VIDEOS_DIR / "catalog.json"
RESEARCH_HOME = Path.home() / ".vrooli" / "research"
VIDEO_EXT = {".mp4", ".mov", ".webm", ".mkv", ".m4v"}
MAX_PROJECT_BYTES = 2 * 1024 * 1024 * 1024  # safety guard for copy size


def sha256(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as fh:
        for chunk in iter(lambda: fh.read(1024 * 1024), b""):
            h.update(chunk)
    return h.hexdigest()


def slug(text: str) -> str:
    s = re.sub(r"[^a-z0-9]+", "-", text.lower()).strip("-")
    return s[:90] or "video"


def is_video(path: Path) -> bool:
    return path.suffix.lower() in VIDEO_EXT and path.is_file()


def probe(path: Path) -> dict:
    try:
        out = subprocess.run([
            "ffprobe", "-v", "error", "-print_format", "json",
            "-show_format", "-show_streams", str(path),
        ], capture_output=True, text=True, timeout=60)
        if out.returncode != 0:
            return {"probe_error": out.stderr.strip()[:300]}
        data = json.loads(out.stdout or "{}")
    except Exception as exc:  # pragma: no cover - tool boundary
        return {"probe_error": str(exc)}
    fmt = data.get("format", {})
    video = next((s for s in data.get("streams", []) if s.get("codec_type") == "video"), {})
    audio = next((s for s in data.get("streams", []) if s.get("codec_type") == "audio"), {})
    def fnum(value, default=0.0):
        try:
            return float(value)
        except (TypeError, ValueError):
            return default
    fps = 0.0
    rate = video.get("avg_frame_rate") or video.get("r_frame_rate") or "0/1"
    if "/" in str(rate):
        a, b = str(rate).split("/", 1)
        if float(b or 0) != 0:
            fps = float(a) / float(b)
    return {
        "duration_seconds": round(fnum(fmt.get("duration")), 3),
        "width": int(video.get("width") or 0),
        "height": int(video.get("height") or 0),
        "fps": round(fps, 3),
        "video_codec": video.get("codec_name") or "",
        "audio_codec": audio.get("codec_name") or "",
        "has_audio": bool(audio),
        "size_bytes": int(fmt.get("size") or path.stat().st_size),
    }


def load_deliverable_entries() -> list[dict]:
    sys.path.insert(0, str(ROOT / "tools" / "deliverable-records"))
    import deliverable_records as dr  # type: ignore
    scan = dr.scan_portfolio(str(Path.home() / ".vrooli"))
    entries = []
    active_owners = []
    for e in scan.get("entries", []):
        m = e["manifest"]
        owner = Path(e["owner"])
        base = owner
        # owner is the directory holding .deliverables (topic, run, or pages home)
        rel_files = []
        primary = m.get("path", "")
        if str(primary).lower().endswith(tuple(VIDEO_EXT)):
            rel_files.append({"role": "master", "path": primary})
        for part in m.get("parts", []) or []:
            if str(part.get("path", "")).lower().endswith(tuple(VIDEO_EXT)):
                rel_files.append({"role": part.get("role", "part"), "path": part["path"]})
        verdicts = e.get("verdicts") or []
        latest_score = None
        feedback = []
        for v in verdicts:
            if v.get("score") is not None:
                latest_score = v.get("score")
            if v.get("note"):
                feedback.append({"decision": v.get("decision"), "score": v.get("score"), "note": v.get("note")})
        for rf in rel_files:
            p = (base / rf["path"]).resolve()
            if not p.exists():
                # deliverable_records may retain copied files under the manifest dir files/
                alt = Path(e.get("manifest_path", "")).parent / "files" / rf["path"]
                if alt.exists():
                    p = alt.resolve()
            if not p.exists():
                continue
            entries.append({
                "origin": "deliverable-record",
                "original_path": str(p),
                "deliverable_id": m.get("deliverable_id"),
                "version": m.get("version"),
                "role": rf["role"],
                "title": m.get("title"),
                "summary": m.get("summary") or m.get("note"),
                "kind": m.get("kind"),
                "owner": str(base).replace(str(Path.home()), "~"),
                "manifest_path": e.get("manifest_path"),
                "review_date": m.get("at"),
                "score": latest_score,
                "feedback": feedback,
                "declared_bytes": rf.get("bytes"),
            })
    return entries


# Pages deliverable primaries are HTML/video review pages; point them at the exported media.
PAGE_VIDEO_MAP = {
    ("dec8-math", "v2"): "output/portfolio-2026-12-08/media/rule30-film/the-rule-that-looks-random.mp4",
    ("dec8-minecraft", "v1"): "output/portfolio-2026-12-08/minecraft-v2/two-chickens-one-board.mp4",
    ("dec8-roblox", "v2"): "output/portfolio-2026-12-08/roblox/v2/beacon-v2.mp4",
    ("dec8-roblox", "v4"): "output/portfolio-2026-12-08/roblox/polished/beacon.mp4",
}


def classify(title: str, path: str, origin: str = "") -> tuple[str, str]:
    t = f"{title} {path}".lower()
    # Game-world stories and shorts
    if any(k in t for k in ["chicken", "minecraft", "roblox", "third knock", "beacon", "two chickens", "voxel", "chicken-algorithm", "bridge"]):
        return "demo", "game-stories"
    # Explainers, math/science and story documentaries
    if any(k in t for k in ["riemann", "mars", "artemis", "sky crane", "sky-crane", "half line", "half-line", "rule that looks random", "rule30", "game of life", "canary", "number we never calculate", "out of range", "eleven minutes", "shape of night", "coin that turns"]):
        return "demo", "explainers"
    # Marketing ads / social clips
    if any(k in t for k in ["one-fix", "rehearsal", "ugc", "promo", "testimonial", "podcast", "faceless", "/marketing/", "proposed-"]):
        return "marketing", "ads"
    # Product launch films
    if any(k in t for k in ["aquila launch", "launch film", "launch-video", "taste-round"]):
        return "product", "launch-films"
    # Product/landing/storefront demos and storefront proofs
    if any(k in t for k in ["launch", "aquila", "vega", "mizar", "rigel", "pan", "landing", "storefront", "walkthrough", "buyer", "proposed", "demo", "product", "freelance", "income readiness", "lpbs"]):
        return "product", "demos"
    if origin.startswith("deliverable"):
        return "demo", "archive"
    return "demo", "other"


def discover_existing() -> list[dict]:
    entries = []
    if not VIDEOS_DIR.exists():
        return entries
    for p in sorted(VIDEOS_DIR.rglob("*")):
        if p.is_file() and is_video(p) and "thumbnails" not in p.parts:
            rel = p.relative_to(ROOT)
            title = p.stem.replace("-", " ").replace("_", " ").title()
            cat = p.relative_to(VIDEOS_DIR).parts[0]
            if cat not in ("product", "marketing", "demo"):
                cat = "demo"
            entries.append({
                "origin": "existing-project-library",
                "original_path": str(p),
                "project_path": str(rel),
                "title": title,
                "summary": "Legacy/project video already stored under docs/videos.",
                "version": "existing",
                "role": "master",
                "deliverable_id": slug(title),
                "kind": "video",
                "score": None,
                "feedback": [],
                "_category": cat,
                "_lane": "archive",
            })
    return entries


def discover_output() -> list[dict]:
    entries = []
    roots = [ROOT / "output" / "portfolio-2026-12-08", ROOT / "artifacts" / "landing-page-business-suite-audit-20261214"]
    for root in roots:
        if not root.exists():
            continue
        for p in sorted(root.rglob("*")):
            if not is_video(p):
                continue
            rel = p.relative_to(ROOT)
            if "sources" in p.parts or ".walkthrough-video" in p.parts:
                continue
            title = p.stem.replace("-", " ").replace("_", " ").title()
            # Skip likely raw takes in favor of catalog-only unless curated elsewhere.
            entries.append({
                "origin": "project-output",
                "original_path": str(p),
                "title": f"{title} ({root.name})",
                "summary": "",
                "version": "2026-12-08",
                "role": "master",
                "deliverable_id": slug(p.stem),
                "kind": "video",
                "score": None,
                "feedback": [],
                "_rel": str(rel),
            })
    return entries


def discover_research_partials() -> list[dict]:
    entries = []
    roots = [
        RESEARCH_HOME / "topics" / "ai-video-production-and-funnels" / "runs",
        RESEARCH_HOME / "topics" / "launch-video" / "runs",
    ]
    for root in roots:
        if not root.exists():
            continue
        for dp, dirnames, filenames in os.walk(root):
            dirnames[:] = [d for d in dirnames if d not in ("node_modules", ".git", "sources", "knowledge", "corpus")]
            if "/sources/" in dp or "/knowledge/references/" in dp or "/corpus/" in dp:
                continue
            for fn in filenames:
                p = Path(dp) / fn
                if not is_video(p):
                    continue
                rel = str(p).replace(str(RESEARCH_HOME), "~/.vrooli/research")
                entries.append({
                    "origin": "research-run",
                    "original_path": str(p),
                    "title": p.stem.replace("-", " ").replace("_", " ").title(),
                    "summary": "Research run material (partial, take, diagnostic or working export).",
                    "version": "working",
                    "role": "partial",
                    "deliverable_id": slug(p.stem),
                    "kind": "partial",
                    "score": None,
                    "feedback": [],
                })
    return entries


def curated_extra_paths() -> list[tuple[str, str, str, str]]:
    """(path relative to HOME or absolute, title, category, lane) for notable partial/other masters."""
    home = Path.home()
    rels = [
        ("~/.vrooli/research/topics/ai-video-production-and-funnels/runs/video-and-book-production-20261202/AV10/evidence/minecraft-cart-tiktok-v2/minecraft-cart-tiktok-v2.mp4", "Minecraft Cart · TikTok v2 typography proof", "demo", "game-stories"),
        ("~/.vrooli/research/topics/ai-video-production-and-funnels/runs/video-and-book-production-20261202/AV10/evidence/minecraft-cart-youtube-shorts-v2/minecraft-cart-youtube-shorts-v2.mp4", "Minecraft Cart · YouTube Shorts v2 typography proof", "demo", "game-stories"),
        ("~/.vrooli/research/topics/ai-video-production-and-funnels/runs/video-and-book-production-20261202/AV10/evidence/minecraft-cart-youtube-landscape-v1/minecraft-cart-youtube-landscape-v1.mp4", "Minecraft Cart · YouTube landscape proof", "demo", "game-stories"),
        ("~/.vrooli/research/topics/ai-video-production-and-funnels/runs/video-and-book-production-20261202/AV10/evidence/a2-inmi-youtube-landscape-replay-v1/a2-inmi-youtube-landscape-replay-v1.mp4", "A2 INMI · cross-genre profile replay", "demo", "explainers"),
        ("~/.vrooli/research/topics/ai-video-production-and-funnels/runs/video-and-book-production-20261202/evidence/AV9/mars/fresh-producer-sky-crane/v7-output/build/sky-crane-7.mp4", "Sky Crane · v7 source-to-picture revision", "demo", "explainers"),
        ("~/.vrooli/research/topics/ai-video-production-and-funnels/runs/video-and-book-production-20261202/AV4/podcast/P2/shorts/render-v0.6/p2-boundary-short-private-candidate-v0.6.mp4", "P2 Boundary Podcast · Short v0.6", "marketing", "social"),
    ]
    out = []
    for r, title, cat, lane in rels:
        p = (home / r[2:]).resolve() if r.startswith("~/") else Path(r)
        if p.exists():
            out.append((str(p), title, cat, lane))
    return out


def copy_into_library(src: Path, category: str, lane: str, filename: str) -> Path:
    dest_dir = VIDEOS_DIR / category / lane
    dest_dir.mkdir(parents=True, exist_ok=True)
    dest = dest_dir / filename
    if dest.exists() and dest.stat().st_size == src.stat().st_size:
        return dest
    shutil.copy2(src, dest)
    return dest


def build(adopt: bool = True) -> int:
    VIDEOS_DIR.mkdir(parents=True, exist_ok=True)
    existing = {str(Path(e["project_path"]).resolve()) for e in discover_existing()}
    records = load_deliverable_entries()
    # Fix pages html primary mapping by adding mapped video entry
    extra = []
    for e in load_deliverable_entries():
        pass
    # Add mapped page videos from manifest metadata even when primary was html
    try:
        sys.path.insert(0, str(ROOT / "tools" / "deliverable-records"))
        import deliverable_records as dr
        scan = dr.scan_portfolio(str(Path.home() / ".vrooli"))
        seen_page = set()
        for e in scan.get("entries", []):
            m = e["manifest"]
            key = (m.get("deliverable_id"), m.get("version"))
            if key in PAGE_VIDEO_MAP and str(m.get("path", "")).lower().endswith(".html"):
                if key in seen_page:
                    continue
                seen_page.add(key)
                p = (ROOT / PAGE_VIDEO_MAP[key]).resolve()
                if p.exists():
                    verdicts = e.get("verdicts") or []
                    extra.append({
                        "origin": "deliverable-record",
                        "original_path": str(p),
                        "deliverable_id": m.get("deliverable_id"),
                        "version": m.get("version"),
                        "role": "master",
                        "title": m.get("title"),
                        "summary": m.get("summary"),
                        "kind": m.get("kind"),
                        "owner": str(e["owner"]).replace(str(Path.home()), "~"),
                        "manifest_path": e.get("manifest_path"),
                        "review_date": m.get("at"),
                        "score": next((v.get("score") for v in reversed(verdicts) if v.get("score") is not None), None),
                        "feedback": [{"decision": v.get("decision"), "score": v.get("score"), "note": v.get("note")} for v in verdicts if v.get("note")],
                    })
    except Exception:
        pass
    records += extra
    output = discover_output()
    # Resolve dedup by original path; prefer deliverable-record metadata over output copy
    by_path: dict[str, dict] = {}
    for e in records + output:
        key = str(Path(e["original_path"]).resolve())
        if key not in by_path:
            by_path[key] = e
    # Avoid duplicating exact output paths already represented by deliverable records
    deliverable_paths = {str(Path(e["original_path"]).resolve()) for e in records}
    output = [e for e in output if str(Path(e["original_path"]).resolve()) not in deliverable_paths]
    research = discover_research_partials()

    adopted_entries = []
    total_bytes = 0
    # adopt all deliverable video files + curated output + curated extras
    to_adopt = []
    for e in records:
        to_adopt.append(e)
    # output: adopt all non-source output videos (small set) except obvious huge partial raw if desired; all are <=14MB
    for e in output:
        to_adopt.append(e)
    extra_map = {}
    for p, title, cat, lane in curated_extra_paths():
        extra_map[str(Path(p).resolve())] = (title, cat, lane)
    for p, (title, cat, lane) in extra_map.items():
        if p not in by_path:
            by_path[p] = {
                "origin": "curated-research", "original_path": p, "title": title,
                "summary": "Notable generated/partial video promoted from research into the project library.",
                "version": "working", "role": "master", "deliverable_id": slug(title),
                "kind": "video", "score": None, "feedback": [],
            }
            to_adopt.append(by_path[p])

    # Assign ids/categories and adopt
    adopted_keys = set()
    for e in to_adopt:
        src = Path(e["original_path"])
        if not src.exists():
            continue
        key = str(src.resolve())
        if key in adopted_keys:
            continue
        adopted_keys.add(key)
        if key in existing:
            # already in project (e.g. existing docs/videos legacy) - leave path
            continue
        cat, lane = classify(e.get("title", ""), key, e.get("origin", ""))
        if key in extra_map:
            title, cat2, lane2 = extra_map[key]
            e["title"] = title
            cat, lane = cat2, lane2
        lane_map = {
            ("product", "demos"): "demos",
            ("product", "launch"): "launch-films",
            ("marketing", "ads"): "ads",
            ("demo", "explainers"): "explainers",
            ("demo", "game-stories"): "game-stories",
            ("demo", "archive"): "archive",
            ("marketing", "social"): "social",
        }
        lane = lane_map.get((cat, lane), lane)
        # specific product sub-lanes
        if cat == "product":
            tt = (e.get("title") or "").lower() + " " + key.lower()
            if any(k in tt for k in ["launch film", "launch-video", "taste-round", "acquila launch"]):
                lane = "launch-films"
            elif any(k in tt for k in ["landing", "storefront", "buyer", "proposed", "walkthrough", "lpbs", "freelance", "income readiness"]):
                lane = "landing-pages"
            else:
                lane = "demos"
        if cat == "demo":
            t = (e.get("title") or "").lower()
            if any(k in t for k in ["coin that turns", "shape of night"]):
                lane = "entertainment"
            elif lane == "other":
                lane = "archive"
        fname = slug(f"{e.get('deliverable_id') or 'video'}--{e.get('version') or 'v'}--{e.get('role') or 'master'}") + src.suffix.lower()
        # if multiple files same name, add short hash
        if (VIDEOS_DIR / cat / lane / fname).exists() and (VIDEOS_DIR / cat / lane / fname).resolve() != src.resolve():
            fname = slug(fname.rsplit('.', 1)[0] + "-" + hashlib.sha1(key.encode()).hexdigest()[:6]) + src.suffix.lower()
        size = src.stat().st_size
        if total_bytes + size > MAX_PROJECT_BYTES and adopt:
            print(f"SKIP copy (size guard): {src}")
            continue
        dest = copy_into_library(src, cat, lane, fname) if adopt else None
        if dest:
            total_bytes += size
        e["_project_dest"] = dest
        e["_category"] = cat
        e["_lane"] = lane
        e["_filename"] = fname

    # Existing library videos
    existing_entries = discover_existing()
    # Build combined catalog records
    catalog_entries = []
    seen_project = set()
    for e in to_adopt:
        src = Path(e["original_path"])
        dest = e.get("_project_dest")
        proj = str(dest.relative_to(ROOT)) if dest else e.get("project_path")
        if not proj:
            continue
        if proj in seen_project:
            continue
        seen_project.add(proj)
        cat = e.get("_category") or classify(e.get("title", ""), str(src), e.get("origin", ""))[0]
        lane = e.get("_lane") or "archive"
        pr = str(Path(proj) if False else proj)
        entry = {
            "id": slug(f"{e.get('deliverable_id') or Path(proj).stem}--{e.get('version') or ''}--{e.get('role') or ''}"),
            "title": e.get("title") or Path(proj).stem,
            "category": cat,
            "lane": lane,
            "status": "deliverable" if e.get("origin") in ("deliverable-record", "project-output") or e.get("review_date") else "partial",
            "origin": e.get("origin"),
            "deliverable_id": e.get("deliverable_id"),
            "version": e.get("version"),
            "role": e.get("role"),
            "kind": e.get("kind"),
            "owner": e.get("owner"),
            "summary": e.get("summary") or "",
            "score": e.get("score"),
            "feedback": e.get("feedback") or [],
            "review_date": e.get("review_date"),
            "original_path": str(src),
            "project_path": proj,
            "project_url": str(Path(proj).relative_to("docs/videos")) if proj.startswith("docs/videos/") else proj,
            "manifest_path": e.get("manifest_path"),
            "adopted": dest is not None,
        }
        catalog_entries.append(entry)
    for e in existing_entries:
        proj = e["project_path"]
        if proj in seen_project:
            continue
        seen_project.add(proj)
        if not Path(ROOT / proj).exists():
            continue
        rel_to_videos = str(Path(proj).relative_to("docs/videos"))
        catalog_entries.append({
            "id": slug(proj),
            "title": e["title"],
            "category": e.get("_category") or "demo",
            "lane": "legacy",
            "status": "legacy",
            "origin": "existing-project-library",
            "deliverable_id": e.get("deliverable_id"),
            "version": "existing",
            "role": "master",
            "kind": "video",
            "owner": "docs/videos",
            "summary": e.get("summary", ""),
            "score": None,
            "feedback": [],
            "review_date": None,
            "original_path": str(ROOT / proj),
            "project_path": proj,
            "project_url": rel_to_videos,
            "manifest_path": None,
            "adopted": False,
        })

    # Add partial research inventory (not copied)
    partial_entries = []
    seen_research = set()
    adopted_originals = {str(Path(e["original_path"]).resolve()) for e in catalog_entries if e.get("original_path")}
    for e in research:
        key = str(Path(e["original_path"]).resolve())
        if key in adopted_originals or key in seen_research:
            continue
        seen_research.add(key)
        cat, lane = classify(e.get("title", ""), key, "research-run")
        partial_entries.append({
            "id": slug(key.replace(str(Path.home()), "")),
            "title": e.get("title"),
            "category": cat,
            "lane": lane,
            "status": "partial",
            "origin": "research-run",
            "kind": "partial",
            "owner": str(Path(key).parent).replace(str(Path.home()), "~"),
            "summary": e.get("summary", ""),
            "original_path": key,
            "project_path": "",
            "project_url": "",
            "score": None,
            "feedback": [],
            "review_date": None,
        })

    # Probe metadata + hash in parallel for project entries; probe partial entries too
    def enrich(entry: dict, hash_it: bool = False):
        p = Path(entry.get("project_path") and ROOT / entry["project_path"] or entry["original_path"])
        meta = probe(p)
        entry.update(meta)
        if hash_it:
            entry["sha256"] = sha256(p)
        try:
            entry["mtime"] = dt.datetime.fromtimestamp(p.stat().st_mtime, dt.timezone.utc).isoformat()
        except OSError:
            entry["mtime"] = None
        return entry

    print(f"project videos: {len(catalog_entries)}, research-only partial: {len(partial_entries)}")
    with concurrent.futures.ThreadPoolExecutor(max_workers=12) as ex:
        catalog_entries = list(ex.map(lambda e: enrich(e, hash_it=True), catalog_entries))
        partial_entries = list(ex.map(lambda e: enrich(e, hash_it=False), partial_entries))

    # Deduplicate project copies by content hash; keep the most review-rich record.
    from collections import defaultdict
    groups = defaultdict(list)
    for entry in catalog_entries:
        groups[entry.get("sha256", entry.get("project_path"))].append(entry)

    def keep_rank(e):
        return (
            1 if e.get("score") is not None or e.get("feedback") else 0,
            1 if e.get("origin") == "deliverable-record" else 0,
            0 if e.get("status") == "legacy" else 1,
            len(e.get("summary") or ""),
            1 if e.get("role") in ("master", "film") else 0,
        )

    deduped = []
    for _h, items in groups.items():
        if len(items) == 1:
            deduped.append(items[0])
            continue
        items = sorted(items, key=keep_rank, reverse=True)
        keep = items[0]
        keep["aliases"] = [i["project_path"] for i in items[1:]]
        deduped.append(keep)
        for dup in items[1:]:
            p = ROOT / dup["project_path"]
            if p.exists() and "docs/videos/" in dup["project_path"] and dup["project_path"] != keep["project_path"]:
                try:
                    p.unlink()
                except OSError:
                    pass
    catalog_entries = deduped

    # Thumbnails for project entries (parallel)
    THUMBS_DIR.mkdir(parents=True, exist_ok=True)
    def thumb(entry: dict):
        src = ROOT / entry["project_path"]
        dest = THUMBS_DIR / (entry["id"] + ".jpg")
        if dest.exists() and dest.stat().st_mtime >= src.stat().st_mtime:
            entry["thumbnail"] = str(dest.relative_to(VIDEOS_DIR))
            return entry
        duration = entry.get("duration_seconds") or 0
        seek = max(0.2, min(1.5, duration * 0.2 if duration else 0.5))
        cmd = ["ffmpeg", "-y", "-loglevel", "error", "-ss", f"{seek:.2f}", "-i", str(src),
               "-frames:v", "1", "-vf", "scale='min(720,iw)':-2", "-q:v", "3", str(dest)]
        r = subprocess.run(cmd, capture_output=True, text=True)
        if r.returncode == 0 and dest.exists():
            entry["thumbnail"] = str(dest.relative_to(VIDEOS_DIR))
        return entry

    with concurrent.futures.ThreadPoolExecutor(max_workers=6) as ex:
        catalog_entries = list(ex.map(thumb, catalog_entries))

    catalog_entries.sort(key=lambda e: (e.get("category", ""), e.get("lane", ""), -(e.get("duration_seconds") or 0), e.get("title", "")))
    partial_entries.sort(key=lambda e: e.get("original_path", ""))
    catalog = {
        "schema": "vrooli.video.catalog/v1",
        "generated_at": dt.datetime.now(dt.timezone.utc).isoformat(timespec="seconds"),
        "library_root": "docs/videos",
        "notes": [
            "project_path entries are stored in the project video library under docs/videos/product, /marketing or /demo.",
            "partial entries remain in their research run paths; they are inventoried and linked, not copied.",
            "scores and feedback are copied from exact-version owner deliverable records at build time.",
        ],
        "counts": {
            "project_videos": len(catalog_entries),
            "deliverables": sum(1 for e in catalog_entries if e.get("status") == "deliverable"),
            "partials": len(partial_entries),
            "total_project_bytes": sum(e.get("size_bytes", 0) for e in catalog_entries),
        },
        "videos": catalog_entries,
        "partial_material": partial_entries,
    }
    CATALOG.write_text(json.dumps(catalog, indent=2) + "\n")
    render_gallery(catalog)
    print(f"wrote {CATALOG.relative_to(ROOT)} and docs/videos/index.html")
    print(json.dumps(catalog["counts"], indent=2))
    return 0


def fmt_duration(sec) -> str:
    if not sec:
        return "—"
    sec = float(sec)
    m, s = divmod(int(round(sec)), 60)
    if m >= 60:
        h, m = divmod(m, 60)
        return f"{h}:{m:02d}:{s:02d}"
    return f"{m}:{s:02d}"


def render_gallery(catalog: dict) -> None:
    vids = catalog["videos"]
    partials = catalog["partial_material"]
    def card(e):
        score = e.get("score")
        badge = ""
        if score is not None:
            badge = f'<span class="badge score">{html.escape(str(score))}/10</span>'
        if e.get("status") == "partial":
            badge += '<span class="badge partial">partial</span>'
        elif e.get("status") == "legacy":
            badge += '<span class="badge legacy">legacy</span>'
        fb = "".join(
            f'<p class="feedback"><b>{html.escape(str(f.get("decision") or "feedback"))}{" · "+html.escape(str(f.get("score"))) if f.get("score") is not None else ""}:</b> {html.escape(str(f.get("note")))}</p>'
            for f in (e.get("feedback") or []) if f.get("note")
        )
        poster = f' poster="{html.escape(e["thumbnail"])}"' if e.get("thumbnail") else ""
        src = html.escape(e["project_url"])
        meta = f'{fmt_duration(e.get("duration_seconds"))} · {e.get("width")}×{e.get("height")} · {e.get("fps")} fps · {e.get("size_bytes",0)/1e6:.1f} MB'
        summary = f'<p class="summary">{html.escape(e.get("summary") or "")}</p>' if e.get("summary") else ""
        return f'''<article class="card" data-search="{html.escape((e.get('title','')+' '+e.get('summary','')+' '+e.get('lane','')).lower())}">
<div class="thumb"><video controls preload="metadata"{poster}><source src="{src}" type="video/{'webm' if src.endswith('.webm') else 'mp4'}"></video></div>
<div class="body"><div class="row"><h3>{html.escape(e.get('title',''))}</h3>{badge}</div>
<p class="meta">{html.escape(meta)}</p>{summary}{fb}
<p class="links"><a href="{src}">open file</a> · <code>{html.escape(e.get('project_path',''))}</code></p>
<p class="origin">origin: {html.escape(e.get('original_path',''))}</p></div></article>'''

    order = [("product", "Product and launch films"), ("marketing", "Marketing and ads"), ("demo", "Explainers, game stories, stories and demos")]
    sections = []
    for cat, label in order:
        items = [e for e in vids if e.get("category") == cat]
        if not items:
            continue
        lanes = {}
        for e in items:
            lanes.setdefault(e.get("lane", "other"), []).append(e)
        lane_html = []
        for lane, le in sorted(lanes.items()):
            lane_html.append(f'<h3 class="lane">{html.escape(lane)} <small>{len(le)}</small></h3><div class="grid">' + "".join(card(e) for e in le) + "</div>")
        sections.append(f'<section><h2>{label} <small>{len(items)}</small></h2>{"".join(lane_html)}</section>')
    partial_rows = "".join(
        f'<tr><td>{html.escape(e.get("title") or "")}</td><td>{html.escape(e.get("category",""))}/{html.escape(e.get("lane",""))}</td>'
        f'<td>{fmt_duration(e.get("duration_seconds"))}</td><td>{e.get("width")}×{e.get("height")}</td><td><code>{html.escape(e.get("original_path",""))}</code></td></tr>'
        for e in partials
    )
    counts = catalog["counts"]
    page = f'''<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Vrooli Video Library and Audit</title>
<style>
:root{{--bg:#f4f1ea;--ink:#18211d;--muted:#5d6a63;--card:#fffdf8;--line:#d6d0c3;--accent:#1e6b58;--warn:#9a5b12}}
*{{box-sizing:border-box}}body{{margin:0;background:var(--bg);color:var(--ink);font:16px/1.5 system-ui,-apple-system,Segoe UI,sans-serif}}
header{{padding:3rem max(1rem,calc((100vw - 1200px)/2));background:#14362d;color:#f5f2e8}}
h1{{font-size:clamp(2.2rem,6vw,4rem);line-height:1;margin:0 0 .6rem;letter-spacing:-.04em}}header p{{max-width:75ch;color:#d6e2dc}}
main{{max-width:1240px;margin:auto;padding:1.5rem 1rem 4rem}}h2{{font-size:1.7rem;letter-spacing:-.03em;margin:2.2rem 0 .8rem}}h2 small,h3.lane small{{color:var(--muted);font-weight:500}}
h3.lane{{margin:1.3rem 0 .5rem;font-size:1.05rem;text-transform:uppercase;letter-spacing:.08em;color:var(--accent)}}
.grid{{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,300px),1fr));gap:1rem}}
.card{{background:var(--card);border:1px solid var(--line);border-radius:.7rem;overflow:hidden;display:flex;flex-direction:column}}
.thumb{{background:#0c1210;aspect-ratio:16/9;display:flex}}.thumb video{{width:100%;height:100%;object-fit:contain}}
.body{{padding:.9rem}}.row{{display:flex;gap:.5rem;align-items:flex-start;justify-content:space-between}}h3{{font-size:1.05rem;line-height:1.25;margin:0}}
.badge{{font-size:.75rem;padding:.15rem .45rem;border-radius:999px;white-space:nowrap;border:1px solid var(--line)}}.score{{background:#e2f1e9;color:#145539}}.partial{{background:#fbebd2;color:var(--warn)}}.legacy{{background:#eee;color:#555}}
.meta,.origin{{color:var(--muted);font-size:.82rem;margin:.35rem 0}}.summary{{margin:.45rem 0}}.feedback{{font-size:.86rem;background:#f4f2ea;border-left:3px solid var(--accent);padding:.4rem .55rem;margin:.5rem 0}}
.links a{{color:var(--accent);font-weight:600}}code{{font-size:.78rem;word-break:break-all}}
table{{width:100%;border-collapse:collapse;background:var(--card);font-size:.82rem}}td,th{{border:1px solid var(--line);padding:.4rem;text-align:left;vertical-align:top;word-break:break-word}}th{{background:#e8e3d7}}
.search{{padding:.6rem .8rem;width:min(100%,520px);font:inherit;border:1px solid var(--line);border-radius:.4rem;margin:.5rem 0}}
.note{{background:#fff7e8;border:1px solid #e7d3ae;padding:1rem;border-radius:.5rem}}
</style></head><body>
<header><h1>Vrooli Video Library</h1>
<p>Every project-owned film and video deliverable in one place, with exact duration, resolution, operator score and feedback, plus the full inventory of partial research material. Built from the exact-version deliverable records and project outputs; source files remain unchanged in their research runs.</p>
<p>{counts['project_videos']} project videos · {counts['deliverables']} deliverables · {counts['partials']} research partials catalogued · {counts['total_project_bytes']/1e6:.0f} MB stored in project</p></header>
<main>
<div class="note"><strong>How to read this:</strong> the <em>product</em>, <em>marketing</em> and <em>demo</em> sections hold videos copied into the project library. Scores are the operator's exact-version ratings, not AI judgments. The partial-material table at the bottom links every other generated/working video still in a research run. Read the full audit and progression in <a href="README.md">README.md</a> and <a href="AUDIT.md">AUDIT.md</a>.</div>
<input class="search" id="q" placeholder="Filter project videos by title, lane or summary…" oninput="filterCards(this.value)">
{"".join(sections)}
<section><h2>Partial and working material (research catalog) <small>{len(partials)} files</small></h2>
<p>These files stay in their run folders as evidence/takes/clips; they are inventoried here with path, format and duration so nothing is lost and they can be promoted later when a version becomes a deliverable.</p>
<table><thead><tr><th>File</th><th>Class</th><th>Duration</th><th>Frame</th><th>Original path</th></tr></thead><tbody>{partial_rows}</tbody></table></section>
</main>
<script>
function filterCards(v){{v=v.toLowerCase();document.querySelectorAll('.card').forEach(c=>{{c.style.display=c.dataset.search.includes(v)?'':'none';}});}}
</script></body></html>'''
    (VIDEOS_DIR / "index.html").write_text(page)
    write_markdown_catalog(catalog)


def write_markdown_catalog(catalog: dict) -> None:
    lines = [
        "# Video catalog (generated)",
        "",
        f"Generated {catalog['generated_at']} from exact-version owner deliverable records and project outputs. Historical migration output; the canonical library is now the `video-studio` scenario.",
        "",
        "| Category | Lane | Status | Title | Version | Length | Frame | Score | Project file |",
        "|---|---|---|---|---|---:|---|---|---|",
    ]
    for e in catalog["videos"]:
        score = "" if e.get("score") is None else f"{e['score']}/10"
        url = e.get("project_url") or e.get("project_path")
        lines.append(
            f"| {e.get('category','')} | {e.get('lane','')} | {e.get('status','')} | {e.get('title','').replace('|','/')} | {e.get('version','')} | {fmt_duration(e.get('duration_seconds'))} | {e.get('width')}x{e.get('height')} | {score} | [{url}]({url}) |"
        )
    lines += ["", f"## Partial research material ({len(catalog['partial_material'])} files)", "", "Catalogued in `catalog.json`; originals remain in research run folders.", ""]
    for e in catalog["partial_material"][:50]:
        lines.append(f"- `{e.get('original_path')}` ({fmt_duration(e.get('duration_seconds'))}, {e.get('width')}x{e.get('height')})")
    if len(catalog["partial_material"]) > 50:
        lines.append(f"- ... and {len(catalog['partial_material'])-50} more in catalog.json")
    (VIDEOS_DIR / "CATALOG.md").write_text("\n".join(lines) + "\n")


SEED_CATALOG = ROOT / "scenarios" / "video-studio" / "seeds" / "video-library-catalog.json"


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="cmd", required=True)
    p = sub.add_parser("build")
    p.add_argument("--catalog-only", action="store_true", help="Disabled: use Video Studio import/register flows")
    p.set_defaults(func=legacy_build_disabled)
    p = sub.add_parser("summary")
    p.set_defaults(func=summary)
    args = parser.parse_args()
    return args.func(args)


def legacy_build_disabled(_args) -> int:
    raise SystemExit(
        "Legacy docs/videos build is disabled: media binaries must not be copied into the repo. "
        "Use the video-studio scenario (import-catalog for the archived seed, register-location/promote for new media)."
    )


def summary(_args) -> int:
    if not SEED_CATALOG.exists():
        raise SystemExit("archived seed catalog missing at scenarios/video-studio/seeds/video-library-catalog.json")
    data = json.loads(SEED_CATALOG.read_text())
    print(json.dumps(data["counts"], indent=2))
    for cat in ("product", "marketing", "demo"):
        rows = [v for v in data["videos"] if v["category"] == cat]
        print(f"{cat}: {len(rows)}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
