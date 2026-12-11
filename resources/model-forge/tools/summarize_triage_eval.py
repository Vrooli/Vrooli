#!/usr/bin/env python3
"""Summarize a commit-triage evaluation by expected risk class.

Overall pass rate can hide a class that always fails. This tool joins the
evaluation result with the suite's expected labels and prints per-class
accuracy plus a confusion matrix.

Usage:
    summarize_triage_eval.py --result eval.json --suite suite.json [--json]
"""

from __future__ import annotations

import argparse
import json
import sys
from collections import Counter, defaultdict
from pathlib import Path


def parse_args(argv: list[str]) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Summarize a triage evaluation")
    parser.add_argument("--result", required=True)
    parser.add_argument("--suite", required=True)
    parser.add_argument("--json", action="store_true")
    return parser.parse_args(argv)


def extract_risk(text: str) -> str:
    text = text.strip()
    if "```" in text:
        text = text.replace("```json", "```").replace("```", " ")
    start = text.find("{")
    if start < 0:
        return "invalid"
    depth = 0
    for index in range(start, len(text)):
        if text[index] == "{":
            depth += 1
        elif text[index] == "}":
            depth -= 1
            if depth == 0:
                try:
                    value = json.loads(text[start : index + 1])
                except json.JSONDecodeError:
                    return "invalid"
                risk = value.get("risk") if isinstance(value, dict) else None
                return risk if risk in ("low", "medium", "high") else "invalid"
    return "invalid"


def main(argv: list[str]) -> int:
    args = parse_args(argv)
    result = json.loads(Path(args.result).read_text(encoding="utf-8"))
    suite = json.loads(Path(args.suite).read_text(encoding="utf-8"))
    expected = {}
    for case in suite.get("cases", []):
        try:
            expected[case["id"]] = json.loads(case["expected"]).get("risk", "unknown")
        except (json.JSONDecodeError, TypeError):
            expected[case["id"]] = "unknown"
    totals = Counter()
    correct = Counter()
    confusion: dict[str, Counter] = defaultdict(Counter)
    missing = 0
    for case in result.get("cases", []):
        case_id = case.get("case_id")
        want = expected.get(case_id)
        if want is None:
            missing += 1
            continue
        got = extract_risk(case.get("candidate_output", ""))
        totals[want] += 1
        confusion[want][got] += 1
        if got == want:
            correct[want] += 1
    summary = {
        "overall": result.get("candidate_metrics", {}).get("pass_rate"),
        "cases": sum(totals.values()),
        "missing_from_suite": missing,
        "per_class": {
            risk: {
                "total": totals[risk],
                "correct": correct[risk],
                "accuracy": round(correct[risk] / totals[risk], 4) if totals[risk] else None,
                "predicted": dict(confusion[risk]),
            }
            for risk in ("low", "medium", "high")
        },
    }
    if args.json:
        print(json.dumps(summary, indent=2, sort_keys=True))
        return 0
    print(f"overall pass rate: {summary['overall']}")
    print(f"cases: {summary['cases']} (missing from suite: {missing})")
    for risk in ("low", "medium", "high"):
        row = summary["per_class"][risk]
        print(f"  {risk:6s} {row['correct']}/{row['total']}  accuracy={row['accuracy']}  predicted={row['predicted']}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
