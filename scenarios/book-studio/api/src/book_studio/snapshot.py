"""Immutable production snapshots for retained Book Studio editions.

A snapshot answers the agent-facing question "how was this exact book made?"
It joins the evidence scattered across source/template-plan/package manifests,
cover receipts, scene provenance, generation runs and audit results into one
queryable, content-hashed record. Historical editions are captured honestly
with explicit unknown fields instead of invented values.
"""
from __future__ import annotations

import argparse
import hashlib
import json
from pathlib import Path
import re
import sys
from typing import Any

from .editions import digest

SNAPSHOT_SCHEMA = "book-studio.production-snapshot.v1"
EDITION_ID = re.compile(r"^[0-9a-f]{64}$")
SCENARIO_ROOT = Path(__file__).resolve().parents[3]
DEFAULT_QUALITY_CONFIG = SCENARIO_ROOT / "config" / "quality.json"


def default_quality_dir() -> Path:
    return Path.home() / ".vrooli" / "data" / "vrooli" / "book-studio" / "quality"


def default_store_dir() -> Path:
    return Path.home() / ".vrooli" / "data" / "vrooli" / "book-studio" / "editions"


def load_quality_config(path: Path | None = None) -> dict[str, Any]:
    config_path = Path(path) if path else DEFAULT_QUALITY_CONFIG
    data = json.loads(config_path.read_text(encoding="utf-8"))
    if not isinstance(data, dict) or data.get("schema_version") != 1:
        raise ValueError("quality config must be a schema_version 1 object")
    return data


def canonical_json(value: Any) -> str:
    return json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":"))


def canonical_digest(value: Any) -> str:
    return hashlib.sha256(canonical_json(value).encode("utf-8")).hexdigest()


def _read_json(path: Path) -> Any:
    if not path.is_file():
        return None
    try:
        return json.loads(path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError):
        return None


def _dict(value: Any) -> dict[str, Any]:
    return value if isinstance(value, dict) else {}


def _list(value: Any) -> list[Any]:
    return value if isinstance(value, list) else []


def _unique(values: list[Any]) -> list[Any]:
    seen: set[str] = set()
    rows: list[Any] = []
    for value in values:
        if value in (None, ""):
            continue
        key = canonical_json(value)
        if key in seen:
            continue
        seen.add(key)
        rows.append(value)
    return rows


def _slug(value: str) -> str:
    return re.sub(r"[^a-z0-9]+", "-", value.lower()).strip("-")


def _font_key(font: dict[str, Any]) -> str | None:
    if font.get("id"):
        return str(font["id"])
    family = font.get("family")
    return _slug(str(family)) if isinstance(family, str) and family.strip() else None


def _normalise_form(form: Any, sources: Any = None) -> list[dict[str, Any]]:
    if not isinstance(form, dict):
        return []
    source_map = _dict(sources)
    rows: list[dict[str, Any]] = []
    for axis in sorted(form):
        raw = form[axis]
        source = source_map.get(axis)
        if isinstance(raw, dict):
            option = raw.get("option")
            if raw.get("value") is not None and option is None:
                option = raw.get("value")
            if source is None:
                source = raw.get("source")
            prompt = raw.get("prompt")
        else:
            option, prompt = raw, None
        record: dict[str, Any] = {
            "axis": str(axis),
            "value": option,
            "source": source if isinstance(source, str) and source else "unrecorded",
        }
        if isinstance(prompt, str) and prompt:
            record["prompt"] = prompt
        rows.append(record)
    return rows


def _cover_receipts(edition_dir: Path) -> list[dict[str, Any]]:
    covers: list[dict[str, Any]] = []
    for path in sorted((edition_dir / "covers").glob("*.receipt.json")):
        receipt = _read_json(path)
        if not isinstance(receipt, dict):
            continue
        direction = _dict(receipt.get("generated_direction"))
        slug = path.name.removesuffix(".receipt.json")
        fonts = {}
        for role in ("display", "body"):
            font = _dict(_dict(direction.get("fonts")).get(role))
            if font:
                fonts[role] = {
                    "id": font.get("id"),
                    "family": font.get("family"),
                    "license": font.get("license"),
                    "sha256": font.get("sha256"),
                }
        zone = _dict(direction.get("title_zone"))
        covers.append({
            "name": slug,
            "style_id": direction.get("style_id"),
            "style_name": direction.get("style_name"),
            "art_sha256": direction.get("art_sha256"),
            "processed_art_sha256": direction.get("processed_art_sha256"),
            "pdf_sha256": receipt.get("pdf_sha256"),
            "interior_pdf_sha256": _dict(receipt.get("inputs")).get("interior_pdf_sha256"),
            "palette": _dict(direction.get("palette")),
            "fonts": fonts,
            "title_layout": direction.get("title_layout"),
            "title_zone": zone,
            "zone_contrast": direction.get("zone_contrast"),
            "raw_zone_contrast": direction.get("raw_zone_contrast"),
            "needs_title_wash": direction.get("needs_title_wash"),
            "image_effects": _list(direction.get("image_effects")),
            "aesthetic_refs": _list(direction.get("aesthetic_refs")),
            "physical_proof_status": receipt.get("physical_proof_status") or "not_recorded",
            "trim": _dict(receipt.get("trim")),
            "geometry": _dict(receipt.get("geometry")),
            "form": [],
        })
    return covers


