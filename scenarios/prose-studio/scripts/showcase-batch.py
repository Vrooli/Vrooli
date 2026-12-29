#!/usr/bin/env python3
"""Plan source-backed writing comparisons. Use --submit to queue two local drafts per brief."""
import argparse
import json
import subprocess
from pathlib import Path


def plan(rows, situations):
    if not isinstance(rows, list) or not rows:
        raise ValueError("expected a nonempty JSON array of writing briefs")
    for i, row in enumerate(rows, 1):
        if (not isinstance(row, dict) or set(row) - {"context"} != {"situation", "message"}
                or not all(isinstance(v, str) and v.strip() for v in row.values())
                or row["situation"] not in situations):
            raise ValueError(f"item {i} requires a known situation and message, with optional text context")
    return [dict(row, localOnly=True, showcase=True, count=2) for row in rows]


def write(*args):
    return json.loads(subprocess.check_output(["prose-studio", "write", *args, "--json"]))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("briefs", type=Path)
    parser.add_argument("--submit", action="store_true", help="enqueue the validated batch")
    args = parser.parse_args()
    situations = {s["situation"] for s in write("showcase")}
    requests = plan(json.loads(args.briefs.read_text()), situations)
    if not args.submit:
        print(json.dumps(requests, indent=2, ensure_ascii=False))
        return
    for i, request in enumerate(requests, 1):
        run = write("--request-json", json.dumps(request))
        print(json.dumps(dict(item=i, situation=request["situation"], run=run["id"],
                              status=run["status"])), flush=True)


if __name__ == "__main__":
    main()
