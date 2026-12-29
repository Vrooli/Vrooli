"""The four readings (MODEL.md, Four readings): values, roles, requiredness, states, debt and limits."""

import datetime as dt
from fractions import Fraction

from model_collectors import failures

from .context import budget_limits, deliverables_of, rule, spent, SPENT_PER
from .quantities import HOURS_PER, iso, latest, num, parse_time, pk, q, qsum
from .rules import DEBT_DAYS, KINDS, LIMITS_NEED_NAMING, ROLE_REQUIRED, ROLES

INTEREST_HOURS_UNITS = {"h", failures.INTEREST_UNIT,
                        "hours in failed command/test attempts and rerun/debug workaround (active time)"}


def cheap_reading(ctx, ws: dict, rs: list[dict]) -> dict:
    """The recipe card of the workstream's deliverable, else its latest cheap readings."""
    named = set((ws.get("limits") or {}).get("cost_per_unit", {}))
    for item in budget_limits(ctx, ws):
        named |= set(item["max_cost"])
    owned = deliverables_of(ctx, ws)
    if owned:
        card = ctx.recipes[owned[0]["id"]]
        values = {c: q(v) for c, v in card["cost"].items()}
        stamp = parse_time(card["as_of"]) if card["as_of"] else None
        unit, ages = f"per {owned[0]['name']}", {c: stamp for c in values}
    else:
        last = latest([r for r in rs if r["reading"] == "cheap"], lambda r: r["metric"])
        values = {c: q(r["value"]) for c, r in last.items()}
        ages = {c: parse_time(r["at"]) for c, r in last.items()}
        unit = next((r["unit"] for r in last.values()), "")
    for c in named:
        values.setdefault(c, None)
    need = named or set(values)
    has = bool(need) and all(values.get(c) is not None for c in need)
    stamps = [ages[c] for c in need if ages.get(c)]
    return {"value": {c: num(v) for c, v in sorted(values.items())}, "metric": "cost", "unit": unit,
            "as_of": min(stamps) if stamps and has else None, "has": has, "named": bool(named), "exact": values}


def fast_reading(ctx, ws: dict, rs: list[dict]) -> dict:
    """The recipe card's hours, else the latest loop_h, wall_s or per-unit agent_h reading."""
    limits = ws.get("limits") or {}
    named = "hours_per_unit" in limits or "loop_h" in limits
    owned = deliverables_of(ctx, ws)
    if owned:
        card = ctx.recipes[owned[0]["id"]]
        value = q(card["hours"])
        stamp = parse_time(card["as_of"]) if card["as_of"] and value is not None else None
        return {"value": num(value), "metric": "agent_h", "unit": f"hours per {owned[0]['name']}", "as_of": stamp,
                "has": value is not None, "named": named, "exact": value}
    pool = [r for r in rs if r["reading"] == "fast" and (r["metric"] in ("loop_h", "wall_s")
                                                         or (r["metric"] == "agent_h" and r.get("per") not in SPENT_PER))]
    last = pool[-1] if pool else None
    value = None if not last or last["value"] is None else q(last["value"]) * HOURS_PER[last["metric"]]
    return {"value": num(value), "metric": last["metric"] if last else "agent_h", "unit": "h" if last else "",
            "as_of": parse_time(last["at"]) if last and value is not None else None, "has": value is not None,
            "named": named, "exact": value}


def debt(ws: dict, rs: list[dict]) -> dict:
    """interest_h over hours spent in the DEBT_DAYS ending at the last recorded work."""
    hours_rows = spent(rs)
    if not hours_rows:
        return {"interest_h": None, "hours": None, "share": None, "limit": rule(ws)["interest_share"], "as_of": None}
    end = parse_time(hours_rows[-1]["at"])
    start = end - dt.timedelta(days=DEBT_DAYS)
    hours = qsum([r for r in hours_rows if start < parse_time(r["at"])])
    interest_rows = [r for r in rs if r["reading"] == "sound" and r["metric"] == "interest_h"
                     and r["unit"] in INTEREST_HOURS_UNITS and r.get("per") in SPENT_PER
                     and r["value"] is not None and start < parse_time(r["at"]) <= end]
    interest = qsum(interest_rows) if interest_rows else None
    share = interest / hours if interest is not None and hours > 0 else None
    return {"interest_h": interest, "hours": hours, "share": share, "limit": rule(ws)["interest_share"], "as_of": end}


def limit_pairs(ctx, ws: dict, cheap: dict, fast: dict, rs: list[dict]) -> list[tuple[Fraction, Fraction, str]]:
    """A limit from a stale budget card is unknown."""
    limits = ws.get("limits") or {}
    caps: dict[str, list[Fraction]] = {}
    for c, v in limits.get("cost_per_unit", {}).items():
        caps.setdefault(c, []).append(q(v))
    for item in budget_limits(ctx, ws):
        for c, v in item["max_cost"].items():
            caps.setdefault(c, []).append(q(v))
    pairs = [(cheap["exact"][c], min(v), c) for c, v in sorted(caps.items()) if cheap["exact"].get(c) is not None]
    if "hours_per_unit" in limits and fast["exact"] is not None and fast["metric"] != "loop_h":
        pairs.append((fast["exact"], q(limits["hours_per_unit"]), "hours_per_unit"))
    loops = [r for r in rs if r["metric"] == "loop_h" and r["value"] is not None]
    if "loop_h" in limits and loops:
        pairs.append((q(loops[-1]["value"]), q(limits["loop_h"]), "loop_h"))
    pairs += [(t["exact"], q(t["cap"]), f"total {t['currency']}") for t in ctx.totals if t["exact"] is not None]
    return pairs


def reading_table(ctx, ws: dict, m: dict, cheap: dict, fast: dict, sound: dict) -> tuple[dict, list[dict]]:
    shape, stale_days = ws["shape"], rule(ws)["stale_days"]
    raw = {
        "good": {"value": num(m["measure"]), "metric": m["metric"], "unit": m["unit"], "as_of": m["as_of"],
                 "has": m["measure"] is not None, "named": False},
        "cheap": cheap,
        "fast": fast,
        "sound": {"value": num(sound["share"]), "metric": "interest_h", "unit": "share of hours (includes open commission)" if sound.get("provisional") else "share of hours",
                  "as_of": sound["as_of"], "has": sound["share"] is not None, "named": False},
    }
    readings, lean = {}, []
    started = bool(sound["hours"]) or any(raw[k]["has"] for k in ("good", "cheap", "fast"))
    for kind in KINDS:
        x = raw[kind]
        named, role = x["named"], ROLES[shape][kind]
        override = (ws.get("requires") or {}).get(kind)
        if override is None and kind == "sound" and not started:
            # Debt interest measures time lost during recorded work. Before the workstream has any
            # recorded hours or measured reading it is not yet applicable; an explicit override wins.
            override = False
        required = (ROLE_REQUIRED[role] and (role != "limit" or not LIMITS_NEED_NAMING.get(shape) or named)
                    if override is None else override)
        age = max(0, int((ctx.now - x["as_of"]).total_seconds())) if x["as_of"] else 0
        state = pk.state(0 if x["has"] else None, stale_days * 86400, age)  # in seconds since the reading
        readings[kind] = {"value": x["value"], "metric": x["metric"], "unit": x["unit"],
                          "as_of": iso(x["as_of"]) if x["as_of"] else None, "state": state, "role": role, "required": required}
        lean.append({"kind": kind, "has_value": x["has"], "age_seconds": age, "limit_named": named,
                     "requires": override, "required": required, "state": state})
    return readings, lean
