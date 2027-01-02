#!/usr/bin/env python3
"""Check the research home against the topic standard and heal what is safe.

  research_hygiene.py check  [--home H] [--topic T] [--commissions FILE|-] [--json]
  research_hygiene.py apply  [--home H] [--commissions FILE|-] [--log FILE] [--archive DIR] [--json]
  research_hygiene.py move   SRC DST [--home H] [--log FILE] [--dry-run] [--json]
  research_hygiene.py standard [--write]

The standard is data: ../references/topic-layout.json. `check` reads the home and reports each
finding with its kind, path, plain description and exact fix; it writes nothing. `apply` runs the
same check, performs only the repairs the standard marks `safe` (move bytecode caches to the
rebuildable research archive, move a quiet dated one-off into runs/ with its links rewritten,
archive an empty folder, regenerate stale generated indexes), logs every path it touched as
one JSON line each in --log, then checks again and reports what is left. Everything left needs an
owner's judgment. `move` relocates one file or folder inside the home and rewrites the Markdown
and HTML links (relative and absolute) that point into it, and the moved files' own relative links
out. Records keep the paths they recorded: absolute paths inside the moved tree, files under the
layout's record_dirs (history, reviews, evidence, receipts, ...) and repository copies are not
rewritten. References it cannot rewrite (data and code files) are reported, never silently broken. `standard` renders the
generated blocks of ../references/topic-folder.md from the data (--write) or exits 1 when the page drifts.

Nothing is deleted: moved trees keep their bytes; caches and empty folders go to the archive.
Exit: 0 no findings (or the page matches), 1 findings remain (or the page drifts), 2 usage or
unreadable input. Standard library only; run with python3 -I.
"""
from __future__ import annotations

import argparse
import datetime as dt
import fnmatch
import hashlib
import importlib.util
import json
import mmap
import os
import re
import shutil
import sys
from pathlib import Path
from urllib.parse import quote, unquote

sys.dont_write_bytecode = True

HERE = Path(__file__).resolve().parent
LAYOUT = HERE.parent / "references" / "topic-layout.json"
STANDARD_PAGE = HERE.parent / "references" / "topic-folder.md"
NAVIGATION = HERE.parents[2] / "scripts" / "research_navigation.py"
MISSION_CHECK = HERE / "mission_check.py"
RECORDS = HERE.parents[4] / "tools" / "deliverable-records" / "deliverable_records.py"
SCHEMA = "research-desk.research-hygiene/v1"
TEXT_LINKED = (".md", ".html", ".htm")
TEXT_OTHER = (".json", ".jsonl", ".py", ".sh", ".txt", ".yaml", ".yml", ".toml", ".js", ".ts")
MAX_TEXT = 2 * 1024 * 1024
TABLE_START = "<!-- layout:{name}:start (generated) -->"
TABLE_END = "<!-- layout:{name}:end -->"


class HygieneError(Exception):
    pass


def load_layout(path: Path = LAYOUT) -> dict:
    try:
        layout = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, ValueError) as exc:
        raise HygieneError(f"cannot read the standard {path}: {exc}")
    if layout.get("schema") != "research-desk.topic-layout/v1":
        raise HygieneError(f"{path} is not research-desk.topic-layout/v1")
    return layout


def _module(name: str, path: Path):
    """Load a sibling tool by path (python3 -I leaves the script folder off sys.path)."""
    key = f"_hygiene_{name}"
    if key in sys.modules:
        return sys.modules[key]
    spec = importlib.util.spec_from_file_location(key, path)
    if spec is None or spec.loader is None:
        raise HygieneError(f"cannot load {path}")
    module = importlib.util.module_from_spec(spec)
    sys.modules[key] = module  # dataclasses resolve their module through sys.modules
    try:
        spec.loader.exec_module(module)
    except BaseException:
        sys.modules.pop(key, None)
        raise
    return module


def _now() -> dt.datetime:
    return dt.datetime.now(dt.timezone.utc)


def _stamp(at: dt.datetime) -> str:
    return at.strftime("%Y-%m-%dT%H:%M:%SZ")


def _read_text(path: Path, needle: str | None = None) -> str | None:
    """The file's text; a file over MAX_TEXT (a review page with embedded media) is read only when it
    contains `needle`, found by a memory-mapped byte search, so no link into a moved path is missed."""
    try:
        if path.stat().st_size > MAX_TEXT:
            if needle is None:
                return None
            with path.open("rb") as handle, mmap.mmap(handle.fileno(), 0, access=mmap.ACCESS_READ) as data:
                if data.find(needle.encode()) < 0:
                    return None
        return path.read_text(encoding="utf-8")
    except (OSError, UnicodeDecodeError, ValueError):
        return None


# ---------------------------------------------------------------- the check

