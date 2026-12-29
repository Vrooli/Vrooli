#!/usr/bin/env python3
"""Data-driven video format and skill registry.

Source records live in templates/video/formats/*.json; category skills in
templates/video/categories.json. This tool validates the records, picks a
format (seeded or named), and generates Prompt Manager skills from the same
data. It uses only the Python standard library.
"""
from __future__ import annotations

import argparse
import glob
import json
import random
import re
import sys
from pathlib import Path

POSTER_LIBRARY_PARENT = None

ROOT = Path(__file__).resolve().parents[2]
FORMATS_DIR = ROOT / "templates" / "video" / "formats"
ADAPTERS_DIR = ROOT / "templates" / "video" / "adapters"
CATEGORIES_FILE = ROOT / "templates" / "video" / "categories.json"
TEMPLATE_FILE = ROOT / "templates" / "video" / "skill-template.md"
STYLE_DIMENSIONS_FILE = ROOT / "templates" / "video" / "craft" / "pipeline" / "style-dimensions.json"
TEXT_KITS_FILE = ROOT / "templates" / "video" / "craft" / "text" / "kits.json"
HOOKS_FILE = ROOT / "templates" / "video" / "marketing" / "hooks.json"
AD_FORMATS_FILE = ROOT / "templates" / "video" / "marketing" / "ad-formats.json"
POSTER_DIR = ROOT / "scenarios" / "graphics-studio" / "poster_library"
POSTER_FILE = ROOT / "scenarios" / "graphics-studio" / "catalog" / "poster-archetypes.json"
POST_TYPES_FILE = ROOT / "templates" / "video" / "marketing" / "post-types.json"
LAUNCH_APPROACHES_FILE = ROOT / "templates" / "video" / "launch" / "approaches.json"
LAUNCH_SKILL_TEMPLATE = ROOT / "templates" / "video" / "launch" / "skill-template.md"
CAPABILITIES_DIR = ROOT / "templates" / "video" / "capabilities"
STYLES_FILE = ROOT / "templates" / "video" / "styles" / "catalog.json"
STYLE_SKILL_TEMPLATE = ROOT / "templates" / "video" / "style-skill-template.md"
CHANNELS_DIR = ROOT / "templates" / "video" / "channels"
CHANNEL_SKILL_TEMPLATE = ROOT / "templates" / "video" / "channel-skill-template.md"
KITS_DIR = ROOT / "templates" / "video" / "kits"
KIT_SKILL_TEMPLATE = ROOT / "templates" / "video" / "kit-skill-template.md"
GUIDANCE_FILE = ROOT / "templates" / "video" / "guidance" / "postures.json"
QUALITY_CONFIG_FILE = ROOT / "scenarios" / "video-studio" / "config" / "quality.json"
SKILLS_DIR = ROOT / "scenarios" / "prompt-manager" / "store" / "skills" / "packs" / "core"
TODAY = "2026-12-16"

REQUIRED = [
    "schema_version", "id", "name", "category", "description", "promise",
    "runtime_seconds", "aspect_ratios", "channels", "hook", "structure",
    "visual_grammar", "typography", "motion", "sound", "design_aesthetics",
    "quality_rules", "technologies", "skills", "workflow", "failure_modes",
    "skill_description", "disclosure", "sources", "evidence_grade", "status",
]


def load_formats() -> list[dict]:
    records = []
    for path in sorted(FORMATS_DIR.glob("*.json")):
        data = json.loads(path.read_text())
        data["_path"] = str(path.relative_to(ROOT))
        records.append(data)
    return records


DIMENSION_KINDS = ["story_devices", "palette_systems", "type_treatments", "motion_languages", "sound_palettes"]


def load_style_dimensions() -> dict:
    if not STYLE_DIMENSIONS_FILE.is_file():
        return {}
    return json.loads(STYLE_DIMENSIONS_FILE.read_text())


def load_text_kits() -> list[dict]:
    if not TEXT_KITS_FILE.is_file():
        return []
    return json.loads(TEXT_KITS_FILE.read_text()).get("kits", [])


def load_hooks() -> list[dict]:
    if not HOOKS_FILE.is_file():
        return []
    return json.loads(HOOKS_FILE.read_text()).get("archetypes", [])


def load_launch_approaches() -> list[dict]:
    if not LAUNCH_APPROACHES_FILE.is_file():
        return []
    return json.loads(LAUNCH_APPROACHES_FILE.read_text()).get("approaches", [])


def load_guidance() -> dict:
    if not GUIDANCE_FILE.is_file():
        return {}
    return json.loads(GUIDANCE_FILE.read_text(encoding="utf-8"))


def validate_guidance() -> list[str]:
    errors: list[str] = []
    guidance = load_guidance()
    if not guidance:
        return ["missing or empty guidance file templates/video/guidance/postures.json"]
    if guidance.get("schema") != "vrooli.video.guidance/v1":
        errors.append("guidance schema must be vrooli.video.guidance/v1")
    postures = guidance.get("postures") or {}
    for name in ("strict", "adaptive", "open", "unrecorded"):
        posture = postures.get(name)
        if not isinstance(posture, dict):
            errors.append(f"guidance postures: missing {name}")
            continue
        for key in ("label", "summary", "directive", "prompt_template"):
            if not str(posture.get(key, "")).strip():
                errors.append(f"guidance posture {name}: missing {key}")
    if guidance.get("default_posture") not in postures:
        errors.append("guidance default_posture must exist in postures")
    if len(guidance.get("invariants", [])) < 5:
        errors.append("guidance invariants: at least 5 required")
    contract = guidance.get("launchpad_contract") or {}
    for key in ("what_a_skill_owns", "what_the_agent_owns", "minimum_departure_record"):
        if not contract.get(key):
            errors.append(f"guidance launchpad_contract missing {key}")
    if QUALITY_CONFIG_FILE.is_file():
        try:
            quality = json.loads(QUALITY_CONFIG_FILE.read_text(encoding="utf-8"))
        except Exception as exc:  # noqa: BLE001
            errors.append(f"scenarios/video-studio/config/quality.json unreadable: {exc}")
        else:
            qpostures = quality.get("postures") or {}
            for name in ("strict", "adaptive", "open", "unrecorded"):
                for key in ("directive", "prompt_template"):
                    left = str((postures.get(name) or {}).get(key, ""))
                    right = str((qpostures.get(name) or {}).get(key, ""))
                    if left != right:
                        errors.append(f"guidance drift: posture {name}.{key} differs from scenarios/video-studio/config/quality.json")
            left_inv = [str(v) for v in guidance.get("invariants", [])]
            right_inv = [str(v) for v in quality.get("invariants", [])]
            if left_inv != right_inv:
                errors.append("guidance drift: invariants differ from scenarios/video-studio/config/quality.json")
    return errors


def guidance_markdown() -> str:
    guidance = load_guidance()
    lines = [
        "### How to use this guidance (skills are launchpads, not ceilings)",
        "",
        "These skills, formats, style records and seeded defaults are strong launchpads, never a ceiling on quality. "
        "The production records one guidance posture (see `templates/video/guidance/postures.json` and "
        "`templates/video/guidance/README.md`); `strict`, `adaptive` and `open` all keep the hard invariants below.",
        "",
    ]
    for name in ("strict", "adaptive", "open"):
        posture = (guidance.get("postures") or {}).get(name) or {}
        if posture:
            lines.append(f"- **{name}** — {posture.get('label', name)}: {posture.get('summary', '')}")
    lines.append("")
    lines.append("Hard invariants that never switch off:")
    lines.extend(f"- {item}" for item in guidance.get("invariants", []))
    contract = guidance.get("launchpad_contract") or {}
    if contract.get("what_a_skill_owns"):
        lines.append("")
        lines.append("What this skill owns:")
        lines.extend(f"- {item}" for item in contract.get("what_a_skill_owns", []))
    if contract.get("what_the_agent_owns"):
        lines.append("What the agent/production owns:")
        lines.extend(f"- {item}" for item in contract.get("what_the_agent_owns", []))
    if contract.get("minimum_departure_record"):
        fields = ", ".join(f"`{key}`" for key in contract["minimum_departure_record"].keys())
        lines.append("")
        lines.append(f"Record every departure from selected guidance in `guidance.deviations` ({fields}) with the stronger alternative you chose and why. "
                     "The exact version's production snapshot pins posture, skills, directive and departures for review.")
    return "\n".join(lines)


def load_styles_doc() -> dict:
    if not STYLES_FILE.is_file():
        return {}
    return json.loads(STYLES_FILE.read_text(encoding="utf-8"))


def load_styles() -> list[dict]:
    return load_styles_doc().get("styles", [])


