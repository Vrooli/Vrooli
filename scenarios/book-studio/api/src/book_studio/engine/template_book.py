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
import re
import sys
from typing import Any

from PIL import Image

ENGINE = Path(__file__).resolve().parent
if str(ENGINE) not in sys.path:
    sys.path.insert(0, str(ENGINE))

import book_interiors
from layout import TEMPLATE_PATH
from platforms import inside_gutter
from project_defaults import project_author, project_defaults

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


STRUCTURED_MODE = "structured-spread"
BLOCK_KINDS = {"heading", "paragraph", "bullets", "numbers", "checklist", "lines", "box", "callout", "quote", "table", "rule", "diagram"}


def _validate_text_field(value: object, label: str, *, optional: bool = False) -> str:
    if value is None and optional:
        return ""
    if not isinstance(value, str) or not value.strip():
        fail(f"template_book_block_invalid: {label} must be a non-empty string")
    return value.strip()


def _validate_string_list(value: object, label: str, *, required: bool = True) -> list[str]:
    if value is None and not required:
        return []
    if not isinstance(value, list) or (required and not value):
        fail(f"template_book_block_invalid: {label} must be a non-empty array")
    items = []
    for index, item in enumerate(value, start=1):
        if not isinstance(item, str) or not item.strip():
            fail(f"template_book_block_invalid: {label}[{index}] must be a non-empty string")
        items.append(item.strip())
    return items


def _validate_block(block: object, label: str) -> dict[str, Any]:
    if not isinstance(block, dict):
        fail(f"template_book_block_invalid: {label} must be an object")
    kind = block.get("kind")
    if kind not in BLOCK_KINDS:
        fail(f"template_book_block_unknown: {label}.kind must be one of {sorted(BLOCK_KINDS)}")
    if kind in {"heading", "paragraph"}:
        reserved = {"kind", "text", "level"}
        level = block.get("level", 2)
        if kind == "heading" and (not isinstance(level, int) or isinstance(level, bool) or level not in {1, 2, 3}):
            fail(f"template_book_block_invalid: {label}.level must be 1, 2 or 3")
        unknown = set(block) - reserved
        if unknown:
            fail(f"template_book_block_invalid: {label} has unsupported fields {sorted(unknown)}")
        out = {"kind": kind, "text": _validate_text_field(block.get("text"), f"{label}.text")}
        if kind == "heading":
            out["level"] = level
        return out
    if kind in {"bullets", "numbers", "checklist"}:
        unknown = set(block) - {"kind", "items", "title"}
        if unknown:
            fail(f"template_book_block_invalid: {label} has unsupported fields {sorted(unknown)}")
        out = {"kind": kind, "items": _validate_string_list(block.get("items"), f"{label}.items")}
        if block.get("title") is not None:
            out["title"] = _validate_text_field(block.get("title"), f"{label}.title", optional=True)
        return out
    if kind == "lines":
        unknown = set(block) - {"kind", "count", "label", "title"}
        if unknown:
            fail(f"template_book_block_invalid: {label} has unsupported fields {sorted(unknown)}")
        count = block.get("count", 8)
        if not isinstance(count, int) or isinstance(count, bool) or not 1 <= count <= 40:
            fail(f"template_book_block_invalid: {label}.count must be an integer 1..40")
        out = {"kind": kind, "count": count}
        label_value = block.get("label", block.get("title"))
        if label_value is not None:
            out["label"] = _validate_text_field(label_value, f"{label}.label", optional=True)
        return out
    if kind in {"box", "callout"}:
        allowed = {"kind", "tone", "title", "text", "items"}
        unknown = set(block) - allowed
        if unknown:
            fail(f"template_book_block_invalid: {label} has unsupported fields {sorted(unknown)}")
        tone = block.get("tone", "note")
        if tone not in {"note", "example", "prompt", "answer", "warning", "definition"}:
            fail(f"template_book_block_invalid: {label}.tone is unsupported")
        out: dict[str, Any] = {"kind": kind, "tone": tone}
        if block.get("title") is not None:
            out["title"] = _validate_text_field(block.get("title"), f"{label}.title", optional=True)
        if block.get("text") is not None:
            out["text"] = _validate_text_field(block.get("text"), f"{label}.text", optional=True)
        if block.get("items") is not None:
            out["items"] = _validate_string_list(block.get("items"), f"{label}.items")
        if not out.get("title") and not out.get("text") and not out.get("items"):
            fail(f"template_book_block_invalid: {label} needs title, text or items")
        return out
    if kind == "quote":
        unknown = set(block) - {"kind", "text", "attribution"}
        if unknown:
            fail(f"template_book_block_invalid: {label} has unsupported fields {sorted(unknown)}")
        out = {"kind": kind, "text": _validate_text_field(block.get("text"), f"{label}.text")}
        if block.get("attribution") is not None:
            out["attribution"] = _validate_text_field(block.get("attribution"), f"{label}.attribution", optional=True)
        return out
    if kind == "table":
        unknown = set(block) - {"kind", "title", "headers", "rows"}
        if unknown:
            fail(f"template_book_block_invalid: {label} has unsupported fields {sorted(unknown)}")
        rows = block.get("rows")
        if not isinstance(rows, list) or not rows:
            fail(f"template_book_block_invalid: {label}.rows must be a non-empty array")
        normalized_rows = []
        for row_index, row in enumerate(rows, start=1):
            normalized_rows.append(_validate_string_list(row, f"{label}.rows[{row_index}]"))
        out = {"kind": kind, "rows": normalized_rows}
        if block.get("title") is not None:
            out["title"] = _validate_text_field(block.get("title"), f"{label}.title", optional=True)
        if block.get("headers") is not None:
            out["headers"] = _validate_string_list(block.get("headers"), f"{label}.headers")
        return out
    if kind == "rule":
        unknown = set(block) - {"kind"}
        if unknown:
            fail(f"template_book_block_invalid: {label} has unsupported fields {sorted(unknown)}")
        return {"kind": "rule"}
    if kind == "diagram":
        # Technical books may carry programmatic SVG diagrams with live type and
        # sourced captions. They are data figures, never AI-generated illustration.
        unknown = set(block) - {"kind", "svg", "caption", "source", "title"}
        if unknown:
            fail(f"template_book_block_invalid: {label} has unsupported fields {sorted(unknown)}")
        svg = block.get("svg")
        if not isinstance(svg, str) or not svg.lstrip().startswith("<svg") or "</svg>" not in svg:
            fail(f"template_book_block_invalid: {label}.svg must be an inline SVG document")
        lowered = svg.lower()
        if any(token in lowered for token in ("<script", "<foreignobject", "javascript:")):
            fail(f"template_book_block_invalid: {label}.svg contains unsupported active content")
        if re.search(r"(?:href|src)\s*=\s*[\"']\s*(?:https?:)?//|url\(\s*['\"]?https?://", lowered) or "xlink:href" in lowered:
            fail(f"template_book_block_invalid: {label}.svg contains external references")
        if re.search(r"\son[a-z]+\s*=", svg, re.I):
            fail(f"template_book_block_invalid: {label}.svg must not contain inline event handlers")
        if 'role="img"' not in svg or 'aria-label="' not in svg:
            fail(f"template_book_block_invalid: {label}.svg needs role=img and aria-label")
        out = {
            "kind": "diagram",
            "svg": svg,
            "caption": _validate_text_field(block.get("caption"), f"{label}.caption"),
        }
        if block.get("source") is not None:
            out["source"] = _validate_text_field(block.get("source"), f"{label}.source", optional=True)
        if block.get("title") is not None:
            out["title"] = _validate_text_field(block.get("title"), f"{label}.title", optional=True)
        return out
    fail(f"template_book_block_unknown: {label}.kind={kind!r}")
    return {}


def _validate_page_content(page: object, label: str) -> dict[str, Any]:
    if not isinstance(page, dict):
        fail(f"template_book_page_content_invalid: {label} must be an object")
    unknown = set(page) - {"heading", "running_head", "folio", "blocks", "copy"}
    if unknown:
        fail(f"template_book_page_content_invalid: {label} has unsupported fields {sorted(unknown)}")
    out: dict[str, Any] = {}
    if page.get("heading") is not None:
        out["heading"] = _validate_text_field(page.get("heading"), f"{label}.heading", optional=True)
    if page.get("running_head") is not None:
        out["running_head"] = _validate_text_field(page.get("running_head"), f"{label}.running_head", optional=True)
    if page.get("folio") is not None:
        if not isinstance(page.get("folio"), str):
            fail(f"template_book_page_content_invalid: {label}.folio must be a string")
        out["folio"] = page["folio"].strip()
    blocks = page.get("blocks")
    if blocks is not None:
        if not isinstance(blocks, list):
            fail(f"template_book_page_content_invalid: {label}.blocks must be an array")
        out["blocks"] = [_validate_block(block, f"{label}.blocks[{index}]") for index, block in enumerate(blocks, start=1)]
    elif page.get("copy") is not None:
        text = _validate_text_field(page.get("copy"), f"{label}.copy", optional=True)
        paragraphs = [part.strip() for part in text.split("\n\n") if part.strip()]
        out["blocks"] = [{"kind": "paragraph", "text": paragraph} for paragraph in paragraphs]
    else:
        out["blocks"] = []
    return out


