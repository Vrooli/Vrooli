#!/usr/bin/env python3
"""Validate a structured book source and emit standalone print-ready HTML."""
from __future__ import annotations

import argparse
import base64
import hashlib
import html
from html.parser import HTMLParser
import json
import math
from pathlib import Path
import re
import sys
from PIL import Image
from checks import rule
from layout import TEMPLATE_PATH, look_features, page_margin_css, render_look_stylesheet, resolve_customization_preset, resolve_layout_request

ROOT = Path(__file__).resolve().parent
REPO_ROOT = ROOT.parents[5]
DESIGN_FONTS = REPO_ROOT / "packages" / "design-fonts"


def fail(message: str) -> None:
    raise ValueError(message)


def image_ink_coverage(path: Path, threshold: int = 245) -> float:
    """Return the percentage of pixels darker than the paper threshold."""
    with Image.open(path) as source:
        rgba = source.convert("RGBA")
        pixels = rgba.width * rgba.height
        if not pixels:
            fail(f"figure asset {path.name} has no pixels")
        dark = sum(1 for red, green, blue, alpha in rgba.getdata() if alpha > 0 and (0.2126 * red + 0.7152 * green + 0.0722 * blue) < threshold)
        return dark * 100.0 / pixels


def validate(data: object, trim_override: dict | None = None) -> dict:
    if not isinstance(data, dict) or data.get("schema_version") != 1:
        fail("source must be an object with schema_version 1")
    for key in ("title", "subtitle", "reader_promise", "language"):
        if not isinstance(data.get(key), str) or not data[key].strip():
            fail(f"{key} must be a non-empty string")
    if data.get("title_page_style", "proof") not in ("proof", "reader"):
        fail("title_page_style must be proof or reader")
    trim = data.get("trim")
    if not isinstance(trim, dict):
        fail("trim must be an object")
    for key in ("width_in", "height_in", "margin_in"):
        value = trim.get(key)
        if not isinstance(value, (int, float)) or not math.isfinite(value) or value <= 0:
            fail(f"trim.{key} must be a positive finite number")
    if trim["margin_in"] * 2 >= min(trim["width_in"], trim["height_in"]):
        fail("trim margins leave no printable area")
    dpi_trim = trim_override or trim
    provenance = data.get("provenance")
    if not isinstance(provenance, dict) or not isinstance(provenance.get("external_assets"), list):
        fail("provenance.external_assets must be an array")
    if provenance.get("generated_with_ai") not in (True, False):
        fail("provenance.generated_with_ai must be a boolean")
    if provenance["generated_with_ai"]:
        runs = provenance.get("generation_runs")
        if not isinstance(runs, list) or not runs:
            fail("AI-generated source requires provenance.generation_runs")
        for i, run in enumerate(runs, 1):
            if not isinstance(run, dict) or not all(run.get(k) for k in ("date", "model", "prompt_sha256", "output_sha256")):
                fail(f"provenance.generation_runs[{i}] requires date, model, prompt_sha256, output_sha256")
    for i, asset in enumerate(provenance["external_assets"], 1):
        if not isinstance(asset, dict) or not all(asset.get(k) for k in ("id", "origin", "license_or_permission", "use")):
            fail(f"provenance.external_assets[{i}] requires id, origin, license_or_permission and use")
        if "sha256" in asset and (not isinstance(asset["sha256"], str) or not re.fullmatch(r"[a-f0-9]{64}", asset["sha256"])):
            fail(f"provenance.external_assets[{i}].sha256 must be lowercase SHA-256")
    asset_ids = [asset["id"] for asset in provenance["external_assets"] if isinstance(asset, dict) and isinstance(asset.get("id"), str)]
    if len(set(asset_ids)) != len(asset_ids):
        fail("provenance.external_assets contains duplicate asset ids")
    source_lineage = data.get("source_lineage")
    source_parts_by_position = None
    source_positions_seen = set()
    source_ids = set()
    source_candidate_ids = set()
    if source_lineage is not None:
        if not isinstance(source_lineage, dict) or source_lineage.get("system") != "prose-studio" or source_lineage.get("schema_version") != "manuscript-source/v1" or not isinstance(source_lineage.get("adapter_version"), int) or isinstance(source_lineage.get("adapter_version"), bool) or source_lineage["adapter_version"] not in {1, 2}:
            fail("source_lineage must identify the Prose Studio manuscript-source/v1 adapter")
        evidence_boundary = source_lineage.get("evidence_boundary")
        if evidence_boundary is not None:
            if not isinstance(evidence_boundary, dict) or set(evidence_boundary) - {"approved_facts", "unknown_details"}:
                fail("source_lineage.evidence_boundary has an invalid shape")
            facts = evidence_boundary.get("approved_facts", [])
            unknown = evidence_boundary.get("unknown_details", [])
            if not isinstance(facts, list) or any(not isinstance(fact, str) or not fact.strip() or fact != fact.strip() for fact in facts):
                fail("source_lineage.evidence_boundary.approved_facts must contain exact non-empty sentences")
            if not isinstance(unknown, list) or any(not isinstance(value, str) or value not in {"time", "location", "source_identity"} for value in unknown) or len(set(unknown)) != len(unknown):
                fail("source_lineage.evidence_boundary.unknown_details must contain unique supported values")
        for field in ("book_type", "template_id"):
            if field in source_lineage:
                value = source_lineage.get(field)
                if not isinstance(value, str) or not value.strip():
                    fail(f"source_lineage.{field} must be a non-empty string")
                try:
                    from book_interiors import template_ids
                    if value not in set(template_ids()):
                        fail(f"source_lineage.{field} must name a shared book-interiors template")
                except ValueError as exc:
                    fail(f"source_lineage.{field} unavailable: {exc}")
        for field in ("source_sha256", "adapter_input_sha256"):
            if not isinstance(source_lineage.get(field), str) or not re.fullmatch(r"[a-f0-9]{64}", source_lineage[field]):
                fail(f"source_lineage.{field} must be a lowercase SHA-256")
        for field in ("front_matter_intent", "back_matter_intent"):
            values = source_lineage.get(field)
            if not isinstance(values, list) or any(not isinstance(value, str) or not value.strip() for value in values):
                fail(f"source_lineage.{field} must be an array of non-empty strings")
        raw_order = source_lineage.get("reading_order")
        if not isinstance(raw_order, list) or not raw_order:
            fail("source_lineage.reading_order must be a non-empty array")
        source_parts_by_position = {}
        for position, part_ref in enumerate(raw_order):
            if not isinstance(part_ref, dict) or set(part_ref) != {"source_id", "candidate_id", "kind", "position"}:
                fail(f"source_lineage.reading_order[{position}] has an invalid shape")
            source_id = part_ref.get("source_id")
            candidate_id = part_ref.get("candidate_id")
            kind = part_ref.get("kind")
            if not isinstance(source_id, str) or not source_id.strip() or source_id in source_ids:
                fail(f"source_lineage.reading_order[{position}].source_id must be unique and non-empty")
            if not isinstance(candidate_id, str) or not candidate_id.strip() or candidate_id in source_candidate_ids:
                fail(f"source_lineage.reading_order[{position}].candidate_id must be unique and non-empty")
            if kind not in {"front_matter", "chapter", "back_matter"}:
                fail(f"source_lineage.reading_order[{position}].kind is unsupported")
            if not isinstance(part_ref.get("position"), int) or isinstance(part_ref.get("position"), bool) or part_ref["position"] != position:
                fail("source_lineage.reading_order positions must be contiguous and ordered")
            source_ids.add(source_id)
            source_candidate_ids.add(candidate_id)
            source_parts_by_position[position] = part_ref

    def validate_source_part(item: dict, label: str, expected_kind: str) -> None:
        identity_keys = ("source_id", "source_candidate_id", "source_position")
        present = [key in item for key in identity_keys]
        if any(present) and not all(present):
            fail(f"{label} source_id, source_candidate_id and source_position must be supplied together")
        if source_parts_by_position is not None:
            if not all(present):
                fail(f"{label} must retain its Prose Studio source identity")
            source_id, candidate_id, position = (item[key] for key in identity_keys)
            if not isinstance(source_id, str) or not isinstance(candidate_id, str) or not isinstance(position, int) or isinstance(position, bool):
                fail(f"{label} source identity fields have invalid types")
            expected = source_parts_by_position.get(position)
            if expected is None or expected["source_id"] != source_id or expected["candidate_id"] != candidate_id or expected["kind"] != expected_kind:
                fail(f"{label} source identity does not match source_lineage.reading_order")
            if position in source_positions_seen:
                fail(f"{label} duplicates a Prose Studio source position")
            source_positions_seen.add(position)
        elif all(present):
            source_id, candidate_id, position = (item[key] for key in identity_keys)
            if not isinstance(source_id, str) or not source_id.strip() or not isinstance(candidate_id, str) or not candidate_id.strip() or not isinstance(position, int) or isinstance(position, bool) or position < 0:
                fail(f"{label} source identity fields are invalid")
    figure_assets = data.get("figures", [])
    if not isinstance(figure_assets, list):
        fail("figures must be an array")
    figure_ids = set()
    print_settings = data.get("print", {})
    if not isinstance(print_settings, dict):
        fail("print must be an object")
    min_dpi = print_settings.get("min_dpi", 300)
    max_ink = print_settings.get("max_ink_coverage_pct", 35)
    if not isinstance(min_dpi, int) or isinstance(min_dpi, bool) or min_dpi < 300:
        fail("print.min_dpi must be an integer of at least 300")
    if not isinstance(max_ink, (int, float)) or isinstance(max_ink, bool) or not 0 < max_ink <= 100:
        fail("print.max_ink_coverage_pct must be in (0, 100]")
    assets_by_id = {}
    for n, asset in enumerate(figure_assets, 1):
        label = f"figures[{n}]"
        required_asset = ("id", "path", "sha256", "origin", "rights", "dpi", "alt", "prompt", "model", "seed")
        if not isinstance(asset, dict) or any(key not in asset for key in required_asset):
            fail(f"{label} requires id, path, sha256, origin, rights, dpi, alt, prompt, model and seed")
        if any(not isinstance(asset[key], str) or not asset[key].strip() for key in ("id", "path", "sha256", "origin", "rights", "alt", "prompt", "model")):
            fail(f"{label} text fields must be non-empty strings")
        if not re.fullmatch(r"[a-f0-9]{64}", asset["sha256"]):
            fail(f"{label}.sha256 must be lowercase SHA-256")
        if not isinstance(asset["dpi"], int) or isinstance(asset["dpi"], bool) or asset["dpi"] < min_dpi:
            fail(f"{label}.dpi must be at least {min_dpi}")
        if not isinstance(asset["seed"], (str, int)) or isinstance(asset["seed"], bool):
            fail(f"{label}.seed must be a string or integer")
        if asset["id"] in figure_ids:
            fail(f"duplicate figure asset id: {asset['id']}")
        figure_ids.add(asset["id"])
        asset_path = Path(asset["path"])
        if asset_path.is_absolute():
            fail(f"{label}.path must be relative to the production root")
        if asset_path.suffix.lower() not in {".png", ".jpg", ".jpeg", ".webp"}:
            fail(f"{label}.path must use PNG, JPEG or WebP")
        try:
            resolved_asset = (ROOT / asset_path).resolve(strict=True)
        except FileNotFoundError:
            fail(f"{label}.path does not resolve to a retained asset: {asset['path']}")
        if not resolved_asset.is_relative_to(ROOT.resolve()) or not resolved_asset.is_file():
            fail(f"{label}.path must resolve to a regular file inside the production root")
        actual_sha = hashlib.sha256(resolved_asset.read_bytes()).hexdigest()
        if actual_sha != asset["sha256"]:
            fail(f"{label}.sha256 does not match asset bytes")
        try:
            with Image.open(resolved_asset) as image:
                asset["_pixel_width"], asset["_pixel_height"] = image.size
        except Exception as exc:
            fail(f"{label}.path is not a readable raster image: {exc}")
        assets_by_id[asset["id"]] = asset
    claims = data.get("claims", [])
    if not isinstance(claims, list):
        fail("claims must be an array")
    claim_ids = set()
    for i, claim in enumerate(claims, 1):
        if not isinstance(claim, dict) or not claim.get("id") or not claim.get("text") or not claim.get("sources"):
            fail(f"claims[{i}] requires id, text and sources")
        if claim["id"] in claim_ids:
            fail(f"duplicate claim id: {claim['id']}")
        claim_ids.add(claim["id"])
        if not isinstance(claim["sources"], list) or any(not isinstance(s, dict) or not all(s.get(k) for k in ("title", "url", "accessed")) for s in claim["sources"]):
            fail(f"claims[{i}].sources entries require title, url and accessed")
    front_matter = data.get("front_matter", [])
    if not isinstance(front_matter, list):
        fail("front_matter must be an array")
    for i, item in enumerate(front_matter, 1):
        if not isinstance(item, dict) or not isinstance(item.get("title"), str) or not item["title"].strip() or not isinstance(item.get("text"), str) or not item["text"].strip():
            fail(f"front_matter[{i}] needs title and text")
        validate_source_part(item, f"front_matter[{i}]", "front_matter")
        if "source_intent" in item and not isinstance(item["source_intent"], str):
            fail(f"front_matter[{i}].source_intent must be a string")
    chapters = data.get("chapters")
    if not isinstance(chapters, list) or not chapters:
        fail("chapters must be a non-empty array")
    exercise_ids = set()
    for i, chapter in enumerate(chapters, 1):
        if not isinstance(chapter, dict) or not isinstance(chapter.get("title"), str) or not chapter["title"].strip():
            fail(f"chapters[{i}] needs a title")
        validate_source_part(chapter, f"chapters[{i}]", "chapter")
        if "source_intent" in chapter and not isinstance(chapter["source_intent"], str):
            fail(f"chapters[{i}].source_intent must be a string")
        sections = chapter.get("sections")
        if not isinstance(sections, list) or not sections:
            fail(f"chapters[{i}].sections must be a non-empty array")
        for j, section in enumerate(sections, 1):
            if not isinstance(section, dict):
                fail(f"chapters[{i}].sections[{j}] must be an object")
            kind = section.get("type")
            if kind not in {"paragraph", "subheading", "prompt", "activity", "checklist", "guided_card", "record", "exercise", "conversation", "figure", "table"}:
                fail(f"chapters[{i}].sections[{j}] has unsupported type {kind!r}")
            required = {
                "paragraph": ("text",),
                "table": ("headers", "rows"),
                "subheading": ("text",),
                "prompt": ("label", "lines"),
                "activity": ("title", "instructions", "items"),
                "checklist": ("title", "items"),
                "guided_card": ("instances",),
                "record": ("title", "fields", "repeat_count"),
                "exercise": ("title", "instructions", "questions"),
                "conversation": ("title", "scene", "turns"),
                "figure": ("asset_id", "caption", "alt", "placement", "width_pct", "page_break", "crop", "ink"),
            }[kind]
            for key in required:
                if key not in section:
                    fail(f"chapters[{i}].sections[{j}] missing {key}")
            if kind == "table":
                headers, rows = section["headers"], section["rows"]
                if (not isinstance(headers, list) or not 2 <= len(headers) <= 4
                        or not isinstance(rows, list) or not rows
                        or any(not isinstance(row, list) or len(row) != len(headers) for row in rows)
                        or any(not isinstance(cell, str) or not cell.strip()
                               for row in [headers, *rows] for cell in row)):
                    fail(f"chapters[{i}].sections[{j}] must have 2–4 headers and complete matching table rows")
            if kind == "prompt" and (not isinstance(section["label"], str) or not section["label"].strip() or not isinstance(section["lines"], int) or isinstance(section["lines"], bool) or not 1 <= section["lines"] <= 12):
                fail(f"chapters[{i}].sections[{j}].lines must be 1..12")
            if "epub_text" in section:
                label = f"chapters[{i}].sections[{j}]"
                parts = section["epub_text"]
                if kind != "paragraph" or not isinstance(parts, list) or not parts:
                    fail(f"{label}.epub_text must be a nonempty array on a paragraph")
                for part in parts:
                    if not isinstance(part, dict) or part.keys() - {"text", "target"} or not isinstance(part.get("text"), str) or not part["text"]:
                        fail(f"{label}.epub_text parts require nonempty text")
                    if "target" in part and (
                        not part["text"].strip() or not isinstance(part["target"], str)
                        or not re.fullmatch(r"chapter-[1-9][0-9]*/section-[1-9][0-9]*(/record-1)?", part["target"])
                    ):
                        fail(f"{label}.epub_text links require a label and an internal section or first record target")
            if kind in {"paragraph", "subheading"} and (not isinstance(section["text"], str) or not section["text"].strip()):
                fail(f"chapters[{i}].sections[{j}].text must be non-empty")
            if kind == "figure":
                if section["asset_id"] not in assets_by_id:
                    fail(f"chapters[{i}].sections[{j}].asset_id does not resolve in figures")
                if not isinstance(section["alt"], str) or not section["alt"].strip():
                    fail(f"chapters[{i}].sections[{j}].alt must be non-empty")
                if section["alt"].strip() != assets_by_id[section["asset_id"]]["alt"].strip():
                    fail(f"chapters[{i}].sections[{j}].alt must match its figure asset record")
                if section["placement"] not in {"inline", "half", "full", "spot", "bleed"}:
                    fail(f"chapters[{i}].sections[{j}].placement is unsupported")
                if not isinstance(section["width_pct"], (int, float)) or isinstance(section["width_pct"], bool) or not 0 < section["width_pct"] <= 100:
                    fail(f"chapters[{i}].sections[{j}].width_pct must be in (0, 100]")
                if section["placement"] == "bleed" and section["width_pct"] != 100:
                    fail(f"chapters[{i}].sections[{j}].bleed placement requires width_pct 100")
                if section["page_break"] not in {"before", "after", "avoid"} or section["crop"] not in {"center", "top", "bottom", "contain"} or section["ink"] not in {"auto", "colour", "1bit"}:
                    fail(f"chapters[{i}].sections[{j}] has invalid page_break, crop or ink mode")
                asset = assets_by_id[section["asset_id"]]
                trim_width = dpi_trim["width_in"] if section["placement"] == "bleed" else dpi_trim["width_in"] - 2 * dpi_trim["margin_in"]
                placement_factor = {"inline": 1.0, "half": 0.5, "full": 1.0, "spot": 0.25, "bleed": 1.0}[section["placement"]]
                placed_width = trim_width * min(placement_factor, section["width_pct"] / 100)
                effective_dpi = asset["_pixel_width"] / placed_width
                if effective_dpi + 1e-6 < min_dpi:
                    fail(f"chapters[{i}].sections[{j}] asset resolves to {effective_dpi:.1f} dpi at {section['placement']} size; gate is {min_dpi} dpi")
                if section["ink"] == "1bit":
                    coverage = image_ink_coverage(ROOT / asset["path"])
                    if coverage <= 0:
                        fail(f"chapters[{i}].sections[{j}] figure asset is blank (no visible ink)")
                    if coverage >= 100:
                        fail(f"chapters[{i}].sections[{j}] figure asset is solid black (100% ink coverage)")
                    if coverage > max_ink:
                        fail(f"chapters[{i}].sections[{j}] ink coverage {coverage:.1f}% exceeds declared {max_ink:.1f}% band")
            if kind in {"activity", "checklist", "exercise", "conversation", "record"} and (not isinstance(section.get("title"), str) or not section["title"].strip()):
                fail(f"chapters[{i}].sections[{j}].title must be non-empty")
            if kind in {"activity", "checklist"}:
                items = section["items"]
                if not isinstance(items, list) or not items or any(not isinstance(x, str) or not x.strip() for x in items):
                    fail(f"chapters[{i}].sections[{j}].items must contain non-empty strings")
                if kind == "activity":
                    key = section.get("key")
                    if key is not None:
                        if not isinstance(key, str) or key not in section["items"]:
                            fail(f"chapters[{i}].sections[{j}].key must match an item")
            if kind == "guided_card":
                instances = section["instances"]
                if not isinstance(instances, list) or not instances:
                    fail(f"chapters[{i}].sections[{j}].instances must be a non-empty array")
                for k, card in enumerate(instances, 1):
                    if not isinstance(card, dict) or not all(isinstance(card.get(key), str) and card[key].strip() for key in ("title", "prompt", "response_label")):
                        fail(f"chapters[{i}].sections[{j}].instances[{k}] needs title, prompt and response_label")
                    if not isinstance(card.get("lines"), int) or not 1 <= card["lines"] <= 12:
                        fail(f"chapters[{i}].sections[{j}].instances[{k}].lines must be 1..12")
                    checklist = card.get("checklist", [])
                    if not isinstance(checklist, list) or any(not isinstance(x, str) or not x.strip() for x in checklist):
                        fail(f"chapters[{i}].sections[{j}].instances[{k}].checklist must contain strings")
            if kind == "record":
                if not isinstance(section["repeat_count"], int) or not 1 <= section["repeat_count"] <= 100:
                    fail(f"chapters[{i}].sections[{j}].repeat_count must be 1..100")
                fields = section["fields"]
                if not isinstance(fields, list) or not fields:
                    fail(f"chapters[{i}].sections[{j}].fields must be a non-empty array")
                for k, field in enumerate(fields, 1):
                    if not isinstance(field, dict) or not isinstance(field.get("label"), str) or not field["label"].strip() or not isinstance(field.get("lines"), int) or not 1 <= field["lines"] <= 8:
                        fail(f"chapters[{i}].sections[{j}].fields[{k}] needs a label and 1..8 lines")
            if kind == "exercise":
                questions = section["questions"]
                if not isinstance(questions, list) or not questions:
                    fail(f"chapters[{i}].sections[{j}].questions must be a non-empty array")
                for k, question in enumerate(questions, 1):
                    if not isinstance(question, dict) or not all(isinstance(question.get(key), str) and question[key].strip() for key in ("id", "prompt")):
                        fail(f"chapters[{i}].sections[{j}].questions[{k}] needs id and prompt")
                    if question["id"] in exercise_ids:
                        fail(f"duplicate exercise question id: {question['id']}")
                    exercise_ids.add(question["id"])
                    if "lines" in question and (not isinstance(question["lines"], int) or not 1 <= question["lines"] <= 12):
                        fail(f"chapters[{i}].sections[{j}].questions[{k}].lines must be 1..12")
            if kind == "conversation":
                if not isinstance(section["scene"], str) or not section["scene"].strip() or not isinstance(section["turns"], list) or not section["turns"]:
                    fail(f"chapters[{i}].sections[{j}] needs scene and non-empty turns")
                if any(not isinstance(turn, dict) or not isinstance(turn.get("speaker"), str) or not turn["speaker"].strip() or not isinstance(turn.get("text"), str) or not turn["text"].strip() for turn in section["turns"]):
                    fail(f"chapters[{i}].sections[{j}].turns need speaker and text")
            refs = section.get("claim_refs", [])
            if not isinstance(refs, list) or any(ref not in claim_ids for ref in refs):
                fail(f"chapters[{i}].sections[{j}].claim_refs must refer to declared claims")
    answers = data.get("answer_key", [])
    if not isinstance(answers, list):
        fail("answer_key must be an array")
    answer_ids = set()
    for i, answer in enumerate(answers, 1):
        if not isinstance(answer, dict) or not all(isinstance(answer.get(key), str) and answer[key].strip() for key in ("question_id", "answer")):
            fail(f"answer_key[{i}] requires question_id and answer")
        if answer["question_id"] not in exercise_ids:
            fail(f"answer_key[{i}] refers to unknown exercise question {answer['question_id']}")
        if answer["question_id"] in answer_ids:
            fail(f"duplicate answer for question {answer['question_id']}")
        answer_ids.add(answer["question_id"])
    if answer_ids and answer_ids != exercise_ids:
        fail("answer_key must cover every exercise question exactly once")
    back_matter = data.get("back_matter", [])
    if not isinstance(back_matter, list):
        fail("back_matter must be an array")
    for i, item in enumerate(back_matter, 1):
        if not isinstance(item, dict) or not item.get("title") or not item.get("text"):
            fail(f"back_matter[{i}] needs title and text")
        validate_source_part(item, f"back_matter[{i}]", "back_matter")
        if "source_intent" in item and not isinstance(item["source_intent"], str):
            fail(f"back_matter[{i}].source_intent must be a string")
    if source_parts_by_position is not None and source_positions_seen != set(source_parts_by_position):
        fail("canonical source parts do not cover source_lineage.reading_order")
    for asset in figure_assets:
        asset.pop("_pixel_width", None)
        asset.pop("_pixel_height", None)
    return data


