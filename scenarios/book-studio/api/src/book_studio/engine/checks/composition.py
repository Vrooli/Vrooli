"""Automatic book-composition checks from the book-interiors critic data.

The detectors read vector geometry (text and image boxes), raster ink, and the
resolved page plan. Every rule threshold comes from ``rules.json`` and every
applicable book type comes from ``packages/book-interiors``. A check without
its calibration pair is not enabled.
"""
from __future__ import annotations

import json
from pathlib import Path
import re
import subprocess
import tempfile
import xml.etree.ElementTree as ET

from PIL import Image, ImageFilter
from pypdf import PdfReader

from . import rule
from .image_bounds import inspect_pdf_images


def _pdf_pages(path: Path) -> list[dict]:
    reader = PdfReader(str(path), strict=True)
    pages = []
    for number, page in enumerate(reader.pages, 1):
        box = tuple(float(value) for value in page.mediabox)
        pages.append({"page": number, "box": box, "width": box[2] - box[0], "height": box[3] - box[1]})
    return pages


def _text_boxes(path: Path, page_sizes: dict[int, tuple[float, float]] | None = None) -> list[dict]:
    """Return pdftohtml text boxes converted to the PDF's own top-left points."""
    xml = subprocess.run(
        ["pdftohtml", "-i", "-xml", "-stdout", str(path)],
        check=True, capture_output=True, text=True,
    ).stdout
    root = ET.fromstring(xml)
    if page_sizes is None:
        reader = PdfReader(str(path))
        page_sizes = {index: (float(page.mediabox.width), float(page.mediabox.height))
                      for index, page in enumerate(reader.pages, 1)}
    colors_by_page: dict[int, list[dict]] = {}
    global_fonts: dict[str, dict] = {}
    for font in root.findall(".//fontspec"):
        colors = font.attrib.get("color", "#000000").lstrip("#")
        if len(colors) == 3:
            colors = "".join(ch * 2 for ch in colors)
        global_fonts[font.attrib["id"]] = {
            "size": float(font.attrib.get("size", 0)),
            "family": font.attrib.get("family", ""),
            "rgb": tuple(int(colors[i:i + 2], 16) for i in (0, 2, 4)),
        }
    for page in root.findall("page"):
        number = int(page.attrib["number"])
        colors_by_page.setdefault(number, [])
        page_fonts = dict(global_fonts)
        for font in page.findall("fontspec"):
            colors = font.attrib.get("color", "#000000").lstrip("#")
            if len(colors) == 3:
                colors = "".join(ch * 2 for ch in colors)
            page_fonts[font.attrib["id"]] = {
                "size": float(font.attrib.get("size", 0)),
                "family": font.attrib.get("family", ""),
                "rgb": tuple(int(colors[i:i + 2], 16) for i in (0, 2, 4)),
            }
        xml_w = float(page.attrib.get("width", 0) or 0)
        xml_h = float(page.attrib.get("height", 0) or 0)
        pdf_w, pdf_h = page_sizes.get(number, (xml_w or 612.0, xml_h or 612.0))
        sx = (pdf_w / xml_w) if xml_w else 1.0
        sy = (pdf_h / xml_h) if xml_h else 1.0
        for text in page.findall("text"):
            font = page_fonts.get(text.attrib.get("font", ""), {"size": 0, "family": "", "rgb": (0, 0, 0)})
            left = float(text.attrib["left"]) * sx
            top = float(text.attrib["top"]) * sy
            width = float(text.attrib["width"]) * sx
            height = float(text.attrib["height"]) * sy
            colors_by_page[number].append({
                "page": number,
                "x0": left,
                "y0": top,
                "x1": left + width,
                "y1": top + height,
                "text": "".join(text.itertext()).strip(),
                "size": font["size"] * sy,
                "rgb": font["rgb"],
            })
    return [row for rows in colors_by_page.values() for row in rows]


def _line_boxes(path: Path) -> list[dict]:
    xml = subprocess.run(
        ["pdftotext", "-bbox-layout", "-enc", "UTF-8", str(path), "-"],
        check=True, capture_output=True, text=True,
    ).stdout
    root = ET.fromstring(xml)
    lines = []
    for number, page in enumerate(root.findall(".//{*}page"), 1):
        for line in page.findall(".//{*}line"):
            words = ["".join(word.itertext()) for word in line.findall(".//{*}word")]
            if not words:
                continue
            lines.append({
                "page": number,
                "x0": float(line.attrib["xMin"]),
                "y0": float(line.attrib["yMin"]),
                "x1": float(line.attrib["xMax"]),
                "y1": float(line.attrib["yMax"]),
                "text": " ".join(words),
            })
    return lines


