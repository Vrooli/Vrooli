"""Audit reference content lost by a rewrite on paired offline speaker replay."""
import argparse
from collections import Counter
import json
from pathlib import Path

from audio_conflict import tokens
from audio_replay import compare
from audio_replay_delta import load_run
from audio_slots import transcript_units


def lost_units(reference, before, after, aliases):
    """Count reference occurrences present before but absent after, ignoring order."""
    def inventory(text):
        return Counter(transcript_units(text, aliases, tokens))
    return sum(((inventory(reference) & inventory(before)) - inventory(after)).values())


def assess(plan, records):
    records = list(records)
    report = compare(plan, records, require_annotations=True)
    rows = {(row["id"], row["arm"]): row for row in records}
    refs = {case["id"]: case["reference"] for case in plan["cases"]}
    for case in report["cases"]:
        key = case["id"]
        before, after = case["baseline"], case["candidate"]
        case["introduced"] = sorted(set(after["flags"]) - set(before["flags"]))
        if refs[key] is None or not (before["released"] and after["released"]):
            continue
        texts = [rows[key, arm]["channels"][case[arm]["channel"]]["text"]
                 for arm in ("baseline", "candidate")]
        lost = lost_units(refs[key], *texts, plan["aliases"])
        case["lost_reference_units"] = lost
        if lost:
            group = report["groups"][case["group"]]
            group[case["kind"]]["coverage_losses"] += 1
            if "reference_coverage_loss" not in group["rejections"]:
                group["rejections"].append("reference_coverage_loss")
    return report


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("run", type=Path, help="directory with plan.json and records.jsonl")
    args = parser.parse_args()
    experiment, pins = load_run(args.run)
    report = assess(*experiment)
    report["plan_sha256"], report["records_sha256"] = pins
    print(json.dumps(report, sort_keys=True, allow_nan=False, indent=2))
