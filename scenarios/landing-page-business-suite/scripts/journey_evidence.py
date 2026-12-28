"""Retain the full private Go event stream and surface concise progress to Test Genie."""

import json
from pathlib import Path
import sys


def collect(events, raw, selection):
    passed, failed, skipped, active = set(), set(), set(), set()
    package_passed = False
    invalid = 0
    for line in events:
        raw.write(line)
        try:
            event = json.loads(line)
        except ValueError:
            invalid += 1
            continue
        action, test = event.get("Action"), event.get("Test", "")
        if not test:
            if action in ("pass", "fail"):
                package_passed = action == "pass"
            continue
        if action == "skip":
            skipped.add(test)
        if action == "fail":
            failed.add(test)
        if "/" in test:
            continue
        if action == "run":
            print("Checking", test)
            active.add(test)
        elif action in ("pass", "fail", "skip"):
            print(action.upper(), test, f"({event.get('Elapsed', 0):g}s)")
            active.discard(test)
            if action == "pass":
                passed.add(test)
    # Helper entry points and opt-in hardware tests have separate invocation
    # contracts. A new or silently skipped customer journey blocks admission.
    external = set(selection.get("separateEnvironments", []))
    helpers = set(selection.get("subprocessEntrypoints", []))
    missing = set(selection["required"]) - passed
    unexpected = skipped - helpers - external
    return {
        "complete": bool(passed and package_passed and not any((failed, missing, unexpected, active, invalid))),
        "passed": sorted(passed),
        "failed": sorted(failed),
        "missingRequired": sorted(missing),
        "unexpectedSkips": sorted(unexpected),
        "unfinished": sorted(active),
        "separateEnvironments": sorted(external & skipped),
        "subprocessEntrypoints": sorted(helpers & skipped),
        "invalidEvents": invalid,
        "packagePassed": package_passed,
    }


def main(out, group):
    suite = json.loads((out / "suite.json").read_text())
    if group == "journeytest":
        selection = suite["journeytest"]
    elif group == "root-journeys":
        selection = {"required": suite["rootJourneySelection"]}
    else:
        raise ValueError("unknown qualification group")
    with (out / (group + ".jsonl")).open("w") as raw:
        summary = collect(sys.stdin, raw, selection)
    if group == "journeytest":
        summary["managedRestart"] = {
            "verified": False,
            "requiredTest": selection["managedRestartRequiredForHostClaims"],
            "reason": "Managed scenario restart requires a separate host lifecycle run.",
        }
    (out / (group + "-summary.json")).write_text(json.dumps(summary, indent=2) + "\n")
    print(group, "passed", len(summary["passed"]), "top-level tests.")
    if not summary["complete"]:
        print("Qualification incomplete.", json.dumps({k: v for k, v in summary.items() if k != "passed"}))
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main(Path(sys.argv[1]), sys.argv[2]))
