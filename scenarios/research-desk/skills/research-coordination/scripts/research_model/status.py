"""STATUS.json: evaluate, certify with Lean and write to the topic or `--out DIR`; the check and status verbs."""

import collections
import datetime as dt
import hashlib
import json
import os
import tempfile
from fractions import Fraction
from pathlib import Path

from . import certificate, climb, moves, operator
from .cli import topic_choice, topics_arg, Verb
from .context import Context, spent
from .quantities import iso, num, qsum
from .recipes import capabilities, capability_gaps
from .rules import MOVE_LABEL, PUSH_LABEL
from .tiers import corpora_status, corpus_text, previous_tiers, tiers_status, UNACQUIRED_FROZEN
from .topic import SUPERVISION, Topic
from .workstream import evaluate_ws

STATUS_SCHEMA = "research-desk.topic-status/v1"

# Topic-level STATUS sections, one marked line per W2 module: key -> section(topic, ctx, rows) -> value
SECTIONS: dict = {
    "anchors": climb.anchors_section,  # Climb (L6)
    "operator": operator.topic_section,  # Operator (L6)
}


README_START = "<!-- model:status:start (generated) -->"
README_END = "<!-- model:status:end -->"


def pace_text(p: dict) -> str:
    if p["beyond_horizon"]:
        spent = p.get("hours_spent")
        if spent is not None and spent < 1:
            return f"not enough recorded time for a pace ({spent:g} h recorded) — no forecast" + (" (behind)" if p["behind"] else "")
        return f"does not finish within 100 years at the current pace ({p['basis']})" + (" (behind)" if p["behind"] else "")
    if p["projected"] is None:
        return "pace unknown"
    span = f"{p['range']['earliest']} to {p['range']['latest']}, {p['basis']}"
    return f"projected {p['projected']} ({span})" + (" (behind)" if p["behind"] else "")


def measure_text(w: dict) -> str:
    m = w["measure"]
    if m["value"] is None:
        return "measure unknown"
    if w["shape"] == "climb":
        lane = f"{w['progress']['lane']} " if w["progress"]["lane"] else ""
        return f"win rate {m['value']:.0%} vs {lane}tier {w['progress']['tier']}"
    if w["shape"] == "reach":
        return f"{w['progress']['passed']}/{w['progress']['total']} checks"
    return f"{m['value']} {m['unit']}".strip()


def move_label(w: dict) -> str | None:
    move = w["next"]["move"]
    return None if move is None else PUSH_LABEL[w["shape"]] if move == "push" else MOVE_LABEL[move]


def next_text(w: dict) -> str:
    move, label = w["next"]["move"], move_label(w)
    if move is None:
        return f"no move ({w['finish']['why']})"
    packet = (w.get("closure") or {}).get("packet") or {}
    if packet.get("complete") and packet.get("fresh") and packet.get("gates_pass") and not (w.get("closure") or {}).get("decision"):
        return "reconcile workstream landing state"
    if move == "measure":
        reasons = [g["what"] for g in w["gaps"] if g["owner"] == w["id"]][:3]
    elif move == "push":
        open_swings = [x for b in w["progress"].get("blocks", []) for x in b["swing"] if not x["measured"]]
        reasons = [max(open_swings, key=lambda x: x["size"])["input"]] if open_swings else []
    else:
        reasons = [w["next"]["why"].rstrip(".")] if w["next"]["rung"] in (2, 3, 4, 5) else []
    return f"{label} ({'; '.join(reasons)})" if reasons else label


def explain_lines(status: dict) -> list[str]:
    return [f"{w['id']} {w['shape']} · {measure_text(w)} · next: {next_text(w)} · needed {w['pace']['needed_by'] or 'unknown'}"
            f" · {pace_text(w['pace'])}" for w in status["workstreams"]]


def readme_block(status: dict) -> str:
    rows = ["| Workstream | State | Shape | Measure | Next move | Pace | Finish state |", "|---|---|---|---|---|---|---|"]
    for w in status["workstreams"]:
        next_move = "paused" if w["state"] == "paused" else (next_text(w) or "—")
        rows.append(f"| {w['id']} · {w['title'].replace('|', '/')} | {w['state']} | {w['shape']} | {measure_text(w)} | {next_move} | "
                    f"{pace_text(w['pace'])} | {w['finish']['state']} |")
    cert = (status.get("certificate") or {}).get("status", "not run")
    return "\n".join([f"Computed {status['computed_at']} by `model.py status`; Lean structural certificate: {cert}. Finish evidence is tracked below.", "", *rows])