class Report:
    def __init__(self, home: Path, layout: dict, at: dt.datetime):
        self.home, self.layout, self.at = home, layout, at
        self.findings: list[dict] = []
        self.unchecked: list[dict] = []
        self.topics = 0

    def add(self, kind: str, path: Path, detail: str, *, topic: str | None, **extra) -> None:
        spec = self.layout["findings"][kind]
        self.findings.append({
            "kind": kind, "repair": spec["repair"], "scope": "topic" if topic else "home", "topic": topic,
            "path": self.rel(path), "plain": spec["plain"], "detail": detail, "fix": spec["fix"], **extra,
        })

    def skip(self, what: str, error: str) -> None:
        self.unchecked.append({"what": what, "error": error[:400]})

    def rel(self, path: Path) -> str:
        try:
            return path.relative_to(self.home).as_posix()
        except ValueError:
            return str(path)

    def as_dict(self) -> dict:
        counts: dict[str, int] = {}
        for finding in self.findings:
            counts[finding["kind"]] = counts.get(finding["kind"], 0) + 1
        by_topic: dict[str, int] = {}
        for finding in self.findings:
            key = finding["topic"] or "(home)"
            by_topic[key] = by_topic.get(key, 0) + 1
        return {
            "schema": SCHEMA, "home": str(self.home), "at": _stamp(self.at), "topics": self.topics,
            "counts": dict(sorted(counts.items())), "by_topic": dict(sorted(by_topic.items())),
            "safe": sum(1 for f in self.findings if f["repair"] == "safe"),
            "judgment": sum(1 for f in self.findings if f["repair"] == "judgment"),
            "findings": sorted(self.findings, key=lambda f: (f["topic"] or "", f["kind"], f["path"])),
            "unchecked": self.unchecked,
        }


def _entries(layout_part: dict) -> dict[str, str]:
    return {entry["name"]: entry["type"] for entry in layout_part["entries"]}


def _kind_ok(path: Path, kind: str) -> bool:
    return path.is_dir() if kind == "dir" else path.is_file()


def _newest_mtime(path: Path, skip: set[str]) -> float:
    newest = path.lstat().st_mtime
    if not path.is_dir() or path.is_symlink():
        return newest
    for parent, dirs, files in os.walk(path, followlinks=False):
        dirs[:] = [d for d in dirs if d not in skip]
        for name in files + dirs:
            try:
                newest = max(newest, os.lstat(os.path.join(parent, name)).st_mtime)
            except OSError:
                continue
    return newest


def _walk_topic(topic_dir: Path, layout: dict, cutoff: float):
    """One pass over a topic: caches, recent reviewable files and deliverable owners."""
    skip = set(layout["skip_dirs"]) - {".deliverables"}
    caches_names = set(layout["caches"])
    review = layout["reviewable"]
    extensions = tuple(review["extensions"])
    patterns = review["names"]
    ignore = set(review["ignore_dirs"])
    caches, outputs, owners = [], [], []
    for parent, dirs, files in os.walk(topic_dir, followlinks=False):
        here = Path(parent)
        if ".deliverables" in dirs:
            owners.append(here)
        keep = []
        for name in dirs:
            if name in caches_names:
                caches.append(here / name)
            elif name not in skip and name != ".deliverables" and not (here / name).is_symlink():
                keep.append(name)
        dirs[:] = keep
        if ignore.intersection(here.relative_to(topic_dir).parts):
            continue
        for name in files:
            lower = name.lower()
            if not (lower.endswith(extensions) or any(fnmatch.fnmatchcase(name, p) for p in patterns)):
                continue
            path = here / name
            try:
                info = path.lstat()
            except OSError:
                continue
            if not path.is_symlink() and info.st_mtime >= cutoff and info.st_size > 0:
                outputs.append(path)
    return caches, outputs, owners


def _unit(topic_dir: Path, path: Path, unit_dirs: set[str]) -> Path:
    parts = path.relative_to(topic_dir).parts
    if len(parts) >= 3 and parts[0] in unit_dirs:
        return topic_dir / parts[0] / parts[1]
    return topic_dir / parts[0] if len(parts) > 1 else topic_dir


def _registered(owners: list[Path], report: Report):
    """Deliverable entries for the given owner homes, read with the records tool (never a second parser)."""
    if not owners:
        return []
    try:
        records = _module("records", RECORDS)
        return records.scan(owners, recursive=False)["entries"]
    except Exception as exc:  # noqa: BLE001  (an unreadable tool is reported, never a quiet pass)
        report.skip("deliverable records", f"{type(exc).__name__}: {exc}")
        return None


def _files_of(entry: dict) -> list[Path]:
    owner = Path(entry["owner"])
    manifest = entry["manifest"]
    refs = [manifest.get("path")] + [part.get("path") for part in manifest.get("parts") or []]
    refs += [(manifest.get(key) or {}).get("path") for key in ("preview", "evidence")]
    return [owner / ref for ref in refs if ref]


