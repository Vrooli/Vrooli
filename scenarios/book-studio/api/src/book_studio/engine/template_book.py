#!/usr/bin/env python3
"""Compile and render a template-driven, spread-led book from book-interiors data.

This is the page-plan-first path for picture-led books. The older flow chassis
in build_interior.py remains for planners, journals and workbooks whose pages
flow; this renderer composes each spread from template page types, keeps live
type in declared quiet zones, measures worst-pixel contrast on the actual art,
and exports one physical page per sheet for print.
"""
from __future__ import annotations

import argparse
import base64
import hashlib
import html
import json
import math
from pathlib import Path
import sys
from typing import Any

from PIL import Image

ENGINE = Path(__file__).resolve().parent
if str(ENGINE) not in sys.path:
    sys.path.insert(0, str(ENGINE))

import book_interiors
from layout import TEMPLATE_PATH
from platforms import inside_gutter

PAGE_GEOMETRY_FILE = ENGINE / "layout" / "book_type_pages.json"
INK_DARK = (23, 33, 43)
INK_LIGHT = (255, 248, 232)
PAPER = (243, 243, 241)
WASH_OPACITY = 0.7


def fail(message: str) -> None:
    raise ValueError(message)


def _read_json(path: Path) -> dict[str, Any]:
    try:
        value = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as error:
        fail(f"book_type_geometry_unavailable: {path.name}: {error}")
    if not isinstance(value, dict):
        fail(f"book_type_geometry_invalid: {path.name} must contain an object")
    return value


def page_geometry_catalog() -> dict[str, Any]:
    return _read_json(PAGE_GEOMETRY_FILE)


def _relative_rgb(luminance: float, rgb: tuple[int, int, int]) -> float:
    return luminance


def _luminance(rgb: tuple[float, float, float]) -> float:
    channels = []
    for value in rgb:
        c = value / 255.0
        channels.append(c / 12.92 if c <= 0.03928 else ((c + 0.055) / 1.055) ** 2.4)
    return 0.2126 * channels[0] + 0.7152 * channels[1] + 0.0722 * channels[2]


def contrast_ratio(a: tuple[float, float, float], b: tuple[float, float, float]) -> float:
    la, lb = _luminance(a), _luminance(b)
    lighter, darker = max(la, lb), min(la, lb)
    return (lighter + 0.05) / (darker + 0.05)


def _blend(background: tuple[int, int, int], overlay: tuple[int, int, int], alpha: float) -> tuple[float, float, float]:
    return tuple(overlay[i] * alpha + background[i] * (1 - alpha) for i in range(3))


def _cover_source_box(image_w: int, image_h: int, target_w: float, target_h: float) -> tuple[float, float, float, float]:
    """Return the centered source rectangle (x, y, w, h) that covers the target."""
    if image_w <= 0 or image_h <= 0 or target_w <= 0 or target_h <= 0:
        fail("book_type_art_dimensions_invalid")
    target_aspect = target_w / target_h
    image_aspect = image_w / image_h
    if image_aspect > target_aspect:
        crop_w = image_h * target_aspect
        crop_h = float(image_h)
        x0 = (image_w - crop_w) / 2
        y0 = 0.0
    else:
        crop_w = float(image_w)
        crop_h = image_w / target_aspect
        x0 = 0.0
        y0 = (image_h - crop_h) / 2
    return x0, y0, crop_w, crop_h


def _zone_source_box(image: Image.Image, zone: dict[str, float], trim: dict[str, float], mode: str,
                     art_page: str | None = None) -> tuple[int, int, int, int]:
    """Map a normalized spread zone to the source pixels that sit behind it."""
    image_w, image_h = image.size
    spread_w, spread_h = trim["width"] * 2, trim["height"]
    if mode in {"spread-art", "panel-grid"} or zone.get("_spread") is True:
        x0, y0, crop_w, crop_h = _cover_source_box(image_w, image_h, spread_w, spread_h)
        left = x0 + zone["x"] * crop_w
        top = y0 + zone["y"] * crop_h
        width = zone["width"] * crop_w
        height = zone["height"] * crop_h
    else:
        # A single-page art placement: the zone sits on the paper page unless
        # the caller explicitly asks for the art page.
        x0, y0, crop_w, crop_h = _cover_source_box(image_w, image_h, trim["width"], trim["height"])
        local_x = zone["x"] if zone["x"] < 0.5 else zone["x"] - 0.5
        local_x = max(0.0, min(1.0, local_x * 2))
        local_y = zone["y"]
        left = x0 + local_x * crop_w
        top = y0 + local_y * crop_h
        width = (zone["width"] * 2) * crop_w
        height = zone["height"] * crop_h
    return (
        max(0, min(image_w - 1, int(math.floor(left)))),
        max(0, min(image_h - 1, int(math.floor(top)))),
        max(1, min(image_w, int(math.ceil(width)))),
        max(1, min(image_h, int(math.ceil(height)))),
    )