def _direction_files(edition_dir: Path, folder: str, role: str) -> list[dict[str, Any]]:
    rows = []
    for path in sorted((edition_dir / folder).glob("*.json")):
        item = _read_json(path)
        if not isinstance(item, dict):
            continue
        rows.append({
            "file": f"{folder}/{path.name}",
            "role": role,
            "style_id": item.get("style_id"),
            "style_name": item.get("style_name"),
            "seed": item.get("seed") or _dict(item.get("provenance")).get("seed"),
            "route": _dict(item.get("route")).get("id"),
            "prompt_sha256": _dict(item.get("provenance")).get("prompt_sha256"),
            "negative_sha256": _dict(item.get("provenance")).get("negative_sha256"),
            "aesthetic_refs": _list(item.get("aesthetic_refs")),
            "form": _normalise_form(item.get("form"), item.get("form_axis_sources")),
            "image_tools_preset": _dict(item.get("image_tools")).get("preset_id"),
            "checks": _list(item.get("checks")),
            "evidence": _list(item.get("evidence")),
            "defaults_why": item.get("defaults_why"),
            "preview_size_px": {
                "width": _dict(item.get("output")).get("width_px"),
                "height": _dict(item.get("output")).get("height_px"),
            },
        })
    return rows


def _scene_rows(source: dict[str, Any], edition_dir: Path) -> list[dict[str, Any]]:
    scene_prov = _dict(_read_json(edition_dir / "scene-provenance.json"))
    provenance = _dict(source.get("provenance"))
    runs = _list(provenance.get("generation_runs"))
    runs_by_asset: dict[str, dict[str, Any]] = {}
    runs_by_sha: dict[str, dict[str, Any]] = {}
    for run in runs:
        if not isinstance(run, dict):
            continue
        if isinstance(run.get("output_asset"), str):
            runs_by_asset[run["output_asset"]] = run
        for key in ("print_sha256", "output_sha256"):
            if isinstance(run.get(key), str):
                runs_by_sha[run[key]] = run

    rows: list[dict[str, Any]] = []
    seen: dict[str, int] = {}
    for spread in _list(source.get("spreads")):
        if not isinstance(spread, dict):
            continue
        art = _dict(spread.get("art_reference"))
        if not art.get("path") and not art.get("sha256"):
            continue
        identity = str(art.get("sha256") or art.get("path"))
        if identity in seen:
            rows[seen[identity]]["spreads"].append(spread.get("id"))
            continue
        index = len(rows)
        seen[identity] = index
        path = str(art.get("path") or "")
        scene_key = next(
            (key for key, value in scene_prov.items()
             if isinstance(value, dict) and (
                 value.get("asset_path") == path or value.get("asset_sha256") in {art.get("sha256"), art.get("source_raw_sha256")})),
            None,
        )
        scene = _dict(scene_prov.get(scene_key)) if scene_key else {}
        run = runs_by_asset.get(path) or runs_by_sha.get(str(art.get("sha256"))) or runs_by_sha.get(str(art.get("source_raw_sha256"))) or {}
        form = art.get("form") if isinstance(art.get("form"), dict) else scene.get("form")
        form_rows = _normalise_form(form, art.get("form_axis_sources") or scene.get("form_axis_sources"))
        rows.append({
            "id": scene_key or f"scene-{index + 1}",
            "spreads": [spread.get("id")],
            "asset": path,
            "asset_sha256": art.get("sha256") or scene.get("asset_sha256"),
            "raw_sha256": art.get("source_raw_sha256") or scene.get("raw_sha256") or run.get("output_sha256"),
            "print_sha256": run.get("print_sha256"),
            "style_id": art.get("source_style_id") or scene.get("style_id") or run.get("style_id"),
            "style_name": art.get("source_style_name") or scene.get("style_name"),
            "route": run.get("route") or art.get("route"),
            "model": art.get("model") or scene.get("model") or run.get("model"),
            "tier": art.get("runtime_tier") or scene.get("tier") or run.get("tier"),
            "execution_device": art.get("execution_device") or scene.get("execution_device"),
            "job_id": art.get("source_job_id") or scene.get("job_id") or run.get("job_id"),
            "seed": art.get("seed") or scene.get("seed") or run.get("seed"),
            "prompt": art.get("prompt") or scene.get("prompt"),
            "prompt_sha256": art.get("prompt_sha256") or scene.get("prompt_sha256") or run.get("prompt_sha256"),
            "negative_sha256": art.get("negative_sha256") or scene.get("negative_sha256"),
            "aesthetic_refs": _list(art.get("aesthetic_refs") or scene.get("aesthetic_refs")),
            "form": form_rows,
            "generated_at": art.get("generated_at") or scene.get("generated_at") or run.get("date"),
            "dimensions_px": run.get("dimensions_px"),
            "dpi": art.get("dpi") or run.get("dpi"),
            "print_box_in": art.get("print_box_in") or scene.get("print_box_in"),
            "alt": art.get("alt") or scene.get("alt"),
            "rights": art.get("rights") or scene.get("rights"),
        })
    return rows


