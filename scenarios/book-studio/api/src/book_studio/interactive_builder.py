"""Build, audit, retain and catalog interactive/web book editions.

One config names a structured lesson JSON, one or more variants (style + page
order), a work directory and the Book Studio edition store. Each variant emits a
self-contained interactive HTML edition, its print PDF/EPUB companion, an
audit + browser-check manifest, and is imported into the project-owned edition
store and catalog like any other book edition.
"""
from __future__ import annotations

import argparse
import json
import os
from pathlib import Path
import re
import shutil
import sys
from typing import Any

if str(Path(__file__).resolve().parents[1]) not in sys.path:
    sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
if str(Path(__file__).resolve().parent / "engine") not in sys.path:
    sys.path.insert(0, str(Path(__file__).resolve().parent / "engine"))

from .deliverables import register_edition as register_deliverable
from .editions import FileEditionRepository, digest
from .library import default_store, write_catalog
from .quality import QualityLedger
from .snapshot import default_guidance, default_quality_dir, load_quality_config

ENGINE_ROOT = Path(__file__).resolve().parent / "engine"
if str(ENGINE_ROOT) not in sys.path:
    sys.path.insert(0, str(ENGINE_ROOT))
from interactive_book import build_interactive_edition, interactive_style, load_lesson  # noqa: E402


