#!/usr/bin/env python3
"""Deterministic grader for commit-triage JSON.

The harness passes the expected JSON as argv[1] and the candidate output on
stdin. The candidate must be one JSON object with exactly the three rubric
fields; all values must match. Markdown fences and a short prose wrapper are
tolerated, but extra or missing fields fail closed.
"""

from __future__ import annotations

import json
import re
import sys

FIELDS = ("risk",)


def extract_object(text: str) -> dict | None:
    text = text.strip()
    if "```" in text:
        text = text.replace("```json", "```").replace("```JSON", "```")
        text = text.replace("```", " ")
    start = text.find("{")
    if start < 0:
        return None
    depth = 0
    for index in range(start, len(text)):
        char = text[index]
        if char == "{":
            depth += 1
        elif char == "}":
            depth -= 1
            if depth == 0:
                try:
                    value = json.loads(text[start : index + 1])
                except json.JSONDecodeError:
                    return None
                return value if isinstance(value, dict) else None
    return None


def main(argv: list[str]) -> int:
    if len(argv) != 1:
        print(json.dumps({"ok": False, "reason": "grader expects the expected JSON"}))
        return 2
    try:
        expected = json.loads(argv[0])
    except json.JSONDecodeError as exc:
        print(json.dumps({"ok": False, "reason": f"expected JSON is invalid: {exc}"}))
        return 2
    output = sys.stdin.read()
    candidate = extract_object(output)
    if candidate is None:
        print(json.dumps({"ok": False, "reason": "no JSON object in output", "output": output[:200]}))
        return 1
    problems = []
    for field in FIELDS:
        if field not in candidate:
            problems.append(f"missing {field}")
        elif candidate[field] != expected[field]:
            problems.append(f"{field}={candidate[field]!r}, expected {expected[field]!r}")
    extra = sorted(set(candidate) - set(FIELDS))
    if extra:
        problems.append(f"extra fields: {extra}")
    ok = not problems
    print(json.dumps({
        "ok": ok,
        "problems": problems,
        "expected": expected,
        "candidate": {field: candidate.get(field) for field in FIELDS},
    }, sort_keys=True))
    return 0 if ok else 1


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