def _cover_forms(covers: list[dict[str, Any]], directions: list[dict[str, Any]]) -> None:
    if not directions:
        return
    by_style: dict[str, list[dict[str, Any]]] = {}
    for direction in directions:
        if direction.get("style_id"):
            by_style.setdefault(direction["style_id"], []).append(direction)
    for cover in covers:
        candidates = by_style.get(cover.get("style_id") or "", [])
        if not candidates:
            continue
        # A cover receipt does not carry the form; match first direction in file order.
        cover["form"] = candidates[0].get("form") or []
        cover["seed"] = candidates[0].get("seed")
        cover["route"] = candidates[0].get("route")
        cover["prompt_sha256"] = candidates[0].get("prompt_sha256")
        cover["negative_sha256"] = candidates[0].get("negative_sha256")


def _illustration_forms(illustrations: list[dict[str, Any]], directions: list[dict[str, Any]]) -> None:
    """Join art-direction form choices to illustrations when directions are retained."""
    if not directions:
        return
    by_style: dict[str, list[dict[str, Any]]] = {}
    for direction in directions:
        if direction.get("style_id"):
            by_style.setdefault(direction["style_id"], []).append(direction)
    for illustration in illustrations:
        candidates = by_style.get(illustration.get("style_id") or "", [])
        if not candidates:
            continue
        direction = candidates.pop(0)
        recorded = illustration.get("form") or []
        if not recorded or all(row.get("source") == "unrecorded" for row in recorded):
            illustration["form"] = direction.get("form") or recorded
        for key in ("seed", "route", "prompt_sha256", "negative_sha256"):
            if not illustration.get(key) and direction.get(key) is not None:
                illustration[key] = direction.get(key)


def _figure_rows(engine_manifest: dict[str, Any], source: dict[str, Any]) -> list[dict[str, Any]]:
    """Legacy/flow-path figures retained in engine-manifest or source provenance."""
    rows: list[dict[str, Any]] = []
    for origin_name, figures in (("engine-manifest.json", _list(engine_manifest.get("figures"))),
                                 ("source.json", _list(source.get("figures")))):
        for index, figure in enumerate(figures):
            if not isinstance(figure, dict):
                continue
            route = figure.get("route")
            if isinstance(route, dict):
                route = route.get("id")
            rows.append({
                "id": str(figure.get("id") or f"figure-{index + 1}"),
                "spreads": [],
                "placements": _list(figure.get("usages")),
                "asset": figure.get("path") or figure.get("asset"),
                "asset_sha256": figure.get("sha256") or figure.get("asset_sha256"),
                "raw_sha256": figure.get("source_raw_sha256") or figure.get("raw_sha256"),
                "print_sha256": figure.get("print_sha256"),
                "style_id": figure.get("style_id") or figure.get("source_style_id"),
                "style_name": figure.get("style_name") or figure.get("source_style_name"),
                "route": route,
                "model": figure.get("model"),
                "tier": figure.get("runtime_tier") or figure.get("tier"),
                "execution_device": figure.get("execution_device"),
                "job_id": figure.get("job_id") or figure.get("source_job_id"),
                "seed": figure.get("seed"),
                "prompt": figure.get("prompt"),
                "prompt_sha256": figure.get("prompt_sha256"),
                "negative_sha256": figure.get("negative_sha256"),
                "aesthetic_refs": _list(figure.get("aesthetic_refs")),
                "form": _normalise_form(figure.get("form"), figure.get("form_axis_sources")),
                "generated_at": figure.get("generated_at") or figure.get("date"),
                "dimensions_px": figure.get("dimensions_px"),
                "dpi": figure.get("declared_dpi") or figure.get("dpi"),
                "print_box_in": figure.get("print_box_in"),
                "alt": figure.get("alt"),
                "origin": figure.get("origin"),
                "rights": figure.get("rights"),
                "source": origin_name,
            })
    return rows


def _merge_illustrations(base: list[dict[str, Any]], extra: list[dict[str, Any]]) -> list[dict[str, Any]]:
    seen = {
        str(item.get("asset_sha256") or item.get("asset") or item.get("id"))
        for item in base
    }
    merged = list(base)
    for item in extra:
        identity = str(item.get("asset_sha256") or item.get("asset") or item.get("id"))
        if identity in seen:
            continue
        seen.add(identity)
        merged.append(item)
    return merged


def _legacy_fonts(customization: dict[str, Any]) -> list[dict[str, Any]]:
    cover = _dict(customization.get("cover"))
    pairing = _dict(cover.get("type_pairing"))
    style = _dict(customization.get("style"))
    rows: list[dict[str, Any]] = []
    for role, family in (("display", pairing.get("display")), ("body", pairing.get("body"))):
        if isinstance(family, str) and family.strip():
            rows.append({
                "role": f"legacy:{role}", "id": _slug(family), "family": family.strip(),
                "license": None, "sha256": None, "source": "customization.json",
            })
    if isinstance(style.get("font_family"), str) and style["font_family"].strip():
        family = style["font_family"].strip()
        if not any(row.get("family") == family for row in rows):
            rows.append({
                "role": "legacy:body", "id": _slug(family), "family": family,
                "license": None, "sha256": None, "source": "customization.json",
            })
    return rows


