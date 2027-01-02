"""Book Studio bridge to the shared asset-generation route/style composer.

This module keeps book workflows on the project-owned data package instead of
hand-writing style prompts. It returns concrete cover/illustration directions
and, for the default cover workflow, multiple distinct styles from one brief.
"""
from __future__ import annotations

import argparse
import hashlib
import json
from pathlib import Path
import shutil
import subprocess
import sys
from typing import Any

ENGINE = Path(__file__).resolve().parent
REPO_ROOT = ENGINE.parents[5]
GENERATOR = REPO_ROOT / "packages" / "asset-generation" / "bin" / "generation.mjs"


def _node() -> str:
    node = shutil.which("node")
    if not node:
        raise ValueError("art_directions_node_missing: node is required to read packages/asset-generation")
    return node


def compose_directions(
    role: str,
    *,
    title: str,
    subject: str,
    count: int | None = None,
    seed: int = 1,
    book_type: str | None = None,
    styles: list[str] | None = None,
    sets: dict[str, str] | None = None,
    random_axes: list[str] | None = None,
    keep_defaults: bool = False,
    placement: str | None = None,
    trim_width_in: float | None = None,
    trim_height_in: float | None = None,
    route: str | None = None,
    available: str | None = None,
) -> dict[str, Any]:
    if role not in {"cover", "illustration"}:
        raise ValueError("art_directions_role_invalid: role must be cover or illustration")
    if not title.strip() or not subject.strip():
        raise ValueError("art_directions_brief_invalid: title and subject are required")
    if not GENERATOR.is_file():
        raise ValueError("art_directions_generator_missing: packages/asset-generation is not available")
    command = [_node(), str(GENERATOR), "compose", "--role", role, "--title", title, "--subject", subject,
               "--seed", str(seed), "--json"]
    if count is not None:
        command.extend(["--count", str(count)])
    if book_type:
        command.extend(["--book-type", book_type])
    for style in styles or []:
        command.extend(["--style", style])
    for axis, option in (sets or {}).items():
        command.extend(["--set", f"{axis}={option}"])
    for axis in random_axes or []:
        command.extend(["--random", axis])
    if keep_defaults:
        command.append("--keep-defaults")
    if placement:
        command.extend(["--placement", placement])
    if trim_width_in is not None:
        command.extend(["--trim-width-in", str(trim_width_in)])
    if trim_height_in is not None:
        command.extend(["--trim-height-in", str(trim_height_in)])
    if route:
        command.extend(["--route", route])
    if available:
        command.extend(["--available", available])
    result = subprocess.run(command, check=False, capture_output=True, text=True, cwd=REPO_ROOT)
    if result.returncode:
        raise ValueError(f"art_directions_compose_failed: {(result.stderr or result.stdout).strip()[:1500]}")
    try:
        document = json.loads(result.stdout)
    except json.JSONDecodeError as error:
        raise ValueError(f"art_directions_output_invalid: {error}") from error
    if not isinstance(document, dict) or not isinstance(document.get("variants"), list):
        raise ValueError("art_directions_output_invalid: missing variants")
    return document



