"""Reference-only ceilings for selecting among existing enrollment routes."""
import argparse
from collections import defaultdict
import json
from pathlib import Path

from audio_enrollment_gate import replay_contract
from audio_replay import _load


def coverage(contract, runs):
    """Count perfect choices, preserving each route's own selected audio and gate."""
    pairs = defaultdict(set)
    selected, released = defaultdict(set), defaultdict(set)
    routes = set()
    required = defaultdict(set)
    for plan, records in runs:
        report = replay_contract(plan, records, contract)
        if plan["arms"]["candidate"] in routes:
            raise ValueError("duplicate candidate route")
        routes.update(plan["arms"].values())
        for row in report["replay"]["cases"]:
            if row["required"]:
                required[row["id"]].update(
                    digest for arm, digest in plan["arms"].items()
                    if not row[arm]["required_failure"])
            if row["kind"] != "overlap":
                continue
            pairs[row["mix_sha256"]].add(row["id"])
            for arm, digest in plan["arms"].items():
                if row[arm]["selected_match"]:
                    selected[row["id"]].add(digest)
                if row[arm]["released_match"]:
                    released[row["id"]].add(digest)

    if not routes or any(len(ids) != 2 for ids in pairs.values()):
        raise ValueError("expected complete paired runs")
    ids = set().union(*pairs.values())

    def ceiling(matches):
        return dict(requests=sum(bool(matches[k]) for k in ids),
                    independent_pairs=sum(all(matches[k] for k in pair) for pair in pairs.values()),
                    same_route_pairs=sum(bool(set.intersection(*(matches[k] for k in pair)))
                                         for pair in pairs.values()))

    result = dict(control_sha256=contract["control_sha256"], routes=sorted(routes),
                requests=len(ids), pairs=len(pairs), selected=ceiling(selected),
                released=ceiling(released), never_exact=sorted(k for k in ids if not selected[k]),
                only_withheld=sorted(k for k in ids if selected[k] and not released[k]))
    if required:
        result["required"] = dict(
            unreachable=sorted(k for k, hits in required.items() if not hits),
            common_routes=sorted(set.intersection(*required.values())))
    return result


def channel_bound(report, selected, channels, *, include_cases=False):
    """Decompose speech errors into unavoidable edits and selection regret.

    Expects Audio Tools compare-dictation --paired-cases. The selected arm
    must choose one channel unchanged. No-target results remain a separate
    veto and are deliberately excluded from the speech denominator.
    Optional speech rows identify every tied minimum for follow-up replay.
    Matching edit counts cannot verify which transcript the selector used.
    """
    channels = tuple(channels)
    names = [selected, *channels]
    if len(names) < 3 or len(set(names)) != len(names):
        raise ValueError("expected a selection and distinct channel routes")
    result = {}
    for condition, group in report["conditions"].items():
        by_route = {}
        for name in names:
            arm = group[name]
            cases = {}
            for row in arm["paired_cases"]:
                key = row["case_key"]
                if key in cases or type(row["no_target"]) is not bool:
                    raise ValueError("duplicate or invalid case")
                words, errors = row.get("words", 0), row["errors"]
                if (type(words) is not int or type(errors) is not int or errors < 0
                        or words < 0 or (words == 0) != row["no_target"]):
                    raise ValueError("invalid word counts")
                cases[key] = words, errors
            if (not cases or len(cases) != arm["positive"] + arm["controls"]
                    or sum(w > 0 for w, _ in cases.values()) != arm["positive"]
                    or sum(w for w, _ in cases.values()) != arm["words"]
                    or sum(e for w, e in cases.values() if w) != arm["edits"]):
                raise ValueError("incomplete comparison")
            by_route[name] = cases
        if any(bank.keys() != by_route[selected].keys() for bank in by_route.values()):
            raise ValueError("mismatched cases")
        minimum = regret = misses = 0
        diagnostics = {}
        for key, (words, chosen) in by_route[selected].items():
            alternatives = [by_route[n][key] for n in channels]
            errors = [e for _, e in alternatives]
            if any(w != words for w, _ in alternatives) or chosen not in errors:
                raise ValueError("inconsistent selection or reference")
            if words:
                best = min(errors)
                minimum += best
                regret += chosen - best
                misses += chosen > best
                if include_cases:
                    diagnostics[key] = dict(
                        minimum_edits=best, excess_edits=chosen - best,
                        best_routes=sorted(n for n, e in zip(channels, errors) if e == best))
        if group[selected]["words"]:
            result[condition] = dict(words=group[selected]["words"], minimum_edits=minimum,
                                     excess_edits=regret, suboptimal_cases=misses)
            if include_cases:
                result[condition]["cases"] = diagnostics
    if not result:
        raise ValueError("no speech comparisons")
    return result


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("contract", type=Path)
    parser.add_argument("runs", type=Path, nargs="+")
    args = parser.parse_args()
    runs = [(_load((p / "replay.json").read_bytes()), _load((p / "records.json").read_bytes()))
            for p in args.runs]
    print(json.dumps(coverage(_load(args.contract.read_bytes()), runs), sort_keys=True, indent=2))
