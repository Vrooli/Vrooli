#!/usr/bin/env python3
"""Calibrate a critic without the operator: run its brief over fixtures with planted defects and count what it finds.

A critic earns authority from operator orderings, or — when the operator has not rated enough versions — from planted
defects: it must find at least four fifths of at least three of them (`Assessment.seededTrusted`). This tool runs the
critic's declared `command` (`critics.json`) over a fixture set, counts the defects it cites against the defects planted
in each fixture, and writes the `calibration.json` the engine loads, so the critic's numbers become confident with no
operator in the loop.

    python3 tools/assessment/calibrate.py --critic critic:prose-reader-v1
    python3 tools/assessment/calibrate.py --critic critic:prose-reader-v1 --json
    python3 tools/assessment/calibrate.py --list

A critic that finds fewer than four fifths is reported untrusted, so a weak brief is visible, not hidden.
"""
from __future__ import annotations

import argparse
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
REPO = HERE.parents[1]
REGISTRY = HERE / "critics.json"
CALIBRATION = HERE / "calibration.json"
sys.path.insert(0, str(HERE))

import assessment  # noqa: E402


def _critics() -> dict:
    return json.loads(REGISTRY.read_text(encoding="utf-8")).get("critics", {})


def _run(command: list[str], path: Path) -> dict:
    completed = subprocess.run([*command, str(path)], cwd=REPO, capture_output=True, text=True, timeout=120)
    if completed.returncode != 0:
        raise RuntimeError(f"critic exited {completed.returncode}: {completed.stderr.strip()}")
    return json.loads(completed.stdout)


def _materialize(fixture: dict, path: Path) -> None:
    """Write a text fixture, or run a `generate` command (with `{out}`) to produce a media fixture."""
    if "text" in fixture:
        path.write_text(fixture["text"], encoding="utf-8")
        return
    command = fixture.get("generate")
    if not command:
        raise ValueError(f"fixture {fixture['id']} has neither text nor generate")
    completed = subprocess.run([part.replace("{out}", str(path)) for part in command], cwd=REPO,
                               capture_output=True, text=True, timeout=300)
    if completed.returncode != 0:
        raise RuntimeError(f"fixture {fixture['id']} generation failed: {completed.stderr.strip()[:200]}")


def calibrate(critic: str, command: list[str], fixtures_path: Path) -> dict:
    """Run the critic over the fixtures and count the planted defects it found."""
    fixtures = json.loads(Path(fixtures_path).read_text(encoding="utf-8"))
    rows = []
    planted = found = 0
    with tempfile.TemporaryDirectory(prefix="calibrate-") as tmp:
        for fixture in fixtures["fixtures"]:
            path = Path(tmp) / f"{fixture['id']}.{fixture.get('ext', 'md')}"
            _materialize(fixture, path)
            reading = _run(command, path)
            cited = set(reading.get("defects") or [])
            want = set(fixture.get("planted") or [])
            hit = want & cited
            planted += len(want)
            found += len(hit)
            rows.append({"fixture": fixture["id"], "planted": sorted(want), "cited": sorted(cited), "found": sorted(hit)})
    trusted = assessment.seeded_trusted(planted, found)
    return {"critic": critic, "planted": planted, "found": found, "trusted": trusted, "fixtures": rows}


def write_calibration(results: list[dict]) -> Path:
    """Merge each critic's seeded counts into calibration.json, which the engine loads."""
    existing = json.loads(CALIBRATION.read_text(encoding="utf-8")) if CALIBRATION.is_file() else {}
    for result in results:
        existing[result["critic"]] = {"planted": result["planted"], "found": result["found"],
                                      "trusted": result["trusted"]}
    CALIBRATION.write_text(json.dumps(existing, indent=2, sort_keys=True) + "\n", encoding="utf-8")
    return CALIBRATION


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--critic", action="append", dest="critics", help="a critic id to calibrate (repeatable); default all declared")
    parser.add_argument("--json", action="store_true")
    parser.add_argument("--list", action="store_true", help="list the critics that can be calibrated")
    parser.add_argument("--dry-run", action="store_true", help="compute but do not write calibration.json")
    args = parser.parse_args(argv)

    declared = _critics()
    if args.list:
        for critic, row in sorted(declared.items()):
            print(f"{critic} · {row['fixtures']} · {' '.join(row['command'])}")
        return 0
    targets = args.critics or sorted(declared)
    results, failures = [], []
    for critic in targets:
        row = declared.get(critic)
        if row is None:
            failures.append(f"{critic}: not declared in critics.json")
            continue
        try:
            results.append(calibrate(critic, row["command"], REPO / row["fixtures"] if not Path(row["fixtures"]).is_absolute() else Path(row["fixtures"])))
        except (OSError, RuntimeError, ValueError, KeyError) as error:
            failures.append(f"{critic}: {error}")
    if results and not args.dry_run:
        write_calibration(results)
    if args.json:
        print(json.dumps({"results": results, "failures": failures}, indent=2, sort_keys=True))
    else:
        for result in results:
            mark = "trusted" if result["trusted"] else "BELOW FLOOR"
            print(f"{result['critic']}: found {result['found']}/{result['planted']} planted defects · {mark}")
        for failure in failures:
            print(f"error: {failure}", file=sys.stderr)
    return 1 if failures else 0


if __name__ == "__main__":
    raise SystemExit(main())
