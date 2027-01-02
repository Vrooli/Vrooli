"""Build, audit, retain and present a complete generated book proof.

This is the project-owned orchestration for a proof edition. It takes a
template-book source and explicit cover specs, runs the existing owner tools
(``package_book``, ``cover_composer``, ``proof_audit``), renders the proof
presentation assets, imports the immutable package into the edition store and
ingests the derived presentation into the bounded proof-library cache.

One config file describes the whole proof; future books need a source, cover
specs and a config entry rather than bespoke /tmp scripts.
"""
from __future__ import annotations

import argparse
from datetime import datetime, timezone
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile
from typing import Any

from PIL import Image, ImageDraw

from .deliverables import register_edition as register_deliverable
from .editions import FileEditionRepository
from .library import default_store, write_catalog
from .proofs import ProofLibrary, _audit_gates, _contact_sheet, _scene_thumbnail
from .quality import QualityLedger
from .snapshot import default_guidance, default_quality_dir, load_quality_config

REPO_ROOT = Path(__file__).resolve().parents[5]
SCENARIO_ROOT = REPO_ROOT / "scenarios" / "book-studio"
ENGINE_ROOT = SCENARIO_ROOT / "api" / "src" / "book_studio" / "engine"


def digest(path: Path) -> str:
    return hashlib.sha256(Path(path).read_bytes()).hexdigest()


