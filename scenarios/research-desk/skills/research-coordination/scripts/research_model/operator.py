"""The operator's words (MODEL.md, Operator events): `model operator <kind>` appends them verbatim to
model/operator.jsonl. rate, veto and anchor join climb judging (climb.py); this module reads the rest: the stance a
redirect sets, standing priorities for the window plan, and decide events for closure. Nothing waits on any of them."""

import datetime as dt
import hashlib
import json
from fractions import Fraction
from pathlib import Path

from .climb import anchors
from .cli import one_topic, Verb
from .quantities import receipt_time, parse_time
from .rules import ANCHOR_SIDES, DECIDE_CHOICES, OPERATOR_EVENTS
from .topic import Topic, UsageError

EFFECT = {
    "rate": "recorded {scale} feedback on {version}. Only pairs both judges scored against real releases calibrate a critic.",
    "veto": "{version} is unpublishable: never ready, a below-anchor, and a critic that gave it a win is uncalibrated",
    "anchor": "anchor {id} ({side}) calibrates the craft critics of lane {lane}",
    "redirect": "stance version {stance_version}: open items of {scope} re-pass their premise before a claim",
    "decide": "recorded for {ws}'s closure",
    "prioritise": "{ws} goes first in its topic's window plan order",
}


def redirects(topic, ws_id: str | None = None) -> list[dict]:
    """Redirect events, each with its stance version (1, 2, ...); with a workstream, those that apply to it."""
    out = [{**e, "stance_version": n} for n, e in enumerate((e for e in topic.operator if e["kind"] == "redirect"), 1)]
    return [e for e in out if ws_id is None or not e.get("workstreams") or ws_id in e["workstreams"]]


def redirected_since(topic, ws_id: str, moment: dt.datetime) -> dict | None:
    """The newest redirect for a workstream after `moment` (L5: an item claimed or premise-checked before it must
    re-pass its premise before the next claim); None when there is none."""
    later = [e for e in redirects(topic, ws_id) if parse_time(e["at"]) > moment]
    return later[-1] if later else None


def priorities(topic) -> list[dict]:
    """The standing priority per workstream (its latest prioritise event), newest first."""
    latest = {e["ws"]: e for e in topic.operator if e["kind"] == "prioritise"}
    return sorted(latest.values(), key=lambda e: e["line"], reverse=True)


def plan_order(topic) -> dict[str, int]:
    """Plan position: prioritised workstreams first (newest priority first), then MODEL order."""
    first = [e["ws"] for e in priorities(topic)]
    rest = [w["id"] for w in topic.model["workstreams"] if w["id"] not in first]
    return {ws: n for n, ws in enumerate(first + rest)}


def plan_cap(topic, ws_id: str, window: int) -> int | None:
    """The most of a window (in hundredths of an hour) a prioritise event gives a workstream: its share or budget."""
    e = next((e for e in priorities(topic) if e["ws"] == ws_id), None)
    if e is None or ("share" not in e and "budget_h" not in e):
        return None
    return int(Fraction(str(e["share"])) * window) if "share" in e else int(Fraction(str(e["budget_h"])) * 100)


def decisions(topic, ws_id: str | None = None) -> list[dict]:
    """decide events (L7 acts on them): the only route to a terminal state or a new target."""
    return [e for e in topic.operator if e["kind"] == "decide" and (ws_id is None or e["ws"] == ws_id)]


def brief(e: dict) -> dict:
    return {k: e[k] for k in ("at", "kind", "quote", "source", "stance_version", "stance", "workstreams", "share",
                              "budget_h", "ask", "packet_hash", "choice", "why", "target") if k in e}


def topic_section(topic, ctx, rows) -> dict:
    stance = redirects(topic)
    return {"events": len(topic.operator), "stance": brief(stance[-1]) if stance else None,
            "priorities": [{"ws": e["ws"], **brief(e)} for e in priorities(topic)],
            "decisions": [{"ws": e["ws"], **brief(e)} for e in decisions(topic)]}


def ws_section(ctx, ws: dict, m: dict, rs: list[dict]) -> tuple[dict, dict]:
    """STATUS: this workstream's stance, priority and decide events; Lean: its standing vetoes and ratings."""
    stance = redirects(ctx.topic, ws["id"])
    priority = next((brief(e) for e in priorities(ctx.topic) if e["ws"] == ws["id"]), None)
    facts = m.get("operator_facts") or {"vetoed": [], "rated": []}
    return ({"stance": brief(stance[-1]) if stance else None, "priority": priority,
             "decisions": [brief(e) for e in decisions(ctx.topic, ws["id"])], **facts}, facts)


