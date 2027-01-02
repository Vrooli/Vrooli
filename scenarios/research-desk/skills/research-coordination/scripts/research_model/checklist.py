"""Checklist-shape evaluation: phase gates and explicit item state."""

from .rules import ITEM_STATES, ITEM_STATE_TERMINAL


def measure(ctx, ws: dict, _readings: list[dict], _previous: dict | None) -> dict:
    phases = ws["checklist"]["phases"]
    status_phases = []
    lean_phases = []
    flat_items = []
    for phase in phases:
        items = [{"id": item["id"], "state": item["state"]} for item in phase["items"]]
        flat_items.extend(items)
        status_phases.append({"id": phase["id"], "gate_passed": phase["gate_passed"], "items": items,
                              "done": phase["gate_passed"] is True and all(ITEM_STATE_TERMINAL.get(i["state"], False)
                                                                             for i in items)})
        lean_phases.append({"id": phase["id"], "gate_passed": phase["gate_passed"],
                            "items": [{**item, "state": item["state"]} for item in items]})
    terminal = sum(ITEM_STATE_TERMINAL.get(item["state"], False) for item in flat_items)
    return {"measure": terminal, "unit": "items", "metric": "item", "as_of": None, "series": [],
            "attempts": [], "progress": {"phases": status_phases, "items": len(flat_items),
                                           "terminal": terminal, "states": list(ITEM_STATES)},
            "done": bool(status_phases) and all(p["done"] for p in status_phases),
            "next_input": None, "lean": {"checklist": lean_phases}, "remaining": len(flat_items) - terminal}
