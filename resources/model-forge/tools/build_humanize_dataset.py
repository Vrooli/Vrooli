#!/usr/bin/env python3
"""Build a de-slop SFT dataset from a detector corpus: AI text -> human text.

`build_detector_corpus.py` produces rows labeled human (0) and ai (1), grouped by
source document. This tool pairs each AI row with the human paragraph it was
derived from and emits a chat-format SFT row whose task is "make this read like a
person wrote it, keep every fact" — the objective a humanizer is judged on.

Measured on Qwen2.5-1.5B-Instruct (2026-12-18): an anti-slop-only adapter trimmed
slop phrases but overfit into repetitive enumerations and barely moved the
detector. Adding this humanize slice moved held-out mean_ai_likelihood from 0.56
to 0.33 while keeping slop_rate at 0 — see docs/DETECTION.md.

Rows (JSONL): {"messages":[{user},{assistant}], "group"}

Usage:
    build_humanize_dataset.py --corpus corpus.jsonl --out humanize.jsonl --per-group 3
"""
from __future__ import annotations

import argparse
import json
import sys
from collections import defaultdict
from pathlib import Path

INSTRUCTION = ("Rewrite the passage below so it reads like a person wrote it. "
               "Keep every fact and its meaning. Return only the rewritten passage.\n\n")


class HumanizeError(RuntimeError):
    """A user-facing humanize-dataset contract failure."""


def parse_args(argv: list[str]) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Build a de-slop (AI->human) SFT dataset")
    parser.add_argument("--corpus", required=True, help="labeled detector corpus JSONL")
    parser.add_argument("--out", required=True)
    parser.add_argument("--per-group", type=int, default=3, help="max AI->human pairs per source document")
    return parser.parse_args(argv)


def main(argv: list[str]) -> int:
    args = parse_args(argv)
    rows: list[dict] = []
    path = Path(args.corpus)
    if not path.is_file():
        raise HumanizeError(f"corpus does not exist: {path}")
    with path.open("r", encoding="utf-8") as handle:
        for number, line in enumerate(handle, start=1):
            line = line.strip()
            if not line:
                continue
            try:
                row = json.loads(line)
            except json.JSONDecodeError as exc:
                raise HumanizeError(f"{path}:{number}: invalid JSON: {exc}") from exc
            if "label" not in row or "text" not in row or "group" not in row:
                raise HumanizeError(f"{path}:{number}: row needs text, label and group")
            rows.append(row)

    humans: dict[str, str] = {}
    for row in rows:
        if row["label"] in (0, "0", "human"):
            humans.setdefault(str(row["group"]), row["text"])

    used: dict[str, int] = defaultdict(int)
    out_rows: list[dict] = []
    for row in rows:
        if row["label"] not in (1, "1", "ai"):
            continue
        group = str(row["group"])
        if group not in humans or used[group] >= args.per_group:
            continue
        used[group] += 1
        out_rows.append({
            "messages": [
                {"role": "user", "content": INSTRUCTION + row["text"]},
                {"role": "assistant", "content": humans[group]},
            ],
            "group": group,
        })
    if not out_rows:
        raise HumanizeError("no humanize pairs built; does the corpus carry human and ai rows in the same group?")

    out = Path(args.out)
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text("".join(json.dumps(row, ensure_ascii=False) + "\n" for row in out_rows), encoding="utf-8")
    print(json.dumps({"rows": len(out_rows), "groups": len({r['group'] for r in out_rows}), "out": str(out)}, indent=2))
    return 0


if __name__ == "__main__":
    try:
        raise SystemExit(main(sys.argv[1:]))
    except HumanizeError as error:
        print(f"build_humanize_dataset: {error}", file=sys.stderr)
        raise SystemExit(1)