def _needs_job_id(illustration: dict[str, Any]) -> bool:
    model = str(illustration.get("model") or "").lower()
    route = str(illustration.get("route") or "").lower()
    origin = str(illustration.get("origin") or "").lower()
    return "flux" in model or "image-tools" in route or "image-tools" in origin or "ai-generated" in origin


def _audit_evidence(audit: dict[str, Any]) -> dict[str, Any]:
    checks = _dict(audit.get("checks"))
    failed: list[str] = []
    notices: list[str] = []
    passed: list[str] = []
    for key, value in checks.items():
        if isinstance(value, dict):
            state = value.get("passed")
        else:
            state = value
        if state is True:
            passed.append(key)
        elif state is False:
            failed.append(key)
        elif state is None:
            notices.append(key)
    return {
        "present": bool(audit),
        "passed": audit.get("passed"),
        "failures": _list(audit.get("failures")),
        "warnings": _list(audit.get("warnings")),
        "checks": checks,
        "checks_passed": sorted(passed),
        "checks_failed": sorted(set(failed + [str(item) for item in _list(audit.get("failures")) if isinstance(item, str)])),
        "checks_notice": sorted(notices),
    }


def _deliverable_evidence(store_dir: Path, edition_id: str) -> dict[str, Any] | None:
    root = store_dir / ".deliverables"
    if not root.is_dir():
        return None
    for path in sorted(root.glob("*/*/manifest.json")):
        manifest = _read_json(path)
        if not isinstance(manifest, dict):
            continue
        path_value = str(manifest.get("path") or "")
        if path_value.split("/", 1)[0] != edition_id:
            continue
        return {
            "deliverable_id": manifest.get("deliverable_id"),
            "version": manifest.get("version"),
            "at": manifest.get("at"),
            "review_requested": manifest.get("review_requested"),
            "review": manifest.get("review"),
            "production_readiness": manifest.get("production_readiness"),
            "verdict": manifest.get("verdict"),
        }
    return None


def _skill_digest(skill_id: str) -> str | None:
    """Short digest of the scenario skill that shaped a build, when it exists."""
    if not skill_id or "/" in skill_id or "\\" in skill_id or skill_id in {".", ".."}:
        return None
    path = SCENARIO_ROOT / "skills" / skill_id / "SKILL.md"
    if not path.is_file():
        return None
    return hashlib.sha256(path.read_bytes()).hexdigest()[:12]


def skill_key(item: dict[str, Any]) -> str:
    revision = item.get("revision")
    return f"{item['id']}@{revision if revision is not None else item.get('digest') or 'unversioned'}"


def default_guidance(template_id: str, *, source_label: str = "build", config: dict[str, Any] | None = None) -> dict[str, Any]:
    """Default launchpad guidance for builds without an explicit guidance block."""
    quality = config if config is not None else load_quality_config()
    defaults = _dict(quality.get("guidance_defaults"))
    by_template = _dict(defaults.get("skills_by_template"))
    skills = by_template.get(template_id) or by_template.get("default") or []
    return {
        "posture": quality.get("default_posture", "adaptive"),
        "skills": [skill for skill in _list(skills) if isinstance(skill, str) and skill],
        "deviations": [],
        "source": "launchpad",
        "note": f"No explicit guidance block in {source_label} config; recorded default posture and launchpad skills.",
    }


def _config_guidance(manifest: dict[str, Any], *, config_root: Path | None = None) -> dict[str, Any]:
    """Recover recorded guidance from the exact engine build config that made an edition.

    Match is deliberately strict: template/book/version and, for template proofs,
    the retained source.json hash must agree with the config's source file. Older
    editions with no exact config match stay honestly ``unrecorded``.
    """
    root = Path(config_root) if config_root else SCENARIO_ROOT / "api" / "src" / "book_studio" / "engine" / "proofs"
    if not root.is_dir():
        return {}
    version = manifest.get("version")
    template_id = manifest.get("template_id")
    files = _dict(manifest.get("files"))
    source_sha = manifest.get("source_sha256") or files.get("source.json")
    book_key = manifest.get("book")
    title = manifest.get("title")
    for path in sorted(root.glob("*/*config.json")):
        raw = _read_json(path)
        if not isinstance(raw, dict) or raw.get("template_id") != template_id:
            continue
        guidance = _dict(raw.get("guidance"))
        if not guidance or str(guidance.get("posture") or "unrecorded") == "unrecorded":
            continue
        matched = False
        if isinstance(raw.get("variants"), list):
            for variant in raw["variants"]:
                if not isinstance(variant, dict) or str(variant.get("store_version") or "") != str(version):
                    continue
                lesson = Path(str(raw.get("lesson") or "")).expanduser()
                if not lesson.is_absolute():
                    lesson = (path.parent / lesson).resolve()
                lesson_doc = _dict(_read_json(lesson))
                lesson_title = str(lesson_doc.get("title") or "")
                matched = bool(raw.get("title") == title and lesson_title and lesson_title in str(book_key or ""))
                break
        elif str(raw.get("store_version") or "") == str(version):
            if raw.get("book_key") == book_key and raw.get("title") == title:
                source = Path(str(raw.get("source") or "")).expanduser()
                if not source.is_absolute():
                    source = (path.parent / source).resolve()
                matched = source.is_file() and digest(source) == source_sha
        if matched:
            recorded = dict(guidance)
            recorded["recorded"] = True
            label = path.relative_to(SCENARIO_ROOT) if path.is_relative_to(SCENARIO_ROOT) else path
            recorded["source"] = "build-config:" + str(label)
            recorded["config_sha256"] = digest(path)
            return recorded
    return {}


