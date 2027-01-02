#!/usr/bin/env python3
"""Render scenario CLI commands from the owner CLI manifest."""

from __future__ import annotations

import argparse
import json
import sys
from pathlib import Path

from markdown_table import render_table
from markdown_table import replace_marked_section

BEGIN = "<!-- BEGIN GENERATED CLI COMMAND TABLE -->"
END = "<!-- END GENERATED CLI COMMAND TABLE -->"
SCENARIO_ROOT = Path(__file__).resolve().parent.parent
CONTRACT = json.loads((SCENARIO_ROOT.parents[1] / ".vrooli/repo-contract.json").read_text())
MANIFEST = SCENARIO_ROOT / CONTRACT["scenario"]["well_known_paths"]["cli_manifest"]
REFERENCE = SCENARIO_ROOT / "docs/reference/cli-commands.md"


def render_commands(manifest_path: Path = MANIFEST) -> str:
    manifest = json.loads(manifest_path.read_text())
    groups = manifest.get("groups")
    if not isinstance(groups, list) or not groups:
        raise ValueError("CLI manifest must contain a non-empty groups list")

    rows = []
    seen = set()
    for group in groups:
        group_name = group.get("name")
        if not isinstance(group_name, str) or not group_name:
            raise ValueError("each CLI group requires a name")
        commands = group.get("commands")
        if not isinstance(commands, list):
            raise ValueError(f"CLI group {group_name} requires a commands list")
        for command in commands:
            name = command.get("name")
            description = command.get("description")
            binding = command.get("binding")
            if not isinstance(name, str) or not name or not isinstance(description, str) or not description:
                raise ValueError(f"each command in {group_name} requires a name and description")
            key = f"{group_name} {name}"
            if key in seen:
                raise ValueError(f"duplicate CLI command: {key}")
            seen.add(key)

            arguments = [f"<{value['name']}>" for value in command.get("positionals", [])]
            arguments.extend(f"--{value['name']}" for value in command.get("flags", []))
            argument_text = ", ".join(arguments) if arguments else "—"
            if binding and binding.get("kind") == "connect-rpc":
                owner = f"{binding.get('service', '')}.{binding.get('method', '')}"
                if owner.endswith(".") or owner.startswith("."):
                    raise ValueError(f"incomplete Connect binding for {key}")
            else:
                owner = "local"
            rows.append([f"architecture-cartographer {key}", description, argument_text, owner])

    return render_table(["Command", "Purpose", "Arguments", "Owner"], rows)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--write", action="store_true", help="update the CLI command reference")
    mode.add_argument("--check", action="store_true", help="fail if the CLI command reference is stale")
    parser.add_argument("--manifest", type=Path, default=MANIFEST)
    parser.add_argument("--reference", type=Path, default=REFERENCE)
    args = parser.parse_args()

    try:
        before = args.reference.read_text()
        table = render_commands(args.manifest)
        after = replace_marked_section(before, BEGIN, END, table)
    except (OSError, json.JSONDecodeError, ValueError) as error:
        print(f"CLI table: {error}", file=sys.stderr)
        return 2

    if args.write:
        args.reference.write_text(after)
        return 0
    if after != before:
        print("CLI table is stale; run `make cli-docs`", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