def _check_topic(report: Report, topic_dir: Path, curated: set[str], cutoff: float):
    layout, name = report.layout, topic_dir.name
    standard = _entries(layout["topic"])
    names_ok = re.compile(layout["names"]["pattern"])
    dated = re.compile(layout["dated"]["pattern"])
    hand = set(layout["hand_indexes"]["topic"])
    for required in layout["topic"]["required"]:
        if not (topic_dir / required).is_file():
            report.add("missing-required", topic_dir / required, f"{required} is missing.", topic=name)
    for entry in sorted(topic_dir.iterdir()):
        rel = entry.name
        if rel in standard and _kind_ok(entry, standard[rel]) and not entry.is_symlink():
            continue
        if rel in layout["caches"]:
            continue  # reported by the walk with every other cache
        if rel in hand:
            report.add("hand-index", entry, f"{rel} duplicates a generated index.", topic=name)
        elif not names_ok.match(rel):
            report.add("malformed-name", entry, f"{rel!r} breaks the name rule.", topic=name)
        elif entry.is_dir() and not entry.is_symlink() and dated.search(rel):
            report.add("dated-one-off", entry, f"Dated folder {rel} sits outside runs/.", topic=name,
                       to=report.rel(topic_dir / "runs" / rel))
        elif entry.is_symlink() and not entry.exists():
            report.add("dangling-link", entry, f"{rel} points to a missing {os.readlink(entry)}.", topic=name)
        elif entry.is_dir() and not entry.is_symlink() and _empty(entry):
            report.add("empty-folder", entry, f"Top-level folder {rel} is empty.", topic=name)
        else:
            what = "folder" if entry.is_dir() else "file"
            report.add("outside-layout", entry, f"Top-level {what} {rel} is not in the topic standard.", topic=name)
    runs = topic_dir / "runs"
    if runs.is_dir() and not runs.is_symlink():
        for run in sorted(runs.iterdir()):
            rel = f"runs/{run.name}"
            if run.is_symlink():
                if not run.exists():
                    report.add("dangling-link", run, f"{rel} points to a missing {os.readlink(run)}.", topic=name)
                continue
            if not run.is_dir():
                kind = "hand-index" if rel in hand else "outside-layout"
                report.add(kind, run, f"Loose file {rel}: runs/ holds run folders.", topic=name)
                continue
            if not names_ok.match(run.name):
                report.add("malformed-name", run, f"Run folder {run.name!r} breaks the name rule.", topic=name)
            if run.name in layout["caches"]:
                continue
            # Count outer markers without descending into generated dependency trees.
            policy = layout["workspace_review"]
            for relative, marker in policy["markers"].items():
                parent = run / relative
                if not parent.is_dir() or parent.resolve() != parent:
                    continue
                try:
                    with os.scandir(parent) as entries:
                        count = sum(1 for item in entries if item.is_dir(follow_symlinks=False)
                                    and (Path(item.path) / marker).exists())
                except OSError as exc:
                    report.skip(report.rel(parent), str(exc))
                    continue
                if count >= policy["minimum"]:
                    report.add("repeated-workspaces", parent, f"{count} workspaces contain {marker}.",
                               topic=name, count=count)
            entry_points = layout["topic"]["run_entry_points"]
            if not any((run / point).is_file() for point in entry_points) and \
                    run.relative_to(report.home).as_posix() not in curated:
                report.add("run-no-entry", run, f"{rel} has no {' or '.join(entry_points)}.", topic=name)
    caches, outputs, owners = _walk_topic(topic_dir, layout, cutoff)
    for cache in caches:
        report.add("bytecode-cache", cache, f"{report.rel(cache)} is a rebuildable cache.", topic=name)
    return outputs, owners


def _check_outputs(report: Report, topics: dict[str, tuple[Path, list[Path], list[Path]]]):
    owners = [owner for _, _, topic_owners in topics.values() for owner in topic_owners]
    entries = _registered(owners, report)
    if entries is None:
        return
    covered = [path.resolve() for entry in entries for path in _files_of(entry)]
    owner_dirs = {Path(entry["owner"]).resolve() for entry in entries}
    ids: dict[str, set[str]] = {}
    for entry in entries:
        owner = Path(entry["owner"]).resolve()
        for topic, (topic_dir, _, _) in topics.items():
            if owner == topic_dir.resolve() or topic_dir.resolve() in owner.parents:
                ids.setdefault(entry["manifest"]["deliverable_id"], set()).add(topic)
    for deliverable, owners_of in sorted(ids.items()):
        if len(owners_of) > 1:
            for topic in sorted(owners_of):
                report.add("duplicate-deliverable-id", topics[topic][0] / ".deliverables" / deliverable,
                           f"{deliverable} is registered in {', '.join(sorted(owners_of))}.", topic=topic)
    unit_dirs = set(report.layout["topic"]["unit_dirs"])
    for topic, (topic_dir, outputs, _) in sorted(topics.items()):
        units: dict[Path, list[Path]] = {}
        for path in outputs:
            units.setdefault(_unit(topic_dir, path, unit_dirs), []).append(path)
        for unit, files in sorted(units.items()):
            real = unit.resolve()
            if real in owner_dirs or any(path == real or real in path.parents for path in covered):
                continue
            if unit == topic_dir and topic_dir.resolve() in owner_dirs:
                continue
            if _disposed(unit, report.layout):
                continue
            sample = ", ".join(sorted(path.relative_to(unit).as_posix() for path in files)[:3])
            report.add("unregistered-output", unit,
                       f"{len(files)} reviewable file(s) from the last {report.layout['reviewable']['recent_days']} days, "
                       f"none registered (for example {sample}).", topic=topic, count=len(files))


def _empty(folder: Path) -> bool:
    """No file or link anywhere below: only (nested) empty folders."""
    return not any(path.is_file() or path.is_symlink() for path in folder.rglob("*"))


def _disposed(unit: Path, layout: dict) -> bool:
    """The owner said what the outputs are: a `Deliverables:` line in the unit's entry point or brief."""
    marker = re.compile(r"(?m)^\s*(?:[-*]\s*)?\**" + re.escape(layout["reviewable"]["disposition"]) + r"\**\s*\S")
    for name in layout["reviewable"]["disposition_pages"]:
        text = _read_text(unit / name)
        if text and marker.search(text):
            return True
    return False


