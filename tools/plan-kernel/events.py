"""One event shape over the plan's history logs. History files are never rewritten: readers only project them.

    for item in events.read("milestone_dates", path):   # an Event, or a Finding for a row that does not fit
        ...
    problems = events.validate("worklog", row)

Each log kind names the fields its rows must have, when a row happened, what it is about (a `Ref`, or None when the
row names nothing the grammar knows, such as a packet's own line name), its kind and its source. The value is the rest
of the row, untouched. A row that is not JSON or does not fit is a `Finding`, never silently dropped.

Log kinds and their usual homes: `milestone_dates` and `goal_dates` (steward `state/`), `forecasts`
(`FORECASTS.jsonl`), `outcomes` (`OUTCOMES.jsonl`), `worklog` (`WORKLOG.jsonl`), and a research topic's `readings`
and `moves` (`topics/<topic>/model/*.jsonl`, whose topic is the folder two levels up).
"""
from __future__ import annotations

from dataclasses import dataclass
import datetime as dt
import importlib.util
import json
from pathlib import Path
import sys


def _kernel():
    """The sibling plan_kernel module, also when this file was loaded by path."""
    if "plan_kernel" not in sys.modules:
        spec = importlib.util.spec_from_file_location("plan_kernel", Path(__file__).with_name("plan_kernel.py"))
        module = sys.modules["plan_kernel"] = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
    return sys.modules["plan_kernel"]


Ref, RefError = _kernel().Ref, _kernel().RefError


@dataclass(frozen=True)
class Event:
    """One history row: when, what it is about, its kind, the rest of the row (`value`), its source, and the line of
    its file it was read from (None when it was not read from a file)."""
    at: str
    subject: Ref | None
    kind: str
    value: dict
    source: str | None
    line: int | None = None


@dataclass(frozen=True)
class Finding:
    """A history row that does not fit its log: where it is and why."""
    log: str
    path: str
    line: int
    problems: tuple


def _ref(text):
    try:
        return Ref.parse(text)
    except RefError:
        return None


def _line(row, _topic):
    return _ref(f"line:{row.get('line') or row.get('objective')}")


def _step(row, _topic):
    return _ref(f"step:{row['line']}:{row['milestone']}") if row.get("milestone") else _ref(f"line:{row['line']}")


def _work(row, topic):
    return _ref(f"work:{topic}:{row['ws']}") or _ref(f"topic:{topic}")


def _objective(row, _topic):
    objectives = row.get("objectives") or []
    return _ref(f"line:{objectives[0]}") if len(objectives) == 1 else None


# log kind -> (required fields, the field holding when, subject, kind, source)
LOGS = {
    "milestone_dates": (("at", "line"), "at", _step, lambda r: r.get("kind") or "wanted-date",
                        lambda r: r.get("source")),
    "goal_dates": (("at", "goal", "kind"), "at", lambda r, _t: _ref(f"goal:{r['goal']}"), lambda r: r["kind"],
                   lambda r: r.get("source")),
    "forecasts": (("objective", "made_at", "claim"), "made_at", _line, lambda r: "forecast",
                  lambda r: "FORECASTS.jsonl" + (f"#{r['id']}" if r.get("id") else "")),  # early rows carry no id
    "outcomes": (("at", "kind"), "at", _line, lambda r: r["kind"],
                 lambda r: r.get("packet") or r.get("evidence") or r.get("commission")),
    "worklog": (("id", "at", "kind", "text"), "at", _objective, lambda r: r["kind"], lambda r: r.get("source")),
    "readings": (("at", "ws", "reading", "metric", "source"), "at", _work, lambda r: f"reading:{r['reading']}",
                 lambda r: json.dumps(r["source"], sort_keys=True) if isinstance(r["source"], dict) else r["source"]),
    "moves": (("at", "ws", "said", "did"), "at", _work, lambda r: "move", lambda r: r.get("by")),
}


def _when(text) -> bool:
    try:
        (dt.datetime if "T" in text else dt.date).fromisoformat(text.replace("Z", "+00:00"))
        return True
    except (AttributeError, TypeError, ValueError):
        return False


def _log(log_kind: str):
    if log_kind not in LOGS:
        raise ValueError(f"unknown log kind {log_kind!r} (one of {', '.join(LOGS)})")
    return LOGS[log_kind]


def validate(log_kind: str, row) -> list[str]:
    """Why `row` does not fit `log_kind`; empty when it fits."""
    required, when = _log(log_kind)[:2]
    if not isinstance(row, dict):
        return ["a row is a JSON object"]
    problems = [f"missing {field}" for field in required if row.get(field) in (None, "")]
    if row.get(when) not in (None, "") and not _when(row[when]):
        problems.append(f"{when} {row[when]!r} is not an ISO date or time")
    return problems


def read(log_kind: str, path):
    """Each row of a history file as an `Event`, or a `Finding` when it does not fit. Never writes."""
    path = Path(path)
    _, when, subject, kind, source = _log(log_kind)
    topic = path.parent.parent.name
    with path.open(encoding="utf-8") as handle:
        for number, text in enumerate(handle, 1):
            if not text.strip():
                continue
            try:
                row = json.loads(text)
            except json.JSONDecodeError as exc:
                yield Finding(log_kind, str(path), number, (f"not JSON ({exc.msg})",))
                continue
            problems = validate(log_kind, row)
            if problems:
                yield Finding(log_kind, str(path), number, tuple(problems))
                continue
            yield Event(row[when], subject(row, topic), kind(row), {k: v for k, v in row.items() if k != when},
                        source(row), number)