def _block_word_count(block: dict[str, Any]) -> int:
    words = 0
    if isinstance(block.get("title"), str):
        words += len(block["title"].split())
    if isinstance(block.get("text"), str):
        words += len(block["text"].split())
    if isinstance(block.get("label"), str):
        words += len(block["label"].split())
    if isinstance(block.get("attribution"), str):
        words += len(block["attribution"].split())
    if isinstance(block.get("caption"), str):
        words += len(block["caption"].split())
    if isinstance(block.get("source"), str):
        words += len(block["source"].split())
    for item in block.get("items") or []:
        words += len(item.split())
    for header in block.get("headers") or []:
        words += len(header.split())
    for row in block.get("rows") or []:
        for cell in row:
            words += len(cell.split())
    return words


def _page_word_count(page: dict[str, Any]) -> int:
    words = len((page.get("heading") or "").split())
    words += len((page.get("running_head") or "").split())
    for block in page.get("blocks") or []:
        words += _block_word_count(block)
    return words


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
        if mode not in {"spread-art", "art-page", "spot-white", "disc", "panel-grid", STRUCTURED_MODE}:
            fail(f"template_book_page_geometry_invalid: {page_type} has unsupported mode {mode!r}")
        wordless = spec.get("wordless") is True
        structured = mode == STRUCTURED_MODE
        inline_art = spec.get("inline_art")
        if inline_art is not None:
            if not isinstance(inline_art, dict) or set(inline_art) - {"page", "position", "height_fraction"}:
                fail(f"template_book_page_geometry_invalid: {page_type}.inline_art has unsupported fields")
            if inline_art.get("page") not in {"left", "right"}:
                fail(f"template_book_page_geometry_invalid: {page_type}.inline_art.page must be left or right")
            if inline_art.get("position", "top") not in {"top", "bottom"}:
                fail(f"template_book_page_geometry_invalid: {page_type}.inline_art.position must be top or bottom")
            fraction = inline_art.get("height_fraction")
            if isinstance(fraction, bool) or not isinstance(fraction, (int, float)) or not 0 < fraction < 0.8:
                fail(f"template_book_page_geometry_invalid: {page_type}.inline_art.height_fraction must be between 0 and 0.8")
        copy = spread.get("copy", "")
        if not isinstance(copy, str):
            fail(f"template_book_copy_invalid: {label}.copy must be a string")
        pages: dict[str, Any] | None = None
        if structured:
            if wordless:
                fail(f"template_book_page_geometry_invalid: {page_type} structured mode cannot be wordless")
            raw_pages = spread.get("pages")
            if raw_pages is not None:
                if not isinstance(raw_pages, dict) or set(raw_pages) - {"left", "right"}:
                    fail(f"template_book_page_content_invalid: {label}.pages must contain left and/or right")
                pages = {side: _validate_page_content(raw_pages.get(side), f"{label}.pages.{side}") if raw_pages.get(side) is not None else {"blocks": []} for side in ("left", "right")}
            else:
                pages = {"left": {"blocks": []}, "right": {"blocks": []}}
                if copy.strip():
                    target = spec.get("text_page", "left")
                    target_blocks = [{"kind": "paragraph", "text": paragraph.strip()} for paragraph in copy.split("\n\n") if paragraph.strip()]
                    pages[target] = {"blocks": target_blocks}
            if not any(page.get("heading") or page.get("blocks") for page in pages.values()):
                fail(f"template_book_page_content_missing: {label} needs pages content or copy")
            limit = spec.get("max_words_per_page", template_geom.get("default_max_words_per_page"))
            page_words = {}
            for side, page in pages.items():
                words = _page_word_count(page)
                if isinstance(limit, int) and words > limit:
                    fail(f"template_book_page_word_limit_exceeded: {label}.{side} has {words} words over {limit}")
                page_words[side] = words
            total_words += sum(page_words.values())
            copy = ""
        else:
            if wordless and copy.strip():
                fail(f"template_book_copy_invalid: wordless page type {page_type} cannot carry text")
            if not wordless and not copy.strip():
                fail(f"template_book_copy_invalid: {label}.copy is required for {page_type}")
            total_words += len(copy.split())
        art = None
        art_required = spec.get("art_required", not structured)
        raw_art = spread.get("art_reference")
        if raw_art is None:
            if art_required:
                fail(f"template_book_art_reference_missing: {label} needs art_reference")
        else:
            art = validate_art_reference(raw_art, f"{label}.art_reference")
            if structured and inline_art is None:
                fail(f"template_book_geometry_invalid: {page_type} has art_reference but no inline_art geometry")
        zones = spec.get("zones", {}) or {}
        zone_choice = spread.get("zone_choice")
        contrast = None
        zone_rect = None
        side = None
        local = None
        if not structured and not wordless:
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
            "structured": structured,
            "layout": spec.get("layout") if structured else None,
            "pages": pages,
            "inline_art": inline_art if structured else None,
            "wordless": wordless,
            "copy": copy,
            "art_reference": art,
            "zone_choice": zone_choice,
            "zone": zone_rect,
            "zone_side": side if not wordless and not structured else None,
            "zone_local": local if not wordless and not structured else None,
            "contrast": contrast,
            "container": None if structured else spec.get("text_container") or (contrast or {}).get("container"),
            "art_area_fraction": spec.get("art_area_fraction", 0.0 if structured else 1.0),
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
        "author": source.get("author") or project_author(),
        "publisher": source.get("publisher") or project_defaults().get("publisher") or project_author(),
        "copyright_year": source.get("copyright_year") or project_defaults().get("copyright_year"),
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
        "design": source.get("design", {}) if isinstance(source.get("design"), dict) else {},
        "copyright": source.get("copyright", ""),
        "provenance": source.get("provenance", {}),
    }


def _esc(value: object) -> str:
    return html.escape(str(value), quote=True)


def _css_rgba(value: str, alpha: float) -> str:
    try:
        raw = value.lstrip("#")
        if len(raw) == 3:
            raw = "".join(ch * 2 for ch in raw)
        red, green, blue = (int(raw[i:i + 2], 16) for i in (0, 2, 4))
        return f"rgba({red},{green},{blue},{alpha})"
    except (ValueError, IndexError):
        return f"rgba(184,75,49,{alpha})"


DESIGN_FONTS = ENGINE.parents[5] / "packages" / "design-fonts"


def _load_design_font(font_id: str) -> dict[str, Any] | None:
    manifest_path = DESIGN_FONTS / "fonts" / "manifest.json"
    try:
        manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError):
        return None
    row = next((item for item in manifest.get("fonts", []) if item.get("id") == font_id), None)
    if not row:
        return None
    try:
        license_text = (DESIGN_FONTS / row["license_file"]).read_text(encoding="utf-8").strip()
        data = (DESIGN_FONTS / row["file"]).read_bytes()
    except (KeyError, OSError):
        return None
    if not license_text or hashlib.sha256(data).hexdigest() != row.get("sha256"):
        return None
    return {**row, "bytes": data, "license_text": license_text}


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



