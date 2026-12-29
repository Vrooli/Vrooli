"""Offline selection of speaker checkpoints from comparable enrollment replays."""
import argparse
import hashlib
import json
from pathlib import Path

from audio_enrollment_gate import replay_contract
from audio_profile_changes import checkpoint_changes
from audio_replay import _load
from audio_replay_coverage import lost_units


def _read(run, contract):
    plan, records = run
    records = list(records)
    report = replay_contract(plan, records, contract)
    channels = {(r["id"], r["arm"]): r["channels"] for r in records}
    released = {"candidate": {}, "baseline": {}}
    for row in report["replay"]["cases"]:
        if row["kind"] == "absent":
            continue
        for arm, texts in released.items():
            choice = row[arm]
            if choice["released"]:
                texts[row["id"]] = channels[row["id"], arm][choice["channel"]]["text"]
    return plan, report, released


def _outcomes(report, arm="candidate"):
    gate = report["gate"]
    cases = report["replay"]["cases"]
    exact = {r["id"] for r in cases if r[arm]["released_match"]}
    wrong = {r["id"] for r in cases if r["kind"] != "absent"
             and r[arm]["released"] and r["id"] not in exact}
    absent = sorted(r["id"] for r in cases if r["kind"] == "absent"
                    and r[arm]["reason"] == "verified")
    summary = dict(route=gate["arms"][arm],
                   pairs_exact=sum(g[arm + "_exact"] for g in gate["groups"].values()),
                   exact=len(exact), wrong=len(wrong), absent_admitted=absent,
                   gate_rejections=gate["rejections"] if arm == "candidate" else None,
                   required_failures=gate.get("required_failures", {}) if arm == "candidate" else None)
    return summary, exact, wrong


def select_checkpoint(contract, incumbent, runs):
    """Protect the incumbent, or the pinned baseline when no checkpoint exists."""
    previous = None
    seen = set()
    if incumbent is not None:
        _, report, texts = _read(incumbent, contract)
        protected = texts["candidate"]
        previous, retained, errors = _outcomes(report)
        seen.add(previous["route"])
    candidates = []
    for run in runs:
        plan, report, texts = _read(run, contract)
        if previous is None:
            protected = texts["baseline"]
            previous, retained, errors = _outcomes(report, "baseline")
            seen.add(previous["route"])
        summary, exact, wrong = _outcomes(report)
        if summary["route"] in seen:
            raise ValueError("duplicate checkpoint route")
        seen.add(summary["route"])
        summary.update(gained=sorted(exact-retained), lost=sorted(retained-exact),
                       new_wrong=sorted(wrong-errors), corrected=sorted(errors & exact))
        if "profile_matrix" in contract:
            summary["profile_changes"] = checkpoint_changes(
                plan["cases"], retained.union(previous["absent_admitted"]),
                exact.union(summary["absent_admitted"]))
        losses = {}
        for case in plan["cases"]:
            key = case["id"]
            if key in protected and key in texts["candidate"]:
                count = lost_units(case["reference"], protected[key],
                                   texts["candidate"][key], plan["aliases"])
                if count:
                    losses[key] = count
        if losses:
            summary["coverage_losses"] = losses
        summary["eligible"] = (
            not losses and not summary["gate_rejections"] and not summary["absent_admitted"]
            and not summary["lost"] and not summary["new_wrong"]
            and summary["pairs_exact"] > previous["pairs_exact"])
        candidates.append(summary)
    if not candidates:
        raise ValueError("expected a challenger checkpoint")
    candidates.sort(key=lambda row: row["route"])

    def rank(row):
        return row["pairs_exact"], row["exact"], -row["wrong"]

    eligible = [row for row in candidates if row["eligible"]]
    best = max(map(rank, eligible), default=None)
    leaders = [row["route"] for row in eligible if rank(row) == best]
    return dict(scope="offline_checkpoint_selection", control_sha256=contract["control_sha256"],
                incumbent=previous, candidates=candidates,
                selected=leaders[0] if len(leaders) == 1 else None,
                tied=leaders if len(leaders) > 1 else [])


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("contract", type=Path)
    parser.add_argument("--baseline", action="store_true",
                        help="compare all runs to their shared pinned baseline")
    parser.add_argument("runs", type=Path, nargs="+", help="incumbent then challengers, or just challengers with --baseline")
    args = parser.parse_args()
    inputs = {}

    def read(path):
        raw = path.read_bytes()
        return _load(raw), hashlib.sha256(raw).hexdigest()

    def load_run(path):
        plan, plan_pin = read(path / "replay.json")
        records, records_pin = read(path / "records.json")
        inputs[plan["arms"]["candidate"]] = dict(plan=plan_pin, records=records_pin)
        return plan, records

    contract, contract_pin = read(args.contract)
    runs = (load_run(path) for path in args.runs)
    if not args.baseline and len(args.runs) < 2:
        parser.error("expected incumbent and challenger, or --baseline and challenger")
    report = select_checkpoint(contract, None if args.baseline else next(runs), runs)
    report["inputs"] = dict(contract=contract_pin, runs=inputs)
    print(json.dumps(report, indent=2, sort_keys=True, allow_nan=False))
    return 0 if report["selected"] else 3


if __name__ == "__main__":
    raise SystemExit(main())
