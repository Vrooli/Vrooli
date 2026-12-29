#!/usr/bin/env python3
"""Audit a retained book proof package and its live covers end to end."""
from __future__ import annotations

import argparse
import hashlib
import json
import re
import subprocess
import sys
from pathlib import Path
from zipfile import ZipFile

from pypdf import PdfReader

from checks import rule
from checks.composition import inspect_composition_pdf
from checks.cover import inspect_cover_thumbnail, read_lettering
from checks.fonts import inspect_pdf_fonts
from checks.image_bounds import inspect_pdf_images

ENGINE = Path(__file__).resolve().parent


def digest(path: Path) -> str:
    return hashlib.sha256(path.read_bytes()).hexdigest()


def verify_file_hashes(edition_dir: Path, files: dict[str, object]) -> dict:
    checked = 0
    mismatches = []
    missing = []
    for name, expected in sorted(files.items()):
        path = edition_dir / name
        if not path.is_file():
            missing.append(name)
            continue
        checked += 1
        expected_hash = expected.get("sha256") if isinstance(expected, dict) else expected
        if expected_hash and digest(path) != expected_hash:
            mismatches.append(name)
        if isinstance(expected, dict) and isinstance(expected.get("bytes"), int) and path.stat().st_size != expected["bytes"]:
            mismatches.append(f"{name}:bytes")
    return {"checked": checked, "missing": missing, "mismatches": sorted(set(mismatches)),
            "passed": not missing and not mismatches}


def inspect_art_diversity(manifest: dict, edition_dir: Path | None = None) -> dict:
    figures = manifest.get("figures") or []
    if not isinstance(figures, list):
        raise ValueError("manifest figures must be an array")
    paths = [row.get("path") for row in figures if isinstance(row, dict) and isinstance(row.get("path"), str)]
    hashes = []
    for row in figures:
        if not isinstance(row, dict):
            continue
        sha = row.get("sha256")
        if not isinstance(sha, str) and edition_dir is not None and isinstance(row.get("path"), str):
            asset = edition_dir / row["path"]
            sha = digest(asset) if asset.is_file() else None
        if isinstance(sha, str):
            hashes.append(sha)
    unique_paths = sorted(set(paths))
    unique_hashes = sorted(set(hashes))
    counts: dict[str, int] = {}
    for sha in hashes:
        counts[sha] = counts.get(sha, 0) + 1
    max_reuse = max(counts.values(), default=0)
    return {
        "spreads": len(figures),
        "unique_paths": len(unique_paths),
        "unique_hashes": len(unique_hashes),
        "max_reuse": max_reuse,
        "all_spreads_unique": bool(figures) and max_reuse == 1,
    }


def _ocr_blocks(path: Path) -> list[dict]:
    return read_lettering(path).get("blocks", [])


def inspect_art_lettering(paths: list[Path], cache_path: Path | None = None) -> dict:
    cache = {}
    if cache_path is not None and cache_path.is_file():
        try:
            cache = json.loads(cache_path.read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError):
            cache = {}
    rows = []
    changed = False
    use_cache = cache_path is not None
    for path in paths:
        key = digest(path) if path.is_file() else str(path)
        cached = cache.get(key) if use_cache else None
        if isinstance(cached, dict) and "suspects" in cached:
            suspects = cached["suspects"]
            recognized_text = cached.get("recognized_text", "")
        else:
            blocks = _ocr_blocks(path)
            suspects = []
            for block in blocks:
                text = str(block.get("text", "")).strip()
                conf = float(block.get("confidence", 0))
                alnum = re.sub(r"[^A-Za-z0-9]", "", text)
                if conf >= 0.8 and len(alnum) >= 3:
                    suspects.append({"text": text, "confidence": conf})
            recognized_text = " ".join(str(b.get("text", "")) for b in blocks).strip()
            if use_cache:
                cache[key] = {"suspects": suspects, "recognized_text": recognized_text}
                changed = True
        rows.append({"path": str(path), "suspects": suspects, "recognized_text": recognized_text})
    if cache_path is not None and changed:
        cache_path.parent.mkdir(parents=True, exist_ok=True)
        cache_path.write_text(json.dumps(cache, indent=2, sort_keys=True) + "\n", encoding="utf-8")
    failures = [row["path"] for row in rows if row["suspects"]]
    return {"checked": len(rows), "rows": rows, "failures": failures, "passed": not failures}


