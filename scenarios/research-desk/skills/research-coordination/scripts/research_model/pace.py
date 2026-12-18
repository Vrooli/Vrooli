"""Pace (MODEL.md, Pace across windows); the Lean side is Research/Pace.lean."""

import datetime as dt
from fractions import Fraction

from .context import card, higher_better, spent
from .quantities import day, fq, num, parse_time, pk, q, qsum
from .rules import HOURS_DAYS, PACE_POINTS


def pace_of(ctx, ws: dict, m: dict, rs: list[dict]) -> dict:
    """Without the steward's card the needed-by date is unknown and the projection still stands."""
    hours_rows = spent(rs)
    hours_spent = qsum(hours_rows) if hours_rows else None
    points = m["series"][-PACE_POINTS:]
    rate = None
    if len(points) >= 2:
        (t0, v0), (t1, v1) = points[0], points[-1]
        between = qsum([r for r in hours_rows if t0 < parse_time(r["at"]) <= t1])
        gain = (v1 - v0) if higher_better(ws) else (v0 - v1)
        rate = gain / between * 10 if between > 0 else None
    since = ctx.now - dt.timedelta(days=HOURS_DAYS)
    per_week = qsum([r for r in hours_rows if parse_time(r["at"]) > since]) / 4 if hours_rows else None
    remaining = m.get("remaining")
    today = ctx.now.date()
    low, high = (max(Fraction(0), q(size) - (hours_spent or 0)) for size in ws["size_hours"])
    span = pk.project(low, high, per_week, today, rate=rate, remaining_measure=remaining)
    basis = "unknown" if span is None else "measured" if pk.measured_expectation(rate, remaining) else "assumed"
    refs = {pk.Ref.parse(s["ref"]) for s in ws.get("serves", [])}
    dates = [d["date"] for d in card(ctx, "needed_by") if pk.Ref.parse(d["ref"]) in refs]  # the plan's dates, from the steward's card
    needed = dt.date.fromisoformat(min(dates)) if dates else None
    within = isinstance(span, pk.DayRange)
    finish = span.expected if within else span  # a date, BEYOND (no finish within the horizon) or None
    behind, need = pk.behind(finish, needed), pk.need(finish, needed, basis)
    lean = {"low": fq(low), "high": fq(high), "per_week": fq(per_week), "rate": fq(rate), "remaining": fq(remaining),
            "now_day": today.toordinal(), "range": {k: day(v) for k, v in vars(span).items()} if within else None,
            "beyond_horizon": span is pk.BEYOND, "needed": day(needed), "behind": behind, "basis": basis, "need": need}
    return {"hours_spent": num(hours_spent), "rate_per_10h": num(rate), "remaining": num(remaining),
            "remaining_hours": [num(low), num(high)], "projected": finish.isoformat() if within else None,
            **pk.projection_json(span), "basis": basis, "needed_by": needed.isoformat() if needed else None,
            "behind": behind, "need": need, "hours_per_week": num(per_week),
            "guess_per_10h": (ws.get("pace") or {}).get("per_10h"), "lean": lean}
