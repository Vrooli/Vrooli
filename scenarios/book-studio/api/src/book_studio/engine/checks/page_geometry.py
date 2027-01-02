"""Fail-closed page geometry postconditions backed by printer profile data."""
from __future__ import annotations

import json
import math
import subprocess
import xml.etree.ElementTree as ET
from pathlib import Path
from typing import Iterable

from pypdf import PdfReader

from .image_bounds import inspect_pdf_images
from . import RULES_PATH


def _platforms() -> dict[str, dict]:
    path = RULES_PATH.parents[1] / "data" / "platforms.json"
    return {row["id"]: row for row in json.loads(path.read_text(encoding="utf-8"))["platforms"]}


def _box(box: Iterable[float]) -> tuple[float, float, float, float]:
    result = tuple(float(value) for value in box)
    if len(result) != 4 or not all(math.isfinite(value) for value in result):
        raise ValueError("page geometry boxes must contain four finite coordinates")
    if result[2] <= result[0] or result[3] <= result[1]:
        raise ValueError(f"invalid page geometry box: {result}")
    return result


def _intersects(a: tuple[float, ...], b: tuple[float, ...]) -> bool:
    return min(a[2], b[2]) > max(a[0], b[0]) and min(a[3], b[3]) > max(a[1], b[1])


def validate_page_geometry(pages: list[dict], *, profile_id: str, page_count: int,
                           expected_boxes: list[dict], has_bleed: bool = False) -> dict:
    """Validate extracted page boxes against the output contract.

    Each page carries `text_boxes` and `raster_boxes` in PDF points. Box keys are
    x0,y0,x1,y1 tuples. `expected_boxes` carries media, crop, trim and bleed
    boxes per page, making the renderer's page plan an explicit postcondition.
    """
    platforms = _platforms()
    if profile_id not in platforms:
        raise ValueError(f"unknown print platform profile: {profile_id}")
    profile = platforms[profile_id]
    if len(pages) != page_count or len(expected_boxes) != page_count:
        raise ValueError(f"page count differs from spec: expected {page_count}, got {len(pages)}")
    band = next((row for row in profile["margin_bands_by_page_count"]
                 if row["from"] <= page_count <= row["through"]), None)
    if band is None:
        raise ValueError(f"platform {profile_id} has no margin band for {page_count} pages")
    inside = float(band["inside_gutter_in"]) * 72
    outside_key = "outside_with_bleed_in" if has_bleed else "outside_no_bleed_in"
    outside = float(band[outside_key]) * 72
    text_count = raster_count = 0
    for index, (page, expected) in enumerate(zip(pages, expected_boxes), 1):
        actual_boxes = {key: _box(page[key]) for key in ("media", "crop", "trim", "bleed")}
        expected_boxes_on_page = {key: _box(expected[key]) for key in actual_boxes}
        for key in actual_boxes:
            if actual_boxes[key] != expected_boxes_on_page[key]:
                raise ValueError(f"page {index} {key} box differs from spec: {actual_boxes[key]} != {expected_boxes_on_page[key]}")
        trim = actual_boxes["trim"]
        # Odd pages are rectos (gutter on the left); even pages are versos.
        safe_left = trim[0] + outside
        safe_right = trim[2] - outside
        safe_bottom, safe_top = trim[1] + outside, trim[3] - outside
        text = [_box(box) for box in page.get("text_boxes", [])]
        text_count += len(text)
        for box in text:
            if box[0] < safe_left or box[2] > safe_right or box[1] < safe_bottom or box[3] > safe_top:
                raise ValueError(f"page {index} text box escapes profile safe box: {box}")
        ordered = sorted(text, key=lambda box: (box[1], box[0]))
        active = []
        for box in ordered:
            active = [other for other in active if other[3] > box[1]]
            if any(_intersects(other, box) for other in active):
                raise ValueError(f"page {index} text boxes intersect: {box}")
            active.append(box)
        # Gutter exclusion is independently stated, so a future safe-box change
        # cannot silently make the binding edge writable.
        gutter_edge = trim[0] + inside if index % 2 else trim[2] - inside
        for box in text:
            if (index % 2 and box[0] < gutter_edge) or (not index % 2 and box[2] > gutter_edge):
                raise ValueError(f"page {index} text enters gutter exclusion: {box}")
        bleed_box = actual_boxes["bleed"]
        for box in (_box(item) for item in page.get("raster_boxes", [])):
            raster_count += 1
            if box[0] < bleed_box[0] or box[1] < bleed_box[1] or box[2] > bleed_box[2] or box[3] > bleed_box[3]:
                raise ValueError(f"page {index} raster escapes BleedBox: {box}")
    return {"pages_checked": page_count, "text_boxes_checked": text_count,
            "raster_boxes_checked": raster_count, "profile": profile_id,
            "margin_band": {"inside_gutter_in": band["inside_gutter_in"], outside_key: band[outside_key]}}


def inspect_pdf_page_geometry(path: Path, *, profile_id: str, page_count: int,
                              expected_boxes: list[dict], has_bleed: bool = False) -> dict:
    """Extract PDF page/text/raster geometry and enforce the profile contract."""
    reader = PdfReader(str(path), strict=True)
    xml = ET.fromstring(subprocess.check_output(["pdftotext", "-bbox-layout", "-enc", "UTF-8", str(path), "-"]))
    xml_pages = [node for node in xml.iter() if node.tag.endswith("page")]
    if len(reader.pages) != page_count or len(xml_pages) != page_count:
        raise ValueError(f"PDF page count differs from spec: expected {page_count}, got {len(reader.pages)}")
    images = inspect_pdf_images(path)
    image_by_page: dict[int, list[list[float]]] = {}
    for placement in images["placements"]:
        image_by_page.setdefault(placement["page"], []).append(placement["bbox_pt"])
    pages = []
    for number, (pdf_page, text_page) in enumerate(zip(reader.pages, xml_pages), 1):
        def page_box(name: str) -> list[float]:
            value = pdf_page.get(name) or pdf_page.mediabox
            return [float(coordinate) for coordinate in value]
        text_boxes = []
        for word in (node for node in text_page.iter() if node.tag.endswith("word") and "xMin" in node.attrib):
            x0, y_top, x1, y_bottom = (float(word.attrib[key]) for key in ("xMin", "yMin", "xMax", "yMax"))
            page_height = float(pdf_page.mediabox.height)
            text_boxes.append([x0, page_height - y_bottom, x1, page_height - y_top])
        pages.append({"media": page_box("/MediaBox"), "crop": page_box("/CropBox"),
                      "trim": page_box("/TrimBox"), "bleed": page_box("/BleedBox"),
                      "text_boxes": text_boxes, "raster_boxes": image_by_page.get(number, [])})
    receipt = validate_page_geometry(pages, profile_id=profile_id, page_count=page_count,
                                     expected_boxes=expected_boxes, has_bleed=has_bleed)
    receipt["raster_parser"] = images["parser"]
    receipt["text_parser"] = "pdftotext -bbox-layout"
    return receipt
