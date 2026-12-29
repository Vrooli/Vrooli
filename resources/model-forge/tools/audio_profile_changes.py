"""Offline paired changes in speaker decisions. No transcripts or serving policy."""
from math import isfinite


def _ids(values):
    if (not isinstance(values, (list, tuple)) or not values
            or any(not isinstance(v, str) or not v.strip() for v in values)
            or len(set(values)) != len(values)):
        raise ValueError("expected distinct nonempty identifiers")
    return set(values)


def compare_profiles(present, profiles, baseline, candidate, *, absent_only=(), unenrolled_recordings=()):
    """Compare strict positive margins against a fixed recording/profile plan.

    Each arm maps (recording, profile) to its own score minus frozen cutoff.
    A gain elsewhere cannot erase a new false accept or lost target. An
    unchanged bad decision is still counted in the candidate's absolute risk.
    Explicit absent-only controls must be scored on every recording.
    Recordings containing no enrolled speaker are declared separately
    so missing target labels cannot silently become negative examples.
    """
    voices = _ids(profiles)
    recordings = _ids(list(present))
    targets = {h: _ids(ids) for h, ids in present.items()}
    if any(not ids < voices for ids in targets.values()):
        raise ValueError("each recording needs known targets and an absent profile")
    if unenrolled_recordings not in ((), []):
        negatives = _ids(unenrolled_recordings)
        if recordings & negatives:
            raise ValueError("an unenrolled recording cannot have a target")
        recordings.update(negatives)
        targets.update({name: set() for name in negatives})
    expected = {(h, p) for h in recordings for p in voices}
    for arm in (baseline, candidate):
        if arm.keys() != expected:
            raise ValueError("incomplete or unexpected profile trials")
        if any(type(v) not in (float, int) or not isfinite(v) for v in arm.values()):
            raise ValueError("expected finite decision margins")

    controls = set() if absent_only in ((), []) else _ids(absent_only)
    if voices - set.union(*targets.values()) != controls or set.intersection(*targets.values()):
        raise ValueError("each profile needs absent trials and either targets or absent-only status")
    old, new = ({key for key, value in arm.items() if value > 0}
                for arm in (baseline, candidate))
    return _changes(targets, voices, old, new)


def checkpoint_changes(cases, baseline, candidate):
    """Validated checkpoint matrices can include absent-only profiles and clips.

    Inputs are sets of case IDs for exact target releases or verified absent
    profiles. Withholding previously wrong text is not a lost exact release.
    """
    targets = {}
    cells = {}
    for case in cases:
        mix, voice = case["mix_sha256"], case["voice"]
        targets.setdefault(mix, set())
        if case["reference"] is not None:
            targets[mix].add(voice)
        cells[case["id"]] = (mix, voice)
    voices = {voice for _, voice in cells.values()}
    if (not cells or len(cells) != len(cases) or len(set(cells.values())) != len(cells)
            or len(cells) != len(targets) * len(voices)):
        raise ValueError("expected complete checkpoint matrix")
    return _changes(targets, voices, {cells[k] for k in baseline}, {cells[k] for k in candidate})


def _changes(targets, voices, baseline, candidate):
    changes = {}
    regressions = []
    for p in sorted(voices):
        positive = {h for h in targets if p in targets[h]}
        old, new = ({h for h in targets if (h, p) in arm} for arm in (baseline, candidate))
        added, dropped = new - old, old - new
        changes[p] = dict(targets=len(positive), absent=len(targets) - len(positive),
                          retained=len(new & positive), false_accepts=len(new - positive),
                          gained=sorted(added & positive), lost=sorted(dropped & positive),
                          introduced=sorted(added - positive), removed=sorted(dropped - positive))
        if changes[p]["introduced"] or changes[p]["lost"]:
            regressions.append(p)
    totals = {key: sum(row[key] for row in changes.values())
              for key in ("targets", "absent", "retained", "false_accepts")}
    for key in ("gained", "lost", "introduced", "removed"):
        totals[key] = sum(len(row[key]) for row in changes.values())
    return dict(profiles=changes, totals=totals, regressed_profiles=regressions,
                no_regressions=not regressions, zero_false_accepts=totals["false_accepts"] == 0)


def replay(plan, margins):
    """Apply the paired audit to two named matrices on one frozen plan."""
    if not isinstance(plan, dict) or set(plan) - {"unenrolled_recordings"} != {"present", "profiles", "absent_only"}:
        raise ValueError("expected present, profiles and absent_only")
    if not isinstance(plan["present"], dict):
        raise ValueError("expected recording labels")
    if not isinstance(margins, dict) or set(margins) != {"baseline", "candidate"}:
        raise ValueError("expected baseline and candidate matrices")

    recordings = _ids(list(plan["present"]))
    negatives = plan.get("unenrolled_recordings", [])
    if negatives != []:
        recordings.update(_ids(negatives))

    def flatten(matrix):
        if (not isinstance(matrix, dict) or matrix.keys() != recordings
                or not all(isinstance(row, dict) for row in matrix.values())):
            raise ValueError("expected one profile row per recording")
        return {(h, p): value for h, row in matrix.items() for p, value in row.items()}

    result = compare_profiles(**plan, baseline=flatten(margins["baseline"]),
                              candidate=flatten(margins["candidate"]))
    result["absent_only"] = sorted(plan["absent_only"])
    if negatives:
        result["unenrolled_recordings"] = sorted(negatives)
    result["passed"] = (result["no_regressions"] and result["zero_false_accepts"]
                        and result["totals"]["gained"] > 0)
    return result


def main(argv=None):
    import argparse
    import hashlib
    import json
    from pathlib import Path
    from audio_replay import _load

    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("plan", type=Path)
    parser.add_argument("margins", type=Path)
    args = parser.parse_args(argv)
    try:
        plan, margins = args.plan.read_bytes(), args.margins.read_bytes()
        result = replay(_load(plan), _load(margins))
    except (OSError, ValueError, OverflowError) as exc:
        parser.error(str(exc))
    result["plan_sha256"] = hashlib.sha256(plan).hexdigest()
    result["margins_sha256"] = hashlib.sha256(margins).hexdigest()
    print(json.dumps(result, sort_keys=True, indent=2))
    return 0 if result["passed"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
