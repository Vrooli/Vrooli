"""One workstream's STATUS entry and the summary Lean certifies (Research/Workstream.lean)."""

from pathlib import Path

from . import checklist, climb, closure, operator, pace
from .shapes import answer_measure, check_cells, reach_measure, run_measure
from .context import higher_better, rule
from .moves import moves_summary
from .next_move import conditions, finish_state, finish_why, first_rung, rung_move, stopped_by, why
from .quantities import attempt_moves, fq, iso, num, parse_time, q
from .readings import cheap_reading, debt, fast_reading, limit_pairs, reading_table
from .rules import BAR_DEFAULT, KINDS, TERMINAL

MEASURES = {"climb": climb.measure, "reach": reach_measure, "answer": answer_measure, "run": run_measure,
            "checklist": checklist.measure}

# Per-workstream sections, one marked line per W2 module: key -> section(ctx, ws, m, rs) -> (STATUS value, Lean summary
# value or None). The STATUS entry and the summary each get the key.
SECTIONS: dict = {
    "operator": operator.ws_section,  # Operator (L6)
}


def unmeasured(ws: dict) -> dict:
    """A landed workstream is history: nothing is measured for it."""
    return {"measure": None, "unit": (ws.get("measure") or {}).get("unit", ""), "metric": None, "as_of": None,
            "series": [], "attempts": [], "progress": {}, "lean": {}, "remaining": None}


def source_exists(home: Path, ref: str) -> bool:
    path = Path(ref.split("#", 1)[0]).expanduser()
    return (path if path.is_absolute() else home / path).is_file()


def ws_gaps(ctx, ws: dict, readings: dict, m: dict, rs: list[dict]) -> list[dict]:
    out = []
    if m["decided"] in TERMINAL:
        return out
    for k in KINDS:
        x = readings[k]
        if x["required"] and x["state"] != "known":
            out.append({"ws": ws["id"], "what": f"{k} reading ({x['metric'] or 'measure'}) is {x['state']}", "owner": ws["id"]})
    if ws["shape"] == "climb":
        if ws["judge"]["kind"] == "critic" and not m["calibrated"]:
            out.append({"ws": ws["id"], "what": f"critic {m['judge']['critic'] or '(none)'} is not calibrated: "
                                               f"{m['judge']['needs']}", "owner": ws["id"]})
        if m["missing_tier"]:
            out.append({"ws": ws["id"], "what": "no frozen reference tier for the current tier", "owner": ws["id"]})
    for r in rs:
        if r["source"]["kind"] == "manual" and not source_exists(ctx.topic.home, r["source"]["ref"]):
            out.append({"ws": ws["id"], "what": f"manual {r['metric']} reading at {r['at']} has no source file", "owner": ws["id"]})
    out += [{"ws": ws["id"], "what": f"blocked: {b['what']}" + (f" (since {b['since']})" if b.get("since") else ""),
             "owner": b["owner"], **({"ref": b["ref"]} if b.get("ref") else {})} for b in m["blockers"]]
    return out


def evaluate_ws(ctx, ws: dict) -> tuple[dict, dict]:
    case = closure.Case(ctx, ws)  # Closure (L7): Decided, packets and the operator's decides
    status, summary, again = evaluate_case(ctx, ws, case)
    if again:  # a continue whose new target leaves entry true is refused; evaluate under the target before it
        case.refuse_continue()
        status, summary, _ = evaluate_case(ctx, ws, case)
    return status, summary