def _write_json(path: Path, value: Any) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(value, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")


def _resolve(path_value: str, base: Path) -> Path:
    path = Path(path_value).expanduser()
    if not path.is_absolute():
        path = (base / path).resolve()
    return path.resolve()


def _sanitize_config(config: dict[str, Any], config_path: Path) -> dict[str, Any]:
    for field in ("book_key", "title", "version", "store_version", "template_id", "lesson", "work_dir"):
        if not isinstance(config.get(field), str) or not config[field].strip():
            raise ValueError(f"interactive config requires {field}")
    if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+(?:-[a-z0-9.-]+)?", config["version"]):
        raise ValueError("interactive config version must be semantic-version-shaped")
    resolved = dict(config)
    resolved["lesson"] = str(_resolve(config["lesson"], config_path.parent))
    resolved["work_dir"] = str(_resolve(config["work_dir"], config_path.parent))
    resolved.setdefault("store_dir", str(default_store()))
    resolved["store_dir"] = str(Path(resolved["store_dir"]).expanduser().resolve())
    if config.get("quality_dir"):
        resolved["quality_dir"] = str(_resolve(config["quality_dir"], config_path.parent))
    if config.get("catalog_output"):
        resolved["catalog_output"] = str(_resolve(config["catalog_output"], config_path.parent))
    guidance = config.get("guidance")
    if guidance is None:
        resolved["guidance"] = default_guidance(
            str(config["template_id"]),
            source_label="interactive",
            config=load_quality_config(),
        )
    elif not isinstance(guidance, dict):
        raise ValueError("interactive config guidance must be an object")
    variants = config.get("variants")
    if not isinstance(variants, list) or not variants:
        raise ValueError("interactive config requires at least one variant")
    cleaned = []
    seen = set()
    for index, variant in enumerate(variants):
        if not isinstance(variant, dict):
            raise ValueError(f"variant {index} must be an object")
        slug = str(variant.get("slug") or "").strip()
        if not re.fullmatch(r"[a-z0-9]+(?:-[a-z0-9]+)*", slug):
            raise ValueError(f"variant {index} needs a lowercase slug")
        if slug in seen:
            raise ValueError(f"duplicate variant slug {slug}")
        seen.add(slug)
        style = variant.get("style")
        if not isinstance(style, str) or not style.strip():
            raise ValueError(f"variant {slug} requires a style id")
        interactive_style(style)  # fail early on an unknown style
        order = variant.get("order")
        if order is not None and (not isinstance(order, list) or not all(isinstance(item, str) for item in order)):
            raise ValueError(f"variant {slug} order must be a list of page ids")
        row = dict(variant)
        row["slug"] = slug
        row["store_version"] = str(variant.get("store_version") or f"{config['store_version']}-{slug}")
        row["label"] = str(variant.get("label") or slug.replace("-", " ").capitalize())
        cleaned.append(row)
    resolved["variants"] = cleaned
    resolved.setdefault("browser", True)
    resolved.setdefault("register_deliverable", True)
    resolved.setdefault("review_requested", True)
    return resolved


def _retain_variant(variant_dir: Path, built: dict[str, Any], config: dict[str, Any], variant: dict[str, Any]) -> str:
    stage = variant_dir / "edition"
    if stage.exists():
        shutil.rmtree(stage)
    stage.mkdir(parents=True)
    for name in ("interactive.html", "interior.pdf", "interior.epub", "source.json", "page-map.json",
                 "interactive-manifest.json", "phone.png", "keys.png", "print-proof.png"):
        source = variant_dir / name
        if source.is_file():
            shutil.copyfile(source, stage / name)
    if isinstance(config.get("guidance"), dict):
        _write_json(stage / "guidance.json", config["guidance"])
    files = {}
    for path in sorted(stage.rglob("*")):
        if path.is_file() and path.name != "edition-manifest.json":
            files[path.relative_to(stage).as_posix()] = digest(path)
    lesson = built["lesson"]
    manifest = {
        "schema": "book-studio.version-manifest.v1",
        "book": f"{config['title']} — {lesson['title']} · {variant['label']}",
        "title": config["title"],
        "version": variant["store_version"],
        "engine_package_version": config["version"],
        "template_id": config["template_id"],
        "book_type": config["template_id"],
        "interactive": {
            "lesson_title": lesson["title"],
            "lesson_slug": lesson["slug"],
            "style_id": variant["style"],
            "layout": built["style"]["layout"],
            "variant": {key: value for key, value in variant.items() if key != "store_version"},
            "html": "interactive.html",
            "print_pdf": "interior.pdf",
            "epub": "interior.epub",
            "audit_passed": built["manifest"]["audit"]["passed"],
            "browser_checks_passed": built["manifest"]["browser"].get("passed"),
        },
        "files": files,
        "source_sha256": files["source.json"],
        "renderer_html_sha256": files["interactive.html"],
        "page_map_hash": files["page-map.json"],
        "notes": config.get("notes", ""),
    }
    manifest_path = stage / "edition-manifest.json"
    manifest_path.write_text(json.dumps(manifest, indent=2, sort_keys=True) + "\n", encoding="utf-8")
    identity = digest(manifest_path)
    shutil.copyfile(manifest_path, variant_dir / "edition-manifest.json")
    repository = FileEditionRepository(Path(config["store_dir"]))
    repository.import_package(manifest_path, identity)
    return identity


def build_interactive_proof(config_path: Path) -> dict[str, Any]:
    config_path = Path(config_path).resolve()
    config = _sanitize_config(json.loads(config_path.read_text(encoding="utf-8")), config_path)
    lesson_path = Path(config["lesson"]).resolve()
    if not lesson_path.is_file():
        raise FileNotFoundError(f"lesson not found: {lesson_path}")
    work_root = Path(config["work_dir"]).resolve()
    work_root.mkdir(parents=True, exist_ok=True)
    results = []
    for variant in config["variants"]:
        variant_dir = work_root / variant["slug"]
        if variant_dir.exists():
            shutil.rmtree(variant_dir)
        variant_dir.mkdir(parents=True)
        variant_spec = {key: value for key, value in variant.items() if key not in {"slug", "style", "label", "store_version"}}
        built = build_interactive_edition(lesson_path, variant["style"], variant_dir, variant=variant_spec,
                                          browser=bool(config.get("browser", True)))
        manifest = built["manifest"]
        if not manifest["audit"]["passed"]:
            raise RuntimeError(f"interactive audit failed for {variant['slug']}: {manifest['audit']['failures']}")
        if manifest["browser"].get("passed") is False:
            raise RuntimeError(f"browser checks failed for {variant['slug']}: {manifest['browser'].get('errors')}")
        identity = _retain_variant(variant_dir, built, config, variant)
        quality_dir = Path(config.get("quality_dir") or default_quality_dir())
        ledger = QualityLedger(quality_dir, Path(config["store_dir"]))
        deliverable = None
        if config.get("register_deliverable", True):
            deliverable = register_deliverable(
                Path(config["store_dir"]), identity,
                at=config.get("deliverable_at"),
                review_requested=bool(config.get("review_requested", True)),
            )
        snapshot = ledger.capture_snapshot(identity, build_context=config.get("guidance"))
        quality_check = ledger.check(identity)
        _write_json(variant_dir / "quality-check.json", quality_check)
        results.append({
            "slug": variant["slug"],
            "label": variant["label"],
            "style_id": variant["style"],
            "store_version": variant["store_version"],
            "edition_id": identity,
            "html": str(variant_dir / "interactive.html"),
            "pdf": str(variant_dir / "interior.pdf"),
            "epub": str(variant_dir / "interior.epub"),
            "audit_passed": manifest["audit"]["passed"],
            "browser_passed": manifest["browser"].get("passed"),
            "pdf_pages": manifest["browser"].get("checks", {}).get("pdf_pages"),
            "snapshot_id": snapshot["snapshot_id"],
            "quality_check": {
                key: quality_check[key]
                for key in ("status", "own_count", "shared_count", "open_count", "blocker_count", "warnings")
            },
            **({"deliverable": deliverable} if deliverable else {}),
        })
    summary = {
        "book_key": config["book_key"],
        "title": config["title"],
        "lesson": str(lesson_path),
        "template_id": config["template_id"],
        "store_dir": config["store_dir"],
        "variants": results,
    }
    _write_json(work_root / "interactive-proof-summary.json", summary)
    store_dir = Path(config["store_dir"])
    catalog_output = Path(config["catalog_output"]) if config.get("catalog_output") else None
    write_catalog(store_dir, catalog_output)
    return summary


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("config", type=Path)
    args = parser.parse_args(argv)
    try:
        result = build_interactive_proof(args.config)
    except (OSError, ValueError, RuntimeError, KeyError, TypeError) as error:
        print(f"interactive build failed: {error}", file=sys.stderr)
        return 2
    print(json.dumps(result, indent=2, sort_keys=True))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
