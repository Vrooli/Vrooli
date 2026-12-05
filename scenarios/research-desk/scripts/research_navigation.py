#!/usr/bin/env python3
"""Regenerate retained research navigation from the home and a Desk snapshot."""

import argparse
import json
import os
from collections import Counter, defaultdict
from pathlib import Path
from tempfile import NamedTemporaryFile
from urllib.parse import quote


def link(label: str, path: Path, relative_to: Path) -> str:
    escaped_label = label.replace("[", r"\[").replace("]", r"\]").replace("|", r"\|")
    target = quote(os.path.relpath(path, relative_to))
    return f"[{escaped_label}]({target})"


def real_dirs(path: Path) -> list[Path]:
    if not path.is_dir() or path.is_symlink():
        return []
    return sorted(entry for entry in path.iterdir() if not entry.is_symlink() and entry.is_dir())


def readable_file(path: Path, root: Path) -> bool:
    return path.is_file() and path.resolve().is_relative_to(root)


def alternate_entry_points(run: Path) -> list[Path]:
    names = ("RESULTS.md", "FINDINGS.md", "REPORT.md", "ARCHITECTURE.md", "AUDIT.md", "STATE.md", "BRIEF.md")
    sources = [run / name for name in names if readable_file(run / name, run)]
    if not sources:
        sources = [path for path in sorted(run.glob("*.md")) if "checkpoint" in path.stem.lower()]
    if not sources:
        sources = [directory / "CHECKPOINT.md" for directory in real_dirs(run)]
        evidence = run / "evidence"
        if evidence.is_dir() and not evidence.is_symlink():
            sources += [path for path in sorted(evidence.glob("*.md")) if "checkpoint" in path.stem.lower()]
    return [path for path in sources if readable_file(path, run)][:4]


def curated_entry_points(home: Path, dest: Path) -> dict[str, list[str]]:
    source = dest / "run-entry-points.json"
    if not source.is_file():
        return {}
    entries = {}
    for key, entry in json.loads(source.read_text(encoding="utf-8")).items():
        relative_run = Path(key)
        parts = relative_run.parts
        if len(parts) != 4 or parts[0] != "topics" or parts[2] != "runs" or relative_run.as_posix() != key:
            raise ValueError(f"invalid run entry {key!r} in {source}")
        run = home / relative_run
        if not run.is_dir() or run.resolve() != run:
            raise ValueError(f"run entry {key!r} must name a physical run folder")
        sources = []
        for target, label in entry["links"].items():
            path = (run / target).resolve()
            if Path(target).is_absolute() or not path.is_relative_to(home) or not path.is_file():
                raise ValueError(f"run entry {key!r} links to unavailable file {target!r}")
            sources.append(link(label, path, dest))
        if not sources:
            raise ValueError(f"run entry {key!r} must link to evidence")
        if entry.get("note"):
            sources.append(entry["note"])
        entries[key] = sources
    return entries


def render_runs(home: Path, dest: Path) -> str:
    topics = real_dirs(home / "topics")
    curated = curated_entry_points(home, dest)
    aliases = defaultdict(list)
    for entry in sorted((home / "topics").iterdir()):
        if entry.is_symlink() and entry.is_dir():
            target = entry.resolve()
            for topic in topics:
                if target.is_relative_to(topic):
                    aliases[topic].append(link(entry.name, target, dest))
                    break

    chapter = []
    totals = Counter()
    for topic in topics:
        sources = [link(name, topic / name, dest) for name in ("README.md", "MISSION.md", "CURRENT.md")
                   if readable_file(topic / name, topic)]
        if aliases[topic]:
            sources.append("Legacy paths " + ", ".join(aliases[topic]))
        chapter.extend([f"## {topic.name}", "", " · ".join(sources), ""])
        runs = real_dirs(topic / "runs")
        if not runs:
            chapter.extend(["No physical run folders recorded here.", ""])
            continue
        for run in runs:
            entries = [link(name, run / name, dest) for name in ("README.md", "CHECKPOINT.md")
                       if readable_file(run / name, run)]
            totals["runs"] += 1
            selected = curated.get(run.relative_to(home).as_posix(), [])
            if not entries:
                totals["missing"] += 1
                if not selected:
                    entries = [link(path.relative_to(run).as_posix(), path, dest) for path in alternate_entry_points(run)]
            entries += selected
            if entries:
                totals["linked"] += 1
            else:
                entries.append("Evidence entry point unrecorded")
            chapter.append(f"- {link(run.name, run, dest)} · {' · '.join(entries)}")
        chapter.append("")

    intro = ["# Research runs", "", "[Research home](../README.md) · [Selected evidence](README.md#priority-evidence) · [Commission navigation](COMMISSIONS.md)", "",
             f"{len(topics)} physical topics and {totals['runs']} physical run folders. {totals['linked']} runs have a direct evidence or entry point link. {totals['missing']} runs lack both a root README and a root checkpoint.", "",
             "The links lead to retained records, including partial results and historical evidence. Topic background and history are reachable from the topic pages and legacy paths.", ""]
    if curated:
        intro += ["Maintain nonstandard pointers in [run-entry-points.json](run-entry-points.json) and [regenerate the index](README.md#refresh). Paths in the map are relative to the named run.", ""]
    intro += [" · ".join(f"[{topic.name}](#{topic.name})" for topic in topics), ""]
    return "\n".join(intro + chapter)