def _check_home(report: Report, commissions: dict | None):
    home, layout = report.home, report.layout
    standard = _entries(layout["home"])
    names_ok = re.compile(layout["names"]["pattern"])
    hand = set(layout["hand_indexes"]["home"])
    for entry in sorted(home.iterdir()):
        name = entry.name
        if name in standard and _kind_ok(entry, standard[name]) and not entry.is_symlink():
            continue
        if name in hand:
            report.add("hand-index", entry, f"{name} duplicates the generated indexes.", topic=None)
        elif entry.is_symlink() and not entry.exists():
            report.add("dangling-link", entry, f"{name} points to a missing {os.readlink(entry)}.", topic=None)
        elif not names_ok.match(name):
            report.add("malformed-name", entry, f"{name!r} breaks the name rule.", topic=None)
        else:
            report.add("root-orphan", entry, f"{name} is outside the research-home layout.", topic=None)
    topics = home / "topics"
    for entry in sorted(topics.iterdir()):
        if entry.is_symlink():
            if not entry.exists():
                report.add("dangling-link", entry, f"Alias {entry.name} points to a missing {os.readlink(entry)}.", topic=None)
        elif not entry.is_dir():
            report.add("stray-entry", entry, f"File {entry.name} sits among the topic folders.", topic=None)
        elif not names_ok.match(entry.name):
            report.add("malformed-name", entry, f"Topic folder {entry.name!r} breaks the name rule.", topic=None)
    reviews = home / "reviews"
    grace = report.at.timestamp() - layout["review_grace_days"] * 86400
    if reviews.is_dir():
        for entry in sorted(reviews.iterdir()):
            if entry.is_symlink():
                continue
            if entry.is_file():
                report.add("review-without-page", entry, f"Loose file {entry.name} in reviews/.", topic=None)
                continue
            pages = layout["review_pages"]
            if any((entry / page).is_file() for page in pages) or any(child.is_file() for child in entry.glob(f"*/{pages[0]}")):
                continue
            if entry.lstat().st_mtime > grace:
                continue  # a review in progress creates its folder first
            if _empty(entry):
                report.add("empty-folder", entry, f"reviews/{entry.name} is empty.", topic=None)
            else:
                report.add("review-without-page", entry, f"reviews/{entry.name} has no {' or '.join(layout['review_pages'])}.", topic=None)
    for index in layout["generated_indexes"]:
        try:
            current, wanted = _index_texts(home, index["generator"], commissions)
        except HygieneError as exc:
            report.skip(index["path"], str(exc))
            continue
        except Exception as exc:  # noqa: BLE001  (a generator failure is unknown, never fresh)
            report.skip(index["path"], f"{type(exc).__name__}: {exc}")
            continue
        if current != wanted:
            report.add("stale-index", home / index["path"], f"{index['path']} differs from its generator ({index['generator']}).",
                       topic=None, generator=index["generator"])


def _mission_table(home: Path):
    mc = _module("mission_check", MISSION_CHECK)
    reports = []
    for tdir in mc.topics(home, None):
        mission = tdir / "MISSION.md"
        rep = mc.check_mission(tdir.name, mission) if mission.exists() else mc.TopicReport(tdir.name, errors=["MISSION.md missing"])
        reports.append(rep)
    return mc, mc.render_markdown(reports)


def _index_texts(home: Path, generator: str, commissions: dict | None) -> tuple[str | None, str]:
    """(file text now, text the generator would write) for one generated index."""
    if generator == "mission-table":
        mc, table = _mission_table(home)
        text = _read_text(home / "README.md") or ""
        if mc.PORTFOLIO_START not in text or mc.PORTFOLIO_END not in text:
            raise HygieneError("README.md has no mission-table markers")
        current = text.split(mc.PORTFOLIO_START, 1)[1].split(mc.PORTFOLIO_END, 1)[0].strip("\n")
        return current, table
    nav = _module("navigation", NAVIGATION)
    dest = home / "navigation"
    if generator == "runs":
        return _read_text(dest / "RUNS.md"), nav.render_runs(home, dest)
    if generator == "commissions":
        if commissions is None:
            raise HygieneError("no Research Desk commissions snapshot given (--commissions)")
        return _read_text(dest / "COMMISSIONS.md"), nav.render_commissions(home, dest, commissions)
    raise HygieneError(f"unknown generator {generator!r}")


def check(home: Path, layout: dict, *, topic: str | None = None, commissions: dict | None = None,
          at: dt.datetime | None = None) -> Report:
    home = home.resolve()
    if not (home / "topics").is_dir():
        raise HygieneError(f"{home} has no topics/ folder")
    report = Report(home, layout, at or _now())
    cutoff = report.at.timestamp() - layout["reviewable"]["recent_days"] * 86400
    curated: set[str] = set()
    try:
        curated = set(json.loads((home / "navigation" / "run-entry-points.json").read_text(encoding="utf-8")))
    except FileNotFoundError:
        pass
    except (OSError, ValueError) as exc:
        report.skip("navigation/run-entry-points.json", str(exc))
    dirs = [p for p in sorted((home / "topics").iterdir()) if p.is_dir() and not p.is_symlink()]
    if topic:
        dirs = [p for p in dirs if p.name == topic]
        if not dirs:
            raise HygieneError(f"no topic {topic!r}")
    topics = {}
    for topic_dir in dirs:
        outputs, owners = _check_topic(report, topic_dir, curated, cutoff)
        topics[topic_dir.name] = (topic_dir, outputs, owners)
    report.topics = len(topics)
    if topic:
        # Duplicate IDs need every topic's records; a one-topic check reads them all but reports only its own.
        everyone = {p.name: (p, [], _walk_owners(p, layout)) for p in (home / "topics").iterdir()
                    if p.is_dir() and not p.is_symlink() and p.name != topic}
        _check_outputs(report, {**everyone, **topics})
        report.findings = [f for f in report.findings if f["topic"] == topic]
    else:
        _check_outputs(report, topics)
        _check_home(report, commissions)
    return report


def _walk_owners(topic_dir: Path, layout: dict) -> list[Path]:
    owners = [topic_dir] if (topic_dir / ".deliverables").is_dir() else []
    for group in layout["topic"]["unit_dirs"]:
        base = topic_dir / group
        if base.is_dir():
            owners += [p for p in base.iterdir() if (p / ".deliverables").is_dir()]
    return owners


