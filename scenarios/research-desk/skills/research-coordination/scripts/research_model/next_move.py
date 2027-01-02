"""The next move (MODEL.md, The next move): finish state, first holding rung, what stopped it and why."""

from .context import rule
from .quantities import num, pk, q
from .rules import KINDS, MOVE_RUNG, PUSH_LABEL

RUNG_MOVE = {rung: move for move, rung in MOVE_RUNG.items() if rung < 6}  # rung 6: push, or raise-bar once met


def conditions(r: dict, readings: dict, m: dict, failures: list[int], sound: dict, pairs: list, moved: list[bool],
               is_critic: bool) -> list[bool]:
    return [
        any(readings[k]["required"] and readings[k]["state"] != "known" for k in KINDS) or (is_critic and not m.get("calibrated", True)),
        sum(failures) >= r["fail_max"] or m.get("regression", False) or bool(m["guard_failing"]) or bool(m["self_blockers"]),
        sound["share"] is not None and sound["hours"] > 0 and sound["interest_h"] > q(r["interest_share"]) * sound["hours"],
        any(v > lim * q(r["cost_ratio"]) for v, lim, _ in pairs),
        pk.stalled(moved, r["flat_tries"]),
    ]


def first_rung(conds: list[bool]) -> int:
    # rung 6 always holds
    return next((i + 1 for i, c in enumerate(conds) if c), 6)


def rung_move(rung: int, m: dict) -> str:
    return RUNG_MOVE.get(rung) or ("raise-bar" if m.get("bar_met") else "push")


def stopped_by(rung, readings, conds, m, pairs, failures, sound, is_critic) -> dict | None:
    if rung == 1:
        if is_critic and not m.get("calibrated", True):  # an uncalibrated critic is why the measure is unknown
            return {"reading": "good", "metric": "calibration", "state": "uncalibrated"}
        bad = next((k for k in KINDS if readings[k]["required"] and readings[k]["state"] != "known"), None)
        if bad:
            return {"reading": bad, "metric": readings[bad]["metric"], "state": readings[bad]["state"]}
        return {"reading": "good", "metric": "definition", "state": "undefined"}
    if rung == 2:
        if m.get("regression") or m["guard_failing"]:
            return {"reading": "sound", "metric": "check", "value": None}
        if m["self_blockers"]:
            return {"reading": "sound", "metric": "blocked_by", "value": m["self_blockers"][0]["what"]}
        return {"reading": "sound", "metric": "failure", "value": sum(failures)}
    if rung == 3:
        return {"reading": "sound", "metric": "interest_h", "value": num(sound["share"])}
    if rung == 4:
        over = [name for v, lim, name in pairs if v > lim]
        return {"reading": "fast" if over and over[0] in ("hours_per_unit", "loop_h") else "cheap", "metric": over[0] if over else None}
    if rung == 5:
        return {"reading": "good", "metric": m["metric"], "value": None}
    return None


