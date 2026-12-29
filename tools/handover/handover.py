"""Handover: moving a matured research capability into the scenario that owns it, and the figure that proves it.

A research topic grows a capability (a skill, some knowledge, a feedback loop). When it matures, the owning
scenario should own it: the artifact moves out of the topic into `scenarios/` (or another project home), the
topic records the handover, and the source is removed so the topic **shrinks**. This tool is the rule and the
figure:

- `record`  — append one handover to `<topic>/HANDOVERS.jsonl` (what moved, where, how big, its digest).
- `measure` — the topic's landing figure: bytes that landed, bytes still here, the ratio, and any handover
  whose source is still present (a topic that did not actually shrink).
- `check`   — the rule: a destination must be outside the topic and inside a project home, and a recorded
  source must be gone.

Plus `reading`, which turns the figure into one `$defs/readingLine` row (`ws: _supervision`, metric
`handover_ratio`) so a climb can read how much of a topic has landed without a terminal step.

    python3 tools/handover/handover.py record  --topic <topic-dir> --record handover.json
    python3 tools/handover/handover.py measure --topic <topic-dir> [--json]
    python3 tools/handover/handover.py check   --topic <topic-dir>
"""
from __future__ import annotations

import argparse
import datetime as dt
import json
import re
import sys
from pathlib import Path

LEDGER = "HANDOVERS.jsonl"
KINDS = ("skill", "knowledge", "feedback", "capability", "template", "tool")
# A capability lands in one of the project's owned homes, never back inside the topic.
DESTINATION_ROOTS = ("scenarios/", "packages/", "templates/", "docs/")
DIGEST = re.compile(r"[a-f0-9]{64}\Z")
SKIP = {".git", ".deliverables", "__pycache__", "node_modules"}


class HandoverError(ValueError):
    pass


def _text(value, name):
    if not isinstance(value, str) or not value.strip() or value != value.strip():
        raise HandoverError(f"{name} must be nonempty text without surrounding whitespace")
    return value


def _date(value):
    try:
        moment = dt.datetime.fromisoformat(_text(value, "at").replace("Z", "+00:00"))
    except ValueError:
        raise HandoverError("at must be an ISO 8601 timestamp")
    return moment.astimezone(dt.timezone.utc).isoformat().replace("+00:00", "Z")


def _relative(value, name):
    path = _text(value, name).replace("\\", "/").strip("/")
    parts = path.split("/")
    if not path or path.startswith("/") or ".." in parts or any(not part for part in parts):
        raise HandoverError(f"{name} must be a normalized relative path")
    return path


def _entry(record):
    """Validate and shape one handover record."""
    required = ("at", "kind", "source", "destination", "by", "note", "bytes")
    if not isinstance(record, dict) or set(record) - set(required) - {"sha256"} or set(required) - set(record):
        raise HandoverError(f"a handover needs exactly {', '.join(required)} (and optional sha256)")
    out = {"at": _date(record["at"]), "by": _text(record["by"], "by"), "note": _text(record["note"], "note")}
    if record["kind"] not in KINDS:
        raise HandoverError(f"kind must be one of {', '.join(KINDS)}")
    out["kind"] = record["kind"]
    out["source"] = _relative(record["source"], "source")
    destination = _relative(record["destination"], "destination")
    if not destination.startswith(DESTINATION_ROOTS):
        raise HandoverError(f"destination must land in one of {', '.join(DESTINATION_ROOTS)}")
    out["destination"] = destination
    if type(record["bytes"]) is not int or record["bytes"] < 0:
        raise HandoverError("bytes must be a whole number, 0 or more")
    out["bytes"] = record["bytes"]
    if "sha256" in record:
        if not DIGEST.fullmatch(_text(record["sha256"], "sha256")):
            raise HandoverError("sha256 must be a lowercase SHA-256 digest")
        out["sha256"] = record["sha256"]
    return out


def read(topic: Path) -> list[dict]:
    """Every valid handover recorded for a topic, in time order."""
    ledger = Path(topic) / LEDGER
    if not ledger.is_file():
        return []
    out = []
    for line in ledger.read_text(encoding="utf-8").splitlines():
        if not line.strip():
            continue
        try:
            out.append(_entry(json.loads(line)))
        except (HandoverError, json.JSONDecodeError):
            continue
    return sorted(out, key=lambda record: record["at"])