def measure_zone_contrast(image_path: Path, zone: dict[str, float], trim: dict[str, float],
                          mode: str, ink: tuple[int, int, int] = INK_DARK,
                          *, spread_coordinates: bool = False, wash: bool = False) -> dict[str, Any]:
    """Measure worst-pixel WCAG contrast under a text zone on the final art.

    Returns the minimum contrast across sampled pixels after optional paper
    wash blending. A mean is never used: the least legible pixel decides.
    """
    with Image.open(image_path) as source:
        image = source.convert("RGB")
        query_zone = dict(zone)
        if spread_coordinates:
            query_zone["_spread"] = True
        left, top, width, height = _zone_source_box(image, query_zone, trim, mode)
        region = image.crop((left, top, left + width, top + height))
        # Evaluate real pixels (bounded by a deterministic stride for huge art)
        # rather than an averaged thumbnail, which can hide a bright/dark detail.
        total = region.width * region.height
        step = max(1, int(math.ceil(math.sqrt(total / 250_000))))
        worst = 21.0
        worst_pixel = None
        samples = 0
        ink_rel = []
        for channel in ink:
            c = channel / 255.0
            ink_rel.append(c / 12.92 if c <= 0.03928 else ((c + 0.055) / 1.055) ** 2.4)
        ink_luminance = 0.2126 * ink_rel[0] + 0.7152 * ink_rel[1] + 0.0722 * ink_rel[2]
        for y in range(0, region.height, step):
            for x in range(0, region.width, step):
                pixel = region.getpixel((x, y))
                if wash:
                    background = tuple(PAPER[i] * WASH_OPACITY + pixel[i] * (1 - WASH_OPACITY) for i in range(3))
                else:
                    background = pixel
                rel = []
                for channel in background:
                    c = channel / 255.0
                    rel.append(c / 12.92 if c <= 0.03928 else ((c + 0.055) / 1.055) ** 2.4)
                background_luminance = 0.2126 * rel[0] + 0.7152 * rel[1] + 0.0722 * rel[2]
                ratio = (max(ink_luminance, background_luminance) + 0.05) / (min(ink_luminance, background_luminance) + 0.05)
                if ratio < worst:
                    worst = ratio
                    worst_pixel = pixel
                samples += 1
        if not samples:
            fail("book_type_contrast_region_empty")
        return {
            "worst_contrast": round(worst, 3),
            "ink_rgb": list(ink),
            "wash": wash,
            "region_px": [left, top, width, height],
            "worst_source_pixel": list(worst_pixel) if worst_pixel else None,
            "samples": samples,
        }


def choose_zone_ink(image_path: Path, zone: dict[str, float], trim: dict[str, float],
                    mode: str, *, spread_coordinates: bool = False,
                    container: str | None = None) -> dict[str, Any]:
    """Pick dark/light ink by worst-pixel contrast, then a flat wash if needed."""
    if mode not in {"spread-art", "panel-grid"}:
        # Text sits on the declared paper page, not on the art page.
        ratio = contrast_ratio(INK_DARK, PAPER)
        return {"worst_contrast": round(ratio, 3), "ink_rgb": list(INK_DARK), "wash": False,
                "region_px": None, "worst_source_pixel": None, "samples": 1,
                "ink": "dark", "needs_wash": False, "container": None}
    if container in {"circle-wash", "wash"}:
        # The wash is part of the declared container; measure against the
        # effective paper surface, not raw art.
        result = measure_zone_contrast(image_path, zone, trim, mode, INK_DARK,
                                       spread_coordinates=spread_coordinates, wash=True)
        result.update({"ink": "dark", "needs_wash": container == "wash", "container": container})
        return result
    dark = measure_zone_contrast(image_path, zone, trim, mode, INK_DARK,
                                 spread_coordinates=spread_coordinates)
    light = measure_zone_contrast(image_path, zone, trim, mode, INK_LIGHT,
                                  spread_coordinates=spread_coordinates)
    best = dark if dark["worst_contrast"] >= light["worst_contrast"] else light
    ink_name = "dark" if best is dark else "light"
    if best["worst_contrast"] < 4.5:
        washed = measure_zone_contrast(image_path, zone, trim, mode, INK_DARK,
                                       spread_coordinates=spread_coordinates, wash=True)
        if washed["worst_contrast"] > best["worst_contrast"]:
            washed.update({"ink": "dark", "needs_wash": True, "container": "wash"})
            return washed
    best.update({"ink": ink_name, "needs_wash": False, "container": None})
    return best