def _render_block_list(blocks: list[dict[str, Any]]) -> str:
    parts: list[str] = []
    for block in blocks:
        kind = block["kind"]
        if kind == "heading":
            level = int(block.get("level", 2))
            parts.append(f'<h{level} class="block-heading block-heading-{level}">{_esc(block["text"])}</h{level}>')
        elif kind == "paragraph":
            parts.append(f'<p class="block-paragraph">{_esc(block["text"])}</p>')
        elif kind in {"bullets", "numbers", "checklist"}:
            title = ""
            if block.get("title"):
                title = f'<div class="block-label">{_esc(block["title"])}</div>'
            if kind == "checklist":
                items = "".join(f'<li><span class="checkbox" aria-hidden="true"></span><span>{_esc(item)}</span></li>' for item in block["items"])
                parts.append(f'{title}<ul class="checklist">{items}</ul>')
            else:
                tag = "ol" if kind == "numbers" else "ul"
                items = "".join(f"<li>{_esc(item)}</li>" for item in block["items"])
                parts.append(f'{title}<{tag} class="block-list">{items}</{tag}>')
        elif kind == "lines":
            label = f'<div class="block-label">{_esc(block["label"])}</div>' if block.get("label") else ""
            lines = "".join('<div class="writing-line"></div>' for _ in range(block["count"]))
            parts.append(f'<div class="writing-lines">{label}{lines}</div>')
        elif kind in {"box", "callout"}:
            tone = block.get("tone", "note")
            title = f'<h4 class="block-box-title">{_esc(block["title"])}</h4>' if block.get("title") else ""
            text = f'<p class="block-box-text">{_esc(block["text"])}</p>' if block.get("text") else ""
            items = ""
            if block.get("items"):
                items = '<ul class="block-list">' + "".join(f"<li>{_esc(item)}</li>" for item in block["items"]) + "</ul>"
            parts.append(f'<div class="block-box box-{tone}">{title}{text}{items}</div>')
        elif kind == "quote":
            attribution = f'<cite>{_esc(block["attribution"])}</cite>' if block.get("attribution") else ""
            parts.append(f'<blockquote class="block-quote"><p>{_esc(block["text"])}</p>{attribution}</blockquote>')
        elif kind == "table":
            title = f'<div class="block-label">{_esc(block["title"])}</div>' if block.get("title") else ""
            head = ""
            if block.get("headers"):
                head = "<thead><tr>" + "".join(f"<th>{_esc(cell)}</th>" for cell in block["headers"]) + "</tr></thead>"
            body = "<tbody>" + "".join("<tr>" + "".join(f"<td>{_esc(cell)}</td>" for cell in row) + "</tr>" for row in block["rows"]) + "</tbody>"
            parts.append(f'{title}<table class="block-table">{head}{body}</table>')
        elif kind == "rule":
            parts.append('<hr class="block-rule" />')
        elif kind == "diagram":
            title = f'<div class="block-label">{_esc(block["title"])}</div>' if block.get("title") else ""
            source = f' <span class="diagram-source">Source: {_esc(block["source"])}</span>' if block.get("source") else ""
            parts.append(
                f'<figure class="block-diagram">{title}{block["svg"]}'
                f'<figcaption>{_esc(block["caption"])}{source}</figcaption></figure>'
            )
    return "".join(parts)