def validate_styles() -> list[str]:
    errors: list[str] = []
    doc = load_styles_doc()
    if not doc:
        return ["missing or empty style catalogue templates/video/styles/catalog.json"]
    if doc.get("schema") != "vrooli.video.film-styles/v1":
        errors.append("style catalogue schema must be vrooli.video.film-styles/v1")
    categories = {c.get("id") for c in doc.get("categories", []) if c.get("id")}
    if len(categories) < 4:
        errors.append("style catalogue: at least 4 categories required")
    statuses = set(doc.get("statuses", []))
    required = [
        "id", "name", "category", "description", "promise", "invariants", "palette",
        "typography", "motion_grammar", "camera", "native_moves", "sound_palette",
        "code_technique", "pitfalls", "needs_image_generation", "renderer_family",
        "demo", "status", "sources",
    ]
    seen: set[str] = set()
    styles = doc.get("styles", [])
    if len(styles) < 12:
        errors.append("style catalogue: at least 12 style records required")
    for style in styles:
        sid = style.get("id", "?")
        for key in required:
            if key not in style or style[key] in ("", None, []):
                errors.append(f"style {sid}: missing or empty required field {key!r}")
        if not re.match(r"^[a-z0-9]+(?:-[a-z0-9]+)*$", str(sid)):
            errors.append(f"style {sid}: id must be kebab-case")
        if sid in seen:
            errors.append(f"style {sid}: duplicate id")
        seen.add(sid)
        if style.get("category") not in categories:
            errors.append(f"style {sid}: unknown category {style.get('category')!r}")
        if statuses and style.get("status") not in statuses:
            errors.append(f"style {sid}: unknown status {style.get('status')!r}")
        if len(style.get("invariants", [])) < 4:
            errors.append(f"style {sid}: at least 4 invariants required")
        if len(style.get("native_moves", [])) < 2:
            errors.append(f"style {sid}: at least 2 native_moves required")
        if len(style.get("pitfalls", [])) < 3:
            errors.append(f"style {sid}: at least 3 pitfalls required")
        if len(style.get("palette", [])) < 2:
            errors.append(f"style {sid}: palette needs at least 2 entries")
        for color in style.get("palette", []):
            if not isinstance(color, dict) or not str(color.get("hex", "")).startswith("#"):
                errors.append(f"style {sid}: palette entries need name and #hex")
                break
        if not isinstance(style.get("needs_image_generation"), bool):
            errors.append(f"style {sid}: needs_image_generation must be a boolean")
        if not isinstance(style.get("sources"), list):
            errors.append(f"style {sid}: sources must be a list")
    return errors


CHANNEL_KINDS = {"educational", "entertainment", "news", "marketing"}
KIT_KINDS = {"educational", "game", "marketing", "story", "documentary"}


def load_records_dir(directory: Path) -> list[dict]:
    records: list[dict] = []
    if not directory.is_dir():
        return records
    for path in sorted(directory.glob("*.json")):
        try:
            data = json.loads(path.read_text(encoding="utf-8"))
        except json.JSONDecodeError as error:
            raise SystemExit(f"{path.relative_to(ROOT)}: invalid JSON: {error}") from error
        data["_path"] = str(path.relative_to(ROOT))
        records.append(data)
    return records


def load_channels() -> list[dict]:
    return load_records_dir(CHANNELS_DIR)


def load_kits() -> list[dict]:
    return load_records_dir(KITS_DIR)


CHANNEL_REQUIRED = [
    "schema", "id", "name", "kind", "url", "promise", "audience", "runtime",
    "topic_selection", "narrative", "audio", "visual_grammar", "pacing", "packaging",
    "signature_devices", "copy_without", "routes", "status", "sources",
]

KIT_REQUIRED = [
    "schema", "id", "name", "kind", "description", "promise", "audience", "objective",
    "runtime", "adapters", "formats", "capabilities", "tools",
    "prerequisites", "research", "evidence", "failure_modes", "status", "sources",
]


def _valid_runtime(value) -> bool:
    return isinstance(value, dict) and value.get("min", 0) <= value.get("max", 0) > 0


def validate_channels(format_ids: set[str], style_ids: set[str], capability_ids: set[str], adapter_ids: set[str]) -> list[str]:
    errors: list[str] = []
    seen: set[str] = set()
    for channel in load_channels():
        cid = channel.get("id", channel.get("_path", "?"))
        for key in CHANNEL_REQUIRED:
            if key not in channel or channel[key] in ("", None, []):
                errors.append(f"channel {cid}: missing or empty required field {key!r}")
        if channel.get("schema") != "vrooli.video.channel/v1":
            errors.append(f"channel {cid}: schema must be vrooli.video.channel/v1")
        if not re.match(r"^[a-z0-9]+(?:-[a-z0-9]+)*$", str(cid)):
            errors.append(f"channel {cid}: id must be kebab-case")
        if cid in seen:
            errors.append(f"channel {cid}: duplicate id")
        seen.add(cid)
        if channel.get("_path") != f"templates/video/channels/{cid}.json":
            errors.append(f"channel {cid}: file name must match id ({channel.get('_path')})")
        if channel.get("kind") not in CHANNEL_KINDS:
            errors.append(f"channel {cid}: unknown kind {channel.get('kind')!r}")
        if not _valid_runtime(channel.get("runtime")):
            errors.append(f"channel {cid}: runtime needs min <= max and positive values")
        for key in ("signature_devices", "copy_without", "sources"):
            value = channel.get(key)
            if not isinstance(value, list) or not all(isinstance(v, str) and v.strip() for v in value):
                errors.append(f"channel {cid}: {key} must be a list of non-empty strings")
        if len(channel.get("signature_devices", [])) < 2:
            errors.append(f"channel {cid}: at least 2 signature_devices required")
        if len(channel.get("copy_without", [])) < 1:
            errors.append(f"channel {cid}: at least 1 copy_without entry required")
        routes = channel.get("routes") or {}
        if not isinstance(routes, dict):
            errors.append(f"channel {cid}: routes must be an object")
            continue
        for key, known in (("formats", format_ids), ("styles", style_ids),
                           ("capabilities", capability_ids), ("adapters", adapter_ids)):
            values = routes.get(key, [])
            if values is None or not isinstance(values, list) or not all(isinstance(v, str) for v in values):
                errors.append(f"channel {cid}: routes.{key} must be a list of strings")
                continue
            for ref in values:
                if ref not in known:
                    errors.append(f"channel {cid}: routes.{key} unknown id {ref!r}")
    return errors


def validate_kits(format_ids: set[str], style_ids: set[str], capability_ids: set[str], adapter_ids: set[str]) -> list[str]:
    errors: list[str] = []
    seen: set[str] = set()
    for kit in load_kits():
        kid = kit.get("id", kit.get("_path", "?"))
        for key in KIT_REQUIRED:
            if key not in kit or kit[key] in ("", None, []):
                errors.append(f"kit {kid}: missing or empty required field {key!r}")
        if kit.get("schema") != "vrooli.video.production-kit/v1":
            errors.append(f"kit {kid}: schema must be vrooli.video.production-kit/v1")
        if not re.match(r"^[a-z0-9]+(?:-[a-z0-9]+)*$", str(kid)):
            errors.append(f"kit {kid}: id must be kebab-case")
        if kid in seen:
            errors.append(f"kit {kid}: duplicate id")
        seen.add(kid)
        if kit.get("_path") != f"templates/video/kits/{kid}.json":
            errors.append(f"kit {kid}: file name must match id ({kit.get('_path')})")
        if kit.get("kind") not in KIT_KINDS:
            errors.append(f"kit {kid}: unknown kind {kit.get('kind')!r}")
        if not _valid_runtime(kit.get("runtime")):
            errors.append(f"kit {kid}: runtime needs min <= max and positive values")
        for key, known in (("formats", format_ids), ("styles", style_ids),
                           ("capabilities", capability_ids), ("adapters", adapter_ids)):
            values = kit.get(key, [])
            if not isinstance(values, list) or not all(isinstance(v, str) for v in values):
                errors.append(f"kit {kid}: {key} must be a list of strings")
                continue
            for ref in values:
                if ref not in known:
                    errors.append(f"kit {kid}: {key} unknown id {ref!r}")
        for key in ("tools", "prerequisites", "research", "evidence", "failure_modes", "sources"):
            value = kit.get(key)
            if not isinstance(value, list) or not all(isinstance(v, str) and v.strip() for v in value):
                errors.append(f"kit {kid}: {key} must be a list of non-empty strings")
        if len(kit.get("failure_modes", [])) < 2:
            errors.append(f"kit {kid}: at least 2 failure_modes required")
        if kit.get("kind") == "game" and not any(a.endswith("-production") for a in kit.get("adapters", [])):
            errors.append(f"kit {kid}: game kits need at least one *-production adapter")
    return errors