def validate_art_reference(art: object, label: str) -> dict[str, Any]:
    if not isinstance(art, dict):
        fail(f"template_book_art_reference_invalid: {label} must be an object")
    for field in ("asset_id", "path", "sha256", "origin", "rights", "alt", "prompt", "model"):
        if not isinstance(art.get(field), str) or not art[field].strip():
            fail(f"template_book_art_reference_invalid: {label} needs {field}")
    if not isinstance(art.get("sha256"), str) or len(art["sha256"]) != 64:
        fail(f"template_book_art_reference_invalid: {label} needs a 64-character sha256")
    seed = art.get("seed")
    if not ((isinstance(seed, str) and seed.strip()) or (isinstance(seed, int) and not isinstance(seed, bool))):
        fail(f"template_book_art_reference_invalid: {label} needs a string or integer seed")
    dpi = art.get("dpi")
    if isinstance(dpi, bool) or not isinstance(dpi, int) or dpi < 1:
        fail(f"template_book_art_reference_invalid: {label} needs a positive dpi")
    path = Path(art["path"])
    if path.is_absolute() or ".." in path.parts:
        fail(f"template_book_art_reference_invalid: {label}.path must be a portable relative path")
    asset = (ENGINE / path).resolve()
    if not asset.is_relative_to(ENGINE.resolve()) or not asset.is_file():
        fail(f"template_book_art_reference_missing: {label} art file does not resolve")
    if hashlib.sha256(asset.read_bytes()).hexdigest() != art["sha256"]:
        fail(f"template_book_art_reference_invalid: {label} art hash does not match")
    try:
        with Image.open(asset) as image:
            width, height = image.size
    except Exception as error:
        fail(f"template_book_art_reference_invalid: {label} art is not readable: {error}")
    return {**art, "_resolved_path": str(asset), "_pixel_size": [width, height]}


def _template_value(template: dict[str, Any], group: str, key: str, default: Any = None) -> Any:
    row = (template.get("params") or {}).get(group, {}).get(key)
    if isinstance(row, dict):
        return row.get("value", default)
    return default


def _template_page_type_ids(template: dict[str, Any]) -> set[str]:
    return {row.get("id") for row in template.get("page_types", []) if isinstance(row, dict) and isinstance(row.get("id"), str)}


