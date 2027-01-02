"""The `move`, `reading` and `collect` verbs: lines are validated, then appended."""

import datetime as dt
import importlib.util
import json
from pathlib import Path

from .cli import one_topic, topic_choice, topics_arg, Verb
from .moves import move_problems
from .quantities import receipt_time
from .rules import KINDS
from .schema import validate
from .status import blocking, compute
from .topic import Topic, UsageError, file_sha

COLLECTORS = Path(__file__).resolve().parents[1] / "model_collectors"
DEDUPE_KEY = ("metric", "ws", "version", "target", "check", "option", "input", "kept", "unit")


def append_line(path: Path, row: dict) -> None:
    with path.open("a", encoding="utf-8") as fh:
        fh.write(json.dumps(row, ensure_ascii=False, separators=(",", ":")) + "\n")


def cmd_move(home: Path, args) -> tuple[int, dict]:
    topic, status, _ = compute(home, args.topic, certify=False)
    if status is None:
        raise UsageError(f"{args.topic}: the model has problems: {'; '.join(blocking(topic))}")
    ws = next((w for w in status["workstreams"] if w["id"] == args.ws), None)
    if ws is None:
        raise UsageError(f"{args.topic}: no workstream {args.ws}")
    said = ws["next"]["move"]
    if said is None:
        raise UsageError(f"{args.ws} is {ws['finish']['state']}; the rule has no move to record against")
    row = {"at": receipt_time(dt.datetime.now(dt.timezone.utc)), "ws": args.ws, "said": said, "did": args.did, "by": args.by}
    for key in ("reason", "hours", "window"):
        if getattr(args, key) is not None:
            row[key] = getattr(args, key)
    errors = validate(row, topic.root["$defs"]["moveLine"], topic.root, "move") + move_problems(row)
    if errors:
        raise UsageError("refused: " + "; ".join(errors))
    append_line(topic.dir / "moves.jsonl", row)
    return 0, {"appended": row}


def cmd_reading(home: Path, args) -> tuple[int, dict]:
    topic = Topic(home, args.topic)
    source = Path(args.source).expanduser().absolute()
    try:
        digest = file_sha(source)
    except OSError as exc:
        raise UsageError(f"refused: cannot read --source {source}: {exc}") from exc
    if digest is None:
        raise UsageError(f"refused: --source {args.source} is not an existing file")
    ref = str(source.relative_to(home.absolute())) if source.is_relative_to(home.absolute()) else str(source)
    value = None if args.value == "unknown" else float(args.value)
    row = {"at": receipt_time(dt.datetime.now(dt.timezone.utc)), "ws": args.ws, "reading": args.reading, "metric": args.metric,
           "value": int(value) if value is not None and value.is_integer() else value, "unit": args.unit,
           "source": {"kind": "manual", "ref": ref, "sha256": digest}}
    for item in args.field:
        key, separator, text = item.partition("=")
        if not separator or key in row:
            raise UsageError(f"refused: --field requires a distinct additional KEY=VALUE, got {key!r}")
        try:
            row[key] = json.loads(text)
        except json.JSONDecodeError:
            row[key] = text
    errors = topic.reading_errors(row)
    if errors:
        raise UsageError("refused: " + "; ".join(errors))
    append_line(topic.dir / "readings.jsonl", row)
    return 0, {"appended": row}


def dedupe_key(r: dict) -> tuple:
    """A changed verdict (`kept`) or scale (`unit`) is a new line; the latest wins at status time."""
    return (r.get("source", {}).get("kind"), r.get("source", {}).get("ref")) + tuple(r.get(k) for k in DEDUPE_KEY)


def collected_keys(rows: list[dict]) -> set[tuple]:
    """A correction on an earlier version can withdraw and later restore a score's keep decision.
    Only the current import of that score is a duplicate. Other readings retain their usual keys."""
    seen, scores = set(), {}
    for row in rows:
        key = dedupe_key(row)
        if row["metric"] == "critic_score" and row["source"]["kind"] == "deliverable-records":
            scores[row["ws"], row["version"], row["judge"], row["source"]["ref"]] = key
        else:
            seen.add(key)
    return seen.union(scores.values())


def collectors() -> list[tuple[str, object]]:
    out = []
    for path in sorted(COLLECTORS.glob("*.py")) if COLLECTORS.is_dir() else []:
        if path.name.startswith("_") or path.name.startswith("test_"):
            continue
        spec = importlib.util.spec_from_file_location(f"model_collectors.{path.stem}", path)
        module = importlib.util.module_from_spec(spec)
        try:
            spec.loader.exec_module(module)
        except Exception as exc:  # a broken collector never stops the others
            out.append((path.stem, exc))
            continue
        out.append((path.stem, module))
    return out


def cmd_collect(home: Path, args) -> tuple[int, dict]:
    """`since` is only a hint; dedupe_key keeps a line from being appended twice."""
    mods = collectors()
    if not mods:
        return 0, {"collectors": [], "message": "no collectors"}
    results, code = [], 0
    for name in topics_arg(home, args):
        topic = Topic(home, name)
        seen = collected_keys(topic.readings)
        since = topic.readings[-1]["at"] if topic.readings else None
        for mod_name, module in mods:
            row = {"topic": name, "collector": mod_name, "appended": 0, "duplicates": 0, "rejected": [], "error": None}
            try:
                if isinstance(module, Exception):
                    raise module
                found = module.collect(topic.dir.parent, topic.model, since)
            except Exception as exc:  # reported per module; the others still run
                row["error"] = f"{type(exc).__name__}: {exc}"
                code = 1
                results.append(row)
                continue
            for reading in found:
                errors = topic.reading_errors(reading)
                if errors:
                    row["rejected"].append("; ".join(errors))
                    continue
                if dedupe_key(reading) in seen:
                    row["duplicates"] += 1
                    continue
                seen.add(dedupe_key(reading))
                append_line(topic.dir / "readings.jsonl", reading)
                row["appended"] += 1
            results.append(row)
    return code, {"collectors": [n for n, _ in mods], "results": results}


def show_collect(result: dict) -> None:
    print(result.get("message") or "\n".join(
        f"{r['topic']} · {r['collector']}: {r['appended']} appended, {r['duplicates']} duplicates, "
        f"{len(r['rejected'])} rejected" + (f", error: {r['error']}" if r["error"] else "") for r in result["results"]))


def move_arguments(parser) -> None:
    one_topic(parser)
    parser.add_argument("--ws", required=True)
    parser.add_argument("--did", required=True)
    parser.add_argument("--reason")
    parser.add_argument("--hours", type=float)
    parser.add_argument("--window")
    parser.add_argument("--by", default="owner")


def reading_arguments(parser) -> None:
    one_topic(parser)
    parser.add_argument("--ws", required=True)
    parser.add_argument("--reading", required=True, choices=KINDS)
    parser.add_argument("--metric", required=True)
    parser.add_argument("--value", required=True, help="a number, or 'unknown'")
    parser.add_argument("--unit", required=True)
    parser.add_argument("--source", required=True, help="an existing file that proves the value")
    parser.add_argument("--field", action="append", default=[], help="another readingLine field, KEY=VALUE (repeatable)")


VERBS = (Verb("move", move_arguments, cmd_move), Verb("reading", reading_arguments, cmd_reading),
         Verb("collect", topic_choice, cmd_collect, show_collect))