def validate_style_dimensions(category_ids: set[str]) -> list[str]:
    errors = []
    data = load_style_dimensions()
    if not data:
        return ["missing or empty style dimensions file templates/video/craft/pipeline/style-dimensions.json"]
    if data.get("schema") != "vrooli.video.style-dimensions/v1":
        errors.append("style dimensions schema must be vrooli.video.style-dimensions/v1")
    for kind in DIMENSION_KINDS:
        entries = data.get(kind, [])
        if not isinstance(entries, list) or len(entries) < 3:
            errors.append(f"style dimensions {kind}: at least 3 entries required")
            continue
        seen = set()
        for entry in entries:
            eid = entry.get("id", "")
            if not re.match(r"^[a-z0-9]+(?:-[a-z0-9]+)*$", eid):
                errors.append(f"style dimensions {kind}: invalid id {eid!r}")
            if eid in seen:
                errors.append(f"style dimensions {kind}: duplicate id {eid!r}")
            seen.add(eid)
            for key in ("name", "guidance"):
                if not str(entry.get(key, "")).strip():
                    errors.append(f"style dimensions {kind}/{eid}: missing {key}")
            suits = entry.get("suits", [])
            if not isinstance(suits, list) or not suits:
                errors.append(f"style dimensions {kind}/{eid}: suits must be a non-empty list")
            for category in suits:
                if category not in category_ids:
                    errors.append(f"style dimensions {kind}/{eid}: unknown category {category!r}")
    kits = load_text_kits()
    if len(kits) < 3:
        errors.append("text kits: at least 3 kits required")
    return errors


def load_adapters() -> list[dict]:
    if not ADAPTERS_DIR.is_dir():
        return []
    records = []
    for path in sorted(ADAPTERS_DIR.glob("*.json")):
        data = json.loads(path.read_text())
        data["_path"] = str(path.relative_to(ROOT))
        records.append(data)
    return records


ADAPTER_REQUIRED = [
    "schema", "id", "name", "kind", "owner_type", "owner", "description", "capabilities",
    "inputs", "outputs", "aspect_ratios", "deterministic_seed", "source_project_export",
    "render_receipts", "cost", "status", "notes",
]


def validate_adapters() -> list[str]:
    errors = []
    seen = set()
    kinds = {"compositor", "renderer", "capture", "game-production", "script", "audio", "asset", "design", "library"}
    statuses = {"available", "supported", "planned", "retired"}
    for record in load_adapters():
        label = record.get("id", record.get("_path", "?"))
        for key in ADAPTER_REQUIRED:
            if key not in record or record[key] in ("", None, []):
                errors.append(f"adapter {label}: missing or empty required field {key!r}")
        if record.get("schema") != "vrooli.video.adapter/v1":
            errors.append(f"adapter {label}: schema must be vrooli.video.adapter/v1")
        if label in seen:
            errors.append(f"adapter {label}: duplicate id")
        seen.add(label)
        if record.get("kind") not in kinds:
            errors.append(f"adapter {label}: unknown kind {record.get('kind')!r}")
        if record.get("status") not in statuses:
            errors.append(f"adapter {label}: unknown status {record.get('status')!r}")
        for bool_key in ("deterministic_seed", "source_project_export", "render_receipts"):
            if not isinstance(record.get(bool_key), bool):
                errors.append(f"adapter {label}: {bool_key} must be a boolean")
    return errors


def design_ids() -> set[str]:
    ids = set()
    for path in glob.glob(str(ROOT / "templates" / "design" / "aesthetics" / "*.json")):
        data = json.loads(Path(path).read_text())
        for record in data.get("records", []):
            if "id" in record:
                ids.add(record["id"])
    return ids



def load_ad_formats() -> list[dict]:
    if not AD_FORMATS_FILE.is_file():
        return []
    return json.loads(AD_FORMATS_FILE.read_text()).get("formats", [])


def validate_marketing(format_ids: set[str]) -> list[str]:
    errors: list[str] = []
    # Ad format library: exact 113-format Motion library mirrored from research.
    if not AD_FORMATS_FILE.is_file():
        errors.append("missing templates/video/marketing/ad-formats.json")
    else:
        doc = json.loads(AD_FORMATS_FILE.read_text())
        if doc.get("schema") != "vrooli.video.ad-formats/v1":
            errors.append("ad-formats schema must be vrooli.video.ad-formats/v1")
        formats = doc.get("formats", [])
        if len(formats) != 113:
            errors.append(f"ad-formats: expected 113 formats, found {len(formats)}")
        families = {f.get("id") for f in doc.get("families", [])}
        fids: set[str] = set()
        for f in formats:
            fid = f.get("id", "?")
            for key in ("id", "name", "family", "medium", "funnel", "description", "evidence", "evidence_grade", "source"):
                if key not in f or f[key] in ("", None, []):
                    errors.append(f"ad-format {fid}: missing or empty {key}")
            if fid in fids:
                errors.append(f"ad-format {fid}: duplicate id")
            fids.add(fid)
            if families and f.get("family") not in families:
                errors.append(f"ad-format {fid}: unknown family {f.get('family')!r}")
            for medium in f.get("medium", []):
                if medium not in {"video", "static"}:
                    errors.append(f"ad-format {fid}: unknown medium {medium!r}")
            if f.get("funnel") not in {"unspecified", "top", "top-mid", "mid", "mid-bottom", "bottom", "full"}:
                errors.append(f"ad-format {fid}: unknown funnel {f.get('funnel')!r}")
            if f.get("evidence_grade") not in {"primary", "directional"}:
                errors.append(f"ad-format {fid}: evidence_grade must be primary or directional")
            if f.get("id") in {"before-and-after", "us-vs-them"} and not f.get("policy_note"):
                errors.append(f"ad-format {fid}: policy_note required for policy-sensitive format")

    if not HOOKS_FILE.is_file():
        errors.append("missing templates/video/marketing/hooks.json")
    else:
        hooks_doc = json.loads(HOOKS_FILE.read_text())
        if hooks_doc.get("schema") != "vrooli.video.hooks/v1":
            errors.append("hooks schema must be vrooli.video.hooks/v1")
        hook_ids = {h.get("id") for h in hooks_doc.get("archetypes", []) if h.get("id")}
        if len(hook_ids) < 6:
            errors.append("hooks: at least 6 archetypes required")
        ad_ids = {f.get("id") for f in load_ad_formats()}
        if POST_TYPES_FILE.is_file():
            pt_doc = json.loads(POST_TYPES_FILE.read_text())
            if pt_doc.get("schema") != "vrooli.video.post-types/v1":
                errors.append("post-types schema must be vrooli.video.post-types/v1")
            seen_pt: set[str] = set()
            for pt in pt_doc.get("post_types", []):
                pid = pt.get("id", "?")
                if pid in seen_pt:
                    errors.append(f"post-type {pid}: duplicate id")
                seen_pt.add(pid)
                if pt.get("format") not in format_ids:
                    errors.append(f"post-type {pid}: unknown format {pt.get('format')!r}")
                for af in pt.get("ad_formats", []):
                    if af not in ad_ids:
                        errors.append(f"post-type {pid}: unknown ad_format {af!r}")
                for hk in pt.get("hook_archetypes", []):
                    if hk not in hook_ids:
                        errors.append(f"post-type {pid}: unknown hook archetype {hk!r}")
                band = pt.get("length_band_s", [])
                if not (isinstance(band, list) and len(band) == 2 and 0 < band[0] <= band[1]):
                    errors.append(f"post-type {pid}: length_band_s must be [min,max]")
                if not pt.get("required_gates"):
                    errors.append(f"post-type {pid}: required_gates must be non-empty")
                if not pt.get("failure_modes"):
                    errors.append(f"post-type {pid}: failure_modes must be non-empty")

    # Poster archetype/layout registry lives with Graphics Studio's poster library.
    gs_root = str(ROOT / "scenarios" / "graphics-studio")
    if gs_root not in sys.path:
        sys.path.insert(0, gs_root)
    if not POSTER_FILE.is_file() or not POSTER_DIR.is_dir():
        errors.append("missing scenarios/graphics-studio/catalog/poster-archetypes.json or poster_library")
    else:
        try:
            import poster_library.model as poster_model  # noqa: WPS433

            errors.extend(poster_model.validate())
        except Exception as exc:  # noqa: BLE001
            errors.append(f"poster registry failed to validate: {exc}")
    return errors