def esc(value: object) -> str:
    return html.escape(str(value), quote=True)


def layout_file(name: str) -> Path:
    """Resolve authored layout data before legacy renderer layouts."""
    if Path(name).name != name:
        fail(f"unknown layout {name!r}")
    if name == "default":
        return TEMPLATE_PATH
    for directory in ("layout", "layouts"):
        candidate = ROOT / directory / f"{name}.css"
        if candidate.is_file():
            return candidate
    fail(f"unknown layout {name!r}")


class PageTreeInspector(HTMLParser):
    """Reject nested physical sheets: a full-trim sheet cannot sit in a sheet."""
    def __init__(self) -> None:
        super().__init__()
        self.stack: list[str] = []
        self.page_depth = 0
        self.pages = 0
        self.nested_pages: list[int] = []

    def handle_starttag(self, tag: str, attrs: list[tuple[str, str | None]]) -> None:
        classes = dict(attrs).get("class", "") or ""
        is_page = tag == "article" and "page" in classes.split()
        if is_page:
            self.pages += 1
            if self.page_depth:
                self.nested_pages.append(self.pages)
            self.page_depth += 1
        if tag not in {"area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "param", "source", "track", "wbr"}:
            self.stack.append("page" if is_page else "other")

    def handle_endtag(self, tag: str) -> None:
        if not self.stack:
            return
        marker = self.stack.pop()
        if marker == "page":
            self.page_depth -= 1


def assert_paged_contract(document: str, css: str) -> dict:
    """Enforce the static conditions that make page collisions impossible."""
    thresholds = rule("html.paged_contract")["thresholds"]
    tree = PageTreeInspector()
    tree.feed(document)
    if tree.pages < thresholds["minimum_semantic_pages"]:
        fail("paged layout produced no semantic .page sheets")
    if len(tree.nested_pages) > thresholds["maximum_nested_semantic_pages"]:
        fail(f"paged layout contains nested .page sheets: {tree.nested_pages[:8]}")
    # These mechanisms allow content to paint outside its normal flow box and
    # can recreate the old page escape/overlap defect. Layout must stay in flow.
    forbidden = (
        (r"position\s*:\s*(?:absolute|fixed)", "position:absolute/fixed can escape the sheet flow"),
        (r"overflow(?:-[xy])?\s*:\s*(?:hidden|clip)", "clipping/hidden overflow can hide content"),
        (r"(?:^|[;{])\s*transform\s*:", "transforms can move content outside the layout flow"),
        (r"margin(?:-top|-bottom)?\s*:\s*-", "negative margins can make adjacent content collide"),
    )
    for pattern, label in forbidden:
        if re.search(pattern, css, re.I):
            fail(f"paged layout violates normal-flow contract: {label}")
    if not re.search(r"\.page\s*\{[^}]*break-after\s*:\s*page", css, re.I | re.S):
        fail("every .page sheet must end at a print page boundary")
    if not re.search(r"\.page\s*\{[^}]*page-break-inside\s*:\s*avoid[^}]*break-inside\s*:\s*avoid-page", css, re.I | re.S):
        fail("a semantic page must stay together across physical pages")
    if not re.search(r"\.page\s+section\s*,\s*\.page\s+figure\s*\{[^}]*page-break-inside\s*:\s*avoid[^}]*break-inside\s*:\s*avoid-page", css, re.I | re.S):
        fail("chapter sections and figures must stay together across physical pages")
    return {"semantic_pages": tree.pages, "nested_pages": 0, "normal_flow": True}


def render_section(section: dict, figure_assets: dict[str, dict] | None = None, source_id: str | None = None) -> str:
    kind = section["type"]
    source_attr = f' data-source-id="{esc(source_id)}"' if source_id else ""
    if kind == "figure":
        asset = (figure_assets or {}).get(section["asset_id"])
        if asset is None:
            fail(f"figure renderer cannot resolve asset {section['asset_id']!r}")
        width = float(section["width_pct"])
        classes = f"book-figure figure-{section['placement']} crop-{section['crop']} ink-{section['ink']}"
        before = " break-before:page;" if section["page_break"] == "before" else ""
        after = " break-after:page;" if section["page_break"] == "after" else ""
        avoid = " break-inside:avoid;" if section["page_break"] == "avoid" else ""
        style = f"width:{width:g}%;{before}{after}{avoid}"
        caption = f"<figcaption>{esc(section['caption'])}</figcaption>" if section["caption"].strip() else ""
        return f'<figure{source_attr} data-asset-id="{esc(section["asset_id"])}" class="{esc(classes)}" style="{esc(style)}"><img src="{esc(asset["path"])}" alt="{esc(section["alt"])}" />{caption}</figure>'
    if kind == "subheading":
        return f'<h3{source_attr} class="section-heading">{esc(section["text"])}</h3>'
    if kind == "paragraph":
        return f'<p{source_attr}>{esc(section["text"])}</p>'
    if kind == "table":
        headers = "".join(f'<th scope="col">{esc(cell)}</th>' for cell in section["headers"])
        rows = "".join(
            "<tr>" + "".join(f"<td>{esc(cell)}</td>" for cell in row) + "</tr>"
            for row in section["rows"]
        )
        return f'<table{source_attr} class="book-table"><thead><tr>{headers}</tr></thead><tbody>{rows}</tbody></table>'
    if kind == "prompt":
        count = section["lines"]
        lines = "".join('<div class="writing-line" aria-hidden="true"></div>' for _ in range(count))
        return f'<section{source_attr} class="prompt"><h3>{esc(section["label"])}</h3>{lines}</section>'
    if kind == "checklist":
        items = "".join(f'<li><span class="box" aria-hidden="true"></span>{esc(x)}</li>' for x in section["items"])
        return f'<section{source_attr} class="activity"><h3>{esc(section["title"])}</h3><ul class="checklist">{items}</ul></section>'
    if kind == "activity":
        items = "".join(f'<li>{esc(x)}<div class="response-line"></div></li>' for x in section["items"])
        return f'<section{source_attr} class="activity"><h3>{esc(section["title"])}</h3><p>{esc(section["instructions"])}</p><ol class="activity-items">{items}</ol></section>'
    if kind == "guided_card":
        cards = []
        for card_index, card in enumerate(section["instances"], 1):
            checks = "".join(f'<li><span class="box" aria-hidden="true"></span>{esc(x)}</li>' for x in card.get("checklist", []))
            lines = "".join('<div class="writing-line" aria-hidden="true"></div>' for _ in range(card["lines"]))
            checklist_html = f'<ul class="checklist">{checks}</ul>' if checks else ""
            card_source_attr = f' data-source-id="{esc(source_id)}/card-{card_index}"' if source_id else ""
            cards.append(f'<article{card_source_attr} class="page guided-card"><p class="eyebrow">{esc(card["title"])}</p><p class="card-prompt">{esc(card["prompt"])}</p>{checklist_html}<h3>{esc(card["response_label"])}</h3>{lines}</article>')
        return "".join(cards)
    if kind == "record":
        pages = []
        for n in range(1, section["repeat_count"] + 1):
            field_html = []
            for field in section["fields"]:
                lines = "".join('<div class="writing-line" aria-hidden="true"></div>' for _ in range(field["lines"]))
                field_html.append(f'<div class="record-field"><h3>{esc(field["label"])}</h3>{lines}</div>')
            fields = "".join(field_html)
            page_source_attr = f' data-source-id="{esc(source_id)}/record-{n}"' if source_id else ""
            pages.append(f'<article{page_source_attr} class="page record"><p class="eyebrow">{esc(section["title"])} · {n:02d}</p>{fields}</article>')
        return "".join(pages)
    if kind == "exercise":
        question_html = []
        for question in section["questions"]:
            lines = "".join('<div class="writing-line" aria-hidden="true"></div>' for _ in range(question.get("lines", 1)))
            question_id = esc(question["id"])
            question_html.append(f'<li id="exercise-{question_id}"><span class="question-id">{question_id}</span> <span class="exercise-prompt" style="white-space:pre-line">{esc(question["prompt"])}</span> <a class="answer-shortcut" href="#answer-{question_id}">Check answer</a>{lines}</li>')
        questions = "".join(question_html)
        return f'<section{source_attr} class="exercise"><h3>{esc(section["title"])}</h3><p>{esc(section["instructions"])}</p><ol class="exercise-questions">{questions}</ol></section>'
    turns = "".join(f'<p class="turn"><strong>{esc(turn["speaker"])}:</strong> {esc(turn["text"])}</p>' for turn in section["turns"])
    return f'<section{source_attr} class="conversation"><h3>{esc(section["title"])}</h3><p class="scene">{esc(section["scene"])}</p>{turns}</section>'


def render_answer_key(answers: list[dict]) -> str:
    if not answers:
        return ""
    rendered = []
    for answer in answers:
        explanation = f'<p>{esc(answer["explanation"])}</p>' if answer.get("explanation") else ""
        question_id = esc(answer["question_id"])
        rendered.append(f'<li id="answer-{question_id}"><strong>{question_id}.</strong> {esc(answer["answer"])}{explanation} <a class="exercise-shortcut" href="#exercise-{question_id}">Return to exercise</a></li>')
    rows = "".join(rendered)
    return f'<article class="page answer-key" id="answer-key"><p class="eyebrow">CHECK YOUR WORK</p><h1>Answer key</h1><ol>{rows}</ol></article>'


def render_sources(claims: list[dict]) -> str:
    if not claims:
        return ""
    rows = []
    for claim in claims:
        sources = "".join(f'<li><a href="{esc(source["url"])}">{esc(source["title"])}</a> (accessed {esc(source["accessed"])})</li>' for source in claim["sources"])
        rows.append(f'<li id="claim-{esc(claim["id"])}"><strong>{esc(claim["id"])}:</strong> {esc(claim["text"])}<ul>{sources}</ul></li>')
    return '<article class="page sources"><p class="eyebrow">TRACEABLE FACTS</p><h1>Notes and sources</h1><ol>' + "".join(rows) + '</ol></article>'


def render_matter(items: list[dict], kind: str) -> str:
    rendered = []
    for index, item in enumerate(items, 1):
        identity = ""
        if "source_id" in item:
            identity = (
                f' data-source-origin-id="{esc(item["source_id"])}"'
                f' data-source-origin-candidate-id="{esc(item["source_candidate_id"])}"'
                f' data-source-origin-position="{item["source_position"]}"'
            )
        rendered.append(
            f'<article class="page {kind}" data-source-id="{kind}-{index}"{identity}>'
            f'<h1>{esc(item["title"])}</h1><p>{esc(item["text"])}</p></article>'
        )
    return "".join(rendered)


def format_trim(name: str, source: dict) -> dict:
    if name == "source":
        return {**source["trim"], "body_pt": 11, "leading": 1.48, "heading_pt": 28, "writing_line_in": 0.32}
    formats = json.loads((ROOT / "formats.json").read_text(encoding="utf-8"))["formats"]
    if name not in formats:
        fail(f"unknown format {name!r}; choose source or one of: {', '.join(sorted(formats))}")
    return dict(formats[name])


def validate_trim_override(trim: object) -> dict:
    """Validate the complete trim.json contract emitted by Book Studio."""
    keys = {"width_in", "height_in", "margin_in", "body_pt", "leading", "heading_pt", "writing_line_in"}
    if not isinstance(trim, dict) or set(trim) != keys:
        fail("trim override must contain exactly: " + ", ".join(sorted(keys)))
    for key, value in trim.items():
        if isinstance(value, bool) or not isinstance(value, (int, float)) or not math.isfinite(value):
            fail(f"trim override {key} must be a finite number")
    if not 3 <= trim["width_in"] <= 12 or not 3 <= trim["height_in"] <= 12:
        fail("trim override width_in and height_in must be between 3 and 12 inches")
    if trim["margin_in"] <= 0 or trim["margin_in"] * 2 >= min(trim["width_in"], trim["height_in"]):
        fail("trim override margin leaves no printable area")
    if not 6 <= trim["body_pt"] <= 36 or not 6 <= trim["heading_pt"] <= 48:
        fail("trim override body_pt and heading_pt are outside supported print ranges")
    if not 1 <= trim["leading"] <= 2:
        fail("trim override leading must be between 1 and 2")
    if not 0 < trim["writing_line_in"] <= 1:
        fail("trim override writing_line_in must be greater than 0 and at most 1 inch")
    # Preserve integer-vs-float spelling because the Studio and canonical
    # renderer both substitute values directly into the shared CSS template.
    return dict(trim)


def validate_customization(config: object) -> dict:
    """Validate the versioned style contract used by both preview and export."""
    config = resolve_customization_preset(config)
    if not isinstance(config, dict) or config.get("schema_version") != 1:
        fail("customization must be an object with schema_version 1")
    if not isinstance(config.get("id"), str) or not re.fullmatch(r"[a-z0-9][a-z0-9-]{0,47}", config["id"]):
        fail("customization.id must be a lowercase stable identifier")
    if not isinstance(config.get("revision"), int) or isinstance(config["revision"], bool) or config["revision"] < 1:
        fail("customization.revision must be a positive integer")
    style = config.get("style")
    if not isinstance(style, dict):
        fail("customization.style must be an object")
    if "font_family" in style:
        fail("customization.style.font_family is retired; choose a reading_level preset")
    if style.get("reading_level") not in _type_preset_registry():
        fail(f"customization.style.reading_level must name a registered type preset: {style.get('reading_level')}")
    if "template_id" in style:
        try:
            from book_interiors import template_ids
            allowed_templates = set(template_ids())
        except ValueError as exc:
            fail(f"customization.style.template_id unavailable: {exc}")
        if style["template_id"] not in allowed_templates:
            fail(f"customization.style.template_id must name a registered book type template: {style.get('template_id')}")
    if not isinstance(style.get("design_id", "default"), str) or not re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9-]{0,63}", style.get("design_id", "default")):
        fail("customization.style.design_id must be a safe stable id")
    if style.get("ornament", "plain") not in {"plain", "decorated"}:
        fail("customization.style.ornament must be plain or decorated")
    if style.get("ink_mode", "standard") not in {"standard", "low_ink"}:
        fail("customization.style.ink_mode must be standard or low_ink")
    for key in ("accent", "paper"):
        if not isinstance(style.get(key), str) or not re.fullmatch(r"#[0-9a-fA-F]{6}", style[key]):
            fail(f"customization.style.{key} must be a six-digit hex color")
    cover = config.get("cover")
    if not isinstance(cover, dict) or not isinstance(cover.get("family"), str) or not cover["family"].strip():
        fail("customization.cover.family must be a stable non-empty id")
    if not isinstance(cover.get("composition"), str) or not cover["composition"].strip():
        fail("customization.cover.composition must be a stable non-empty id")
    if not isinstance(cover.get("palette"), dict) or not isinstance(cover.get("type_pairing"), dict):
        fail("customization.cover requires palette and type_pairing objects")
    if not all(isinstance(cover["type_pairing"].get(k), str) and cover["type_pairing"][k].strip() for k in ("display", "body")):
        fail("customization.cover.type_pairing requires display and body font names")
    if not isinstance(cover.get("grid"), dict) or not isinstance(cover.get("variants"), dict):
        fail("customization.cover requires grid and variants objects")
    if cover.get("art_asset") is not None and not isinstance(cover["art_asset"], str):
        fail("customization.cover.art_asset must be a path/id or null")
    return config