def evaluate_case(ctx, ws: dict, case) -> tuple[dict, dict, bool]:
    ws = case.effective(ws)  # Closure (L7): under the operator's latest new target
    rs = ctx.by_ws.get(ws["id"], [])
    r = rule(ws)
    shape = ws["shape"]
    previous = next((w for w in (ctx.topic.previous or {}).get("workstreams", []) if w.get("id") == ws["id"]), None)
    m = unmeasured(ws) if case.decided == "landed" else MEASURES[shape](ctx, ws, rs, previous)
    cheap, fast = cheap_reading(ctx, ws, rs), fast_reading(ctx, ws, rs)
    samples = ctx.open_windows.get(ws["id"], [])
    sound = debt(ws, rs)
    if samples and case.decided not in TERMINAL:
        # Never dilute a measured retry rate with unpaired historical hours.
        paired = rs if sound["share"] is not None else []
        sound = debt(ws, sorted(paired + samples, key=lambda row: parse_time(row["at"])))
        sound["provisional"] = True
    guards, guard_cells, _ = check_cells(ctx, ws, rs) if shape != "reach" else ([], [], [])
    blockers = ws.get("blocked_by", [])
    m["decided"] = case.decided
    m["blockers"] = blockers + ctx.model.get("blocked_by", [])
    m["guard_failing"] = [g for g in guards if g["state"] == "fail"]
    m["self_blockers"] = [b for b in m["blockers"] if b["owner"] in (ws["id"], ctx.topic.name)]
    readings, lean_readings = reading_table(ctx, ws, m, cheap, fast, sound)
    failures = [int(x["value"]) for x in rs if x["metric"] == "failure" and x["value"] is not None][-r["fail_window"]:]
    pairs = limit_pairs(ctx, ws, cheap, fast, rs)
    moved = attempt_moves(m["attempts"], higher_better(ws))
    flat = [not did_move for did_move in moved[-r["flat_tries"]:]]
    judge_kind = (ws.get("judge") or {}).get("kind", "none")
    is_critic = shape == "climb" and judge_kind == "critic"
    conds = conditions(r, readings, m, failures, sound, pairs, moved, is_critic)
    finish = finish_state(ws, m)
    if finish != "open":
        m["blockers"] = blockers  # topic blockers apply to open workstreams only
        rung = None
    else:
        rung = first_rung(conds)
    move = "watch" if finish in ("watching", "finished") and m["decided"] not in TERMINAL else (
        None if rung is None else rung_move(rung, m))
    entry_facts, entry_why = case.entry(ws, m, first_rung(conds))  # Closure (L7)
    closed, closure_lean, closure_move = case.section(entry_why is not None, entry_why, entry_facts, shape)
    move, m["closure"] = closure_move or move, closed
    stopped = stopped_by(rung, readings, conds, m, pairs, failures, sound, is_critic)
    paced = pace.pace_of(ctx, ws, m, rs)
    pace_lean = paced.pop("lean")
    gaps = ws_gaps(ctx, ws, readings, m, rs)
    status = {
        "id": ws["id"], "title": ws["title"], "shape": shape, "state": ws["state"],
        "measure": {"value": num(m["measure"]), "unit": m["unit"], "as_of": iso(m["as_of"]) if m["as_of"] else None,
                    "known": m["measure"] is not None},
        "readings": readings, "progress": m["progress"], "pace": paced,
        "finish": {"state": finish, "why": finish_why(ws, m, finish)},
        "next": {"rung": rung, "move": move, "why": why(ws, rung, move, stopped, m), "stopped_by": stopped},
        "moves": moves_summary(ctx.topic.moves, ws, m["series"], higher_better(ws), ctx.now),
        "debt": {"interest_h": num(sound["interest_h"]), "hours": num(sound["hours"]),
                 "share": num(sound["share"]), "limit": sound["limit"]},
        "judge": m.get("judge") or {"kind": judge_kind, "critic": None, "agreement": None, "calibrated": None,
                                    "calibration_basis": None},
        "rule": r, "bar_met": m.get("bar_met", False), "blocked_by": blockers, "guards": guards, "gaps": gaps,
        "closure": closed,  # Closure (L7)
    }
    status["next"]["share"] = closed["share"]
    gaps += [{"ws": ws["id"], "what": f"closure: {x}", "owner": ws["id"]} for x in closed["refused"]]
    if shape == "checklist":
        status["checklist"] = m["progress"]["phases"]
    summary = {
        "id": ws["id"], "shape": shape, "decided": m["decided"], "stale_days": r["stale_days"], "readings": lean_readings,
        "is_critic": is_critic, "works": [], "target": fq(q(BAR_DEFAULT)), "cells": guard_cells, "was_finished": False,
        "answers": [], "run": {"periods": [], "low": "0", "high": "0", "hold": 1},
        "calib": {"operator": [], "critic": [], "refs": [], "excepted": [], "unpublishable": [], "won_by": [],
                  "uncited_wins": 0, "seeded": 0, "seeded_found": 0, "good": True, "above": [], "below": []},
        "tier": None, "target_tier": None,
        **m["lean"],  # the shape's own facts replace the empty defaults
        "rungs": {"failures": failures, "fail_max": r["fail_max"], "interest": fq(sound["interest_h"]),
                  "hours": fq(sound["hours"]) if sound["interest_h"] is not None else None,
                  "share": fq(q(r["interest_share"])), "limits": [[fq(v), fq(lim)] for v, lim, _ in pairs],
                  "ratio": fq(q(r["cost_ratio"])), "flat": flat, "flat_tries": r["flat_tries"],
                  "self_blocked": bool(m["self_blockers"])},
        "pace": pace_lean,
        "closure": closure_lean,  # Closure (L7)
        "claimed": {"calibrated": bool(m.get("calibrated", False)), "basis": (m.get("judge") or {}).get("calibration_basis"),
                    "bar_met": status["bar_met"],
                    "finish": finish, "rung": rung, "move": move},
    }
    for key, section in SECTIONS.items():
        status[key], lean = section(ctx, ws, m, rs)
        if lean is not None:
            summary[key] = lean
    again = case.decision is not None and case.target and entry_why is not None and case.no_events_since_decision()
    return status, summary, bool(again)
