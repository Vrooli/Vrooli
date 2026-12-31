#!/usr/bin/env python3
"""Move heavy, rebuildable material out of closed research runs, leaving a pointer behind.

  archive.py plan  [--home H] [--archive A] [--topic T] [--json]
  archive.py apply [--home H] [--archive A] --topic T [--run R] [--json]

Candidates live under topics/<t>/runs/<run>/ and are one of two kinds:
  rehearsal   a copy of the Vrooli repository a run made to rehearse on (it holds scenarios/
              plus VISION.md, vrooli.lock or AGENTS.md); archived, never deleted.
  rebuildable dependency and build trees (node_modules, .venv, dist, target, avd, ...); archived
              where the storage owner may reclaim them.
A run is closed when nothing in it outside its candidates changed for --quiet-hours (24) and
no live or paused commission names its topic (apply refuses when Research Desk cannot
say; --no-desk accepts the quiet-hours rule alone). A candidate that any Markdown, JSON or hash-manifest
(SHA256SUMS, *.sha256, MANIFEST) file of the topic names is kept: references must keep resolving.

apply moves each candidate with one rename (same filesystem only; never copy, never delete) to
<archive>/<kind>/<topic>/<path inside the topic>, writes <name>.ARCHIVED.md beside the old place
(new path, size, date, the restore command) and appends to <kind>/index.jsonl. Rehearsal copies are
kept (alarm-only budget); the storage owner may reclaim old rebuildable trees, the pointer saying
what was there. Many copies of one build are common, so apply then hard-links byte-identical files
of matching mode between archived copies (--no-dedupe disables it): every path stays, nothing is
deleted, and a repeated copy costs only what changed.

Standard library; run with python3 -I. Exit 0 done, 1 something refused, 2 usage error.
"""
from __future__ import annotations

import argparse
import datetime as dt
import hashlib
import json
import os
import re
import shutil
import stat
import subprocess
import sys
import time
from pathlib import Path

REBUILDABLE = {"node_modules", ".venv", "venv", "dist", "dist-electron", "build", "builds", "target",
               ".next", "__pycache__", ".pytest_cache", "coverage", ".cache", "site-packages"}
MAX_DEPTH = 4
REF_SUFFIXES = (".md", ".json", ".sha256", ".sha512", ".md5")
REF_NAME = re.compile(r"(?i)(sha\d*sums|checksums|manifest)")

_LAYOUT = Path(__file__).resolve().parent.parent / "references" / "topic-layout.json"
LEGACY_REPO_SIGNATURES = (("scenarios", "VISION.md"), ("scenarios", "vrooli.lock"), ("scenarios", "AGENTS.md"))


def _repo_signatures() -> tuple[tuple[str, ...], ...]:
    """The declared repository-copy signatures, plus the older marker sets so an
    archive made before the declaration still classifies the same way."""
    try:
        declared = json.loads(_LAYOUT.read_text(encoding="utf-8")).get("repository_copies") or []
    except (OSError, ValueError):
        declared = []
    signatures = [tuple(s) for s in declared if s]
    return tuple(dict.fromkeys(signatures + list(LEGACY_REPO_SIGNATURES)))


REPO_SIGNATURES = _repo_signatures()


def kind_of(d: Path) -> str | None:
    if d.name in REBUILDABLE:
        return "rebuildable"
    if any(all((d / m).exists() for m in signature) for signature in REPO_SIGNATURES):
        return "rehearsal"
    return None


def newest_mtime(d: Path, sizes: dict[Path, int] | None = None) -> float:
    """Newest mtime of a folder and everything under it (links not followed)."""
    exclusive = 0
    newest = d.stat().st_mtime
    for root, dirs, files in os.walk(d):
        for name in dirs + files:
            try:
                info = os.lstat(os.path.join(root, name))
                newest = max(newest, info.st_mtime)
                # Rehearsal clones often share multi-GiB Git packs. Only
                # count regular files with one link, using allocated blocks.
                if stat.S_ISREG(info.st_mode) and info.st_nlink == 1:
                    exclusive += getattr(info, "st_blocks", 0) * 512
            except OSError:
                continue
    if sizes is not None and hasattr(os.stat_result, "st_blocks"):
        sizes[d] = exclusive
    return newest