def compile_template_book(source: object, geometry: dict[str, Any] | None = None,
                          template_doc: dict[str, Any] | None = None) -> dict[str, Any]:
    """Validate a template-driven source and resolve every spread and zone."""
    if not isinstance(source, dict) or source.get("schema_version") != 1:
        fail("template_book_source_invalid: source must be an object with schema_version 1")
    for field in ("title", "subtitle", "reader_promise", "language"):
        if not isinstance(source.get(field), str) or not source[field].strip():
            fail(f"template_book_source_invalid: {field} must be a non-empty string")
    template_id = source.get("template_id")
    if not isinstance(template_id, str) or not template_id:
        fail("template_book_template_missing: source.template_id is required")
    geometry = geometry or page_geometry_catalog()
    templates_geometry = geometry.get("templates", {})
    if template_id not in templates_geometry:
        fail(f"template_book_geometry_unknown: no page geometry registered for {template_id}")
    template_geom = templates_geometry[template_id]
    template_doc = template_doc or book_interiors.template(template_id)
    template_page_types = _template_page_type_ids(template_doc)
    page_geometry = template_geom.get("page_types", {})
    if not isinstance(page_geometry, dict) or not page_geometry:
        fail(f"template_book_geometry_invalid: {template_id} has no page types")
    missing_geometry = template_page_types - set(page_geometry)
    if missing_geometry:
        fail(f"template_book_geometry_incomplete: {template_id} lacks geometry for {sorted(missing_geometry)}")

    trim = template_geom.get("trim_in")
    if not isinstance(trim, dict) or not all(isinstance(trim.get(k), (int, float)) and trim[k] > 0 for k in ("width", "height")):
        fail(f"template_book_trim_invalid: {template_id}")
    spreads = source.get("spreads")
    if not isinstance(spreads, list) or not spreads:
        fail("template_book_spreads_invalid: spreads must be a non-empty array")
    default_spreads = template_geom.get("default_spread_count")
    if isinstance(default_spreads, int) and len(spreads) != default_spreads:
        explicit_pages = source.get("allow_nonstandard_page_count") is True
        if not explicit_pages:
            fail(f"template_book_spread_count_invalid: {template_id} needs {default_spreads} spreads, got {len(spreads)}")
    front_count = template_geom.get("front_matter_pages", 0)
    back_count = template_geom.get("back_matter_pages", 0)
    total_pages = front_count + len(spreads) * 2 + back_count
    if total_pages % 4 != 0:
        fail(f"template_book_page_count_invalid: total pages {total_pages} must be a multiple of 4")
    if source.get("page_count") is not None and source["page_count"] != total_pages:
        fail(f"template_book_page_count_invalid: source declares {source['page_count']} but plan yields {total_pages}")
    template_printed = (template_doc.get("params") or {}).get("pagination", {}).get("printed_pages")
    if isinstance(template_printed, dict):
        template_printed = template_printed.get("value")
    if isinstance(template_printed, int) and source.get("page_count") is None and total_pages != template_printed and source.get("allow_nonstandard_page_count") is not True:
        fail(f"template_book_page_count_invalid: {template_id} template expects {template_printed} pages, plan yields {total_pages}")

    max_repeat = template_geom.get("max_consecutive_same_page_type", 1)
    seen_ids: set[str] = set()
    previous_type = None
    repeat_run = 0
    used_types: set[str] = set()
    resolved: list[dict[str, Any]] = []
    total_words = 0
    for index, spread in enumerate(spreads, start=1):
        label = f"spreads[{index}]"
        if not isinstance(spread, dict):
            fail(f"template_book_spread_invalid: {label} must be an object")
        spread_id = spread.get("id")
        if not isinstance(spread_id, str) or not spread_id.strip() or spread_id in seen_ids:
            fail(f"template_book_spread_invalid: {label}.id must be unique and non-empty")
        seen_ids.add(spread_id)
        page_type = spread.get("page_type")
        if page_type not in template_page_types or page_type not in page_geometry:
            fail(f"template_book_page_type_unknown: {label} uses {page_type!r}")
        if page_type == previous_type:
            repeat_run += 1
        else:
            repeat_run = 1
        if repeat_run > max_repeat:
            fail(f"template_book_page_type_repeat: {label} repeats {page_type!r} more than {max_repeat} time(s) in a row")
        previous_type = page_type
        used_types.add(page_type)
        spec = page_geometry[page_type]
        mode = spec.get("mode")
        if mode not in {"spread-art", "art-page", "spot-white", "disc", "panel-grid"}:
            fail(f"template_book_page_geometry_invalid: {page_type} has unsupported mode {mode!r}")
        wordless = spec.get("wordless") is True
        copy = spread.get("copy", "")
        if not isinstance(copy, str):
            fail(f"template_book_copy_invalid: {label}.copy must be a string")
        if wordless and copy.strip():
            fail(f"template_book_copy_invalid: wordless page type {page_type} cannot carry text")
        if not wordless and not copy.strip():
            fail(f"template_book_copy_invalid: {label}.copy is required for {page_type}")
        total_words += len(copy.split())
        art = None
        if mode != "panel-grid" or True:
            if spread.get("art_reference") is None:
                fail(f"template_book_art_reference_missing: {label} needs art_reference")
            art = validate_art_reference(spread.get("art_reference"), f"{label}.art_reference")
        zones = spec.get("zones", {}) or {}
        zone_choice = spread.get("zone_choice")
        contrast = None
        zone_rect = None
        if not wordless:
            if zone_choice is None and len(zones) == 1:
                zone_choice = next(iter(zones))
            if not isinstance(zone_choice, str) or zone_choice not in zones:
                fail(f"template_book_zone_unknown: {label} needs zone_choice in {sorted(zones)}")
            zone_rect = zones[zone_choice]
            if not isinstance(zone_rect, dict) or set(zone_rect) != {"x", "y", "width", "height"}:
                fail(f"template_book_zone_invalid: {label} zone must be a normalized rectangle")
            if any(isinstance(zone_rect[k], bool) or not isinstance(zone_rect[k], (int, float)) for k in zone_rect):
                fail(f"template_book_zone_invalid: {label} zone values must be numbers")
            x, y, width, height = (zone_rect[k] for k in ("x", "y", "width", "height"))
            if x < 0 or y < 0 or width <= 0 or height <= 0 or x + width > 1 or y + height > 1:
                fail(f"template_book_zone_invalid: {label} zone must fit inside the spread")
            if x < 0.5 < x + width:
                fail(f"template_book_zone_invalid: {label} zone crosses the gutter")
            gutter_keepout = float(template_geom.get("gutter_keepout", 0.04))
            if x + width > 0.5 - gutter_keepout and x < 0.5:
                fail(f"template_book_zone_invalid: {label} zone enters the gutter keepout")
            if x < 0.5 < x + width:
                fail(f"template_book_zone_invalid: {label} zone crosses the gutter")
            if x + width <= 0.5:
                side = "left"
                local = {"x": x * 2, "y": y, "width": width * 2, "height": height}
            else:
                side = "right"
                local = {"x": (x - 0.5) * 2, "y": y, "width": width * 2, "height": height}
            if local["x"] < 0 or local["x"] + local["width"] > 1:
                fail(f"template_book_zone_invalid: {label} local zone leaves its page")
            if mode not in {"spread-art", "panel-grid"} and side == spec.get("art_page", "left"):
                fail(f"template_book_zone_invalid: {label} places text on the art page of {page_type}")
            container = spec.get("text_container")
            contrast = choose_zone_ink(
                Path(art["_resolved_path"]), zone_rect, trim, mode,
                spread_coordinates=mode in {"spread-art", "panel-grid"},
                container=container,
            )
            if contrast["worst_contrast"] < 4.5:
                fail(f"template_book_zone_contrast_failed: {label} zone has worst-pixel contrast {contrast['worst_contrast']}:1; move the zone or add a wash")
        resolved.append({
            "index": index,
            "spread_id": spread_id,
            "page_type": page_type,
            "mode": mode,
            "wordless": wordless,
            "copy": copy,
            "art_reference": art,
            "zone_choice": zone_choice,
            "zone": zone_rect,
            "zone_side": side if not wordless else None,
            "zone_local": local if not wordless else None,
            "contrast": contrast,
            "container": spec.get("text_container") or (contrast or {}).get("container"),
            "art_area_fraction": spec.get("art_area_fraction", 1.0),
        })
    minimum_types = template_geom.get("minimum_distinct_page_types", 1)
    if len(used_types) < minimum_types:
        fail(f"template_book_page_type_variety_invalid: expected at least {minimum_types} distinct page types, got {len(used_types)}")
    # Conservative word ceiling from the template where it is numeric.
    ceiling = None
    words_params = (template_doc.get("params") or {}).get("words", {})
    if isinstance(words_params.get("total_words_ceiling"), dict):
        value = words_params["total_words_ceiling"].get("value")
        if isinstance(value, dict) and isinstance(value.get("max"), int):
            ceiling = value["max"]
        elif isinstance(value, int):
            ceiling = value
    if ceiling is not None and total_words > ceiling:
        fail(f"template_book_word_ceiling_exceeded: {total_words} words exceeds template ceiling {ceiling}")
    return {
        "schema_version": 1,
        "template_id": template_id,
        "title": source["title"],
        "subtitle": source["subtitle"],
        "reader_promise": source["reader_promise"],
        "language": source["language"],
        "trim": {"width_in": float(trim["width"]), "height_in": float(trim["height"]), "bleed_in": template_geom.get("bleed_in", 0.125)},
        "page_count": total_pages,
        "front_matter_pages": front_count,
        "back_matter_pages": back_count,
        "spread_count": len(resolved),
        "total_words": total_words,
        "distinct_page_types": sorted(used_types),
        "spreads": resolved,
        "front_matter": source.get("front_matter", []),
        "back_matter": source.get("back_matter", []),
        "provenance": source.get("provenance", {}),
    }


