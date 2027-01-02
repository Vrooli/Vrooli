"""Reach, answer and run shapes (MODEL.md, Five slots, four shapes); climb has its own module. Lean: Research/Shapes.lean."""

import datetime as dt
from fractions import Fraction

from .quantities import fq, latest, num, parse_time, plain_attempts, q


def check_cells(ctx, ws: dict, rs: list[dict]) -> tuple[list[dict], list[dict], list[dict]]:
    """The latest reading per check x target decides a cell; one that passed before and fails now regressed."""
    import model_checks

    checks = [c for c in ctx.model.get("checks", []) if c["workstream"] == ws["id"]]
    finish = set(ws.get("finish", {}).get("checks", []))
    runs = [r for r in rs if r["metric"] == "check" and r["value"] is not None]
    cells, lean_cells = [], []
    for c in checks:
        route = "results" if c.get("results") else "command" if c.get("command") else "manual"
        for t in c["targets"]:
            hist = [r for r in runs if r["check"] == c["id"] and r["target"] == t]
            state = "unrun" if not hist else ("pass" if hist[-1]["value"] == 1 else "fail")
            if (state == "pass" and route == "command" and hist[-1].get("judge") == "checks"
                    and not model_checks.current_command_pass(ctx.topic, c, hist[-1])):
                state = "unrun"
            ever = any(r["value"] == 1 for r in hist[:-1])
            cells.append({"check": c["id"], "name": c["name"], "target": t, "state": state,
                          "at": hist[-1]["at"] if hist else None, "source": hist[-1]["source"] if hist else None,
                          "regressed": state == "fail" and ever, "route": route})
            lean_cells.append({"in_finish": c["id"] in finish, "now": None if state == "unrun" else state == "pass",
                               "ever_passed": ever})
    return cells, lean_cells, runs


def reach_measure(ctx, ws: dict, rs: list[dict], previous: dict | None) -> dict:
    cells, lean_cells, runs = check_cells(ctx, ws, rs)
    finish = set(ws.get("finish", {}).get("checks", []))
    passed = sum(1 for c in cells if c["state"] == "pass")
    series, current = [], {}
    for r in runs:
        current[(r["check"], r["target"])] = r["value"]
        series.append((parse_time(r["at"]), Fraction(sum(1 for v in current.values() if v == 1))))
    was = ((previous or {}).get("finish") or {}).get("state") in ("finished", "watching")
    return {"measure": Fraction(passed) if runs else None, "unit": "checks passed", "metric": "check",
            "as_of": parse_time(runs[-1]["at"]) if runs else None, "series": series,
            "attempts": plain_attempts(rs, "check"),
            "progress": {"passed": passed, "total": len(cells), "cells": cells},
            "regression": any(c["regressed"] for c in cells),
            "all_finish_pass": bool(finish) and all(c["state"] == "pass" for c in cells if c["check"] in finish),
            "was_finished": was, "lean": {"cells": lean_cells, "was_finished": was},
            "remaining": Fraction(len(cells) - passed) if cells else None}


def decision_block(ctx, block: dict) -> dict:
    """Separated when one option's worse bound beats every other option's better bound."""
    higher = block["decision"]["better"] == "higher"
    single = {w for w in block["workstreams"] if len(ctx.topic.blocks_of(w)) == 1}
    mine = [r for w in block["workstreams"] for r in ctx.by_ws.get(w, [])
            if r.get("decision", block["id"] if r["ws"] in single else None) == block["id"]]
    mine.sort(key=lambda r: parse_time(r["at"]))
    ranges = latest([r for r in mine if r["metric"] == "range" and r["value"] is not None], lambda r: r["option"])
    items = block.get("items") or [{"id": o, "name": o} for o in ranges]
    rows = [{"option": o["id"], "name": o["name"], "low": ranges[o["id"]]["low"] if o["id"] in ranges else None,
             "expected": ranges[o["id"]]["value"] if o["id"] in ranges else None,
             "high": ranges[o["id"]]["high"] if o["id"] in ranges else None} for o in items]
    known = [r for r in rows if r["expected"] is not None]
    leader = max(known, key=lambda r: q(r["expected"]) if higher else -q(r["expected"]), default=None)

    def beats(o, p):
        return q(p["high"]) < q(o["low"]) if higher else q(o["high"]) < q(p["low"])

    separated = len(known) == len(rows) >= 2 and any(all(o is p or beats(o, p) for p in known) for o in known)
    swings = sorted(latest([r for r in mine if r["metric"] == "swing"], lambda r: r["input"]).values(),
                    key=lambda r: q(r["low"]) - q(r["high"]))
    swing = [{"input": r["input"], "low": r["low"], "high": r["high"], "size": num(q(r["high"]) - q(r["low"])),
              "measured": r["value"] is not None, "value": r["value"]} for r in swings]
    return {"block": block["id"], "options": rows, "leader": leader["option"] if leader else None,
            "expected": q(leader["expected"]) if leader and rows and len(known) == len(rows) else None,
            "separated": separated, "decision": block["decision"], "swing": swing,
            "done": separated or (bool(swing) and all(x["measured"] for x in swing)),
            "as_of": max((parse_time(r["at"]) for r in ranges.values()), default=None),
            "lean": {"higher_better": higher, "swings": [x["measured"] for x in swing],
                     "options": [None if r["expected"] is None else [fq(q(r["low"])), fq(q(r["high"]))] for r in rows]}}