def _guidance(source: dict[str, Any], build_context: dict[str, Any] | None,
              persisted: dict[str, Any] | None = None, config_recorded: dict[str, Any] | None = None) -> dict[str, Any]:
    provenance = _dict(source.get("provenance"))
    base = _dict(build_context)
    recorded = (_dict(persisted) or _dict(provenance.get("guidance"))
                or _dict(source.get("guidance")) or _dict(config_recorded))
    merged = {**recorded, **base}
    posture = merged.get("posture")
    skills = []
    for item in _list(merged.get("skills")):
        if isinstance(item, str):
            skill_id, revision, usage, note = item, None, "applied", None
        elif isinstance(item, dict) and item.get("id"):
            skill_id = str(item.get("id"))
            revision, usage, note = item.get("revision"), item.get("usage") or "applied", item.get("note")
        else:
            continue
        skills.append({
            "id": skill_id,
            "revision": revision,
            "usage": usage,
            "note": note,
            "digest": _skill_digest(skill_id),
        })
    deviations = []
    for item in _list(merged.get("deviations")):
        if isinstance(item, str) and item.strip():
            deviations.append({"note": item.strip()})
        elif isinstance(item, dict) and item.get("note"):
            deviations.append({
                "note": str(item.get("note")),
                "owner": item.get("owner"),
                "why": item.get("why"),
            })
    result = {
        "posture": posture if isinstance(posture, str) and posture else "unrecorded",
        "skills": skills,
        "deviations": deviations,
        "invariants": _list(merged.get("invariants")),
        "recorded": bool(merged),
    }
    if isinstance(merged.get("note"), str) and merged["note"].strip():
        result["note"] = merged["note"].strip()
    if isinstance(merged.get("ambition"), str) and merged["ambition"].strip():
        result["ambition"] = merged["ambition"].strip()
    if isinstance(merged.get("source"), str) and merged["source"].strip():
        result["source"] = merged["source"].strip()
    if isinstance(merged.get("config_sha256"), str) and merged["config_sha256"].strip():
        result["config_sha256"] = merged["config_sha256"].strip()
    return result


def _flatten_feature_values(snapshot: dict[str, Any]) -> dict[str, Any]:
    recipe = _dict(snapshot.get("recipe"))
    styles = _dict(recipe.get("styles"))
    forms = _list(recipe.get("forms"))
    guidance = _dict(snapshot.get("guidance"))
    evidence = _dict(snapshot.get("evidence"))
    audit = _dict(evidence.get("audit"))
    trim = _dict(_dict(snapshot.get("brief")).get("trim"))
    font_ids = sorted({
        key
        for font in _list(recipe.get("fonts"))
        if isinstance(font, dict) and (key := _font_key(font))
    })
    customization = _dict(recipe.get("customization"))
    custom_cover_style = str(_dict(customization.get("style")).get("design_id") or customization.get("id") or "")
    cover_styles = {str(item.get("style_id")) for item in styles.get("covers", []) if isinstance(item, dict) and item.get("style_id")}
    if custom_cover_style:
        cover_styles.add(custom_cover_style)
    return {
        "template_id": recipe.get("template", {}).get("id") if isinstance(recipe.get("template"), dict) else None,
        "book_type": snapshot.get("book", {}).get("book_type"),
        "engine_package_version": snapshot.get("book", {}).get("engine_package_version"),
        "cover_styles": sorted(cover_styles),
        "illustration_styles": sorted({str(item.get("style_id")) for item in styles.get("illustrations", []) if isinstance(item, dict) and item.get("style_id")}),
        "routes": sorted({str(item) for item in _list(recipe.get("routes")) if item}),
        "models": sorted({str(item) for item in _list(recipe.get("models")) if item}),
        "fonts": font_ids,
        "posture": guidance.get("posture"),
        "skills": sorted({
            skill_key(item)
            for item in guidance.get("skills", [])
            if isinstance(item, dict) and item.get("id")
        }),
        "checks_failed": _list(audit.get("checks_failed")),
        "checks_warned": _list(audit.get("warnings")),
        "forms": sorted({
            f"{item.get('style_id')}:{axis.get('axis')}={axis.get('value')}"
            for item in forms if isinstance(item, dict)
            for axis in _list(item.get("axes"))
            if isinstance(axis, dict) and axis.get("axis")
        }),
        "trim": {"width_in": trim.get("width_in"), "height_in": trim.get("height_in")} if trim else {},
    }


