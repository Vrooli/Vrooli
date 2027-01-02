#!/usr/bin/env python3
"""Render the API route reference from the generated endpoint manifest."""

from __future__ import annotations

import argparse
import json
import sys
from pathlib import Path

BEGIN = "<!-- BEGIN GENERATED ENDPOINT TABLE -->"
END = "<!-- END GENERATED ENDPOINT TABLE -->"
SCENARIO_ROOT = Path(__file__).resolve().parent.parent
MANIFEST = SCENARIO_ROOT / ".vrooli/endpoints.json"
REFERENCE = SCENARIO_ROOT / "docs/reference/api-endpoints.md"


def render_table(manifest_path: Path = MANIFEST) -> str:
    endpoints = json.loads(manifest_path.read_text()).get("endpoints")
    if not isinstance(endpoints, list) or not endpoints:
        raise ValueError("endpoint manifest must contain a non-empty endpoints list")

    rows = []
    seen = set()
    for endpoint in sorted(endpoints, key=lambda item: (item.get("category", ""), item.get("id", ""))):
        endpoint_id, method = endpoint.get("id"), endpoint.get("method")
        path, summary = endpoint.get("path"), endpoint.get("summary")
        if not all(isinstance(value, str) and value for value in (endpoint_id, method, path, summary)):
            raise ValueError("each endpoint requires non-empty id, method, path, and summary")
        if endpoint_id in seen:
            raise ValueError(f"duplicate endpoint id: {endpoint_id}")
        seen.add(endpoint_id)
        rest = endpoint.get("rest_exception")
        if rest:
            reason = rest.get("reason")
            if not reason:
                raise ValueError(f"REST endpoint {endpoint_id} has no exception reason")
            transport = f"REST · {reason}"
        elif path.startswith("/vrooli."):
            transport = "Connect-RPC"
        else:
            raise ValueError(f"endpoint {endpoint_id} has an untagged literal REST path")
        cells = [method, path, summary, transport]
        escaped = [str(value).replace("|", "\\|").replace("\n", " ") for value in cells]
        rows.append("| " + " | ".join(f"`{escaped[0]}`" if i == 0 else f"`{value}`" if i == 1 else value for i, value in enumerate(escaped)) + " |")

    return "\n".join(
        [
            "| Method | Path | Summary | Transport |",
            "|---|---|---|---|",
            *rows,
        ]
    )


def replace_block(document: str, table: str) -> str:
    if document.count(BEGIN) != 1 or document.count(END) != 1:
        raise ValueError("endpoint reference must contain exactly one generated-table marker pair")
    start = document.index(BEGIN) + len(BEGIN)
    finish = document.index(END)
    if finish < start:
        raise ValueError("generated-table markers are out of order")
    return document[:start] + "\n" + table + "\n" + document[finish:]


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--write", action="store_true", help="update the API endpoint reference")
    mode.add_argument("--check", action="store_true", help="fail if the API endpoint reference is stale")
    parser.add_argument("--manifest", type=Path, default=MANIFEST)
    parser.add_argument("--reference", type=Path, default=REFERENCE)
    args = parser.parse_args()

    try:
        before = args.reference.read_text()
        after = replace_block(before, render_table(args.manifest))
    except (OSError, json.JSONDecodeError, ValueError) as error:
        print(f"endpoint table: {error}", file=sys.stderr)
        return 2

    if args.write:
        args.reference.write_text(after)
        return 0
    if after != before:
        print("endpoint table is stale; run `make endpoint-docs`", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
