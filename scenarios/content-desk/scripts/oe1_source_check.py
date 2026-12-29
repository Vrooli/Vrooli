#!/usr/bin/env python3
"""Validate one dated OE1 source row against its retained primary-source review note."""
from __future__ import annotations

import argparse
import datetime as dt
import json
import re
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import outreach_rules

REVIEW_DEFAULT = (Path.home() / ".vrooli/research/topics/outreach-and-email/work/OE1/evidence/"
                  "oe1-source-review-20261222.md")


def verify(target: str, review_path: Path) -> dict:
    register = outreach_rules.load_register()
    rows = [row for row in register["platform_clauses"] if row.get("platform") == target]
    if len(rows) != 1:
        raise ValueError(f"expected one register row for {target}, found {len(rows)}")
    row = rows[0]
    checked = dt.date.fromisoformat(row["checked_on"])
    if checked > dt.date.today():
        raise ValueError(f"source date is in the future: {row['checked_on']}")
    if not row.get("source_title") or not row.get("source_revision") or not row.get("application"):
        raise ValueError(f"{target} is missing title, revision or application")
    if not row.get("source", "").startswith("https://") or len(row.get("clause", "").strip()) < 12:
        raise ValueError(f"{target} is missing an HTTPS source or actual clause text")
    if target in outreach_rules.ROUTE_GATED_PLATFORMS:
        gate = row.get("route_gate") or {}
        if not gate.get("source_markers") or not gate.get("allowed_channels"):
            raise ValueError(f"{target} is missing route enforcement data")
    review = review_path.read_text(encoding="utf-8")
    lines = [line for line in review.splitlines() if line.lstrip().startswith("|")]
    matching = [line for line in lines if re.search(rf"\|\s*{re.escape(target)}\s*\|", line)]
    if len(matching) != 1 or row["source"] not in matching[0]:
        raise ValueError(f"{target} source URL is not represented in the dated source-review row")
    clause = " ".join(row["clause"].split())
    review_row = " ".join(matching[0].split())
    if clause not in review_row:
        raise ValueError(f"{target} actual clause is not preserved verbatim in the dated source-review row")
    if "2026-12-22" not in review.splitlines()[0] or row["checked_on"] != "2026-12-22":
        raise ValueError(f"{target} read date is not tied to the retained 2026-12-22 source review")
    return {"target": target, "source": row["source"], "checked_on": row["checked_on"],
            "clause_id": row["id"], "application": row["application"]}


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--target", required=True)
    parser.add_argument("--source-review", type=Path, default=REVIEW_DEFAULT)
    args = parser.parse_args()
    try:
        result = verify(args.target, args.source_review.expanduser().resolve())
    except (OSError, ValueError) as exc:
        print(json.dumps({"target": args.target, "pass": False, "error": str(exc)}))
        return 1
    print(json.dumps({"target": args.target, "pass": True, **result}, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