def compose_illustration_plan(
    *,
    title: str,
    spreads: list[dict[str, Any]],
    style: str,
    seed: int = 1,
    book_type: str | None = None,
    sets: dict[str, str] | None = None,
    keep_defaults: bool = False,
    placement: str = "spread",
    trim_width_in: float | None = None,
    trim_height_in: float | None = None,
    cast: str = "",
) -> dict[str, Any]:
    """Compose one distinct illustration direction per spread with a stable seed.

    The whole book shares one style, pinned form axes and cast prefix so the
    drawing hand stays consistent while every spread gets its own scene.
    """
    if not title.strip():
        raise ValueError("illustration_plan_title_missing: title is required")
    if not isinstance(spreads, list) or not spreads:
        raise ValueError("illustration_plan_spreads_missing: spreads must be a non-empty array")
    seen_ids: set[str] = set()
    seen_scenes: set[str] = set()
    items: list[dict[str, Any]] = []
    for position, spread in enumerate(spreads, 1):
        if not isinstance(spread, dict):
            raise ValueError(f"illustration_plan_spread_invalid: spreads[{position}] must be an object")
        spread_id = spread.get("id")
        scene = spread.get("scene")
        if not isinstance(spread_id, str) or not spread_id.strip() or spread_id in seen_ids:
            raise ValueError(f"illustration_plan_spread_invalid: spreads[{position}].id must be unique and non-empty")
        if not isinstance(scene, str) or not scene.strip():
            raise ValueError(f"illustration_plan_spread_invalid: spreads[{position}].scene is required")
        seen_ids.add(spread_id)
        normalized = " ".join(scene.casefold().split())
        if normalized in seen_scenes:
            raise ValueError(f"illustration_plan_scene_duplicate: {spread_id} repeats another spread scene; assign a unique beat per spread")
        seen_scenes.add(normalized)
        subject = f"{cast.strip()} {scene}".strip() if cast and cast.strip().lower() not in scene.casefold() else scene
        spread_seed = int(hashlib.sha256(f"{seed}:{spread_id}".encode("utf-8")).hexdigest()[:8], 16)
        spread_placement = spread.get("placement") or placement
        direction = compose_directions(
            "illustration",
            title=title,
            subject=subject,
            count=1,
            seed=spread_seed,
            book_type=book_type,
            styles=[style],
            # Roll form once per book. Scene seeds still vary for image generation.
            sets=sets if not items else {axis: value["option"] for axis, value in items[0]["form"].items()},
            keep_defaults=keep_defaults,
            placement=spread_placement,
            trim_width_in=trim_width_in,
            trim_height_in=trim_height_in,
        )
        variant = direction["variants"][0]
        items.append({
            "spread_id": spread_id,
            "page_type": spread.get("page_type"),
            "beat": scene,
            "seed": spread_seed,
            "placement": spread_placement,
            "style_id": variant["style_id"],
            "form": variant["form"],
            "prompt": variant["prompt"],
            "negative": variant["negative"],
            "route": variant["route"],
            "post_routes": variant["post_routes"],
            "image_tools": variant["image_tools"],
            "output": variant["output"],
            "provenance": variant["provenance"],
            "aesthetic_refs": variant["aesthetic_refs"],
        })
    return {
        "schema_version": 1,
        "title": title,
        "style_id": style,
        "book_type": book_type,
        "seed": seed,
        "cast": cast,
        "unique_scene_count": len(seen_scenes),
        "count": len(items),
        "items": items,
    }

def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("brief", type=Path)
    parser.add_argument("--role", choices=("cover", "illustration"), default="cover")
    parser.add_argument("--count", type=int, default=None)
    parser.add_argument("--seed", type=int, default=1)
    parser.add_argument("--book-type")
    parser.add_argument("--style", action="append", default=[])
    parser.add_argument("--set", action="append", default=[], metavar="AXIS=OPTION")
    parser.add_argument("--random", action="append", default=[], metavar="AXIS")
    parser.add_argument("--keep-defaults", action="store_true")
    parser.add_argument("--placement")
    parser.add_argument("--trim-width-in", type=float)
    parser.add_argument("--trim-height-in", type=float)
    parser.add_argument("--route")
    parser.add_argument("--available")
    parser.add_argument("--output", type=Path)
    args = parser.parse_args(argv)
    try:
        brief = json.loads(args.brief.read_text(encoding="utf-8"))
        if not isinstance(brief, dict):
            raise ValueError("brief must be a JSON object")
        sets = {}
        for item in args.set:
            if "=" not in item:
                raise ValueError(f"--set expects AXIS=OPTION, got {item}")
            axis, option = item.split("=", 1)
            sets[axis] = option
        if args.role == "illustration" and isinstance(brief.get("spreads"), list):
            style = args.style[0] if args.style else brief.get("style_id") or brief.get("style")
            if not style:
                raise ValueError("illustration plan brief requires style_id or --style")
            result = compose_illustration_plan(
                title=str(brief.get("title", "")),
                spreads=brief["spreads"],
                style=str(style),
                seed=args.seed,
                book_type=args.book_type or brief.get("book_type"),
                sets=sets,
                keep_defaults=args.keep_defaults,
                placement=args.placement or brief.get("placement") or "spread",
                trim_width_in=args.trim_width_in or brief.get("trim_width_in"),
                trim_height_in=args.trim_height_in or brief.get("trim_height_in"),
                cast=str(brief.get("cast", "")),
            )
        else:
            result = compose_directions(
                args.role,
                title=str(brief.get("title", "")),
                subject=str(brief.get("subject") or brief.get("reader_promise") or brief.get("premise") or ""),
                count=args.count,
                seed=args.seed,
                book_type=args.book_type or brief.get("book_type"),
                styles=args.style,
                sets=sets,
                random_axes=args.random,
                keep_defaults=args.keep_defaults,
                placement=args.placement,
                trim_width_in=args.trim_width_in,
                trim_height_in=args.trim_height_in,
                route=args.route,
                available=args.available,
            )
        text = json.dumps(result, indent=2) + "\n"
        if args.output:
            args.output.parent.mkdir(parents=True, exist_ok=True)
            args.output.write_text(text, encoding="utf-8")
        else:
            print(text, end="")
    except (OSError, json.JSONDecodeError, ValueError) as error:
        print(f"art direction failed: {error}", file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