def answer_measure(ctx, ws: dict, rs: list[dict], previous: dict | None) -> dict:
    """The measure is the first block's leading expectation; push measures the largest unmeasured swing."""
    blocks = [decision_block(ctx, b) for b in ctx.topic.blocks_of(ws["id"])]
    first = blocks[0] if blocks else None
    known = bool(blocks) and all(b["expected"] is not None for b in blocks)
    swings = sorted((x for b in blocks for x in b["swing"] if not x["measured"]), key=lambda x: -q(x["size"]))
    stamps = [b["as_of"] for b in blocks if b["as_of"]]
    return {"measure": first["expected"] if known else None, "unit": first["decision"]["unit"] if first else "",
            "metric": "range", "as_of": min(stamps) if known and stamps else None, "series": [],
            "attempts": plain_attempts(rs, "range"),
            "progress": {"blocks": [{k: v for k, v in b.items() if k not in ("lean", "as_of", "expected")} for b in blocks]},
            "done": bool(blocks) and all(b["done"] for b in blocks),
            "next_input": swings[0]["input"] if swings else None,
            "lean": {"answers": [b["lean"] for b in blocks]}, "remaining": None}


PERIOD_START = {
    "day": lambda d: d,
    "week": lambda d: d - dt.timedelta(days=d.weekday()),
    "month": lambda d: d.replace(day=1),
}
PERIOD_STEP = {"day": 1, "week": 7, "month": 32}  # days from a period's start that land inside the next period


def next_period(start: dt.date, period: str) -> dt.date:
    return PERIOD_START[period](start + dt.timedelta(days=PERIOD_STEP[period]))


def run_measure(ctx, ws: dict, rs: list[dict], previous: dict | None) -> dict:
    band = ws["finish"]["band"]
    counts = [r for r in rs if r["metric"] == "count" and r["value"] is not None]
    sums: dict[dt.date, Fraction] = {}
    for r in counts:
        start = PERIOD_START[band["period"]](parse_time(r["at"]).date())
        sums[start] = sums.get(start, Fraction(0)) + q(r["value"])
    periods = []
    if sums:
        start = min(sums)
        while next_period(start, band["period"]) <= ctx.now.date():
            periods.append((start, sums.get(start)))
            start = next_period(start, band["period"])
    low, high = q(band["low"]), q(band["high"])
    streak = 0
    for _, v in reversed(periods):
        if v is None or not low <= v <= high:
            break
        streak += 1
    last = periods[-1] if periods else None
    return {"measure": last[1] if last else None, "unit": ws["measure"]["unit"], "metric": "count",
            "as_of": parse_time(counts[-1]["at"]) if counts else None,
            "series": [(dt.datetime.combine(next_period(s, band["period"]), dt.time(), dt.timezone.utc), v)
                       for s, v in periods if v is not None],
            "attempts": plain_attempts(rs, "count"),
            "progress": {"periods": [{"period": s.isoformat(), "value": num(v)} for s, v in periods],
                         "band": band, "in_band_periods": streak, "hold_periods": band["hold_periods"]},
            "done": streak >= band["hold_periods"],
            "lean": {"run": {"periods": [fq(v) for _, v in periods], "low": fq(low), "high": fq(high),
                             "hold": band["hold_periods"]}},
            "remaining": None}