def scan_run(run: Path, sizes: dict[Path, int] | None = None) -> tuple[list[tuple[Path, str]], float]:
    """Candidates in a run and the newest mtime of anything in it, candidates included:
    a write inside a repository copy or build tree means the run is still working."""
    found: list[tuple[Path, str]] = []
    newest = run.stat().st_mtime
    stack = [(run, 0)]
    while stack:
        d, depth = stack.pop()
        try:
            entries = list(os.scandir(d))
        except OSError:
            continue
        for e in entries:
            try:
                if e.is_symlink():
                    continue
                p = Path(e.path)
                k = kind_of(p) if e.is_dir() else None
                if k:
                    found.append((p, k))
                    newest = max(newest, newest_mtime(p, sizes))
                    continue
                newest = max(newest, e.stat().st_mtime)
                if e.is_dir() and depth < MAX_DEPTH:
                    stack.append((p, depth + 1))
            except OSError:
                continue
    return sorted(found), newest


def is_reference_file(name: str) -> bool:
    """Files whose text can name a candidate: Markdown, JSON and hash or file manifests."""
    return not name.endswith(".ARCHIVED.md") and (name.endswith(REF_SUFFIXES) or bool(REF_NAME.search(name)))


def cited_forms(here: Path, run: Path, t: Path) -> set[str]:
    """How a file in folder `here` names target t: from the run folder when inside the run,
    from the topic's runs/ folder when outside, and relative to `here` when t is below it."""
    key = t.relative_to(run).as_posix() + "/"
    inside = here == run or run in here.parents
    forms = {key, run.name + "/" + key} if inside else {run.name + "/" + key}
    if here in t.parents:
        forms.add(t.relative_to(here).as_posix() + "/")
    return forms


def references(topic: Path, run: Path, targets: list[Path]) -> dict[Path, str]:
    """Targets that a Markdown, JSON or hash-manifest file of the topic names (see
    cited_forms), each with one citing file. References must keep resolving."""
    hits: dict[Path, str] = {}
    for root, dirs, files in os.walk(topic):
        here = Path(root)
        dirs[:] = [x for x in dirs if here / x not in targets and x not in REBUILDABLE]
        for f in files:
            if not is_reference_file(f):
                continue
            try:
                text = (here / f).read_text(encoding="utf-8", errors="replace")
            except OSError:
                continue
            for t in targets:
                if t not in hits and any(form in text for form in cited_forms(here, run, t)):
                    hits[t] = str((here / f).relative_to(topic))
    return hits


def live_topics() -> tuple[set[str], str]:
    """Topics of live or paused commissions, from Research Desk when it answers."""
    out: set[str] = set()
    for state in ("live", "paused"):
        try:
            r = subprocess.run(["research-desk", "commissions", "--state", state, "--json"],
                               capture_output=True, text=True, timeout=60)
            data = json.loads(r.stdout)
        except (OSError, ValueError, subprocess.TimeoutExpired) as exc:
            return out, f"Research Desk unavailable ({exc.__class__.__name__}); only the quiet-hours rule guards live runs"
        items = data.get("commissions", data) if isinstance(data, dict) else data
        for c in items or []:
            for t in c.get("topics") or []:
                out.add(t.get("topic", "") if isinstance(t, dict) else str(t))
    return out - {""}, ""


def du(paths: list[Path]) -> int:
    if not paths:
        return 0
    try:
        r = subprocess.run(["du", "-s", "--block-size=1", "-c", *map(str, paths)], capture_output=True, text=True, timeout=600)
        return int(r.stdout.strip().splitlines()[-1].split()[0])
    except (OSError, ValueError, IndexError, subprocess.TimeoutExpired):
        return -1