def validate() -> list[str]:
    errors = []
    formats = load_formats()
    if not formats:
        return ["no format records found in templates/video/formats"]
    seen = set()
    aes = design_ids()
    category_doc = json.loads(CATEGORIES_FILE.read_text())
    category_ids = {c["id"] for c in category_doc.get("categories", [])}
    format_ids = {f["id"] for f in formats}
    for f in formats:
        label = f.get("id", f.get("_path", "?"))
        for key in REQUIRED:
            if key not in f or f[key] in ("", None, []):
                errors.append(f"{label}: missing or empty required field {key!r}")
        if f.get("schema_version") != "vrooli.video.format/v1":
            errors.append(f"{label}: schema_version must be vrooli.video.format/v1")
        if not re.match(r"^[a-z0-9]+(?:-[a-z0-9]+)*$", label):
            errors.append(f"{label}: id must be kebab-case")
        if label in seen:
            errors.append(f"{label}: duplicate format id")
        seen.add(label)
        if f.get("category") not in category_ids:
            errors.append(f"{label}: unknown category {f.get('category')!r}")
        runtime = f.get("runtime_seconds", {})
        if not (isinstance(runtime, dict) and runtime.get("min", 0) <= runtime.get("max", 0) > 0):
            errors.append(f"{label}: runtime_seconds needs min <= max and positive values")
        for a in f.get("design_aesthetics", []):
            if a not in aes:
                errors.append(f"{label}: unknown design aesthetic id {a!r} (check templates/design/aesthetics)")
        structure = f.get("structure", [])
        if len(structure) < 3:
            errors.append(f"{label}: structure needs at least 3 beats")
        last_end = -1
        for beat in structure:
            sec = beat.get("seconds", [])
            if len(sec) != 2 or sec[0] < last_end or sec[1] < sec[0]:
                errors.append(f"{label}: structure beat {beat.get('role')!r} has invalid/overlapping seconds {sec}")
            last_end = sec[1] if len(sec) == 2 else last_end
            if not beat.get("guidance"):
                errors.append(f"{label}: structure beat {beat.get('role')!r} has no guidance")
        hook = f.get("hook", {})
        for key in ("archetype", "first_seconds", "guidance"):
            if not hook.get(key):
                errors.append(f"{label}: hook.{key} is required")
        for key in ("quality_rules",):
            if len(f.get(key, [])) < 4:
                errors.append(f"{label}: at least 4 {key} entries required")
    for c in category_doc.get("categories", []):
        for fid in c.get("formats", []):
            if fid not in format_ids:
                errors.append(f"category {c.get('id')}: references unknown format {fid!r}")
    covered = {fid for c in category_doc.get("categories", []) for fid in c.get("formats", [])}
    for missing in sorted(format_ids - covered):
        errors.append(f"format {missing}: not assigned to any category in categories.json")
    errors.extend(validate_style_dimensions(category_ids))
    errors.extend(validate_adapters())
    errors.extend(validate_marketing(format_ids))
    errors.extend(validate_guidance())
    errors.extend(validate_styles())
    style_ids = {s["id"] for s in load_styles()}
    capability_ids: set[str] = set()
    if CAPABILITIES_DIR.is_dir():
        for path in CAPABILITIES_DIR.glob("*.json"):
            try:
                capability_ids.add(json.loads(path.read_text(encoding="utf-8")).get("id", path.stem))
            except json.JSONDecodeError:
                capability_ids.add(path.stem)
    adapter_ids = {r["id"] for r in load_adapters()}
    errors.extend(validate_channels(format_ids, style_ids, capability_ids, adapter_ids))
    errors.extend(validate_kits(format_ids, style_ids, capability_ids, adapter_ids))
    local = str(Path(__file__).resolve().parent)
    if local not in sys.path:
        sys.path.insert(0, local)
    try:
        import launch_director
        errors.extend(launch_director.validate())
    except Exception as exc:  # noqa: BLE001
        errors.append(f"launch approach registry failed to validate: {exc}")
    try:
        import video_capabilities
        errors.extend(video_capabilities.validate())
    except Exception as exc:  # noqa: BLE001
        errors.append(f"video capability registry failed to validate: {exc}")
    try:
        import video_craft
        errors.extend(video_craft.validate())
    except Exception as exc:  # noqa: BLE001
        errors.append(f"video craft reference failed to validate: {exc}")
    try:
        import studio_plan
        errors.extend(studio_plan.validation_errors())
    except Exception as exc:  # noqa: BLE001
        errors.append(f"studio production-plan composer failed to validate: {exc}")
    try:
        import episode_plan
        errors.extend(episode_plan.validation_errors())
    except Exception as exc:  # noqa: BLE001
        errors.append(f"long-form episode planner failed to validate: {exc}")
    try:
        import research_dossier
        errors.extend(research_dossier.validation_errors())
    except Exception as exc:  # noqa: BLE001
        errors.append(f"research dossier gate failed to validate: {exc}")
    return errors


def format_summary(f: dict) -> str:
    r = f["runtime_seconds"]
    return f"{f['id']:<24} {f['category']:<16} {r['min']:>3}-{r['max']:<3}s  {f['name']}"


def get_format(fid: str) -> dict:
    for f in load_formats():
        if f["id"] == fid:
            return f
    raise SystemExit(f"unknown format {fid!r}; run list to see ids")


def _choose_dimension(rng: random.Random, entries: list[dict], category: str) -> dict:
    compatible = [e for e in entries if category in e.get("suits", [])]
    pool = compatible or entries
    chosen = rng.choice(pool)
    return {k: v for k, v in chosen.items() if not k.startswith("_")}


def build_style_card(choice: dict, seed: int, format_id: str | None = None, style_id: str | None = None) -> dict:
    rng = random.Random(seed)
    dimensions = load_style_dimensions()
    category = choice["category"]
    styles = [s for s in load_styles() if s.get("status") != "retired"]
    chosen_style = None
    if style_id:
        chosen_style = next((s for s in styles if s["id"] == style_id), None)
        if chosen_style is None:
            raise SystemExit(f"unknown or retired style {style_id!r}; run `styles list` to see ids")
    elif choice.get("id") == "code-drawn-film" and styles:
        chosen_style = rng.choice(styles)
    aesthetics = choice.get("design_aesthetics", [])
    primary = rng.choice(aesthetics) if aesthetics else ""
    secondary_pool = [a for a in aesthetics if a != primary]
    secondary = rng.choice(secondary_pool) if secondary_pool else primary
    hooks = [h for h in load_hooks() if format_id in h.get("use_for", []) or choice["id"] in h.get("use_for", []) or category in h.get("use_for", [])]
    hooks = hooks or load_hooks()
    hook = rng.choice(hooks) if hooks else {}
    kits = load_text_kits()
    kit = rng.choice(kits) if kits else {}
    card = {
        "schema": "vrooli.video.style-card/v1",
        "format": choice["id"],
        "category": category,
        "name": choice["name"],
        "seed": seed,
        "primary_aesthetic": primary,
        "secondary_aesthetic": secondary,
        "hook_archetype": hook.get("id", choice.get("hook", {}).get("archetype", "")),
        "hook": hook,
        "text_kit": {k: v for k, v in kit.items() if not k.startswith("_")},
        "runtime_seconds": choice["runtime_seconds"].get("default", choice["runtime_seconds"]["max"]),
        "aspect_ratio": rng.choice(choice["aspect_ratios"]),
        "channel": rng.choice(choice["channels"]),
        "design_aesthetics": choice["design_aesthetics"],
        "skills": choice["skills"] + ([f"video-format-{choice['id']}"] if choice.get("generate_skill") else []),
        "technologies": choice["technologies"],
        "evidence_grade": choice["evidence_grade"],
        "source_record": choice["_path"],
    }
    field_for_kind = {
        "story_devices": "story_device",
        "palette_systems": "palette_system",
        "type_treatments": "type_treatment",
        "motion_languages": "motion_language",
        "sound_palettes": "sound_palette",
    }
    for kind, field in field_for_kind.items():
        entries = dimensions.get(kind, [])
        if entries:
            card[field] = _choose_dimension(rng, entries, category)
    if chosen_style is not None:
        card["code_style"] = {
            "id": chosen_style["id"],
            "name": chosen_style["name"],
            "category": chosen_style["category"],
            "description": chosen_style["description"],
            "promise": chosen_style["promise"],
            "invariants": chosen_style["invariants"],
            "palette": chosen_style["palette"],
            "typography": chosen_style["typography"],
            "motion_grammar": chosen_style["motion_grammar"],
            "camera": chosen_style["camera"],
            "native_moves": chosen_style["native_moves"],
            "sound_palette": chosen_style["sound_palette"],
            "code_technique": chosen_style["code_technique"],
            "pitfalls": chosen_style["pitfalls"],
            "needs_image_generation": chosen_style["needs_image_generation"],
            "renderer_family": chosen_style["renderer_family"],
            "status": chosen_style["status"],
            "source_record": "templates/video/styles/catalog.json",
        }
        skill = f"video-style-{chosen_style['id']}"
        if skill not in card["skills"]:
            card["skills"].append(skill)
    card["style_key"] = "|".join(str(part) for part in [
        card["format"], primary,
        card.get("hook_archetype", ""),
        card.get("story_device", {}).get("id", ""),
        card.get("text_kit", {}).get("id", ""),
        card.get("palette_system", {}).get("id", ""),
        card.get("type_treatment", {}).get("id", ""),
        card.get("motion_language", {}).get("id", ""),
        card.get("sound_palette", {}).get("id", ""),
        *([card["code_style"]["id"]] if card.get("code_style") else []),
    ])
    return card


def pick(args) -> int:
    formats = [f for f in load_formats() if f.get("status") == "active"]
    if args.category:
        formats = [f for f in formats if f["category"] == args.category]
    if args.format:
        choice = get_format(args.format)
        seed = args.seed if args.seed is not None else 1
        print(json.dumps(build_style_card(choice, seed, args.format, getattr(args, "style", None)), indent=2))
        return 0
    if not formats:
        raise SystemExit("no formats match those filters")
    seed = args.seed if args.seed is not None else 1
    rng = random.Random(seed)
    choice = rng.choice(formats)
    print(json.dumps(build_style_card(choice, seed, None, getattr(args, "style", None)), indent=2))
    return 0


