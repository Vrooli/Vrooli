#!/usr/bin/env python3
"""Validate and summarize operator feedback exported from a Prose Studio review board.

Usage:
  python3 scripts/review_feedback.py validate feedback.json
  python3 scripts/review_feedback.py summary feedback.json [--json]
  python3 scripts/review_feedback.py record feedback.json --out docs/feedback/2026-12-15.json

The script only reads and records the operator's response. It never edits a
situation, profile, prompt or model and never sends or publishes anything.
"""
from __future__ import annotations

import argparse
import collections
import json
from pathlib import Path
import sys

SCHEMA = "prose-review-feedback/v1"


def load(path: str) -> dict:
    data = json.loads(Path(path).read_text(encoding="utf-8"))
    if data.get("schema") != SCHEMA:
        raise ValueError(f"expected schema {SCHEMA!r}, got {data.get('schema')!r}")
    if not isinstance(data.get("tasks"), dict) or not isinstance(data.get("models"), dict):
        raise ValueError("feedback must include task and model objects")
    return data


def summarize(data: dict) -> dict:
    task_preferences = {tid: row.get("preferred") for tid, row in (data.get("tasks") or {}).items() if row.get("preferred")}
    model_scores = collections.defaultdict(list)
    model_verdicts = collections.defaultdict(collections.Counter)
    defects = collections.Counter()
    for entry in (data.get("models") or {}).values():
        model = entry.get("model") or "unknown"
        try:
            if entry.get("score"):
                model_scores[model].append(int(entry["score"]))
        except (TypeError, ValueError):
            pass
        if entry.get("verdict"):
            model_verdicts[model][entry["verdict"]] += 1
        for defect in entry.get("defects") or []:
            defects[defect] += 1
    overall = data.get("overall_models") or {}
    overall_scores = {}
    for model, row in overall.items():
        scores = [int(v) for v in (row.get("scores") or {}).values() if str(v).isdigit()]
        if scores:
            overall_scores[model] = round(sum(scores) / len(scores), 2)
    return {
        "preferred_by_task": task_preferences,
        "task_priority_counts": dict(collections.Counter(row.get("priority") for row in (data.get("tasks") or {}).values() if row.get("priority"))),
        "model_average_task_scores": {k: round(sum(v) / len(v), 2) for k, v in model_scores.items() if v},
        "model_verdicts": {k: dict(v) for k, v in model_verdicts.items()},
        "defect_counts": dict(defects.most_common()),
        "overall_model_averages_1_5": overall_scores,
        "overall_decision": (data.get("overall") or {}).get("decision"),
        "priorities": (data.get("overall") or {}).get("priorities") or [],
        "notes": (data.get("overall") or {}).get("notes") or "",
    }


def main(argv=None) -> int:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("action", choices=["validate", "summary", "record"])
    ap.add_argument("file")
    ap.add_argument("--json", action="store_true")
    ap.add_argument("--out")
    args = ap.parse_args(argv)
    try:
        data = load(args.file)
    except (OSError, ValueError) as exc:
        print(f"invalid feedback: {exc}", file=sys.stderr)
        return 1
    if args.action == "validate":
        print(f"ok: {SCHEMA}, {len(data.get('tasks') or {})} task(s), {len(data.get('models') or {})} model row(s)")
        return 0
    if args.action == "record":
        if not args.out:
            print("record needs --out PATH", file=sys.stderr)
            return 2
        out = Path(args.out)
        out.parent.mkdir(parents=True, exist_ok=True)
        out.write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        print(f"recorded {out}")
        return 0
    summary = summarize(data)
    if args.json:
        print(json.dumps(summary, ensure_ascii=False, indent=2))
    else:
        print("Preferred by task:", summary["preferred_by_task"] or "none recorded")
        print("Task priorities:", summary["task_priority_counts"] or "none recorded")
        print("Model average task scores:", summary["model_average_task_scores"] or "none recorded")
        print("Model verdicts:", summary["model_verdicts"] or "none recorded")
        print("Defects:", summary["defect_counts"] or "none recorded")
        print("Overall model averages (1–5):", summary["overall_model_averages_1_5"] or "none recorded")
        print("Decision:", summary["overall_decision"] or "none recorded")
        print("Priorities:", ", ".join(summary["priorities"]) or "none recorded")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
