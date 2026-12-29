"""Capabilities, routes and money cards (MODEL.md, Capabilities and routes; Money cards)."""

import datetime as dt
from fractions import Fraction

from .quantities import fq, HOURS_PER, latest, num, parse_time, q, total
from .rules import CURRENCIES, DEFAULT_RULE


def mean_of(rows: list[dict], scale=lambda r: 1) -> dict | None:
    """Unknown when there are none or any is unknown."""
    if not rows or any(r["value"] is None for r in rows):
        return None
    value = sum((q(r["value"]) * scale(r) for r in rows), Fraction(0)) / len(rows)
    return {"value": num(value), "unit": rows[-1]["unit"], "as_of": rows[-1]["at"], "n": len(rows),
            "sources": [r["source"]["ref"] for r in rows]}


def stamped(r: dict | None) -> dict | None:
    if r is None or r["value"] is None:
        return None
    return {"value": r["value"], "unit": r["unit"], "as_of": r["at"], "sources": [r["source"]["ref"]]}


def route_figures(ctx, cap: dict) -> dict:
    deliverable_ids = {d["id"] for d in ctx.model.get("deliverables", [])}
    rows = [r for r in ctx.topic.readings if r.get("capability") == cap["id"] and r.get("per") not in deliverable_ids]
    since = ctx.now - dt.timedelta(days=DEFAULT_RULE["stale_days"])
    out = {}
    for route in cap["routes"]:
        mine = [r for r in rows if r.get("route") == route["id"]]
        fresh = [r for r in mine if parse_time(r["at"]) > since]
        good = [r for r in mine if r["reading"] == "good" and r["metric"] != "tries"]
        costs = {c: [r for r in fresh if r["reading"] == "cheap" and r["metric"] == c] for c in CURRENCIES}
        hours = [r for r in fresh if r["metric"] in ("agent_h", "wall_s")]
        tries = [r for r in mine if r["metric"] == "tries"]
        timed = mean_of(hours, lambda r: HOURS_PER[r["metric"]])
        out[route["id"]] = {
            "id": route["id"], "name": route["name"], "tool": route.get("tool"),
            "quality": stamped(good[-1] if good else None),
            "cost_per_unit": {c: mean_of(costs[c]) for c in CURRENCIES if costs[c]},
            "hours_per_unit": timed and {**timed, "unit": "h"},
            "tries_per_kept": stamped(tries[-1] if tries else None),
            "blocked_by": route.get("blocked_by", []),
        }
    return out


def capabilities(ctx) -> list[dict]:
    return [{"id": c["id"], "name": c["name"], "unit": c["unit"], "drivers": c.get("drivers", []),
             "routes": list(route_figures(ctx, c).values())} for c in ctx.model.get("capabilities", [])]


def cost_key(route: dict):
    """Cheapest first, unknown last; currencies never mix."""
    return tuple(q(route["cost_per_unit"][c]["value"]) if route["cost_per_unit"].get(c) else Fraction(10 ** 18)
                 for c in CURRENCIES) + (route["id"],)


def units_of(cap: dict, settings: dict) -> tuple[Fraction | None, set[str], dict]:
    units, blocked, used = Fraction(1), set(), {}
    for d in cap.get("drivers", []):
        value = settings.get(d["id"], d.get("default"))
        used[d["id"]] = value
        if d["kind"] == "number":
            if not isinstance(value, (int, float)) or isinstance(value, bool):
                return None, blocked, used
            units *= q(value)
        else:
            option = next((o for o in d.get("options", []) if o["id"] == value), None)
            if option is None:
                return None, blocked, used
            units *= q(option.get("multiplier", 1))
            blocked |= set(option.get("blocks", []))
    return units, blocked, used