def show(args) -> int:
    f = get_format(args.id)
    clean = {k: v for k, v in f.items() if not k.startswith("_")}
    print(json.dumps(clean, indent=2))
    return 0


def render_structure(f: dict) -> str:
    lines = []
    for b in f["structure"]:
        start, end = b["seconds"]
        lines.append(f"- **{b['role']}** ({start:g}-{end:g} s): {b['guidance']}")
    return "\n".join(lines)


def bullet_list(items, prefix="- ") -> str:
    return "\n".join(prefix + str(i) for i in items)


def skill_sidecar(skill_id, name, description, modes, icon, tags, requires, kind="skill") -> dict:
    return {
        "createdAt": f"{TODAY}T00:00:00Z",
        "description": description,
        "entry": "SKILL.md",
        "icon": icon,
        "id": skill_id,
        "kind": "skill",
        "license": "CC-BY-4.0",
        "modes": modes,
        "name": name,
        "origin": {"kind": "authored"},
        "requires": {
            "commands": requires.get("commands", []),
            "scenarios": requires.get("scenarios", []),
        },
        "revision": 1,
        "schemaVersion": 1,
        "status": "active",
        "tags": tags,
        "updatedAt": f"{TODAY}T00:00:00Z",
    }


def yaml_list(items) -> str:
    return "[" + ", ".join(json.dumps(x) for x in items) + "]"


def write_if_changed(path: Path, content: str) -> bool:
    if path.exists() and path.read_text() == content:
        return False
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(content)
    return True


def render_format_skill(f: dict) -> tuple[str, dict]:
    skill_id = f"video-format-{f['id']}"
    desc = f.get("skill_description") or f["description"]
    template = TEMPLATE_FILE.read_text()
    hook = f["hook"]
    replacements = {
        "{{SKILL_ID}}": skill_id,
        "{{SKILL_NAME}}": f"{f['name']} ({skill_id})",
        "{{SKILL_DESCRIPTION}}": desc,
        "{{SKILL_TAGS}}": ", ".join(json.dumps(t) for t in ["video", "format", f["category"]]),
        "{{SKILL_ICON}}": f.get("skill_icon", "video"),
        "{{DATE}}": TODAY,
        "{{REQUIRES_SCENARIOS}}": ", ".join(json.dumps(s) for s in ["prompt-manager"]),
        "{{REQUIRES_COMMANDS}}": ", ".join(json.dumps(c) for c in ["prompt-manager skill read", "python3 tools/media-production/video_registry.py"]),
        "{{FORMAT_ID}}": f["id"],
        "{{USE_WHEN}}": f["promise"],
        "{{CATEGORY}}": f["category"],
        "{{PROMISE}}": f["promise"],
        "{{RUNTIME}}": f"{f['runtime_seconds']['min']:g}-{f['runtime_seconds']['max']:g} (default {f['runtime_seconds'].get('default', f['runtime_seconds']['max']):g})",
        "{{ASPECT}}": ", ".join(f["aspect_ratios"]),
        "{{CHANNELS}}": ", ".join(f["channels"]),
        "{{EVIDENCE}}": f["evidence_grade"],
        "{{HOOK_FIRST}}": f"{hook['first_seconds']:g}",
        "{{HOOK_ARCHETYPE}}": hook["archetype"],
        "{{HOOK_GUIDANCE}}": hook["guidance"],
        "{{STRUCTURE}}": render_structure(f),
        "{{VISUAL_GRAMMAR}}": f["visual_grammar"],
        "{{TYPOGRAPHY}}": f["typography"],
        "{{MOTION}}": f["motion"],
        "{{SOUND}}": f["sound"],
        "{{AESTHETICS}}": ", ".join(f"`{a}`" for a in f["design_aesthetics"]) or "none fixed; choose per brief",
        "{{QUALITY_RULES}}": bullet_list(f["quality_rules"]),
        "{{WORKFLOW}}": "\n".join(f"{i+1}. {s}" for i, s in enumerate(f.get("workflow", [
            "Resolve audience, promise, channel and approved evidence.",
            "Record the style card and build a beat map before generating assets.",
            "Produce, review at delivery size and repair verified defects.",
            "Export exact master, sidecars, manifest and provenance.",
        ]))),
        "{{DISCLOSURE}}": f["disclosure"],
        "{{FAILURE_MODES}}": bullet_list(f.get("failure_modes", [])),
        "{{SOURCES}}": bullet_list(f["sources"]),
        "{{TECHNOLOGIES}}": ", ".join(f"`{t}`" for t in f["technologies"]),
    }
    content = template
    for key, value in replacements.items():
        content = content.replace(key, value)
    content += "\n\n" + guidance_markdown() + f"\n\n<!-- generated from templates/video/formats/{f['id']}.json -->\n"
    requires = {"scenarios": ["prompt-manager"], "commands": ["prompt-manager skill read", "python3 tools/media-production/video_registry.py"]}
    sidecar = skill_sidecar(skill_id, skill_id, desc, ["practice"], f.get("skill_icon", "video"),
                            ["video", "format", f["category"]], requires)
    return content, sidecar


def load_capability_summaries() -> list[dict]:
    if not CAPABILITIES_DIR.is_dir():
        return []
    records = []
    for path in sorted(CAPABILITIES_DIR.glob("*.json")):
        try:
            data = json.loads(path.read_text(encoding="utf-8"))
        except json.JSONDecodeError:
            continue
        records.append({"id": data.get("id", path.stem), "skill": data.get("skill", f"video-{path.stem}")})
    return records


def render_category_skill(c: dict) -> tuple[str, dict]:
    skill_id = c["id"]
    fm = (
        "---\n"
        f"name: {json.dumps(skill_id)}\n"
        f"description: {json.dumps(c['description'])}\n"
        'license: "CC-BY-4.0"\n'
        "metadata:\n"
        '  kind: "skill"\n'
        "  schemaVersion: 1\n"
        f"  modes: {yaml_list(c.get('modes', ['practice']))}\n"
        f"  tags: {yaml_list(c.get('tags', []))}\n"
        f"  icon: {json.dumps(c.get('icon', 'video'))}\n"
        '  status: "active"\n'
        "  revision: 1\n"
        f'  createdAt: "{TODAY}T00:00:00Z"\n'
        f'  updatedAt: "{TODAY}T00:00:00Z"\n'
        "  requires:\n"
        f"    scenarios: {yaml_list(c.get('requires', {}).get('scenarios', []))}\n"
        f"    commands: {yaml_list(c.get('requires', {}).get('commands', []))}\n"
        "  origin:\n"
        '    kind: "authored"\n'
        "---\n"
    )
    body = f"## Practice focus: {c['name']}\n\n{c['description']}\n\n"
    body += "Read the format record before producing; formats are data in `templates/video/formats/` and generated type skills are `video-format-<id>`. Pick or show one with `python3 tools/media-production/video_registry.py pick|show`.\n\n"
    body += "Video concerns are split into small capability records in `templates/video/capabilities/` with generated skills: " + ", ".join(
        f"`{item.get('skill', 'video-' + item.get('id', '?'))}`" for item in load_capability_summaries()
    ) + ". Read the capability skill that owns the concern and choose the route that fits the destination; those skills are decision guides, not method mandates. Override a seeded route with `video_capabilities.py plan --set capability=route` and add a route/adapter/approach/format record when a recurring need is missing.\n\n"
    body += "### Production loop\n\n" + "\n".join(f"{i+1}. {s}" for i, s in enumerate(c["workflow"])) + "\n\n"
    body += "### Failure modes\n\n" + bullet_list(c["failure_modes"]) + "\n\n"
    body += "### Where the evidence lives\n\n" + bullet_list(c["sources"]) + "\n\n"
    body += "### Format routing\n\n"
    cat_doc = json.loads(CATEGORIES_FILE.read_text())
    for cat in cat_doc.get("categories", []):
        body += f"- `{cat['id']}` — {cat['name']} ({len(cat['formats'])} formats)\n"
    body += "\nKeep this skill thin: add formats to the registry and executable steps to `tools/media-production/`; do not paste format records here.\n"
    body += "\n" + guidance_markdown() + "\n"
    body += f"\n<!-- generated from templates/video/categories.json ({skill_id}) -->\n"
    sidecar = skill_sidecar(skill_id, skill_id, c["description"], c.get("modes", ["practice"]),
                            c.get("icon", "video"), c.get("tags", []), c.get("requires", {}))
    return fm + body, sidecar


