"""Select a supervision mode from the direct subject's sourced observations."""

import argparse
from datetime import datetime, timedelta, timezone
import json
from pathlib import Path

MODES = ("optimize", "monitor", "recover", "calibrate")


def recommend(
    *, runtime, objective, trustworthy, ambitious, proof_due, can_optimize, can_calibrate,
    prior_bounded_probe=False,
):
    """Return a mode, its trigger and whether the proposed mode can do work now.

    Trustworthiness covers the evidence for the pending decision. A pending proof
    counts only when its observation is scheduled inside the current review horizon.
    A failed execution state requires a confirmed runtime or operation observation.
    """
    if type(prior_bounded_probe) is not bool:
        raise ValueError("prior_bounded_probe must be boolean")
    if runtime == "failed":
        decision = ("recover", "confirmed_execution_failure", True)
    elif runtime == "healthy" and trustworthy:
        if objective == "met" and ambitious == "yes":
            decision = ("monitor", "verified_target", True)
        elif proof_due and ambitious != "no":
            decision = ("monitor", "credible_proof_due", True)
        elif objective == "below" or ambitious == "no":
            decision = ("optimize", "target_or_ambition_gap", can_optimize)
        elif runtime == "healthy" and ambitious == "unknown" and can_optimize:
            decision = ("optimize", "bounded_ambition_probe", True)
        else:
            decision = ("calibrate", "resolve_decision_uncertainty", can_calibrate)
    elif runtime == "healthy" and ambitious == "unknown" and can_optimize:
        decision = ("optimize", "bounded_ambition_probe", True)
    else:
        decision = ("calibrate", "resolve_decision_uncertainty", can_calibrate)
    if prior_bounded_probe and decision[1] == "bounded_ambition_probe":
        return "calibrate", "bounded_probe_already_used", can_calibrate
    return decision


def timestamp(value):
    instant = datetime.fromisoformat(value)
    if instant.tzinfo is None:
        raise ValueError("timestamps require an explicit offset")
    return instant