def plan(home: Path, topic: str | None, run: str | None, quiet_hours: float, live: set[str]) -> dict:
    now = time.time()
    items, refused = [], []
    sizes: dict[Path, int] = {}
    topics = [home / "topics" / topic] if topic else sorted((home / "topics").iterdir())
    for t in topics:
        runs = t / "runs"
        if not runs.is_dir():
            continue
        for r in sorted(runs.iterdir()):
            if not r.is_dir() or (run and r.name != run):
                continue
            cands, newest = scan_run(r, sizes)
            if not cands:
                continue
            why = ""
            if t.name in live:
                why = "a live or paused commission names this topic"
            elif now - newest < quiet_hours * 3600:
                why = f"written {int((now - newest) / 3600)} h ago"
            if why:
                refused += [{"path": str(c.relative_to(home)), "kind": k, "why": why} for c, k in cands]
                continue
            refs = references(t, r, [c for c, _ in cands])
            for c, k in cands:
                if c in refs:
                    refused.append({"path": str(c.relative_to(home)), "kind": k, "why": "linked from " + refs[c]})
                else:
                    items.append({"path": str(c.relative_to(home)), "kind": k, "topic": t.name})
    for rows in (items, refused):
        for row in rows:
            path = home / row["path"]
            if path in sizes:
                row["single_link_bytes"] = sizes[path]
        rows.sort(key=lambda row: -row.get("single_link_bytes", 0))
    return {"items": items, "refused": refused}


def dedupe(root: Path) -> dict:
    """Hard-link byte-identical files that also share a mode under root. Nothing is
    deleted: each path remains. Uses the util-linux `hardlink` binary when present
    and a matching Python pass otherwise. Returns the bytes the filesystem stopped
    charging for."""
    if not root.is_dir():
        return {"tool": "none", "saved_bytes": 0}
    before = du([root])
    binary = shutil.which("hardlink")
    if binary:
        try:
            # Per-file failures (a directory the caller cannot write, an
            # owner it cannot match) are normal and must not hide the links
            # that did succeed, so the exit status is not treated as fatal.
            subprocess.run([binary, "-t", "-q", str(root)], check=False, timeout=3600)
        except (OSError, subprocess.SubprocessError):
            return {"tool": "hardlink", "saved_bytes": 0, "error": "hardlink failed"}
        tool = "hardlink"
    else:
        _dedupe_python(root)
        tool = "python"
    after = du([root])
    return {"tool": tool, "saved_bytes": max(before - after, 0)}


def _dedupe_python(root: Path) -> None:
    # Same mode and owner as well as content: a hard link shares one inode, so
    # merging a 755 file with an identical 644 file would silently change one.
    by_size: dict[tuple[int, int, int, int, int], list[Path]] = {}
    for d, _dirs, files in os.walk(root):
        for f in files:
            p = Path(d) / f
            try:
                if p.is_symlink() or not p.is_file():
                    continue
                st = p.stat()
            except OSError:
                continue
            if st.st_size == 0:
                continue
            by_size.setdefault((st.st_dev, st.st_size, st.st_mode, st.st_uid, st.st_gid), []).append(p)
    for paths in by_size.values():
        if len(paths) < 2:
            continue
        keep: dict[bytes, Path] = {}
        for p in paths:
            try:
                h = hashlib.blake2b(digest_size=32)
                with p.open("rb") as fh:
                    for chunk in iter(lambda: fh.read(1 << 20), b""):
                        h.update(chunk)
                key = h.digest()
            except OSError:
                continue
            if key not in keep:
                keep[key] = p
                continue
            temp = p.with_name(p.name + ".dedupe-tmp")
            try:
                os.link(keep[key], temp)
                os.replace(temp, p)
            except OSError:
                try:
                    temp.unlink()
                except OSError:
                    pass


