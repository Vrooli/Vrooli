#!/usr/bin/env python3
"""Certify a research model status (or a window plan) with the pinned Lean checker.

Usage: model_verify.py <summary.json> [--proof-output PATH]

The checker is verification/Research.lean's modules joined in import order over the plan kernel; the witness
(below) replays the summary as a `Snapshot` that `certificateValid` must decide true. The receipt
binds checker, kernel, witness and summary by SHA-256; a refusal or a missing toolchain is never verified.
Exit 0 verified, 1 refused, 3 unverified (Lean did not run).
"""

import argparse
import json
import re
import sys
from fractions import Fraction
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from research_model import rules  # noqa: E402
from research_model.item_graph import ranked_items  # noqa: E402
from research_model.quantities import pk, runner, tool_path  # noqa: E402

VerificationError, VerificationUnavailable = runner.VerificationError, runner.VerificationUnavailable
VERIFICATION = Path(__file__).resolve().parent.parent / "verification"
SOURCE = VERIFICATION / "Research.lean"  # the root: imports every module
MODULES = VERIFICATION / "Research"
KERNEL = tool_path("plan-kernel/Kernel.lean")
IMPORT = re.compile(r"^import (\w+)[ \t]*\n", re.MULTILINE)
THEOREMS = ("PlanKernel.staleIsUnknown", "ruleTotalFirstRung", "moveAtRung", "unknownRequiredMeansMeasure",
            "noRuleWaitsOnOperator", "unpublishableNeverReady", "reachAllPassFinishes", "answerSeparatedFinishes",
            "PlanKernel.unknownPropagates", "PlanKernel.currenciesNeverAdd", "planFitsWindow", "planAtMostOwners",
            "urgentNeverPassedOver", "PlanKernel.behindNeedsBothDays", "PlanKernel.projectValid",
            "PlanKernel.needTotal", "PlanKernel.unknownNeedsMeasure", "PlanKernel.guessNeverActs",
            "PlanKernel.beyondClass", "PlanKernel.beyondNeverPushed", "tierNeverDrops", "frozenTierAcquired",
            "overrideHasReason", "itemStateTotal", "depsAcyclicSound", "interventionPriorityOrder", "interventionTotal",
            "interventionCertificateTotal", "itemSetNeverShrinksSound", "dropAndSplitHaveReasonsSound",
            "doneNeedsIndependentVerifySound", "dispatchBoundedSound", "unknownNeverActsSound",
            "terminalNeedsOperator", "askingNeverIdles", "continueResets", "freshAsking", "staleReentersProving",
            "anchorsGateGood", "operatorOutranks", "vetoUncalibrates", "readyImpliesLowerBound", "raiseIsHarder",
            "vetoNeverReady")
BOUNDARY = ("Each workstream's reading states and requiredness, critic calibration and its basis (the operator's "
            "absolute pairs, then anchors, never seeded defects alone for a good critic), bar verdict (the Wilson lower bound), "
            "finish state, "
            "rung, move and pace (the plan kernel's projection, basis, behind and need) are re-derived from the "
            "summarised facts; recipe totals keep each currency apart "
            "and stay unknown with any unknown part; plans rank behind, then at risk, then MODEL order and give whole "
            "owner shares, min(remaining, window / owners), to at most `owners` of them; every frozen reference tier stays frozen with its items, so no lane's bar drops, and has a local copy of every item; "
            "a tier frozen since the previous status raises a lane's bar only with the best kept version's recorded "
            "failing comparisons against it; every frozen anchor stays and has a local copy; vetoes and ratings the "
            "operator recorded are in the calibration facts; "
            "explicit item graphs have unique ids, a complete topological index and existing dependencies ranked earlier; "
            "each intervention is item or effort scoped, carries a complete condition vector, and replays its ordered matches, first selected rule, and generated action text; "
            "every override carries a reason; item history cannot lose live items without a drop event and drop/split reasons, done items require another verifier, a hashed submission and post-submit proof rerun, and dispatches obey the cap/ready/quota bound while unknown quota, route or age and shared scope paths stop action. Whether a "
            "reading is true, and the facts model.py extracts from readings (latest values, ages, page "
            "citations, cells that passed before), are outside the proof, as are the local copies of reference items "
            "and corpora and each corpus's age.")


