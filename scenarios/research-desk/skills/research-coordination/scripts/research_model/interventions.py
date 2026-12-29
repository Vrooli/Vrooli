"""Evaluate the finite checklist condition buckets using the generated intervention registry."""

from __future__ import annotations

from .rules import INTERVENTIONS, INTERVENTION_BUCKETS, INTERVENTION_CONDITION, INTERVENTION_SCOPE, INSTRUCTION


def assess(scopes: list[dict]) -> list[dict]:
    """Return every match and one first-priority action for each supplied scope.

    Each boolean bucket is the result of one condition in SUPERVISOR §3. Collectors
    own how raw readings become these buckets; this evaluator owns rule order/scope.
    """
    seen: set[str] = set()
    result = []
    for entry in scopes:
        scope_id, scope, buckets = entry["id"], entry["scope"], entry["buckets"]
        if not isinstance(scope_id, str) or not scope_id or scope_id in seen:
            raise ValueError(f"intervention scope id must be unique and non-empty: {scope_id!r}")
        seen.add(scope_id)
        if scope not in {"item", "effort"}:
            raise ValueError(f"unknown intervention scope {scope!r}")
        if set(buckets) != set(INTERVENTION_BUCKETS) or any(type(v) is not bool for v in buckets.values()):
            raise ValueError(f"{scope_id}: buckets must contain every registered boolean condition")
        matches = [rule for rule in INTERVENTIONS
                   if INTERVENTION_SCOPE[rule] == scope and buckets[INTERVENTION_CONDITION[rule]]]
        selected = matches[0] if matches else None
        result.append({
            "id": scope_id,
            "scope": scope,
            "buckets": [[INTERVENTION_CONDITION[rule], buckets[INTERVENTION_CONDITION[rule]]]
                        for rule in INTERVENTIONS],
            "matches": matches,
            "selected": selected,
            "action": INSTRUCTION[selected] if selected else None,
        })
    return result


def owner_direction(w: dict, definition: dict) -> str:
    """Translate the model's chosen move into an owner request. Never infer closure or authorize work."""
    step = w["next"]
    move = step["move"]
    if not move:
        return ""
    if move == "measure" and (step.get("stopped_by") or {}).get("metric") == "check":
        finish = set(definition.get("finish", {}).get("checks", []))
        cells = [c for c in (w.get("progress") or {}).get("cells", [])
                 if c["check"] in finish and c["state"] == "unrun"]
        if cells:
            cell = next((c for c in cells if c["route"] != "manual"), cells[0])
            recent = w["moves"]["recent"]
            repeats = sum(row["did"] == "measure" for row in recent)
            redirect = (f"{repeats} recent measurement moves still leave unrun targets. "
                        "Inspect the last receipt and repair where evidence stops reaching the model. "
                        if repeats >= 2 else "")
            action = ("Bind a reproducible source or cite independently checkable evidence"
                      if cell["route"] == "manual" else "Run the bound check and inspect its source")
            return (f"{redirect}{action} for {cell['check']} on {cell['target']}. "
                    "Prove the result reaches status, then cover the remaining targets.")
    if move == "push" and w["pace"]["behind"]:
        return ("Recover the missed pace. Name the constraint and remove it while advancing the whole "
                "deliverable. Show the before and after against the same gate.")
    return {
        "measure": "Restore the missing reading from its source and test detection with a known fault.",
        "fix": "Reproduce the failure, repair its cause and replay the failing case alongside a passing control.",
        "clean": "Remove the recurring cost at its source. Replay the affected workflow and measure the saving.",
        "cheapen": "Compare routes on the same workload. Show cost and latency with quality held constant.",
        "route": "Stop repeating the flat approach. Test a different hypothesis against the retained best "
                 "on the same cases. Report the result even if the incumbent wins.",
        "push": "Keep going through the next independently verifiable outcome. Show the changed result.",
        "raise-bar": "Preserve the accepted baseline and demonstrate where it fails the new independent bar.",
        "prove": "Include reproducible evidence and the strongest counterexample in the closure packet.",
        "watch": "Report any regression with a replay. Leave a holding result undisturbed.",
    }.get(move, "")
