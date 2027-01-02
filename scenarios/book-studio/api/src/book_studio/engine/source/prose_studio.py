#!/usr/bin/env python3
"""Map strict Prose Studio manuscript-source/v1 exports into the canonical book schema.

This boundary validates committed reading order, evidence limits, asset custody,
and generation provenance. It does not author text, infer missing metadata, or
certify downstream layout or print output.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import math
from pathlib import Path
import re
import sys
from typing import Any

sys.dont_write_bytecode = True

ENGINE = Path(__file__).resolve().parents[1]
if str(ENGINE) not in sys.path:
    sys.path.insert(0, str(ENGINE))

from build_interior import ROOT, validate
from book_interiors import template_ids


ADAPTER_VERSION = 2
ADAPTER_INPUT_SCHEMA = "prose-studio-to-nb9/v1"
SAFE_SOURCE_ID = re.compile(r"^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$")
SHA256 = re.compile(r"^[a-f0-9]{64}$")


class AdapterError(ValueError):
    """The upstream export or explicit custody input violates the contract."""


def _reject_constant(value: str) -> None:
    raise AdapterError(f"non-standard JSON numeric constant is unsupported: {value}")


def _unique_object(pairs: list[tuple[str, Any]]) -> dict[str, Any]:
    out: dict[str, Any] = {}
    for key, value in pairs:
        if key in out:
            raise AdapterError(f"duplicate JSON field is unsupported: {key}")
        out[key] = value
    return out


def _load_json(raw: bytes, label: str) -> Any:
    try:
        return json.loads(raw, object_pairs_hook=_unique_object, parse_constant=_reject_constant)
    except (UnicodeDecodeError, json.JSONDecodeError) as exc:
        raise AdapterError(f"{label} is not valid UTF-8 JSON: {exc}") from exc


def _object(value: Any, label: str, required: set[str], optional: set[str] = frozenset()) -> dict[str, Any]:
    if not isinstance(value, dict):
        raise AdapterError(f"{label} must be an object")
    missing = required - value.keys()
    unknown = value.keys() - required - optional
    if missing:
        raise AdapterError(f"{label} is missing required fields: {', '.join(sorted(missing))}")
    if unknown:
        raise AdapterError(f"{label} has unsupported fields: {', '.join(sorted(unknown))}")
    return value


def _text(value: Any, label: str, *, allow_blank: bool = False) -> str:
    if not isinstance(value, str):
        raise AdapterError(f"{label} must be a string")
    if not allow_blank and not value.strip():
        raise AdapterError(f"{label} must be non-empty")
    for char in value:
        code = ord(char)
        if 0xD800 <= code <= 0xDFFF or (code < 0x20 and char not in "\t\n\r"):
            raise AdapterError(f"{label} contains malformed control text")
    return value


def _text_array(value: Any, label: str) -> list[str]:
    if not isinstance(value, list):
        raise AdapterError(f"{label} must be an array")
    return [_text(item, f"{label}[{index}]", allow_blank=False) for index, item in enumerate(value)]


def _sha256(raw: bytes) -> str:
    return hashlib.sha256(raw).hexdigest()


def _validate_generation_runs(metadata: dict[str, Any]) -> list[dict[str, str]]:
    generated = metadata["generated_with_ai"]
    if not isinstance(generated, bool):
        raise AdapterError("production_metadata.generated_with_ai must be a boolean")
    raw_runs = metadata.get("generation_runs", [])
    if not isinstance(raw_runs, list):
        raise AdapterError("production_metadata.generation_runs must be an array")
    if generated and not raw_runs:
        raise AdapterError("AI-generated manuscript requires at least one complete generation run")
    if not generated and raw_runs:
        raise AdapterError("generation_runs are unsupported when generated_with_ai is false")
    runs = []
    for index, raw in enumerate(raw_runs):
        run = _object(raw, f"production_metadata.generation_runs[{index}]", {"date", "model", "prompt_sha256", "output_sha256"})
        for key in ("date", "model"):
            _text(run[key], f"production_metadata.generation_runs[{index}].{key}")
        for key in ("prompt_sha256", "output_sha256"):
            if not isinstance(run[key], str) or not SHA256.fullmatch(run[key]):
                raise AdapterError(f"production_metadata.generation_runs[{index}].{key} must be lowercase SHA-256")
        runs.append({key: run[key] for key in ("date", "model", "prompt_sha256", "output_sha256")})
    return runs


def _validate_evidence_boundary(value: Any) -> dict[str, Any]:
    boundary = _object(value, "brief.evidence_boundary", set(), {"approved_facts", "unknown_details"})
    facts = boundary.get("approved_facts", [])
    unknown = boundary.get("unknown_details", [])
    if not isinstance(facts, list):
        raise AdapterError("brief.evidence_boundary.approved_facts must be an array")
    if not isinstance(unknown, list):
        raise AdapterError("brief.evidence_boundary.unknown_details must be an array")
    for index, fact in enumerate(facts):
        exact = _text(fact, f"brief.evidence_boundary.approved_facts[{index}]")
        if exact != exact.strip():
            raise AdapterError(f"brief.evidence_boundary.approved_facts[{index}] must not have surrounding whitespace")
    allowed_unknown = {"time", "location", "source_identity"}
    seen = set()
    for index, detail in enumerate(unknown):
        if detail not in allowed_unknown:
            raise AdapterError(f"brief.evidence_boundary.unknown_details[{index}] must be one of time, location, source_identity")
        if detail in seen:
            raise AdapterError(f"brief.evidence_boundary.unknown_details contains duplicate value: {detail}")
        seen.add(detail)
    # Preserve the exact upstream shape, including omitted versus empty arrays.
    return boundary


def _validate_asset_inputs(source_refs: list[str], adapter_input: Any) -> list[dict[str, str]]:
    data = _object(adapter_input, "adapter_input", {"schema_version", "external_assets"})
    if data["schema_version"] != ADAPTER_INPUT_SCHEMA:
        raise AdapterError(f"adapter_input.schema_version must be {ADAPTER_INPUT_SCHEMA!r}")
    if not isinstance(data["external_assets"], list):
        raise AdapterError("adapter_input.external_assets must be an array")
    assets: dict[str, dict[str, str]] = {}
    for index, raw in enumerate(data["external_assets"]):
        asset = _object(raw, f"adapter_input.external_assets[{index}]", {"id", "origin", "license_or_permission", "use"}, {"sha256"})
        asset_id = _text(asset["id"], f"adapter_input.external_assets[{index}].id")
        if not SAFE_SOURCE_ID.fullmatch(asset_id):
            raise AdapterError(f"external asset id {asset_id!r} is not a safe identifier; paths and URIs are not accepted")
        if asset_id in assets:
            raise AdapterError(f"duplicate external asset provenance id: {asset_id}")
        for key in ("origin", "license_or_permission", "use"):
            _text(asset[key], f"adapter_input.external_assets[{index}].{key}")
        normalized = {key: asset[key] for key in ("id", "origin", "license_or_permission", "use")}
        if "sha256" in asset:
            if not isinstance(asset["sha256"], str) or not SHA256.fullmatch(asset["sha256"]):
                raise AdapterError(f"adapter_input.external_assets[{index}].sha256 must be lowercase SHA-256")
            normalized["sha256"] = asset["sha256"]
        assets[asset_id] = normalized
    expected = set(source_refs)
    actual = set(assets)
    if expected != actual:
        missing = sorted(expected - actual)
        unreferenced = sorted(actual - expected)
        parts = []
        if missing:
            parts.append("missing provenance for refs: " + ", ".join(missing))
        if unreferenced:
            parts.append("unreferenced provenance records: " + ", ".join(unreferenced))
        raise AdapterError("external asset custody does not match Prose refs (" + "; ".join(parts) + ")")
    return [assets[asset_id] for asset_id in source_refs]


def _source_part(raw: Any, *, kind: str, position: int, label: str) -> dict[str, Any]:
    part = _object(raw, label, {"id", "candidate_id", "kind", "title", "text"}, {"intent", "position"})
    part_id = _text(part["id"], f"{label}.id")
    candidate_id = _text(part["candidate_id"], f"{label}.candidate_id")
    for field, value in (("id", part_id), ("candidate_id", candidate_id)):
        if not SAFE_SOURCE_ID.fullmatch(value):
            raise AdapterError(f"{label}.{field} is not a safe source identifier; paths and URIs are not accepted")
    if part["kind"] != kind:
        raise AdapterError(f"{label}.kind must be {kind!r}; got {part['kind']!r}")
    title = _text(part["title"], f"{label}.title")
    text = _text(part["text"], f"{label}.text")
    # ProtoJSON omits the default int32 value for the first part.
    declared_position = part.get("position", 0)
    if type(declared_position) is not int or declared_position != position:
        raise AdapterError(f"{label}.position must be {position} to preserve reading order")
    out = {"id": part_id, "candidate_id": candidate_id, "kind": kind, "title": title, "text": text, "position": position}
    if "intent" in part:
        out["intent"] = _text(part["intent"], f"{label}.intent", allow_blank=True)
    return out


def manuscript_from_export(value: Any) -> Any:
    """Unwrap the exact ExportBookSource response or accept a bare manuscript."""
    if isinstance(value, dict) and "source" in value:
        return _object(value, "ExportBookSource response", {"source"})["source"]
    return value


def _chapter_sections(text: str) -> list[dict[str, Any]]:
    """Project complete pipe tables while retaining the original chapter text."""
    sections = []
    prose = []
    fence = None
    for block in re.split(r"(\r?\n[^\S\r\n]*\r?\n)", text):
        lines = block.splitlines()
        table = None
        if fence is None and len(lines) >= 3 and all(
            line.startswith("|") and line.endswith("|") and r"\|" not in line for line in lines
        ):
            headers, separators, *rows = [
                [cell.strip() for cell in line[1:-1].split("|")] for line in lines
            ]
            if (2 <= len(headers) <= 4 and all(headers)
                    and len(separators) == len(headers)
                    and all(re.fullmatch(r"-{3,}", cell) for cell in separators)
                    and all(len(row) == len(headers) and all(row) for row in rows)):
                table = {"type": "table", "headers": headers, "rows": rows}
        if table is not None:
            preceding = "".join(prose).strip()
            if preceding:
                sections.append({"type": "paragraph", "text": preceding})
            sections.append(table)
            prose.clear()
            continue
        prose.append(block)
        for line in lines:
            marker = re.match(r"^ {0,3}(`{3,}|~{3,})(.*)$", line)
            if not marker:
                continue
            delimiter, suffix = marker.groups()
            if fence is None:
                fence = delimiter
            elif delimiter[0] == fence[0] and len(delimiter) >= len(fence) and not suffix.strip():
                fence = None
    if not sections:
        return [{"type": "paragraph", "text": text}]
    following = "".join(prose).strip()
    if following:
        sections.append({"type": "paragraph", "text": following})
    return sections


def adapt(source: Any, adapter_input: Any, *, source_sha256: str, adapter_input_sha256: str) -> dict[str, Any]:
    """Map exact manuscript-source/v1 data; preserve committed text and source identities."""
    top = _object(
        source,
        "manuscript_source",
        {"schema_version", "source_kind", "title", "brief", "chapters", "reading_order", "plain_text", "production_metadata"},
        {"front_matter", "back_matter", "front_matter_intent", "back_matter_intent"},
    )
    if top["schema_version"] != "manuscript-source/v1" or top["source_kind"] != "prose-studio":
        raise AdapterError("source must be Prose Studio manuscript-source/v1")
    title = _text(top["title"], "manuscript_source.title")
    brief = _object(
        top["brief"],
        "manuscript_source.brief",
        {"schema_version", "title", "creative_direction", "audience", "reader_promise", "structure", "chapter_intent", "production_metadata"},
        {"front_matter_intent", "back_matter_intent", "additional_direction", "evidence_boundary", "book_type", "template_id"},
    )
    if brief["schema_version"] != "book-brief/v1":
        raise AdapterError("brief.schema_version must be book-brief/v1")
    for key in ("title", "creative_direction", "audience", "reader_promise", "structure"):
        _text(brief[key], f"brief.{key}")
    if brief["title"] != title:
        raise AdapterError("manuscript_source.title must equal brief.title")
    if "additional_direction" in brief:
        _text(brief["additional_direction"], "brief.additional_direction", allow_blank=True)
    allowed_templates = set(template_ids())
    for field in ("book_type", "template_id"):
        if field in brief:
            value = _text(brief[field], f"brief.{field}")
            if value not in allowed_templates:
                raise AdapterError(f"brief.{field} must name a shared book-interiors template")
    if brief.get("book_type") and brief.get("template_id") and brief["book_type"] != brief["template_id"]:
        raise AdapterError("brief.book_type and brief.template_id must name the same template")
    evidence_boundary = _validate_evidence_boundary(brief["evidence_boundary"]) if "evidence_boundary" in brief else None
    chapter_intent = _text_array(brief["chapter_intent"], "brief.chapter_intent")
    brief_front = _text_array(brief.get("front_matter_intent", []), "brief.front_matter_intent")
    brief_back = _text_array(brief.get("back_matter_intent", []), "brief.back_matter_intent")
    source_front_intent = _text_array(top.get("front_matter_intent", []), "front_matter_intent")
    source_back_intent = _text_array(top.get("back_matter_intent", []), "back_matter_intent")
    if source_front_intent != brief_front or source_back_intent != brief_back:
        raise AdapterError("top-level matter intents must exactly match the source brief")

    metadata_required = {"subtitle", "language", "trim_width_in", "trim_height_in", "margin_in", "content_origin", "generated_with_ai"}
    # ProtoJSON omits the default false bool. Compare normalized declarations so
    # an omitted value can never override an explicit true in the other copy.
    def normalize_metadata(raw, label):
        fields = _object(raw, label, metadata_required - {"generated_with_ai"},
                         {"generated_with_ai", "external_asset_refs", "generation_runs"})
        return {"generated_with_ai": False, **fields}

    metadata = normalize_metadata(top["production_metadata"], "production_metadata")
    brief_metadata = normalize_metadata(brief["production_metadata"], "brief.production_metadata")
    base_metadata_fields = metadata_required
    if any(metadata[key] != brief_metadata[key] for key in base_metadata_fields):
        raise AdapterError("top-level production_metadata core fields must exactly match brief.production_metadata")
    if metadata.get("external_asset_refs", []) != brief_metadata.get("external_asset_refs", []):
        raise AdapterError("top-level external_asset_refs must exactly match brief.production_metadata")
    brief_runs = brief_metadata.get("generation_runs", [])
    source_runs = metadata.get("generation_runs", [])
    if not isinstance(brief_runs, list) or not isinstance(source_runs, list) or source_runs[:len(brief_runs)] != brief_runs:
        raise AdapterError("top-level generation_runs must retain the brief runs before export-collected runs")
    subtitle = _text(metadata["subtitle"], "production_metadata.subtitle")
    language = _text(metadata["language"], "production_metadata.language")
    content_origin = _text(metadata["content_origin"], "production_metadata.content_origin")
    trim_values = {}
    for source_key, target_key in (("trim_width_in", "width_in"), ("trim_height_in", "height_in"), ("margin_in", "margin_in")):
        value = metadata[source_key]
        if not isinstance(value, (int, float)) or isinstance(value, bool) or not math.isfinite(value) or value <= 0:
            raise AdapterError(f"production_metadata.{source_key} must be a positive finite number")
        trim_values[target_key] = value
    if trim_values["margin_in"] * 2 >= min(trim_values["width_in"], trim_values["height_in"]):
        raise AdapterError("production_metadata trim margins leave no printable area")
    generation_runs = _validate_generation_runs(metadata)

    raw_refs = metadata.get("external_asset_refs", [])
    if not isinstance(raw_refs, list):
        raise AdapterError("production_metadata.external_asset_refs must be an array")
    refs = []
    for index, raw_ref in enumerate(raw_refs):
        asset_id = _text(raw_ref, f"production_metadata.external_asset_refs[{index}]")
        if not SAFE_SOURCE_ID.fullmatch(asset_id):
            raise AdapterError(f"external asset ref {asset_id!r} is not a safe identifier; paths and URIs are not accepted")
        if asset_id in refs:
            raise AdapterError(f"duplicate external asset ref: {asset_id}")
        refs.append(asset_id)
    assets = _validate_asset_inputs(refs, adapter_input)

    raw_front = top.get("front_matter", [])
    raw_chapters = top["chapters"]
    raw_back = top.get("back_matter", [])
    for label, values in (("front_matter", raw_front), ("chapters", raw_chapters), ("back_matter", raw_back)):
        if not isinstance(values, list):
            raise AdapterError(f"{label} must be an array")
    if len(raw_chapters) != len(chapter_intent):
        raise AdapterError("every declared chapter intent must have exactly one committed manuscript chapter")
    if len(raw_front) != len(brief_front) or len(raw_back) != len(brief_back):
        raise AdapterError("every declared front/back matter intent must have authored committed text")

    ordered_parts = []
    canonical_front = []
    canonical_chapters = []
    canonical_back = []
    identity_ids = set()
    candidate_ids = set()
    for kind, raw_parts, expected_titles, destination, label in (
        ("front_matter", raw_front, brief_front, canonical_front, "front_matter"),
        ("chapter", raw_chapters, chapter_intent, canonical_chapters, "chapters"),
        ("back_matter", raw_back, brief_back, canonical_back, "back_matter"),
    ):
        for index, raw_part in enumerate(raw_parts):
            part = _source_part(raw_part, kind=kind, position=len(ordered_parts), label=f"{label}[{index}]")
            if part["title"] != expected_titles[index]:
                raise AdapterError(f"{label}[{index}].title must match its declared brief intent")
            if part["id"] in identity_ids:
                raise AdapterError(f"duplicate manuscript source part id: {part['id']}")
            if part["candidate_id"] in candidate_ids:
                raise AdapterError(f"duplicate committed candidate id: {part['candidate_id']}")
            identity_ids.add(part["id"])
            candidate_ids.add(part["candidate_id"])
            ordered_parts.append(part)
            canonical_item = {
                "title": part["title"],
                "text": part["text"],
                "source_id": part["id"],
                "source_candidate_id": part["candidate_id"],
                "source_position": part["position"],
            }
            if "intent" in part:
                canonical_item["source_intent"] = part["intent"]
            if kind == "chapter":
                canonical_item["sections"] = _chapter_sections(part["text"])
            destination.append(canonical_item)

    raw_reading_order = top["reading_order"]
    if not isinstance(raw_reading_order, list) or len(raw_reading_order) != len(ordered_parts):
        raise AdapterError("reading_order must contain every authored part")
    reading_order = [_source_part(raw, kind=expected["kind"], position=i, label=f"reading_order[{i}]")
                     for i, (raw, expected) in enumerate(zip(raw_reading_order, ordered_parts))]
    if reading_order != ordered_parts:
        raise AdapterError("reading_order must exactly match the authored front_matter, chapters, and back_matter parts in order")
    plain_text = _text(top["plain_text"], "manuscript_source.plain_text")
    if plain_text != "\n\n".join(part["text"] for part in ordered_parts):
        raise AdapterError("plain_text must exactly equal ordered committed reading_order text joined by two newlines")

    canonical: dict[str, Any] = {
        "schema_version": 1,
        "title": title,
        "subtitle": subtitle,
        "reader_promise": brief["reader_promise"],
        "language": language,
        "trim": trim_values,
        "provenance": {
            "content_origin": content_origin,
            "generated_with_ai": metadata["generated_with_ai"],
            "external_assets": assets,
        },
        "figures": [],
        "print": {"min_dpi": 300, "max_ink_coverage_pct": 35},
        "source_lineage": {
            "system": "prose-studio",
            "schema_version": "manuscript-source/v1",
            "source_sha256": source_sha256,
            "adapter_input_sha256": adapter_input_sha256,
            "adapter_version": ADAPTER_VERSION,
            "front_matter_intent": source_front_intent,
            "back_matter_intent": source_back_intent,
            **({"book_type": brief["book_type"]} if "book_type" in brief else {}),
            **({"template_id": brief["template_id"]} if "template_id" in brief else {}),
            **({"evidence_boundary": evidence_boundary} if evidence_boundary is not None else {}),
            "reading_order": [
                {"source_id": part["id"], "candidate_id": part["candidate_id"], "kind": part["kind"], "position": part["position"]}
                for part in ordered_parts
            ],
        },
        "chapters": canonical_chapters,
        "front_matter": canonical_front,
        "back_matter": canonical_back,
    }
    if generation_runs:
        canonical["provenance"]["generation_runs"] = generation_runs
    validate(canonical)
    return canonical

def _json_bytes(value: Any) -> bytes:
    return (json.dumps(value, ensure_ascii=False, indent=2, sort_keys=True, allow_nan=False) + "\n").encode("utf-8")


def _write_new(path: Path, raw: bytes) -> None:
    path = path.resolve()
    path.parent.mkdir(parents=True, exist_ok=True)
    with path.open("xb") as out:
        out.write(raw)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--source", required=True, type=Path, help="Prose Studio manuscript-source/v1 JSON export")
    parser.add_argument("--adapter-input", required=True, type=Path, help="explicit external asset provenance input JSON")
    parser.add_argument("--output", required=True, type=Path, help="new canonical NB9 book source JSON path")
    parser.add_argument("--receipt", required=True, type=Path, help="new adapter receipt path")
    args = parser.parse_args()
    try:
        source_path = args.source.resolve(strict=True)
        adapter_path = args.adapter_input.resolve(strict=True)
        output_path = args.output.resolve()
        receipt_path = args.receipt.resolve()
        if output_path == receipt_path or output_path in (source_path, adapter_path) or receipt_path in (source_path, adapter_path):
            raise AdapterError("output and receipt paths must be new paths distinct from inputs")
        source_raw = source_path.read_bytes()
        adapter_raw = adapter_path.read_bytes()
        canonical = adapt(
            manuscript_from_export(_load_json(source_raw, "manuscript source")),
            _load_json(adapter_raw, "adapter input"),
            source_sha256=_sha256(source_raw),
            adapter_input_sha256=_sha256(adapter_raw),
        )
        output_raw = _json_bytes(canonical)
        adapter_path_code = Path(__file__).resolve()
        schema_path = ROOT / "schema" / "book.schema.json"
        part_counts = {"front_matter": 0, "chapter": 0, "back_matter": 0}
        source_part_map = []
        for ref in canonical["source_lineage"]["reading_order"]:
            part_counts[ref["kind"]] += 1
            kind_index = part_counts[ref["kind"]]
            if ref["kind"] == "chapter":
                canonical_anchor = f"chapter-{kind_index}/section-1"
            else:
                canonical_anchor = f"{ref['kind']}-{kind_index}"
            source_part_map.append({
                "position": ref["position"],
                "kind": ref["kind"],
                "source_id": ref["source_id"],
                "candidate_id": ref["candidate_id"],
                "canonical_anchor": canonical_anchor,
            })
        receipt = {
            "schema_version": "nb9-prose-adapter-receipt/v1",
            "source_path": str(source_path),
            "source_sha256": _sha256(source_raw),
            "adapter_input_path": str(adapter_path),
            "adapter_input_sha256": _sha256(adapter_raw),
            "adapter_path": str(adapter_path_code),
            "adapter_sha256": _sha256(adapter_path_code.read_bytes()),
            "canonical_schema_path": str(schema_path),
            "canonical_schema_sha256": _sha256(schema_path.read_bytes()),
            "output_path": str(output_path),
            "output_sha256": _sha256(output_raw),
            "source_part_map": source_part_map,
            "matter_disposition": "authored front/back matter text is mapped to canonical front_matter/back_matter; intent arrays remain lineage metadata",
            "figures_disposition": "no figure placements in manuscript-source/v1; canonical figures remain empty",
        }
        output_receipt = _json_bytes(receipt)
        _write_new(output_path, output_raw)
        try:
            _write_new(receipt_path, output_receipt)
        except Exception:
            output_path.unlink(missing_ok=True)
            raise
    except (OSError, AdapterError, ValueError) as exc:
        print(f"adaptation failed: {exc}", file=sys.stderr)
        return 2
    print(f"adapted {len(canonical['chapters'])} chapters to {output_path}")
    print(f"receipt: {receipt_path}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
