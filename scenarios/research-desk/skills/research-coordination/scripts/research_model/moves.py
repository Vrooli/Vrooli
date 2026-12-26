"""Recorded moves (MODEL.md, The next move): override reasons and the moves said and done."""

from .quantities import measure_at, parse_time
from .rules import OVERRIDE_BUDGET, OVERRIDE_REASON_MIN, RECENT_MOVES


def move_problems(m: dict) -> list[str]:
    if m["did"] != m["said"] and len((m.get("reason") or "").strip()) < OVERRIDE_REASON_MIN:
        return [f"an override ({m['said']} -> {m['did']}) needs a reason of at least {OVERRIDE_REASON_MIN} characters"]
    return []


def moves_summary(moves: list[dict], ws: dict, series: list[tuple], higher: bool, now) -> dict:
    """Overrides after which the measure did not gain are counted apart."""
    mine = [x for x in moves if x["ws"] == ws["id"]]
    windows = [x["window"] for x in mine if x.get("window")]
    last_window = windows[-1] if windows else None
    without_gain = 0
    for i, x in enumerate(mine):
        if x["did"] == x["said"]:
            continue
        start = parse_time(x["at"])
        end = parse_time(mine[i + 1]["at"]) if i + 1 < len(mine) else now
        before, after = measure_at(series, start), measure_at(series, end)
        if before is not None and after is not None and not (after > before if higher else after < before):
            without_gain += 1
    recent = sum(1 for x in mine[-RECENT_MOVES:] if x["did"] != x["said"])
    return {"window": last_window,
            "said_done": [{"said": x["said"], "did": x["did"]} for x in mine if last_window and x.get("window") == last_window],
            "overrides": sum(1 for x in mine if x["did"] != x["said"]), "overrides_without_gain": without_gain,
            "recent": [{k: x[k] for k in ("at", "said", "did", "reason", "hours", "window", "by") if k in x} for x in mine[-RECENT_MOVES:]],
            # O1 (L5's intervention row) reads this: more overrides than the budget in the last recorded moves
            "override_budget": {"recent": recent, "budget": OVERRIDE_BUDGET, "over": recent > OVERRIDE_BUDGET}}


def summary(moves: list[dict]) -> list[dict]:
    return [{"said": x["said"], "did": x["did"], "reason_length": len((x.get("reason") or "").strip())} for x in moves]
