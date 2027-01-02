"""The `gaps` verb: every open model gap grouped by the action that closes it.

One source of truth for turning STATUS gaps into an owner worklist. It reads each topic's
computed status (no Lean run) and the workstream's own progress cells, never re-deriving
readings or forecast values. Categories name the next action, not a severity:

- `run-check`: a bound check target is unrun; `model_checks.py run` can produce the reading now.
- `bind-check`: a finish check has no command or results rule; bind it to a real test or evidence.
- `climb-tier` / `climb-critic`: freeze a reference tier or calibrate the critic before win rates.
- `measure-reading`: a started workstream still lacks good/cheap/fast/sound evidence.
- `not-started`: a sound reading is absent because no active hours are recorded yet.
- `route-measurement`: a capability route has no measured quality/time/tries/cost, or explicit block.
- `blocked`: an owner/operator dependency; identical blockers are grouped across workstreams.
- `source-file`: a manual reading cites a file that does not exist.
- `topic-gap`: topic-level spend/corpus/budget gap.
"""

from __future__ import annotations

from collections import Counter, defaultdict
import re

from .cli import topic_choice, topics_arg, Verb
from .status import blocking, compute

LIVE = ("open", "active", "proposed")
ACTION_WORDS = {
    "run-check": "run the bound check with model_checks.py",
    "bind-check": "bind the check to a command or results rule",
    "climb-tier": "freeze the reference tier with local copies",
    "climb-critic": "calibrate the critic or record operator ratings",
    "measure-reading": "measure the missing reading",
    "not-started": "not started: no active hours recorded yet",
    "route-measurement": "measure the route or record an explicit block",
    "blocked": "clear the owner or operator blocker",
    "source-file": "restore or correct the reading's source file",
    "topic-gap": "close the topic-level gap",
    "other": "inspect this gap",
}
ACTION_ORDER = tuple(ACTION_WORDS)
READING = re.compile(r"^(good|cheap|fast|sound) reading \((.*)\) is ")
ROUTE = re.compile(r"^route (\S+) has no (.+)$")


def _detail(gap: dict) -> str:
    return (gap.get("what") or "").strip()


def _classify_ws_gap(ws: dict, gap: dict) -> tuple[str, dict]:
    what = _detail(gap)
    base = {"ws": ws["id"], "what": what, "owner": gap.get("owner") or ws["id"]}
    if what.startswith("good reading (check) is unknown"):
        cells = (ws.get("progress") or {}).get("cells") or []
        unrun = [c for c in cells if c.get("state") == "unrun"]
        runnable = [c for c in unrun if c.get("route") not in (None, "manual")]
        if runnable:
            return "run-check", {**base, "checks": [
                {"check": c.get("check"), "target": c.get("target"), "route": c.get("route")}
                for c in runnable[:20]], "unrun_targets": len(runnable)}
        return "bind-check", {**base, "checks": [
            {"check": c.get("check"), "target": c.get("target")}
            for c in unrun[:20]], "unrun_targets": len(unrun)}
    m = READING.match(what)
    if m:
        kind, metric = m.groups()
        if kind == "sound":
            spent = (ws.get("pace") or {}).get("hours_spent")
            readings = ws.get("readings") or {}
            measured = any((readings.get(k) or {}).get("state") == "known" for k in ("good", "cheap", "fast"))
            if not spent and not measured:
                return "not-started", {**base, "reading": kind, "metric": metric}
        return "measure-reading", {**base, "reading": kind, "metric": metric}
    if what.startswith("no frozen reference tier"):
        return "climb-tier", base
    if "critic" in what:
        return "climb-critic", base
    if what.startswith("blocked:"):
        return "blocked", {**base, "blocked_by": gap.get("ref")}
    if "has no source file" in what:
        return "source-file", base
    return "other", base


def _classify_topic_gap(gap: dict) -> tuple[str, dict]:
    what = _detail(gap)
    base = {"ws": gap.get("ws"), "what": what, "owner": gap.get("owner")}
    m = ROUTE.match(what)
    if m:
        return "route-measurement", {**base, "capability_route": m.group(1),
                                     "missing": [x.strip() for x in m.group(2).split(",")]}
    if what.startswith("blocked:"):
        return "blocked", {**base, "blocked_by": gap.get("ref")}
    return "topic-gap", base


