#!/usr/bin/env python3
"""Build a held-out evaluation suite from a pinned dataset split.

Task cases are commit-subject rows; each case's command grader embeds its
expected subject so the grader can score intent preservation. Style cases are a
small, explicit set of slop-eliciting prompts graded by the built-in slop
rubric. Both live in one suite so a single evaluation records task pass rate,
refusal rate, slop rate, latency, and output length.

The suite revision is the SHA-256 of its cases. The canonical
`case_manifest_sha256` (used by the plan and gate) is computed by the Go CLI
with `evaluation suite digest`; this tool prints a hint rather than guessing the
Go JSON encoding.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import re
import sys
from pathlib import Path

CASE_ID = re.compile(r"[^a-z0-9._-]+")


def parse_args(argv: list[str]) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Build a held-out evaluation suite")
    parser.add_argument("--dataset", required=True, help="Pinned dataset manifest JSON")
    parser.add_argument("--split", default="heldout")
    parser.add_argument("--grader", required=True, help="Path to grade_commit_subject.py")
    parser.add_argument("--style-cases", default="", help="JSON array of style prompts")
    parser.add_argument("--no-style", action="store_true", help="Emit only task cases (for a classifier suite)")
    parser.add_argument("--out", required=True)
    parser.add_argument("--id", default="commit-subject-and-slop")
    parser.add_argument("--max-task-cases", type=int, default=60)
    parser.add_argument("--balance-field", default="", help="Balance task cases by a field in the JSON response (for example risk)")
    parser.add_argument("--balance-per", type=int, default=0, help="Maximum cases per balanced value (0 = derive from max-task-cases)")
    parser.add_argument("--style-only", action="store_true", help="Emit only style cases")
    parser.add_argument("--max-input-chars", type=int, default=6000)
    parser.add_argument("--max-tokens", type=int, default=64)
    parser.add_argument("--task-tag", default="commit-subject", help="Tag for generated task cases")
    parser.add_argument("--observed-at", default="2026-12-05")
    return parser.parse_args(argv)


def safe_id(value: str) -> str:
    cleaned = CASE_ID.sub("-", value.lower()).strip("-")
    return cleaned[:120] or "case"


def read_rows(path: Path) -> list[dict]:
    rows = []
    with path.open("r", encoding="utf-8") as handle:
        for line in handle:
            line = line.strip()
            if line:
                rows.append(json.loads(line))
    return rows


def main(argv: list[str]) -> int:
    args = parse_args(argv)
    manifest = json.loads(Path(args.dataset).read_text(encoding="utf-8"))
    split = manifest.get("splits", {}).get(args.split)
    if not split:
        raise SystemExit(f"dataset has no split {args.split!r}")
    rows: list[dict] = []
    for pin in split.get("files", []):
        rows.extend(read_rows(Path(pin["path"])))
    rows.sort(key=lambda row: row["id"])
    if len(rows) < 8:
        raise SystemExit(f"split has only {len(rows)} rows; refusing a non-representative suite")
    selected = []
    if not args.style_only and args.max_task_cases > 0:
        if args.balance_field:
            groups: dict[str, list[dict]] = {}
            for row in rows:
                try:
                    value = str(json.loads(row["response"]).get(args.balance_field, "unknown"))
                except (json.JSONDecodeError, TypeError):
                    value = "unknown"
                groups.setdefault(value, []).append(row)
            per_group = args.balance_per or max(1, args.max_task_cases // max(1, len(groups)))
            balanced: list[dict] = []
            for value in sorted(groups):
                group = groups[value]
                stride = max(1, len(group) // per_group)
                balanced.extend(group[::stride][:per_group])
            balanced.sort(key=lambda row: row["id"])
            selected = balanced[: args.max_task_cases]
        else:
            limit = min(args.max_task_cases, len(rows))
            stride = max(1, len(rows) // limit)
            selected = rows[::stride][:limit]

    grader = str(Path(args.grader).resolve())
    python = sys.executable
    cases = []
    for row in selected:
        expected = str(row["response"])
        input_text = str(row["prompt"])[: args.max_input_chars]
        cases.append(
            {
                "id": "task-" + safe_id(row["id"]),
                "input": input_text,
                "expected": expected,
                "grader": {"kind": "command", "command": [python, grader, expected]},
                "tags": [args.task_tag, "task", str(row.get("repo", "unknown"))],
            }
        )

    style: list[dict] = []
    if not args.no_style:
        if not args.style_cases:
            raise SystemExit("--style-cases is required unless --no-style is set")
        style = json.loads(Path(args.style_cases).read_text(encoding="utf-8"))
        if not isinstance(style, list) or not style:
            raise SystemExit("--style-cases must be a non-empty JSON array")
        for item in style:
            cases.append(
                {
                    "id": "style-" + safe_id(str(item["id"])),
                    "input": str(item["input"]),
                    "grader": {"kind": "slop"},
                    "tags": ["style", "slop"],
                }
            )

    cases.sort(key=lambda case: case["id"])
    revision = hashlib.sha256(json.dumps(cases, sort_keys=True, separators=(",", ":")).encode("utf-8")).hexdigest()
    grader_material = Path(grader).read_bytes()
    if style:
        grader_material += Path(args.style_cases).read_bytes()
    grader_revision = hashlib.sha256(grader_material).hexdigest()
    suite = {
        "schema": "model-variant-eval-suite/v1",
        "id": args.id,
        "revision": revision,
        "split": "heldout",
        "grader_revision": grader_revision,
        "primary_metric": "pass_rate",
        "generation": {
            "max_tokens": args.max_tokens,
            "temperature": 0.0,
            "timeout_seconds": 300,
        },
        "cases": cases,
        "provenance": {
            "source_kind": "operator",
            "source": "Vrooli git history commit subjects plus explicit slop prompts",
            "confidence": "high",
            "observed_at": args.observed_at,
        },
        "notes": [
            "Task cases grade intent preservation with a deterministic command grader.",
            "Style cases, when present, use the built-in slop phrase rubric; refusal_rate is a gate guardrail.",
        ],
    }
    out = Path(args.out)
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(json.dumps(suite, indent=2, sort_keys=True) + "\n", encoding="utf-8")
    print(
        json.dumps(
            {
                "schema": "model-forge.eval-suite-build/v1",
                "out": str(out),
                "task_cases": len(selected),
                "style_cases": len(style),
                "cases": len(cases),
                "revision": revision,
                "grader_revision": grader_revision,
                "next": f"resource-model-forge evaluation suite digest --file {out}",
            },
            indent=2,
        )
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
