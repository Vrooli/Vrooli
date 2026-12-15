"""Validate and compile the data contract for a picture-book dummy."""
from __future__ import annotations

import json
import hashlib
from pathlib import Path
import re
import sys
from typing import Any

ENGINE = Path(__file__).resolve().parents[1]
PLAN_FILE = ENGINE / "data" / "page-plans.json"
LAYOUT_FILE = ENGINE / "layout" / "picture_book_layouts.json"


def _read_json(path: Path) -> dict[str, Any]:
    value = json.loads(path.read_text(encoding="utf-8"))
    if not isinstance(value, dict):
        raise ValueError(f"picture_book_data_invalid: {path.name} must contain an object")
    return value


def load_catalogs() -> tuple[dict[str, Any], dict[str, Any]]:
    return _read_json(PLAN_FILE), _read_json(LAYOUT_FILE)


def compile_picture_book(source: dict[str, Any], plans: dict[str, Any], layouts: dict[str, Any]) -> dict[str, Any]:
    """Resolve spread layout IDs/zones and enforce the 14-spread dummy contract.

    This is a deterministic layout manifest, not a PDF renderer. A renderer can
    consume this resolved contract without re-implementing editorial checks.
    """
    plan_rows = plans.get("plans")
    layout_rows = layouts.get("layouts")
    if not isinstance(plan_rows, list) or not isinstance(layout_rows, list):
        raise ValueError("picture_book_catalog_invalid: plans and layouts must be arrays")
    plan = next((row for row in plan_rows if isinstance(row, dict) and row.get("id") == source.get("page_plan_id")), None)
    if plan is None:
        raise ValueError("picture_book_page_plan_unknown")
    if source.get("schema_version") != 1 or source.get("kind") != "picture-book":
        raise ValueError("picture_book_source_invalid: unsupported schema or kind")
    spreads = source.get("spreads")
    if not isinstance(spreads, list) or len(spreads) != plan.get("spread_count"):
        raise ValueError(f"picture_book_spread_count_invalid: expected {plan.get('spread_count')} spreads")
    for field in ("page_count", "front_matter_pages", "spread_count", "pages_per_spread", "back_matter_pages"):
        value = plan.get(field)
        if isinstance(value, bool) or not isinstance(value, int) or value < 0:
            raise ValueError(f"picture_book_page_plan_invalid: {field} must be a non-negative integer")
    if plan["spread_count"] < 1 or plan["pages_per_spread"] < 1:
        raise ValueError("picture_book_page_plan_invalid: at least one spread page is required")
    expected_pages = plan.get("front_matter_pages", 0) + len(spreads) * plan.get("pages_per_spread", 0) + plan.get("back_matter_pages", 0)
    if expected_pages != plan.get("page_count") or source.get("page_count") != expected_pages:
        raise ValueError("picture_book_page_count_invalid: source does not match its page plan")

    layout_by_id = {row.get("id"): row for row in layout_rows if isinstance(row, dict) and isinstance(row.get("id"), str)}
    allowed_styles = set(plan.get("paragraph_styles", []))
    if len(allowed_styles) != 1:
        raise ValueError("picture_book_page_plan_invalid: exactly one paragraph style is required")
    resolved: list[dict[str, Any]] = []
    previous_layout = None
    used_layouts: set[str] = set()
    spread_ids: set[str] = set()
    for index, spread in enumerate(spreads, start=1):
        label = f"spreads[{index}]"
        if not isinstance(spread, dict):
            raise ValueError(f"picture_book_spread_invalid: {label} must be an object")
        spread_id = spread.get("id")
        if not isinstance(spread_id, str) or not spread_id.strip() or spread_id in spread_ids:
            raise ValueError(f"picture_book_spread_invalid: {label}.id must be unique and non-empty")
        spread_ids.add(spread_id)
        layout_id = spread.get("layout_id")
        layout = layout_by_id.get(layout_id)
        if layout is None:
            raise ValueError(f"picture_book_layout_unknown: {label} references {layout_id!r}")
        if plan.get("adjacent_layouts_differ") and layout_id == previous_layout:
            raise ValueError(f"picture_book_adjacent_layout_repeat: {label} repeats {layout_id!r}")
        zone = spread.get("zone_choice")
        zones = layout.get("zones")
        if not isinstance(zones, dict) or zone not in zones:
            raise ValueError(f"picture_book_zone_unknown: {label} layout {layout_id!r} has no zone {zone!r}")
        zone_rect = zones[zone]
        if not isinstance(zone_rect, dict) or set(zone_rect) != {"x", "y", "width", "height"}:
            raise ValueError(f"picture_book_zone_invalid: {label} must resolve to a normalized rectangle")
        if any(isinstance(zone_rect[key], bool) or not isinstance(zone_rect[key], (int, float)) for key in zone_rect):
            raise ValueError(f"picture_book_zone_invalid: {label} rectangle values must be numbers")
        x, y, width, height = (zone_rect[key] for key in ("x", "y", "width", "height"))
        if x < 0 or y < 0 or width <= 0 or height <= 0 or x + width > 1 or y + height > 1:
            raise ValueError(f"picture_book_zone_invalid: {label} rectangle must fit inside the spread")
        style = spread.get("paragraph_style")
        if style not in allowed_styles:
            raise ValueError(f"picture_book_paragraph_style_unknown: {label} uses {style!r}")
        copy = spread.get("copy")
        if not isinstance(copy, str) or not copy.strip():
            raise ValueError(f"picture_book_copy_invalid: {label}.copy must be non-empty text")
        art = spread.get("art_reference")
        if art is not None:
            if not isinstance(art, dict):
                raise ValueError(f"picture_book_art_reference_invalid: {label}.art_reference must be an object")
            asset_path = art.get("path")
            if not isinstance(asset_path, str) or not asset_path.strip() or Path(asset_path).is_absolute() or ".." in Path(asset_path).parts:
                raise ValueError(f"picture_book_art_reference_invalid: {label} needs a relative portable art path")
            asset = (ENGINE / asset_path).resolve()
            if not asset.is_relative_to(ENGINE.resolve()) or not asset.is_file():
                raise ValueError(f"picture_book_art_reference_missing: {label} art file does not resolve")
            asset_sha = art.get("sha256")
            if not isinstance(asset_sha, str) or not re.fullmatch(r"[a-f0-9]{64}", asset_sha) or hashlib.sha256(asset.read_bytes()).hexdigest() != asset_sha:
                raise ValueError(f"picture_book_art_reference_invalid: {label} art file hash does not match")
            for field in ("asset_id", "origin", "rights", "alt", "prompt", "model", "source_version"):
                if not isinstance(art.get(field), str) or not art[field].strip():
                    raise ValueError(f"picture_book_art_reference_invalid: {label} needs provenance field {field}")
            seed = art.get("seed")
            if not ((isinstance(seed, str) and seed.strip()) or (isinstance(seed, int) and not isinstance(seed, bool))):
                raise ValueError(f"picture_book_art_reference_invalid: {label} needs a string or integer seed")
            for field in ("source_artifact_sha256", "source_manifest_sha256"):
                if not isinstance(art.get(field), str) or not re.fullmatch(r"[a-f0-9]{64}", art[field]):
                    raise ValueError(f"picture_book_art_reference_invalid: {label} needs provenance hash {field}")
            if isinstance(art.get("dpi"), bool) or not isinstance(art.get("dpi"), int) or art["dpi"] < 1:
                raise ValueError(f"picture_book_art_reference_invalid: {label} needs a positive source DPI")
            area = layout.get("art_area_fraction")
            if not isinstance(area, (int, float)) or isinstance(area, bool) or not 0 <= area <= 1 or area < plan.get("minimum_art_area_fraction", 0):
                raise ValueError(f"picture_book_art_coverage_invalid: {label} art area is below plan minimum")
        elif layout.get("art_area_fraction") != 0:
            raise ValueError(f"picture_book_art_reference_missing: {label} uses an art layout without art")
        resolved.append({
            "spread_id": spread.get("id", f"spread-{index:02d}"),
            "layout_id": layout_id,
            "art_reference": art,
            "zone_choice": zone,
            "zone": zones[zone],
            "paragraph_style": style,
            "copy": copy,
            "art_area_fraction": layout.get("art_area_fraction"),
        })
        previous_layout = layout_id
        used_layouts.add(layout_id)

    minimum_layouts = plan.get("minimum_distinct_layouts", 1)
    if len(used_layouts) < minimum_layouts:
        raise ValueError(f"picture_book_layout_variety_invalid: expected {minimum_layouts} distinct layouts")
    return {
        "source_id": source.get("id"),
        "page_plan_id": plan["id"],
        "page_count": expected_pages,
        "spread_count": len(resolved),
        "distinct_layout_count": len(used_layouts),
        "spreads": resolved,
    }


