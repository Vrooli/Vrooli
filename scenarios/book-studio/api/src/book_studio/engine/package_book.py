#!/usr/bin/env python3
"""Build an immutable, hash-manifested private book package."""
from __future__ import annotations

import argparse
import hashlib
from html.parser import HTMLParser
import json
import math
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
from project_defaults import project_author
import tempfile
import time
import xml.etree.ElementTree as ET
from zipfile import ZIP_DEFLATED, ZIP_STORED, ZipFile, ZipInfo
from PIL import Image, ImageDraw
from pypdf import PdfReader, PdfWriter
from checks import rule
from checks.fonts import inspect_pdf_fonts
from checks.image_bounds import inspect_pdf_images
from checks.page_geometry import inspect_pdf_page_geometry

# This entrypoint must not mutate its source tree with bytecode before admission.
sys.dont_write_bytecode = True

from build_interior import DESIGN_FONTS, ROOT, build, format_trim, image_ink_coverage, layout_file, resolve_type_preset, validate, validate_customization, validate_trim_override
from platforms import resolve_format_trim
from layout import LOOKS_PATH, resolve_layout_request
from book_disk_admission import AdmissionError, BOOK_OUTPUT_PEAK_BYTES, BOOK_PLANNING_CEILING_BYTES, CliDiskAdmission, DiskPath, book_write_paths, completion_result, prepare_completion_receipt


def digest(path: Path) -> str:
    return hashlib.sha256(path.read_bytes()).hexdigest()


def chapter_folios(pdf: Path, chapter_count: int) -> tuple[int, dict[str, int]]:
    reader = PdfReader(pdf)
    destinations = reader.named_destinations
    result = {}
    for i in range(1, chapter_count + 1):
        anchor = f"chapter-{i}"
        target = destinations.get(f"/{anchor}")
        page = reader.get_destination_page_number(target) if target is not None else -1
        if page < 0:
            raise ValueError(f"Print PDF lacks a destination for {anchor}")
        result[anchor] = page + 1
    return len(reader.pages), result


def pdf_contents_links(pdf: Path, first_chapter_page: int) -> list[tuple[str, str]]:
    xml = ET.fromstring(subprocess.check_output(["pdftohtml", "-i", "-xml", "-stdout", str(pdf)]))
    return [(link.attrib["href"], "".join(link.itertext()).strip())
            for page in xml.findall("page") if int(page.attrib["number"]) < first_chapter_page
            for link in page.findall("text/a")]


def print_locator_labels(pdf: Path, folios: dict[str, int]) -> dict[str, str]:
    # Existing indexed print styles can express that a chapter needs a range.
    # The prior printed numbers are hints only. Derive both ends from this render.
    links = pdf_contents_links(pdf, next(iter(folios.values())))
    range_targets = {href for href, label in links if re.fullmatch(r"[0-9]+[–-][0-9]+", label)}
    labels = {}
    chapters = list(folios.items())
    for i, (anchor, start) in enumerate(chapters):
        label = str(start)
        if f"{pdf.stem}.html#{start}" in range_targets:
            if i + 1 == len(chapters):
                raise ValueError(f"Cannot derive a print range without a following chapter: {anchor}")
            end = chapters[i + 1][1] - 1
            if end > start:
                label = f"{start}–{end}"
        labels[anchor] = label
    return labels


def print_locator_html(html: str, labels: dict[str, str]) -> str:
    rules = "\n".join(
        f'.contents a[href="#{anchor}"]::after {{ content: "{page}"; }}'
        for anchor, page in labels.items()
    )
    css = """
@page { @bottom-center { padding-bottom: 12pt; content: counter(page); font: 9pt var(--book-body-font); color: #333; } }
@media print {
  .contents ol { list-style: none; padding-left: 0; }
  .contents li a { display: block; }
  .contents li a::after { float: right; font-variant-numeric: tabular-nums; }
""" + rules + "\n}\n"
    return html.replace("</style>", "\n" + css + "</style>", 1)


def verify_print_locators(pdf: Path, baseline: tuple[int, dict[str, int]], labels: dict[str, str]) -> dict:
    count, folios = baseline
    thresholds = rule("print.locator_folios")["thresholds"]
    if chapter_folios(pdf, len(folios)) != baseline:
        raise ValueError("Adding print locators changed chapter pagination")
    actual = pdf_contents_links(pdf, next(iter(folios.values())))
    for anchor, page in folios.items():
        expected = (f"{pdf.stem}.html#{page}", labels[anchor])
        if actual.count(expected) != 1:
            raise ValueError(f"Print contents requires one linked locator for page {page}")
    bounds = ET.fromstring(subprocess.check_output(["pdftotext", "-bbox-layout", str(pdf), "-"]))
    clearance = []
    for number, page in enumerate(bounds.findall(".//{*}page"), 1):
        height = float(page.attrib["height"])
        folio_words = [word for word in page.findall(".//{*}word")
                  if word.text == str(number) and float(word.attrib["yMin"]) > height - thresholds["folio_search_bottom_region_pt"]]
        if len(folio_words) != 1 or height - float(folio_words[0].attrib["yMax"]) < thresholds["minimum_bottom_clearance_pt"]:
            raise ValueError(f"PDF page {number} lacks a folio with {thresholds['minimum_bottom_clearance_pt']} pt bottom clearance")
        clearance.append(height - float(folio_words[0].attrib["yMax"]))
    if len(clearance) != count:
        raise ValueError("PDF folio check did not cover every page")
    return {"chapters": folios, "labels": labels, "running_folios": count,
            "minimum_folio_bottom_clearance_pt": round(min(clearance), 3)}


def freeze_pdf_metadata(path: Path) -> dict:
    """Normalize volatile browser timestamps inside the canonical PDF export."""
    reader = PdfReader(str(path))
    writer = PdfWriter()
    writer.clone_document_from_reader(reader)
    # A fixed reproducible epoch prevents build wall-clock time from changing
    # otherwise identical exports. The manifest records this explicit policy.
    epoch = "D:20000101000000Z"
    writer.add_metadata({"/CreationDate": epoch, "/ModDate": epoch})
    temporary = path.with_name(path.name + ".metadata.tmp")
    with temporary.open("wb") as output:
        writer.write(output)
    temporary.replace(path)
    return {"policy": "fixed-reproducible-epoch", "timestamp": epoch, "library": "pypdf"}


def detect_blank_pages(path: Path) -> list[int]:
    """Return 1-based pages with neither extractable text nor raster images.

    These are strong accidental-blank candidates in this renderer: Chrome can
    leave a writing-line fragment from an overflowing semantic sheet as the
    only visible vector mark on a physical page.
    """
    reader = PdfReader(str(path))
    thresholds = rule("pdf.blank_pages")["thresholds"]
    candidates = []
    for page_no, page in enumerate(reader.pages, 1):
        if len((page.extract_text() or "").strip()) >= thresholds["minimum_extractable_text_characters"]:
            continue
        resources = page.get("/Resources") or {}
        xobjects = resources.get("/XObject") or {}
        has_raster_image = any(
            xobject.get_object().get("/Subtype") == "/Image"
            for xobject in xobjects.values()
        )
        if int(has_raster_image) < thresholds["minimum_raster_images"]:
            candidates.append(page_no)
    return candidates


def tool_version(command: list[str]) -> str:
    result = subprocess.run(command, check=True, capture_output=True, text=True)
    return (result.stdout or result.stderr).strip().splitlines()[0]