def why(ws: dict, rung, move, stopped, m: dict) -> str:
    closure = m.get("closure") or {}
    if move is None:
        if closure.get("decision"):
            return f"No move: the operator decided {closure['decision']['choice']} on the proof packet."
        if m["decided"] != ws["state"]:
            return "No move: the topic is retired."
        ending = {"landed": "landed.", "handed-over": "handed over.", "retired": "retired.", "declined": "declined."}
        return "No move: the workstream is " + ending.get(ws["state"], "finished.")
    packet = closure.get("packet") or {}
    if packet.get("complete") and packet.get("fresh") and packet.get("gates_pass") and not closure.get("decision"):
        return "The proof packet is current and its finish checks pass; reconcile the workstream landing state before claiming it landed."
    if closure.get("state") == "asking":
        return ("The proof packet is current and all finish checks pass; settle its disposition, then record the workstream landing if accepted."
                if move == "prove" else "The proof packet is current; watch for a regression while its disposition is pending.")
    if move == "prove":
        return f"Closure: {closure['entry']['why']}. Build the proof packet: model.py prove --ws {ws['id']}."
    if move == "watch":
        return "The finish line holds; watch for a regression."
    if rung == 1:
        if stopped["metric"] == "interest_h":
            return (f"Retry time is {stopped['state']}. Continue useful work under /root/{ws['id'].lower()}_owner "
                    "and refresh model status after tool results. If execution records are unavailable, "
                    "report the measurement gap and continue other work. Do not wait for settlement.")
        if stopped["metric"] == "calibration":
            return f"The critic {m['judge']['critic'] or '(none)'} is not calibrated: {m['judge']['needs']}."
        if ws["shape"] == "reach" and stopped["metric"] == "check" and stopped["state"] == "unknown":
            finish = set(ws["finish"]["checks"])
            cells = [c for c in m["progress"]["cells"] if c["check"] in finish and c["state"] == "unrun"]
            if cells:
                runnable = [c for c in cells if c["route"] != "manual"]
                first = (runnable or cells)[0]
                label = f"{first['check']} on {first['target']}"
                if runnable:
                    return (f"No finish check result is recorded. Start with {label} using model_checks.py run "
                            f"({len(runnable)} of {len(cells)} unrun targets have a command or results source).")
                return (f"No finish check result is recorded. Bind or cite evidence for {label} first. "
                        f"None of the {len(cells)} unrun targets has a command or results source.")
        return f"The required {stopped['reading']} reading ({stopped['metric']}) is {stopped['state']}."
    if rung == 2:
        if stopped["metric"] == "check":
            failing = m["guard_failing"]
            return (f"The guard check {failing[0]['check']} fails on {failing[0]['target']}." if failing
                    else "A check that passed now fails.")
        if stopped["metric"] == "blocked_by":
            return f"The workstream is blocked by its own work: {stopped['value']}."
        return f"{stopped['value']} of the last {rule(ws)['fail_window']} runs failed."
    if rung == 3:
        return f"Debt interest is {stopped['value']:.0%} of the last 7 days' hours, above the {rule(ws)['interest_share']:.0%} limit."
    if rung == 4:
        if (stopped["metric"] or "").startswith("total "):
            return f"Over the topic spend cap: the topic's {stopped['metric']} is above its cap."
        return f"The {stopped['metric']} reading is above its limit."
    if rung == 5:
        return f"The last {rule(ws)['flat_tries']} attempts brought no gain in the measure."
    if move == "raise-bar":
        return "The bar is met: freeze the next reference tier, chosen by someone other than the maker."
    if ws["shape"] == "answer" and m.get("next_input"):
        return f"Measure the input with the largest swing: {m['next_input']}."
    return f"Nothing blocks: {PUSH_LABEL[ws['shape']]}."


def finish_state(ws: dict, m: dict) -> str:
    # a terminal decided state is the operator's; otherwise each shape's finish line
    if m["decided"] == "landed":
        return "finished"
    if m["decided"] == "handed-over":
        return "handed-over"
    if m["decided"] in ("retired", "declined"):
        return "n/a"
    shape = ws["shape"]
    if shape == "reach":
        if m["regression"] or not m["all_finish_pass"]:
            return "open"
        return "watching" if m["was_finished"] else "finished"
    if shape == "answer":
        return "finished" if m["done"] else "open"
    if shape == "run":  # handed over only by the operator's decide (closure.py)
        return "finished" if m["done"] else "open"
    if shape == "checklist":
        return "finished" if m["done"] else "open"
    return "open"


def finish_why(ws: dict, m: dict, finish: str) -> str:
    if m["decided"] in ("landed", "handed-over"):
        decided = (m.get("closure") or {}).get("decision")
        return ("landed before the model" if m["decided"] == "landed" and not decided
                else f"{m['decided']} by the operator's decision")
    if finish == "n/a":
        return "topic retired" if m["decided"] != ws["state"] else ws["state"]
    if finish == "finished" and ws["shape"] == "reach":
        return "every finish check passes on every target"
    if finish == "watching":
        return "finished earlier; every finish check still passes"
    if finish == "finished" and ws["shape"] == "answer":
        return "; ".join(f"{b['block']}: " + ("the leading option cannot be overtaken" if b["separated"]
                         else "every input that could change the answer is measured") for b in m["progress"]["blocks"])
    if finish == "finished" and ws["shape"] == "run":
        return f"held inside the band for {m['progress']['in_band_periods']} periods"
    if finish == "finished" and ws["shape"] == "checklist":
        return "every item is terminal and every phase gate passes"
    return "climb has no finish line; the bar rises" if ws["shape"] == "climb" else "the finish line is not reached"