# ---------------------------------------------------------------- moving with links kept

LINK_MD = re.compile(r"(\]\()(<[^>]+>|[^)\s]+)((?:\s+\"[^\"]*\")?\))")
LINK_HTML = re.compile(r"((?:href|src)=[\"'])([^\"']+)([\"'])")


def _split_target(target: str) -> tuple[str, str]:
    for mark in ("#", "?"):
        if mark in target:
            base, _, rest = target.partition(mark)
            return base, mark + rest
    return target, ""


def _external(target: str) -> bool:
    return not target or target.startswith(("#", "mailto:", "data:")) or re.match(r"^[a-zA-Z][a-zA-Z0-9+.-]*://", target) is not None


def _relocated(path: Path, src: Path, dst: Path) -> Path | None:
    if path == src:
        return dst
    try:
        return dst / path.relative_to(src)
    except ValueError:
        return None


def _entry_points_moved(home: Path, src: Path, dst: Path, text: str) -> str | None:
    """navigation/run-entry-points.json after the move: run keys (home-relative) and their links (run-relative)
    follow the moved path. None when nothing in the map changes."""
    curated = json.loads(text)
    updated, changed = {}, False
    for run, row in curated.items():
        old_run = home / run
        new_run = _relocated(old_run, src, dst) or old_run
        links = {}
        for rel, label in (row.get("links") or {}).items():
            target = Path(os.path.normpath(old_run / rel))
            new_target = _relocated(target, src, dst) or target
            new_rel = os.path.relpath(new_target, new_run) if (new_run, new_target) != (old_run, target) else rel
            changed |= new_rel != rel
            links[new_rel] = label
        key = new_run.relative_to(home).as_posix()
        changed |= key != run
        updated[key] = {**row, "links": links} if "links" in row else row
    return json.dumps(updated, indent=2, ensure_ascii=False) + "\n" if changed else None


def _rewrite_links(text: str, file_old: Path, file_new: Path, src: Path, dst: Path, *, escaping_only: bool = False) -> str:
    """Rewrite every relative or absolute link of one Markdown/HTML file whose target moved, or whose own place moved."""
    def fix(match: re.Match) -> str:
        head, target, tail = match.group(1), match.group(2), match.group(3)
        angle = target.startswith("<") and target.endswith(">")
        raw = target[1:-1] if angle else target
        if _external(raw):
            return match.group(0)
        base, suffix = _split_target(raw)
        if not base:
            return match.group(0)
        decoded = unquote(base)
        absolute = decoded.startswith("/")
        if escaping_only and absolute:
            return match.group(0)
        resolved = Path(os.path.normpath(decoded if absolute else os.path.join(file_old.parent, decoded)))
        moved = _relocated(resolved, src, dst)
        new_target = moved or resolved
        if moved is None and file_old == file_new:
            return match.group(0)
        if absolute:
            if moved is None:
                return match.group(0)
            out = str(new_target)
        else:
            out = os.path.relpath(new_target, file_new.parent)
            if decoded.endswith("/") and not out.endswith("/"):
                out += "/"
        if out == decoded:
            return match.group(0)
        out = quote(out, safe="/:@!$&'()*+,;=-._~") if base != decoded or "%" in base else out
        out += suffix
        return f"{head}<{out}>{tail}" if angle else f"{head}{out}{tail}"

    text = LINK_MD.sub(fix, text)
    return LINK_HTML.sub(fix, text)


def _rewritten(text: str, file_old: Path, file_new: Path, home: Path, src: Path, dst: Path) -> str:
    """Navigation outside the moved tree follows it; files inside keep their bytes except relative links
    that leave the tree (their depth changed). Absolute paths inside are records of where work ran and
    stay as written, as in every earlier research-home migration."""
    if file_old != file_new:
        return _rewrite_links(text, file_old, file_new, src, dst, escaping_only=True)
    return _rewrite_plain(_rewrite_links(text, file_old, file_new, src, dst), home, src, dst)


def _path_pattern(home: Path, src: Path) -> re.Pattern:
    rel = src.relative_to(home).as_posix()
    # A root-level name alone (README.md, CATALOG.json) is too common to mean this home: require the home's own prefix.
    prefix = r"(?:[^\s`'\"(<\[]*/)?" if "/" in rel else r"(?:[^\s`'\"(<\[]*/)?research/"
    return re.compile(r"(?<![A-Za-z0-9._-])(" + prefix + re.escape(rel) + r")(?=$|[/\s)\]`'\"#?:,;<>|])", re.M)


def _rewrite_plain(text: str, home: Path, src: Path, dst: Path) -> str:
    """Prose mentions such as `topics/t/x/...` or `/home/.../research/topics/t/x`, outside link syntax."""
    old, new = src.relative_to(home).as_posix(), dst.relative_to(home).as_posix()
    return _path_pattern(home, src).sub(lambda m: m.group(1)[: -len(old)] + new, text)


def _text_files(roots: list[Path], skip: set[str], suffixes: tuple[str, ...], copies: list[list[str]] = ()):
    """Text files under roots, never inside a repository copy (a run's snapshot of a repository is not navigation)."""
    for root in roots:
        if root.is_file():
            if root.suffix.lower() in suffixes:
                yield root
            continue
        for parent, dirs, files in os.walk(root, followlinks=False):
            names = set(dirs) | set(files)
            if Path(parent) != root and any(set(marker) <= names for marker in copies):
                dirs[:] = []
                continue
            dirs[:] = [d for d in dirs if d not in skip and not os.path.islink(os.path.join(parent, d))]
            for name in files:
                if name.lower().endswith(suffixes):
                    yield Path(parent) / name