def inspect_epub_structure(path: Path) -> dict:
    if not path.is_file():
        return {"passed": False, "error": "missing"}
    with ZipFile(path) as archive:
        names = archive.namelist()
        first = names[0] if names else None
        stored = first == "mimetype" and archive.getinfo("mimetype").compress_type == 0
        required = {"META-INF/container.xml", "EPUB/package.opf", "EPUB/nav.xhtml", "EPUB/text/book.xhtml"}
        missing = sorted(required - set(names))
    return {"passed": stored and not missing, "mimetype_first_stored": stored,
            "missing": missing, "entries": len(names)}


def _inspect_pdf_report(pdf: Path, manifest: dict) -> dict:
    reader = PdfReader(str(pdf))
    pages = len(reader.pages)
    reading_level = (manifest.get("typography") or {}).get("reading_level")
    fonts = None
    font_warnings = []
    if isinstance(reading_level, str) and reading_level:
        from build_interior import resolve_type_preset
        from checks.fonts import _family_key
        _, type_fonts = resolve_type_preset(reading_level)
        requested = sorted({font["family"] for font in type_fonts.values()})
        try:
            fonts = inspect_pdf_fonts(pdf, requested)
        except ValueError as error:
            result = subprocess.run(["pdffonts", str(pdf)], check=True, capture_output=True, text=True)
            rows = [line.split()[0] for line in result.stdout.splitlines()[2:] if line.split()]
            embedded_keys = {_family_key(name) for name in rows if _family_key(name)}
            missing = [name for name in requested if _family_key(name) not in embedded_keys]
            fonts = {"requested_registry_families": requested, "embedded_pdf_families": rows,
                     "missing": missing, "error": str(error)}
            if rows and len(missing) < len(requested):
                font_warnings.append(f"requested font family not used in template render: {', '.join(missing)}")
            else:
                fonts["error"] = str(error)
    imagery = inspect_pdf_images(pdf, fail_on_bounds=False)
    placements = imagery.get("placements", [])
    minimum_dpi = min((row.get("effective_dpi", 0) for row in placements), default=0)
    expected_pages = manifest.get("page_count")
    return {
        "pages": pages,
        "expected_pages": expected_pages,
        "page_count_matches": expected_pages is None or pages == expected_pages,
        "fonts": fonts,
        "fonts_passed": (bool(fonts.get("embedded_pdf_families", [])) if isinstance(fonts, dict) else bool(fonts)) if fonts is not None else None,
        "font_warnings": font_warnings,
        "images_checked": len(placements),
        "minimum_effective_dpi": round(minimum_dpi, 2) if placements else None,
        "dpi_gate": 300,
        "dpi_passed": (not placements) or minimum_dpi + 1e-6 >= 300,
    }


def _cover_report(covers_dir: Path | None, fronts_dir: Path | None, title: str, interior_pdf: Path) -> dict | None:
    if covers_dir is None and fronts_dir is None:
        return None
    receipts = []
    if covers_dir is not None and covers_dir.is_dir():
        interior_sha = digest(interior_pdf) if interior_pdf.is_file() else None
        for path in sorted(covers_dir.glob("*.receipt.json")):
            try:
                receipt = json.loads(path.read_text(encoding="utf-8"))
            except (OSError, json.JSONDecodeError) as error:
                receipts.append({"receipt": path.name, "passed": False, "error": str(error)})
                continue
            pdf = path.with_name(path.name.removesuffix(".receipt.json") + ".pdf")
            pdf_ok = pdf.is_file() and digest(pdf) == receipt.get("pdf_sha256")
            linked = receipt.get("inputs", {}).get("interior_pdf_sha256")
            interior_ok = interior_sha is None or linked == interior_sha
            direction = receipt.get("generated_direction") or {}
            contrast = direction.get("zone_contrast")
            contrast_ok = isinstance(contrast, (int, float)) and contrast >= 4.5 if direction else True
            receipts.append({
                "receipt": path.name, "pdf": pdf.name, "pdf_hash_ok": pdf_ok,
                "interior_hash_ok": interior_ok, "zone_contrast": contrast,
                "style_id": direction.get("style_id"),
                "passed": pdf_ok and interior_ok and contrast_ok,
            })
    legibility = []
    if fronts_dir is not None and fronts_dir.is_dir():
        for front in sorted(fronts_dir.glob("*-front.png")):
            try:
                result = inspect_cover_thumbnail(front, title)
                legibility.append({"front": front.name, "passed": result["passed"],
                                   "failures": result["failures"],
                                   "variants_checked": len(result["checks"])})
            except Exception as error:  # noqa: BLE001 - audited report must retain errors
                legibility.append({"front": front.name, "passed": False, "error": str(error)})
    return {
        "receipts": receipts,
        "receipts_passed": all(row["passed"] for row in receipts) if receipts else None,
        "legibility": legibility,
        "legibility_passed": all(row["passed"] for row in legibility) if legibility else None,
    }


