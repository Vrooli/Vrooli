"""Compare two speaker challengers or two Pan runs of one writing plan."""
import argparse
from collections import Counter
import hashlib
import json
from pathlib import Path

from audio_replay import _load, compare
from audio_writing import writing_report


def challengers(previous, current):
    """Validate both experiments and score the two challengers head to head."""
    plans, rows = zip(previous, current)
    for plan, records in (previous, current):
        compare(plan, records, require_annotations=True)

    def control(plan, records):
        cases = {}
        counts = {}
        for case in plan["cases"]:
            fields = case.copy()
            channels = fields.pop("channels")
            if isinstance(channels, dict):
                fields["channels"] = channels["baseline"]
                counts[case["id"]] = channels["candidate"]
            else:
                fields["channels"] = counts[case["id"]] = channels
            cases[case["id"]] = fields
        baseline = {r["id"]: r for r in records if r["arm"] == "baseline"}
        config = {k: v for k, v in plan.items() if k not in ("arms", "cases")}
        return (config, cases, baseline), counts

    left, before = control(*previous)
    right, after = control(*current)
    if left != right:
        raise ValueError("different controls, labels, thresholds or cohorts")
    arms = ("baseline", "candidate")
    routes = {arm: plan["arms"]["candidate"] for arm, plan in zip(arms, plans)}
    cases = [dict(c, channels=dict(baseline=before[c["id"]], candidate=after[c["id"]]))
             for c in plans[0]["cases"]]
    paired = (dict(row, arm=arm) for arm, records in zip(arms, rows)
              for row in records if row["arm"] == "candidate")
    report = compare(dict(plans[0], cases=cases, arms=routes), paired, require_annotations=True)
    report["control_sha256"] = plans[0]["arms"]["baseline"]
    totals = {"introduced": Counter(), "resolved": Counter()}
    for case in report["cases"]:
        old, new = (set(case[arm]["flags"]) for arm in arms)
        for name, delta in (("introduced", new - old), ("resolved", old - new)):
            case[name] = sorted(delta)
            totals[name].update(delta)
    report["flag_changes"] = totals
    return report


def _writing_settings(row):
    if not {"trace", "before", "pending", "selection", "afterUndo"} <= row.keys():
        raise ValueError("paired replay requires complete Pan observations")
    if (not all(isinstance(row.get(k), str) and row[k] for k in ("mode", "locale"))
            or not all(type(row.get(k)) is bool for k in ("expand", "autoFormat"))):
        raise ValueError("invalid editor settings")
    return row["mode"], row["locale"], row["expand"], row["autoFormat"]


def _deferred(row):
    # The strict scorer has already verified zero assignments and the initial
    # selection. A visible draft is recoverable, though still a missed insertion.
    selection = row["selection"]
    return (row["pending"] and not row["approval"] and not row["undo"]
            and isinstance(row.get("review"), str) and row["review"].strip()
            and selection.get("first") == selection["before"] == selection.get("final"))


def compare_writing(previous, current):
    """Rank progress without accepting a new mistake in exchange for a gain."""
    plan, old = previous
    other, new = current
    if plan != other:
        raise ValueError("different writing plans")
    indexed = [{row["id"]: row for row in rows} for rows in (old, new)]
    if indexed[0].keys() != indexed[1].keys():
        raise ValueError("different case coverage")
    for key, left in indexed[0].items():
        if _writing_settings(left) != _writing_settings(indexed[1][key]):
            raise ValueError("different editor settings")
    arms = [writing_report(plan, rows) for rows in (old, new)]
    risks = ("lost", "lost_unassisted", "new_failed_write", "failed_review", "dropped")
    changes = {k: [] for k in ("gained", "deferred", *risks)}
    for before, after in zip(*(arm["cases"] for arm in arms), strict=True):
        index = before["index"]
        case = plan["cases"][index]
        left, right = (rows[case["id"]] for rows in indexed)
        if before["passed"] != after["passed"]:
            changes["gained" if after["passed"] else "lost"].append(index)
        if before["unassisted"] and not after["unassisted"]:
            changes["lost_unassisted"].append(index)
        if after["passed"]:
            continue
        if "review" in case["expect"]:
            changes["failed_review"].append(index)
        elif not right["writes"]:
            changes["deferred" if _deferred(right) else "dropped"].append(index)
        # A changed mistake still matters when neither attempt passed.
        introduced = any(flag and not before.get(k) for k, flag in after.items()
                         if k not in ("index", "approved"))
        if right["writes"] and (introduced or left["trace"] != right["trace"] or left["first"] != right["first"]):
            changes["new_failed_write"].append(index)
    failures = [name for name in risks if changes[name]]
    if not changes["gained"]:
        failures.append("no_gain")
    return dict(scope="offline_writing_comparison", attempts=arms[0]["attempts"],
                baseline=arms[0]["counts"], candidate=arms[1]["counts"],
                changes=changes, rejections=failures)


def load_run(path, *, shared_plan=None):
    data = (path / "plan.json").read_bytes()
    digest = hashlib.sha256(data).hexdigest()
    if shared_plan is None:
        plan = _load(data)
    else:
        old_digest, plan = shared_plan
        if digest != old_digest:
            raise ValueError("different plan digests")
    del data
    records, pin = [], hashlib.sha256()
    with (path / "records.jsonl").open("rb") as stream:
        for line in stream:
            pin.update(line)
            records.append(_load(line))
    return (plan, records), [digest, pin.hexdigest()]


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("previous", type=Path)
    parser.add_argument("current", type=Path)
    parser.add_argument("--writing", action="store_true",
                        help="Compare complete Pan writing runs with identical plans and settings")
    args = parser.parse_args()
    try:
        previous, old_pins = load_run(args.previous)
        if args.writing:
            current, new_pins = load_run(args.current, shared_plan=(old_pins[0], previous[0]))
            report = compare_writing(previous, current)
        else:
            current, new_pins = load_run(args.current)
            report = challengers(previous, current)
    except (KeyError, TypeError, ValueError, OSError, AttributeError):
        if not args.writing:
            raise
        parser.error("invalid or incomparable Pan writing runs")
    report["input_sha256"] = {"previous": old_pins, "current": new_pins}
    print(json.dumps(report, sort_keys=True, allow_nan=False, indent=2))
    if args.writing and report["rejections"]:
        raise SystemExit(1)