def plan_move(home: Path, src: Path, dst: Path, layout: dict, *, extra_roots: list[Path] = ()) -> dict:
    """What a move would rewrite, and the references it could not rewrite. Writes nothing."""
    home = home.resolve()
    src, dst = Path(os.path.abspath(src)), Path(os.path.abspath(dst))
    for path, what in ((src, "source"), (dst, "destination")):
        if home not in path.parents:
            raise HygieneError(f"the {what} {path} is not inside the research home {home}")
    if not os.path.lexists(src):
        raise HygieneError(f"{src} does not exist")
    if os.path.lexists(dst):
        raise HygieneError(f"{dst} already exists")
    if src in dst.parents:
        raise HygieneError("cannot move a folder into itself")
    skip = set(layout["skip_dirs"]) | set(layout["caches"])
    rel = src.relative_to(home).as_posix()
    needle_abs, needle_rel, needle_name = str(src), rel, src.name
    rewrites, blockers = [], []
    roots = [home, *extra_roots]
    records = set(layout["record_dirs"])
    for path in _text_files(roots, skip, TEXT_LINKED, layout["repository_copies"]):
        text = _read_text(path, needle_name)
        if text is None or needle_name not in text and not (src.is_dir() and src in path.parents):
            continue
        inside = src in path.parents
        if not inside and records.intersection(path.relative_to(home).parts if home in path.parents else ()):
            continue  # receipts, snapshots and superseded pages keep the paths they recorded
        new_path = _relocated(path, src, dst) if inside else path
        updated = _rewritten(text, path, new_path, home, src, dst)
        if updated != text:
            rewrites.append({"file": str(path), "after_move": str(new_path)})
    entry_points = home / "navigation" / "run-entry-points.json"
    text = _read_text(entry_points)
    if text and _entry_points_moved(home, src, dst, text) is not None:
        rewrites.append({"file": str(entry_points), "after_move": str(entry_points), "structured": "run-entry-points"})
    # Data and code files are never rewritten: a path inside them may be pinned by a digest or read by a
    # program. Search the owners on both sides (the whole home would be gigabytes) and report each one.
    scopes = {_owner_scope(home, src), _owner_scope(home, dst)}
    for path in _text_files(sorted(scopes) + list(extra_roots), skip - {".deliverables"}, TEXT_OTHER, layout["repository_copies"]):
        text = _read_text(path)
        if text and (needle_abs in text or needle_rel in text) and path != entry_points:
            blockers.append(str(path))
    blockers += _registered_inside(home, src, layout)
    return {"src": str(src), "dst": str(dst), "rewrites": rewrites, "unrewritable": sorted(set(blockers))}


def _registered_inside(home: Path, src: Path, layout: dict) -> list[str]:
    """Deliverable manifests that pin a file inside src, or whose owner home is inside it.

    Manifests hold owner-relative paths and digests, so a string search cannot see them; the records
    tool reads them. A registered file stays where its manifest names it (tools/deliverable-records)."""
    scope = _owner_scope(home, src)
    owners = _walk_owners(scope, layout) if scope != src else []
    if src.is_dir():
        owners += [Path(parent) for parent, dirs, _ in os.walk(src, followlinks=False) if ".deliverables" in dirs]
    if not owners:
        return []
    records = _module("records", RECORDS)
    pinned = []
    for entry in records.scan(sorted(set(owners)), recursive=False)["entries"]:
        owner = Path(entry["owner"])
        if owner == src or src in owner.parents or any(p == src or src in p.parents for p in _files_of(entry)):
            pinned.append(entry["manifest_path"])
    return pinned


def _owner_scope(home: Path, path: Path) -> Path:
    """The topic folder that owns a path, else the path itself (a research-home root entry)."""
    parts = path.relative_to(home).parts
    if len(parts) >= 2 and parts[0] == "topics":
        return home / "topics" / parts[1]
    return path


def _log(log: Path | None, row: dict) -> None:
    if log is None:
        return
    log.parent.mkdir(parents=True, exist_ok=True)
    with log.open("a", encoding="utf-8") as handle:
        handle.write(json.dumps(row, sort_keys=True) + "\n")


def _atomic_write(path: Path, text: str) -> None:
    temp = path.with_name(f".{path.name}.hygiene-tmp")
    temp.write_text(text, encoding="utf-8")
    os.replace(temp, path)


def move(home: Path, src: Path, dst: Path, layout: dict, *, log: Path | None = None, reason: str = "move",
         extra_roots: list[Path] = ()) -> dict:
    """Move src to dst inside the home and rewrite the links that pointed into it (or out of it)."""
    home = home.resolve()
    plan = plan_move(home, src, dst, layout, extra_roots=extra_roots)
    src, dst = Path(plan["src"]), Path(plan["dst"])
    dst.parent.mkdir(parents=True, exist_ok=True)
    texts = {row["file"]: Path(row["file"]).read_text(encoding="utf-8") for row in plan["rewrites"]}
    os.rename(src, dst)
    at = _stamp(_now())
    _log(log, {"at": at, "action": reason, "path": str(src), "to": str(dst), "unrewritable": plan["unrewritable"]})
    for row in plan["rewrites"]:
        old, new = Path(row["file"]), Path(row["after_move"])
        if row.get("structured") == "run-entry-points":
            updated = _entry_points_moved(home, src, dst, texts[row["file"]])
        else:
            updated = _rewritten(texts[row["file"]], old, new, home, src, dst)
        _atomic_write(new, updated)
        _log(log, {"at": at, "action": "rewrite-links", "path": str(new), "for": str(dst),
                   "sha256_before": hashlib.sha256(texts[row["file"]].encode()).hexdigest()})
    return plan