def _write_json(path: Path, value: Any) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(value, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")


def _engine_env() -> dict[str, str]:
    env = os.environ.copy()
    paths = [str(ENGINE_ROOT), str(SCENARIO_ROOT / "api" / "src")]
    if env.get("PYTHONPATH"):
        paths.append(env["PYTHONPATH"])
    env["PYTHONPATH"] = os.pathsep.join(paths)
    env["PYTHONDONTWRITEBYTECODE"] = "1"
    return env


def _run(command: list[str], *, cwd: Path = SCENARIO_ROOT, timeout: int = 900) -> str:
    result = subprocess.run(command, cwd=cwd, env=_engine_env(), capture_output=True, text=True, timeout=timeout)
    if result.returncode:
        raise RuntimeError(f"command failed ({result.returncode}): {' '.join(command)}\n{result.stderr[-2500:]}\n{result.stdout[-1000:]}")
    return (result.stdout or result.stderr).strip()


def build_page_map(plan: dict[str, Any], book: str, version: str) -> dict[str, Any]:
    pages: list[dict[str, Any]] = []
    front = int(plan.get("front_matter_pages", 0))
    back = int(plan.get("back_matter_pages", 0))
    for page in range(1, front + 1):
        pages.append({"page": page, "kind": "front-matter", "side": "right" if page % 2 else "left",
                      "page_type": None, "spread_id": None})
    for index, spread in enumerate(plan.get("spreads", []), 1):
        base = front + (index - 1) * 2
        for offset, side in ((1, "left"), (2, "right")):
            pages.append({"page": base + offset, "kind": "spread", "side": side,
                          "spread_id": spread["spread_id"], "page_type": spread["page_type"]})
    start = front + len(plan.get("spreads", [])) * 2 + 1
    for page in range(start, start + back):
        pages.append({"page": page, "kind": "back-matter", "side": "right" if page % 2 else "left",
                      "page_type": None, "spread_id": None})
    return {"schema_version": 1, "book": book, "version": version, "page_count": len(pages), "pages": pages}


def _crop_cover_front(wrap: Image.Image, receipt: dict[str, Any], dpi: int = 120) -> Image.Image:
    geometry = receipt.get("geometry") or {}
    trim = receipt.get("trim") or {}
    try:
        bleed = float(geometry["bleed_in"])
        spine = float(geometry["spine_width_in"])
        width_in = float(trim["width_in"])
        height_in = float(trim["height_in"])
    except (KeyError, TypeError, ValueError):
        return wrap
    left = round((bleed + width_in + spine) * dpi)
    top = round(bleed * dpi)
    width = round(width_in * dpi)
    height = round(height_in * dpi)
    return wrap.crop((left, top, left + width, top + height))


def _render_cover_previews(work: Path, covers: list[dict[str, Any]]) -> list[dict[str, Any]]:
    preview_dir = work / "previews" / "covers"
    preview_dir.mkdir(parents=True, exist_ok=True)
    rows: list[dict[str, Any]] = []
    for cover in covers:
        pdf = work / "covers" / f"{cover['name']}.pdf"
        receipt_path = pdf.with_suffix(".receipt.json")
        if not pdf.is_file() or not receipt_path.is_file():
            raise FileNotFoundError(f"cover composer did not retain {cover['name']} output")
        with tempfile.TemporaryDirectory(prefix="proof-builder-cover-") as temp:
            prefix = Path(temp) / "wrap"
            _run(["pdftoppm", "-f", "1", "-l", "1", "-png", "-r", "120", str(pdf), str(prefix)])
            rendered = sorted(Path(temp).glob("wrap-*.png"))
            if not rendered:
                raise ValueError(f"cover preview did not render for {cover['name']}")
            receipt = json.loads(receipt_path.read_text(encoding="utf-8"))
            with Image.open(rendered[0]) as source:
                wrap = source.convert("RGB")
            wrap_path = preview_dir / f"{cover['name']}.png"
            front_path = preview_dir / f"{cover['name']}-front.png"
            wrap.save(wrap_path, optimize=True)
            _crop_cover_front(wrap, receipt).save(front_path, optimize=True)
        direction = receipt.get("generated_direction") or {}
        rows.append({
            "name": cover["name"],
            "pdf": pdf.name,
            "receipt": receipt_path.name,
            "preview": f"previews/covers/{cover['name']}.png",
            "front": f"previews/covers/{cover['name']}-front.png",
            "style": direction.get("style_id") or cover.get("style_id"),
            "style_id": direction.get("style_id") or cover.get("style_id"),
            "style_name": direction.get("style_name"),
            "art_sha256": direction.get("art_sha256"),
            "pdf_sha256": receipt.get("pdf_sha256"),
            "contrast": direction.get("zone_contrast"),
            "raw_contrast": direction.get("raw_zone_contrast"),
            "zone": (direction.get("title_zone") or {}).get("band"),
            "wash": direction.get("needs_title_wash"),
            "palette": direction.get("palette"),
            "fonts": {key: value.get("family") for key, value in (direction.get("fonts") or {}).items() if isinstance(value, dict)},
            "aesthetic_refs": direction.get("aesthetic_refs") or [],
            "interior_pdf_sha256": (receipt.get("inputs") or {}).get("interior_pdf_sha256"),
        })
    if rows:
        thumbs, labels = [], []
        for row in rows:
            with Image.open(work / row["front"]) as image:
                thumbs.append(image.convert("RGB"))
            labels.append(row.get("style_name") or row.get("style_id") or row["name"])
        columns = min(3, len(thumbs))
        sheet = _contact_sheet(thumbs, labels, columns, 340, 20)
        sheet.save(work / "previews" / "cover-directions.png", optimize=True)
    return rows


def _render_interior_previews(work: Path, plan: dict[str, Any], page_count: int) -> list[dict[str, Any]]:
    preview_dir = work / "previews" / "spreads"
    preview_dir.mkdir(parents=True, exist_ok=True)
    for old in preview_dir.glob("*.png"):
        old.unlink()
    with tempfile.TemporaryDirectory(prefix="proof-builder-pages-") as temp:
        prefix = Path(temp) / "page"
        _run(["pdftoppm", "-png", "-r", "72", str(work / "interior.pdf"), str(prefix)])
        files = sorted(Path(temp).glob("page-*.png"))
        if len(files) != page_count:
            raise ValueError(f"rendered {len(files)} interior pages but expected {page_count}")
        images = []
        for path in files:
            with Image.open(path) as source:
                images.append(source.convert("RGB").copy())
        columns = 6 if page_count <= 24 else 8
        thumb = 280 if page_count <= 24 else 306
        sheet = _contact_sheet(images, [f"page {index}" for index in range(1, len(images) + 1)], columns, thumb)
        sheet.save(work / "previews" / "interior-contact-sheet.png", optimize=True)
        front = int(plan.get("front_matter_pages", 0))
        rows: list[dict[str, Any]] = []
        for index, _spread in enumerate(plan.get("spreads", []), 1):
            left = front + (index - 1) * 2 + 1
            right = left + 1
            if left < 1 or right > len(images):
                continue
            combo = Image.new("RGB", (images[left - 1].width + images[right - 1].width + 4,
                                        max(images[left - 1].height, images[right - 1].height)), (245, 244, 240))
            combo.paste(images[left - 1], (0, 0))
            combo.paste(images[right - 1], (images[left - 1].width + 4, 0))
            relative = f"previews/spreads/spread-{index:02d}.png"
            combo.save(work / relative, optimize=True)
            rows.append({"spread": index, "pages": [left, right], "image": relative})
    return rows


def _scene_provenance(source: dict[str, Any], work: Path) -> dict[str, Any]:
    scene_dir = work / "previews" / "scenes"
    scene_dir.mkdir(parents=True, exist_ok=True)
    for old in scene_dir.glob("*.jpg"):
        old.unlink()
    scenes: dict[str, Any] = {}
    seen: set[str] = set()
    for spread in source.get("spreads") or []:
        art = spread.get("art_reference") if isinstance(spread, dict) else None
        if not isinstance(art, dict) or not isinstance(art.get("path"), str):
            continue
        key = art.get("sha256") or art["path"]
        if key in seen:
            continue
        seen.add(key)
        number = len(scenes) + 1
        asset = (ENGINE_ROOT / art["path"]).resolve()
        preview = scene_dir / f"scene-{number}.jpg"
        if asset.is_file():
            with Image.open(asset) as image:
                thumb = image.convert("RGB")
                thumb.thumbnail((480, 480), Image.Resampling.LANCZOS)
                thumb.save(preview, quality=88, optimize=True)
        scenes[f"scene-{number}"] = {
            "asset_path": art["path"],
            "asset_sha256": art.get("sha256"),
            "raw_sha256": art.get("source_raw_sha256"),
            "job_id": art.get("source_job_id"),
            "model": art.get("model"),
            "tier": art.get("runtime_tier") or art.get("tier"),
            "execution_device": art.get("execution_device"),
            "seed": art.get("seed"),
            "style_id": art.get("source_style_id") or art.get("style_id"),
            "style_name": art.get("source_style_name"),
            "prompt": art.get("prompt"),
            "negative_sha256": art.get("negative_sha256"),
            "prompt_sha256": art.get("prompt_sha256"),
            "aesthetic_refs": art.get("aesthetic_refs") or [],
            "form": art.get("form") or {},
            "alt": art.get("alt"),
            "generated_at": art.get("generated_at"),
            "print_box_in": art.get("print_box_in"),
        }
    if scenes:
        _write_json(work / "scene-provenance.json", scenes)
    return scenes


def _composition_checks(manifest: dict[str, Any]) -> dict[str, bool]:
    checks = ((manifest.get("toolchain") or {}).get("pdf") or {}).get("composition_checks") or {}
    return {key: bool(value.get("passed")) for key, value in checks.items()
            if isinstance(value, dict) and "passed" in value}


def _book_proof_markdown(summary: dict[str, Any], audit: dict[str, Any]) -> str:
    lines = [
        f"# {summary['title']} — generated proof {summary['version']}",
        "",
        f"- Template: `{summary['template_id']}` · pages: {summary['page_count']}",
        f"- Interior PDF sha256: `{summary['pdf_sha256']}`",
        f"- Interior EPUB sha256: `{summary['epub_sha256']}`",
        f"- Cover directions: {len(summary.get('covers') or [])}",
        f"- Automated proof audit: {'PASS' if audit.get('passed') else 'FAIL'}",
        f"- Audit warnings: {audit.get('warnings') or []}",
        "",
        "## Cover directions",
        "",
    ]
    for cover in summary.get("covers") or []:
        lines.append(f"- **{cover.get('style_name') or cover.get('style_id')}** (`{cover.get('style_id')}`): "
                     f"contrast {cover.get('contrast')}:1 (raw {cover.get('raw_contrast')}:1), "
                     f"title zone {cover.get('zone')}, wrap sha256 `{cover.get('pdf_sha256')}`")
    lines += ["", "## Evidence", "",
              "Artwork, prompts, seeds, model/job provenance and edition hashes are retained in the "
              "Book Studio edition store; the `/proofs` view presents covers, spreads, scenes and audit gates.",
              "",
              "This is a generated proof, not an operator-approved release. Fresh calibrated critic/peer "
              "comparison, operator taste rating, physical proof and vendor-specific CMYK/bleed preflight remain open.",
              ""]
    return "\n".join(lines)


def _import_retained_edition(work: Path, edition: Path, config: dict[str, Any], summary: dict[str, Any],
                             proof_audit: dict[str, Any]) -> str:
    store = Path(config.get("store_dir") or default_store()).expanduser().resolve()
    stage = work / "store-import"
    if stage.exists():
        shutil.rmtree(stage)
    stage.mkdir(parents=True)
    for source in sorted(edition.rglob("*")):
        if not source.is_file():
            continue
        relative = source.relative_to(edition)
        name = "package-manifest.json" if str(relative) == "manifest.json" else str(relative)
        target = stage / name
        target.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(source, target)
    covers = stage / "covers"
    covers.mkdir()
    for cover in sorted((work / "covers").glob("*.pdf")):
        shutil.copyfile(cover, covers / cover.name)
        receipt = cover.with_suffix(".receipt.json")
        if receipt.is_file():
            shutil.copyfile(receipt, covers / receipt.name)
    for name in ("proof-audit.json", "scene-provenance.json", "BOOK-PROOF.md"):
        source = work / name
        if source.is_file():
            shutil.copyfile(source, stage / name)
    for dirname in ("art-directions", "cover-directions"):
        source_dir = work / dirname
        if source_dir.is_dir():
            target_dir = stage / dirname
            target_dir.mkdir(parents=True, exist_ok=True)
            for item in sorted(source_dir.iterdir()):
                if item.is_file() and item.suffix.lower() in {".json", ".svg", ".md"}:
                    shutil.copyfile(item, target_dir / item.name)
    plan = json.loads((edition / "template-plan.json").read_text(encoding="utf-8"))
    page_map = build_page_map(plan, config["book_key"], config["store_version"])
    _write_json(stage / "page-map.json", page_map)
    if isinstance(config.get("guidance"), dict):
        _write_json(stage / "guidance.json", config["guidance"])
    files = {}
    for path in sorted(stage.rglob("*")):
        if path.is_file() and path.name != "edition-manifest.json":
            files[path.relative_to(stage).as_posix()] = digest(path)
    manifest = {
        "schema": "book-studio.version-manifest.v1",
        "book": config["book_key"],
        "title": config["title"],
        "version": config["store_version"],
        "engine_package_version": config["version"],
        "template_id": config["template_id"],
        "book_type": config.get("book_type") or config["template_id"],
        "files": files,
        "source_sha256": files["source.json"],
        "renderer_html_sha256": files["interior.html"],
        "page_map_hash": files["page-map.json"],
        "notes": config.get("notes", ""),
    }
    manifest_path = stage / "edition-manifest.json"
    manifest_path.write_text(json.dumps(manifest, indent=2, sort_keys=True) + "\n", encoding="utf-8")
    identity = digest(manifest_path)
    shutil.copyfile(manifest_path, work / "store-edition-manifest.json")
    repository = FileEditionRepository(store)
    repository.import_package(manifest_path, identity)
    shutil.rmtree(stage)
    return identity


def _sanitize_config(config: dict[str, Any], config_path: Path) -> dict[str, Any]:
    for field in ("book_key", "title", "version", "store_version", "template_id", "source", "package_root", "work_dir"):
        if not isinstance(config.get(field), str) or not config[field].strip():
            raise ValueError(f"proof config requires {field}")
    if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+(?:-[a-z0-9.-]+)?", config["version"]):
        raise ValueError("proof config version must be semantic-version-shaped")
    resolved = dict(config)
    for field in ("source", "package_root", "work_dir"):
        path = Path(config[field]).expanduser()
        if not path.is_absolute():
            path = (config_path.parent / path).resolve()
        resolved[field] = str(path)
    for field in ("store_dir", "proofs_dir", "quality_dir"):
        if isinstance(config.get(field), str) and config[field].strip():
            path = Path(config[field]).expanduser()
            if not path.is_absolute():
                path = (config_path.parent / path).resolve()
            resolved[field] = str(path)
    guidance = config.get("guidance")
    if guidance is None:
        resolved["guidance"] = default_guidance(
            str(config.get("book_type") or config["template_id"]),
            source_label="proof",
            config=load_quality_config(),
        )
    elif not isinstance(guidance, dict):
        raise ValueError("proof config guidance must be an object")
    resolved.setdefault("covers", [])
    resolved.setdefault("require_unique_art", True)
    resolved.setdefault("ocr", True)
    resolved.setdefault("allow_existing_package", False)
    resolved.setdefault("register_deliverable", True)
    resolved.setdefault("review_requested", True)
    return resolved


def build_proof(config_path: Path) -> dict[str, Any]:
    config_path = Path(config_path).resolve()
    config = _sanitize_config(json.loads(config_path.read_text(encoding="utf-8")), config_path)
    source_path = Path(config["source"]).resolve()
    if not source_path.is_file():
        raise FileNotFoundError(f"source not found: {source_path}")
    work = Path(config["work_dir"]).resolve()
    work.mkdir(parents=True, exist_ok=True)
    package_root = Path(config["package_root"]).resolve()
    slug = re.sub(r"[^a-z0-9]+", "-", config["title"].lower()).strip("-")
    destination = package_root / slug / config["version"] / "source"
    if destination.exists():
        if not config.get("allow_existing_package"):
            raise ValueError(f"package already exists: {destination}; raise version or set allow_existing_package")
    else:
        command = [sys.executable, "-m", "package_book", str(source_path), "--version", config["version"],
                   "--root", str(package_root), "--print-pdf", "--epub"]
        if config.get("epubcheck"):
            command += ["--epubcheck", str(Path(config["epubcheck"]).expanduser().resolve())]
        _run(command)
    if not (destination / "manifest.json").is_file():
        raise ValueError(f"packaged edition is incomplete: {destination}")
    # Copy package preview inputs into the proof work dir for presentation and audit.
    for name in ("interior.pdf", "interior.epub", "source.json", "template-plan.json", "manifest.json", "interior.html"):
        source = destination / name
        if source.is_file():
            shutil.copyfile(source, work / name)
    manifest = json.loads((destination / "manifest.json").read_text(encoding="utf-8"))
    source = json.loads(source_path.read_text(encoding="utf-8"))
    plan = json.loads((destination / "template-plan.json").read_text(encoding="utf-8"))

    # Covers: specs become work/covers/specs with exact interior linking.
    (work / "covers").mkdir(exist_ok=True)
    specs_dir = work / "covers" / "specs"
    specs_dir.mkdir(exist_ok=True)
    cover_rows: list[dict[str, Any]] = []
    for cover in config.get("covers") or []:
        name = str(cover.get("name") or "").strip()
        spec_source = Path(cover.get("spec") or "").expanduser()
        if not name or not str(cover.get("spec") or "").strip():
            raise ValueError("each cover needs a name and a spec path")
        if not spec_source.is_absolute():
            spec_source = (config_path.parent / spec_source).resolve()
        if not spec_source.is_file():
            raise FileNotFoundError(f"cover spec not found: {spec_source}")
        spec = json.loads(spec_source.read_text(encoding="utf-8"))
        spec["interior_pdf"] = str((destination / "interior.pdf").resolve())
        spec_path = specs_dir / f"{name}.json"
        _write_json(spec_path, spec)
        output = work / "covers" / f"{name}.pdf"
        output.unlink(missing_ok=True)
        output.with_suffix(".receipt.json").unlink(missing_ok=True)
        _run([sys.executable, "-m", "cover_composer", str(spec_path), "--output", str(output)])
        cover_rows.append({"name": name})
    cover_rows = _render_cover_previews(work, cover_rows)

    # Directions retained as lightweight provenance metadata.
    for key, folder in (("art_directions", "art-directions"), ("cover_directions", "cover-directions")):
        target = work / folder
        if target.exists():
            shutil.rmtree(target)
        target.mkdir()
        for item in config.get(key) or []:
            path = Path(item).expanduser()
            if not path.is_absolute():
                path = (config_path.parent / path).resolve()
            if not path.is_file():
                raise FileNotFoundError(f"direction file not found: {path}")
            shutil.copyfile(path, target / path.name)

    scenes = _scene_provenance(source, work)
    spreads = _render_interior_previews(work, plan, int(manifest.get("page_count") or 0))

    # Automated proof audit, including art OCR when assets exist.
    audit_path = work / "proof-audit.json"
    audit_path.unlink(missing_ok=True)
    audit_command = [sys.executable, "-m", "proof_audit", str(destination / "manifest.json"),
                     "--output", str(audit_path)]
    if config.get("ocr"):
        audit_command += ["--ocr", "--ocr-cache", str(work / "ocr-cache.json")]
    if cover_rows:
        audit_command += ["--covers-dir", str(work / "covers")]
        if config.get("cover_legibility"):
            audit_command += ["--fronts-dir", str(work / "previews" / "covers")]
    if config.get("require_unique_art"):
        audit_command.append("--require-unique-art")
    result = subprocess.run(audit_command, cwd=SCENARIO_ROOT, env=_engine_env(), capture_output=True, text=True, timeout=1800)
    if not audit_path.is_file():
        raise RuntimeError(f"proof audit did not produce a report: {result.stderr[-2000:]}")
    audit = json.loads(audit_path.read_text(encoding="utf-8"))
    if not audit.get("passed"):
        raise RuntimeError(f"proof audit failed: {audit.get('failures') or ['unknown audit failure']}")

    composition = _composition_checks(manifest)
    summary = {
        "title": manifest.get("title") or config["title"],
        "version": manifest.get("package_version") or config["version"],
        "template_id": manifest.get("template_id") or config["template_id"],
        "book_type": config.get("book_type") or manifest.get("template_id") or config["template_id"],
        "page_count": manifest.get("page_count"),
        "package_dir": str(destination),
        "covers": cover_rows,
        "composition": composition,
        "epub": manifest.get("digital"),
        "pdf_bytes": (manifest.get("files") or {}).get("interior.pdf", {}).get("bytes"),
        "pdf_sha256": (manifest.get("files") or {}).get("interior.pdf", {}).get("sha256"),
        "epub_sha256": (manifest.get("files") or {}).get("interior.epub", {}).get("sha256"),
        "spreads": spreads,
        "scenes": scenes,
        "generated_at": datetime.now(timezone.utc).isoformat(timespec="seconds").replace("+00:00", "Z"),
        "audit": {"passed": audit.get("passed"), "failures": audit.get("failures") or [], "warnings": audit.get("warnings") or []},
    }
    _write_json(work / "proof-summary.json", summary)
    (work / "BOOK-PROOF.md").write_text(_book_proof_markdown(summary, audit), encoding="utf-8")

    expected_edition_dir = destination
    # The package files are already copied to work; edition import uses the package dir.
    identity = _import_retained_edition(work, expected_edition_dir, config, summary, audit)
    store_dir = Path(config.get("store_dir") or default_store())
    quality_dir = Path(config.get("quality_dir") or default_quality_dir())
    ledger = QualityLedger(quality_dir, store_dir)
    deliverable = None
    if config.get("register_deliverable", True):
        deliverable = register_deliverable(
            store_dir, identity,
            at=config.get("deliverable_at"),
            review_requested=bool(config.get("review_requested", True)),
        )
    snapshot = ledger.capture_snapshot(identity, build_context=config.get("guidance"))
    quality_check = ledger.check(identity)
    _write_json(work / "quality-check.json", quality_check)
    proofs_dir = Path(config.get("proofs_dir") or (Path.home() / ".vrooli" / "cache" / "vrooli" / "book-studio" / "proofs")).expanduser()
    library = ProofLibrary(proofs_dir)
    record = library.ingest_bundle(work, store_dir=store_dir, edition_id=identity)
    catalog_output = config.get("catalog_output")
    if catalog_output:
        catalog_path = Path(catalog_output).expanduser()
        if not catalog_path.is_absolute():
            catalog_path = (config_path.parent / catalog_path).resolve()
        write_catalog(store_dir, catalog_path)
    return {
        "edition_id": identity,
        "proof_id": record["proof_id"],
        "title": record["title"],
        "audit": record["audit"],
        "covers": len(record.get("covers") or []),
        "scenes": len(record.get("scenes") or []),
        "spreads": len(record.get("spreads") or []),
        "proofs_dir": str(proofs_dir),
        "snapshot_id": snapshot["snapshot_id"],
        "quality_dir": str(quality_dir),
        "quality_check": {
            key: quality_check[key]
            for key in ("status", "own_count", "shared_count", "open_count", "blocker_count", "warnings")
        },
        **({"deliverable": deliverable} if deliverable else {}),
    }


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("config", type=Path)
    args = parser.parse_args(argv)
    try:
        result = build_proof(args.config)
    except (OSError, ValueError, RuntimeError, KeyError, TypeError) as error:
        print(f"proof build failed: {error}", file=sys.stderr)
        return 2
    print(json.dumps(result, indent=2, sort_keys=True))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