def render_commissions(home: Path, dest: Path, snapshot: dict) -> str:
    states = Counter()
    packets = {}
    successors = defaultdict(list)
    commissions = snapshot["commissions"]
    for row in commissions:
        ident = row["id"]
        directory = home / "cohorts" / ident
        if directory != Path(row["folder"]).resolve() or directory.parent != home / "cohorts" or not directory.is_dir():
            raise ValueError(f"commission {ident!r} does not belong to the selected research home")
        states[row["state"].removeprefix("COMMISSION_STATE_").lower()] += 1
        packet = directory / "PACKET.json"
        if readable_file(packet, directory):
            try:
                record = json.loads(packet.read_text(encoding="utf-8"))
            except (UnicodeError, json.JSONDecodeError):
                continue  # The Desk owns record validation and reports read errors.
            if isinstance(record, dict) and record.get("commission_id") == ident and record.get("schema") == "research-desk.packet/v1":
                packets[ident] = record
                for previous in (record.get("spec") or {}).get("supersedes", []) or []:
                    successors[previous].append(ident)

    lines = ["# Commission navigation", "", "[Research home](../README.md) · [Packet selection and evidence](README.md)", "",
             "Use `research-desk commissions --json` for current observations. This snapshot covers "
             + ", ".join(f"{n} {state}" for state, n in sorted(states.items())) + ".", "",
             "Prepared rows are packet inventory. A successor’s declared supersession is a pointer to compare packets. Unknown rows retain Research Desk’s observed state and show the historical disposition when the Desk has validated one.", ""]
    by_id = {row["id"]: row for row in commissions}
    for state, heading in [("PREPARED", "Prepared packets"), ("UNKNOWN", "Unknown runtime state")]:
        lines += [f"## {heading}", ""]
        for row in (row for row in commissions if row["state"] == f"COMMISSION_STATE_{state}"):
            ident = row["id"]
            directory = home / "cohorts" / ident
            packet = packets.get(ident, {})
            charter = directory / "README.md"
            notes = []
            if state == "PREPARED":
                order = (packet.get("spec") or {}).get("order") or {}
                workstreams = ", ".join(f"{topic} ({', '.join(ids)})" for topic, ids in order.items() if ids)
                if workstreams:
                    notes.append(workstreams)
                if packet.get("built_at"):
                    notes.append(f"built {packet['built_at']}")
                if readable_file(directory / "STALE.md", directory):
                    notes.append(link("owner stale marker", directory / "STALE.md", dest))
                if ident in successors:
                    replacements = sorted(successors[ident], key=lambda item: packets[item].get("built_at", ""), reverse=True)
                    notes.append("named by " + ", ".join(link(item, Path(by_id[item]["folder"]) / "PACKET.json", dest) for item in replacements))
                if packet:
                    notes.append(link("packet", directory / "PACKET.json", dest))
            else:
                settlement = row.get("historical_settlement")
                if settlement:
                    notes.append(link(settlement["status"].replace("_", " "), directory / "SETTLEMENT.json", dest)
                                 + f" as of {settlement['as_of']}")
                else:
                    notes.append("Historical disposition unrecorded")
                notes.append(row["state_rule"])
            label = link(ident, charter if readable_file(charter, directory) else directory, dest)
            lines.append(f"- {label} · {' · '.join(notes) if notes else row['state_rule']}")
        lines.append("")
    return "\n".join(lines)


def write_if_changed(path: Path, content: str) -> None:
    if path.is_file() and path.read_text(encoding="utf-8") == content:
        return
    with NamedTemporaryFile(mode="w", encoding="utf-8", dir=path.parent, delete=False) as temporary:
        temporary.write(content)
    temp = Path(temporary.name)
    try:
        temp.replace(path)
    finally:
        temp.unlink(missing_ok=True)


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("home", type=Path)
    parser.add_argument("--commissions", type=argparse.FileType("r"), required=True,
                        help="output of research-desk commissions --json, or - for stdin")
    args = parser.parse_args()
    home = args.home.resolve(strict=True)
    dest = home / "navigation"
    runs = render_runs(home, dest)
    commissions = render_commissions(home, dest, json.load(args.commissions))
    dest.mkdir(exist_ok=True)
    write_if_changed(dest / "RUNS.md", runs)
    write_if_changed(dest / "COMMISSIONS.md", commissions)


if __name__ == "__main__":
    main()