# ---------------------------------------------------------------- apply

def _archive_rebuildable(home: Path, cache: Path, archive: Path, log: Path | None, action: str) -> dict:
    """Move a cache or an empty folder to <archive>/rebuildable/<topic>/<path> (research-home entries under
    research-home/); nothing is deleted, and Storage Manager may reclaim rebuildable items after 30 days."""
    topics = home / "topics"
    rel = cache.relative_to(topics) if topics in cache.parents else Path("research-home") / cache.relative_to(home)
    target = archive / "rebuildable" / rel
    if os.path.lexists(target):
        target = target.with_name(f"{target.name}.{_now().strftime('%Y%m%dT%H%M%SZ')}")
    target.parent.mkdir(parents=True, exist_ok=True)
    size = sum(f.stat().st_size for f in cache.rglob("*") if f.is_file() and not f.is_symlink())
    shutil.move(str(cache), str(target))
    row = {"path": cache.relative_to(home).as_posix(), "kind": "rebuildable", "topic": rel.parts[0], "to": str(target),
           "bytes": size, "at": _stamp(_now())}
    with (archive / "rebuildable" / "index.jsonl").open("a", encoding="utf-8") as handle:
        handle.write(json.dumps(row) + "\n")
    _log(log, {"at": row["at"], "action": action, "path": str(cache), "to": str(target), "bytes": size})
    return row


def _regenerate(home: Path, generator: str, commissions: dict | None, log: Path | None) -> None:
    if generator == "mission-table":
        mc, table = _mission_table(home)
        mc.write_readme(home, table)
        path = home / "README.md"
    else:
        nav = _module("navigation", NAVIGATION)
        dest = home / "navigation"
        dest.mkdir(exist_ok=True)
        if generator == "runs":
            path = dest / "RUNS.md"
            nav.write_if_changed(path, nav.render_runs(home, dest))
        elif generator == "commissions" and commissions is not None:
            path = dest / "COMMISSIONS.md"
            nav.write_if_changed(path, nav.render_commissions(home, dest, commissions))
        else:
            return
    _log(log, {"at": _stamp(_now()), "action": "regenerate-index", "path": str(path), "generator": generator})


def apply(home: Path, layout: dict, *, archive: Path, log: Path | None, commissions: dict | None = None,
          extra_roots: list[Path] = ()) -> dict:
    home = home.resolve()
    before = check(home, layout, commissions=commissions)
    done, refused = [], []
    quiet = before.at.timestamp() - layout["quiet_hours"] * 3600
    skip = set(layout["skip_dirs"])
    for finding in before.findings:
        path = home / finding["path"]
        try:
            if finding["kind"] == "bytecode-cache":
                done.append({"kind": finding["kind"], "path": finding["path"], "to": _archive_rebuildable(home, path, archive, log, "archive-cache")["to"]})
            elif finding["kind"] == "dated-one-off":
                if _newest_mtime(path, skip) > quiet:
                    refused.append({**finding, "why": f"changed in the last {layout['quiet_hours']} h; a run may still be writing it"})
                    continue
                dst = home / finding["to"]
                plan = plan_move(home, path, dst, layout, extra_roots=extra_roots)
                if plan["unrewritable"]:
                    refused.append({**finding, "why": "referenced from files whose links cannot be rewritten safely: "
                                    + ", ".join(plan["unrewritable"][:5])})
                    continue
                move(home, path, dst, layout, log=log, reason="move-dated-one-off", extra_roots=extra_roots)
                done.append({"kind": finding["kind"], "path": finding["path"], "to": finding["to"], "rewritten": len(plan["rewrites"])})
            elif finding["kind"] == "empty-folder":
                if not _empty(path):
                    refused.append({**finding, "why": "a file appeared in it since the check"})
                    continue
                row = _archive_rebuildable(home, path, archive, log, "archive-empty-folder")
                done.append({"kind": finding["kind"], "path": finding["path"], "to": row["to"]})
        except (OSError, HygieneError) as exc:
            refused.append({**finding, "why": f"{type(exc).__name__}: {exc}"})
    # Indexes last, compared again after the moves above: a moved run makes the run index stale.
    for index in layout["generated_indexes"]:
        finding = {"kind": "stale-index", "path": index["path"]}
        try:
            current, wanted = _index_texts(home, index["generator"], commissions)
            if current != wanted:
                _regenerate(home, index["generator"], commissions, log)
                done.append(finding)
        except HygieneError:
            continue  # unchecked inputs are reported by the check itself
        except Exception as exc:  # noqa: BLE001
            refused.append({**finding, "why": f"{type(exc).__name__}: {exc}"})
    after = check(home, layout, commissions=commissions).as_dict()
    after["before"] = {"counts": before.as_dict()["counts"], "safe": before.as_dict()["safe"], "judgment": before.as_dict()["judgment"]}
    after["repaired"], after["refused"] = done, refused
    for finding in after["findings"]:
        for row in refused:
            if row["path"] == finding["path"] and row["kind"] == finding["kind"]:
                finding["refused"] = row["why"]
    return after


# ---------------------------------------------------------------- the standard page

