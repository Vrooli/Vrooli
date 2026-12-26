#!/usr/bin/env python3
"""Certify the current supervision selector over all finite recommendation inputs."""

from __future__ import annotations

import argparse
from itertools import product
import json
from pathlib import Path
import sys
from types import ModuleType

SCRIPTS = Path(__file__).resolve().parent
sys.dont_write_bytecode = True
sys.path.insert(0, str(SCRIPTS))
from model_verify import runner  # noqa: E402

CHECKER = SCRIPTS.parent / "verification" / "Supervision.lean"
SELECTOR = SCRIPTS / "supervision_policy.py"
INPUTS = {
    "runtime": ("failed", "healthy", "unknown"),
    "objective": ("met", "below", "unknown"),
    "ambitious": ("yes", "no", "unknown"),
    "trustworthy": (False, True),
    "proof_due": (False, True),
    "can_optimize": (False, True),
    "can_calibrate": (False, True),
    "prior_bounded_probe": (False, True),
}
MODES = ("recover", "monitor", "optimize", "calibrate")
TRIGGERS = (
    "confirmed_execution_failure", "verified_target", "credible_proof_due",
    "target_or_ambition_gap", "bounded_ambition_probe", "bounded_probe_already_used",
    "resolve_decision_uncertainty",
)
THEOREMS = (
    "recommendationCertificate",
    "Supervision.recoverIffConfirmedFailure",
    "Supervision.monitorRequiresCurrentSupport",
    "Supervision.credibleDueProofPreservesMonitor",
    "Supervision.knownLowAmbitionNeverMonitors",
    "Supervision.repeatedProbeCalibrates",
    "Supervision.TimeAuthorization.authorizedFitsAllocation",
    "Supervision.TimeAuthorization.continuationNeedsProgressAndOnPace",
    "Supervision.TimeAuthorization.continuationNeedsTrustedEvidenceAndOnPace",
    "Supervision.TimeAuthorization.discriminatorRequiresOptimize",
    "Supervision.TimeAuthorization.discriminatorBasedOptimizeContinuationIsAuthorized",
    "Supervision.TimeAuthorization.discriminatorForOtherModesIsRefused",
    "Supervision.TimeAuthorization.absentAllocationAllowsOnlyUnusedFallback",
    "Supervision.TimeAuthorization.missingObservationDenies",
    "Supervision.TimeAuthorization.missingParentBoundDenies",
    "Supervision.TimeAuthorization.missingFallbackAllowanceDenies",
    "Supervision.TimeAuthorization.capExhaustionIsRefused",
    "Supervision.TimeAuthorization.laterSameModeFallbackRenewalIsRefused",
    "Supervision.TimeAuthorization.causeSwitchStillExhaustsGoalModeCap",
    "Supervision.TimeAuthorization.earlierEvidenceExpiryBoundsWindow",
    "Supervision.TimeAuthorization.fallbackCannotRenew",
    "Supervision.TimeAuthorization.unknownPaceCannotContinue",
    "Supervision.TimeAuthorization.parentAllowanceCanBoundWindow",
    "Supervision.TimeAuthorization.invalidPriorHistoryIsRefused",
    "Supervision.TimeAuthorization.fallbackMustEndBeforeAllowance",
    "Supervision.TimeAuthorization.historyAggregationBindsGoalAndMode",
    "Supervision.TimeAuthorization.allTimeCanariesValid",
)


def observations():
    return (dict(zip(INPUTS, values)) for values in product(*INPUTS.values()))


def render(evidence, result):
    mode, trigger, can_act = result
    if mode not in MODES or trigger not in TRIGGERS or type(can_act) is not bool:
        raise runner.VerificationError(f"invalid selector result: {result!r}")
    fields = ", ".join(f".{value}" if isinstance(value, str) else str(value).lower()
                       for value in evidence.values())
    return f"  (⟨{fields}⟩, ⟨.{mode}, .{trigger}, {str(can_act).lower()}⟩)"


def attest(proof_output=None, *, selector_path=SELECTOR):
    selector_source = selector_path.read_bytes()
    selector = ModuleType("certified_supervision_policy")
    exec(compile(selector_source, str(selector_path), "exec"), selector.__dict__)
    results = [render(e, selector.recommend(**e)) for e in observations()]
    checker = CHECKER.read_bytes()
    witness = ("\nopen Supervision\n"
               "set_option maxRecDepth 10000\n"
               "set_option maxHeartbeats 0\n"
               "def observedResults : List (Evidence × Decision) := [\n" + ",\n".join(results) + "\n]\n"
               '#eval for (i, e, d) in (failures observedResults).take 8 do\n'
               '  IO.println (s!"failed row {i}: {repr e} => {repr d}".replace "\\n" " ")\n'
               "theorem recommendationCertificate : certificateValid observedResults = true := by\n"
               "  decide +kernel\n" +
               "".join(f"#print axioms {name}\n" for name in THEOREMS)).encode()
    lean, audit = runner.run(
        checker + witness, len(THEOREMS), refused="Lean refused supervision recommendations",
        failing=lambda stdout: [line for line in stdout.splitlines() if line.startswith("failed row ")],
        proof_output=proof_output,
    )
    return {
        "status": "verified",
        "lean": lean,
        "inputs": len(results),
        "selector_sha256": runner.sha(selector_source),
        "checker_sha256": runner.sha(checker),
        "witness_sha256": runner.sha(witness),
        "axiom_audit": audit,
        "time_canaries": [
            "cap exhaustion", "same-mode fallback renewal", "cause-switch cumulative allocation",
            "earlier evidence expiry", "fallback refusal", "unknown pace",
            "parent allowance fallback", "invalid prior history", "strict fallback allowance end",
            "goal/mode history binding", "Optimize discriminator continuation", "non-Optimize discriminator refusal",
        ],
        "boundary": "Recommendation mode, trigger, and actionability over finite projected inputs, "
                    "including whether a bounded ambition probe was already used; and finite time "
                    "authorization against trusted supplied inputs: manager-owned STATE.md Next review and "
                    "Allowance end, with Next review verified no later than Last sweep plus the existing "
                    "one-hour schedule; allocation values and source hashes, verified evidence and model "
                    "pace/progress receipts, structured Optimize decision discriminators, and imported history. "
                    "Lean proves interval arithmetic, history goal/mode selection, and the supplied eligibility "
                    "predicate: continuations require measured on-pace, Optimize requires exactly one of a "
                    "progress receipt or discriminator, and discriminators are invalid for other modes. "
                    "The boolean discriminator is a trusted semantic input; Lean does not prove that its source "
                    "contract, gate, target, or pass/fail/unknown outcomes were validated. Runtime must verify "
                    "source hashes and receipts and validate positive history intervals and goal/mode binding. "
                    "Observation source truth and packet timestamps are outside this certificate.",
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--proof-output", type=Path)
    args = parser.parse_args()
    exit_code = 0
    try:
        receipt = attest(args.proof_output)
    except (runner.VerificationUnavailable, OSError) as exc:
        receipt, exit_code = {"status": "unavailable", "reason": str(exc)}, 3
    except runner.VerificationError as exc:
        receipt, exit_code = {"status": "refused", "reason": str(exc), "failing": exc.failing}, 1
    print(json.dumps(receipt, indent=2))
    return exit_code


if __name__ == "__main__":
    raise SystemExit(main())