def inspect_pdf(path: Path, trim: dict, title: str, final_chapter: str, min_image_dpi: int | None = None, requested_font_families: list[str] | None = None, page_geometry_plan: dict | None = None) -> dict:
    if not page_geometry_plan:
        raise ValueError("book_print_layout_plan_missing: page geometry requires a resolved pagination plan")
    trim_thresholds = rule("pdf.trim_geometry")["thresholds"]
    text_thresholds = rule("pdf.text_geometry")["thresholds"]
    image_thresholds = rule("pdf.image_bounds")["thresholds"]
    info = subprocess.run(["pdfinfo", "-box", str(path)], check=True, capture_output=True, text=True).stdout
    page_match = re.search(r"^Pages:\s+(\d+)\s*$", info, re.MULTILINE)
    size_match = re.search(r"^Page size:\s+([0-9.]+) x ([0-9.]+) pts", info, re.MULTILINE)
    if not page_match or int(page_match.group(1)) < trim_thresholds["minimum_pages"] or not size_match:
        raise ValueError("PDF preflight could not read page count or page size")
    expected = (trim["width_in"] * 72, trim["height_in"] * 72)
    actual = (float(size_match.group(1)), float(size_match.group(2)))
    if any(not math.isclose(a, e, abs_tol=trim_thresholds["page_size_tolerance_pt"]) for a, e in zip(actual, expected)):
        raise ValueError(f"PDF page size {actual[0]:.2f} x {actual[1]:.2f}pt differs from trim {expected[0]:.2f} x {expected[1]:.2f}pt")
    extracted = subprocess.run(["pdftotext", "-layout", "-enc", "UTF-8", str(path), "-"], check=True, capture_output=True, text=True).stdout
    def normalized(text):
        return " ".join(text.casefold().split())

    page_text = [normalized(page) for page in extracted.split("\f")]
    has_title = any(normalized(title) in page for page in page_text)
    has_final_chapter = any(normalized(final_chapter) in page for page in page_text)
    content_thresholds = rule("pdf.text_content")["thresholds"]
    if (len(extracted.strip()) < content_thresholds["minimum_substantive_characters"]
            or int(has_title) < content_thresholds["required_title_matches"]
            or int(has_final_chapter) < content_thresholds["required_final_chapter_matches"]):
        raise ValueError("PDF text preflight did not find a substantive interior, its title and its final chapter")
    blank_page_candidates = detect_blank_pages(path)
    if blank_page_candidates:
        raise ValueError(f"PDF contains physical pages with no extractable text or raster image: {blank_page_candidates[:12]}")
    bbox = subprocess.run(["pdftotext", "-bbox-layout", "-enc", "UTF-8", str(path), "-"], check=True, capture_output=True, text=True).stdout
    root = ET.fromstring(bbox)
    checked_lines = 0
    line_overlaps = []
    out_of_bounds = []
    tolerance = text_thresholds["bounds_tolerance_pt"]
    pages_xml = [element for element in root.iter() if element.tag.endswith("page")]
    if len(pages_xml) != int(page_match.group(1)):
        raise ValueError(f"PDF bounding-box pass found {len(pages_xml)} pages; pdfinfo reports {page_match.group(1)}")
    for page_no, page in enumerate(pages_xml, 1):
        width = float(page.attrib["width"])
        height = float(page.attrib["height"])
        lines = []
        for line in (element for element in page.iter() if element.tag.endswith("line")):
            if not "xMin" in line.attrib:
                continue
            box = tuple(float(line.attrib[k]) for k in ("xMin", "yMin", "xMax", "yMax"))
            checked_lines += 1
            if box[0] < -tolerance or box[1] < -tolerance or box[2] > width + tolerance or box[3] > height + tolerance:
                out_of_bounds.append({"page": page_no, "box": box, "page_size": (width, height)})
            lines.append(box)
        # Text lines are ordered by vertical position; only compare lines whose
        # vertical intervals overlap, then require horizontal intersection too.
        lines.sort(key=lambda box: box[1])
        active = []
        for box in lines:
            active = [other for other in active if other[3] > box[1] + tolerance]
            for other in active:
                if min(other[2], box[2]) - max(other[0], box[0]) > tolerance:
                    line_overlaps.append({"page": page_no, "first": other, "second": box})
            active.append(box)
    if out_of_bounds:
        raise ValueError(f"PDF text extends beyond trim page bounds: {out_of_bounds[:3]}")
    if line_overlaps:
        raise ValueError(f"PDF has intersecting text line boxes: {line_overlaps[:3]}")
    if checked_lines < text_thresholds["minimum_checked_lines"]:
        raise ValueError("PDF bounding-box pass found no text lines to check")
    min_image_dpi = image_thresholds["minimum_image_dpi_default"] if min_image_dpi is None else min_image_dpi
    image_geometry = inspect_pdf_images(path)
    low_dpi = [image for image in image_geometry["placements"] if image["effective_dpi"] + 1e-6 < min_image_dpi]
    if low_dpi:
        raise ValueError(f"PDF raster images are below the {min_image_dpi} dpi gate: {low_dpi[:3]}")
    image_geometry["min_effective_dpi_gate"] = min_image_dpi
    font_receipt = inspect_pdf_fonts(path, requested_font_families) if requested_font_families is not None else None
    result = {"pages": int(page_match.group(1)), "page_size_points": {"width": actual[0], "height": actual[1]}, "text_characters": len(extracted), "blank_page_candidates": blank_page_candidates, "geometry": {"text_lines_checked": checked_lines, "out_of_bounds": 0, "intersecting_text_lines": 0, "method": "pdftotext -bbox-layout line boxes"}, "image_geometry": image_geometry}
    expected_page_boxes = page_geometry_plan["expected_page_boxes"]
    page_geometry = inspect_pdf_page_geometry(
        path,
        profile_id=page_geometry_plan["profile_id"],
        page_count=page_geometry_plan["page_count"],
        expected_boxes=expected_page_boxes,
        has_bleed=page_geometry_plan["has_bleed"],
    )
    page_geometry["pagination"] = page_geometry_plan["pagination"]
    page_geometry["bleed_mode"] = "bleed" if page_geometry_plan["has_bleed"] else "no-bleed"
    page_geometry["verified_page_boxes_pt"] = expected_page_boxes[0]
    result["page_geometry"] = page_geometry
    if font_receipt is not None:
        result["font_embedding"] = font_receipt
    return result


def page_geometry_plan(trim: dict, resolved_layout: dict | None, data: dict) -> dict:
    if not resolved_layout:
        raise ValueError("book_print_layout_plan_missing: page geometry requires a resolved pagination plan")
    profile_id = trim.get("profile_id")
    if not profile_id or resolved_layout.get("profile_id") != profile_id:
        raise ValueError("book_print_layout_plan_mismatch: profile differs from trim")
    page_count = resolved_layout.get("total_pages")
    if isinstance(page_count, bool) or not isinstance(page_count, int) or page_count < 1:
        raise ValueError("book_print_layout_plan_invalid: resolved page count is missing")
    width_pt, height_pt = trim["width_in"] * 72, trim["height_in"] * 72
    page_box = [0.0, 0.0, width_pt, height_pt]
    has_bleed = any(
        section.get("placement") == "bleed"
        for chapter in data.get("chapters", [])
        for section in chapter.get("sections", [])
    )
    return {
        "profile_id": profile_id,
        "page_count": page_count,
        "expected_page_boxes": [
            {key: list(page_box) for key in ("media", "crop", "trim", "bleed")}
            for _ in range(page_count)
        ],
        "has_bleed": has_bleed,
        "pagination": {
            "method": resolved_layout["method"],
            "profile_id": profile_id,
            "content_pages": resolved_layout["content_pages"],
            "total_pages": page_count,
            "safe_gutter_plan": {
                "profile_inside_margin_in": resolved_layout["profile_inside_margin_in"],
                "applied_inside_margin_in": resolved_layout["applied_inside_margin_in"],
                "outside_margin_in": trim["margin_in"],
            },
        },
    }


class CleanupUnverifiedError(RuntimeError):
    """Owned Chromium scratch could not be removed and verified."""