def record(topic: Path, entry: dict) -> dict:
    """Append one handover. Idempotent: re-recording the same move adds nothing."""
    topic = Path(topic)
    if not topic.is_dir():
        raise HandoverError(f"no such topic: {topic}")
    shaped = _entry(entry)
    existing = read(topic)
    if shaped in existing:
        return shaped
    ledger = topic / LEDGER
    with ledger.open("a", encoding="utf-8") as handle:
        handle.write(json.dumps(shaped, sort_keys=True) + "\n")
    return shaped


def _topic_bytes(topic: Path) -> int:
    total = 0
    for path in topic.rglob("*"):
        if not path.is_file() or path.name == LEDGER or SKIP & set(path.relative_to(topic).parts):
            continue
        try:
            total += path.stat().st_size
        except OSError:
            continue
    return total


def measure(topic: Path) -> dict:
    """The landing figure: what landed, what is still here, the ratio, and every source that did not leave."""
    topic = Path(topic)
    entries = read(topic)
    landed = [entry for entry in entries if not (topic / entry["source"]).exists()]
    not_removed = [entry for entry in entries if (topic / entry["source"]).exists()]
    landed_bytes = sum(entry["bytes"] for entry in landed)
    remaining = _topic_bytes(topic)
    total = landed_bytes + remaining
    kinds = {}
    for entry in entries:
        kinds[entry["kind"]] = kinds.get(entry["kind"], 0) + 1
    return {
        "topic": str(topic),
        "handovers": len(entries),
        "kinds": kinds,
        "landed": len(landed),
        "not_removed": [entry["source"] for entry in not_removed],
        "landed_bytes": landed_bytes,
        "remaining_bytes": remaining,
        "landing_ratio": (round(landed_bytes / total, 4) if total else 0.0),
    }


def check(topic: Path) -> list[str]:
    """The rule: a recorded handover whose source is still in the topic is a defect (the topic did not shrink)."""
    issues = []
    for entry in read(topic):
        if (Path(topic) / entry["source"]).exists():
            issues.append(f"{entry['source']} was recorded as handed over to {entry['destination']} but is still here")
    return issues


def reading(topic: Path, at: str | None = None) -> dict | None:
    """The landing figure as one readings.jsonl row (`ws: _supervision`), or None when nothing has been handed over.

    The stamp defaults to the last handover's time, so re-collecting with nothing new dedupes instead of piling
    up identical rows; the figure changes only when the topic hands something over or its remaining bytes change.
    """
    topic = Path(topic)
    entries = read(topic)
    if not entries:
        return None
    figure = measure(topic)
    return {
        "at": at or entries[-1]["at"],
        "ws": "_supervision", "reading": "good", "metric": "handover_ratio",
        "value": figure["landing_ratio"], "unit": "ratio",
        "source": {"kind": "research-desk", "ref": str(topic / LEDGER)},
    }


def _text_report(figure: dict) -> str:
    lines = [f"{figure['topic']}",
             f"  handovers: {figure['handovers']} ({', '.join(f'{k} {v}' for k, v in sorted(figure['kinds'].items())) or 'none'})",
             f"  landed: {figure['landed']} · landed {figure['landed_bytes']} B · here {figure['remaining_bytes']} B"
             f" · landing ratio {figure['landing_ratio']}"]
    for source in figure["not_removed"]:
        lines.append(f"  NOT REMOVED: {source} (the topic did not shrink)")
    return "\n".join(lines)


def _cli(argv=None) -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    commands = parser.add_subparsers(dest="command", required=True)
    for action in ("record", "measure", "check"):
        sub = commands.add_parser(action)
        sub.add_argument("--topic", required=True)
        if action == "record":
            sub.add_argument("--record", required=True, help="JSON file or - for stdin")
        if action == "measure":
            sub.add_argument("--json", action="store_true")
    args = parser.parse_args(argv)
    try:
        if args.command == "record":
            source = sys.stdin if args.record == "-" else open(args.record, encoding="utf-8")
            try:
                entry = json.load(source)
            finally:
                if source is not sys.stdin:
                    source.close()
            print(json.dumps(record(Path(args.topic), entry), sort_keys=True, indent=2))
        elif args.command == "measure":
            figure = measure(Path(args.topic))
            print(json.dumps(figure, indent=2, sort_keys=True) if args.json else _text_report(figure))
        else:
            issues = check(Path(args.topic))
            print("\n".join(issues) if issues else "ok: every recorded handover left the topic")
            return 1 if issues else 0
    except (HandoverError, OSError, ValueError) as error:
        print(error, file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    raise SystemExit(_cli())