def _type_preset_rows() -> list[dict]:
    presets_path = ROOT / "data" / "type-presets.json"
    try:
        document = json.loads(presets_path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as exc:
        fail(f"book_type_registry_unavailable: {exc}")
    rows = document.get("presets") if isinstance(document, dict) else None
    if not isinstance(document, dict) or document.get("schema_version") != 1 or not isinstance(rows, list):
        fail("book_type_registry_schema_unsupported")
    return rows


def _type_preset_registry() -> dict[str, dict]:
    """Load the data-owned reading-level presets and reject ambiguous IDs."""
    presets: dict[str, dict] = {}
    for row in _type_preset_rows():
        reading_level = row.get("reading_level") if isinstance(row, dict) else None
        if not isinstance(reading_level, str) or not reading_level or reading_level in presets:
            fail("book_type_registry_invalid: reading levels must be unique non-empty IDs")
        presets[reading_level] = row
    return presets


def resolve_type_preset(reading_level: str) -> tuple[dict, dict[str, dict]]:
    """Resolve renderer-local reading rules through the shared licensed registry."""
    presets = _type_preset_registry()
    manifest_path = DESIGN_FONTS / "fonts" / "manifest.json"
    try:
        manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as exc:
        fail(f"book_type_registry_unavailable: {exc}")
    if manifest.get("schema_version") != 1:
        fail("book_type_registry_schema_unsupported")
    preset = presets.get(reading_level)
    if preset is None:
        matches = [row for row in _type_preset_rows() if row.get("template_id") == reading_level]
        preferred = [row for row in matches if row.get("reading_level") not in {"picture-book", "early-reader", "middle-grade", "adult-trade", "workbook", "large-print"}]
        preset = (preferred or matches or [None])[0]
    if preset is None:
        fail(f"book_type_preset_unknown: {reading_level}")
    fonts = {item.get("id"): item for item in manifest.get("fonts", [])}
    selected = {}
    for role in ("body", "display"):
        font_id = preset.get(f"{role}_font_id")
        font = fonts.get(font_id)
        if not font or role not in font.get("roles", []):
            fail(f"book_type_font_unavailable: role={role} id={font_id}")
        try:
            license_path = DESIGN_FONTS / font["license_file"]
            font_path = DESIGN_FONTS / font["file"]
            license_text = license_path.read_text(encoding="utf-8").strip()
            if not license_text:
                fail(f"book_type_font_license_missing: {font_id}")
            data = font_path.read_bytes()
        except (KeyError, OSError) as exc:
            fail(f"book_type_font_file_missing: {font_id}: {exc}")
        actual = hashlib.sha256(data).hexdigest()
        if actual != font.get("sha256"):
            fail(f"book_type_font_sha256_mismatch: {font_id}")
        selected[role] = {**font, "bytes": data, "license_text": license_text}
    return preset, selected


def embedded_font_css(fonts: dict[str, dict]) -> str:
    """Make the HTML self-contained so print output cannot silently substitute fonts."""
    rules = []
    for role in ("body", "display"):
        font = fonts[role]
        encoded = base64.b64encode(font["bytes"]).decode("ascii")
        family = json.dumps(font["family"])
        license_text = font["license_text"].replace("*/", "* /")
        weight = "400 700" if font["id"] in {"archivo", "literata"} else "400"
        rules.append(
            f'/* {license_text} */\n@font-face{{font-family:{family};src:url(data:font/ttf;base64,{encoded}) format("truetype");'
            f'font-style:normal;font-weight:{weight};font-display:block}}'
        )
    return "\n".join(rules)


def build(data: dict, trim_override: dict | None = None, layout: str = "default", customization: dict | None = None, print_layout_plan: dict | None = None) -> str:
    trim = trim_override or format_trim("source", data)
    validate(data, trim_override=trim)
    if print_layout_plan is None:
        print_layout_plan = (data.get("print") or {}).get("pagination")
    resolved_print_layout = resolve_layout_request(trim.get("profile_id", ""), print_layout_plan) if print_layout_plan is not None else None
    layout_path = layout_file(layout)
    css = layout_path.read_text(encoding="utf-8")
    config_for_layout = validate_customization(customization or {"schema_version": 1, "id": "default", "revision": 1, "style": {"reading_level": "large-print", "accent": "#49637a", "paper": "#ffffff", "design_id": "default", "ornament": "plain", "ink_mode": "standard"}, "cover": {"family": "unassigned", "composition": "unassigned", "palette": {}, "type_pairing": {"display": "Archivo", "body": "Literata"}, "grid": {}, "art_asset": None, "variants": {}}})
    type_preset, type_fonts = resolve_type_preset(config_for_layout["style"].get("template_id") or config_for_layout["style"]["reading_level"])
    body_family = json.dumps(type_fonts["body"]["family"])
    display_family = json.dumps(type_fonts["display"]["family"])
    design_id = config_for_layout["style"].get("design_id", "default")
    for token, value in (("trim_width", trim["width_in"]), ("trim_height", trim["height_in"]), ("trim_margin", trim["margin_in"]), ("body_pt", type_preset["body_pt"]), ("leading", type_preset["leading"]), ("heading_pt", type_preset["heading_pt"]), ("writing_line_in", trim["writing_line_in"])):
        css = css.replace("{{" + token + "}}", str(value))
    customization = config_for_layout
    style = customization["style"]
    css = css.replace("{{font_family}}", "var(--book-body-font)")
    css = css.replace("{{accent}}", style["accent"])
    css = css.replace("{{paper}}", style["paper"])
    css += "\n" + render_look_stylesheet(design_id, style, type_fonts)
    if "{{" in css or "}}" in css:
        fail("layout contains an unresolved parameter")
    if resolved_print_layout:
        css += "\n" + page_margin_css(resolved_print_layout, trim["margin_in"])
        css += "\n.intentional-blank { break-before: page; height: 1pt; }"
    css += "\n" + embedded_font_css(type_fonts) + f"""
  body {{ font-family: var(--book-body-font); text-align: start; }}
  .page {{ font-family: var(--book-body-font); font-size: {type_preset['body_pt']}pt; line-height: {type_preset['leading']}; text-align: {type_preset['text_align']}; }}
  .page p, .page li {{ max-width: {type_preset['line_measure_ch']}ch; }}
  .page h1, .page h2, .page h3, .title-page {{ font-family: var(--book-display-font); }}
"""
    chapters = data["chapters"]
    if any(section["type"] == "table" for chapter in chapters for section in chapter["sections"]):
        css += """
.book-table { width: 100%; border-collapse: collapse; table-layout: fixed; margin: 0 0 1em; }
.book-table th, .book-table td { border: .75pt solid #66727a; padding: .45em; text-align: start; vertical-align: top; overflow-wrap: anywhere; }
.book-table th { font-weight: bold; }
.book-table tr { break-inside: avoid; }
"""
    figure_assets = {asset["id"]: asset for asset in data.get("figures", [])}
    toc = "".join(f'<li><a href="#chapter-{i}">{esc(ch["title"])}</a></li>' for i, ch in enumerate(chapters, 1))
    bodies = []
    for i, chapter in enumerate(chapters, 1):
        # A sheet is a sibling of other sheets, never a child with a second
        # full-trim width inside an already padded sheet. Preserve section order
        # and the single chapter anchor across standalone cards/record pages.
        pending = [f'<p class="eyebrow">CHAPTER {i:02d}</p><h2>{esc(chapter["title"])}</h2>']
        first_sheet = True

        def flush_sheet() -> None:
            nonlocal first_sheet
            if not pending:
                return
            anchor = f' id="chapter-{i}"' if first_sheet else ""
            origin_attrs = ""
            if "source_id" in chapter:
                origin_attrs = (
                    f' data-source-origin-id="{esc(chapter["source_id"])}"'
                    f' data-source-origin-candidate-id="{esc(chapter["source_candidate_id"])}"'
                    f' data-source-origin-position="{chapter["source_position"]}"'
                )
            continuation = "" if first_sheet else " chapter-continuation"
            bodies.append(f'<article class="page chapter{continuation}"{anchor}{origin_attrs}>{"".join(pending)}</article>')
            pending.clear()
            first_sheet = False

        for section_index, section in enumerate(chapter["sections"], 1):
            rendered = render_section(section, figure_assets, f"chapter-{i}/section-{section_index}")
            refs = section.get("claim_refs", [])
            citation = (" <sup class=\"claim-ref\">" + ", ".join(f'<a href=\"#claim-{esc(ref)}\">{esc(ref)}</a>' for ref in refs) + "</sup>") if refs else ""
            if section["type"] in ("guided_card", "record"):
                flush_sheet()
                bodies.append(rendered)
                if citation:
                    pending.append(citation)
            else:
                pending.append(rendered + citation)
        flush_sheet()
    front = render_matter(data.get("front_matter", []), "front_matter")
    back = render_matter(data.get("back_matter", []), "back_matter")
    ornament_class = customization["style"].get("ornament", "plain")
    ink_class = "low-ink" if customization["style"].get("ink_mode", "standard") == "low_ink" else "standard-ink"
    look_classes = [f"look-feature-{feature}" for feature in look_features(design_id)]
    state_classes = " ".join((f"interior-style-{design_id}", ornament_class, ink_class, *look_classes))
    proof_title = data.get("title_page_style", "proof") == "proof"
    title_label = '<p class="eyebrow">PRIVATE EDITION</p>' if proof_title else ""
    title_promise = f'<p class="promise">{esc(data["reader_promise"])}</p>' if proof_title else ""
    contents_sheet = "" if layout == "picture-book" else f'<article class="page contents"><p class="eyebrow">INSIDE</p><h1>Contents</h1><ol>{toc}</ol></article>'
    blank_pages = "" if not resolved_print_layout else "".join(
        '<article class="page intentional-blank" aria-label="Intentionally blank page"></article>'
        for _ in range(resolved_print_layout["blank_pages"]["append"])
    )
    document = f'''<!doctype html><html lang="{esc(data['language'])}"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>{esc(data['title'])}</title><style>{css}</style></head><body class="{esc(state_classes)}">
    <article class="page title-page">{title_label}<h1>{esc(data['title'])}</h1><p class="subtitle">{esc(data['subtitle'])}</p>{title_promise}</article>
    {front}{contents_sheet}
    {''.join(bodies)}{render_answer_key(data.get('answer_key', []))}{render_sources(data.get('claims', []))}{back}{blank_pages}</body></html>'''
    assert_paged_contract(document, css)
    return document


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("source", type=Path)
    parser.add_argument("--html", type=Path, required=True)
    parser.add_argument("--format", default="source")
    parser.add_argument("--layout", default="default")
    parser.add_argument("--customization", type=Path, help="versioned JSON style used identically by preview and export")
    args = parser.parse_args()
    try:
        data = validate(json.loads(args.source.read_text(encoding="utf-8")))
        trim = format_trim(args.format, data)
        if trim["margin_in"] * 2 >= min(trim["width_in"], trim["height_in"]):
            fail("format margins leave no printable area")
        customization = validate_customization(json.loads(args.customization.read_text(encoding="utf-8"))) if args.customization else None
        output = build(data, trim_override=trim, layout=args.layout, customization=customization)
        args.html.parent.mkdir(parents=True, exist_ok=True)
        args.html.write_text(output, encoding="utf-8")
    except (OSError, json.JSONDecodeError, ValueError) as exc:
        print(f"build failed: {exc}", file=sys.stderr)
        return 2
    print(f"validated {len(data['chapters'])} chapters; wrote {args.html}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