def readme_with_block(text: str, status: dict) -> str | None:
    if README_START not in text or README_END not in text:
        return None
    head, rest = text.split(README_START, 1)
    _, tail = rest.split(README_END, 1)
    # Older writes could leave adjacent closing sentinels in the tail. They
    # are part of the generated block, not separate content; remove them so a
    # status refresh converges to one balanced pair instead of preserving the
    # duplicate on every subsequent write.
    while True:
        after_newlines = tail.lstrip("\r\n")
        if not after_newlines.startswith(README_END):
            break
        tail = after_newlines[len(README_END):]
    return f"{head}{README_START}\n{readme_block(status)}\n{README_END}{tail}"


def evaluate(topic: Topic, now: dt.datetime | None = None) -> tuple[dict, dict]:
    now = now or dt.datetime.now(dt.timezone.utc)
    ctx = Context(topic, now)
    rows, summaries = [], []
    for ws in topic.model["workstreams"]:
        status, summary = evaluate_ws(ctx, ws)
        rows.append(status)
        summaries.append(summary)
    cards = list(ctx.recipes.values())
    manual = sum(1 for r in topic.readings if r["source"]["kind"] == "manual")
    shares = [r for r in topic.readings if r["metric"] == "record_share" and r["value"] is not None]
    gaps = [g for w in rows for g in w["gaps"]] + capability_gaps(ctx)
    gaps += [{"ws": None, "what": f"topic {t['currency']} spend is unknown, so its cap of {t['cap']} cannot be checked",
              "owner": topic.name} for t in ctx.totals if t["exact"] is None]
    if topic.budget and ctx.budget_stale:
        gaps.append({"ws": None, "what": f"budget card from {topic.budget['as_of']} is stale; its needed-by dates and limits read unknown",
                     "owner": "portfolio steward"})
    corpora = corpora_status(topic.model, topic.dir.parent, now)
    gaps += [{"ws": None, "what": corpus_text(c), "owner": topic.name} for c in corpora if c["state"] != "current"]
    status = {
        "schema": STATUS_SCHEMA, "topic": topic.name, "computed_at": iso(now),
        "model_sha256": hashlib.sha256(topic.model_bytes).hexdigest(), "tiers": tiers_status(topic.model, topic.dir.parent),
        "corpora": corpora,
        "inputs": {"readings": len(topic.readings), "readings_rejected": topic.rejected_readings,
                   "moves": len(topic.moves), "moves_rejected": topic.rejected_moves, "budget": topic.budget is not None},
        "retired": topic.model.get("retired"), "blocked_by": topic.model.get("blocked_by", []),
        "limits": {"total": [{k: v for k, v in t.items() if k != "exact"} for t in ctx.totals]},
        "workstreams": rows, "capabilities": capabilities(ctx),
        "recipes": [{k: v for k, v in c.items() if k != "lean"} for c in cards],
        "budget": None if topic.budget is None else {**topic.budget, "stale": ctx.budget_stale},
        "research": {"manual_share": num(Fraction(manual, len(topic.readings))) if topic.readings else None,
                     "record_share": shares[-1]["value"] if shares else None, "supervision": supervision(topic)},
        "gaps": gaps, "problems": topic.problems, "certificate": None,
    }
    status.update({key: section(topic, ctx, rows) for key, section in SECTIONS.items()})
    summary = {"previous_tiers": previous_tiers(topic.previous),
               "tiers": [{"lane": t["lane"] or "", "tier": t["tier"], "items": t["items"], "unacquired": t["unacquired"]}
                         for t in status["tiers"] if t["frozen"]],
               "workstreams": summaries, "recipes": [x for c in cards for x in c["lean"]], "today": now.date().toordinal(),
               "window": 0, "owners": 0, "plan": [], "moves": moves.summary(topic.moves),
               **climb.topic_summary(topic)}  # Climb (L6)
    return status, summary