def modules() -> list[Path]:
    files = {p.stem: p for p in MODULES.glob("*.lean")}
    order: list[Path] = []

    def visit(name: str, path: tuple[str, ...]) -> None:
        if name == KERNEL.stem or files.get(name) in order:
            return
        if name not in files:
            raise VerificationError(f"{path[-1] if path else 'Research'}.lean imports unknown module {name}")
        if name in path:
            raise VerificationError(f"import cycle: {' -> '.join(path + (name,))}")
        for dep in IMPORT.findall(files[name].read_text(encoding="utf-8")):
            visit(dep, path + (name,))
        order.append(files[name])

    roots = IMPORT.findall(SOURCE.read_text(encoding="utf-8"))
    for name in roots:
        visit(name, ())
    if missing := sorted(set(files) - set(roots)):
        raise VerificationError(f"Research.lean does not import {', '.join(missing)}")
    return order


def checker() -> bytes:
    # The same source serves as a compiled module and the prefix of the standalone replay.
    body = [IMPORT.sub("", SOURCE.read_text(encoding="utf-8"))]
    body += [IMPORT.sub("", path.read_text(encoding="utf-8")) for path in modules()]
    return (f"import {KERNEL.stem}\n" + "\n".join(body)).encode()


RSTATES = ("known", "unknown", "stale")  # PlanKernel.RState


def _str(text) -> str:
    if not isinstance(text, str) or any(ord(c) < 32 for c in text):
        raise VerificationError(f"expected printable text, got {text!r}")
    return '"' + text.replace("\\", "\\\\").replace('"', '\\"') + '"'


def _rat(value) -> str:
    q = Fraction(value)
    return f"(mkRat ({q.numerator}) {q.denominator})"


def _opt(render):
    return lambda value: "none" if value is None else f"(some {render(value)})"


def _bool(value) -> str:
    if type(value) is not bool:
        raise VerificationError(f"expected a boolean, got {value!r}")
    return "true" if value else "false"


def _nat(value) -> str:
    if type(value) is not int or value < 0:
        raise VerificationError(f"expected a natural number, got {value!r}")
    return str(value)


def _enum(vocabulary: str):
    return lambda value: "." + rules.LEAN[vocabulary][value]


def _kernel(values: tuple):
    def out(value) -> str:
        if value not in values:
            raise VerificationError(f"expected one of {values}, got {value!r}")
        return "." + value
    return out


def _estimate(render):
    """beyond, unknown (a null value) or known."""
    def out(pair) -> str:
        value, beyond = pair
        if _bool(beyond) == "true" and value is not None:
            raise VerificationError(f"a projection beyond the horizon carries no value, got {value!r}")
        return ".beyond" if beyond else ".unknown" if value is None else f"(.known {render(value)})"
    return out


def _list(render):
    return lambda items: "[" + ", ".join(render(x) for x in items) + "]"


def _pair(render_a, render_b):
    return lambda p: f"({render_a(p[0])}, {render_b(p[1])})"


def _rating(row):
    # Old summaries omitted scales and carried only a number on references and anchors.
    if not isinstance(row, list):
        row = ["", row]
    version, score, scale = [*row, "unstated"] if len(row) == 2 else row
    return f"({_str(version)}, {_rat(score)}, {_str(scale)})"


def _record(**fields):
    """Each snake_case key becomes its camelCase field."""
    def camel(key: str) -> str:
        head, *rest = key.split("_")
        return head + "".join(r.title() for r in rest)
    return lambda x: "{ " + ", ".join(f"{camel(k)} := {render(x[k])}" for k, render in fields.items()) + " }"


_reading = _record(kind=_enum("kind"), has_value=_bool, age_seconds=_nat, limit_named=_bool, requires=_opt(_bool),
                   required=_bool, state=_kernel(RSTATES))