def recipes(ctx) -> list[dict]:
    """Base readings + units x route cost per unit x tries per kept unit, per currency."""
    caps = {c["id"]: c for c in ctx.model.get("capabilities", [])}
    out = []
    for d in ctx.model.get("deliverables", []):
        base_rows = [r for r in ctx.topic.readings if r.get("per") == d["id"] and r["value"] is not None]
        base = latest(base_rows, lambda r: (r["metric"], r.get("input"), r.get("capability"), r.get("route")))
        sources = list(base.values())
        parts, routes, quality, drivers = [], {}, {}, {}
        currencies = {r["metric"] for r in base.values() if r["metric"] in CURRENCIES}
        for item in (ctx.topic.budget or {}).get("limits", []):
            if item["deliverable"] == d["id"]:
                currencies |= set(item["max_cost"])
        for cap_id in d.get("uses", []):
            cap = caps[cap_id]
            units, blocked, used = units_of(cap, d.get("drivers") or {})
            drivers.update(used)
            figures = route_figures(ctx, cap)
            usable = [f for f in figures.values() if not f["blocked_by"] and f["id"] not in blocked and f["quality"]]
            choice = min(usable, key=cost_key, default=None)
            routes[cap_id] = choice["id"] if choice else None
            quality[cap_id] = choice["quality"]["value"] if choice else None
            if choice:
                currencies |= set(choice["cost_per_unit"])
                sources += [x for x in (choice["quality"], choice["tries_per_kept"], choice["hours_per_unit"],
                                        *choice["cost_per_unit"].values()) if x]
            parts.append((units, choice))
        cost, lean = {}, []
        for c in [*sorted(currencies), "hours"]:  # per currency, then hours (base agent_h, route hours per unit)
            b = sum_base(base, "agent_h" if c == "hours" else c)
            terms = [(u, part_value(ch, c), part_value(ch, "tries")) for u, ch in parts]
            value = total([b] + [None if None in t else t[0] * t[1] * t[2] for t in terms])
            cost[c] = value
            lean.append({"deliverable": d["id"], "currency": c, "base": fq(b), "total": fq(value),
                         "parts": [{"units": fq(u), "cost": fq(x), "tries": fq(t)} for u, x, t in terms]})
        hours = cost.pop("hours")
        known = [v is not None for v in [*cost.values(), hours]]
        dates = [x["as_of"] if "as_of" in x else x["at"] for x in sources]
        out.append({"deliverable": d["id"], "name": d["name"], "workstream": d.get("workstream"),
                    "cost": {c: num(v) for c, v in cost.items()},
                    "hours": num(hours), "quality": quality, "route": routes, "drivers": drivers,
                    "state": "known" if cost and all(known) else ("partial" if any(known) else "unknown"),
                    "as_of": min(dates) if dates else None,
                    "sources": sorted({ref for x in sources for ref in (x.get("sources") or [x["source"]["ref"]])}),
                    "income_line": d.get("income_line"), "lean": lean})
    return out


def sum_base(base: dict, metric: str) -> Fraction | None:
    rows = [q(r["value"]) for (m, *_), r in base.items() if m == metric]
    return sum(rows, Fraction(0)) if rows else None


def part_value(choice: dict | None, what: str) -> Fraction | None:
    if choice is None:
        return None
    x = {"hours": choice["hours_per_unit"], "tries": choice["tries_per_kept"]}.get(what) or choice["cost_per_unit"].get(what)
    return q(x["value"]) if x else None


LIVE_STATES = ("open", "active", "proposed")


def capability_gaps(ctx) -> list[dict]:
    """The owner is the route's tool (its collector), else the workstream using it.

    Routes on a topic with no live workstream (all paused, landed, later or retired) are not gaps: nothing is
    waiting on their measurement until the work resumes. A capability named by deliverables is skipped when
    every one of those deliverables belongs to a non-live workstream.
    """
    out = []
    live = {w["id"] for w in ctx.model.get("workstreams", []) if w.get("state") in LIVE_STATES}
    if not live:
        return out
    users: dict[str, set[str]] = {}
    for d in ctx.model.get("deliverables", []):
        if d.get("workstream"):
            for c in d.get("uses", []):
                users.setdefault(c, set()).add(d["workstream"])
    for cap in capabilities(ctx):
        cap_users = users.get(cap["id"], set())
        if cap_users and not (cap_users & live):
            continue
        user = next((u for u in users.get(cap["id"], set()) if u in live), None)
        for route in cap["routes"]:
            missing = [k for k in ("quality", "hours_per_unit", "tries_per_kept") if route[k] is None]
            if not route["cost_per_unit"]:
                missing.append("cost_per_unit")
            if missing and not route["blocked_by"]:
                out.append({"ws": user, "what": f"route {cap['id']}/{route['id']} has no {', '.join(missing)}",
                            "owner": route["tool"] or user or ctx.topic.name})
    return out