def _image_boxes(path: Path) -> list[dict]:
    result = inspect_pdf_images(path, fail_on_bounds=False)
    rows = []
    for placement in result["placements"]:
        page_box = placement["page_box_pt"]
        x0, y0, x1, y1 = placement["bbox_pt"]
        # image_bounds uses PDF coordinates (bottom-left); checks use top-left.
        rows.append({
            "page": placement["page"],
            "x0": x0,
            "y0": page_box[3] - y1,
            "x1": x1,
            "y1": page_box[3] - y0,
            "pixel_size": placement["pixel_size"],
            "effective_dpi": placement["effective_dpi"],
        })
    return rows


def _clipped_area(box: dict, page: dict) -> float:
    x0 = max(box["x0"], 0.0)
    y0 = max(box["y0"], 0.0)
    x1 = min(box["x1"], page["width"])
    y1 = min(box["y1"], page["height"])
    return max(0.0, x1 - x0) * max(0.0, y1 - y0)


def _spread_pairs(page_count: int) -> list[tuple[int, int]]:
    return [(1 + 2 * i, 2 + 2 * i) for i in range(page_count // 2)]


def _raster_pages(path: Path, pages: list[int], dpi: int) -> dict[int, Image.Image]:
    images = {}
    with tempfile.TemporaryDirectory(prefix="book-composition-raster-") as scratch:
        for page in pages:
            prefix = Path(scratch) / f"p{page}"
            subprocess.run(
                ["pdftoppm", "-png", "-r", str(dpi), "-f", str(page), "-l", str(page), str(path), str(prefix)],
                check=True, capture_output=True, text=True,
            )
            outputs = sorted(Path(scratch).glob(f"p{page}-*.png"))
            if not outputs:
                raise ValueError(f"composition raster did not render page {page}")
            with Image.open(outputs[0]) as image:
                images[page] = image.convert("RGB").copy()
    return images


def _non_white_share(image: Image.Image, threshold: int = 246) -> float:
    small = image.copy()
    small.thumbnail((240, 240), Image.Resampling.BILINEAR)
    pixels = list(small.getdata())
    if not pixels:
        return 0.0
    ink = sum(1 for rgb in pixels if min(rgb) < threshold)
    return ink / len(pixels)


def _is_centered(box: dict, page: dict, tolerance_fraction: float) -> bool:
    centre = (box["x0"] + box["x1"]) / 2
    return abs(centre - page["width"] / 2) <= page["width"] * tolerance_fraction



def _applies(check_id: str, template_id: str | None) -> bool:
    if not template_id:
        return True
    applies = rule(check_id).get("applies")
    return not isinstance(applies, list) or template_id in applies

def inspect_composition_pdf(path: Path, *, template_id: str | None = None) -> dict:
    """Run the automatic composition checks on a paged interior PDF."""
    path = Path(path)
    pages = _pdf_pages(path)
    page_by_number = {page["page"]: page for page in pages}
    images = _image_boxes(path)
    lines = _line_boxes(path)
    text_boxes = _text_boxes(path, {page["page"]: (page["width"], page["height"]) for page in pages})
    images_by_page: dict[int, list[dict]] = {}
    for image in images:
        images_by_page.setdefault(image["page"], []).append(image)
    lines_by_page: dict[int, list[dict]] = {}
    for line in lines:
        lines_by_page.setdefault(line["page"], []).append(line)

    # Page count signature rule.
    page_rule = rule("composition.page_count_multiple")
    multiple = page_rule["thresholds"]["multiple"]
    page_count_valid = len(pages) % multiple == 0
    page_count_applicable = _applies("composition.page_count_multiple", template_id)
    small_picture_applicable = _applies("composition.small_picture_text_band", template_id)
    art_share_applicable = _applies("composition.art_share_spread_floor", template_id)
    footprint_applicable = _applies("composition.footprint_repeat", template_id)
    contrast_applicable = _applies("composition.text_contrast_on_art", template_id)
    child_text_applicable = _applies("composition.child_text_integration", template_id)

    # Small picture with a text band underneath.
    band_rule = rule("composition.small_picture_text_band")
    band_limits = band_rule["thresholds"]
    weak_pages = []
    for number, page in (page_by_number.items() if small_picture_applicable else []):
        page_images = images_by_page.get(number, [])
        page_lines = lines_by_page.get(number, [])
        if not page_images or not page_lines:
            continue
        main = max(page_images, key=lambda box: _clipped_area(box, page))
        image_height = (min(main["y1"], page["height"]) - max(main["y0"], 0.0)) / page["height"]
        if image_height >= band_limits["max_image_height_fraction"]:
            continue
        image_bottom = min(main["y1"], page["height"])
        for line in page_lines:
            if line["y0"] >= image_bottom - 2 and _is_centered(line, page, band_limits["center_tolerance_fraction"]):
                weak_pages.append({"page": number, "image_height_fraction": round(image_height, 3), "text": line["text"][:80]})
                break

    # Art share per spread from clipped image geometry and raster ink.
    art_rule = rule("composition.art_share_spread_floor")
    min_art = art_rule["thresholds"]["minimum_spread_art_fraction"]
    spreads = []
    raster_pages = {}
    if art_share_applicable:
        raster_pages = _raster_pages(path, list(range(1, len(pages) + 1)), 36)
        for left_no, right_no in _spread_pairs(len(pages)):
            pair_area = sum(page_by_number[p]["width"] * page_by_number[p]["height"] for p in (left_no, right_no) if p in page_by_number)
            if pair_area <= 0:
                continue
            union_area = 0.0
            for number in (left_no, right_no):
                page = page_by_number[number]
                boxes = images_by_page.get(number, [])
                if boxes:
                    x0 = min(max(box["x0"], 0.0) for box in boxes)
                    y0 = min(max(box["y0"], 0.0) for box in boxes)
                    x1 = max(min(box["x1"], page["width"]) for box in boxes)
                    y1 = max(min(box["y1"], page["height"]) for box in boxes)
                    union_area += max(0.0, x1 - x0) * max(0.0, y1 - y0)
            ink = sum(_non_white_share(raster_pages[p]) for p in (left_no, right_no)) / 2
            spreads.append({
                "left_page": left_no,
                "right_page": right_no,
                "image_area_fraction": round(union_area / pair_area, 4),
                "raster_ink_fraction": round(ink, 4),
            })
    story_spreads = [spread for spread in spreads if spread["image_area_fraction"] > 0.01]
    art_floor_failures = [spread for spread in story_spreads if spread["image_area_fraction"] + 1e-6 < min_art]

    # Footprint repeat: quantize the main image footprint per spread.
    footprint_rule = rule("composition.footprint_repeat")
    quantize = footprint_rule["thresholds"]["quantize_fraction"]
    max_repeat = footprint_rule["thresholds"]["max_consecutive_identical"]
    footprints = []
    for left_no, right_no in (_spread_pairs(len(pages)) if footprint_applicable else []):
        boxes = []
        for number in (left_no, right_no):
            page = page_by_number[number]
            for box in images_by_page.get(number, []):
                clipped = {
                    "x": (max(box["x0"], 0.0) + (page["width"] if number == right_no else 0)) / (page["width"] * 2),
                    "y": max(box["y0"], 0.0) / page["height"],
                    "w": (min(box["x1"], page["width"]) - max(box["x0"], 0.0)) / (page["width"] * 2),
                    "h": (min(box["y1"], page["height"]) - max(box["y0"], 0.0)) / page["height"],
                }
                boxes.append(clipped)
        if not boxes:
            footprints.append(None)
            continue
        x0 = min(box["x"] for box in boxes)
        y0 = min(box["y"] for box in boxes)
        x1 = max(box["x"] + box["w"] for box in boxes)
        y1 = max(box["y"] + box["h"] for box in boxes)
        footprint = tuple(round(value / quantize) for value in (x0, y0, x1, y1))
        footprints.append({"pages": [left_no, right_no], "footprint": footprint})
    repeat_failures = []
    run: list[dict] = []
    previous = None
    for item in footprints:
        if item is None:
            run = []
            previous = None
            continue
        if previous is not None and item["footprint"] == previous:
            run.append(item)
            if len(run) > max_repeat:
                repeat_failures.append(item)
        else:
            run = [item]
            previous = item["footprint"]
    repeat_failures = [item for item in repeat_failures if item not in repeat_failures[:0]] if False else repeat_failures

    # Text contrast on art: sample rendered raster pixels behind colored text
    # boxes that overlap an image, masking pixels within the text ink cluster.
    contrast_rule = rule("composition.text_contrast_on_art")
    limits = contrast_rule["thresholds"]
    contrast_failures = []
    sampled_pages = sorted({row["page"] for row in text_boxes if images_by_page.get(row["page"])}) if contrast_applicable else []
    hi_raster = _raster_pages(path, sampled_pages, int(limits["raster_dpi"])) if sampled_pages else {}
    for row in (text_boxes if contrast_applicable else []):
        page = page_by_number.get(row["page"])
        if page is None or row["page"] not in hi_raster:
            continue
        page_images = images_by_page.get(row["page"], [])
        overlaps = any(
            not (row["x1"] <= image["x0"] or row["x0"] >= image["x1"] or row["y1"] <= image["y0"] or row["y0"] >= image["y1"])
            for image in page_images
        )
        if not overlaps or not row["text"]:
            continue
        # Sample the unfiltered raster: a median filter big enough to hide the
        # glyphs also leaves a mid-tone ghost of large display type (34pt+
        # early-reader/board text), which looked like dark art under the text.
        image = hi_raster[row["page"]]
        scale_x = image.width / page["width"]
        scale_y = image.height / page["height"]
        # Include a few background pixels beyond the tight glyph box, then mask
        # the text ink AND a small anti-aliasing halo. Large display/early-reader
        # type otherwise leaves mid-tone edge pixels that look like dark art
        # behind the text and cause false contrast failures.
        pad = 3
        left = max(0, int(row["x0"] * scale_x) - pad)
        top = max(0, int(row["y0"] * scale_y) - pad)
        right = min(image.width, max(left + 1, int(row["x1"] * scale_x) + pad))
        bottom = min(image.height, max(top + 1, int(row["y1"] * scale_y) + pad))
        ink = tuple(row["rgb"])
        radius = limits["mask_radius"]
        crop = image.crop((left, top, right, bottom))
        ink_mask = Image.new("L", crop.size, 0)
        ink_pixels = crop.load()
        mask_pixels = ink_mask.load()
        for y in range(crop.height):
            for x in range(crop.width):
                pixel = ink_pixels[x, y]
                if sum(abs(pixel[i] - ink[i]) for i in range(3)) <= radius * 2:
                    mask_pixels[x, y] = 255
        # Dilate the ink mask by a few pixels at 72 dpi to absorb glyph
        # anti-aliasing without hiding the actual background.
        ink_mask = ink_mask.filter(ImageFilter.MaxFilter(9))
        mask_pixels = ink_mask.load()
        worst = 21.0
        samples = 0
        for y in range(crop.height):
            for x in range(crop.width):
                if mask_pixels[x, y]:
                    continue
                pixel = ink_pixels[x, y]
                ratio = _contrast_ratio(ink, pixel)
                if ratio < worst:
                    worst = ratio
                samples += 1
        if samples and worst + 1e-6 < limits["minimum_worst_contrast"]:
            contrast_failures.append({
                "page": row["page"], "text": row["text"][:60],
                "ink_rgb": list(ink), "worst_contrast": round(worst, 2),
            })
    # Children's picture and board books: story text must be large and sit on a
    # designed surface, not on a blank white page with small black type.
    child_rule = rule("composition.child_text_integration")
    child_limits = child_rule["thresholds"]
    child_failures = []
    if child_text_applicable:
        if not raster_pages:
            raster_pages = _raster_pages(path, list(range(1, len(pages) + 1)), 36)
        try:
            geometry_doc = json.loads((Path(__file__).resolve().parent.parent / "layout" / "book_type_pages.json").read_text(encoding="utf-8"))
            template_geom = (geometry_doc.get("templates") or {}).get(template_id) or {}
        except (OSError, json.JSONDecodeError):
            template_geom = {}
        front_count = int(template_geom.get("front_matter_pages", 0) or 0)
        back_count = int(template_geom.get("back_matter_pages", 0) or 0)
        story_start = front_count + 1
        story_end = len(pages) - back_count
        for number in range(story_start, story_end + 1):
            page_rows = [row for row in text_boxes if row["page"] == number and row["text"].strip()]
            if not page_rows:
                continue
            white_share = 1.0 - _non_white_share(raster_pages[number])
            min_size = min(row["size"] for row in page_rows)
            if white_share > 1.0 - float(child_limits["minimum_non_white_fraction"]):
                child_failures.append({
                    "page": number, "reason": "plain_white_text_page",
                    "non_white_fraction": round(1.0 - white_share, 3),
                    "text": page_rows[0]["text"][:60],
                })
            if min_size + 1e-6 < float(child_limits["minimum_type_pt"]):
                child_failures.append({
                    "page": number, "reason": "type_too_small",
                    "minimum_type_pt": round(min_size, 2),
                    "text": page_rows[0]["text"][:60],
                })
    return {
        "template_id": template_id,
        "pages": len(pages),
        "page_count_multiple": {"value": len(pages), "multiple": multiple, "passed": page_count_valid if page_count_applicable else True, "applicable": page_count_applicable},
        "small_picture_text_band": {
            "passed": (len(weak_pages) <= band_limits["max_failing_pages"]) if small_picture_applicable else True,
            "applicable": small_picture_applicable,
            "failing_pages": weak_pages,
            "threshold": band_limits,
        },
        "art_share_spread_floor": {
            "passed": (not art_floor_failures and bool(story_spreads)) if art_share_applicable else True,
            "applicable": art_share_applicable,
            "spreads": spreads,
            "story_spread_count": len(story_spreads),
            "failures": art_floor_failures,
            "threshold": min_art,
        },
        "footprint_repeat": {
            "passed": (not repeat_failures) if footprint_applicable else True,
            "applicable": footprint_applicable,
            "failures": repeat_failures,
            "threshold": footprint_rule["thresholds"],
        },
        "text_contrast_on_art": {
            "passed": (not contrast_failures) if contrast_applicable else True,
            "applicable": contrast_applicable,
            "failures": contrast_failures,
            "threshold": limits,
        },
        "child_text_integration": {
            "passed": (not child_failures) if child_text_applicable else True,
            "applicable": child_text_applicable,
            "failures": child_failures,
            "threshold": child_limits,
        },
    }


def _contrast_ratio(a: tuple[int, int, int], b: tuple[int, int, int]) -> float:
    def luminance(rgb: tuple[int, int, int]) -> float:
        values = []
        for channel in rgb:
            c = channel / 255.0
            values.append(c / 12.92 if c <= 0.03928 else ((c + 0.055) / 1.055) ** 2.4)
        return 0.2126 * values[0] + 0.7152 * values[1] + 0.0722 * values[2]
    la, lb = luminance(a), luminance(b)
    return (max(la, lb) + 0.05) / (min(la, lb) + 0.05)


def inspect_zone_plan(compiled: dict) -> dict:
    """Check the resolved page plan: page types, zones and worst-pixel contrast."""
    zone_rule = rule("composition.zone_plan")
    template_id = compiled.get("template_id")
    if template_id and isinstance(zone_rule.get("applies"), list) and template_id not in zone_rule["applies"]:
        return {"passed": True, "applicable": False, "failures": [],
                "distinct_page_types": sorted({s.get("page_type") for s in compiled.get("spreads", []) if s.get("page_type")}),
                "wordless_spreads": sum(1 for s in compiled.get("spreads", []) if s.get("wordless")),
                "contrast": [], "threshold": zone_rule["thresholds"]}
    limits = zone_rule["thresholds"]
    spreads = compiled.get("spreads", [])
    failures = []
    contrast_rows = []
    page_types = set()
    wordless = 0
    for spread in spreads:
        page_types.add(spread.get("page_type"))
        if spread.get("wordless"):
            wordless += 1
        if spread.get("contrast"):
            ratio = float(spread["contrast"].get("worst_contrast", 0))
            contrast_rows.append({"spread": spread.get("spread_id"), "ratio": ratio})
            if ratio + 1e-6 < limits["minimum_worst_contrast"]:
                failures.append({"spread": spread.get("spread_id"), "reason": "worst_contrast", "ratio": ratio})
        if not spread.get("wordless") and not spread.get("structured") and not spread.get("zone"):
            failures.append({"spread": spread.get("spread_id"), "reason": "missing_zone"})
    if len(page_types) < limits["minimum_distinct_page_types"]:
        failures.append({"reason": "page_type_variety", "distinct": len(page_types)})
    if wordless < limits.get("min_wordless_spreads", 0):
        failures.append({"reason": "wordless_spread", "wordless": wordless})
    return {
        "passed": not failures,
        "failures": failures,
        "distinct_page_types": sorted(page_types),
        "wordless_spreads": wordless,
        "contrast": contrast_rows,
        "threshold": limits,
    }


def check_by_id(check_id: str, *, pdf: Path | None = None, compiled: dict | None = None, template_id: str | None = None) -> dict:
    """Dispatch one registered composition check by id."""
    rule(check_id)
    if check_id == "composition.zone_plan":
        if compiled is None:
            raise ValueError("composition.zone_plan requires a compiled page plan")
        return inspect_zone_plan(compiled)
    if pdf is None:
        raise ValueError(f"{check_id} requires a PDF")
    result = inspect_composition_pdf(pdf, template_id=template_id)
    mapping = {
        "composition.page_count_multiple": result["page_count_multiple"],
        "composition.small_picture_text_band": result["small_picture_text_band"],
        "composition.art_share_spread_floor": result["art_share_spread_floor"],
        "composition.footprint_repeat": result["footprint_repeat"],
        "composition.text_contrast_on_art": result["text_contrast_on_art"],
        "composition.child_text_integration": result["child_text_integration"],
    }
    return mapping[check_id]