def supervision(topic: Topic) -> dict:
    mine = [r for r in topic.readings if r["ws"] == SUPERVISION]
    hours = spent(mine)
    shares = [r for r in mine if r["metric"] == "record_share" and r["value"] is not None]
    return {"hours": num(qsum(hours)) if hours else None,
            "record_share": shares[-1]["value"] if shares else None}


def blocking(topic: Topic) -> list[str]:
    """Bad lines and a bad budget card are reported, not blocking; Lean refuses an unacquired frozen item."""
    return [p for p in topic.problems
            if not p.startswith(("readings.jsonl", "moves.jsonl", "operator.jsonl", "BUDGET.json", "STATUS.json",
                                 UNACQUIRED_FROZEN, climb.ANCHOR_UNACQUIRED))]


def compute(home: Path, name: str, *, certify: bool) -> tuple[Topic, dict | None, dict | None]:
    topic = Topic(home, name)
    if blocking(topic):
        return topic, None, None
    status, summary = evaluate(topic)
    if certify:
        status["certificate"] = certificate.certify(topic.previous, status["computed_at"], summary)
    return topic, status, summary


def write_atomic(path: Path, text: str) -> None:
    with tempfile.NamedTemporaryFile("w", encoding="utf-8", dir=path.parent, prefix=f".{path.name}.", delete=False) as fh:
        fh.write(text)
        temp = Path(fh.name)
    os.replace(temp, path)


def write_readme(topic: Topic, status: dict, out: Path | None = None) -> bool:
    path = topic.dir.parent / "README.md"
    if not path.is_file():
        return False
    text = path.read_text(encoding="utf-8")
    new = readme_with_block(text, status)
    if new is None:
        return False
    if out is not None or new != text:
        write_atomic(out or path, new)
    return True


def cmd_check(home: Path, args) -> tuple[int, dict]:
    out = []
    for name in topics_arg(home, args):
        topic = Topic(home, name)
        out.append({"topic": name, "ok": not topic.problems, "problems": topic.problems, "warnings": topic.warnings,
                    "readings": len(topic.readings), "moves": len(topic.moves)})
    return (0 if all(t["ok"] for t in out) else 1), {"topics": out}


def cmd_status(home: Path, args) -> tuple[int, dict]:
    out, code, trial = [], 0, getattr(args, "out", None)
    for name in topics_arg(home, args):
        topic, status, _ = compute(home, name, certify=True)
        if status is None:
            out.append({"topic": name, "written": False, "problems": blocking(topic)})
            code = 1
            continue
        folder = Path(trial) / name if trial else topic.dir
        folder.mkdir(parents=True, exist_ok=True)
        write_atomic(folder / "STATUS.json", json.dumps(status, indent=2, ensure_ascii=False) + "\n")
        readme = write_readme(topic, status, folder / "README.md" if trial else None)
        cert = status["certificate"]["status"]
        code = code or (1 if cert == "refused" or topic.problems else 0)
        counts = collections.Counter(w["next"]["move"] or w["finish"]["state"] for w in status["workstreams"])
        out.append({"topic": name, "written": True, "readme": readme, "certificate": cert,
                    "failing": status["certificate"].get("failing", []), "problems": topic.problems,
                    **({"status_path": str(folder / "STATUS.json")} if trial else {}),
                    "summary": f"{name}: {len(status['workstreams'])} workstreams · "
                               + ", ".join(f"{k} {v}" for k, v in sorted(counts.items()))
                               + f" · {len(status['gaps'])} gaps · Lean structural certificate {cert}"})
    return code, {"topics": out}


def show_check(result: dict) -> None:
    for t in result["topics"]:
        print(f"{t['topic']}: {'ok' if t['ok'] else 'PROBLEMS'} · {t['readings']} readings · {t['moves']} moves")
        for p in t["problems"]:
            print(f"  - {p}")
        for w in t["warnings"]:
            print(f"  warning: {w}")


def show_status(result: dict) -> None:
    for t in result["topics"]:
        print(t.get("summary") or f"{t['topic']}: not written: {'; '.join(t['problems'])}")
        for f in t.get("failing", []):
            print(f"  refused: {f}")


def status_arguments(parser) -> None:
    topic_choice(parser)
    parser.add_argument("--out", type=Path, help="write STATUS.json and README.md to DIR/<topic>/, never into the topic")


VERBS = (Verb("check", topic_choice, cmd_check, show_check), Verb("status", status_arguments, cmd_status, show_status))