_checklist_item = _record(id=_str, state=_enum("item_state"))
_checklist_phase = _record(id=_str, gate_passed=_opt(_bool), items=_list(_checklist_item))
_calib = _record(operator=_list(_rating), critic=_list(_rating), refs=_list(_rating),
                 excepted=_list(_str), unpublishable=_list(_str), won_by=_list(_str), uncited_wins=_nat, seeded=_nat,
                 seeded_found=_nat, good=_bool, above=_list(_rating), below=_list(_rating))
_packet = _record(hash=_str, built_at=_nat, events_at_build=_nat, complete=_bool, gates_pass=_bool, asked_at=_opt(_nat))
_closure = _record(  # Closure (L7)
    target_met=_bool, ceiling=_bool, route_exhausted=_bool, cap_reached=_bool, before_until=_bool, packet=_opt(_packet),
    events_now=_nat, newest_at=_nat, decision=_opt(_record(
        hash=_str, choice=_enum("decide_choice"), decided_at=_nat, events_at_decide=_nat, newest_at_decide=_nat,
        has_target=_bool, packet=_packet, superseded=_bool)),
    was_terminal=_bool, now=_nat, ask_days=_nat, push_share=_rat, claimed=_opt(_enum("closure")),
    claimed_share=_opt(_rat), claimed_defaulted=_bool)


_ws_row = _record(
    id=_str, shape=_enum("shape"), decided=_enum("decided"), stale_days=_nat, readings=_list(_reading),
    is_critic=_bool, calib=_calib,
    works=_list(_record(candidate=_opt(_str), wins=_rat, comparisons=_nat, critical=_nat)), target=_rat,
    tier=_opt(_nat), target_tier=_opt(_nat),  # Climb (L6)
    cells=_list(_record(in_finish=_bool, now=_opt(_bool), ever_passed=_bool)), was_finished=_bool,
    answers=_list(_record(higher_better=_bool, options=_list(_opt(_pair(_rat, _rat))), swings=_list(_bool))),
    run=_record(periods=_list(_opt(_rat)), low=_rat, high=_rat, hold=_nat),
    checklist=_list(_checklist_phase),
    rungs=_record(failures=_list(_nat), fail_max=_nat, interest=_opt(_rat), hours=_opt(_rat), share=_rat,
                  limits=_list(_pair(_rat, _rat)), ratio=_rat, flat=_list(_bool), flat_tries=_nat, self_blocked=_bool),
    pace=_record(low=_opt(_rat), high=_opt(_rat), per_week=_opt(_rat), rate=_opt(_rat), remaining=_opt(_rat),
                 now_day=_nat, range=_estimate(_record(earliest=_nat, expected=_nat, latest=_nat)), needed=_opt(_nat),
                 behind=_opt(_bool), basis=_kernel(pk.BASIS), need=_kernel(pk.NEEDS)),
    # Items (L5), Operator (L6), Closure (L7): one renderer line each for their WsRow field
    closure=lambda c: "{}" if c is None else _closure(c),  # Closure (L7); an older summary has none
    operator=_record(vetoed=_list(_str), rated=_list(_str)),  # Operator (L6)
    claimed_calibrated=_bool, claimed_basis=_opt(_enum("calibration_basis")), claimed_bar_met=_bool, claimed_finish=_enum("finish"), claimed_rung=_opt(_nat),
    claimed_move=_opt(_enum("move")))


def _ws(w) -> str:
    pace = {**w["pace"], "range": (w["pace"]["range"], w["pace"]["beyond_horizon"])}
    return _ws_row({"checklist": [], "closure": None, "tier": None, "target_tier": None,
                    "operator": {"vetoed": [], "rated": []}, "claimed_basis": None, **w, "pace": pace, **{f"claimed_{k}": v for k, v in w["claimed"].items()}})


_recipe = _record(deliverable=_str, currency=_str, base=_opt(_rat), total=_opt(_rat),
                  parts=_list(_record(units=_opt(_rat), cost=_opt(_rat), tries=_opt(_rat))))