def render_standard(layout: dict) -> dict[str, str]:
    """The page's generated blocks, short enough for the reading ceiling: each topic entry with what it
    answers, the home's entry names, and the finding kinds by repair. The home entries' descriptions and
    each finding's fix stay in the data; `check` prints the fix."""
    def name(entry):
        return f"`{entry['name']}/`" if entry["type"] == "dir" else f"`{entry['name']}`"

    safe = [f"`{kind}`" for kind, spec in layout["findings"].items() if spec["repair"] == "safe"]
    return {
        "topic": "\n".join(f"- {name(entry)}: {entry['answers']}" for entry in layout["topic"]["entries"]),
        "home": "Home entries: " + ", ".join(name(entry) for entry in layout["home"]["entries"]) + ".",
        "findings": f"Safe repairs: {', '.join(safe)}. The rest need an owner's judgment.",
    }


def standard_page(layout: dict, page: Path = STANDARD_PAGE) -> tuple[str, str]:
    text = page.read_text(encoding="utf-8")
    out = text
    for name, table in render_standard(layout).items():
        start, end = TABLE_START.format(name=name), TABLE_END.format(name=name)
        if start not in out or end not in out:
            raise HygieneError(f"{page} has no {start} … {end} block")
        head, rest = out.split(start, 1)
        _, tail = rest.split(end, 1)
        out = f"{head}{start}\n{table}\n{end}{tail}"
    return text, out


# ---------------------------------------------------------------- CLI

def _commissions(value: str | None) -> dict | None:
    if not value:
        return None
    raw = sys.stdin.read() if value == "-" else Path(value).read_text(encoding="utf-8")
    data = json.loads(raw)
    if not isinstance(data, dict) or not isinstance(data.get("commissions"), list):
        raise HygieneError("the commissions snapshot is not `research-desk commissions --json` output")
    return data


def _print(result: dict, as_json: bool) -> None:
    if as_json:
        print(json.dumps(result, indent=2))
        return
    if "rewrites" in result:
        verb = "would move" if result.get("dry_run") else "moved"
        print(f"{verb} {result['src']} -> {result['dst']}; links in {len(result['rewrites'])} file(s)")
        for row in result["rewrites"]:
            print(f"  links: {row['file']}")
        for path in result["unrewritable"]:
            print(f"  not rewritten (check by hand): {path}")
        return
    if "repaired" in result:
        print(f"repaired {len(result['repaired'])}; refused {len(result['refused'])}")
        for row in result["repaired"]:
            print(f"  repaired {row['kind']}: {row['path']}" + (f" -> {row['to']}" if row.get("to") else ""))
    print(f"{result['topics']} topics · {len(result['findings'])} finding(s): {result['safe']} safe, {result['judgment']} need judgment")
    fixes = {f["kind"]: f["fix"] for f in result["findings"]}
    for kind, count in result["counts"].items():
        print(f"  {kind}: {count}. Fix: {fixes[kind]}")
    for finding in result["findings"]:
        where = finding["topic"] or "(home)"
        print(f"- [{finding['repair']}] {where} · {finding['kind']} · {finding['path']}: {finding['detail']}"
              + (f" Refused: {finding['refused']}" if finding.get("refused") else ""))
    for row in result["unchecked"]:
        print(f"UNCHECKED {row['what']}: {row['error']}")


def main(argv: list[str] | None = None) -> int:
    default_home = Path(os.environ.get("VROOLI_RESEARCH_HOME") or Path.home() / ".vrooli" / "research")
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = ap.add_subparsers(dest="command", required=True)
    for name in ("check", "apply", "move"):
        p = sub.add_parser(name)
        p.add_argument("--home", type=Path, default=default_home)
        if name == "move":
            p.add_argument("--dry-run", action="store_true", help="print what would be rewritten; move nothing")
        p.add_argument("--json", action="store_true")
        if name in ("check", "apply"):
            p.add_argument("--commissions", help="research-desk commissions --json output, or - for stdin")
        if name == "check":
            p.add_argument("--topic")
        if name in ("apply", "move"):
            p.add_argument("--log", type=Path, help="append one JSON line per touched path")
            p.add_argument("--also-scan", type=Path, action="append", default=[],
                           help="another tree whose Markdown links into the home are kept working")
        if name == "apply":
            p.add_argument("--archive", type=Path, help="research archive (default: <runtime home>/archive/research)")
        if name == "move":
            p.add_argument("src", type=Path)
            p.add_argument("dst", type=Path)
    p = sub.add_parser("standard")
    p.add_argument("--write", action="store_true")
    args = ap.parse_args(argv)
    try:
        layout = load_layout()
        if args.command == "standard":
            current, wanted = standard_page(layout)
            if args.write and current != wanted:
                STANDARD_PAGE.write_text(wanted, encoding="utf-8")
                print(f"rendered {STANDARD_PAGE}")
                return 0
            print("standard page matches topic-layout.json" if current == wanted else f"{STANDARD_PAGE} drifts from topic-layout.json; run standard --write")
            return 0 if current == wanted else 1
        if args.command == "move":
            if args.dry_run:
                result = plan_move(args.home, args.src, args.dst, layout, extra_roots=args.also_scan)
                result["dry_run"] = True
            else:
                result = move(args.home, args.src, args.dst, layout, log=args.log, extra_roots=args.also_scan)
            _print(result, args.json)
            return 0
        commissions = _commissions(args.commissions)
        if args.command == "check":
            result = check(args.home, layout, topic=args.topic, commissions=commissions).as_dict()
        else:
            archive = args.archive or args.home.resolve().parent / "archive" / "research"
            result = apply(args.home, layout, archive=archive, log=args.log, commissions=commissions, extra_roots=args.also_scan)
        _print(result, args.json)
        return 1 if result["findings"] else 0
    except (HygieneError, OSError, ValueError) as exc:
        print(f"research_hygiene: {exc}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main())