def authorize_dwell(
    *, now, mode, allocation_seconds, elapsed_seconds, fallback_used,
    progress, pace_on_target, discriminator=False, evidence_deadline=None, next_observation=None,
    goal_deadline=None, parent_allowance=None, renewing=False,
):
    """Authorize one finite mode window against its goal-owned cumulative allocation.

    A missing allocation or missing progress/pace permits one already-bounded
    observation window. It never grants another same-mode window. Progress and
    measured pace can justify continuation only inside an explicit allocation.
    """
    if mode not in MODES:
        raise ValueError("unknown supervision mode")
    if (type(fallback_used) is not bool or type(renewing) is not bool or type(discriminator) is not bool
            or progress is not None and type(progress) is not bool):
        raise ValueError("fallback_used, renewing, discriminator and optional progress must be booleans")
    for name, value in (("allocation_seconds", allocation_seconds), ("elapsed_seconds", elapsed_seconds)):
        if value is not None and (type(value) is not int or value < 0):
            raise ValueError(f"{name} must be a nonnegative integer or unknown")
    deadlines = [value for value in (evidence_deadline, next_observation, goal_deadline, parent_allowance)
                 if value is not None]
    if any(value.tzinfo is None for value in deadlines):
        raise ValueError("dwell deadlines require explicit offsets")
    if next_observation is None or parent_allowance is None:
        return {"authorized": False, "reason": "missing_finite_observation_or_parent_deadline",
                "remaining_seconds": None, "review_by": None, "fallback_used": fallback_used}
    if next_observation <= now or parent_allowance <= now:
        return {"authorized": False, "reason": "observation_or_parent_deadline_expired",
                "remaining_seconds": None, "review_by": None, "fallback_used": fallback_used}
    if evidence_deadline is not None and evidence_deadline <= now:
        return {"authorized": False, "reason": "evidence_deadline_expired",
                "remaining_seconds": None, "review_by": None, "fallback_used": fallback_used}
    if goal_deadline is not None and goal_deadline <= now:
        return {"authorized": False, "reason": "goal_deadline_expired",
                "remaining_seconds": None, "review_by": None, "fallback_used": fallback_used}
    deadlines = [value for value in deadlines if value > now]
    if not deadlines:
        return {"authorized": False, "reason": "all_dwell_deadlines_expired",
                "remaining_seconds": 0 if allocation_seconds is not None else None,
                "review_by": None, "fallback_used": fallback_used}

    remaining = (allocation_seconds - (elapsed_seconds or 0)) if allocation_seconds is not None else None
    if remaining is not None and remaining <= 0:
        return {"authorized": False, "reason": "mode_allocation_exhausted", "remaining_seconds": 0,
                "review_by": None, "fallback_used": fallback_used}
    if renewing and (progress is False or pace_on_target is False):
        return {"authorized": False, "reason": "verified_progress_or_pace_failed",
                "remaining_seconds": remaining, "review_by": None, "fallback_used": fallback_used}
    if renewing and mode == "optimize" and pace_on_target is not True:
        return {"authorized": False, "reason": "current_measured_on_pace_status_required",
                "remaining_seconds": remaining, "review_by": None, "fallback_used": fallback_used}
    if renewing and mode == "optimize" and progress is not True and discriminator is not True:
        return {"authorized": False, "reason": "verified_progress_or_decision_discriminator_required",
                "remaining_seconds": remaining, "review_by": None, "fallback_used": fallback_used}
    measured_continuation = (progress is True or discriminator is True) and pace_on_target is True
    if not renewing and fallback_used and not measured_continuation:
        return {"authorized": False, "reason": "fallback_window_already_used",
                "remaining_seconds": remaining, "review_by": None, "fallback_used": True}
    if renewing and not measured_continuation:
        if fallback_used:
            return {"authorized": False, "reason": "fallback_window_already_used",
                    "remaining_seconds": remaining, "review_by": None, "fallback_used": True}
        fallback = True
    elif allocation_seconds is None:
        if fallback_used:
            return {"authorized": False, "reason": "mode_allocation_missing_after_fallback",
                    "remaining_seconds": None, "review_by": None, "fallback_used": True}
        fallback = True
    elif not renewing:
        # Entry may start from a target gap, but without both a verified effect
        # and measured pace its first finite window is the sole evidence window.
        fallback = not measured_continuation
    elif renewing and not measured_continuation:
        fallback = True
    else:
        fallback = False

    # Do not let a caller-supplied deadline extend the source-owned review
    # horizon. The output is the earliest finite evidence/goal/parent bound,
    # further shortened by remaining mode allocation.
    review_by = min(deadlines)
    if remaining is not None:
        review_by = min(review_by, now + timedelta(seconds=remaining))
    if review_by <= now:
        return {"authorized": False, "reason": "no_finite_dwell_window",
                "remaining_seconds": remaining, "review_by": None, "fallback_used": fallback_used}
    reason = ("single_evidence_window" if fallback else
              "allocated_discriminating_continuation" if discriminator and progress is not True else
              "allocated_progress_continuation")
    return {"authorized": True, "reason": reason,
            "remaining_seconds": remaining, "review_by": review_by,
            "fallback_used": fallback_used or fallback, "fallback_window": fallback}