def renderer_source(source: dict[str, Any], compiled: dict[str, Any] | None = None) -> dict[str, Any]:
    """Adapt validated spreads to Book Studio's canonical print source."""
    compiled = compiled or compile_picture_book(source, *load_catalogs())
    figures_by_id = {}
    chapters = []
    for index, spread in enumerate(compiled["spreads"], start=1):
        art = spread["art_reference"]
        figures_by_id[art["asset_id"]] = {
            "id": art["asset_id"],
            "path": art["path"],
            "sha256": art["sha256"],
            "origin": art["origin"],
            "rights": art["rights"],
            "dpi": art["dpi"],
            "alt": art["alt"],
            "prompt": art["prompt"],
            "model": art["model"],
            "seed": art["seed"],
        }
        chapters.extend((
            {
                "title": f"Spread {index:02d} art",
                "sections": [{"type": "figure", "asset_id": art["asset_id"], "caption": "", "alt": art["alt"], "placement": "bleed", "width_pct": 100, "page_break": "avoid", "crop": "center", "ink": "colour"}],
            },
            {
                "title": f"Spread {index:02d} text",
                "sections": [{"type": "paragraph", "text": spread["copy"]}],
            },
        ))
    return {
        "schema_version": 1,
        "title": source["title"],
        "subtitle": source["subtitle"],
        "reader_promise": source["reader_promise"],
        "title_page_style": "reader",
        "language": "en",
        "trim": {"width_in": 5.0, "height_in": 5.0, "margin_in": 0.5},
        "provenance": {
            "content_origin": "Source copy and image layers resolved from the hash-pinned private review artifact.",
            "generated_with_ai": False,
            "external_assets": [
                {"id": figure["id"], "origin": figure["origin"], "license_or_permission": figure["rights"], "use": "picture-book spread artwork", "sha256": figure["sha256"]}
                for figure in figures_by_id.values()
            ],
        },
        "figures": list(figures_by_id.values()),
        "print": {"min_dpi": 300, "max_ink_coverage_pct": 35},
        "front_matter": source["front_matter"],
        "chapters": chapters,
        "back_matter": source["back_matter"],
        "claims": [],
        "answer_key": [],
    }


