"""Measure the cost of requiring original-mix speaker evidence before releasing text."""
import argparse
from collections import Counter
import hashlib
import json
from math import isfinite
from pathlib import Path

from audio_replay import _load, compare
from audio_replay_delta import load_run


def assess(plan, records, observations, *, baseline_fallback=False):
    replay = compare(plan, records, require_annotations=True)
    expected = {(c["mix_sha256"], c["voice"]): c["enrollment_sha256"] for c in plan["cases"]}
    queries = {c["id"]: (c["mix_sha256"], c["voice"]) for c in plan["cases"]}
    policy = plan["thresholds"]
    evidence = {}
    for row in observations:
        duration, gain = row["duration"], row["gain"]
        if any(type(x) not in (int, float) or not isfinite(x) or x < 0 for x in (duration, gain)) or not gain:
            raise ValueError("invalid duration or gain")
        if not row["score"] or row["score"].keys() != row["enrollment"].keys():
            raise ValueError("expected matching scores and enrollments")
        index = evidence.setdefault(gain, {})
        for voice, score in row["score"].items():
            key = row["mix_sha256"], voice
            if key in index or key not in expected or expected[key] != row["enrollment"][voice]:
                raise ValueError("duplicate or mismatched speaker evidence")
            if type(score) not in (int, float) or not -1 <= score <= 1:
                raise ValueError("invalid cosine")
            index[key] = duration >= policy["min_seconds"] and score >= policy["verification_floor"]
    if not evidence or any(d.keys() != expected.keys() for d in evidence.values()):
        raise ValueError("incomplete speaker evidence")

    results = []
    for gain, index in sorted(evidence.items()):
        groups, vetoes = {}, []
        for case in replay["cases"]:
            supported = index[queries[case["id"]]]
            if baseline_fallback:
                supported = supported or case["baseline"]["reason"] == "verified"
            for arm in (("candidate",) if baseline_fallback else plan["arms"]):
                result = case[arm]
                blocked = result["released"] and not supported
                counts = groups.setdefault(arm, {}).setdefault(case["group"], {}).setdefault(case["kind"], Counter())
                counts.update(requests=1, supported=int(supported), released=int(result["released"]),
                              exact=int(result["exact"]), blocked=int(blocked),
                              lost_exact=int(blocked and result["exact"]))
                for flag in result["flags"]:
                    counts[("blocked_" if blocked else "kept_") + flag] += 1
                if blocked:
                    vetoes.append(dict(id=case["id"], arm=arm, exact=result["exact"], flags=result["flags"]))
        results.append(dict(gain=gain, baseline_fallback=baseline_fallback, groups=groups, vetoes=vetoes))
    return results


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("run", type=Path)
    parser.add_argument("observations", type=Path)
    parser.add_argument("--baseline-fallback", action="store_true",
                        help="Also allow baseline identity verification as support for candidate releases")
    args = parser.parse_args()
    (plan, rows), pins = load_run(args.run)
    data = args.observations.read_bytes()
    print(json.dumps(dict(scope="offline_diagnostic", input_sha256=pins + [hashlib.sha256(data).hexdigest()],
                          results=assess(plan, rows, map(_load, data.splitlines()),
                                         baseline_fallback=args.baseline_fallback)), sort_keys=True, indent=2))