def assess(packet, now, *, prior_bounded_probe=None):
    """Evaluate sourced observations at one instant, without refreshing their age."""
    review = timestamp(packet["review_by"])
    if review <= now:
        raise ValueError("review_by must be later than the assessment time")
    evidence = {}
    expiries = {}

    def read(key, allowed):
        observation = packet.get(key)
        if observation is None:
            evidence[key] = {"state": "missing"}
            return "unknown"
        observed_at = timestamp(observation["observed_at"])
        valid_until = timestamp(observation["valid_until"])
        value = observation["value"]
        source = observation["source"]
        if value not in allowed or not isinstance(source, str) or not source.strip():
            raise ValueError(f"{key} requires a supported value and an evidence reference")
        if valid_until <= observed_at:
            raise ValueError(f"{key} validity must end after observation")
        state = "future" if now < observed_at else "stale" if now >= valid_until else "current"
        evidence[key] = {
            "state": state, "source": source, "value": value,
            "observed_at": observed_at.isoformat(), "valid_until": valid_until.isoformat(),
        }
        if state == "current":
            expiries[key] = valid_until
        return value if state == "current" else "unknown"

    runtime = read("runtime", ("failed", "healthy", "unknown"))
    operation = read("operation", ("failed", "held", "available", "unknown"))
    objective = read("objective", ("met", "below", "unknown"))
    ambition = read("ambition", ("yes", "no", "unknown"))
    proof = read("proof", ("scheduled", "unknown"))
    proof_due = proof == "scheduled" and now < timestamp(packet["proof"]["due_at"]) <= review
    for key in ("can_optimize", "can_calibrate"):
        if type(packet[key]) is not bool:
            raise ValueError(f"{key} must be boolean")
    execution = "failed" if operation == "failed" else runtime
    prior_probe_exists = prior_bounded_probe is not None
    mode, trigger, can_act = recommend(
        runtime=execution, objective=objective, ambitious=ambition, proof_due=proof_due,
        trustworthy=objective != "unknown" or ambition == "no" or proof_due,
        can_optimize=packet["can_optimize"], can_calibrate=packet["can_calibrate"],
        prior_bounded_probe=prior_probe_exists,
    )
    repeated_probe = trigger == "bounded_probe_already_used"
    if trigger == "credible_proof_due":
        review = min(review, expiries["proof"], timestamp(packet["proof"]["due_at"]))
    if trigger == "verified_target":
        review = min(review, expiries["objective"], expiries["ambition"])
    if mode == "monitor":
        review = min(review, expiries["runtime"])
    elif trigger == "confirmed_execution_failure":
        # A recovery window cannot outlive the observation that proved the
        # failure. If both runtime and operation independently failed, keep
        # the earlier expiry as the recheck point.
        failed_expiries = [
            expiries[key] for key in ("runtime", "operation")
            if evidence.get(key, {}).get("value") == "failed" and key in expiries
        ]
        if failed_expiries:
            review = min(review, *failed_expiries)
    elif trigger == "target_or_ambition_gap":
        # Retask only while the measured target or ambition gap still holds.
        gap_expiries = [
            expiries[key] for key, value in (("objective", objective), ("ambition", ambition))
            if (key == "objective" and value == "below") or (key == "ambition" and value == "no")
        ]
        if gap_expiries:
            review = min(review, *gap_expiries)
    elif trigger == "bounded_ambition_probe":
        # The one bounded probe is justified by a healthy runtime observation.
        review = min(review, expiries["runtime"])
    result = {
        "mode": mode, "trigger": trigger, "can_act": can_act,
        "review_by": review.isoformat(), "evidence": evidence,
    }
    if repeated_probe:
        result["prior_bounded_probe"] = prior_bounded_probe
    if mode == "recover":
        result["recovery_basis"] = "runtime" if runtime == "failed" else "operation"
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--packet", type=Path, help="assess a dated observation packet")
    parser.add_argument("--runtime", choices=("failed", "healthy", "unknown"))
    parser.add_argument("--objective", choices=("met", "below", "unknown"))
    parser.add_argument("--ambitious", choices=("yes", "no", "unknown"))
    for option in ("trustworthy", "proof-due", "can-optimize", "can-calibrate"):
        parser.add_argument(f"--{option}", action="store_true")
    args = vars(parser.parse_args())
    packet_path = args.pop("packet")
    if packet_path:
        if any(args.values()):
            parser.error("--packet cannot be combined with individual observation flags")
        try:
            result = assess(json.loads(packet_path.read_text()), datetime.now(timezone.utc))
        except (OSError, KeyError, TypeError, ValueError) as exc:
            parser.error(f"invalid observation packet: {exc}")
    else:
        if any(args[key] is None for key in ("runtime", "objective", "ambitious")):
            parser.error("provide --packet or the three individual observations for a replay")
        mode, trigger, can_act = recommend(**args)
        result = {"mode": mode, "trigger": trigger, "can_act": can_act}
    print(json.dumps(result))


if __name__ == "__main__":
    main()