def build_snapshot(store_dir: Path, edition_id: str, *, build_context: dict[str, Any] | None = None) -> dict[str, Any]:
    """Build a deterministic production snapshot from one retained edition."""
    store_dir = Path(store_dir).expanduser().resolve()
    if not EDITION_ID.fullmatch(edition_id):
        raise ValueError("edition id must be 64-character hexadecimal")
    edition_dir = store_dir / edition_id
    manifest_path = edition_dir / ".edition.json"
    if not manifest_path.is_file() or digest(manifest_path) != edition_id:
        raise ValueError("retained edition manifest does not match its identity")
    manifest = _dict(_read_json(manifest_path))
    source = _dict(_read_json(edition_dir / "source.json"))
    plan = _dict(_read_json(edition_dir / "template-plan.json"))
    package = _dict(_read_json(edition_dir / "package-manifest.json"))
    page_map = _dict(_read_json(edition_dir / "page-map.json"))
    trim_file = _dict(_read_json(edition_dir / "trim.json"))
    engine_manifest = _dict(_read_json(edition_dir / "engine-manifest.json"))
    customization = _dict(_read_json(edition_dir / "customization.json"))
    press_receipt = _dict(_read_json(edition_dir / "press-cover-receipt.json"))
    audit = _dict(_read_json(edition_dir / "proof-audit.json"))
    persisted_guidance = _dict(_read_json(edition_dir / "guidance.json"))
    interactive_manifest = _dict(_read_json(edition_dir / "interactive-manifest.json"))
    interactive = _dict(manifest.get("interactive"))
    if not audit:
        interactive_audit = _dict(interactive_manifest.get("audit"))
        if interactive_audit:
            checks: dict[str, Any] = {}
            failures: list[str] = []
            for index, gate in enumerate(_list(interactive_audit.get("gates"))):
                if not isinstance(gate, dict):
                    continue
                label = str(gate.get("label") or gate.get("id") or f"gate-{index + 1}")
                status = gate.get("status")
                passed = True if status == "pass" else False if status == "fail" else None
                checks[label] = {"passed": passed, "detail": gate.get("detail")}
                if passed is False:
                    failures.append(label)
            audit = {
                "passed": interactive_audit.get("passed"),
                "failures": _list(interactive_audit.get("failures")) or failures,
                "warnings": [],
                "checks": checks,
                "source": "interactive-manifest.json",
            }

    covers = _cover_receipts(edition_dir)
    cover_directions = _direction_files(edition_dir, "cover-directions", "cover")
    art_directions = _direction_files(edition_dir, "art-directions", "illustration")
    _cover_forms(covers, cover_directions)
    illustrations = _scene_rows(source, edition_dir)
    illustrations = _merge_illustrations(illustrations, _figure_rows(engine_manifest, source))
    _illustration_forms(illustrations, art_directions)

    trim = (_dict(plan.get("trim")) or _dict(package.get("trim")) or _dict(trim_file)
            or _dict(source.get("trim")) or _dict(engine_manifest.get("trim")))
    page_map_pages = page_map.get("pages") if isinstance(page_map.get("pages"), list) else []
    manifest_pages = manifest.get("pages") if isinstance(manifest.get("pages"), list) else []
    page_count = (
        manifest.get("page_count") or package.get("page_count") or plan.get("page_count")
        or page_map.get("page_count") or len(page_map_pages) or len(manifest_pages) or None
    )
    provenance = _dict(source.get("provenance"))
    generation_runs = _list(provenance.get("generation_runs"))
    all_routes = (_list(provenance.get("routes"))
                  + [run.get("route") for run in generation_runs if isinstance(run, dict)]
                  + [item.get("route") for item in cover_directions + art_directions + illustrations])
    all_models = ([item.get("model") for item in illustrations]
                  + [run.get("model") for run in generation_runs if isinstance(run, dict)])
    fonts: list[dict[str, Any]] = []
    for cover in covers:
        for role, font in _dict(cover.get("fonts")).items():
            if isinstance(font, dict):
                fonts.append({"role": f"cover:{role}", **font})
    package_typography = _dict(package.get("typography")) or _dict(plan.get("design"))
    if isinstance(package_typography, dict):
        for key, value in package_typography.items():
            if isinstance(value, dict) and (value.get("family") or value.get("id")):
                fonts.append({"role": f"type:{key}", "id": value.get("id"), "family": value.get("family"),
                              "license": value.get("license"), "sha256": value.get("sha256")})
    if customization:
        fonts.extend(_legacy_fonts(customization))
    fonts = _unique(fonts)
    forms = []
    for cover in covers:
        forms.append({"role": "cover", "item": cover.get("name"), "style_id": cover.get("style_id"),
                      "axes": cover.get("form") or []})
    for item in illustrations:
        forms.append({"role": "illustration", "item": item.get("id"), "style_id": item.get("style_id"),
                      "axes": item.get("form") or []})
    for direction in cover_directions + art_directions:
        if not any(row.get("style_id") == direction.get("style_id") and row.get("axes") == direction.get("form") for row in forms):
            forms.append({"role": direction.get("role"), "item": direction.get("file"),
                          "style_id": direction.get("style_id"), "axes": direction.get("form") or []})

    dates = sorted({
        str(value)
        for dossier in [provenance, *[run for run in generation_runs if isinstance(run, dict)]]
        for value in [dossier.get("date") or dossier.get("generated_at")]
        if value
    } | {str(item.get("generated_at")) for item in illustrations if item.get("generated_at")})
    custom_cover_style = str(_dict(customization.get("style")).get("design_id") or customization.get("id") or "")
    unknowns: list[str] = []
    if not covers and not interactive and not custom_cover_style:
        unknowns.append("covers: no cover receipts retained in this edition")
    if not illustrations and not interactive:
        unknowns.append("illustrations: no interior illustration provenance retained")
    if not generation_runs and not interactive:
        unknowns.append("execution.generation_runs: source provenance has no generation runs")
    if not audit:
        unknowns.append("evidence.audit: no proof-audit.json retained")
    if any(not item.get("model") for item in illustrations):
        unknowns.append("illustrations.model: some scenes have no recorded model")
    if any(not item.get("job_id") for item in illustrations if _needs_job_id(item)):
        unknowns.append("illustrations.job_id: some AI illustrations have no recorded job id")
    config_recorded = {} if (persisted_guidance or _dict(provenance.get("guidance")) or _dict(source.get("guidance"))) else _config_guidance(manifest)
    guidance = _guidance(source, build_context, persisted=persisted_guidance, config_recorded=config_recorded)
    if not guidance.get("recorded"):
        unknowns.append("guidance: posture and skills were not recorded for this historical edition")
    schema = manifest.get("schema")
    kind = "interactive" if interactive else ("fixed-layout" if isinstance(schema, str) and schema.startswith("book-studio.fixed-layout") else "editable")
    engine_version = manifest.get("engine_package_version") or engine_manifest.get("package_version") or package.get("package_version")
    figure_sources = (_list(package.get("figures")) or _list(source.get("figures"))
                      or _list(engine_manifest.get("figures")))
    physical_proof = sorted({
        str(item.get("physical_proof_status") or "not_recorded") for item in covers
    } | ({str(press_receipt["physical_proof"])} if press_receipt.get("physical_proof") else set()))
    if not physical_proof:
        physical_proof = ["not_recorded"]

    snapshot: dict[str, Any] = {
        "schema_version": SNAPSHOT_SCHEMA,
        "edition_id": edition_id,
        "book": {
            "key": manifest.get("book") or source.get("title"),
            "title": manifest.get("title") or plan.get("title") or source.get("title"),
            "subtitle": source.get("subtitle") or plan.get("subtitle"),
            "version": manifest.get("version") or package.get("package_version"),
            "template_id": manifest.get("template_id") or plan.get("template_id") or source.get("template_id"),
            "book_type": manifest.get("book_type") or plan.get("template_id") or source.get("template_id"),
            "engine_package_version": engine_version,
            "language": source.get("language") or plan.get("language"),
            "author": plan.get("author") or source.get("author"),
            "publisher": plan.get("publisher") or source.get("publisher"),
            "page_count": page_count,
            "schema": schema,
            "kind": kind,
            "interactive": {
                "lesson_title": interactive.get("lesson_title"),
                "style_id": interactive.get("style_id"),
                "layout": interactive.get("layout"),
                "variant": interactive.get("variant"),
            } if interactive else None,
        },
        "brief": {
            "title": source.get("title") or plan.get("title"),
            "subtitle": source.get("subtitle") or plan.get("subtitle"),
            "reader_promise": source.get("reader_promise") or plan.get("reader_promise"),
            "design": _dict(source.get("design")) or _dict(plan.get("design")),
            "trim": trim,
            "spread_count": plan.get("spread_count"),
            "distinct_page_types": plan.get("distinct_page_types"),
            "total_words": plan.get("total_words"),
            "front_matter_pages": plan.get("front_matter_pages"),
            "back_matter_pages": plan.get("back_matter_pages"),
            "copyright": source.get("copyright") or plan.get("copyright"),
        },
        "recipe": {
            "template": {
                "id": plan.get("template_id") or manifest.get("template_id"),
                "version": engine_version,
                "plan_sha256": _dict(manifest.get("files")).get("template-plan.json"),
                "page_count": plan.get("page_count") or page_count,
                "spread_count": plan.get("spread_count"),
            },
            "styles": {
                "covers": covers,
                "illustrations": illustrations,
            },
            "art_directions": cover_directions + art_directions,
            **({"customization": customization} if customization else {}),
            "forms": forms,
            "routes": sorted({str(item) for item in all_routes if item}),
            "models": sorted({str(item) for item in all_models if item}),
            "fonts": fonts,
            "typography": package_typography if isinstance(package_typography, dict) else {},
            "artifacts": {
                "interior_pdf_sha256": _dict(manifest.get("files")).get("interior.pdf"),
                "interior_epub_sha256": _dict(manifest.get("files")).get("interior.epub"),
                "interior_html_sha256": _dict(manifest.get("files")).get("interactive.html") or _dict(manifest.get("files")).get("interior.html"),
                "page_map_sha256": _dict(manifest.get("files")).get("page-map.json"),
                "source_sha256": _dict(manifest.get("files")).get("source.json"),
            },
        },
        "guidance": guidance,
        "execution": {
            "generation_dates": dates,
            "generation_run_count": len(generation_runs),
            "generation_runs": generation_runs,
            "notes": manifest.get("notes") or package.get("notes"),
            "physical_proof": physical_proof,
        },
        "evidence": {
            "audit": _audit_evidence(audit),
            "browser": _dict(interactive_manifest.get("browser")),
            "epubcheck": (_dict(_dict(package.get("digital")).get("conformance"))
                          or _dict(_dict(engine_manifest.get("digital")).get("conformance"))),
            "composition": _dict(_dict(_dict(package.get("toolchain")).get("pdf")).get("composition_checks")),
            "press_cover": press_receipt or None,
            "rights": {
                "generated_with_ai": provenance.get("generated_with_ai"),
                "external_assets": _list(provenance.get("external_assets")),
                "content_origin": provenance.get("content_origin"),
                "figure_rights": _unique([item.get("rights") for item in figure_sources if isinstance(item, dict) and item.get("rights")]),
            },
            "deliverable": _deliverable_evidence(store_dir, edition_id),
        },
        "unknowns": unknowns,
    }
    snapshot["features"] = _flatten_feature_values(snapshot)
    snapshot["content_sha256"] = canonical_digest(snapshot)
    snapshot["snapshot_id"] = snapshot["content_sha256"]
    return snapshot