_plan_row = _record(id=_str, projected=_estimate(_nat), needed=_opt(_nat), position=_nat, topic=_nat, remaining=_nat,
                    alloc=_nat)
_kept_tier = _record(lane=_str, tier=_nat, items=_list(_str))
_tier = _record(lane=_str, tier=_nat, items=_list(_str), unacquired=_list(_str))
_anchor = _record(id=_str, lane=_str, above=_bool, acquired=_bool)
_raise = _record(lane=_str, tier=_nat, wins=_rat, comparisons=_nat, bar=_rat)
_move = _record(said=_enum("move"), did=_enum("move"), reason_length=_nat)
_item_graph_row = _record(id=_str, deps=_list(_str), topological_index=_nat)
_intervention_fact_record = _record(id=_str, scope=_enum("scope"),
                                    buckets=_list(_pair(_enum("intervention_condition"), _bool)),
                                    matched_rules=_list(_enum("intervention")),
                                    selected=_opt(_enum("intervention")), action=_opt(_str))
_intervention_fact = lambda fact: _intervention_fact_record({**fact, "matched_rules": fact["matches"]})
_ITEM_EVENTS = {name: "." + name for name in
                ("claim", "submit", "release", "block", "verifyPass", "verifyFail", "unblock", "drop", "split")}
_item_event = lambda value: _ITEM_EVENTS[value]
_item_history = _record(id=_str, was_live=_bool, is_present=_bool, events=_list(_item_event),
                        reason_length=_nat)
_verification = _record(id=_str, is_done=_bool, claimer=_str, verifier=_str, evidence_hash_present=_bool,
                        submitted_at=_opt(_nat), verified_at=_opt(_nat), proof_rerun_at=_opt(_nat))
_dispatch = _record(id=_str, cap=_nat, ready=_nat, quota_slots=_opt(_nat), quota_known=_bool,
                     route_known=_bool, age_known=_bool, shared_scope_path=_bool, dispatched=_nat)


def _item_graph(items: list[dict]) -> str:
    return _rows(_item_graph_row, ranked_items(items))


def _plan(p) -> str:
    return _plan_row({**p, "topic": p["topic_ix"], "projected": (p["projected"], p["beyond_horizon"])})


def _rows(render, rows: list) -> str:
    return "[\n    " + ",\n    ".join(render(r) for r in rows) + "]"


# The Snapshot's fields, one marked line per module: (Lean field, summary key, renderer)
SNAPSHOT = (
    ("previousTiers", "previous_tiers", _list(_kept_tier)),  # Tiers
    ("tiers", "tiers", _list(_tier)),  # Tiers
    ("previousAnchors", "previous_anchors", _list(_anchor)),  # Climb (L6)
    ("anchors", "anchors", _list(_anchor)),  # Climb (L6)
    ("raises", "raises", _list(_raise)),  # Climb (L6)
    ("rows", "workstreams", lambda rows: _rows(_ws, rows)),  # Workstream
    ("recipes", "recipes", lambda rows: _rows(_recipe, rows)),  # Money
    ("today", "today", _nat),  # Plan
    ("window", "window", _nat),  # Plan
    ("owners", "owners", _nat),  # Plan
    ("plan", "plan", _list(_plan)),  # Plan
    ("moves", "moves", _list(_move)),  # Moves
    ("itemGraph", "items", _item_graph),  # Items (L5)
    ("interventions", "interventions", _list(_intervention_fact)),  # Interventions (L5)
    ("itemHistory", "item_history", _list(_item_history)),  # Supervisor (SUP-17)
    ("verifications", "verifications", _list(_verification)),  # Supervisor (SUP-18)
    ("dispatches", "dispatches", _list(_dispatch)),  # Supervisor (SUP-19)
)