def render_picture_book_html(source: dict[str, Any]) -> tuple[str, dict[str, Any]]:
    """Compile a source model with the production Book Studio HTML renderer."""
    if str(ENGINE) not in sys.path:
        sys.path.insert(0, str(ENGINE))
    from build_interior import build, validate_customization

    compiled = compile_picture_book(source, *load_catalogs())
    data = renderer_source(source, compiled)
    page_width = data["trim"]["width_in"]
    page_height = data["trim"]["height_in"]
    customization = validate_customization(_read_json(ENGINE / "customizations" / "default.json"))
    customization["style"]["reading_level"] = "picture-book"
    document = build(data, layout="picture-book", customization=customization)
    for index, spread in enumerate(compiled["spreads"], start=1):
        art_chapter = index * 2 - 1
        text_chapter = index * 2
        for chapter_number in (art_chapter, text_chapter):
            chapter_marker = f'class="page chapter" id="chapter-{chapter_number}"'
            layout_class = f'layout-{spread["layout_id"]}'
            if document.count(chapter_marker) != 1:
                raise ValueError(f"picture_book_render_contract_invalid: missing unique chapter anchor for spread {index}")
            document = document.replace(chapter_marker, f'class="page chapter {layout_class}" id="chapter-{chapter_number}"')
        needle = f'data-source-id="chapter-{text_chapter}/section-1"'
        zone = spread["zone"]
        x, y, width, height = (zone[field] for field in ("x", "y", "width", "height"))
        if x + width / 2 < 0.5:
            page_side = "left"
            local_x, local_width = x * 2, width * 2
        else:
            page_side = "right"
            page_left, page_right = max(x, 0.5), min(x + width, 1.0)
            if page_right <= page_left:
                raise ValueError(f"picture_book_render_contract_invalid: text zone for spread {index} misses its page")
            local_x, local_width = (page_left - 0.5) * 2, (page_right - page_left) * 2
        zone_style = (
            f"padding-top:{y * page_height:g}in;margin-left:{local_x * page_width:g}in;"
            f"width:{local_width * page_width:g}in;height:{(y + height) * page_height:g}in"
        )
        replacement = needle + f' class="zone-{spread["zone_choice"]}" data-page-side="{page_side}" style="{zone_style}"'
        if document.count(needle) != 1:
            raise ValueError(f"picture_book_render_contract_invalid: missing unique copy anchor for spread {index}")
        document = document.replace(needle, replacement)
    return document, compiled