def write_snapshot(quality_dir: Path, snapshot: dict[str, Any]) -> tuple[Path, bool]:
    """Write a snapshot idempotently; return (path, changed)."""
    root = Path(quality_dir).expanduser().resolve()
    target = root / "snapshots" / f"{snapshot['edition_id']}.json"
    target.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
    payload = json.dumps(snapshot, indent=2, sort_keys=True, ensure_ascii=False) + "\n"
    if target.is_file() and target.read_text(encoding="utf-8") == payload:
        return target, False
    temp = target.with_suffix(".json.tmp")
    temp.write_text(payload, encoding="utf-8")
    temp.replace(target)
    return target, True


def summary(snapshot: dict[str, Any]) -> dict[str, Any]:
    recipe = _dict(snapshot.get("recipe"))
    evidence = _dict(snapshot.get("evidence"))
    return {
        "snapshot_id": snapshot.get("snapshot_id"),
        "edition_id": snapshot.get("edition_id"),
        "book_key": _dict(snapshot.get("book")).get("key"),
        "title": _dict(snapshot.get("book")).get("title"),
        "version": _dict(snapshot.get("book")).get("version"),
        "template_id": _dict(snapshot.get("book")).get("template_id"),
        "book_type": _dict(snapshot.get("book")).get("book_type"),
        "posture": _dict(snapshot.get("guidance")).get("posture"),
        "review_requested": bool(_dict(evidence.get("deliverable")).get("review_requested")),
        "cover_style_ids": [item.get("style_id") for item in _dict(recipe.get("styles")).get("covers", []) if isinstance(item, dict) and item.get("style_id")],
        "illustration_style_ids": sorted({item.get("style_id") for item in _dict(recipe.get("styles")).get("illustrations", []) if isinstance(item, dict) and item.get("style_id")}),
        "models": _list(recipe.get("models")),
        "routes": _list(recipe.get("routes")),
        "audit_passed": _dict(evidence.get("audit")).get("passed"),
        "unknown_count": len(_list(snapshot.get("unknowns"))),
        "feature_count": len(_dict(snapshot.get("features"))),
    }


def snapshot_for_edition(store_dir: Path, edition_id: str,
                         build_context: dict[str, Any] | None = None) -> dict[str, Any]:
    return build_snapshot(Path(store_dir), edition_id, build_context=build_context)


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("edition_id")
    parser.add_argument("--store-dir", type=Path, default=default_store_dir())
    parser.add_argument("--quality-dir", type=Path, default=default_quality_dir())
    parser.add_argument("--output", type=Path)
    args = parser.parse_args(argv)
    try:
        snapshot = snapshot_for_edition(args.store_dir, args.edition_id)
        if args.output:
            args.output.parent.mkdir(parents=True, exist_ok=True)
            args.output.write_text(json.dumps(snapshot, indent=2, sort_keys=True, ensure_ascii=False) + "\n", encoding="utf-8")
        else:
            write_snapshot(args.quality_dir, snapshot)
        print(json.dumps(summary(snapshot), indent=2, sort_keys=True))
    except (OSError, ValueError, json.JSONDecodeError) as error:
        print(f"snapshot failed: {error}", file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
