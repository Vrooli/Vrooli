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
