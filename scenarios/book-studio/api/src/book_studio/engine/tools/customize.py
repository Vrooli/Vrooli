#!/usr/bin/env python3
"""Versioned shared customization state for preview, package export and NB7 covers."""
from __future__ import annotations
import argparse
import json
from pathlib import Path
import sys

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT))
from build_interior import validate_customization


def read_json(path: Path):
    return json.loads(path.read_text(encoding="utf-8"))


def write_json(path: Path, value: dict):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(value, indent=2, sort_keys=True) + "\n", encoding="utf-8")


def load_state(path: Path) -> dict:
    state = read_json(path)
    if state.get("schema_version") != 1 or not isinstance(state.get("active"), dict):
        raise ValueError("invalid customization session state")
    validate_customization(state["active"])
    return state


def bump(old: dict, new: dict) -> dict:
    value = json.loads(json.dumps(new))
    value["revision"] = old["revision"] + 1
    return validate_customization(value)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=("init", "status", "edit", "preset", "save", "reopen", "undo", "reset", "import", "export"))
    parser.add_argument("--state", type=Path, required=True)
    parser.add_argument("--name")
    parser.add_argument("--config", type=Path)
    parser.add_argument("--font-family", choices=("Georgia", "Arial"))
    parser.add_argument("--accent")
    parser.add_argument("--paper")
    parser.add_argument("--design-id")
    parser.add_argument("--ornament", choices=("plain", "decorated"))
    parser.add_argument("--ink-mode", choices=("standard", "low_ink"))
    parser.add_argument("--cover-family")
    parser.add_argument("--cover-composition")
    parser.add_argument("--cover-art-asset")
    parser.add_argument("--cover-clear-art", action="store_true")
    parser.add_argument("--cover-display-font")
    parser.add_argument("--cover-body-font")
    parser.add_argument("--cover-palette-accent")
    parser.add_argument("--cover-palette-paper")
    args = parser.parse_args()
    try:
        if args.command == "init":
            base = validate_customization(read_json(args.config or ROOT / "customizations/default.json"))
            write_json(args.state, {"schema_version": 1, "active": base, "undo": [], "saved": {}})
            print(json.dumps({"active": base}, sort_keys=True))
            return 0
        state = load_state(args.state)
        if args.command == "status":
            print(json.dumps(state, sort_keys=True))
            return 0
        if args.command == "save":
            if not args.name:
                raise ValueError("save requires --name")
            state["saved"][args.name] = state["active"]
        else:
            if args.command not in {"save", "undo", "export"}:
                state["undo"].append(state["active"])
            if args.command == "edit":
                candidate = json.loads(json.dumps(state["active"]))
                for key, value in (("font_family", args.font_family), ("accent", args.accent), ("paper", args.paper), ("design_id", args.design_id), ("ornament", args.ornament), ("ink_mode", args.ink_mode)):
                    if value is not None:
                        candidate["style"][key] = value
                for key, value in (("family", args.cover_family), ("composition", args.cover_composition)):
                    if value is not None:
                        candidate["cover"][key] = value
                for key, value in (("display", args.cover_display_font), ("body", args.cover_body_font)):
                    if value is not None:
                        candidate["cover"]["type_pairing"][key] = value
                for key, value in (("accent", args.cover_palette_accent), ("paper", args.cover_palette_paper)):
                    if value is not None:
                        candidate["cover"]["palette"][key] = value
                if args.cover_art_asset is not None:
                    candidate["cover"]["art_asset"] = args.cover_art_asset
                elif args.cover_clear_art:
                    candidate["cover"]["art_asset"] = None
                # Shared type/color controls affect both interior and jacket;
                # dedicated cover flags can override them in the same command.
                if args.font_family:
                    candidate["cover"]["type_pairing"]["body"] = args.font_family
                if args.accent:
                    candidate["cover"]["palette"]["accent"] = args.accent
                if args.paper:
                    candidate["cover"]["palette"]["paper"] = args.paper
                if args.ornament:
                    candidate["cover"]["variants"]["decorated"] = args.ornament == "decorated"
                    candidate["cover"]["variants"]["plain"] = args.ornament == "plain"
                if args.ink_mode:
                    candidate["cover"]["variants"]["low_ink"] = args.ink_mode == "low_ink"
                state["active"] = bump(state["active"], candidate)
            elif args.command == "preset":
                if not args.name:
                    raise ValueError("preset requires --name")
                preset = validate_customization(read_json(args.config or ROOT / "customizations" / f"{args.name}.json"))
                candidate = json.loads(json.dumps(state["active"]))
                candidate["style"] = preset["style"]
                candidate["cover"] = preset["cover"]
                candidate["id"] = preset["id"]
                state["active"] = bump(state["active"], candidate)
            elif args.command == "reopen":
                if args.name not in state["saved"]:
                    raise ValueError(f"no saved customization named {args.name!r}")
                state["active"] = bump(state["active"], state["saved"][args.name])
            elif args.command == "undo":
                if not state["undo"]:
                    raise ValueError("undo history is empty")
                previous = state["undo"].pop()
                # Undo consumes the previous state, but retains monotonic revisions.
                state["active"] = bump(state["active"], previous)
            elif args.command == "reset":
                default = validate_customization(read_json(ROOT / "customizations/default.json"))
                state["active"] = bump(state["active"], default)
            elif args.command == "import":
                if not args.config:
                    raise ValueError("import requires --config")
                state["active"] = bump(state["active"], validate_customization(read_json(args.config)))
            elif args.command == "export":
                if not args.config:
                    raise ValueError("export requires --config destination")
                write_json(args.config, state["active"])
                print(json.dumps({"exported": str(args.config), "id": state["active"]["id"], "revision": state["active"]["revision"]}, sort_keys=True))
                return 0
        write_json(args.state, state)
        print(json.dumps({"active": state["active"], "saved_names": sorted(state["saved"])}, sort_keys=True))
        return 0
    except (OSError, ValueError, json.JSONDecodeError) as exc:
        print(f"customization failed: {exc}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    raise SystemExit(main())