def explain_lines(status: dict) -> list[str]:
    """His latest stance comes first in `explain`, then standing priorities."""
    words = status.get("operator") or {}
    s = words.get("stance")
    out = [f"Operator stance v{s['stance_version']} ({s['at']}, {s['source']}): \"{s['quote']}\" · "
           f"{', '.join(s.get('workstreams') or []) or 'every workstream'}: {s['stance']}; open items re-pass their "
           "premise before a claim"] if s else []
    return out + [f"Operator priority {p['ws']} ({p['at']}): \"{p['quote']}\"" for p in words.get("priorities", [])]


def cmd_operator(home: Path, args) -> tuple[int, dict]:
    from .record import append_line  # noqa: PLC0415  (record imports status, which imports this module)

    topic = Topic(home, args.topic)
    row = {"at": receipt_time(dt.datetime.now(dt.timezone.utc)), "kind": args.kind, "quote": args.quote, "source": args.source}
    for key in ("by", "ws", "version", "score", "scale", "id", "side", "lane", "path", "url", "title", "stance", "ask",
                "packet_hash", "choice", "why", "share", "budget_h"):
        if getattr(args, key) is not None:
            row[key] = getattr(args, key)
    if args.workstreams:
        row["workstreams"] = [w for w in args.workstreams.split(",") if w]
    if args.target:
        row["target"] = json.loads(args.target)
    errors = topic.operator_errors(row)
    if row["kind"] == "anchor" and "path" in row:
        local = Path(row["path"]).expanduser()
        local = local if local.is_absolute() else topic.dir.parent / local
        if not local.exists():
            errors.append(f"anchor needs a local copy: {row['path']} does not exist")
        elif local.is_file():
            row["sha256"] = hashlib.sha256(local.read_bytes()).hexdigest()
        log = topic.dir / "operator.jsonl"
        row.setdefault("id", f"op-{len(log.read_text(encoding='utf-8').splitlines()) + 1 if log.is_file() else 1}")
        if row["id"] in {a["id"] for a in anchors(topic)}:
            errors.append(f"anchor {row['id']} exists; anchors are frozen, so name a new id")
    if errors:
        raise UsageError("refused: " + "; ".join(errors))
    append_line(topic.dir / "operator.jsonl", row)
    scope = ", ".join(row.get("workstreams") or []) or "the whole topic"
    effect = EFFECT[row["kind"]].format(**{"lane": row.get("lane") or "(none)", "scope": scope,
                                           "stance_version": len(redirects(topic)) + 1, **row})
    return 0, {"appended": row, "effect": effect}


def operator_arguments(parser) -> None:
    parser.add_argument("kind", choices=OPERATOR_EVENTS)
    one_topic(parser)
    parser.add_argument("--quote", required=True, help="the operator's words, verbatim and unedited")
    parser.add_argument("--source", required=True, help="chat, web-console, inbox or needs-you:<decision id>")
    parser.add_argument("--by", help="who recorded the words")
    parser.add_argument("--ws", help="rate, veto, decide, prioritise: the workstream")
    parser.add_argument("--version", help="rate, veto: the version (<work>@<version>)")
    parser.add_argument("--score", type=float, help="rate: his score")
    parser.add_argument("--scale", choices=("relative", "absolute"),
                        help="rate relative to earlier attempts or absolute against real releases")
    parser.add_argument("--side", choices=ANCHOR_SIDES, help="anchor: above (professional) or below (known bad)")
    parser.add_argument("--path", help="anchor: the local copy, absolute or relative to the topic folder")
    parser.add_argument("--lane", help="anchor: the climb lane it calibrates")
    parser.add_argument("--id", help="anchor: its id (default op-<line>)")
    parser.add_argument("--url")
    parser.add_argument("--title")
    parser.add_argument("--stance", help="redirect: the new stance in a sentence")
    parser.add_argument("--workstreams", help="redirect: comma-separated workstreams (default the whole topic)")
    parser.add_argument("--ask", help="decide: the ask (needs_you) id")
    parser.add_argument("--packet-hash", dest="packet_hash", help="decide: the proof packet's hash")
    parser.add_argument("--why", help="decide: his reason, when given apart from the quote")
    parser.add_argument("--choice", choices=DECIDE_CHOICES)
    parser.add_argument("--target", help="decide continue: the new target as JSON, e.g. '{\"tier\": 2}'")
    parser.add_argument("--share", type=float, help="prioritise: the most of a window it gets, 0 to 1")
    parser.add_argument("--budget-h", dest="budget_h", type=float, help="prioritise: the most hours a window gives it")


def show_operator(result: dict) -> None:
    print(f"recorded {result['appended']['kind']} ({result['appended']['source']}): {result['effect']}")


VERBS = (Verb("operator", operator_arguments, cmd_operator, show_operator),)