class XHTMLTreeParser(HTMLParser):
    """Convert the generated HTML preview to a well-formed EPUB XHTML tree."""
    XHTML = "http://www.w3.org/1999/xhtml"
    VOID = {"area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "param", "source", "track", "wbr"}

    def __init__(self):
        super().__init__(convert_charrefs=True)
        ET.register_namespace("", self.XHTML)
        self.root = ET.Element(f"{{{self.XHTML}}}html")
        self.stack = [self.root]
        self.tags = ["html"]

    def handle_starttag(self, tag, attrs):
        attributes = {key: value or "" for key, value in attrs if key}
        if tag == "html":
            self.root.attrib.update(attributes)
            return
        node = ET.SubElement(self.stack[-1], f"{{{self.XHTML}}}{tag}", attributes)
        if tag not in self.VOID:
            self.stack.append(node)
            self.tags.append(tag)

    def handle_startendtag(self, tag, attrs):
        ET.SubElement(self.stack[-1], f"{{{self.XHTML}}}{tag}", {k: (v or "") for k, v in attrs if k})

    def handle_endtag(self, tag):
        if tag in self.tags[1:]:
            index = len(self.tags) - 1 - self.tags[::-1].index(tag)
            del self.tags[index:]
            del self.stack[index:]

    def handle_data(self, data):
        parent = self.stack[-1]
        if len(parent):
            last = parent[-1]
            last.tail = (last.tail or "") + data
        else:
            parent.text = (parent.text or "") + data


def apply_epub_paragraphs(root: ET.Element, chapters: list[dict], form_anchors: dict[str, str]) -> None:
    """Apply digital copy and resolve links against this rendered book."""
    replacements = [
        (f"chapter-{chapter_number}/section-{section_number}", section["epub_text"])
        for chapter_number, chapter in enumerate(chapters, 1)
        for section_number, section in enumerate(chapter["sections"], 1)
        if "epub_text" in section
    ]
    if not replacements:
        return
    source_nodes = {node.get("data-source-id"): node for node in root.iter() if node.get("data-source-id")}
    ids = {node.get("id") for node in root.iter() if node.get("id")}
    namespace = XHTMLTreeParser.XHTML
    for source_id, parts in replacements:
        paragraph = source_nodes.get(source_id)
        if paragraph is None or paragraph.tag != f"{{{namespace}}}p":
            raise ValueError(f"EPUB paragraph is missing: {source_id}")
        paragraph.text = ""
        for child in list(paragraph):
            paragraph.remove(child)
        link = None
        for part in parts:
            target_id = part.get("target")
            if target_id is None:
                if link is None:
                    paragraph.text += part["text"]
                else:
                    link.tail = (link.tail or "") + part["text"]
                continue
            anchor = form_anchors.get(target_id)
            if anchor is None:
                target = source_nodes.get(target_id)
                if target is None or target_id.endswith("/record-1"):
                    raise ValueError(f"EPUB paragraph target is missing: {target_id}")
                anchor = target.get("id")
                if anchor is None:
                    anchor = f'source-{target_id.replace("/", "-")}'
                    if anchor in ids:
                        raise ValueError(f"EPUB paragraph target ID is already in use: {anchor}")
                    target.set("id", anchor)
                    ids.add(anchor)
            link = ET.SubElement(paragraph, f"{{{namespace}}}a", {"href": f"#{anchor}"})
            link.text = part["text"]


def make_epub(html_document: str, *, title: str, language: str, chapters: list[dict], identity: str, destination: Path, author: str | None = None, figure_assets: list[dict] | None = None, cover_asset: Path | None = None, cover_alt: str = "", cover_page_in_spine: bool = True, scalable_form_labels: bool = False, scalable_prompt_labels: bool = False) -> dict:
    """Write a deterministic EPUB 3 package from the same HTML used by preview/PDF."""
    if language.strip().casefold() == "english":
        language = "en"
    figure_assets = figure_assets or []
    def epub_asset_path(asset_path: str) -> str:
        rel = Path(asset_path).as_posix().lstrip("/")
        return rel.removeprefix("assets/")

    for asset in figure_assets:
        rel = Path(asset["path"]).as_posix()
        canonical = epub_asset_path(rel)
        html_document = html_document.replace(f'src="{rel}"', f'src="../assets/{canonical}"')
    if scalable_form_labels:
        fixed_label = ".record-field h3 { font: 10pt var(--book-body-font); margin-bottom: .02in; }"
        if html_document.count(fixed_label) != 1:
            raise ValueError("scalable EPUB export requires the shared record-field label rule")
        html_document = html_document.replace(fixed_label, fixed_label.replace("10pt", "1em"), 1)
    if scalable_prompt_labels:
        html_document = html_document.replace("</style>", ".prompt h3 { font-size: 1em; }\n</style>", 1)
    parser = XHTMLTreeParser()
    parser.feed(html_document)
    language_attributes = {"lang": language, "{http://www.w3.org/XML/1998/namespace}lang": language}
    parser.root.attrib.update(language_attributes)
    record_targets = {
        node.get("data-source-id"): node
        for node in parser.root.iter()
        if "record" in node.get("class", "").split()
    }
    ET.register_namespace("", XHTMLTreeParser.XHTML)
    ET.register_namespace("epub", "http://www.idpf.org/2007/ops")
    nav = ET.Element(f"{{{XHTMLTreeParser.XHTML}}}html", language_attributes)
    nav_head = ET.SubElement(nav, f"{{{XHTMLTreeParser.XHTML}}}head")
    ET.SubElement(nav_head, f"{{{XHTMLTreeParser.XHTML}}}title").text = "Contents"
    nav_body = ET.SubElement(nav, f"{{{XHTMLTreeParser.XHTML}}}body")
    nav_node = ET.SubElement(nav_body, f"{{{XHTMLTreeParser.XHTML}}}nav", {"{http://www.idpf.org/2007/ops}type": "toc", "id": "toc"})
    ET.SubElement(nav_node, f"{{{XHTMLTreeParser.XHTML}}}h1").text = title
    nav_list = ET.SubElement(nav_node, f"{{{XHTMLTreeParser.XHTML}}}ol")
    nodes_by_id = {node.get("id"): node for node in parser.root.iter() if node.get("id")}
    form_anchors = {}
    for i, chapter in enumerate(chapters, 1):
        chapter_id = f"chapter-{i}"
        container = nodes_by_id.get(chapter_id)
        if container is None:
            raise ValueError(f"EPUB chapter destination is missing: {chapter_id}")
        heading = container.find(f"{{{XHTMLTreeParser.XHTML}}}h2")
        if heading is None:
            raise ValueError(f"EPUB chapter heading is missing: {chapter_id}")
        anchor = heading.get("id", f"{chapter_id}-heading")
        if anchor in nodes_by_id and nodes_by_id[anchor] is not heading:
            raise ValueError(f"EPUB chapter heading ID is already in use: {anchor}")
        heading.set("id", anchor)
        item = ET.SubElement(nav_list, f"{{{XHTMLTreeParser.XHTML}}}li")
        ET.SubElement(item, f"{{{XHTMLTreeParser.XHTML}}}a", {"href": f"text/book.xhtml#{anchor}"}).text = chapter["title"]
        forms = [(j, section["title"]) for j, section in enumerate(chapter["sections"], 1) if section["type"] == "record"]
        if forms:
            form_list = ET.SubElement(item, f"{{{XHTMLTreeParser.XHTML}}}ol")
            for j, label in forms:
                source_id = f"chapter-{i}/section-{j}/record-1"
                target = record_targets.get(source_id)
                if target is None:
                    raise ValueError(f"EPUB form destination is missing: {source_id}")
                anchor = f"form-{i}-{j}"
                target.set("id", anchor)
                label_node = target.find(f"{{{XHTMLTreeParser.XHTML}}}p[@class='eyebrow']")
                if label_node is None:
                    raise ValueError(f"EPUB form label is missing: {source_id}")
                anchor += "-label"
                if anchor in nodes_by_id:
                    raise ValueError(f"EPUB form label ID is already in use: {anchor}")
                label_node.set("id", anchor)
                form_anchors[source_id] = anchor
                entry = ET.SubElement(form_list, f"{{{XHTMLTreeParser.XHTML}}}li")
                ET.SubElement(entry, f"{{{XHTMLTreeParser.XHTML}}}a", {"href": f"text/book.xhtml#{anchor}"}).text = label
    apply_epub_paragraphs(parser.root, chapters, form_anchors)
    xhtml = ET.tostring(parser.root, encoding="utf-8", xml_declaration=True, method="xml")
    nav_xml = ET.tostring(nav, encoding="utf-8", xml_declaration=True, method="xml")

    package_ns = "http://www.idpf.org/2007/opf"
    dc_ns = "http://purl.org/dc/elements/1.1/"
    ET.register_namespace("", package_ns)
    ET.register_namespace("dc", dc_ns)
    ET.register_namespace("dcterms", "http://purl.org/dc/terms/")
    package = ET.Element(f"{{{package_ns}}}package", {"version": "3.0", "unique-identifier": "book-id", f"{{http://www.w3.org/XML/1998/namespace}}lang": language})
    metadata = ET.SubElement(package, f"{{{package_ns}}}metadata")
    ET.SubElement(metadata, f"{{{dc_ns}}}identifier", {"id": "book-id"}).text = f"urn:sha256:{identity}"
    ET.SubElement(metadata, f"{{{dc_ns}}}title").text = title
    ET.SubElement(metadata, f"{{{dc_ns}}}language").text = language
    ET.SubElement(metadata, f"{{{dc_ns}}}creator").text = project_author(author)
    ET.SubElement(metadata, f"{{{package_ns}}}meta", {"property": "dcterms:modified"}).text = "2026-11-23T00:00:00Z"
    manifest = ET.SubElement(package, f"{{{package_ns}}}manifest")
    book_properties = {"id": "book", "href": "text/book.xhtml", "media-type": "application/xhtml+xml"}
    xhtml_text = xhtml.decode("utf-8", errors="ignore") if isinstance(xhtml, (bytes, bytearray)) else str(xhtml)
    if "<svg" in xhtml_text:
        book_properties["properties"] = "svg"
    ET.SubElement(manifest, f"{{{package_ns}}}item", book_properties)
    cover_xml = None
    cover_epub_name = None
    if cover_asset:
        if not cover_alt.strip():
            raise ValueError("EPUB cover asset requires reader-facing alternative text")
        suffix = cover_asset.suffix.lower()
        media = {".svg": "image/svg+xml", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".webp": "image/webp"}.get(suffix)
        if not media:
            raise ValueError(f"unsupported EPUB cover format: {suffix}")
        cover_epub_name = "cover-art" + suffix
        ET.SubElement(manifest, f"{{{package_ns}}}item", {"id": "cover-image", "href": cover_epub_name, "media-type": media, "properties": "cover-image"})
        ET.SubElement(manifest, f"{{{package_ns}}}item", {"id": "cover-page", "href": "cover.xhtml", "media-type": "application/xhtml+xml"})
        cover = ET.Element(f"{{{XHTMLTreeParser.XHTML}}}html", language_attributes)
        cover_head = ET.SubElement(cover, f"{{{XHTMLTreeParser.XHTML}}}head")
        ET.SubElement(cover_head, f"{{{XHTMLTreeParser.XHTML}}}title").text = title + " — cover"
        cover_body = ET.SubElement(cover, f"{{{XHTMLTreeParser.XHTML}}}body")
        ET.SubElement(cover_body, f"{{{XHTMLTreeParser.XHTML}}}img", {"src": cover_epub_name, "alt": cover_alt})
        cover_xml = ET.tostring(cover, encoding="utf-8", xml_declaration=True, method="xml")
    ET.SubElement(manifest, f"{{{package_ns}}}item", {"id": "nav", "href": "nav.xhtml", "media-type": "application/xhtml+xml", "properties": "nav"})
    for index, asset in enumerate(figure_assets, 1):
        rel = Path(asset["path"]).as_posix()
        canonical = epub_asset_path(rel)
        suffix = Path(rel).suffix.lower()
        media = {".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".webp": "image/webp"}.get(suffix)
        if not media:
            raise ValueError(f"unsupported EPUB figure format: {suffix}")
        ET.SubElement(manifest, f"{{{package_ns}}}item", {"id": f"figure-{index}", "href": f"assets/{canonical}", "media-type": media})
    spine = ET.SubElement(package, f"{{{package_ns}}}spine")
    if cover_asset and cover_page_in_spine:
        ET.SubElement(spine, f"{{{package_ns}}}itemref", {"idref": "cover-page"})
    ET.SubElement(spine, f"{{{package_ns}}}itemref", {"idref": "book"})
    package_xml = ET.tostring(package, encoding="utf-8", xml_declaration=True, method="xml")
    container = ET.Element("{urn:oasis:names:tc:opendocument:xmlns:container}container", {"version": "1.0"})
    rootfiles = ET.SubElement(container, "{urn:oasis:names:tc:opendocument:xmlns:container}rootfiles")
    ET.SubElement(rootfiles, "{urn:oasis:names:tc:opendocument:xmlns:container}rootfile", {"full-path": "EPUB/package.opf", "media-type": "application/oebps-package+xml"})
    container_xml = ET.tostring(container, encoding="utf-8", xml_declaration=True, method="xml")
    destination.parent.mkdir(parents=True, exist_ok=True)
    with ZipFile(destination, "w") as archive:
        mime = ZipInfo("mimetype", (2026, 1, 1, 0, 0, 0)); mime.compress_type = ZIP_STORED
        archive.writestr(mime, "application/epub+zip")
        documents = [("META-INF/container.xml", container_xml), ("EPUB/package.opf", package_xml), ("EPUB/nav.xhtml", nav_xml), ("EPUB/text/book.xhtml", xhtml)]
        if cover_xml is not None:
            documents.append(("EPUB/cover.xhtml", cover_xml))
        for name, content in documents:
            info = ZipInfo(name, (2026, 1, 1, 0, 0, 0)); info.compress_type = ZIP_DEFLATED
            archive.writestr(info, content)
        if cover_asset:
            info = ZipInfo(f"EPUB/{cover_epub_name}", (2026, 1, 1, 0, 0, 0)); info.compress_type = ZIP_DEFLATED
            archive.writestr(info, cover_asset.read_bytes())
        for asset in figure_assets:
            rel = Path(asset["path"])
            info = ZipInfo(f"EPUB/assets/{epub_asset_path(rel.as_posix())}", (2026, 1, 1, 0, 0, 0)); info.compress_type = ZIP_DEFLATED
            archive.writestr(info, (ROOT / rel).read_bytes())
    with ZipFile(destination) as archive:
        names = archive.namelist()
        if names[0] != "mimetype" or archive.getinfo("mimetype").compress_type != ZIP_STORED:
            raise ValueError("EPUB container requires first, uncompressed mimetype entry")
        if not {"META-INF/container.xml", "EPUB/package.opf", "EPUB/nav.xhtml", "EPUB/text/book.xhtml"}.issubset(names):
            raise ValueError("EPUB package is missing a required content document")
    return {"format": "EPUB 3", "documents": 2, "chapters_in_nav": len(chapters), "bytes": destination.stat().st_size, "sha256": digest(destination)}


def verify_epub_conformance(epub: Path, jar: Path, report: Path) -> dict:
    """Require a clean EPUBCheck run before publishing a checked package."""
    jar = jar.resolve(strict=True)
    try:
        result = subprocess.run(
            ["java", "-jar", str(jar), epub.name],
            cwd=epub.parent, capture_output=True, text=True, timeout=120,
        )
    except subprocess.TimeoutExpired as exc:
        raise ValueError("EPUBCheck timed out") from exc
    output = result.stdout + result.stderr
    if result.returncode or not re.search(r"^Messages: 0 fatals / 0 errors / 0 warnings /", output, re.M):
        raise ValueError("EPUBCheck did not pass without warnings:\n" + output.strip())
    report.write_text(output, encoding="utf-8")
    return {"status": "passed", "validator_sha256": digest(jar), "report": report.name}



def make_page_contact_sheet(pages: list[Path], destination: Path) -> dict:
    """Retain a small, numbered view of every final PDF page for human inspection."""
    columns, thumb_w, thumb_h, label_h, gap = 8, 144, 186, 22, 10
    rows = math.ceil(len(pages) / columns)
    width = gap + columns * (thumb_w + gap)
    height = gap + rows * (thumb_h + label_h + gap)
    sheet = Image.new("RGB", (width, height), "#dfe4e7")
    draw = ImageDraw.Draw(sheet)
    for index, path in enumerate(pages, 1):
        with Image.open(path) as source:
            page = source.convert("RGB")
            page.thumbnail((thumb_w, thumb_h), Image.Resampling.LANCZOS)
        col, row = (index - 1) % columns, (index - 1) // columns
        x, y = gap + col * (thumb_w + gap), gap + row * (thumb_h + label_h + gap)
        sheet.paste(page, (x + (thumb_w - page.width) // 2, y + (thumb_h - page.height) // 2))
        draw.rectangle((x, y, x + thumb_w, y + thumb_h), outline="#6c7880", width=1)
        draw.text((x, y + thumb_h + 2), f"Page {index}", fill="#17212b")
    sheet.save(destination, format="PNG", optimize=True)
    return {"file": destination.name, "sha256": digest(destination), "width_px": width, "height_px": height, "pages": len(pages), "purpose": "numbered overview of every exported page; full-size inspection is separate"}


def remove_chromium_scratch(staging: Path, temp_dir: Path | None = None) -> None:
    """Remove only scratch directories this build assigned to Chromium."""
    for name in (".chrome-profile", ".chrome-cache", ".cache", ".font-cache", ".tmp", ".page-review"):
        target = staging / name
        try:
            if target.is_symlink():
                target.unlink()
            elif target.is_dir():
                shutil.rmtree(target)
            elif target.exists():
                target.unlink()
            if target.exists() or target.is_symlink():
                raise OSError("path still exists after removal")
        except OSError as exc:
            raise CleanupUnverifiedError(f"could not remove and verify owned Chromium scratch {target}: {exc}") from exc
    if temp_dir is not None:
        try:
            if temp_dir.is_symlink():
                temp_dir.unlink()
            elif temp_dir.is_dir():
                shutil.rmtree(temp_dir)
            elif temp_dir.exists():
                temp_dir.unlink()
            if temp_dir.exists() or temp_dir.is_symlink():
                raise OSError("path still exists after removal")
        except OSError as exc:
            raise CleanupUnverifiedError(f"could not remove and verify owned short Chrome TMPDIR {temp_dir}: {exc}") from exc


def _template_asset_paths(compiled: dict) -> list[str]:
    paths = []
    for spread in compiled.get("spreads", []):
        path = (spread.get("art_reference") or {}).get("path")
        if isinstance(path, str) and path not in paths:
            paths.append(path)
    return paths


def make_template_epub(html_document: str, *, title: str, language: str, identity: str,
                       destination: Path, asset_paths: list[str], cover_asset: Path | None = None,
                       cover_alt: str = "", author: str | None = None) -> dict:
    """Write a valid deterministic EPUB 3 from the template renderer's HTML."""
    if language.strip().casefold() == "english":
        language = "en"
    # Point HTML and CSS references at the packaged EPUB asset tree.
    rewritten = html_document
    for asset in asset_paths:
        rel = Path(asset).as_posix().lstrip("/")
        rewritten = rewritten.replace(f'src="{rel}"', f'src="../assets/{rel}"')
        rewritten = rewritten.replace(f'url({rel})', f'url(../assets/{rel})')
        rewritten = rewritten.replace(f"url('{rel}')", f"url('../assets/{rel}')")
    parser = XHTMLTreeParser()
    parser.feed(rewritten)
    language_attributes = {"lang": language, "{http://www.w3.org/XML/1998/namespace}lang": language}
    parser.root.attrib.update(language_attributes)
    ET.register_namespace("", XHTMLTreeParser.XHTML)
    ET.register_namespace("epub", "http://www.idpf.org/2007/ops")
    xhtml = ET.tostring(parser.root, encoding="utf-8", xml_declaration=True, method="xml")
    nav = ET.Element(f"{{{XHTMLTreeParser.XHTML}}}html", language_attributes)
    nav_head = ET.SubElement(nav, f"{{{XHTMLTreeParser.XHTML}}}head")
    ET.SubElement(nav_head, f"{{{XHTMLTreeParser.XHTML}}}title").text = "Contents"
    nav_body = ET.SubElement(nav, f"{{{XHTMLTreeParser.XHTML}}}body")
    nav_node = ET.SubElement(nav_body, f"{{{XHTMLTreeParser.XHTML}}}nav",
                             {"{http://www.idpf.org/2007/ops}type": "toc", "id": "toc"})
    ET.SubElement(nav_node, f"{{{XHTMLTreeParser.XHTML}}}h1").text = title
    nav_list = ET.SubElement(nav_node, f"{{{XHTMLTreeParser.XHTML}}}ol")
    item = ET.SubElement(nav_list, f"{{{XHTMLTreeParser.XHTML}}}li")
    ET.SubElement(item, f"{{{XHTMLTreeParser.XHTML}}}a", {"href": "text/book.xhtml"}).text = title
    nav_xml = ET.tostring(nav, encoding="utf-8", xml_declaration=True, method="xml")
    package_ns = "http://www.idpf.org/2007/opf"
    dc_ns = "http://purl.org/dc/elements/1.1/"
    ET.register_namespace("", package_ns)
    ET.register_namespace("dc", dc_ns)
    ET.register_namespace("dcterms", "http://purl.org/dc/terms/")
    package = ET.Element(f"{{{package_ns}}}package", {"version": "3.0", "unique-identifier": "book-id",
                          f"{{http://www.w3.org/XML/1998/namespace}}lang": language})
    metadata = ET.SubElement(package, f"{{{package_ns}}}metadata")
    ET.SubElement(metadata, f"{{{dc_ns}}}identifier", {"id": "book-id"}).text = f"urn:sha256:{identity}"
    ET.SubElement(metadata, f"{{{dc_ns}}}title").text = title
    ET.SubElement(metadata, f"{{{dc_ns}}}language").text = language
    ET.SubElement(metadata, f"{{{dc_ns}}}creator").text = project_author(author)
    ET.SubElement(metadata, f"{{{package_ns}}}meta", {"property": "dcterms:modified"}).text = "2026-12-15T00:00:00Z"
    manifest = ET.SubElement(package, f"{{{package_ns}}}manifest")
    book_properties = {"id": "book", "href": "text/book.xhtml", "media-type": "application/xhtml+xml"}
    xhtml_text = xhtml.decode("utf-8", errors="ignore") if isinstance(xhtml, (bytes, bytearray)) else str(xhtml)
    if "<svg" in xhtml_text:
        book_properties["properties"] = "svg"
    ET.SubElement(manifest, f"{{{package_ns}}}item", book_properties)
    ET.SubElement(manifest, f"{{{package_ns}}}item", {"id": "nav", "href": "nav.xhtml", "media-type": "application/xhtml+xml", "properties": "nav"})
    cover_epub_name = None
    cover_xml = None
    if cover_asset:
        suffix = cover_asset.suffix.lower()
        media = {".svg": "image/svg+xml", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".webp": "image/webp"}.get(suffix)
        if not media:
            raise ValueError(f"unsupported EPUB cover format: {suffix}")
        if not cover_alt.strip():
            raise ValueError("EPUB cover asset requires reader-facing alternative text")
        cover_epub_name = "cover-art" + suffix
        ET.SubElement(manifest, f"{{{package_ns}}}item", {"id": "cover-image", "href": cover_epub_name, "media-type": media, "properties": "cover-image"})
        ET.SubElement(manifest, f"{{{package_ns}}}item", {"id": "cover-page", "href": "cover.xhtml", "media-type": "application/xhtml+xml"})
        cover = ET.Element(f"{{{XHTMLTreeParser.XHTML}}}html", language_attributes)
        cover_head = ET.SubElement(cover, f"{{{XHTMLTreeParser.XHTML}}}head")
        ET.SubElement(cover_head, f"{{{XHTMLTreeParser.XHTML}}}title").text = title + " — cover"
        cover_body = ET.SubElement(cover, f"{{{XHTMLTreeParser.XHTML}}}body")
        ET.SubElement(cover_body, f"{{{XHTMLTreeParser.XHTML}}}img", {"src": cover_epub_name, "alt": cover_alt})
        cover_xml = ET.tostring(cover, encoding="utf-8", xml_declaration=True, method="xml")
    for index, asset in enumerate(asset_paths, 1):
        rel = Path(asset).as_posix().lstrip("/")
        suffix = Path(rel).suffix.lower()
        media = {".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".webp": "image/webp"}.get(suffix)
        if not media:
            raise ValueError(f"unsupported EPUB asset format: {suffix}")
        ET.SubElement(manifest, f"{{{package_ns}}}item", {"id": f"figure-{index}", "href": f"assets/{rel}", "media-type": media})
    spine = ET.SubElement(package, f"{{{package_ns}}}spine")
    if cover_asset:
        ET.SubElement(spine, f"{{{package_ns}}}itemref", {"idref": "cover-page"})
    ET.SubElement(spine, f"{{{package_ns}}}itemref", {"idref": "book"})
    package_xml = ET.tostring(package, encoding="utf-8", xml_declaration=True, method="xml")
    container = ET.Element("{urn:oasis:names:tc:opendocument:xmlns:container}container", {"version": "1.0"})
    rootfiles = ET.SubElement(container, "{urn:oasis:names:tc:opendocument:xmlns:container}rootfiles")
    ET.SubElement(rootfiles, "{urn:oasis:names:tc:opendocument:xmlns:container}rootfile",
                  {"full-path": "EPUB/package.opf", "media-type": "application/oebps-package+xml"})
    container_xml = ET.tostring(container, encoding="utf-8", xml_declaration=True, method="xml")
    destination.parent.mkdir(parents=True, exist_ok=True)
    with ZipFile(destination, "w") as archive:
        mime = ZipInfo("mimetype", (2026, 1, 1, 0, 0, 0)); mime.compress_type = ZIP_STORED
        archive.writestr(mime, "application/epub+zip")
        documents = [("META-INF/container.xml", container_xml), ("EPUB/package.opf", package_xml),
                     ("EPUB/nav.xhtml", nav_xml), ("EPUB/text/book.xhtml", xhtml)]
        if cover_xml is not None:
            documents.append(("EPUB/cover.xhtml", cover_xml))
        for name, content in documents:
            info = ZipInfo(name, (2026, 1, 1, 0, 0, 0)); info.compress_type = ZIP_DEFLATED
            archive.writestr(info, content)
        if cover_asset:
            info = ZipInfo(f"EPUB/{cover_epub_name}", (2026, 1, 1, 0, 0, 0)); info.compress_type = ZIP_DEFLATED
            archive.writestr(info, cover_asset.read_bytes())
        for asset in asset_paths:
            rel = Path(asset)
            info = ZipInfo(f"EPUB/assets/{rel.as_posix().lstrip('/')}", (2026, 1, 1, 0, 0, 0)); info.compress_type = ZIP_DEFLATED
            archive.writestr(info, (ROOT / rel).read_bytes())
    return {"format": "EPUB 3", "documents": 2, "bytes": destination.stat().st_size, "sha256": digest(destination)}


def package_template_book(args, source_path: Path, data: dict, *, stdout=None, stderr=None) -> int:
    """Package a template-driven book (source + HTML + optional print PDF and EPUB)."""
    from template_book import page_geometry_catalog, render_template_book_html
    stdout = stdout or sys.stdout
    stderr = stderr or sys.stderr
    staging = None
    try:
        document, compiled = render_template_book_html(data)
        slug = re.sub(r"[^a-z0-9]+", "-", compiled["title"].lower()).strip("-")
        destination = args.root / slug / args.version / args.format
        if destination.exists():
            raise FileExistsError(f"refusing to overwrite exact package version: {destination}")
        trim = {**compiled["trim"], "margin_in": 0.5, "body_pt": 11, "leading": 1.4, "heading_pt": 28, "writing_line_in": 0.3}
        assets = _template_asset_paths(compiled)
        for asset in assets:
            path = (ROOT / asset).resolve(strict=True)
            if not path.is_relative_to(ROOT.resolve()) or not path.is_file():
                raise ValueError(f"template book art escapes the production root: {asset}")
        cover_asset = None
        if bool(args.cover_art_file) != bool(args.cover_art_sha256):
            raise ValueError("retained cover file and SHA-256 must be supplied together")
        if args.cover_art_file:
            cover_asset = args.cover_art_file.resolve(strict=True)
            if not cover_asset.is_file() or digest(cover_asset) != args.cover_art_sha256:
                raise ValueError("retained cover does not match its expected SHA-256")
        destination.parent.mkdir(parents=True, exist_ok=True)
        staging = Path(tempfile.mkdtemp(prefix=f".{args.version}-", dir=destination.parent))
        shutil.copyfile(source_path, staging / "source.json")
        (staging / "interior.html").write_text(document, encoding="utf-8", newline="\n")
        (staging / "template-plan.json").write_text(json.dumps(compiled, indent=2, sort_keys=True) + "\n", encoding="utf-8")
        for asset in assets:
            target = staging / asset
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(ROOT / asset, target)
        files = ["source.json", "interior.html", "template-plan.json"] + assets
        if cover_asset:
            shutil.copyfile(cover_asset, staging / ("cover-art" + cover_asset.suffix.lower()))
            files.append("cover-art" + cover_asset.suffix.lower())
        pdf_receipt = {"exporter": "not run"}
        epub_receipt = {"exporter": "not run"}
        if args.print_pdf:
            chrome_tmp = Path(tempfile.mkdtemp(prefix="bkp-"))
            chrome_env = os.environ.copy()
            chrome_env.update({"TMPDIR": str(chrome_tmp), "XDG_CACHE_HOME": str(staging / ".cache"), "FONTCONFIG_CACHE": str(staging / ".font-cache")})
            pdf_path = staging / "interior.pdf"
            html_path = (staging / "interior.html").resolve()
            try:
                subprocess.run([
                    "google-chrome", "--headless", "--no-sandbox", "--disable-gpu", "--disable-dev-shm-usage",
                    "--disable-application-cache", "--disable-extensions", "--disable-background-networking",
                    "--disable-default-apps", "--disable-sync", "--disable-component-update", "--no-first-run",
                    "--disable-crash-reporter", "--disk-cache-size=1", "--media-cache-size=1",
                    "--no-pdf-header-footer", f"--user-data-dir={staging / '.chrome-profile'}",
                    f"--disk-cache-dir={staging / '.chrome-cache'}", f"--print-to-pdf={pdf_path}", html_path.as_uri(),
                ], stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE, check=True, env=chrome_env)
            finally:
                shutil.rmtree(chrome_tmp, ignore_errors=True)
            if not pdf_path.is_file() or pdf_path.read_bytes()[:5] != b"%PDF-":
                raise ValueError("Chromium did not produce a plausible template print PDF")
            from checks.composition import inspect_composition_pdf
            composition = inspect_composition_pdf(pdf_path, template_id=compiled["template_id"])
            failed = [name for name, result in composition.items() if isinstance(result, dict) and "passed" in result and not result["passed"]]
            if failed:
                raise ValueError(f"template book composition checks failed: {failed}")
            pdf_receipt = {
                "exporter": tool_version(["google-chrome", "--version"]),
                "pdfinfo": tool_version(["pdfinfo", "-v"]),
                "composition_checks": composition,
                "pages": compiled["page_count"],
            }
            files.append("interior.pdf")
        if args.epub:
            identity = hashlib.sha256((digest(source_path) + args.format).encode("ascii")).hexdigest()
            cover_alt = data.get("provenance", {}).get("cover_alt") or f"Cover artwork for {compiled['title']}"
            epub_receipt = make_template_epub(
                document, title=compiled["title"], language=compiled["language"], identity=identity,
                destination=staging / "interior.epub", asset_paths=assets, cover_asset=cover_asset, cover_alt=cover_alt,
                author=compiled.get("author"),
            )
            files.append("interior.epub")
            if args.epubcheck:
                report = staging / "epubcheck.txt"
                epub_receipt["conformance"] = verify_epub_conformance(staging / "interior.epub", args.epubcheck, report)
                epub_receipt["conformance"]["report"] = "epubcheck.txt"
                files.append("epubcheck.txt")
        for scratch_name in (".cache", ".font-cache", ".chrome-profile", ".chrome-cache"):
            scratch_dir = staging / scratch_name
            if scratch_dir.exists():
                shutil.rmtree(scratch_dir)
        manifest = {
            "schema_version": 1,
            "package_version": args.version,
            "title": compiled["title"],
            "status": "print-pdf-built" if args.print_pdf else "source-and-html; print-PDF not built",
            "format": args.format,
            "template_id": compiled["template_id"],
            "page_count": compiled["page_count"],
            "trim": trim,
            "typography": {"reading_level": __import__("book_interiors").reading_level_for(compiled["template_id"])},
            "template_plan": compiled,
            "figures": [
                {"id": spread["spread_id"], "path": spread["art_reference"]["path"],
                 "sha256": spread["art_reference"]["sha256"],
                 "origin": spread["art_reference"]["origin"], "rights": spread["art_reference"]["rights"],
                 "alt": spread["art_reference"].get("alt"),
                 "provenance": spread["art_reference"].get("source_style_id")}
                for spread in compiled["spreads"] if isinstance(spread.get("art_reference"), dict)
            ],
            "toolchain": {"python": sys.version.split()[0], "builder": "template_book.py", "pdf": pdf_receipt},
            "digital": epub_receipt,
            "files": {name: {"sha256": digest(staging / name), "bytes": (staging / name).stat().st_size} for name in files},
        }
        (staging / "manifest.json").write_text(json.dumps(manifest, indent=2, sort_keys=True) + "\n", encoding="utf-8")
        if destination.exists():
            raise FileExistsError(f"refusing to overwrite exact package version: {destination}")
        staging.rename(destination)
        print(destination, file=stdout)
        return 0
    except (OSError, RuntimeError, json.JSONDecodeError, ValueError, KeyError, TypeError, subprocess.CalledProcessError) as exc:
        if staging is not None and staging.exists():
            shutil.rmtree(staging, ignore_errors=True)
        print(f"package failed: {exc}", file=stderr)
        return 2


def main(argv: list[str] | None = None, *, stdout=None, stderr=None) -> int:
    stdout = stdout or sys.stdout
    stderr = stderr or sys.stderr
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source", type=Path)
    parser.add_argument("--version", required=True, help="immutable version label, e.g. 0.1.0")
    parser.add_argument("--source-version", help="upstream Studio/source version when supplying --trim")
    parser.add_argument("--root", type=Path, default=Path("packages"))
    parser.add_argument("--format", default="source", help="source, letter, trade or large_print")
    parser.add_argument("--trim", type=Path, help="versioned trim.json override from a Studio preview")
    parser.add_argument("--layout", default="default")
    parser.add_argument("--customization", type=Path, default=ROOT / "customizations" / "default.json", help="versioned style configuration shared by preview and export")
    parser.add_argument("--print-pdf", action="store_true", help="export through installed Chromium; run only after host disk admission")
    parser.add_argument("--print-locators", action="store_true", help="derive contents locators and running folios from an admitted first PDF pass")
    parser.add_argument("--epub", action="store_true", help="write an EPUB 3 digital edition from the shared validated preview")
    parser.add_argument("--epub-scalable-prompt-labels", action="store_true", help="make EPUB prompt headings scale with reader text settings")
    parser.add_argument("--epub-scalable-form-labels", action="store_true", help="make EPUB worksheet labels scale with reader text settings")
    parser.add_argument("--cover-art-file", type=Path, help="verified retained cover for a rebuild")
    parser.add_argument("--cover-art-sha256", help="expected hash of the retained cover")
    parser.add_argument("--epub-chapters", action="store_true", help="write separate EPUB reading documents for chapters")
    parser.add_argument("--epub-section-start", action="append", default=[],
                        help="start another EPUB reading document at this top-level anchor; repeatable")
    parser.add_argument("--epubcheck", type=Path, help="require clean EPUBCheck validation using this local JAR")
    parser.add_argument("--failure-receipt", type=Path, help="retain structured failure evidence on error")
    parser.add_argument("--capacity-cli", default="vrooli", help=argparse.SUPPRESS)
    args = parser.parse_args(argv)
    if args.print_locators and not args.print_pdf:
        parser.error("--print-locators requires --print-pdf")
    if args.epub_chapters and not args.epub:
        parser.error("--epub-chapters requires --epub")
    if args.epub_section_start and not args.epub_chapters:
        parser.error("--epub-section-start requires --epub-chapters")
    if args.epub_scalable_form_labels and not args.epub:
        parser.error("--epub-scalable-form-labels requires --epub")
    if args.epub_scalable_prompt_labels and not args.epub:
        parser.error("--epub-scalable-prompt-labels requires --epub")
    if args.epubcheck and not args.epub:
        parser.error("--epubcheck requires --epub")
    if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+(?:-[a-z0-9.-]+)?", args.version):
        parser.error("--version must be semantic-version-shaped (for example 0.1.0)")
    if args.source_version and not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+(?:-[a-z0-9.-]+)?", args.source_version):
        parser.error("--source-version must be semantic-version-shaped (for example 0.1.0)")
    admission = None
    staging = None
    chrome_tmp = None
    output_anchor = None
    cleanup_verified = True
    completion_receipt = None
    try:
        source_path = args.source.resolve(strict=True)
        raw_data = json.loads(source_path.read_text(encoding="utf-8"))
        if isinstance(raw_data, dict) and raw_data.get("template_id") and "spreads" in raw_data and "trim" not in raw_data:
            return package_template_book(args, source_path, raw_data, stdout=stdout, stderr=stderr)
        data = validate(raw_data)
        customization_path = args.customization.resolve(strict=True)
        customization = validate_customization(json.loads(customization_path.read_text(encoding="utf-8")))
        type_preset, type_fonts = resolve_type_preset(customization["style"].get("template_id") or customization["style"]["reading_level"])
        type_presets_path = ROOT / "data" / "type-presets.json"
        font_manifest_path = DESIGN_FONTS / "fonts" / "manifest.json"
        font_license_files = {
            font["id"]: (DESIGN_FONTS / font["license_file"], f"fonts/{font['id']}-OFL.txt")
            for font in type_fonts.values()
        }
        trim_path = args.trim.resolve(strict=True) if args.trim else None
        if trim_path and not args.source_version:
            raise ValueError("--trim requires --source-version so the Studio trim request remains version-bound")
        if bool(args.cover_art_file) != bool(args.cover_art_sha256):
            raise ValueError("retained cover file and SHA-256 must be supplied together")
        if args.cover_art_file and not customization["cover"].get("art_asset"):
            raise ValueError("retained cover requires a configured cover asset")
        cover_asset_path = None
        cover_asset_name = None
        if customization["cover"].get("art_asset"):
            if args.cover_art_file:
                cover_asset_path = args.cover_art_file.resolve(strict=True)
                if not cover_asset_path.is_file() or digest(cover_asset_path) != args.cover_art_sha256:
                    raise ValueError("retained cover does not match its expected SHA-256")
            else:
                cover_asset_path = (ROOT / customization["cover"]["art_asset"]).resolve(strict=True)
                if not cover_asset_path.is_relative_to(ROOT.resolve()) or not cover_asset_path.is_file():
                    raise ValueError("cover.art_asset must resolve to a retained local asset inside the production root")
            suffix = cover_asset_path.suffix.lower()
            if suffix not in {".svg", ".png", ".jpg", ".jpeg", ".webp"}:
                raise ValueError(f"cover.art_asset format {suffix!r} is not supported")
            cover_asset_name = f"cover-art{suffix}"
        trim = validate_trim_override(json.loads(trim_path.read_text(encoding="utf-8"))) if trim_path else format_trim(args.format, data)
        if args.format != "source":
            trim = resolve_format_trim(args.format, trim)
        elif args.print_pdf:
            raise ValueError("print PDF export requires a named format with a selected printer profile")
        if trim["margin_in"] * 2 >= min(trim["width_in"], trim["height_in"]):
            raise ValueError("format margins leave no printable area")
        layout_path = layout_file(args.layout)
        design_id = customization["style"].get("design_id", "default")
        schema_path = ROOT / "schema" / "book.schema.json"
        formats_path = ROOT / "formats.json"
        pagination = (data.get("print") or {}).get("pagination") if args.print_pdf else None
        if args.print_pdf and pagination is None:
            raise ValueError("book_print_layout_plan_missing: print PDF needs an explicit pagination plan")
        resolved_print_layout = resolve_layout_request(trim.get("profile_id", ""), pagination) if pagination else None
        rendered_html = build(data, trim_override=trim, layout=args.layout, customization=customization, print_layout_plan=pagination)
        stylesheets = re.findall(r"<style>(.*?)</style>", rendered_html, re.DOTALL)
        if len(stylesheets) != 1:
            raise ValueError(f"book interior must emit exactly one generated stylesheet, found {len(stylesheets)}")
        stylesheet_sha256 = hashlib.sha256(stylesheets[0].encode("utf-8")).hexdigest()
        figure_assets = data.get("figures", [])
        slug = re.sub(r"[^a-z0-9]+", "-", data["title"].lower()).strip("-")
        destination = args.root / slug / args.version / args.format
        if destination.exists():
            raise FileExistsError(f"refusing to overwrite exact package version: {destination}")

        # Admission precedes any package or PDF scratch writes. Use existing
        # ancestors for prospective output roots; the broker resolves each to
        # its filesystem identity atomically.
        if args.print_pdf:
            known_inputs = [source_path, schema_path, formats_path, layout_path, LOOKS_PATH, customization_path, ROOT / "customizations" / "schema.json", type_presets_path, font_manifest_path] + [DESIGN_FONTS / font[key] for font in type_fonts.values() for key in ("file", "license_file")] + ([trim_path] if trim_path else []) + ([cover_asset_path] if cover_asset_path else []) + [ROOT / asset["path"] for asset in figure_assets]
            known_bytes = sum(path.stat().st_size for path in known_inputs) + len(rendered_html.encode("utf-8"))
            # The input is fully local and text-only. Reserve a deliberately
            # conservative PDF/profile bound before Chromium starts; runtime
            # monitoring can extend it only while the current lease still has
            # headroom.
            output_peak = max(BOOK_OUTPUT_PEAK_BYTES, known_bytes * 8 + 128 * 1024 * 1024)
            if output_peak > BOOK_PLANNING_CEILING_BYTES:
                raise ValueError("book's known source/layout footprint exceeds its 25 GiB disk planning ceiling")
            output_anchor = destination.parent
            while not output_anchor.exists() and output_anchor != output_anchor.parent:
                output_anchor = output_anchor.parent
            temp_anchor = Path(tempfile.gettempdir()).resolve(strict=True)
            paths = book_write_paths(source=source_path, output_anchor=output_anchor, production_root=ROOT, temp_anchor=temp_anchor, output_peak_bytes=output_peak)
            for font_path in (Path("/usr/share/fonts"), Path("/usr/local/share/fonts")):
                if font_path.exists():
                    paths.append(DiskPath(font_path, "installed-font-inputs", 1))
            if args.failure_receipt:
                failure_anchor = args.failure_receipt.resolve().parent
                while not failure_anchor.exists() and failure_anchor != failure_anchor.parent:
                    failure_anchor = failure_anchor.parent
                paths.append(DiskPath(failure_anchor, "failure-receipt", 128 * 1024))
            admission = CliDiskAdmission(args.capacity_cli).acquire(paths)

        destination.parent.mkdir(parents=True, exist_ok=True)
        staging = Path(tempfile.mkdtemp(prefix=f".{args.version}-", dir=destination.parent))
        cleanup_verified = False
        try:
            for src, name in ((source_path, "source.json"), (schema_path, "book.schema.json"), (formats_path, "formats.json"), (layout_path, "layout.css"), (LOOKS_PATH, "looks.json"), (ROOT / "customizations" / "schema.json", "customization.schema.json"), (type_presets_path, "type-presets.json")):
                shutil.copyfile(src, staging / name)
            package_customization = json.loads(json.dumps(customization))
            if cover_asset_path:
                package_customization["cover"]["art_asset"] = cover_asset_name
            (staging / "customization.json").write_text(json.dumps(package_customization, indent=2, sort_keys=True) + "\n", encoding="utf-8")
            for src, name in font_license_files.values():
                target = staging / name
                target.parent.mkdir(parents=True, exist_ok=True)
                shutil.copyfile(src, target)
            if trim_path:
                shutil.copyfile(trim_path, staging / "trim.json")
            if cover_asset_path:
                shutil.copyfile(cover_asset_path, staging / cover_asset_name)
            for asset in figure_assets:
                target = staging / asset["path"]
                target.parent.mkdir(parents=True, exist_ok=True)
                shutil.copyfile(ROOT / asset["path"], target)
            (staging / "interior.html").write_text(rendered_html, encoding="utf-8", newline="\n")
            files = ["source.json", "book.schema.json", "formats.json", "layout.css", "looks.json", "customization.json", "customization.schema.json", "type-presets.json", "interior.html"]
            files.extend(name for _, name in font_license_files.values())
            if trim_path:
                files.append("trim.json")
            if cover_asset_path:
                files.append(cover_asset_name)
            for asset in figure_assets:
                files.append(asset["path"])
            pdf_receipt = {"exporter": "not run"}
            epub_receipt = {"exporter": "not run"}
            if args.epub:
                epub_identity = hashlib.sha256((digest(source_path) + digest(customization_path) + args.format).encode("ascii")).hexdigest()
                cover_alt = customization["cover"].get("art_alt") or f"Cover artwork for {data['title']}"
                epub_receipt = make_epub(rendered_html, title=data["title"], language=data["language"], chapters=data["chapters"], identity=epub_identity, destination=staging / "interior.epub", author=data.get("author"), figure_assets=figure_assets, cover_asset=cover_asset_path, cover_alt=cover_alt, cover_page_in_spine=not args.epub_chapters, scalable_form_labels=args.epub_scalable_form_labels, scalable_prompt_labels=args.epub_scalable_prompt_labels)
                if args.epub_chapters:
                    from tools.split_epub_chapters import split

                    original_epub = staging / "interior.epub"
                    split_epub = staging / "chapter-interior.epub"
                    spine_count = split(original_epub, split_epub, section_starts=args.epub_section_start) if args.epub_section_start else split(original_epub, split_epub)
                    split_epub.replace(original_epub)
                    epub_receipt.update({
                        "spine_documents": spine_count,
                        "documents": spine_count + 1,
                        "bytes": original_epub.stat().st_size,
                        "sha256": digest(original_epub),
                    })
                if args.epub_section_start:
                    epub_receipt["section_starts"] = args.epub_section_start
                if args.epub_scalable_form_labels:
                    epub_receipt["scalable_form_labels"] = True
                if args.epub_scalable_prompt_labels:
                    epub_receipt["scalable_prompt_labels"] = True
                if answers := data.get("answer_key"):
                    from audit_epub_reading import audit

                    checks = audit(staging / "interior.epub", question_ids=[answer["question_id"] for answer in answers])
                    if checks["answer_link_findings"]:
                        raise ValueError("EPUB exercise and answer links are inconsistent:\n" + "\n".join(checks["answer_link_findings"]))
                    epub_receipt["exercise_answer_pairs_verified"] = len(answers)
                files.append("interior.epub")
                if args.epubcheck:
                    report = staging / "epubcheck.txt"
                    epub_receipt["conformance"] = verify_epub_conformance(
                        staging / "interior.epub", args.epubcheck, report,
                    )
                    files.append(report.name)
                else:
                    epub_receipt["conformance"] = {"status": "not run"}
            if args.print_pdf:
                html_path = (staging / "interior.html").resolve()
                pdf_path = staging / "interior.pdf"
                # Chrome's Linux singleton socket has a short UNIX path limit.
                # The package path is intentionally deep; use a unique short
                # TMPDIR under the already-admitted system temporary filesystem.
                chrome_tmp = Path(tempfile.mkdtemp(prefix="bkp-"))
                chrome_env = os.environ.copy()
                chrome_env.update({"TMPDIR": str(chrome_tmp), "XDG_CACHE_HOME": str(staging / ".cache"), "FONTCONFIG_CACHE": str(staging / ".font-cache")})
                admitted_peak = output_peak
                extension_receipt = None
                baseline_pagination = None
                for pass_index in range(2 if args.print_locators else 1):
                    if pass_index:
                        baseline_pagination = chapter_folios(pdf_path, len(data["chapters"]))
                        locator_labels = print_locator_labels(pdf_path, baseline_pagination[1])
                        pdf_path.unlink()
                        html_path = (staging / "interior-print.html").resolve()
                        html_path.write_text(print_locator_html(rendered_html, locator_labels),
                                             encoding="utf-8", newline="\n")
                        files.append(html_path.name)
                    chrome = subprocess.Popen([
                        "google-chrome", "--headless", "--no-sandbox", "--disable-gpu", "--disable-dev-shm-usage",
                        "--disable-application-cache", "--disable-extensions", "--disable-background-networking",
                        "--disable-default-apps", "--disable-sync", "--disable-component-update", "--no-first-run",
                        "--disable-crash-reporter", "--disk-cache-size=1", "--media-cache-size=1",
                        "--no-pdf-header-footer", f"--user-data-dir={staging / '.chrome-profile'}",
                        f"--disk-cache-dir={staging / '.chrome-cache'}", f"--print-to-pdf={pdf_path}", html_path.as_uri(),
                    ], stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, env=chrome_env)
                    try:
                        while chrome.poll() is None:
                            admission.check()
                            # Stop before the admitted output peak can be exceeded.
                            # The PDF exporter writes only beneath this staging dir.
                            staged_bytes = sum(p.stat().st_size for p in staging.rglob("*") if p.is_file())
                            if staged_bytes > admitted_peak:
                                chrome.terminate()
                                raise ValueError("book output exceeded its current disk lease; no further writing is permitted")
                            if staged_bytes >= admitted_peak * 3 // 4:
                                if admitted_peak >= BOOK_PLANNING_CEILING_BYTES:
                                    chrome.terminate()
                                    raise ValueError("book job reached its 25 GiB planning ceiling; no further output is permitted")
                                new_peak = min(max(admitted_peak * 2, staged_bytes * 2), BOOK_PLANNING_CEILING_BYTES)
                                try:
                                    extension_receipt = admission.extend([
                                        DiskPath(output_anchor, "final-package-pdf-and-chromium-staging", new_peak),
                                    ])
                                except AdmissionError as exc:
                                    chrome.terminate()
                                    raise ValueError(f"book output reached its admitted peak and extension was denied: {exc}") from exc
                                admitted_peak = new_peak
                            time.sleep(0.1)
                        chrome_stdout, chrome_stderr = chrome.communicate()
                        if chrome.returncode:
                            raise subprocess.CalledProcessError(chrome.returncode, chrome.args, chrome_stdout, chrome_stderr)
                    finally:
                        if chrome.poll() is None:
                            chrome.terminate()
                            chrome.wait()
                    if not pdf_path.is_file() or pdf_path.stat().st_size < 1024:
                        raise ValueError("Chromium did not produce a plausible print PDF")
                    with pdf_path.open("rb") as exported_pdf:
                        if exported_pdf.read(5) != b"%PDF-":
                            raise ValueError("Chromium did not produce a plausible print PDF")
                metadata_policy = freeze_pdf_metadata(pdf_path)
                geometry_plan = page_geometry_plan(trim, resolved_print_layout, data)
                pdf_receipt = {"exporter": tool_version(["google-chrome", "--version"]), "pdfinfo": tool_version(["pdfinfo", "-v"]), "pdftotext": tool_version(["pdftotext", "-v"]), "pdftoppm": tool_version(["pdftoppm", "-v"]), "metadata": metadata_policy, "preflight": inspect_pdf(pdf_path, trim, data["title"], data["chapters"][-1]["title"], min_image_dpi=(data.get("print") or {}).get("min_dpi", 300), requested_font_families=sorted({font["family"] for font in type_fonts.values()}), page_geometry_plan=geometry_plan)}
                if resolved_print_layout and pdf_receipt["preflight"]["pages"] != resolved_print_layout["total_pages"]:
                    raise ValueError(
                        f"book_print_page_count_plan_mismatch: expected {resolved_print_layout['total_pages']} pages, "
                        f"rendered {pdf_receipt['preflight']['pages']}"
                    )
                if baseline_pagination is not None:
                    pdf_receipt["print_locators"] = verify_print_locators(pdf_path, baseline_pagination, locator_labels)
                review_dir = staging / ".page-review"
                review_dir.mkdir()
                raster = subprocess.Popen(["pdftoppm", "-png", "-r", "72", str(pdf_path), str(review_dir / "page")], stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
                try:
                    while raster.poll() is None:
                        admission.check()
                        staged_bytes = sum(p.stat().st_size for p in staging.rglob("*") if p.is_file())
                        if staged_bytes > admitted_peak:
                            raster.terminate()
                            raise ValueError("page review raster exceeded its current disk lease")
                        time.sleep(0.1)
                    raster_out, raster_err = raster.communicate()
                    if raster.returncode:
                        raise subprocess.CalledProcessError(raster.returncode, raster.args, raster_out, raster_err)
                finally:
                    if raster.poll() is None:
                        raster.terminate()
                        raster.wait()
                raster_pages = sorted(review_dir.glob("page-*.png"))
                if len(raster_pages) != pdf_receipt["preflight"]["pages"] or any(p.stat().st_size < 128 for p in raster_pages):
                    raise ValueError("pdftoppm page review did not rasterize every PDF page")
                contact_sheet = make_page_contact_sheet(raster_pages, staging / "page-contact-sheet.png")
                pdf_receipt["page_review"] = {"pages_rasterized": len(raster_pages), "resolution_dpi": 72, "final_preview_pixels_retained": False, "contact_sheet": contact_sheet}
                remove_chromium_scratch(staging, chrome_tmp)
                chrome_tmp = None
                files.append("interior.pdf")
                files.append("page-contact-sheet.png")
            figure_receipts = []
            for asset in figure_assets:
                usages = []
                with Image.open(ROOT / asset["path"]) as image:
                    pixel_width = image.width
                for chapter_index, chapter in enumerate(data["chapters"], 1):
                    for section_index, section in enumerate(chapter["sections"], 1):
                        if section.get("type") != "figure" or section.get("asset_id") != asset["id"]:
                            continue
                        printable_width = trim["width_in"] - 2 * trim["margin_in"]
                        placement_factor = {"inline": 1.0, "half": 0.5, "full": 1.0, "spot": 0.25, "bleed": 1.0}[section["placement"]]
                        box_width = trim["width_in"] if section["placement"] == "bleed" else printable_width
                        placed_width = box_width * min(placement_factor, section["width_pct"] / 100)
                        usage = {"block_id": f"chapter-{chapter_index}/section-{section_index}", "asset_id": section["asset_id"], "placement": section["placement"], "effective_dpi": round(pixel_width / placed_width, 2), "ink_mode": section["ink"]}
                        if section["ink"] == "1bit":
                            usage["ink_coverage_pct"] = round(image_ink_coverage(ROOT / asset["path"]), 2)
                        usages.append(usage)
                figure_receipts.append({"id": asset["id"], "path": asset["path"], "sha256": digest(staging / asset["path"]), "origin": asset["origin"], "rights": asset["rights"], "declared_dpi": asset["dpi"], "alt": asset["alt"], "prompt": asset["prompt"], "model": asset["model"], "seed": asset["seed"], "usages": usages})
            manifest = {
                "schema_version": 1,
                "package_version": args.version,
                "title": data["title"],
                "reader_promise": data["reader_promise"],
                "status": "print-pdf-built" if args.print_pdf else "source-and-html; print-PDF not built",
                "format": args.format,
                "layout": args.layout,
                "customization": {"id": customization["id"], "revision": customization["revision"], "sha256": digest(staging / "customization.json"), "input_sha256": digest(customization_path), "cover": customization["cover"], "interior_look": {"design_id": design_id, "tokens_sha256": digest(LOOKS_PATH), "template_sha256": digest(layout_path), "generated_stylesheet_sha256": stylesheet_sha256}, "cover_art_sha256": digest(cover_asset_path) if cover_asset_path else None},
                "typography": {"reading_level": type_preset["reading_level"], "preset": type_preset, "fonts": {role: {"id": font["id"], "family": font["family"], "sha256": font["sha256"], "license": font["license"], "source": font["source"]} for role, font in type_fonts.items()}},
                "trim": trim,
                "print_layout": resolved_print_layout,
                "trim_override": {"source_version": args.source_version, "package_version": args.version, "source_sha256": digest(source_path), "input_sha256": digest(trim_path) if trim_path else None, "input_path": str(trim_path) if trim_path else None, "packaged_path": "trim.json" if trim_path else None},
                "figures": figure_receipts,
                "toolchain": {"python": sys.version.split()[0], "builder": "build_interior.py", "builder_sha256": digest(ROOT / "build_interior.py"), "pdf": pdf_receipt},
                "digital": epub_receipt,
                "files": {name: {"sha256": digest(staging / name), "bytes": (staging / name).stat().st_size} for name in files},
            }
            if admission:
                manifest["disk_admission"] = {
                    "lease_id": admission.initial_receipt.get("id"),
                    "owner_id": admission.initial_receipt.get("owner_id"),
                    "job_id": admission.initial_receipt.get("job_id"),
                    "estimated_filesystem_peaks": admission.initial_receipt.get("filesystems", []),
                    "latest_extension_receipt": extension_receipt,
                    "actual_delta_receipt": "shared host capacity ledger; lookup by lease_id",
                }
            (staging / "manifest.json").write_text(json.dumps(manifest, indent=2, sort_keys=True) + "\n", encoding="utf-8")
            if destination.exists():
                raise FileExistsError(f"refusing to overwrite exact package version: {destination}")
            if admission:
                # Allocate the receipt sidecar while the job lease is active so
                # disk-complete measures the final package's full footprint.
                prepare_completion_receipt(staging, admission.initial_receipt.get("id"))
            staging.rename(destination)
            cleanup_verified = True
        except CleanupUnverifiedError:
            # Preserve both staging evidence and its live lease for owner repair.
            cleanup_verified = False
            raise
        except Exception:
            if chrome_tmp is not None and (chrome_tmp.exists() or chrome_tmp.is_symlink()):
                try:
                    shutil.rmtree(chrome_tmp)
                    if chrome_tmp.exists():
                        raise OSError("path still exists after removal")
                    chrome_tmp = None
                except OSError as cleanup_error:
                    cleanup_verified = False
                    raise RuntimeError(f"Chrome TMPDIR cleanup could not be verified; original failure: {sys.exc_info()[1]}; cleanup failure: {cleanup_error}") from cleanup_error
            shutil.rmtree(staging, ignore_errors=True)
            if staging.exists():
                raise RuntimeError(f"book staging cleanup could not be verified; retain active disk lease {admission.initial_receipt.get('id') if admission else 'none'}")
            cleanup_verified = True
            raise
        if admission:
            completion_receipt = admission.complete()
            admission.close()
        if completion_receipt is None:
            print(destination, file=stdout)
        else:
            print(json.dumps(completion_result(destination, completion_receipt), sort_keys=True), file=stdout)
    except (AdmissionError, OSError, RuntimeError, json.JSONDecodeError, ValueError, subprocess.CalledProcessError, KeyboardInterrupt) as exc:
        reason = str(exc) or type(exc).__name__
        if chrome_tmp is not None and (chrome_tmp.exists() or chrome_tmp.is_symlink()):
            try:
                shutil.rmtree(chrome_tmp)
                if chrome_tmp.exists() or chrome_tmp.is_symlink():
                    raise OSError("Chrome TMPDIR still exists after removal")
                chrome_tmp = None
            except OSError as cleanup_error:
                cleanup_verified = False
                reason = f"{reason}; Chrome TMPDIR cleanup failed: {cleanup_error}"
        if staging is not None and staging.exists():
            try:
                shutil.rmtree(staging)
                if staging.exists():
                    raise OSError("book staging still exists after removal")
                staging = None
            except OSError as cleanup_error:
                cleanup_verified = False
                reason = f"{reason}; book staging cleanup failed: {cleanup_error}"
        if (chrome_tmp is None or not chrome_tmp.exists()) and (staging is None or not staging.exists()):
            cleanup_verified = True
        failure = None
        if args.failure_receipt and not isinstance(exc, AdmissionError):
            failure = {
                "source": str(args.source),
                "source_sha256": digest(args.source) if args.source.is_file() else None,
                "source_version": args.source_version,
                "version": args.version,
                "format": args.format,
                "layout": args.layout,
                "trim": {"path": str(args.trim), "sha256": digest(args.trim) if args.trim and args.trim.is_file() else None},
                "customization": {"path": str(args.customization), "sha256": digest(args.customization) if args.customization.is_file() else None},
                "print_pdf_requested": args.print_pdf,
                "epub_requested": args.epub,
                "error": reason,
                "error_type": type(exc).__name__,
                "cleanup_verified": cleanup_verified,
            }
            if isinstance(exc, subprocess.CalledProcessError):
                failure["process"] = {"argv": exc.cmd, "returncode": exc.returncode, "stdout": exc.stdout, "stderr": exc.stderr}
        if admission:
            if cleanup_verified and not isinstance(exc, AdmissionError) and not admission._closed:
                try:
                    completion = admission.complete()
                    if failure is not None:
                        failure["disk_admission_completion"] = completion
                        failure["completion_receipt_delivery"] = "included-in-failure-receipt"
                    else:
                        print(json.dumps({"disk_admission_completion": completion, "completion_receipt_delivery": "ledger-only"}, sort_keys=True), file=stderr)
                except Exception as completion_error:
                    if failure is not None:
                        failure["disk_admission_completion_error"] = str(completion_error)
                        failure["disk_admission_lease_id"] = admission.initial_receipt.get("id")
                        failure["completion_receipt_delivery"] = "active-lease-retained-for-recovery"
            elif failure is not None and not cleanup_verified:
                failure["disk_admission_lease_id"] = admission.initial_receipt.get("id")
                failure["completion_receipt_delivery"] = "active-lease-retained-for-recovery"
            admission.close()
        if failure is not None:
            try:
                args.failure_receipt.parent.mkdir(parents=True, exist_ok=True)
                args.failure_receipt.write_text(json.dumps(failure, indent=2, sort_keys=True) + "\n", encoding="utf-8")
            except OSError as receipt_error:
                failure["failure_receipt_write_error"] = str(receipt_error)
                print(json.dumps(failure, sort_keys=True), file=stderr)
        print(f"package failed: {reason}", file=stderr)
        return 2
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