def witness(summary: dict) -> str:
    try:
        values = {"previous_anchors": [], "anchors": [], "raises": [], **summary, "items": summary.get("items", []),
                  "interventions": summary.get("interventions", []),
                  "item_history": summary.get("item_history", []),
                  "verifications": summary.get("verifications", []),
                  "dispatches": summary.get("dispatches", [])}
        fields = ",\n  ".join(f"{field} := {render(values[key])}" for field, key, render in SNAPSHOT)
        audits = "\n".join(f"#print axioms {name}" for name in THEOREMS)
        return f"""
namespace ResearchModel

set_option maxRecDepth 8192
set_option maxHeartbeats 4000000

def captured : Snapshot := {{
  {fields} }}

#eval (certificateFailures captured).forM (fun s => IO.println ("FAIL " ++ s))

theorem checkedStatus : certificateValid captured = true := by
  decide +kernel

#print axioms checkedStatus
{audits}

end ResearchModel
"""
    except (KeyError, TypeError, ValueError, ZeroDivisionError) as exc:
        raise VerificationError(f"invalid status summary ({exc!r})") from exc


def _failing(stdout: str) -> list[str]:
    return [line[5:] for line in stdout.splitlines() if line.startswith("FAIL ")]


def summary_bytes(summary: dict) -> bytes:
    return json.dumps({**summary, "items": summary.get("items", []),
                       "interventions": summary.get("interventions", []),
                       "item_history": summary.get("item_history", []),
                       "verifications": summary.get("verifications", []),
                       "dispatches": summary.get("dispatches", [])},
                      sort_keys=True, separators=(",", ":")).encode()


def attest(summary: dict, *, proof_output: Path | None = None) -> dict:
    summary = {**summary, "items": summary.get("items", []),
               "interventions": summary.get("interventions", []),
               "item_history": summary.get("item_history", []),
               "verifications": summary.get("verifications", []),
               "dispatches": summary.get("dispatches", [])}
    source = checker()
    proof = source + witness(summary).encode()
    run = runner.run(proof, len(THEOREMS) + 1, refused="Lean refused the status certificate", timeout=300,
                     retries=0, failing=_failing, proof_output=proof_output, imports=[KERNEL], checker=source)
    version, audit = run
    return {"status": "verified", "lean": version, "checker_sha256": runner.sha(source),
            "kernel_sha256": run.imports[KERNEL.name], "proof_sha256": runner.sha(proof),
            "summary_sha256": runner.sha(summary_bytes(summary)), "axiom_audit": audit, "theorems": list(THEOREMS),
            "checked": {"workstreams": len(summary["workstreams"]), "recipe_rows": len(summary["recipes"]),
                        "plan_rows": len(summary["plan"]), "moves": len(summary["moves"]),
                        "items": len(summary["items"]), "intervention_scopes": len(summary["interventions"]),
                        "item_history": len(summary["item_history"]), "verifications": len(summary["verifications"]),
                        "dispatches": len(summary["dispatches"])},
            "boundary": BOUNDARY}


def receipt(summary: dict) -> dict:
    try:
        return attest(summary)
    except VerificationUnavailable as exc:
        return {"status": "unverified", "reason": str(exc), "summary_sha256": runner.sha(summary_bytes(summary))}
    except VerificationError as exc:
        return {"status": "refused", "reason": exc.reason, "failing": exc.failing,
                "diagnostics": exc.diagnostics, "summary_sha256": runner.sha(summary_bytes(summary))}


def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("summary", type=Path)
    ap.add_argument("--proof-output", type=Path)
    args = ap.parse_args(argv)
    try:
        result = attest(json.loads(args.summary.read_text(encoding="utf-8")), proof_output=args.proof_output)
    except VerificationUnavailable as exc:
        print(json.dumps({"status": "unverified", "reason": str(exc)}, indent=2))
        return 3
    except (VerificationError, OSError, json.JSONDecodeError) as exc:
        print(json.dumps({"status": "refused", "reason": getattr(exc, "reason", str(exc)),
                          "failing": getattr(exc, "failing", [])}, indent=2))
        return 1
    print(json.dumps(result, indent=2))
    return 0


if __name__ == "__main__":
    sys.exit(main())