def _esc(value: object) -> str:
    return html.escape(str(value), quote=True)


def _embedded_font_css(fonts: dict[str, dict]) -> str:
    from build_interior import embedded_font_css
    return embedded_font_css(fonts)


def _template_type_values(template_doc: dict[str, Any], preset: dict[str, Any]) -> dict[str, Any]:
    chassis = ((template_doc.get("params") or {}).get("type chassis") or {})
    def value(key: str, default: Any) -> Any:
        row = chassis.get(key)
        if isinstance(row, dict):
            return row.get("value", default)
        return default
    body_pt = value("body_size_pt", value("size_pt_on_200mm_square", preset["body_pt"]))
    if not isinstance(body_pt, (int, float)) or isinstance(body_pt, bool):
        body_pt = preset["body_pt"]
    leading = value("leading_ratio", None)
    if leading is None:
        leading_pt = value("leading_pt", None)
        if isinstance(leading_pt, (int, float)) and not isinstance(leading_pt, bool) and body_pt:
            leading = leading_pt / body_pt
        else:
            leading = preset["leading"]
    if not isinstance(leading, (int, float)) or isinstance(leading, bool):
        leading = preset["leading"]
    measure = value("measure_chars", preset.get("line_measure_ch", 32))
    if not isinstance(measure, (int, float)) or isinstance(measure, bool):
        measure = preset.get("line_measure_ch", 32)
    alignment = value("alignment", value("align", "start"))
    text_align = "justify" if isinstance(alignment, str) and "justif" in alignment.lower() else "start"
    return {"body_pt": float(body_pt), "leading": float(leading), "measure_chars": int(measure), "text_align": text_align}


def _spread_background(art: dict[str, Any], trim: dict[str, float], page_side: str) -> str:
    image_w, image_h = art["_pixel_size"]
    spread_w, spread_h = trim["width"] * 2, trim["height"]
    source_x, source_y, crop_w, crop_h = _cover_source_box(image_w, image_h, spread_w, spread_h)
    # The crop aspect equals the spread aspect, so one scale covers both axes.
    scale = max(spread_w / crop_w, spread_h / crop_h)
    scaled_w = image_w * scale
    scaled_h = image_h * scale
    offset_x = -(source_x * scale) - (trim["width"] if page_side == "right" else 0.0)
    offset_y = -(source_y * scale)
    return f"background-size:{scaled_w:.4f}in {scaled_h:.4f}in;background-position:{offset_x:.4f}in {offset_y:.4f}in;background-repeat:no-repeat;"


def _zone_css(local: dict[str, float], trim: dict[str, float]) -> str:
    return (
        f"left:{local['x'] * trim['width']:.4f}in;top:{local['y'] * trim['height']:.4f}in;"
        f"width:{local['width'] * trim['width']:.4f}in;height:{local['height'] * trim['height']:.4f}in;"
    )


