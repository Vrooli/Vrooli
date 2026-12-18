"""Reference tiers and corpora (MODEL.md, Climb judging): frozen tiers, local copies, current corpora."""

import datetime as dt
from pathlib import Path

from .quantities import pk
from .rules import CORPUS_STALE_DAYS

UNACQUIRED_FROZEN = "reference item"  # a frozen tier's item without a local copy: Lean refuses the status


def tiers_of(model: dict) -> list[dict]:
    return (model.get("references") or {}).get("tiers", [])


def corpora_of(model: dict) -> list[dict]:
    return (model.get("references") or {}).get("corpora", [])


def frozen_tiers(model: dict) -> list[dict]:
    """cross_reference makes frozen_on and frozen_by go together."""
    return [{"lane": t.get("lane") or "", "tier": t["tier"], "items": [i["id"] for i in t["items"]]}
            for t in tiers_of(model) if t.get("frozen_on")]


def previous_tiers(previous: dict | None) -> list[dict]:
    return [{"lane": t["lane"] or "", "tier": t["tier"], "items": t["items"]}
            for t in (previous or {}).get("tiers", []) if t.get("frozen")]


def acquired(folder: Path, path: str | None) -> bool:
    """Relative paths are against the topic folder."""
    if not path:
        return False
    local = Path(path).expanduser()
    return (local if local.is_absolute() else folder / local).exists()


def unacquired(folder: Path, tier: dict) -> list[str]:
    return [i["id"] for i in tier["items"] if not acquired(folder, i.get("path"))]


def acquisition_checks(model: dict, folder: Path) -> tuple[list[str], list[str]]:
    """Problems in a frozen tier; warnings (acquire before freezing) in an unfrozen one."""
    problems, warnings = [], []
    for t in tiers_of(model):
        name = f"tier {t['tier']} (lane {t.get('lane') or 'none'})"
        for i in unacquired(folder, t):
            if t.get("frozen_on"):
                problems.append(f"{UNACQUIRED_FROZEN} {i} of frozen {name} has no local copy; attach one as its path")
            else:
                warnings.append(f"{name} item {i} has no local copy: acquire before freezing")
    return problems, warnings


def lane_tiers(model: dict, ws: dict) -> tuple[int | None, set[str], set[str]]:
    """Unfrozen tiers are candidate pools and are never scored."""
    lane = ws.get("lane") or ""
    tiers = [t for t in tiers_of(model) if t.get("frozen_on") and (t.get("lane") or "") == lane
             and (not t.get("workstreams") or ws["id"] in t["workstreams"])]
    current = max(tiers, key=lambda t: t["tier"], default=None)
    return ((current or {}).get("tier"), {i["id"] for i in (current or {}).get("items", [])},
            {i["id"] for t in tiers for i in t["items"]})


def tiers_status(model: dict, folder: Path) -> list[dict]:
    top, tiers = {}, tiers_of(model)
    for t in tiers:
        if t.get("frozen_on"):
            top[t.get("lane")] = max(top.get(t.get("lane"), t["tier"]), t["tier"])
    return [{"tier": t["tier"], "lane": t.get("lane"), "frozen": bool(t.get("frozen_on")),
             "current": bool(t.get("frozen_on")) and top[t.get("lane")] == t["tier"], "frozen_on": t.get("frozen_on"),
             "frozen_by": t.get("frozen_by"), "items": [i["id"] for i in t["items"]],
             "unacquired": unacquired(folder, t)} for t in tiers]


def corpora_status(model: dict, folder: Path, now: dt.datetime) -> list[dict]:
    """Stale past its limit: the kernel's stale-is-unknown, so an old corpus is not known to be current."""
    out = []
    for c in corpora_of(model):
        refreshed, limit = dt.date.fromisoformat(c["refreshed_on"]), c.get("stale_after_days", CORPUS_STALE_DAYS)
        fresh = pk.state(refreshed, refreshed + dt.timedelta(days=limit), now.date())
        state = "missing" if not acquired(folder, c["path"]) else "stale" if fresh == "stale" else "current"
        out.append({"id": c["id"], "path": c["path"], "purpose": c["purpose"], "refreshed_on": c["refreshed_on"],
                    "stale_after_days": limit, "age_days": (now.date() - refreshed).days, "lanes": c.get("lanes", []),
                    "workstreams": c.get("workstreams", []), "state": state})
    return out


def corpus_text(c: dict) -> str:
    if c["state"] == "missing":
        return f"corpus {c['id']} is missing: no local copy at {c['path']}"
    return (f"corpus {c['id']} is stale: refreshed {c['refreshed_on']}, {c['age_days']} days ago, past its "
            f"{c['stale_after_days']}-day limit")
