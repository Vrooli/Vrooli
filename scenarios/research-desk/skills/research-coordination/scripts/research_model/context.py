"""What one evaluation reads, indexed once: readings by workstream, the budget card, recipes and spend."""

import datetime as dt

from model_collectors import failures

from .quantities import num, pk, q, total
from .recipes import recipes
from .rules import DEFAULT_RULE

SPENT_PER = (None, "run", "window")  # agent_h and cheap readings with these `per` values are spend, not per unit


class Context:

    def __init__(self, topic, now: dt.datetime):
        self.topic, self.model, self.now = topic, topic.model, now
        self.by_ws: dict[str, list[dict]] = {}
        for r in topic.readings:
            self.by_ws.setdefault(r["ws"], []).append(r)
        recorded = {(r.get("run"), r["ws"]) for r in topic.readings if r["metric"] in ("agent_h", "interest_h")}
        self.open_windows = failures.open_windows(topic.dir.parent, self.model, recorded)
        self.budget_stale = budget_stale(topic.budget, now)
        self.recipes = {r["deliverable"]: r for r in recipes(self)}
        self.totals = topic_totals(topic)


def topic_totals(topic) -> list[dict]:
    """Spend per capped currency over all time; unknown if any counted reading is."""
    out = []
    for currency, cap in sorted(((topic.model.get("limits") or {}).get("total") or {}).items()):
        spend = [q(r["value"]) for r in topic.readings
                 if r["reading"] == "cheap" and r["metric"] == currency and r.get("per") in SPENT_PER]
        value = total(spend)
        out.append({"currency": currency, "cap": cap, "spent": num(value), "over": value is not None and value > q(cap),
                    "exact": value})
    return out


def budget_stale(budget: dict | None, now: dt.datetime) -> bool | None:
    if budget is None:
        return None
    as_of = dt.date.fromisoformat(budget["as_of"])
    return pk.state(as_of, as_of + dt.timedelta(days=budget["stale_after_days"]), now.date()) == "stale"


def rule(ws: dict) -> dict:
    return {**DEFAULT_RULE, **ws.get("rule", {})}


def higher_better(ws: dict) -> bool:
    return (ws.get("measure") or {}).get("better", "higher") == "higher"


def spent(readings: list[dict]) -> list[dict]:
    """agent_h readings that record hours spent, not hours per unit."""
    return [r for r in readings if r["metric"] == "agent_h" and r.get("per") in SPENT_PER and r["value"] is not None]


def deliverables_of(ctx: Context, ws: dict) -> list[dict]:
    return [d for d in ctx.model.get("deliverables", []) if d.get("workstream") == ws["id"]]


def card(ctx: Context, part: str) -> list[dict]:
    """Nothing while the card is missing or stale, so its facts read unknown."""
    return [] if not ctx.topic.budget or ctx.budget_stale else ctx.topic.budget[part]


def budget_limits(ctx: Context, ws: dict) -> list[dict]:
    names = {d["id"] for d in deliverables_of(ctx, ws)}
    return [i for i in card(ctx, "limits") if i["deliverable"] in names]