def _structured_page_html(*, spread: dict[str, Any], page_side: str, spec: dict[str, Any],
                          template_geom: dict[str, Any], trim: dict[str, float], page_number: int,
                          art: dict[str, Any] | None, book_title: str = "") -> str:
    content = (spread.get("pages") or {}).get(page_side) or {"blocks": []}
    layout = spec.get("layout", "text")
    margins = template_geom.get("margins_in") or {"top": 0.7, "bottom": 0.7, "inner": 0.75, "outer": 0.55}
    left_margin = margins["outer"] if page_side == "left" else margins["inner"]
    right_margin = margins["inner"] if page_side == "left" else margins["outer"]
    inline_art = spread.get("inline_art")
    has_inline_art = art is not None and inline_art and inline_art.get("page") == page_side
    # Structured pages use one deliberate inline plate/diagram on the assigned
    # page instead of a decorative cropped strip on the facing page.
    has_detail_art = False
    bottom_padding = float(margins["bottom"])
    style = f"padding:{margins['top']}in {right_margin:.4f}in {bottom_padding:.4f}in {left_margin:.4f}in;"
    if spec.get("ground"):
        style += f"background:{_esc(spec['ground'])};"
    art_html = ""
    if has_inline_art:
        height_in = float(inline_art.get("height_fraction", 0.3)) * float(trim["height"])
        art_html = (
            f'<figure class="inline-art" style="height:{height_in:.4f}in">'
            f'<img src="{_esc(art["path"])}" alt="{_esc(art["alt"])}" /></figure>'
        )
    detail_html = ""
    if has_detail_art:
        crops = ["22% 42%", "76% 46%", "48% 28%", "32% 68%"]
        crop = crops[(int(spread.get("index", 0)) + (0 if page_side == "left" else 1)) % len(crops)]
        spot_geometry = "bottom:.30in;height:.78in;" if page_side == "left" else "bottom:.44in;height:.56in;"
        detail_html = (f'<div class="page-detail-spot" aria-hidden="true" '
                       f'style="background-image:url(\'{_esc(art["path"])}\');background-position:{crop};{spot_geometry}"></div>')
    heading_html = f'<h1 class="page-heading">{_esc(content["heading"])}</h1>' if content.get("heading") else ""
    running_html = f'<div class="running-head">{_esc(content["running_head"])}</div>' if content.get("running_head") else ""
    blocks_html = _render_block_list(content.get("blocks") or [])
    content_class = "page-content"
    if spread.get("structured_columns") == 2:
        content_class += " has-columns"
    content_html = f'<div class="{content_class}">{heading_html}{running_html}{blocks_html}</div>'
    folio_text = content.get("folio") or str(page_number)
    folio_html = f'<div class="folio">{_esc(folio_text)}</div>'
    runner_label = book_title or ""
    runner_html = (f'<div class="page-runner" aria-hidden="true"><span>{_esc(runner_label)}</span>'
                   f'<span class="runner-rule"></span></div>') if layout in {"novel", "workbook", "nonfiction", "chapter"} else ""
    body = (art_html + runner_html + content_html) if (has_inline_art and inline_art.get("position") == "top") else (runner_html + content_html + art_html)
    if detail_html:
        body += detail_html
    align_class = " align-center" if spec.get("align") == "center" else ""
    page_type_class = f" page-type-{_esc(spread.get('page_type'))}" if spread.get("page_type") else ""
    return (f'<div class="structured-page layout-{_esc(layout)}{align_class}{page_type_class} side-{_esc(page_side)}" '
            f'style="{style}">{body}{folio_html}</div>')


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
    design = compiled.get("design") or {}
    theme = str(design.get("theme") or "")
    if template_id == "picture-book" or theme == "natural-history-atlas":
        literata = _load_design_font("literata")
        if literata is not None:
            fonts = {**fonts, "display": literata}
    type_values = _template_type_values(template_doc, preset)
    body_pt, leading, measure, text_align = type_values["body_pt"], type_values["leading"], type_values["measure_chars"], type_values["text_align"]
    story_text_pt = template_geom.get("story_text_pt")
    if isinstance(story_text_pt, bool) or not isinstance(story_text_pt, (int, float)) or story_text_pt <= 0:
        story_text_pt = body_pt
    paper = template_geom.get("paper") or _template_value(template_doc, "grid and text placement", "text_page_ground", "#F3F3F1")
    if not isinstance(paper, str) or not paper.startswith("#"):
        paper = "#F3F3F1"
    accent = template_geom.get("accent") or "#B84B31"
    if isinstance(design.get("paper"), str) and design["paper"].startswith("#"):
        paper = design["paper"]
    if isinstance(design.get("accent"), str) and design["accent"].startswith("#"):
        accent = design["accent"]
    css = f"""
@page {{ size: {trim['width']}in {trim['height']}in; margin: 0; }}
* {{ box-sizing: border-box; -webkit-print-color-adjust: exact; print-color-adjust: exact; }}
*, *::before, *::after {{ -webkit-print-color-adjust: exact; print-color-adjust: exact; }}
html, body {{ margin: 0; padding: 0; }}
body {{ font-family: var(--book-body-font); color: #17212b; }}
.sheet {{ position: relative; width: {trim['width']}in; height: {trim['height']}in; overflow: hidden; break-after: page; page-break-after: always; background: {paper}; }}
.half-title, .title-page, .matter-page, .closing-page, .plate-verso {{ position: absolute; inset: 0; }}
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
.zone .text-block {{ font-size: {body_pt}pt; line-height: {leading}; text-align: {text_align}; max-width: 100%; width: 100%; color: #17212b; hyphens: none; overflow-wrap: normal; background: #fff8e8; padding: .16in .20in; border-radius: .16in; }}
.zone.ink-light .text-block {{ color: #17212b; }}
.zone.zone-landmark .text-block {{ font-family: var(--book-display-font); font-size: 31pt; line-height: 1.02; letter-spacing: -.025em; font-weight: 700; text-align: left; max-width: none; }}
.zone.zone-lead .text-block {{ font-size: 15pt; line-height: 1.42; text-align: left; }}
.zone.wash .text-block {{ background: #fff4df; padding: .18in .22in; border-radius: .20in; }}
.zone.circle-wash .text-block {{ background: #fff8e8; border-radius: 50%; padding: 14%; display: flex; align-items: center; justify-content: center; border: .025in solid var(--book-accent); }}
.face-paper {{ position: absolute; inset: 0; background: linear-gradient(160deg, {paper} 0%, #fffaf0 100%); }}
.face-paper::before {{ content: ""; position: absolute; inset: .34in; border: .025in solid var(--book-accent); border-radius: .22in; opacity: .45; }}
.face-paper::after {{ content: ""; position: absolute; left: .55in; right: .55in; top: .44in; height: .035in; background: var(--book-accent); opacity: .4; }}
.face-paper .zone {{ z-index: 1; }}
.face-paper .zone .text-block {{ margin: 0 auto; font-family: var(--book-display-font); font-size: {body_pt * 1.04:.1f}pt; font-weight: 600; background: transparent; box-shadow: none; padding: 0; border-top: 0; max-width: none; color: #19302c; }}
.title-page {{ display: flex; flex-direction: column; justify-content: center; padding: 1.0in; background: linear-gradient(160deg, {paper} 0%, #fffaf0 100%); }}
.title-page::before {{ content: ""; position: absolute; inset: .32in; border: .03in solid var(--book-accent); border-radius: .26in; opacity: .55; }}
.title-page .title-card {{ position: relative; }}
.title-page .title-card {{ background: #fff8e8; border-radius: .24in; padding: .45in .50in; max-width: 5.2in; border-top: .06in solid var(--book-accent); box-shadow: 0 .04in .14in rgba(23,33,43,.20); }}
.title-page .title {{ font-family: var(--book-display-font); font-size: 40pt; line-height: 1.02; letter-spacing: -.02em; margin: 0 0 .16in; }}
.title-page .author-line {{ font-family: var(--book-body-font); font-size: 16pt; line-height: 1.3; letter-spacing: .04em; margin: 0 0 .22in; color: #3d4b55; }}
.title-page .subtitle {{ font-size: 17pt; line-height: 1.35; margin: 0 0 .26in; color: #3d4b55; }}
.title-page .promise {{ font-size: 13pt; line-height: 1.45; max-width: 4.2in; font-style: italic; color: #3d4b55; }}
.title-page .rule {{ width: .9in; height: .05in; background: {accent}; margin: 0 0 .28in; }}
.title-page .imprint {{ margin-top: .3in; font-size: 11pt; letter-spacing: .08em; text-transform: uppercase; color: #5d6970; }}
.half-title {{ display: flex; align-items: center; justify-content: center; padding: .9in; text-align: center; background: linear-gradient(160deg, {paper} 0%, #fffaf0 100%); }}
.half-title .title {{ font-family: var(--book-display-font); font-size: 28pt; line-height: 1.15; letter-spacing: .01em; }}
.matter-page {{ padding: 1.0in 1.1in; display: flex; flex-direction: column; justify-content: center; background: linear-gradient(160deg, {paper} 0%, #fffaf0 100%); }}
.matter-page h2 {{ font-family: var(--book-display-font); font-size: 26pt; line-height: 1.2; margin: 0 0 .22in; color: #19302c; }}
.matter-page h2::after {{ content: ""; display: block; width: .8in; height: .045in; background: {accent}; margin-top: .14in; }}
.matter-page p {{ font-size: 14pt; line-height: 1.5; max-width: 4.7in; margin: 0 0 .16in; }}
.matter-page.intimate {{ text-align: center; align-items: center; }}
.matter-page.intimate h2 {{ font-size: 16pt; letter-spacing: .14em; text-transform: uppercase; color: #5d6970; }}
.matter-page.intimate h2::after {{ margin: .14in auto 0; width: .5in; }}
.matter-page.intimate p {{ font-size: 16pt; font-style: italic; max-width: 3.9in; }}
.matter-page .imprint {{ margin-top: .32in; font-size: 11pt; line-height: 1.5; color: #5d6970; }}
.colophon {{ font-size: 11pt; line-height: 1.45; color: #4a5862; max-width: 4.4in; }}
.closing-page {{ display: flex; align-items: flex-end; justify-content: center; padding: .8in; }}
.closing-page .exit-spot {{ width: 1.15in; height: 1.15in; object-fit: contain; opacity: .92; }}
.structured-sheet {{ background: {paper}; }}
.structured-page {{ position: absolute; inset: 0; display: flex; flex-direction: column; font-family: var(--book-body-font); color: #17212b; overflow: hidden; }}
.structured-page .page-content {{ flex: 1; min-height: 0; overflow: hidden; font-size: {body_pt}pt; line-height: {leading}; text-align: {text_align}; overflow-wrap: break-word; }}
.structured-page .page-content.has-columns {{ column-count: 2; column-gap: .3in; }}
.structured-sheet.align-center .page-content {{ text-align: center; }}
.structured-page .page-heading {{ font-family: var(--book-display-font); font-size: 1.85em; line-height: 1.06; letter-spacing: -.015em; margin: 0 0 .16in; }}
.structured-page .running-head {{ font-size: .72em; letter-spacing: .12em; text-transform: uppercase; color: #6b757c; margin: 0 0 .14in; }}
.structured-page .folio {{ flex: 0 0 auto; font-size: .78em; color: #5d6970; text-align: center; padding-top: .06in; }}
.structured-page .inline-art {{ width: 100%; overflow: hidden; margin: 0 0 .16in; break-inside: avoid; }}
.structured-page .inline-art img {{ width: 100%; height: 100%; object-fit: cover; display: block; }}
.block-heading {{ font-family: var(--book-display-font); line-height: 1.08; letter-spacing: -.01em; margin: 0 0 .12em; break-after: avoid; }}
.block-heading-1 {{ font-size: 1.7em; }}
.block-heading-2 {{ font-size: 1.32em; margin-top: .06in; }}
.block-heading-3 {{ font-size: 1.08em; margin-top: .06in; }}
.block-paragraph {{ margin: 0 0 .58em; }}
.block-label {{ font-family: var(--book-display-font); font-size: .92em; letter-spacing: .06em; text-transform: uppercase; color: var(--book-accent, #B84B31); margin: .04in 0 .06in; font-weight: 600; }}
.block-list {{ margin: 0 0 .14in; padding-left: .24in; }}
.block-list li {{ margin: 0 0 .05in; }}
.checklist {{ list-style: none; margin: 0 0 .14in; padding: 0; }}
.checklist li {{ display: flex; gap: .1in; margin: 0 0 .08in; }}
.checklist .checkbox {{ flex: 0 0 auto; width: .14in; height: .14in; border: .012in solid #4a5862; margin-top: .06in; border-radius: .015in; }}
.writing-lines {{ margin: .04in 0 .16in; }}
.writing-line {{ height: .31in; border-bottom: .008in solid rgba(23,33,43,.26); }}
.block-box {{ border: .01in solid rgba(23,33,43,.16); border-radius: .05in; padding: .11in .14in; margin: 0 0 .14in; background: rgba(255,255,255,.62); break-inside: avoid; }}
.block-box.box-example {{ background: rgba(184,75,49,.07); }}
.block-box.box-prompt {{ border-left: .055in solid var(--book-accent, #B84B31); }}
.block-box.box-answer {{ background: rgba(23,33,43,.055); }}
.block-box.box-warning {{ border-color: #a34a2b; background: rgba(163,74,43,.08); }}
.block-box.box-definition {{ border-left: .055in solid #1f6f78; }}
.block-box-title {{ font-family: var(--book-display-font); font-size: 1em; margin: 0 0 .06in; }}
.block-box-text {{ margin: 0 0 .06in; }}
.block-quote {{ margin: .1in 0 .16in; padding-left: .16in; border-left: .04in solid var(--book-accent, #B84B31); font-style: italic; }}
.block-quote cite {{ display: block; font-style: normal; font-size: .8em; color: #5d6970; margin-top: .06in; }}
.block-table {{ width: 100%; border-collapse: collapse; font-size: .9em; margin: 0 0 .14in; break-inside: avoid; }}
.block-table th, .block-table td {{ border-bottom: .008in solid rgba(23,33,43,.22); padding: .045in .06in; text-align: left; vertical-align: top; }}
.block-table th {{ font-family: var(--book-display-font); font-weight: 600; background: rgba(23,33,43,.04); }}
.block-rule {{ border: 0; border-top: .01in solid rgba(23,33,43,.25); margin: .14in 0; }}
.layout-workbook .block-heading-2 {{ color: var(--book-accent, #B84B31); }}
.layout-journal .block-heading {{ letter-spacing: .015em; }}
.layout-journal .block-box.box-prompt {{ border: 0; border-top: .045in solid var(--book-accent, #B84B31); background: transparent; padding: .12in 0; }}
.layout-novel .page-content, .layout-chapter .page-content {{ hyphens: auto; }}
.layout-nonfiction .block-heading-1 {{ font-size: 1.5em; }}

/* Rich page system: recurring runners, tinted grounds, designed text blocks and illustrations */
.structured-page {{ background:
  radial-gradient(circle at 94% 7%, {_css_rgba(accent, 0.11)} 0 9%, transparent 30%),
  linear-gradient(166deg, #fffefb 0%, {paper} 58%, {_css_rgba(accent, 0.055)} 100%); }}
.structured-page::before {{ content: ""; position: absolute; left: 0; top: 0; bottom: 0; width: .075in; background: {accent}; opacity: .88; }}
.structured-page.layout-novel::before, .structured-page.layout-chapter::before {{ display: none; }}
.structured-page .page-runner {{ flex: 0 0 auto; display: flex; align-items: center; gap: .12in; font-family: var(--book-display-font); font-size: .64em; letter-spacing: .15em; text-transform: uppercase; color: #6b757c; margin: 0 0 .17in; }}
.structured-page .page-runner .runner-rule {{ flex: 1; height: .008in; background: {_css_rgba(accent, 0.32)}; }}
.structured-page.layout-novel .page-runner, .structured-page.layout-chapter .page-runner {{ display: none; }}
.structured-page .page-content {{ line-height: 1.48; }}
.structured-page.layout-nonfiction .page-content, .structured-page.layout-workbook .page-content {{ font-size: 1.07em; }}
.structured-page .page-heading {{ position: relative; font-size: 1.95em; line-height: 1.06; letter-spacing: -.025em; margin: 0 0 .24in; padding-bottom: .12in; }}
.structured-page .page-heading::after {{ content: ""; position: absolute; left: 0; bottom: 0; width: .78in; height: .055in; background: {accent}; }}
.structured-page .block-paragraph {{ margin: 0 0 .62em; orphans: 3; widows: 3; }}
.structured-page .block-heading {{ margin: .16in 0 .1in; }}
.structured-page .block-heading-2 {{ font-size: 1.28em; color: {accent}; }}
.structured-page .block-heading-3 {{ font-size: 1.03em; letter-spacing: .02em; }}
.structured-page .block-list {{ margin: .02in 0 .18in; padding-left: .26in; }}
.structured-page .block-list li {{ margin: 0 0 .075in; padding-left: .03in; }}
.structured-page .block-list li::marker {{ color: {accent}; font-weight: 700; }}
.structured-page .block-label {{ display: inline-block; font-size: .78em; letter-spacing: .13em; color: {accent}; border-bottom: .02in solid {_css_rgba(accent, 0.35)}; padding-bottom: .035in; margin: .04in 0 .09in; }}
.structured-page .block-box {{ position: relative; border: .012in solid {_css_rgba(accent, 0.24)}; border-left: .06in solid {accent}; border-radius: .09in; padding: .14in .18in .14in .2in; margin: .16in 0; background: #fffaf0; box-shadow: 0 .015in .05in rgba(23,33,43,.06); font-size: .97em; }}
.structured-page .block-box.box-example {{ background: {_css_rgba(accent, 0.07)}; }}
.structured-page .block-box.box-prompt {{ background: {_css_rgba(accent, 0.10)}; border-left-color: {accent}; }}
.structured-page .block-box.box-answer {{ background: rgba(23,33,43,.045); border-left-color: #4a5862; }}
.structured-page .block-box.box-warning {{ background: rgba(163,74,43,.08); border-left-color: #a34a2b; }}
.structured-page .block-box.box-definition {{ background: rgba(31,111,120,.08); border-left-color: #1f6f78; }}
.structured-page .block-box-title {{ font-family: var(--book-display-font); font-size: 1.02em; margin: 0 0 .07in; color: #1b2a33; }}
.structured-page .block-box-text:last-child, .structured-page .block-box .block-list:last-child {{ margin-bottom: 0; }}
.structured-page .block-table {{ width: 100%; border-collapse: separate; border-spacing: 0; border: .012in solid {_css_rgba(accent, 0.26)}; border-radius: .08in; overflow: hidden; font-size: .9em; margin: .12in 0 .2in; }}
.structured-page .block-table th, .structured-page .block-table td {{ border-bottom: .008in solid rgba(23,33,43,.14); padding: .07in .085in; text-align: left; vertical-align: top; }}
.structured-page .block-table th {{ font-family: var(--book-display-font); font-size: .88em; letter-spacing: .06em; text-transform: uppercase; background: {_css_rgba(accent, 0.12)}; color: #1b2a33; }}
.structured-page .block-table tr:last-child td {{ border-bottom: 0; }}
.structured-page .block-table tbody tr:nth-child(even) td {{ background: rgba(23,33,43,.022); }}
.structured-page .block-quote {{ margin: .14in 0 .2in; padding: .08in 0 .08in .18in; border-left: .045in solid {accent}; font-size: 1.08em; line-height: 1.42; color: #263740; }}
.structured-page .checklist .checkbox {{ width: .17in; height: .17in; border: .018in solid {accent}; border-radius: .035in; margin-top: .045in; background: #fffdf8; }}
.structured-page .writing-line {{ height: .40in; border-bottom: .012in solid rgba(23,33,43,.34); }}
.structured-page .inline-art {{ margin: 0 0 .18in; border: .045in solid #fff; border-radius: .14in; box-shadow: 0 .025in .09in rgba(23,33,43,.16); background: #f1eadc; }}
.structured-page .inline-art img {{ object-position: center 42%; }}
.structured-page .page-detail-spot {{ position: absolute; left: 6.2%; right: 6.2%; bottom: .34in; height: .70in; border-radius: .16in; border: .025in solid #fff; box-shadow: 0 .02in .08in rgba(23,33,43,.16); background-color: #ece4d3; background-size: cover; background-repeat: no-repeat; opacity: .96; }}
.structured-page .folio {{ flex: 0 0 auto; font-family: var(--book-display-font); font-size: .66em; letter-spacing: .14em; color: #5d6970; text-align: center; padding-top: .08in; }}
.structured-page.layout-novel .page-content, .structured-page.layout-chapter .page-content {{ font-size: 11.35pt; line-height: 1.46; text-align: justify; color: #1c252d; padding-top: .04in; }}
.structured-page.layout-novel .block-paragraph, .structured-page.layout-chapter .block-paragraph {{ margin: 0 0 .08em; text-indent: 1.15em; }}
.structured-page.layout-novel .page-content > .block-paragraph:first-child, .structured-page.layout-chapter .block-paragraph:first-of-type {{ text-indent: 0; }}
.structured-page.layout-novel .block-heading {{ font-family: var(--book-display-font); font-size: 1.5em; letter-spacing: -.015em; margin: 0 0 .16in; }}
.structured-page.layout-chapter .page-content {{ text-align: left; }}
.structured-page.layout-chapter .page-heading {{ font-family: var(--book-display-font); font-size: 2.5em; line-height: 1.02; letter-spacing: -.025em; text-align: center; margin: 0 0 .1in; padding-bottom: .16in; }}
.structured-page.layout-chapter .page-heading::after {{ left: 50%; transform: translateX(-50%); width: .62in; height: .04in; }}
.structured-page.layout-chapter .page-content::before {{ content: ""; display: block; width: .13in; height: .13in; border: .014in solid {accent}; transform: rotate(45deg); margin: .16in auto .28in; opacity: .72; }}
.structured-page.layout-chapter .block-paragraph:first-of-type {{ text-indent: 0; font-size: 1.03em; }}
.structured-page.layout-chapter .block-paragraph:first-of-type::first-letter {{ float: left; font-family: var(--book-display-font); font-size: 3.25em; line-height: .82; padding: .055em .09em 0 0; color: {accent}; }}
.structured-page.layout-chapter .block-paragraph + .block-paragraph {{ text-indent: 1.15em; }}
.structured-page.page-type-scene-break .page-content::before {{ content: ""; display: block; width: .13in; height: .13in; border: .014in solid {accent}; transform: rotate(45deg); margin: .26in auto .24in; opacity: .65; }}
.face-paper {{ background:
  radial-gradient(circle at 86% 12%, {_css_rgba(accent, 0.13)} 0 9%, transparent 28%),
  linear-gradient(155deg, {paper} 0%, #fff9ed 56%, {_css_rgba(accent, 0.07)} 100%); }}
.face-paper::before {{ border-color: {_css_rgba(accent, 0.55)}; }}
.text-page-spot {{ position: absolute; width: 3.75in; height: 3.75in; border-radius: 50%; background-size: 235%; background-repeat: no-repeat; background-position: center; border: .055in solid #fff; box-shadow: 0 .035in .12in rgba(23,33,43,.22); z-index: 1; -webkit-mask-image: radial-gradient(circle at center, black 64%, rgba(0,0,0,.86) 80%, transparent 100%); mask-image: radial-gradient(circle at center, black 64%, rgba(0,0,0,.86) 80%, transparent 100%); }}
.text-page-spot.side-right {{ right: .55in; top: .35in; }}
.text-page-spot.side-left {{ left: .55in; top: .35in; }}
.plate-verso {{ display: flex; align-items: center; justify-content: center; }}
.plate-verso::before {{ display: none; }}
.plate-verso .plate-ornament {{ width: .18in; height: .18in; border: .015in solid {_css_rgba(accent, 0.55)}; transform: rotate(45deg); }}
"""
    css += f"""
/* Native book furniture and technical/diagram blocks */
.half-ornament {{ width: .17in; height: .17in; border: .014in solid var(--book-accent); transform: rotate(45deg); margin: 0 auto .34in; opacity: .78; }}
.copyright-page p {{ font-size: 10.5pt; line-height: 1.55; color: #4b5a61; max-width: 4.5in; margin: 0 0 .12in; }}
.copyright-page .copyright-title {{ font-family: var(--book-display-font); font-size: 13pt; color: #24343c; margin-bottom: .18in; }}
.closing-page {{ padding: 0; align-items: stretch; justify-content: stretch; }}
.closing-page .exit-spot {{ width: 100%; height: 100%; border-radius: 0; object-fit: cover; border: 0; box-shadow: none; opacity: 1; }}
.block-diagram {{ margin: .16in 0 .2in; padding: .12in .14in .1in; border: .01in solid rgba(23,33,43,.28); background: #fff; break-inside: avoid; }}
.block-diagram .block-label {{ display: block; margin: 0 0 .08in; border-bottom: 0; }}
.block-diagram svg {{ display: block; width: 100%; height: auto; }}
.block-diagram svg text {{ font-family: var(--book-body-font); fill: #17212b; }}
.block-diagram figcaption {{ margin-top: .08in; font-size: .78em; line-height: 1.38; color: #4b5a61; font-style: italic; }}
.block-diagram .diagram-source {{ font-style: normal; color: #68767c; }}

/* Picture-book: storybook paper, clean type, arch-window spot illustrations */
.template-picture-book .half-title, .template-picture-book .title-page, .template-picture-book .matter-page, .template-picture-book .face-paper {{ background: #f8eedb; }}
.template-picture-book .title-page {{ padding: 1.05in .95in; }}
.template-picture-book .title-page::before {{ inset: .38in; border: .018in double {_css_rgba(accent, 0.55)}; border-radius: .05in; opacity: .7; }}
.template-picture-book .title-page .title-card {{ background: transparent; border: 0; box-shadow: none; border-radius: 0; padding: .16in 0; max-width: 5.1in; }}
.template-picture-book .title-page .rule {{ width: .72in; height: .045in; margin: 0 0 .24in; }}
.template-picture-book .title-page .title {{ font-family: var(--book-display-font); font-size: 39pt; line-height: 1.03; letter-spacing: -.015em; }}
.template-picture-book .title-page .author-line {{ font-family: var(--book-body-font); font-size: 15pt; letter-spacing: .03em; color: #33464d; margin-bottom: .18in; }}
.template-picture-book .title-page .subtitle {{ font-family: var(--book-body-font); font-size: 15pt; line-height: 1.35; color: #33464d; margin-bottom: .26in; }}
.template-picture-book .title-page .imprint {{ font-size: 9.5pt; letter-spacing: .16em; color: #647277; margin-top: .22in; }}
.template-picture-book .half-title .title {{ font-size: 30pt; color: #263c42; }}
.template-picture-book .matter-page {{ padding: 1.05in 1.15in; }}
.template-picture-book .matter-page h2 {{ font-size: 22pt; color: #22383f; }}
.template-picture-book .matter-page h2::after {{ background: var(--book-accent); height: .035in; }}
.template-picture-book .matter-page p {{ font-family: var(--book-body-font); font-size: 14pt; line-height: 1.58; color: #34494f; max-width: 4.5in; }}
.template-picture-book .copyright-page p {{ font-size: 10pt; line-height: 1.55; }}
.template-picture-book .face-paper {{
  background:
    radial-gradient(circle at 84% 12%, {_css_rgba(accent, 0.16)} 0 12%, transparent 34%),
    radial-gradient(circle at 12% 90%, {_css_rgba(accent, 0.10)} 0 11%, transparent 32%),
    linear-gradient(155deg, #fcf4e5 0%, var(--book-paper) 55%, #f2e2c8 100%);
}}
.template-picture-book .face-paper::before, .template-picture-book .face-paper::after {{ display: none; }}
.template-picture-book .text-page-spot {{
  width: 5.15in; height: 3.55in; left: 1.675in; right: auto; top: .56in;
  border-radius: 2.6in 2.6in .10in .10in;
  border: .06in solid #fffaf0; box-shadow: 0 .035in .12in rgba(23,33,43,.20);
  background-size: cover; background-position: center;
  -webkit-mask-image: none; mask-image: none;
}}
.template-picture-book .text-page-spot.side-left, .template-picture-book .text-page-spot.side-right {{ left: 1.675in; right: auto; top: .56in; }}
.template-picture-book .face-paper .zone {{ z-index: 2; align-items: center; }}
.template-picture-book .face-paper .zone::before {{
  content: ""; display: block; width: .52in; height: .028in; border-radius: .03in;
  background: var(--book-accent); opacity: .72; margin-bottom: .16in;
}}
.template-picture-book .face-paper .zone .text-block {{
  background: transparent !important; padding: 0 !important; border-radius: 0; box-shadow: none;
  font-family: var(--book-body-font); font-size: {story_text_pt:.1f}pt; line-height: 1.38; font-weight: 500;
  text-align: center; color: #22363d; max-width: 4.6in;
}}
.template-picture-book .face-paper .zone .text-block::first-letter {{
  font-family: var(--book-display-font); font-size: 1.6em; font-weight: 700; color: var(--book-accent);
}}
.template-picture-book .zone .text-block {{
  font-family: var(--book-body-font); font-weight: 400; background: transparent; padding: 0;
  box-shadow: none; border-radius: 0; text-shadow: 0 .02in .10in rgba(255,250,240,.72);
}}
.template-picture-book .zone.wash {{
  background: #fff9ec; border-radius: .16in; padding: .10in .14in;
  box-shadow: 0 .02in .08in rgba(23,33,43,.12);
}}
.template-picture-book .zone.wash .text-block {{
  background: transparent; padding: 0; border-radius: 0; box-shadow: none; text-shadow: none;
}}
.template-picture-book .zone.zone-landmark .text-block {{ font-family: var(--book-display-font); font-size: 33pt; line-height: 1.04; }}
.template-picture-book .zone.zone-lead .text-block {{ font-size: 18pt; }}

/* Early reader: generous paper text pages, large clear type and a soft oval balloon */
.template-early-reader .half-title, .template-early-reader .title-page, .template-early-reader .matter-page {{ background: #fbf3e2; }}
.template-early-reader .title-page::before {{ inset: .36in; border: .02in solid {_css_rgba(accent, 0.55)}; border-radius: .06in; opacity: .8; }}
.template-early-reader .title-page .title-card {{ background: #fffaf0; border-radius: .20in; padding: .34in .40in; border-top: .07in solid var(--book-accent); box-shadow: 0 .03in .12in rgba(23,33,43,.14); }}
.template-early-reader .title-page .title {{ font-size: 42pt; }}
.template-early-reader .face-paper {{
  background:
    radial-gradient(circle at 86% 12%, {_css_rgba(accent, 0.14)} 0 12%, transparent 34%),
    linear-gradient(155deg, #fdf7ea 0%, var(--book-paper) 60%, #f4e6cd 100%);
}}
.template-early-reader .face-paper .zone {{ align-items: flex-start; }}
.template-early-reader .face-paper .zone::before {{
  content: ""; display: block; width: .55in; height: .035in; border-radius: .04in;
  background: var(--book-accent); opacity: .75; margin-bottom: .18in;
}}
.template-early-reader .face-paper .zone .text-block {{
  background: transparent !important; box-shadow: none; border-radius: 0; padding: 0 !important;
  font-family: var(--book-body-font); font-size: {body_pt:.1f}pt; line-height: 1.32; font-weight: 500;
  text-align: left; color: #22363d; max-width: 4.8in;
}}
.template-early-reader .face-paper .zone .text-block::first-letter {{
  font-family: var(--book-display-font); font-weight: 700; color: var(--book-accent);
}}
.template-early-reader .zone.circle-wash {{ align-items: center; }}
.template-early-reader .zone.circle-wash .text-block {{
  background: #fff8e8 !important; display: flex; align-items: center; justify-content: center;
  border-radius: .85in; border: .028in solid var(--book-accent); padding: .18in .40in !important;
  font-size: {body_pt * 0.84:.1f}pt; line-height: 1.2; text-align: center; color: #22363d;
  max-width: 4.1in; margin: 0 auto;
}}
.template-early-reader .zone.circle-wash .text-block::first-letter {{ color: inherit; font-family: inherit; font-weight: 500; }}
.template-early-reader .matter-page h2 {{ font-size: 23pt; color: #22383f; }}
.template-early-reader .matter-page p {{ font-size: 14pt; line-height: 1.58; color: #34494f; max-width: 4.6in; }}

/* Natural-history atlas theme for technical illustrated nonfiction */
.theme-natural-history-atlas {{ --book-display-font: "Literata"; }}
.theme-natural-history-atlas .half-title, .theme-natural-history-atlas .title-page, .theme-natural-history-atlas .matter-page {{ background: #fcfbf6; }}
.theme-natural-history-atlas .half-title .title {{ font-family: var(--book-display-font); font-size: 29pt; color: #172126; }}
.theme-natural-history-atlas .title-page::before {{ inset: .36in; border: .008in solid rgba(23,33,43,.38); border-radius: 0; opacity: 1; }}
.theme-natural-history-atlas .title-page .title-card {{ background: transparent; border: 0; box-shadow: none; border-radius: 0; border-top: 0; padding: .1in 0; max-width: 5.7in; }}
.theme-natural-history-atlas .title-page .rule {{ width: 1.15in; height: .035in; background: var(--book-accent); margin-bottom: .26in; }}
.theme-natural-history-atlas .title-page .title {{ font-family: var(--book-display-font); font-size: 40pt; line-height: 1.0; letter-spacing: -.02em; }}
.theme-natural-history-atlas .title-page .author-line {{ font-family: var(--book-display-font); font-size: 15pt; letter-spacing: .02em; color: #38484f; }}
.theme-natural-history-atlas .title-page .subtitle {{ font-family: var(--book-display-font); font-style: italic; font-size: 17pt; color: #38484f; }}
.theme-natural-history-atlas .title-page .imprint {{ font-size: 9.5pt; letter-spacing: .17em; color: #5a686d; }}
.theme-natural-history-atlas .matter-page h2 {{ font-family: var(--book-display-font); font-size: 23pt; font-weight: 600; color: #172126; }}
.theme-natural-history-atlas .matter-page h2::after {{ height: .03in; width: .68in; background: var(--book-accent); }}
.theme-natural-history-atlas .matter-page p {{ font-family: var(--book-body-font); font-size: 13pt; line-height: 1.56; color: #26363d; max-width: 4.9in; }}
.theme-natural-history-atlas .copyright-page p {{ font-size: 10.5pt; line-height: 1.55; color: #4a5a61; }}
.theme-natural-history-atlas .copyright-page .copyright-title {{ font-family: var(--book-display-font); font-size: 13pt; color: #172126; margin-bottom: .16in; }}
.theme-natural-history-atlas .structured-page {{ background: #fcfbf6; }}
.theme-natural-history-atlas .structured-page::before {{ display: none; }}
.theme-natural-history-atlas .structured-page::after {{ content: ""; position: absolute; inset: .28in; border: .008in solid rgba(23,33,43,.28); pointer-events: none; }}
.theme-natural-history-atlas .structured-page .page-runner {{ font-family: var(--book-display-font); font-size: .62em; letter-spacing: .18em; color: #55656b; margin-bottom: .2in; }}
.theme-natural-history-atlas .structured-page .page-runner .runner-rule {{ height: .006in; background: rgba(23,33,43,.3); }}
.theme-natural-history-atlas .structured-page .page-content {{ font-size: 1.02em; line-height: 1.52; }}
.theme-natural-history-atlas .structured-page .page-heading {{ font-family: var(--book-display-font); font-weight: 600; font-size: 2.05em; letter-spacing: -.02em; color: #172126; margin-bottom: .22in; padding-bottom: .12in; }}
.theme-natural-history-atlas .structured-page .page-heading::after {{ width: 1.2in; height: .03in; background: var(--book-accent); }}
.theme-natural-history-atlas .structured-page .block-heading {{ font-family: var(--book-display-font); }}
.theme-natural-history-atlas .structured-page .block-heading-2 {{ color: #172126; font-size: 1.22em; font-weight: 600; }}
.theme-natural-history-atlas .structured-page .block-label {{ font-family: var(--book-display-font); font-size: .72em; letter-spacing: .16em; color: var(--book-accent); border-bottom: 0; }}
.theme-natural-history-atlas .structured-page .block-box {{ border: .01in solid rgba(23,33,43,.28); border-left: .035in solid var(--book-accent); border-radius: 0; background: #f8f5ec; box-shadow: none; font-size: .94em; }}
.theme-natural-history-atlas .structured-page .block-table {{ border: 0; border-top: .018in solid #172126; border-bottom: .018in solid #172126; border-radius: 0; font-size: .86em; }}
.theme-natural-history-atlas .structured-page .block-table th {{ background: transparent; border-bottom: .01in solid #172126; font-family: var(--book-display-font); letter-spacing: .04em; text-transform: none; font-size: .92em; }}
.theme-natural-history-atlas .structured-page .block-table td {{ border-bottom: .006in solid rgba(23,33,43,.18); }}
.theme-natural-history-atlas .structured-page .block-table tbody tr:nth-child(even) td {{ background: rgba(23,33,43,.025); }}
.theme-natural-history-atlas .structured-page .inline-art {{ border: .01in solid rgba(23,33,43,.45); border-radius: 0; box-shadow: none; background: #fff; padding: .055in; margin-bottom: .2in; }}
.theme-natural-history-atlas .structured-page .folio {{ font-family: var(--book-display-font); font-style: italic; letter-spacing: .05em; color: #55656b; }}
.theme-natural-history-atlas .structured-page .page-detail-spot {{ display: none; }}
.theme-natural-history-atlas .zone.wash {{
  background: radial-gradient(ellipse at 50% 50%, rgba(252,251,246,.97) 0%, rgba(252,251,246,.93) 62%, rgba(252,251,246,0) 88%);
}}
.theme-natural-history-atlas .zone.wash .text-block {{
  background: transparent; border: 0; border-radius: 0; box-shadow: none; padding: .08in .12in; text-shadow: none;
}}
.theme-natural-history-atlas .text-page-spot {{
  width: 3.35in; height: 2.65in; right: .55in; left: auto; top: .55in;
  border-radius: 0; border: .014in solid rgba(23,33,43,.5); box-shadow: none;
  background-size: cover; -webkit-mask-image: none; mask-image: none; background-color: #fff;
}}
.theme-natural-history-atlas .text-page-spot.side-left {{ left: .55in; right: auto; top: .55in; }}
.theme-natural-history-atlas .text-page-spot.side-right {{ right: .55in; left: auto; top: .55in; }}
.theme-natural-history-atlas .block-diagram {{ border: .008in solid rgba(23,33,43,.35); background: #fcfbf6; }}
.theme-natural-history-atlas .zone.zone-lead .text-block {{ font-size: 16.5pt; line-height: 1.5; }}
.theme-natural-history-atlas .zone.zone-landmark .text-block {{ font-family: var(--book-display-font); }}

/* Workbook pages: fill the page like a real practice workbook */
.template-exercise-workbook .half-title, .template-exercise-workbook .title-page, .template-exercise-workbook .matter-page {{ background: #fffdf8; }}
.template-exercise-workbook .title-page::before {{ inset: .36in; border-radius: .02in; border: .012in solid {_css_rgba(accent, 0.55)}; opacity: .8; }}
.template-exercise-workbook .title-page .title-card {{ background: transparent; border: 0; box-shadow: none; border-radius: 0; border-top: .075in solid var(--book-accent); padding: .26in 0 0; max-width: 5.4in; }}
.template-exercise-workbook .title-page .rule {{ width: 1.0in; height: .04in; background: var(--book-accent); margin-bottom: .22in; }}
.template-exercise-workbook .title-page .title {{ font-size: 41pt; }}
.template-exercise-workbook .title-page .subtitle {{ font-family: var(--book-body-font); font-size: 15.5pt; color: #34454f; }}
.template-exercise-workbook .title-page .author-line {{ font-family: var(--book-body-font); font-size: 15pt; color: #34454f; }}
.template-exercise-workbook .title-page .imprint {{ letter-spacing: .15em; font-size: 9.5pt; }}
.template-exercise-workbook .structured-page {{ background: linear-gradient(180deg, #fffdf8 0%, #fffaf1 100%); }}
.template-exercise-workbook .structured-page::before {{ width: .11in; background: var(--book-accent); opacity: .95; }}
.template-exercise-workbook .structured-page .page-runner {{ font-family: var(--book-display-font); font-size: .68em; letter-spacing: .16em; color: #66747b; margin-bottom: .18in; }}
.template-exercise-workbook .structured-page .page-content {{ font-size: 1.17em; line-height: 1.56; }}
.template-exercise-workbook .structured-page .page-heading {{ font-size: 2.08em; letter-spacing: -.025em; margin-bottom: .22in; padding-bottom: .14in; }}
.template-exercise-workbook .structured-page .page-heading::after {{ width: .9in; height: .06in; }}
.template-exercise-workbook .structured-page .block-paragraph {{ margin-bottom: .66em; }}
.template-exercise-workbook .structured-page .block-box {{ padding: .17in .21in .17in .23in; margin: .18in 0 .20in; border-radius: .04in; box-shadow: none; }}
.template-exercise-workbook .structured-page .block-box.box-example {{ background: #fdf1e4; border-color: rgba(184,75,49,.35); }}
.template-exercise-workbook .structured-page .block-box.box-prompt {{ background: #fdf3e8; border-left-color: var(--book-accent); }}
.template-exercise-workbook .structured-page .block-table {{ font-size: .94em; margin: .14in 0 .22in; }}
.template-exercise-workbook .structured-page .block-table th {{ font-size: .82em; }}
.template-exercise-workbook .structured-page .writing-line {{ height: .44in; border-bottom: .012in solid rgba(23,33,43,.38); }}
.template-exercise-workbook .structured-page .inline-art {{ border-radius: .05in; border: .035in solid #fff; box-shadow: 0 .02in .07in rgba(23,33,43,.14); }}
.template-exercise-workbook .structured-page .folio {{ font-size: .72em; color: #6a767c; }}
"""
    css += _embedded_font_css(fonts)

    # Root font variables used by the generated CSS.
    css = f":root{{--book-body-font:\"{fonts['body']['family']}\";--book-display-font:\"{fonts['display']['family']}\";--book-paper:{paper};--book-accent:{accent};}}\n" + css
    sheets: list[str] = []
    z_index = 0
    def sheet(inner: str, classes: str = "", attrs: str = "") -> None:
        nonlocal z_index
        z_index += 1
        sheets.append(f'<article class="sheet {classes}" data-page-number="{z_index}"{attrs}>{inner}</article>')

    # Front matter: a real book sequence (half-title, title, copyright, then
    # the source's own dedication/foreword pages). Internal proof provenance is
    # never printed as book copy; it lives in metadata and receipts.
    front = compiled["front_matter"]
    front_count = compiled["front_matter_pages"]
    front_items = [item for item in front if isinstance(item, dict) and item.get("title")] if isinstance(front, list) else []
    item_index = 0
    author_name = compiled.get("author") or project_author()
    publisher_name = compiled.get("publisher") or author_name
    copyright_year = compiled.get("copyright_year") or project_defaults().get("copyright_year")
    if front_count >= 1:
        sheet(f'<div class="half-title"><div class="half-ornament" aria-hidden="true"></div><div class="title">{_esc(compiled["title"])}</div></div>', "front-matter", ' data-page-kind="half-title"')
    if front_count >= 2:
        sheet(
            f'<div class="title-page"><div class="title-card"><div class="rule"></div><h1 class="title">{_esc(compiled["title"])}</h1>'
            f'<p class="author-line">by {_esc(author_name)}</p>'
            f'<p class="subtitle">{_esc(compiled["subtitle"])}</p>'
            f'<p class="imprint">{_esc(publisher_name)}</p></div></div>',
            "front-matter", ' data-page-kind="title-page"',
        )
    if front_count >= 3:
        copyright_text = str(compiled.get("copyright") or "").strip() or f"First edition, {copyright_year}. Published by {publisher_name}."
        sheet(
            f'<div class="matter-page copyright-page"><p class="copyright-title">{_esc(compiled["title"])}</p>'
            f'<p>{_esc(copyright_text)}</p>'
            f'<p>© {_esc(copyright_year)} {_esc(author_name)}. All rights reserved. No part of this book may be reproduced in any form without written permission from the publisher.</p>'
            f'<p class="imprint">{_esc(publisher_name)}</p></div>',
            "front-matter", ' data-page-kind="copyright"',
        )
    front_used = min(front_count, 3)
    while front_used < front_count:
        item = front_items[item_index] if item_index < len(front_items) else None
        if item is not None:
            item_index += 1
            intimate = " intimate" if str(item["title"]).strip().lower() in {"dedication", "epigraph", "an epigraph"} else ""
            text = str(item.get("text", ""))
            paragraphs = "".join(f'<p>{_esc(part.strip())}</p>' for part in text.split("\n") if part.strip())
            sheet(f'<div class="matter-page{intimate}"><h2>{_esc(item["title"])}</h2>{paragraphs}</div>', "front-matter", ' data-page-kind="front-matter"')
        else:
            sheet(f'<div class="matter-page intimate"><h2>About this book</h2><p>{_esc(compiled["reader_promise"])}</p></div>', "front-matter", ' data-page-kind="front-matter"')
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
                    copy_style = str(spec.get("copy_style") or "").strip()
                    style_class = f" zone-{_esc(copy_style)}" if copy_style else ""
                    inner += f'<div class="zone {ink_class} {container_class}{style_class}" style="{zone_style}"><div class="text-block">{_esc(spread["copy"])}</div></div>'
                sheet(inner, f"{classes_base} {page_side}", spread_attrs + f' data-side="{page_side}"')
        elif mode == STRUCTURED_MODE:
            for page_side in ("left", "right"):
                page_number = z_index + 1
                inner = _structured_page_html(
                    spread=spread, page_side=page_side, spec=spec,
                    template_geom=template_geom, trim=trim,
                    page_number=page_number, art=art,
                    book_title=compiled["title"],
                )
                sheet(
                    inner,
                    f"{classes_base} {page_side} structured-sheet layout-{spread.get('layout')}",
                    spread_attrs + f' data-side="{page_side}" data-layout="{_esc(spread.get("layout"))}"',
                )
        else:
            art_page = spec.get("art_page", "left")
            for page_side in ("left", "right"):
                if page_side == art_page:
                    inner = _single_page_art_html(art, spec, trim, page_side)
                else:
                    if wordless and template_id == "novel":
                        inner = '<div class="face-paper plate-verso"><div class="plate-ornament" aria-hidden="true"></div></div>'
                    else:
                        inner = '<div class="face-paper"></div>'
                        mode_spec = spec
                        spot_cfg = mode_spec.get("text_page_spot")
                        skip_spot = isinstance(spot_cfg, dict) and spread["index"] in (spot_cfg.get("skip_spreads") or [])
                        if art is not None and spot_cfg is not None and not skip_spot:
                            positions = ["22% 32%", "78% 38%", "48% 22%", "34% 64%"]
                            pos = positions[(spread["index"] + (0 if page_side == "left" else 2)) % len(positions)]
                            inner += (f'<div class="text-page-spot side-{page_side}" aria-hidden="true" '
                                      f'style="background-image:url(\'{_esc(art["path"])}\');background-position:{pos};"></div>')
                        if not wordless and spread["zone_side"] == page_side:
                            ink_class = "ink-light" if spread["contrast"] and spread["contrast"]["ink"] == "light" else "ink-dark"
                            container = "wash" if (spread["contrast"] and spread["contrast"].get("needs_wash")) else ""
                            zone_style = _zone_css(spread["zone_local"], trim)
                            inner += f'<div class="zone {ink_class} {container}" style="{zone_style}"><div class="text-block">{_esc(spread["copy"])}</div></div>'
                sheet(inner, f"{classes_base} {page_side}", spread_attrs + f' data-side="{page_side}"')

    # Back matter: source-supplied notes, references, glossary and reading
    # group material. No internal provenance pages are printed in the book.
    back = compiled["back_matter"]
    back_count = compiled["back_matter_pages"]
    back_items = [item for item in back if isinstance(item, dict) and item.get("title")] if isinstance(back, list) else []
    back_used = 0
    while back_used < back_count:
        last_art = compiled["spreads"][-1].get("art_reference")
        if template_geom.get("closing_spot") and back_used == back_count - 1 and back_count > 1 and isinstance(last_art, dict):
            sheet(f'<div class="closing-page"><img class="exit-spot" src="{_esc(last_art["path"])}" alt="{_esc(last_art["alt"])}" /></div>', "back-matter", ' data-page-kind="closing-page"')
        else:
            item = back_items[back_used] if back_used < len(back_items) else None
            if isinstance(item, dict) and item.get("title"):
                text = str(item.get("text", ""))
                paragraphs = "".join(f'<p>{_esc(part.strip())}</p>' for part in text.split("\n") if part.strip())
                sheet(f'<div class="matter-page"><h2>{_esc(item["title"])}</h2>{paragraphs}</div>', "back-matter", ' data-page-kind="back-matter"')
            else:
                sheet(f'<div class="matter-page"><h2>About this book</h2><p>{_esc(compiled["reader_promise"])}</p></div>', "back-matter", ' data-page-kind="back-matter"')
        back_used += 1

    plan_json = json.dumps({k: v for k, v in compiled.items() if k != "spreads"} | {
        "spread_types": [{"id": s["spread_id"], "page_type": s["page_type"], "zone": s["zone"], "contrast": s["contrast"]} for s in compiled["spreads"]]
    }, ensure_ascii=False).replace("</", "<\\/")
    safe_theme = re.sub(r"[^a-z0-9-]", "", theme.lower())
    body_classes = f"template-{template_id}" + (f" theme-{safe_theme}" if safe_theme else "")
    document = (
        f'<!doctype html><html lang="{_esc(compiled["language"])}"><head><meta charset="utf-8">'
        f'<meta name="viewport" content="width=device-width,initial-scale=1"><title>{_esc(compiled["title"])}</title>'
        f'<meta name="book-template-id" content="{_esc(template_id)}">'
        f'<style>{css}</style></head><body class="{_esc(body_classes)}">{"".join(sheets)}'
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
