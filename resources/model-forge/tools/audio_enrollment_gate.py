"""Replay a fixed dual-enrollment experiment. A pass never enables serving."""
import argparse
from collections import Counter, defaultdict
import hashlib
import json
from pathlib import Path

from audio_conflict import tokens
from audio_enrollment_pairs import enrollment_pairs
from audio_replay import _load
from audio_slots import transcript_units


def control_digest(plan, records):
    """Bind all inputs except the challenger route, channel count and outputs."""
    cases = []
    for row in plan["cases"]:
        n = row["channels"]
        cases.append(dict(row, channels=n["baseline"] if isinstance(n, dict) else n))
    baseline = [r for r in records if r["arm"] == "baseline"]
    control = dict(plan, arms={"baseline": plan["arms"]["baseline"]},
                   cases=sorted(cases, key=lambda r: r["id"]),
                   records=sorted(baseline, key=lambda r: r["id"]))
    data = json.dumps(control, sort_keys=True, allow_nan=False, separators=(",", ":"))
    return hashlib.sha256(data.encode()).hexdigest()


def _matrix_controls(cases, profiles):
    if (not isinstance(profiles, dict) or not profiles
            or not all(isinstance(pin, str) for pin in profiles.values())
            or len(set(profiles.values())) != len(profiles)):
        raise ValueError("expected distinct enrollments in profile matrix")
    by_mix = defaultdict(dict)
    controls = set()
    negative_mixes = set()
    for key, case in cases.items():
        mix = case["mix_sha256"]
        by_mix[mix][case["voice"]] = case["enrollment_sha256"]
        if case["reference"] is None:
            controls.add(key)
            negative_mixes.add(mix)
    if negative_mixes != by_mix.keys() or any(actual != profiles for actual in by_mix.values()):
        raise ValueError("incomplete profile matrix or missing absent speaker")
    return controls


def replay_contract(plan, records, contract):
    """Validate once and compare annotated words without exposing them in reports."""
    records = list(records)
    digest = control_digest(plan, records)
    if digest != contract["control_sha256"]:
        raise ValueError("enrollment control changed")
    report = enrollment_pairs(plan, records, expected=contract["pairs"])
    cases = {c["id"]: c for c in plan["cases"]}
    required = contract.get("required_cases", [])
    if "required_cases" in contract and (
            not isinstance(required, list) or not required
            or any(not isinstance(key, str) or key not in cases for key in required)
            or len(set(required)) != len(required)):
        raise ValueError("expected unique known IDs for required cases")
    required = set(required)
    if "profile_matrix" in contract:
        required.update(_matrix_controls(cases, contract["profile_matrix"]))
    outputs = {(r["id"], r["arm"]): r["channels"] for r in records}

    def units(text):
        return transcript_units(text, plan["aliases"], tokens)

    # IDs are local to this replay. Only equality between them is meaningful.
    text_ids = {}
    for row in report["replay"]["cases"]:
        key = row["id"]
        row["mix_sha256"] = cases[key]["mix_sha256"]
        reference = cases[key]["reference"]
        ref = units(reference) if reference is not None else None
        row["required"] = key in required
        for arm in plan["arms"]:
            decision = row[arm]
            text = outputs[key, arm][decision["channel"]]["text"]
            selected = units(text)
            decision["text_id"] = text_ids.setdefault(tuple(selected), len(text_ids))
            decision["selected_match"] = ref is not None and selected == ref
            decision["available_match"] = decision["selected_match"] or (
                ref is not None and any(
                    units(part["text"]) == ref for part in outputs[key, arm]
                    if part["index"] != decision["channel"]))
            decision["released_match"] = decision["released"] and decision["selected_match"]
            # Empty text can conceal a false speaker match.
            reason = decision["reason"]
            if ref is None:
                failure = "absent_accepted" if reason == "verified" else None
            elif reason != "verified":
                failure = reason
            elif not decision["released_match"]:
                failure = "wrong_text" if decision["released"] else "missing_text"
            else:
                failure = None
            decision["required_failure"] = failure if row["required"] else None
    report["gate"] = _gate_decision(plan, contract, report)
    return report


def evaluate(plan, records, contract):
    return replay_contract(plan, records, contract)["gate"]


def _gate_decision(plan, contract, report):
    """Summarize a validated replay without selecting or scoring channels again."""
    failed = {}
    added, residual, losses, wins = Counter(), Counter(), [], []
    totals = Counter()
    for row in report["replay"]["cases"]:
        key = row["id"]
        before, after = row["baseline"], row["candidate"]
        added.update(set(after["flags"]) - set(before["flags"]))
        residual.update(after["flags"])
        totals[row["kind"]] += 1
        if after["required_failure"]:
            failed[key] = after["required_failure"]
        if before["released_match"] != after["released_match"]:
            (wins if after["released_match"] else losses).append(key)

    old, new = (set(report["opposite"][arm]) for arm in ("baseline", "candidate"))
    delta = sum(g["candidate_exact"] - g["baseline_exact"] for g in report["groups"].values())
    faults = {
        "required_case_failed": bool(failed),
        "no_joint_gain": delta <= 0,
        "lost_correct": bool(losses),
        "new_flag": bool(added),
        "absent_release": bool(residual["absent_release"]),
        "new_opposite_release": bool(new-old),
        "critical_release": bool(new or residual),
    }
    failures = [name for name, active in faults.items() if active]
    result = dict(control_sha256=contract["control_sha256"], arms=plan["arms"], groups=report["groups"],
                requests=totals, joint_delta=delta, wins=sorted(wins), losses=sorted(losses),
                introduced_flags=added, residual_flags=residual,
                opposite_added=sorted(new-old), opposite_cleared=sorted(old-new),
                opposite_persisting=sorted(new & old), rejections=failures, passed=not failures)
    if "required_cases" in contract or "profile_matrix" in contract:
        result["required_failures"] = failed
    return result


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    for name in ("contract", "plan", "records"):
        parser.add_argument(name, type=Path)
    args = parser.parse_args()
    data = {name: path.read_bytes() for name, path in vars(args).items()}
    result = evaluate(_load(data["plan"]), _load(data["records"]), _load(data["contract"]))
    result["inputs"] = {k: hashlib.sha256(v).hexdigest() for k, v in data.items()}
    print(json.dumps(result, sort_keys=True, indent=2, allow_nan=False))
    raise SystemExit(0 if result["passed"] else 3)