def render_launch_skill(a: dict) -> tuple[str, dict]:
    skill_id = f"video-launch-{a['id']}"
    desc = f"Launch approach skill: {a['name']}. {a['thesis']} Use with launch-video and the scenario design-token extractor."
    template = LAUNCH_SKILL_TEMPLATE.read_text()
    replacements = {
        "{{SKILL_ID}}": skill_id,
        "{{SKILL_DESCRIPTION}}": desc,
        "{{SKILL_TAGS}}": ", ".join(json.dumps(t) for t in ["video", "launch", "approach", a["id"]]),
        "{{SKILL_ICON}}": "clapperboard",
        "{{DATE}}": TODAY,
        "{{REQUIRES_SCENARIOS}}": ", ".join(json.dumps(x) for x in ["prompt-manager", "brand-manager"]),
        "{{REQUIRES_COMMANDS}}": ", ".join(json.dumps(x) for x in [
            "python3 tools/media-production/video_capabilities.py plan",
            "python3 tools/media-production/launch_director.py scenario-style",
            "python3 tools/media-production/launch_director.py directions",
            "python3 tools/media-production/launch_director.py new-approach",
            "video-studio productions stage",
        ]),
        "{{APPROACH_NAME}}": a["name"],
        "{{THESIS}}": a["thesis"],
        "{{PROMISE}}": a["promise"],
        "{{APPROACH_ID}}": a["id"],
        "{{FORMAT_ID}}": a["format"],
        "{{SIGNATURE_MOVE}}": a["signature_move"],
        "{{DIALS}}": "\n".join(f"- **{k}:** {v}" for k, v in a["dials"].items()),
        "{{STRUCTURE}}": "\n".join(
            f"- **{b['role']}** ({b['seconds'][0]:g}-{b['seconds'][1]:g} s): {b['buys']} {b['guidance']}"
            for b in a["structure"]
        ),
        "{{SHOT_GRAMMAR}}": bullet_list(a["shot_grammar"]),
        "{{GROUND}}": a["ground"],
        "{{TYPOGRAPHY}}": a["typography"],
        "{{MOTION}}": a["motion"],
        "{{SOUND}}": a["sound"],
        "{{REQUIRED_ASSETS}}": ", ".join(a["required_assets"]),
        "{{TECHNOLOGIES}}": ", ".join(f"`{t}`" for t in a["technologies"]),
        "{{QUALITY_RULES}}": bullet_list(a["quality_rules"]),
        "{{FAILURE_MODES}}": bullet_list(a["failure_modes"]),
        "{{SOURCES}}": bullet_list(a["sources"]),
    }
    content = template
    for key, value in replacements.items():
        content = content.replace(key, value)
    content += "\n\n" + guidance_markdown()
    content += f"\n\n<!-- generated from templates/video/launch/approaches.json approach {a['id']} -->\n"
    requires = {"scenarios": ["prompt-manager", "brand-manager"], "commands": [
        "python3 tools/media-production/video_capabilities.py plan",
        "python3 tools/media-production/launch_director.py scenario-style",
        "python3 tools/media-production/launch_director.py directions",
        "python3 tools/media-production/launch_director.py new-approach",
        "video-studio productions stage",
    ]}
    sidecar = skill_sidecar(skill_id, skill_id, desc, ["practice"], "clapperboard",
                            ["video", "launch", "approach", a["id"]], requires)
    return content, sidecar


def render_style_skill(style: dict) -> tuple[str, dict]:
    skill_id = f"video-style-{style['id']}"
    categories = {c["id"]: c.get("label", c["id"]) for c in load_styles_doc().get("categories", [])}
    desc = f"Code-drawn film style: {style['name']}. {style['description']}"
    template = STYLE_SKILL_TEMPLATE.read_text(encoding="utf-8")
    replacements = {
        "{{SKILL_ID}}": skill_id,
        "{{SKILL_DESCRIPTION}}": desc,
        "{{SKILL_TAGS}}": ", ".join(json.dumps(t) for t in ["video", "style", "code-drawn", style["category"]]),
        "{{SKILL_ICON}}": "palette",
        "{{DATE}}": TODAY,
        "{{REQUIRES_SCENARIOS}}": ", ".join(json.dumps(x) for x in ["prompt-manager", "video-studio"]),
        "{{REQUIRES_COMMANDS}}": ", ".join(json.dumps(x) for x in [
            "python3 tools/media-production/video_registry.py styles show " + style["id"],
            "python3 tools/media-production/video_registry.py pick --format code-drawn-film --style " + style["id"],
            "python3 tools/media-production/html_film.py render --audit",
            "python3 tools/media-production/film.py check",
        ]),
        "{{STYLE_ID}}": style["id"],
        "{{STYLE_NAME}}": style["name"],
        "{{STYLE_DESCRIPTION}}": style["description"],
        "{{STYLE_PROMISE}}": style["promise"],
        "{{STYLE_CATEGORY}}": style["category"],
        "{{STYLE_CATEGORY_LABEL}}": categories.get(style["category"], style["category"]),
        "{{INVARIANTS}}": bullet_list(style["invariants"]),
        "{{PALETTE}}": ", ".join(f"{c.get('name', '')} `{c.get('hex', '')}`" for c in style["palette"]),
        "{{TYPOGRAPHY}}": style["typography"],
        "{{MOTION_GRAMMAR}}": style["motion_grammar"],
        "{{CAMERA}}": style["camera"],
        "{{SOUND_PALETTE}}": style["sound_palette"],
        "{{NATIVE_MOVES}}": "; ".join(style["native_moves"]),
        "{{CODE_TECHNIQUE}}": style["code_technique"],
        "{{STYLE_STATUS}}": style["status"],
        "{{NEEDS_IMAGE_GENERATION}}": str(style["needs_image_generation"]).lower(),
        "{{DEMO}}": style.get("demo", ""),
        "{{RENDERER_FAMILY}}": style["renderer_family"],
        "{{PITFALLS}}": bullet_list(style["pitfalls"]),
        "{{SOURCES}}": bullet_list(style["sources"]),
    }
    content = template
    for key, value in replacements.items():
        content = content.replace(key, value)
    content += "\n\n" + guidance_markdown() + f"\n\n<!-- generated from templates/video/styles/catalog.json style {style['id']} -->\n"
    requires = {
        "scenarios": ["prompt-manager", "video-studio"],
        "commands": [
            "python3 tools/media-production/video_registry.py styles show",
            "python3 tools/media-production/html_film.py render --audit",
        ],
    }
    sidecar = skill_sidecar(skill_id, skill_id, desc, ["practice"], "palette",
                            ["video", "style", "code-drawn", style["category"]], requires)
    return content, sidecar


def _join_refs(values, known=True) -> str:
    return ", ".join(f"`{v}`" for v in values) or "none fixed; choose per brief"


def _format_refs(values) -> str:
    """Render format ids as their generated skill id (so the reference is real) when one exists."""
    by_id = {f["id"]: f for f in load_formats()}
    parts = []
    for v in values:
        fmt = by_id.get(v)
        if fmt is not None and fmt.get("generate_skill"):
            parts.append(f"`video-format-{v}`")
        else:
            parts.append(v)
    return ", ".join(parts) or "none fixed; choose per brief"


def render_channel_skill(channel: dict) -> tuple[str, dict]:
    skill_id = f"video-channel-{channel['id']}"
    desc = f"Reference channel decomposition: {channel['name']}. {channel['promise']}"
    template = CHANNEL_SKILL_TEMPLATE.read_text(encoding="utf-8")
    routes = channel.get("routes") or {}
    runtime = channel["runtime"]
    replacements = {
        "{{SKILL_ID}}": skill_id,
        "{{SKILL_DESCRIPTION}}": desc,
        "{{SKILL_TAGS}}": ", ".join(json.dumps(t) for t in ["video", "channel", channel["kind"]]),
        "{{SKILL_ICON}}": "youtube",
        "{{DATE}}": TODAY,
        "{{REQUIRES_SCENARIOS}}": ", ".join(json.dumps(x) for x in ["prompt-manager", "video-studio"]),
        "{{REQUIRES_COMMANDS}}": ", ".join(json.dumps(x) for x in [
            "python3 tools/media-production/video_registry.py channels show " + channel["id"],
            "python3 tools/media-production/video_registry.py channels list",
            "python3 tools/media-production/video_capabilities.py plan",
        ]),
        "{{CHANNEL_ID}}": channel["id"],
        "{{CHANNEL_NAME}}": channel["name"],
        "{{KIND}}": channel["kind"],
        "{{URL}}": channel.get("url", ""),
        "{{PROMISE}}": channel["promise"],
        "{{AUDIENCE}}": channel["audience"],
        "{{RUNTIME}}": f"{runtime['min']:g}-{runtime['max']:g} s",
        "{{TOPIC_SELECTION}}": channel["topic_selection"],
        "{{NARRATIVE}}": channel["narrative"],
        "{{AUDIO}}": channel["audio"],
        "{{VISUAL_GRAMMAR}}": channel["visual_grammar"],
        "{{PACING}}": channel["pacing"],
        "{{PACKAGING}}": channel["packaging"],
        "{{SIGNATURE_DEVICES}}": bullet_list(channel["signature_devices"]),
        "{{COPY_WITHOUT}}": bullet_list(channel["copy_without"]),
        "{{FORMATS}}": _format_refs(routes.get("formats", [])),
        "{{STYLES}}": _join_refs(routes.get("styles", [])),
        "{{CAPABILITIES}}": _join_refs(routes.get("capabilities", [])),
        "{{ADAPTERS}}": _join_refs(routes.get("adapters", [])),
        "{{SOURCES}}": bullet_list(channel["sources"]),
    }
    content = template
    for key, value in replacements.items():
        content = content.replace(key, value)
    content += "\n\n" + guidance_markdown() + f"\n\n<!-- generated from templates/video/channels/{channel['id']}.json -->\n"
    requires = {"scenarios": ["prompt-manager", "video-studio"], "commands": [
        "python3 tools/media-production/video_registry.py channels show",
        "python3 tools/media-production/video_capabilities.py plan",
    ]}
    sidecar = skill_sidecar(skill_id, skill_id, desc, ["practice"], "youtube",
                            ["video", "channel", channel["kind"]], requires)
    return content, sidecar