def topic_gaps(topic, status: dict) -> tuple[list[dict], list[dict]]:
    """`(actions, blocks)` for one computed topic status. WS gaps are read once; extra topic gaps once."""
    actions, blocks, seen = [], [], set()
    live = [w for w in status.get("workstreams") or [] if w.get("state") in LIVE]
    live_ids = {w["id"] for w in live}
    for ws in live:
        for gap in ws.get("gaps") or []:
            seen.add((ws["id"], _detail(gap)))
            action, row = _classify_ws_gap(ws, gap)
            actions.append({"kind": action, **row})
            if action == "blocked":
                blocks.append({"what": row["what"], "owner": row.get("owner"), "topic": topic.name,
                               "ws": ws["id"], "ref": row.get("blocked_by")})
    # Capability/topic/corpus/budget gaps: status["gaps"] also repeats every workstream gap with ws set,
    # so skip only exact workstream duplicates while keeping route gaps whose owner happens to be a ws id.
    for gap in status.get("gaps") or []:
        key = (gap.get("ws"), _detail(gap))
        if key in seen:
            continue
        if gap.get("ws") in live_ids and not _detail(gap).startswith("route "):
            continue
        action, row = _classify_topic_gap(gap)
        if gap.get("ws") and gap.get("ws") not in live_ids and action != "route-measurement":
            continue
        actions.append({"kind": action, **row})
        if action == "blocked":
            blocks.append({"what": row["what"], "owner": row.get("owner"), "topic": topic.name,
                           "ws": gap.get("ws"), "ref": row.get("blocked_by")})
    return actions, blocks


def collect(home, names) -> dict:
    by_action = Counter()
    by_topic = []
    all_blocks = defaultdict(lambda: {"what": None, "owners": set(), "topics": set(), "workstreams": set()})
    total = 0
    for name in names:
        topic, status, _ = compute(home, name, certify=False)
        if status is None:
            by_topic.append({"topic": name, "total": 0, "by_action": {}, "actions": [],
                             "error": "; ".join(blocking(topic))[:300]})
            continue
        actions, blocks = topic_gaps(topic, status)
        counts = Counter(a["kind"] for a in actions)
        by_action.update(counts)
        total += len(actions)
        by_topic.append({"topic": name, "total": len(actions),
                         "by_action": {k: counts[k] for k in ACTION_ORDER if counts[k]},
                         "actions": sorted(actions, key=lambda a: (ACTION_ORDER.index(a["kind"]), a.get("ws") or "", a.get("what") or ""))})
        for b in blocks:
            entry = all_blocks[b["what"]]
            entry["what"] = b["what"]
            if b.get("owner"):
                entry["owners"].add(b["owner"])
            entry["topics"].add(b["topic"])
            if b.get("ws"):
                entry["workstreams"].add(b["ws"])
    blocks_out = [{"what": v["what"], "count": sum(1 for t in by_topic for a in t["actions"]
                                                   if a["kind"] == "blocked" and a.get("what") == v["what"]),
                   "owners": sorted(v["owners"]), "topics": sorted(v["topics"]),
                   "workstreams": sorted(v["workstreams"])}
                  for v in all_blocks.values()]
    blocks_out.sort(key=lambda b: (-b["count"], b["what"] or ""))
    by_topic.sort(key=lambda t: (-t["total"], t["topic"]))
    return {"home": str(home), "total": total,
            "by_action": [{"action": k, "count": by_action[k], "next": ACTION_WORDS[k]}
                          for k in ACTION_ORDER if by_action[k]],
            "by_topic": by_topic, "blocks": blocks_out}


def cmd_gaps(home, args):
    return 0, collect(home, topics_arg(home, args))


def show_gaps(result: dict) -> None:
    print(f"{result['total']} open model gaps across {len(result['by_topic'])} topics")
    for row in result["by_action"]:
        print(f"  {row['count']:4d}  {row['action']:20s}  next: {row['next']}")
    print("\nTop topics:")
    for row in result["by_topic"][:15]:
        if row.get("error"):
            print(f"  {row['topic']}: not computed — {row['error']}")
            continue
        parts = ", ".join(f"{k} {v}" for k, v in row["by_action"].items())
        print(f"  {row['total']:4d}  {row['topic']}  ({parts})")
    if result["blocks"]:
        print("\nGrouped blockers:")
        for b in result["blocks"][:15]:
            owners = ", ".join(b["owners"]) or "unowned"
            print(f"  {b['count']:3d}  {b['what']} — owner {owners} · {', '.join(b['topics'][:3])}"
                  + (f" (+{len(b['topics']) - 3})" if len(b["topics"]) > 3 else ""))
    print("\nRun `model.py gaps --topic T --json` for the exact worklist.")


VERBS = (Verb("gaps", topic_choice, cmd_gaps, show_gaps),)