def inspect_continuity(edition: Path, manifest: dict, review: dict | None) -> dict:
    """Bind visual observations to this exact sequence and final crop."""
    pdf = edition / "interior.pdf"
    expected = {
        "interior_sha256": digest(pdf) if pdf.is_file() else None,
        "spreads": {},
    }
    problems = []
    for figure in manifest.get("figures", []):
        if not isinstance(figure, dict) or not figure.get("id") or not figure.get("path"):
            problems.append("missing spread id or art path")
            continue
        key = figure["id"]
        asset = edition / figure["path"]
        if key in expected["spreads"] or not asset.is_file():
            problems.append(f"{key}: duplicate id or missing art")
        expected["spreads"][key] = digest(asset) if asset.is_file() else None
    if not expected["spreads"] or not expected["interior_sha256"]:
        problems.append("missing spreads or interior")
    if review is None:
        return {"passed": None, "expected": expected, "problems": problems + ["visual review pending"]}
    if not isinstance(review, dict):
        raise ValueError("continuity review must be an object")
    if review.get("edition") != expected:
        problems.append("art or interior changed since visual review")
    if "cover_sha256" in review and not any(
        digest(path) == review["cover_sha256"] for path in (edition / "covers").glob("*.pdf")
    ):
        problems.append("reviewed cover absent or changed")
    observations = review.get("observations")
    if not isinstance(observations, dict) or observations.keys() != expected["spreads"].keys():
        problems.append("review must cover every spread exactly")
    else:
        for key, row in observations.items():
            if not isinstance(row, dict):
                problems.append(f"{key}: missing observations")
                continue
            for dimension in ("cast", "material", "setting"):
                note = row.get(dimension)
                if not isinstance(note, str) or not note.strip():
                    problems.append(f"{key}: missing {dimension}")
            if row.get("decision") != "keep":
                problems.append(f"{key}: revise or review")
    return {"passed": not problems, "expected": expected, "problems": problems}