def render_kit_skill(kit: dict) -> tuple[str, dict]:
    skill_id = f"video-kit-{kit['id']}"
    desc = f"Production kit: {kit['name']}. {kit['promise']}"
    template = KIT_SKILL_TEMPLATE.read_text(encoding="utf-8")
    runtime = kit["runtime"]
    replacements = {
        "{{SKILL_ID}}": skill_id,
        "{{SKILL_DESCRIPTION}}": desc,
        "{{SKILL_TAGS}}": ", ".join(json.dumps(t) for t in ["video", "kit", kit["kind"]]),
        "{{SKILL_ICON}}": "boxes",
        "{{DATE}}": TODAY,
        "{{REQUIRES_SCENARIOS}}": ", ".join(json.dumps(x) for x in ["prompt-manager", "video-studio"]),
        "{{REQUIRES_COMMANDS}}": ", ".join(json.dumps(x) for x in [
            "python3 tools/media-production/video_registry.py kits show " + kit["id"],
            "python3 tools/media-production/video_capabilities.py plan",
            "video-studio productions create",
        ]),
        "{{KIT_ID}}": kit["id"],
        "{{KIT_NAME}}": kit["name"],
        "{{KIND}}": kit["kind"],
        "{{PROMISE}}": kit["promise"],
        "{{AUDIENCE}}": kit["audience"],
        "{{OBJECTIVE}}": kit["objective"],
        "{{RUNTIME}}": f"{runtime['min']:g}-{runtime['max']:g} s",
        "{{ADAPTERS}}": _join_refs(kit["adapters"]),
        "{{FORMATS}}": _format_refs(kit["formats"]),
        "{{STYLES}}": _join_refs(kit["styles"]),
        "{{CAPABILITIES}}": _join_refs(kit["capabilities"]),
        "{{TOOLS}}": bullet_list(kit["tools"]),
        "{{PREREQUISITES}}": bullet_list(kit["prerequisites"]),
        "{{RESEARCH}}": bullet_list(kit["research"]),
        "{{EVIDENCE}}": bullet_list(kit["evidence"]),
        "{{FAILURE_MODES}}": bullet_list(kit["failure_modes"]),
        "{{SOURCES}}": bullet_list(kit["sources"]),
    }
    content = template
    for key, value in replacements.items():
        content = content.replace(key, value)
    content += "\n\n" + guidance_markdown() + f"\n\n<!-- generated from templates/video/kits/{kit['id']}.json -->\n"
    requires = {"scenarios": ["prompt-manager", "video-studio"], "commands": [
        "python3 tools/media-production/video_registry.py kits show",
        "python3 tools/media-production/video_capabilities.py plan",
    ]}
    sidecar = skill_sidecar(skill_id, skill_id, desc, ["practice"], "boxes",
                            ["video", "kit", kit["kind"]], requires)
    return content, sidecar


def channels_command(args) -> int:
    channels = load_channels()
    action = getattr(args, "channel_action", "list") or "list"
    if args.kind:
        channels = [c for c in channels if c["kind"] == args.kind]
    if action == "list":
        for channel in channels:
            r = channel["runtime"]
            print(f"{channel['id']:<26} {channel['kind']:<14} {r['min']:>4}-{r['max']:<4}s  {channel['name']}")
        return 0
    if action == "show":
        if not args.id:
            raise SystemExit("usage: video_registry.py channels show <id>")
        channel = next((c for c in channels if c["id"] == args.id), None)
        if channel is None:
            raise SystemExit(f"unknown channel {args.id!r}; run `channels list` to see ids")
        print(json.dumps({k: v for k, v in channel.items() if not k.startswith("_")}, indent=2, ensure_ascii=False))
        return 0
    raise SystemExit(f"unknown channels action {action!r}")


def kits_command(args) -> int:
    kits = load_kits()
    action = getattr(args, "kit_action", "list") or "list"
    if args.kind:
        kits = [k for k in kits if k["kind"] == args.kind]
    if action == "list":
        for kit in kits:
            r = kit["runtime"]
            print(f"{kit['id']:<26} {kit['kind']:<14} {r['min']:>4}-{r['max']:<4}s  {kit['name']}")
        return 0
    if action == "show":
        if not args.id:
            raise SystemExit("usage: video_registry.py kits show <id>")
        kit = next((k for k in kits if k["id"] == args.id), None)
        if kit is None:
            raise SystemExit(f"unknown kit {args.id!r}; run `kits list` to see ids")
        print(json.dumps({k: v for k, v in kit.items() if not k.startswith("_")}, indent=2, ensure_ascii=False))
        return 0
    raise SystemExit(f"unknown kits action {action!r}")


def styles_command(args) -> int:
    styles = load_styles()
    action = getattr(args, "style_action", "list") or "list"
    if action == "list":
        if args.category:
            styles = [s for s in styles if s["category"] == args.category]
        if args.status:
            styles = [s for s in styles if s["status"] == args.status]
        for style in styles:
            print(f"{style['id']:<22} {style['category']:<18} {style['status']:<12} {style['name']}")
        return 0
    if action == "show":
        if not args.id:
            raise SystemExit("usage: video_registry.py styles show <id>")
        style = next((s for s in styles if s["id"] == args.id), None)
        if style is None:
            raise SystemExit(f"unknown style {args.id!r}; run `styles list` to see ids")
        print(json.dumps(style, indent=2, ensure_ascii=False))
        return 0
    if action == "pick":
        pool = [s for s in styles if s["status"] != "retired"]
        if args.category:
            pool = [s for s in pool if s["category"] == args.category]
        if not pool:
            raise SystemExit("no styles match those filters")
        rng = random.Random(args.seed if getattr(args, "seed", None) is not None else 1)
        style = rng.choice(pool)
        if getattr(args, "json", False):
            print(json.dumps(style, indent=2, ensure_ascii=False))
        else:
            print(f"{style['id']} — {style['name']} ({style['category']}, {style['status']})")
        return 0
    raise SystemExit(f"unknown styles action {action!r}")