def apply(home: Path, archive: Path, result: dict, *, dedupe_archive: bool = True) -> list[dict]:
    moved = []
    today = dt.datetime.now(dt.timezone.utc).strftime("%Y-%m-%dT%H:%MZ")
    for it in result["items"]:
        src = home / it["path"]
        dest = archive / it["kind"] / Path(it["path"]).relative_to("topics")
        if dest.exists():
            result["refused"].append({**it, "why": f"{dest} already exists"})
            continue
        size = du([src])
        dest.parent.mkdir(parents=True, exist_ok=True)
        try:
            os.rename(src, dest)
        except OSError as exc:
            result["refused"].append({**it, "why": f"not moved ({exc.strerror}); archive only by rename on one filesystem"})
            continue
        pointer = src.with_name(src.name + ".ARCHIVED.md")
        pointer.write_text(
            f"# {src.name} — archived\n\nMoved on {today} to `{dest}` ({size / 2**20:.0f} MiB, kind {it['kind']}).\n"
            f"Nothing was deleted. Restore with:\n\n    mv '{dest}' '{src}'\n"
            + ("\nA rebuildable tree may later be reclaimed by the storage owner; if the path is gone, rebuild it\n"
               "with the run's own install or build command.\n" if it["kind"] == "rebuildable" else ""), encoding="utf-8")
        record = {**it, "to": str(dest), "bytes": size, "at": today}
        with (archive / it["kind"] / "index.jsonl").open("a", encoding="utf-8") as f:
            f.write(json.dumps(record) + "\n")
        moved.append(record)
    if dedupe_archive and moved:
        result["dedupe"] = {kind: dedupe(archive / kind) for kind in ("rehearsal", "rebuildable")
                            if (archive / kind).is_dir()}
    return moved


def main(argv: list[str] | None = None) -> int:
    p = argparse.ArgumentParser(prog="archive.py", description=__doc__.split("\n\n")[0])
    p.add_argument("mode", choices=["plan", "apply"])
    p.add_argument("--home", type=Path, default=Path.home() / ".vrooli" / "research")
    p.add_argument("--archive", type=Path, default=Path.home() / ".vrooli" / "archive" / "research")
    p.add_argument("--topic")
    p.add_argument("--run")
    p.add_argument("--quiet-hours", type=float, default=24)
    p.add_argument("--no-desk", action="store_true", help="do not ask Research Desk for live topics")
    p.add_argument("--no-dedupe", action="store_true", help="do not hard-link identical files after moving")
    p.add_argument("--json", action="store_true")
    a = p.parse_args(argv)
    if a.mode == "apply" and not a.topic:
        p.error("apply needs --topic")
    if a.topic and ("/" in a.topic or not (a.home / "topics" / a.topic).is_dir()):
        p.error(f"no topic {a.topic!r} under {a.home}")
    live, note = (set(), "live check skipped (--no-desk)") if a.no_desk else live_topics()
    if note and not a.no_desk and a.mode == "apply":
        print(f"refused: {note}. Pass --no-desk to move on the quiet-hours rule alone.", file=sys.stderr)
        return 1
    result = plan(a.home, a.topic, a.run, a.quiet_hours, live)
    result["total_bytes"] = du([a.home / i["path"] for i in result["items"]])
    if note:
        result["note"] = note
    if a.mode == "apply":
        result["moved"] = apply(a.home, a.archive, result, dedupe_archive=not a.no_dedupe)
    if a.json:
        print(json.dumps(result, indent=2))
    else:
        verb = "moved" if a.mode == "apply" else "would move"
        rows = result.get("moved", result["items"])
        print(f"{verb} {len(rows)} item(s), {max(result['total_bytes'], 0) / 2**30:.1f} GiB on disk"
              + (f" (archive: {a.archive})" if a.mode == "apply" else ""))
        def size_label(it):
            if "single_link_bytes" not in it:
                return ""
            return f"{it['single_link_bytes'] / 2**20:9.1f} MiB single-link  "

        for it in rows:
            print(f"  {size_label(it)}{it['kind']:<11} {it['path']}")
        for it in result["refused"]:
            print(f"  {size_label(it)}kept        {it['path']} — {it['why']}")
        for kind, out in (result.get("dedupe") or {}).items():
            print(f"  dedupe {kind}: {out['saved_bytes'] / 2**20:.0f} MiB freed by hard-linking identical files")
        if note:
            print("note: " + note)
    return 1 if a.mode == "apply" and len(result.get("moved", [])) < len(result["items"]) else 0


if __name__ == "__main__":
    sys.exit(main())