def inspect_manifest(
    manifest_path: Path,
    *,
    check_ocr: bool = False,
    covers_dir: Path | None = None,
    fronts_dir: Path | None = None,
    require_unique_art: bool = False,
    continuity_review: Path | None = None,
    ocr_cache: Path | None = None,
) -> dict:
    manifest_path = manifest_path.resolve(strict=True)
    edition_dir = manifest_path.parent
    manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
    files = manifest.get("files")
    if not isinstance(files, dict):
        raise ValueError("manifest files must be an object")
    file_report = verify_file_hashes(edition_dir, files)
    pdf = edition_dir / "interior.pdf"
    epub = edition_dir / "interior.epub"
    pdf_report = _inspect_pdf_report(pdf, manifest) if pdf.is_file() else {"error": "missing", "page_count_matches": False, "dpi_passed": False, "fonts_passed": False}
    template_id = manifest.get("template_id")
    composition = None
    if pdf.is_file() and template_id:
        composition = inspect_composition_pdf(pdf, template_id=template_id)
        composition_passed = all(
            result.get("passed", True) for result in composition.values() if isinstance(result, dict)
        )
    else:
        composition_passed = False
    epubs = inspect_epub_structure(epub)
    diversity = inspect_art_diversity(manifest, edition_dir)
    warnings = []
    if not diversity["all_spreads_unique"]:
        warnings.append(f"art reuse: max {diversity['max_reuse']} spread(s) share one asset")
    warnings.extend(pdf_report.get("font_warnings") or [])
    ocr_report = None
    if check_ocr:
        paths = [edition_dir / row["path"] for row in manifest.get("figures", []) if isinstance(row, dict) and isinstance(row.get("path"), str)]
        ocr_report = inspect_art_lettering(sorted(set(paths)), ocr_cache)
    covers = _cover_report(covers_dir, fronts_dir, str(manifest.get("title") or ""), pdf)

    failures = []
    continuity = None
    if continuity_review or template_id == "picture-book":
        review = json.loads(continuity_review.read_text()) if continuity_review else None
        continuity = inspect_continuity(edition_dir, manifest, review)
        if continuity_review and not continuity["passed"]:
            failures.append("illustration continuity review incomplete or requires revision")
        elif not continuity_review:
            warnings.append("visual continuity unreviewed")
    if not file_report["passed"]:
        failures.append("file hashes do not match manifest")
    if not pdf_report.get("page_count_matches"):
        failures.append("PDF page count differs from manifest")
    if not pdf_report.get("fonts_passed"):
        failures.append("PDF font embedding check failed")
    if not pdf_report.get("dpi_passed", True):
        failures.append("PDF image effective dpi below 300")
    if composition is None:
        failures.append("composition checks not run")
    elif not composition_passed:
        failures.append("composition checks failed")
    if not epubs["passed"]:
        failures.append("EPUB structure check failed")
    if require_unique_art and not diversity["all_spreads_unique"]:
        failures.append("spread art is reused")
    if ocr_report is not None and not ocr_report["passed"]:
        failures.append("art OCR found possible lettering")
    if covers is not None:
        if covers.get("receipts_passed") is False:
            failures.append("cover receipt check failed")
        if covers.get("legibility_passed") is False:
            failures.append("cover thumbnail legibility check failed")
    report = {
        "schema_version": 1,
        "manifest": str(manifest_path),
        "title": manifest.get("title"),
        "version": manifest.get("package_version") or manifest.get("version"),
        "template_id": template_id,
        "passed": not failures,
        "failures": failures,
        "warnings": warnings,
        "checks": {
            "files": file_report,
            "pdf": pdf_report,
            "composition": {"passed": composition_passed, "results": composition},
            "epub": epubs,
            "art_diversity": diversity,
            "continuity": continuity,
            "ocr": ocr_report,
            "covers": covers,
        },
    }
    return report


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("manifest", type=Path)
    parser.add_argument("--ocr", action="store_true", help="OCR retained art assets for accidental lettering")
    parser.add_argument("--covers-dir", type=Path, help="directory of cover PDFs and receipts to verify")
    parser.add_argument("--fronts-dir", type=Path, help="directory of rendered *-front.png covers to OCR-test")
    parser.add_argument("--continuity-review", type=Path, help="require complete visual observations for this edition")
    parser.add_argument("--require-unique-art", action="store_true")
    parser.add_argument("--ocr-cache", type=Path, help="cache file keyed by asset SHA-256 for deterministic OCR reuse")
    parser.add_argument("--output", type=Path)
    args = parser.parse_args(argv)
    try:
        report = inspect_manifest(
            args.manifest, check_ocr=args.ocr, covers_dir=args.covers_dir,
            fronts_dir=args.fronts_dir, require_unique_art=args.require_unique_art,
            ocr_cache=args.ocr_cache, continuity_review=args.continuity_review,
        )
    except (OSError, ValueError, KeyError, subprocess.CalledProcessError) as error:
        print(f"proof audit failed: {error}", file=sys.stderr)
        return 2
    text = json.dumps(report, indent=2) + "\n"
    if args.output:
        args.output.parent.mkdir(parents=True, exist_ok=True)
        args.output.write_text(text, encoding="utf-8")
    else:
        print(text, end="")
    return 0 if report["passed"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