def new_style(args) -> int:
    doc = load_styles_doc()
    sid = args.id
    if not re.match(r"^[a-z0-9]+(?:-[a-z0-9]+)*$", sid):
        raise SystemExit("style id must be kebab-case")
    if any(s.get("id") == sid for s in doc.get("styles", [])):
        raise SystemExit(f"style {sid!r} already exists")
    categories = [c.get("id") for c in doc.get("categories", [])]
    if args.category not in categories:
        raise SystemExit(f"unknown category {args.category!r}; choose from {', '.join(categories)}")
    record = {
        "id": sid,
        "name": args.name or sid.replace("-", " ").title(),
        "category": args.category,
        "description": "TODO: one concrete sentence describing the fixed visual world.",
        "promise": "TODO: what a viewer feels or understands from this style.",
        "invariants": ["TODO: invariant 1", "TODO: invariant 2", "TODO: invariant 3", "TODO: invariant 4"],
        "palette": [{"name": "ground", "hex": "#111214"}, {"name": "ink", "hex": "#f4f1e8"}],
        "typography": "TODO: display/body type behaviour and size rules.",
        "motion_grammar": "TODO: how things enter, move and resolve.",
        "camera": "TODO: camera/framing behaviour.",
        "native_moves": ["TODO: medium-native move 1", "TODO: medium-native move 2"],
        "sound_palette": "TODO: material-matched sound palette.",
        "code_technique": "TODO: deterministic rendering technique (SVG/Canvas/HTML).",
        "pitfalls": ["TODO: failure 1", "TODO: failure 2", "TODO: failure 3"],
        "needs_image_generation": False,
        "renderer_family": args.renderer_family or sid,
        "demo": "TODO: describe the first proof film or mark incubating.",
        "status": "incubating",
        "sources": ["TODO: source reference or evidence path"],
    }
    doc.setdefault("styles", []).append(record)
    STYLES_FILE.write_text(json.dumps(doc, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    print(f"added style {sid!r} to templates/video/styles/catalog.json; fill TODOs, then validate and sync-skills")
    return 0


def sync_skills(_args) -> int:
    errors = validate()
    if errors:
        for e in errors:
            print("ERROR:", e, file=sys.stderr)
        return 1
    changed = []
    for f in load_formats():
        if not f.get("generate_skill"):
            continue
        skill_id = f"video-format-{f['id']}"
        md, sidecar = render_format_skill(f)
        d = SKILLS_DIR / skill_id
        if write_if_changed(d / "SKILL.md", md):
            changed.append(skill_id)
        if write_if_changed(d / "skill.json", json.dumps(sidecar, indent=2) + "\n"):
            changed.append(skill_id + " (sidecar)")
    categories = json.loads(CATEGORIES_FILE.read_text())
    for c in categories.get("skills", []):
        md, sidecar = render_category_skill(c)
        d = SKILLS_DIR / c["id"]
        if write_if_changed(d / "SKILL.md", md):
            changed.append(c["id"])
        if write_if_changed(d / "skill.json", json.dumps(sidecar, indent=2) + "\n"):
            changed.append(c["id"] + " (sidecar)")
    for approach in load_launch_approaches():
        skill_id = f"video-launch-{approach['id']}"
        md, sidecar = render_launch_skill(approach)
        d = SKILLS_DIR / skill_id
        if write_if_changed(d / "SKILL.md", md):
            changed.append(skill_id)
        if write_if_changed(d / "skill.json", json.dumps(sidecar, indent=2) + "\n"):
            changed.append(skill_id + " (sidecar)")
    for style in load_styles():
        if style.get("status") == "retired":
            continue
        skill_id = f"video-style-{style['id']}"
        md, sidecar = render_style_skill(style)
        d = SKILLS_DIR / skill_id
        if write_if_changed(d / "SKILL.md", md):
            changed.append(skill_id)
        if write_if_changed(d / "skill.json", json.dumps(sidecar, indent=2) + "\n"):
            changed.append(skill_id + " (sidecar)")
    for channel in load_channels():
        skill_id = f"video-channel-{channel['id']}"
        md, sidecar = render_channel_skill(channel)
        d = SKILLS_DIR / skill_id
        if write_if_changed(d / "SKILL.md", md):
            changed.append(skill_id)
        if write_if_changed(d / "skill.json", json.dumps(sidecar, indent=2) + "\n"):
            changed.append(skill_id + " (sidecar)")
    for kit in load_kits():
        skill_id = f"video-kit-{kit['id']}"
        md, sidecar = render_kit_skill(kit)
        d = SKILLS_DIR / skill_id
        if write_if_changed(d / "SKILL.md", md):
            changed.append(skill_id)
        if write_if_changed(d / "skill.json", json.dumps(sidecar, indent=2) + "\n"):
            changed.append(skill_id + " (sidecar)")
    local = str(Path(__file__).resolve().parent)
    if local not in sys.path:
        sys.path.insert(0, local)
    import video_capabilities
    changed.extend(video_capabilities.sync_skill_files())
    print(f"validated {len(load_formats())} formats, {len(load_launch_approaches())} launch approaches, "
          f"{len(load_styles())} film styles, {len(load_channels())} reference channels, {len(load_kits())} production kits "
          f"and {len(load_capability_summaries())} video capabilities; changed {len(changed)} files")
    for c in changed:
        print("  wrote", c)
    return 0


def new_adapter(args) -> int:
    aid = args.id
    if not re.match(r"^[a-z0-9]+(?:-[a-z0-9]+)*$", aid):
        raise SystemExit("id must be kebab-case")
    kinds = {"compositor", "renderer", "capture", "game-production", "script", "audio", "asset", "design", "library"}
    if args.kind not in kinds:
        raise SystemExit(f"kind must be one of {', '.join(sorted(kinds))}")
    path = ADAPTERS_DIR / f"{aid}.json"
    if path.exists():
        raise SystemExit(f"{path} already exists")
    record = {
        "schema": "vrooli.video.adapter/v1",
        "id": aid,
        "name": args.name or aid.replace("-", " ").title(),
        "kind": args.kind,
        "owner_type": args.owner_type,
        "owner": args.owner,
        "description": args.description or f"TODO: describe {args.name or aid} and its route to real output.",
        "capabilities": ["TODO: capability"],
        "inputs": ["TODO: input"],
        "outputs": ["TODO: output"],
        "aspect_ratios": ["16:9", "9:16", "1:1", "4:5"],
        "deterministic_seed": True,
        "source_project_export": True,
        "render_receipts": True,
        "cost": "local",
        "status": "planned",
        "notes": "TODO: command/entrypoint, limits and evidence. Status starts planned until a real proof/receipt exists.",
    }
    path.write_text(json.dumps(record, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    print(f"created {path.relative_to(ROOT) if path.is_relative_to(ROOT) else path}; edit fields, validate, sync-skills, then add a capability route referencing adapter {aid!r}")
    return 0


def new_format(args) -> int:
    fid = args.id
    if not re.match(r"^[a-z0-9]+(?:-[a-z0-9]+)*$", fid):
        raise SystemExit("id must be kebab-case")
    path = FORMATS_DIR / f"{fid}.json"
    if path.exists():
        raise SystemExit(f"{path} already exists")
    example = get_format(args.from_format or "ui-launch-film")
    record = {k: v for k, v in example.items() if not k.startswith("_")}
    record.update({
        "id": fid,
        "name": args.name or fid.replace("-", " ").title(),
        "category": args.category or example["category"],
        "description": f"TODO: describe {args.name or fid} in one sentence.",
        "promise": "TODO: the viewer outcome after one watch.",
        "generate_skill": args.generate_skill,
    })
    path.write_text(json.dumps(record, indent=2) + "\n")
    print(f"created {path.relative_to(ROOT)}; edit the fields, run validate, then sync-skills")
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="cmd", required=True)
    p = sub.add_parser("validate")
    p.set_defaults(func=lambda a: validate_report())
    p = sub.add_parser("list")
    p.add_argument("--category")
    p.set_defaults(func=list_formats)
    p = sub.add_parser("show")
    p.add_argument("id")
    p.set_defaults(func=show)
    p = sub.add_parser("pick")
    p.add_argument("--seed", type=int, default=None)
    p.add_argument("--category")
    p.add_argument("--format")
    p.add_argument("--style", help="Optional code-drawn style id to include on the card")
    p.set_defaults(func=pick)
    p = sub.add_parser("styles", help="List, show or pick code-drawn film styles")
    p.add_argument("style_action", nargs="?", choices=["list", "show", "pick"], default="list")
    p.add_argument("id", nargs="?")
    p.add_argument("--category")
    p.add_argument("--status")
    p.add_argument("--seed", type=int, default=1)
    p.add_argument("--json", action="store_true")
    p.set_defaults(func=styles_command)
    p = sub.add_parser("new-style", help="Scaffold a new code-drawn film style record")
    p.add_argument("id")
    p.add_argument("--name")
    p.add_argument("--category", required=True)
    p.add_argument("--renderer-family")
    p.set_defaults(func=new_style)
    p = sub.add_parser("channels", help="List or show reference-channel decompositions")
    p.add_argument("channel_action", nargs="?", choices=["list", "show"], default="list")
    p.add_argument("id", nargs="?")
    p.add_argument("--kind")
    p.set_defaults(func=channels_command)
    p = sub.add_parser("kits", help="List or show production kits")
    p.add_argument("kit_action", nargs="?", choices=["list", "show"], default="list")
    p.add_argument("id", nargs="?")
    p.add_argument("--kind")
    p.set_defaults(func=kits_command)
    p = sub.add_parser("sync-skills")
    p.set_defaults(func=sync_skills)
    p = sub.add_parser("new-adapter", help="Scaffold a new technology adapter record")
    p.add_argument("id")
    p.add_argument("--name")
    p.add_argument("--kind", required=True)
    p.add_argument("--owner-type", default="local", choices=["local", "scenario"])
    p.add_argument("--owner", default="vrooli")
    p.add_argument("--description")
    p.set_defaults(func=new_adapter)
    p = sub.add_parser("new-format")
    p.add_argument("id")
    p.add_argument("--name")
    p.add_argument("--category")
    p.add_argument("--from-format")
    p.add_argument("--generate-skill", action="store_true")
    p.set_defaults(func=new_format)
    args = parser.parse_args()
    return args.func(args)


def validate_report() -> int:
    errors = validate()
    if errors:
        for e in errors:
            print("ERROR:", e, file=sys.stderr)
        return 1
    formats = load_formats()
    print(f"ok: {len(formats)} formats, {len(load_launch_approaches())} launch approaches, {len(load_styles())} film styles, "
          f"{len(load_channels())} reference channels, {len(load_kits())} production kits, "
          f"{len(load_capability_summaries())} video capabilities and {len(load_adapters())} technology adapters valid")
    return 0


def list_formats(args) -> int:
    formats = load_formats()
    if args.category:
        formats = [f for f in formats if f["category"] == args.category]
    for f in formats:
        print(format_summary(f))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