def _single_page_art_html(art: dict[str, Any], spec: dict[str, Any], trim: dict[str, float], side: str) -> str:
    mode = spec.get("mode")
    src = _esc(art["path"])
    alt = _esc(art["alt"])
    if mode == "spot-white":
        box = spec.get("art_box", {"x": 0.08, "y": 0.18, "width": 0.34, "height": 0.64})
        if side == "left":
            local = {"x": box["x"] * 2, "y": box["y"], "width": box["width"] * 2, "height": box["height"]}
        else:
            local = {"x": (box["x"] - 0.5) * 2, "y": box["y"], "width": box["width"] * 2, "height": box["height"]}
        style = _zone_css(local, trim)
        return f'<div class="spot-art" style="{style}"><img src="{src}" alt="{alt}" /></div>'
    if mode == "disc":
        box = spec.get("art_box", {"x": 0.09, "y": 0.14, "width": 0.32, "height": 0.72})
        if side == "left":
            local = {"x": box["x"] * 2, "y": box["y"], "width": box["width"] * 2, "height": box["height"]}
        else:
            local = {"x": (box["x"] - 0.5) * 2, "y": box["y"], "width": box["width"] * 2, "height": box["height"]}
        style = _zone_css(local, trim)
        return f'<div class="disc-art" style="{style}"><img src="{src}" alt="{alt}" /></div>'
    return f'<div class="art" style="background-image:url({src});background-size:100% 100%;background-position:center;background-repeat:no-repeat;"></div>'


