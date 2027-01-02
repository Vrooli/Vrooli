#!/usr/bin/env python3
"""Render the API reference table from the generated endpoint manifest."""

from __future__ import annotations

import argparse
import json
import sys
from pathlib import Path

from markdown_table import render_table as render_markdown_table
from markdown_table import replace_marked_section

BEGIN = "<!-- BEGIN GENERATED ENDPOINT TABLE -->"
END = "<!-- END GENERATED ENDPOINT TABLE -->"
SCENARIO_ROOT = Path(__file__).resolve().parent.parent
MANIFEST = SCENARIO_ROOT / ".vrooli/endpoints.json"
REFERENCE = SCENARIO_ROOT / "docs/reference/api-endpoints.md"


def render_table(manifest_path: Path = MANIFEST) -> str:
    data = json.loads(manifest_path.read_text())
    endpoints = data.get("endpoints")
    if not isinstance(endpoints, list) or not endpoints:
        raise ValueError("endpoint manifest must contain a non-empty endpoints list")

    rows = []
    seen = set()
    for endpoint in sorted(endpoints, key=lambda item: (item.get("category", ""), item.get("id", ""))):
        endpoint_id = endpoint.get("id")
        method = endpoint.get("method")
        path = endpoint.get("path")
        summary = endpoint.get("summary")
        if not all(isinstance(value, str) and value for value in (endpoint_id, method, path, summary)):
            raise ValueError("each endpoint requires non-empty id, method, path, and summary")
        if endpoint_id in seen:
            raise ValueError(f"duplicate endpoint id: {endpoint_id}")
        seen.add(endpoint_id)
        rows.append([f"`{method}`", f"`{path}`", summary])

    return render_markdown_table(["Method", "Path", "Summary"], rows)


def replace_block(document: str, table: str) -> str:
    return replace_marked_section(document, BEGIN, END, table)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--write", action="store_true", help="update the endpoint reference")
    mode.add_argument("--check", action="store_true", help="fail if the endpoint reference is stale")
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