def render_template_book_html(source: object, geometry: dict[str, Any] | None = None,
                              template_doc: dict[str, Any] | None = None) -> tuple[str, dict[str, Any]]:
    """Render a compiled template plan to one self-contained HTML document."""
    compiled = compile_template_book(source, geometry=geometry, template_doc=template_doc)
    template_id = compiled["template_id"]
    template_doc = template_doc or book_interiors.template(template_id)
    geometry = geometry or page_geometry_catalog()
    template_geom = geometry["templates"][template_id]
    page_geometry = template_geom["page_types"]
    trim = {"width": compiled["trim"]["width_in"], "height": compiled["trim"]["height_in"], "bleed_in": compiled["trim"].get("bleed_in", 0)}
    reading_level = book_interiors.reading_level_for(template_id)
    from build_interior import resolve_type_preset
    preset, fonts = resolve_type_preset(reading_level)
    type_values = _template_type_values(template_doc, preset)
    body_pt, leading, measure, text_align = type_values["body_pt"], type_values["leading"], type_values["measure_chars"], type_values["text_align"]
    paper = _template_value(template_doc, "grid and text placement", "text_page_ground", "#F3F3F1")
    if not isinstance(paper, str) or not paper.startswith("#"):
        paper = "#F3F3F1"
    accent = "#B84B31"
    css = f"""
@page {{ size: {trim['width']}in {trim['height']}in; margin: 0; }}
* {{ box-sizing: border-box; }}
html, body {{ margin: 0; padding: 0; }}
body {{ font-family: var(--book-body-font); color: #17212b; -webkit-print-color-adjust: exact; print-color-adjust: exact; }}
.sheet {{ position: relative; width: {trim['width']}in; height: {trim['height']}in; overflow: hidden; break-after: page; page-break-after: always; background: {paper}; }}
.sheet:last-child {{ break-after: auto; page-break-after: auto; }}
.art {{ position: absolute; inset: 0; background-repeat: no-repeat; }}
.spot-art {{ position: absolute; overflow: hidden; -webkit-mask-image: radial-gradient(ellipse at center, black 46%, transparent 76%); mask-image: radial-gradient(ellipse at center, black 46%, transparent 76%); }}
.spot-art img, .disc-art img {{ width: 100%; height: 100%; object-fit: cover; display: block; }}
.disc-art {{ position: absolute; border-radius: 50%; overflow: hidden; box-shadow: 0 0 0 .02in rgba(0,0,0,.06); }}
.face-paper {{ position: absolute; inset: 0; background: {paper}; }}
.panel-grid {{ position: absolute; inset: 0; display: grid; grid-template-columns: 1fr 1fr; grid-template-rows: 1fr 1fr; gap: .06in; padding: .06in; background: {paper}; }}
.panel-grid .panel {{ position: relative; overflow: hidden; background: #ddd; }}
.panel-grid img {{ width: 200%; height: 200%; object-fit: cover; position: absolute; }}
.panel-grid .panel:nth-child(1) img {{ left: 0; top: 0; }}
.panel-grid .panel:nth-child(2) img {{ left: -100%; top: 0; }}
.panel-grid .panel:nth-child(3) img {{ left: 0; top: -100%; }}
.panel-grid .panel:nth-child(4) img {{ left: -100%; top: -100%; }}
.zone {{ position: absolute; display: flex; flex-direction: column; justify-content: center; }}
.zone .text-block {{ font-size: {body_pt}pt; line-height: {leading}; text-align: {text_align}; max-width: {measure}ch; color: #17212b; hyphens: none; overflow-wrap: normal; }}
.zone.ink-light .text-block {{ color: #fff8e8; }}
.zone.wash .text-block {{ background: rgba(243,243,241,{WASH_OPACITY}); padding: .22in; border-radius: .04in; }}
.zone.circle-wash .text-block {{ background: rgba(255,255,255,.94); border-radius: 50%; padding: 14%; display: flex; align-items: center; justify-content: center; }}
.face-paper .zone .text-block {{ margin: 0 auto; }}
.title-page {{ display: flex; flex-direction: column; justify-content: center; padding: 1.1in; background: {paper}; }}
.title-page .title {{ font-family: var(--book-display-font); font-size: 42pt; line-height: 1.02; letter-spacing: -.02em; margin: 0 0 .22in; }}
.title-page .subtitle {{ font-size: 17pt; line-height: 1.35; margin: 0 0 .3in; color: #3d4b55; }}
.title-page .promise {{ font-size: 12pt; line-height: 1.45; max-width: 4.2in; font-style: italic; color: #3d4b55; }}
.title-page .rule {{ width: .9in; height: .05in; background: {accent}; margin: 0 0 .28in; }}
.half-title {{ display: flex; align-items: center; justify-content: center; padding: .9in; text-align: center; }}
.half-title .title {{ font-family: var(--book-display-font); font-size: 24pt; line-height: 1.15; letter-spacing: .01em; }}
.matter-page {{ padding: 1.0in 1.1in; display: flex; flex-direction: column; justify-content: center; }}
.matter-page h2 {{ font-family: var(--book-display-font); font-size: 20pt; line-height: 1.2; margin: 0 0 .2in; }}
.matter-page p {{ font-size: 11pt; line-height: 1.5; max-width: 4.4in; margin: 0 0 .14in; }}
.colophon {{ font-size: 8.5pt; line-height: 1.45; color: #4a5862; max-width: 4.2in; }}
.closing-page {{ display: flex; align-items: flex-end; justify-content: center; padding: .8in; }}
.closing-page .exit-spot {{ width: 1.15in; height: 1.15in; object-fit: contain; opacity: .92; }}
"""
    css += _embedded_font_css(fonts)
    # Root font variables used by the generated CSS.
    css = f":root{{--book-body-font:\"{fonts['body']['family']}\";--book-display-font:\"{fonts['display']['family']}\";}}\n" + css
    sheets: list[str] = []
    z_index = 0
    def sheet(inner: str, classes: str = "", attrs: str = "") -> None:
        nonlocal z_index
        z_index += 1
        sheets.append(f'<article class="sheet {classes}" data-page-number="{z_index}"{attrs}>{inner}</article>')

    # Front matter
    front = compiled["front_matter"]
    front_count = compiled["front_matter_pages"]
    front_used = 0
    if front_count >= 2:
        sheet(f'<div class="half-title"><div class="title">{_esc(compiled["title"])}</div></div>', "front-matter", ' data-page-kind="half-title"')
        sheet(
            f'<div class="title-page"><div class="rule"></div><h1 class="title">{_esc(compiled["title"])}</h1>'
            f'<p class="subtitle">{_esc(compiled["subtitle"])}</p><p class="promise">{_esc(compiled["reader_promise"])}</p></div>',
            "front-matter", ' data-page-kind="title-page"',
        )
        front_used = 2
    while front_used < front_count:
        item = front[front_used - 2] if isinstance(front, list) and front_used - 2 < len(front) else None
        if isinstance(item, dict) and item.get("title"):
            sheet(f'<div class="matter-page"><h2>{_esc(item["title"])}</h2><p>{_esc(item.get("text", ""))}</p></div>', "front-matter", ' data-page-kind="front-matter"')
        elif front_used == front_count - 1:
            origin = compiled.get("provenance") or {}
            origin_text = origin.get("content_origin") if isinstance(origin, dict) else ""
            sheet(f'<div class="matter-page"><h2>About this edition</h2><p>{_esc(origin_text or "Original edition prepared in Book Studio.")}</p><p class="colophon">Reader promise: {_esc(compiled["reader_promise"])}</p></div>', "front-matter", ' data-page-kind="copyright"')
        else:
            sheet(f'<div class="matter-page"><h2>{_esc(compiled["title"])}</h2><p>{_esc(compiled["reader_promise"])}</p></div>', "front-matter", ' data-page-kind="front-matter"')
        front_used += 1

    # Story spreads
    for spread in compiled["spreads"]:
        spec = page_geometry[spread["page_type"]]
        art = spread["art_reference"]
        mode = spread["mode"]
        wordless = spread["wordless"]
        side = spread["zone_side"]
        classes_base = f"spread-page spread-{spread['index']:02d}"
        spread_attrs = f' data-template-id="{_esc(template_id)}" data-spread-id="{_esc(spread["spread_id"])}" data-page-type="{_esc(spread["page_type"])}"'
        if mode in {"spread-art", "panel-grid"}:
            for page_side in ("left", "right"):
                if mode == "panel-grid" and page_side == "left":
                    inner = f'<div class="panel-grid">' + "".join(
                        f'<div class="panel"><img src="{_esc(art["path"])}" alt="{_esc(art["alt"])}" /></div>' for _ in range(4)
                    ) + '</div>'
                else:
                    style = _spread_background(art, trim, page_side)
                    inner = f'<div class="art full-spread" style="background-image:url({_esc(art["path"])});{style}"></div>'
                if not wordless and spread["zone_side"] == page_side:
                    ink_class = "ink-light" if spread["contrast"] and spread["contrast"]["ink"] == "light" else "ink-dark"
                    container = spread["container"]
                    if container == "circle-wash":
                        container_class = "circle-wash"
                    elif container == "wash" or (spread["contrast"] and spread["contrast"].get("needs_wash")):
                        container_class = "wash"
                    else:
                        container_class = ""
                    zone_style = _zone_css(spread["zone_local"], trim)
                    inner += f'<div class="zone {ink_class} {container_class}" style="{zone_style}"><div class="text-block">{_esc(spread["copy"])}</div></div>'
                sheet(inner, f"{classes_base} {page_side}", spread_attrs + f' data-side="{page_side}"')
        else:
            art_page = spec.get("art_page", "left")
            for page_side in ("left", "right"):
                if page_side == art_page:
                    inner = _single_page_art_html(art, spec, trim, page_side)
                else:
                    inner = '<div class="face-paper"></div>'
                    if not wordless and spread["zone_side"] == page_side:
                        ink_class = "ink-light" if spread["contrast"] and spread["contrast"]["ink"] == "light" else "ink-dark"
                        container = "wash" if (spread["contrast"] and spread["contrast"].get("needs_wash")) else ""
                        zone_style = _zone_css(spread["zone_local"], trim)
                        inner += f'<div class="zone {ink_class} {container}" style="{zone_style}"><div class="text-block">{_esc(spread["copy"])}</div></div>'
                sheet(inner, f"{classes_base} {page_side}", spread_attrs + f' data-side="{page_side}"')

    # Back matter
    back = compiled["back_matter"]
    back_count = compiled["back_matter_pages"]
    back_used = 0
    while back_used < back_count:
        if back_used == back_count - 1 and back_count > 1:
            last_art = compiled["spreads"][-1]["art_reference"]
            sheet(f'<div class="closing-page"><img class="exit-spot" src="{_esc(last_art["path"])}" alt="{_esc(last_art["alt"])}" /></div>', "back-matter", ' data-page-kind="closing-page"')
        else:
            item = back[back_used] if isinstance(back, list) and back_used < len(back) else None
            if isinstance(item, dict) and item.get("title"):
                sheet(f'<div class="matter-page"><h2>{_esc(item["title"])}</h2><p>{_esc(item.get("text", ""))}</p></div>', "back-matter", ' data-page-kind="back-matter"')
            elif back_used == 0:
                sheet(f'<div class="matter-page"><h2>Colophon</h2><p class="colophon">Prepared as an original edition in Book Studio with the {_esc(template_id)} page system. Artwork and text provenance are retained with the source edition.</p></div>', "back-matter", ' data-page-kind="colophon"')
            else:
                sheet(f'<div class="matter-page"><h2>{_esc(compiled["title"])}</h2><p>{_esc(compiled["reader_promise"])}</p></div>', "back-matter", ' data-page-kind="back-matter"')
        back_used += 1

    plan_json = json.dumps({k: v for k, v in compiled.items() if k != "spreads"} | {
        "spread_types": [{"id": s["spread_id"], "page_type": s["page_type"], "zone": s["zone"], "contrast": s["contrast"]} for s in compiled["spreads"]]
    }, ensure_ascii=False).replace("</", "<\\/")
    document = (
        f'<!doctype html><html lang="{_esc(compiled["language"])}"><head><meta charset="utf-8">'
        f'<meta name="viewport" content="width=device-width,initial-scale=1"><title>{_esc(compiled["title"])}</title>'
        f'<meta name="book-template-id" content="{_esc(template_id)}">'
        f'<style>{css}</style></head><body>{"".join(sheets)}'
        f'<script type="application/json" id="book-plan">{plan_json}</script></body></html>'
    )
    return document, compiled


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source", type=Path)
    parser.add_argument("--html", type=Path, required=True)
    args = parser.parse_args(argv)
    try:
        document, compiled = render_template_book_html(json.loads(args.source.read_text(encoding="utf-8")))
        args.html.parent.mkdir(parents=True, exist_ok=True)
        args.html.write_text(document, encoding="utf-8")
    except (OSError, json.JSONDecodeError, ValueError) as error:
        print(f"build failed: {error}", file=sys.stderr)
        return 2
    print(f"rendered {compiled['page_count']} pages across {compiled['spread_count']} spreads with {len(compiled['distinct_page_types'])} page types")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
