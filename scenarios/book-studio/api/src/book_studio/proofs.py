"""Proof-library storage and presentation records for Book Studio.

The edition store keeps immutable book package bytes. This module owns the
derived proof-library surface under the Book Studio data root: web-sized
previews, cover/preview assets, audit gates and a compact index the API and
UI read. All writes stay inside the explicit proofs directory passed by the
API composition root (resolved through api-core/storage).
"""
from __future__ import annotations

import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile
from datetime import datetime, timezone
from typing import Any

from PIL import Image, ImageDraw
from pypdf import PdfReader, PdfWriter

PROOF_SCHEMA = 1
PROOF_ID = re.compile(r"^[0-9a-f]{64}$")
SAFE_NAME = re.compile(r"^[A-Za-z0-9][A-Za-z0-9._-]*$")
INDEX_NAME = "index.json"


def digest_bytes(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def digest(path: Path) -> str:
    return digest_bytes(path.read_bytes())


def _atomic_write(path: Path, data: bytes) -> None:
    path.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
    fd, temp = tempfile.mkstemp(prefix=".tmp-", dir=path.parent)
    temp_path = Path(temp)
    try:
        with os.fdopen(fd, "wb") as stream:
            stream.write(data)
            stream.flush()
            os.fsync(stream.fileno())
        os.replace(temp_path, path)
    finally:
        temp_path.unlink(missing_ok=True)


def _write_json(path: Path, value: Any) -> None:
    _atomic_write(path, (json.dumps(value, indent=2, sort_keys=True, ensure_ascii=False) + "\n").encode("utf-8"))


def _copy_file(source: Path, target: Path) -> None:
    if not source.is_file():
        raise FileNotFoundError(f"missing proof bundle file: {source}")
    target.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
    shutil.copyfile(source, target)


def _truthy(path: Path) -> bool:
    return path.is_file()


def _audit_gates(audit: dict[str, Any]) -> list[dict[str, Any]]:
    checks = audit.get("checks") if isinstance(audit.get("checks"), dict) else {}
    rows: list[dict[str, Any]] = []
    def add(gate_id: str, label: str, passed: Any, detail: str = "") -> None:
        rows.append({"id": gate_id, "label": label, "passed": passed,
                     "detail": detail, "status": "pass" if passed else ("fail" if passed is False else "notice")})
    files = checks.get("files") or {}
    add("files", "File hashes match the retained manifest", files.get("passed"), f"{files.get('checked', 0)} files checked")
    pdf = checks.get("pdf") or {}
    add("pdf-pages", "PDF page count matches the manifest", pdf.get("page_count_matches"), f"{pdf.get('pages')} pages")
    add("pdf-fonts", "PDF fonts are embedded", pdf.get("fonts_passed"))
    add("pdf-dpi", "PDF image effective resolution is at least 300 dpi", pdf.get("dpi_passed"),
        f"{pdf.get('minimum_effective_dpi')} dpi minimum")
    composition = checks.get("composition") or {}
    add("composition", "Composition checks pass", composition.get("passed"))
    epub = checks.get("epub") or {}
    add("epub", "EPUB structure is valid", epub.get("passed"))
    diversity = checks.get("art_diversity") or {}
    add("unique-art", "Every spread has unique artwork", diversity.get("all_spreads_unique"),
        f"{diversity.get('unique_hashes', 0)} unique scenes across {diversity.get('spreads', 0)} spreads")
    ocr = checks.get("ocr")
    if isinstance(ocr, dict):
        add("ocr", "Art OCR found no accidental lettering", ocr.get("passed"), f"{ocr.get('checked', 0)} assets checked")
    covers = checks.get("covers")
    if isinstance(covers, dict):
        add("cover-receipts", "Cover receipts link the exact interior PDF", covers.get("receipts_passed"))
        legibility = covers.get("legibility")
        if legibility is not None:
            add("cover-legibility", "Cover title legibility passes", covers.get("legibility_passed"),
                f"{len(legibility)} covers checked")
    return rows


def _cover_entries(summary: dict[str, Any]) -> list[dict[str, Any]]:
    raw = summary.get("covers")
    if not isinstance(raw, list) or not raw:
        single = summary.get("cover")
        raw = [single] if isinstance(single, dict) else []
    return [dict(row) for row in raw if isinstance(row, dict)]


def _sanitize_name(value: str) -> str:
    slug = re.sub(r"[^A-Za-z0-9._-]+", "-", value.strip()).strip("-._")
    if not slug or not SAFE_NAME.fullmatch(slug):
        raise ValueError(f"unsafe proof asset name: {value!r}")
    return slug


def _scene_thumbnail(source: Path, target: Path) -> None:
    target.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
    with Image.open(source) as image:
        image = image.convert("RGB")
        image.thumbnail((720, 420), Image.Resampling.LANCZOS)
        image.save(target, quality=84, optimize=True)


def _proof_summary(record: dict[str, Any]) -> dict[str, Any]:
    covers = record.get("covers") or []
    first = covers[0] if covers else {}
    return {
        "proof_id": record["proof_id"],
        "edition_id": record["edition_id"],
        "title": record.get("title"),
        "version": record.get("version"),
        "template_id": record.get("template_id"),
        "book_type": record.get("book_type"),
        "page_count": record.get("page_count"),
        "audit_passed": (record.get("audit") or {}).get("passed"),
        "audit_failures": (record.get("audit") or {}).get("failures", []),
        "audit_warnings": (record.get("audit") or {}).get("warnings", []),
        "cover_count": len(covers),
        "scene_count": len(record.get("scenes") or []),
        "spread_count": len(record.get("spreads") or []),
        "cover_front": first.get("front_asset"),
        "first_cover_style": first.get("style_id"),
        "whole_book_asset": (record.get("package") or {}).get("whole_book_asset"),
        "updated_at": record.get("updated_at"),
    }


def _merge_whole_book(destination: Path, cover_pdfs: list[Path], interior_pdf: Path) -> dict[str, Any] | None:
    """Keep a cover-first whole-book reading proof beside the interior proof."""
    if not cover_pdfs or not interior_pdf.is_file():
        return None
    target = destination / "whole-book.pdf"
    writer = PdfWriter()
    try:
        for source in [cover_pdfs[0], interior_pdf]:
            for page in PdfReader(str(source)).pages:
                writer.add_page(page)
        destination.mkdir(parents=True, exist_ok=True, mode=0o700)
        with target.open("wb") as handle:
            writer.write(handle)
    except Exception:
        target.unlink(missing_ok=True)
        return None
    return {"whole_book_asset": "whole-book.pdf", "whole_book_sha256": digest(target),
            "whole_book_bytes": target.stat().st_size}


def _rasterize_cover(pdf: Path, receipt: dict[str, Any], target_dir: Path, slug: str) -> dict[str, str]:
    target_dir.mkdir(parents=True, exist_ok=True, mode=0o700)
    with tempfile.TemporaryDirectory(prefix="proof-cover-") as temp:
        prefix = Path(temp) / "wrap"
        subprocess.run(["pdftoppm", "-f", "1", "-l", "1", "-png", "-r", "120", str(pdf), str(prefix)],
                       check=True, capture_output=True, text=True)
        wrap_source = Path(temp) / "wrap-1.png"
        with Image.open(wrap_source) as image:
            wrap = image.convert("RGB")
            wrap_path = target_dir / f"{slug}-wrap.png"
            wrap.save(wrap_path, optimize=True)
            geometry = receipt.get("geometry") or {}
            trim = receipt.get("trim") or {}
            try:
                dpi = 120
                bleed = float(geometry["bleed_in"])
                spine = float(geometry["spine_width_in"])
                trim_width = float(trim["width_in"])
                trim_height = float(trim["height_in"])
                left = round((bleed + trim_width + spine) * dpi)
                top = round(bleed * dpi)
                width = round(trim_width * dpi)
                height = round(trim_height * dpi)
                front = wrap.crop((left, top, left + width, top + height))
                front_path = target_dir / f"{slug}-front.png"
                front.save(front_path, optimize=True)
            except (KeyError, TypeError, ValueError):
                front_path = wrap_path
    return {"front": front_path.name, "wrap": wrap_path.name}


def _contact_sheet(images: list[Image.Image], labels: list[str], columns: int, thumb: int, padding: int = 16) -> Image.Image:
    rows = max(1, (len(images) + columns - 1) // columns)
    label_height = 22
    sheet = Image.new("RGB", (columns * (thumb + padding) + padding, rows * (thumb + label_height + padding) + padding), (232, 230, 224))
    draw = ImageDraw.Draw(sheet)
    for index, image in enumerate(images):
        copy = image.copy()
        copy.thumbnail((thumb, thumb), Image.Resampling.LANCZOS)
        col, row = index % columns, index // columns
        x = padding + col * (thumb + padding)
        y = padding + row * (thumb + label_height + padding)
        sheet.paste(copy, (x, y))
        draw.text((x + 4, y + thumb + 4), labels[index], fill=(30, 35, 40))
    return sheet


def _page_numbers(plan: dict[str, Any], page_count: int) -> list[tuple[int, int, int]]:
    front = int(plan.get("front_matter_pages", 0))
    spreads = []
    for index, spread in enumerate(plan.get("spreads", []), 1):
        left = front + (index - 1) * 2 + 1
        right = left + 1
        if left >= 1 and right <= page_count:
            spreads.append((index, left, right))
    return spreads


class ProofLibrary:
    def __init__(self, root: Path):
        self.root = Path(root).expanduser().resolve()

    def _proof_dir(self, proof_id: str) -> Path:
        if not PROOF_ID.fullmatch(proof_id):
            raise ValueError("proof id must be a 64-character hexadecimal edition id")
        return self.root / proof_id

    def ingest_bundle(self, bundle: Path, store_dir: Path | None = None, edition_id: str | None = None) -> dict[str, Any]:
        bundle = Path(bundle).expanduser().resolve(strict=True)
        summary_path = bundle / "proof-summary.json"
        audit_path = bundle / "proof-audit.json"
        if not summary_path.is_file() or not audit_path.is_file():
            raise ValueError("proof bundle requires proof-summary.json and proof-audit.json")
        summary = json.loads(summary_path.read_text(encoding="utf-8"))
        audit = json.loads(audit_path.read_text(encoding="utf-8"))
        manifest_path = bundle / "store-edition-manifest.json"
        computed_id = None
        if manifest_path.is_file():
            manifest_bytes = manifest_path.read_bytes()
            computed_id = digest_bytes(manifest_bytes)
            if edition_id and edition_id != computed_id:
                raise ValueError("proof edition id does not match store-edition-manifest.json")
            edition_id = computed_id
        if not edition_id or not PROOF_ID.fullmatch(edition_id):
            raise ValueError("proof bundle needs a valid edition id")
        if store_dir is not None and manifest_path.is_file():
            store_edition = Path(store_dir).expanduser().resolve() / edition_id / ".edition.json"
            if not store_edition.is_file() or digest(store_edition) != edition_id:
                raise ValueError("proof edition is not retained in the edition store with a matching manifest hash")

        proof = self._proof_dir(edition_id)
        staging = Path(tempfile.mkdtemp(prefix=".proof-import-", dir=self.root if self.root.exists() else None))
        if not self.root.exists():
            self.root.mkdir(parents=True, exist_ok=True, mode=0o700)
        # If root didn't exist before, recreate staging inside it for atomic rename on same filesystem.
        if staging.parent != self.root:
            shutil.rmtree(staging, ignore_errors=True)
            staging = Path(tempfile.mkdtemp(prefix=".proof-import-", dir=self.root))
        assets = staging / "assets"
        assets.mkdir(parents=True, exist_ok=True, mode=0o700)
        metadata = staging / "metadata"
        metadata.mkdir(parents=True, exist_ok=True, mode=0o700)
        try:
            covers: list[dict[str, Any]] = []
            for index, cover in enumerate(_cover_entries(summary), 1):
                style_id = str(cover.get("style_id") or cover.get("style") or f"cover-{index}")
                name = str(cover.get("name") or f"{index:02d}-{style_id}")
                slug = _sanitize_name(name)
                front_src = bundle / str(cover.get("front") or f"previews/covers/{name}-front.png")
                wrap_src = bundle / str(cover.get("preview") or f"previews/covers/{name}.png")
                pdf_src = bundle / "covers" / str(cover.get("pdf") or f"{name}.pdf")
                receipt_src = bundle / "covers" / str(cover.get("receipt") or f"{name}.receipt.json")
                entry = {key: value for key, value in cover.items()
                         if key not in {"preview", "front", "pdf", "receipt"}}
                entry["style_id"] = style_id
                entry["slug"] = slug
                entry["front_asset"] = f"covers/{slug}-front.png"
                _copy_file(front_src, assets / entry["front_asset"])
                if _truthy(wrap_src):
                    entry["wrap_asset"] = f"covers/{slug}-wrap.png"
                    _copy_file(wrap_src, assets / entry["wrap_asset"])
                if _truthy(pdf_src):
                    entry["pdf_asset"] = f"covers/{slug}-cover.pdf"
                    _copy_file(pdf_src, assets / entry["pdf_asset"])
                if _truthy(receipt_src):
                    entry["receipt_asset"] = f"covers/{slug}-receipt.json"
                    _copy_file(receipt_src, assets / entry["receipt_asset"])
                covers.append(entry)

            contact_src = bundle / "previews" / "interior-contact-sheet.png"
            if _truthy(contact_src):
                _copy_file(contact_src, assets / "contact-sheet.png")
            cover_sheet_src = bundle / "previews" / "cover-directions.png"
            if _truthy(cover_sheet_src):
                _copy_file(cover_sheet_src, assets / "cover-directions.png")

            spreads: list[dict[str, Any]] = []
            for spread in summary.get("spreads") or []:
                if not isinstance(spread, dict) or not isinstance(spread.get("image"), str):
                    continue
                source = bundle / spread["image"]
                if not _truthy(source):
                    continue
                rel = "spreads/" + _sanitize_name(Path(spread["image"]).name)
                _copy_file(source, assets / rel)
                spreads.append({"spread": spread.get("spread"), "pages": spread.get("pages"), "asset": rel})

            scenes: list[dict[str, Any]] = []
            raw_scenes = summary.get("scenes") or {}
            if (not raw_scenes) and (bundle / "scene-provenance.json").is_file():
                raw_scenes = json.loads((bundle / "scene-provenance.json").read_text(encoding="utf-8"))
            if isinstance(raw_scenes, dict):
                scene_items = sorted(raw_scenes.items(), key=lambda item: int(re.sub(r"\D+", "", item[0]) or 0))
            else:
                scene_items = [(f"scene-{path.stem.split('-')[-1]}", {}) for path in sorted((bundle / "previews" / "scenes").glob("scene-*.jpg"))]
            for key, scene in scene_items:
                if not isinstance(scene, dict):
                    continue
                number = int(re.sub(r"\D+", "", str(key)) or len(scenes) + 1)
                rel = f"scenes/scene-{number}.jpg"
                candidates = [bundle / "previews" / "scenes" / f"scene-{number}.jpg",
                              bundle / "generated" / "raw" / f"scene-{number}.png"]
                source = next((candidate for candidate in candidates if _truthy(candidate)), None)
                asset = None
                if source is not None:
                    _scene_thumbnail(source, assets / rel)
                    asset = rel
                entry = {k: v for k, v in scene.items() if k not in {"raw_path", "print_path"}}
                if not entry.get("style_id") and entry.get("style_id") is None:
                    entry["style_id"] = entry.get("style_id") or ""
                entry.update({"number": number, "id": str(key), "asset": asset})
                scenes.append(entry)

            # Copy lightweight provenance and guide metadata alongside the proof.
            for name in ("proof-audit.json", "scene-provenance.json", "BOOK-PROOF.md", "scene-provenance-v3.json"):
                source = bundle / name
                if _truthy(source):
                    _copy_file(source, metadata / name)
            for dirname in ("art-directions", "cover-directions"):
                source_dir = bundle / dirname
                if source_dir.is_dir():
                    target_dir = metadata / dirname
                    target_dir.mkdir(parents=True, exist_ok=True, mode=0o700)
                    for item in sorted(source_dir.iterdir()):
                        if item.is_file() and item.suffix.lower() in {".json", ".svg", ".md"}:
                            _copy_file(item, target_dir / item.name)

            now = datetime.now(timezone.utc).isoformat(timespec="seconds").replace("+00:00", "Z")
            interior_source = (Path(store_dir).expanduser().resolve() / edition_id / "interior.pdf") if store_dir is not None else None
            whole_book = _merge_whole_book(
                assets,
                [assets / entry["pdf_asset"] for entry in covers if entry.get("pdf_asset")],
                interior_source if interior_source is not None else Path(),
            )
            package = {
                "pdf_sha256": summary.get("pdf_sha256"),
                "pdf_bytes": summary.get("pdf_bytes"),
                "epub_sha256": summary.get("epub_sha256"),
                "epub_bytes": (summary.get("epub") or {}).get("bytes"),
                **(whole_book or {}),
            }
            record = {
                "schema_version": PROOF_SCHEMA,
                "proof_id": edition_id,
                "edition_id": edition_id,
                "title": summary.get("title"),
                "version": summary.get("version"),
                "template_id": summary.get("template_id"),
                "book_type": summary.get("book_type") or summary.get("template_id"),
                "page_count": summary.get("page_count"),
                "updated_at": now,
                "composition": summary.get("composition") or {},
                "package": package,
                "covers": covers,
                "scenes": scenes,
                "spreads": spreads,
                "preview": {
                    "contact_sheet": "contact-sheet.png" if _truthy(assets / "contact-sheet.png") else None,
                    "cover_directions": "cover-directions.png" if _truthy(assets / "cover-directions.png") else None,
                },
                "audit": {
                    "passed": bool(audit.get("passed")),
                    "failures": audit.get("failures") or [],
                    "warnings": audit.get("warnings") or [],
                    "gates": _audit_gates(audit),
                },
                "metadata": {
                    "proof_audit": "proof-audit.json" if _truthy(metadata / "proof-audit.json") else None,
                    "scene_provenance": "scene-provenance.json" if _truthy(metadata / "scene-provenance.json") else None,
                    "book_proof": "BOOK-PROOF.md" if _truthy(metadata / "BOOK-PROOF.md") else None,
                },
            }
            _write_json(staging / "proof.json", record)
            if proof.exists():
                shutil.rmtree(proof)
            os.replace(staging, proof)
        except Exception:
            shutil.rmtree(staging, ignore_errors=True)
            raise
        self.rebuild_index()
        return record

    def rebuild_from_edition(self, store_dir: Path, edition_id: str) -> dict[str, Any]:
        """Rebuild a proof presentation record from canonical retained edition files."""
        store_dir = Path(store_dir).expanduser().resolve()
        if not PROOF_ID.fullmatch(edition_id):
            raise ValueError("edition id must be 64-character hexadecimal")
        edition = store_dir / edition_id
        manifest_path = edition / ".edition.json"
        if not manifest_path.is_file() or digest(manifest_path) != edition_id:
            raise ValueError("retained edition manifest does not match its identity")
        manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
        package_path = edition / "package-manifest.json"
        if package_path.is_file():
            package_manifest = json.loads(package_path.read_text(encoding="utf-8"))
        else:
            package_manifest = {}
        source_path = edition / "source.json"
        source = json.loads(source_path.read_text(encoding="utf-8")) if source_path.is_file() else {}
        plan_path = edition / "template-plan.json"
        plan = json.loads(plan_path.read_text(encoding="utf-8")) if plan_path.is_file() else {}
        audit_path = edition / "proof-audit.json"
        audit = json.loads(audit_path.read_text(encoding="utf-8")) if audit_path.is_file() else {"passed": False, "failures": ["proof audit metadata missing"], "warnings": [], "checks": {}}
        proof = self._proof_dir(edition_id)
        staging = Path(tempfile.mkdtemp(prefix=".proof-rebuild-", dir=self.root if self.root.exists() else None))
        if not self.root.exists():
            self.root.mkdir(parents=True, exist_ok=True, mode=0o700)
        if staging.parent != self.root:
            shutil.rmtree(staging, ignore_errors=True)
            staging = Path(tempfile.mkdtemp(prefix=".proof-rebuild-", dir=self.root))
        assets = staging / "assets"
        assets.mkdir(parents=True, exist_ok=True, mode=0o700)
        metadata = staging / "metadata"
        metadata.mkdir(parents=True, exist_ok=True, mode=0o700)
        try:
            covers: list[dict[str, Any]] = []
            for receipt_path in sorted((edition / "covers").glob("*.receipt.json")):
                slug = _sanitize_name(receipt_path.name.removesuffix(".receipt.json"))
                pdf_path = receipt_path.with_name(receipt_path.name.removesuffix(".receipt.json") + ".pdf")
                if not pdf_path.is_file():
                    continue
                receipt = json.loads(receipt_path.read_text(encoding="utf-8"))
                gd = receipt.get("generated_direction") or {}
                names = _rasterize_cover(pdf_path, receipt, assets / "covers", slug)
                _copy_file(pdf_path, assets / "covers" / f"{slug}-cover.pdf")
                _copy_file(receipt_path, assets / "covers" / f"{slug}-receipt.json")
                cover = {
                    "name": slug, "slug": slug,
                    "style_id": gd.get("style_id"), "style": gd.get("style_id"),
                    "style_name": gd.get("style_name"), "art_sha256": gd.get("art_sha256"),
                    "pdf_sha256": receipt.get("pdf_sha256"),
                    "contrast": gd.get("zone_contrast"), "raw_contrast": gd.get("raw_zone_contrast"),
                    "zone": (gd.get("title_zone") or {}).get("band"),
                    "wash": gd.get("needs_title_wash"), "palette": gd.get("palette"),
                    "fonts": {k: v.get("family") for k, v in (gd.get("fonts") or {}).items() if isinstance(v, dict)},
                    "aesthetic_refs": gd.get("aesthetic_refs") or [],
                    "interior_pdf_sha256": (receipt.get("inputs") or {}).get("interior_pdf_sha256"),
                    "front_asset": f"covers/{names['front']}", "wrap_asset": f"covers/{names['wrap']}",
                    "pdf_asset": f"covers/{slug}-cover.pdf", "receipt_asset": f"covers/{slug}-receipt.json",
                }
                covers.append(cover)
            # cover directions contact sheet
            if covers:
                thumbs, labels = [], []
                for cover in covers:
                    with Image.open(assets / cover["front_asset"]) as image:
                        thumbs.append(image.convert("RGB"))
                    labels.append(cover.get("style_name") or cover.get("style_id") or "cover")
                sheet = _contact_sheet(thumbs, labels, 3, 320, 20)
                sheet.save(assets / "cover-directions.png", optimize=True)
            # interior page rasters
            page_images: list[Image.Image] = []
            page_prefix = staging / "pages"
            subprocess.run(["pdftoppm", "-png", "-r", "72", str(edition / "interior.pdf"), str(page_prefix)],
                           check=True, capture_output=True, text=True)
            page_files = sorted(staging.glob("pages-*.png"))
            projected_pages = []
            for file in page_files:
                with Image.open(file) as image:
                    page_images.append(image.convert("RGB").copy())
                projected_pages.append(file)
            if page_images:
                sheet = _contact_sheet(page_images, [f"page {index}" for index in range(1, len(page_images) + 1)], 6, 260)
                sheet.save(assets / "contact-sheet.png", optimize=True)
            spreads: list[dict[str, Any]] = []
            for index, left, right in _page_numbers(plan, len(page_images)):
                if left - 1 >= len(page_images) or right - 1 >= len(page_images):
                    continue
                left_image, right_image = page_images[left - 1], page_images[right - 1]
                combo = Image.new("RGB", (left_image.width + right_image.width + 4, max(left_image.height, right_image.height)), (245, 244, 240))
                combo.paste(left_image, (0, 0))
                combo.paste(right_image, (left_image.width + 4, 0))
                rel = f"spreads/spread-{index:02d}.png"
                target = assets / rel
                target.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
                combo.save(target, optimize=True)
                spreads.append({"spread": index, "pages": [left, right], "asset": rel})
            for file in staging.glob("pages-*.png"):
                file.unlink()
            # scenes from unique source art references
            scenes: list[dict[str, Any]] = []
            seen: dict[str, int] = {}
            for spread in source.get("spreads") or []:
                art = spread.get("art_reference") if isinstance(spread, dict) else None
                if not isinstance(art, dict) or not isinstance(art.get("path"), str):
                    continue
                key = art.get("sha256") or art["path"]
                if key in seen:
                    continue
                number = len(seen) + 1
                seen[key] = number
                source_art = edition / art["path"]
                rel = f"scenes/scene-{number}.jpg"
                asset = None
                if source_art.is_file():
                    _scene_thumbnail(source_art, assets / rel)
                    asset = rel
                scenes.append({
                    "id": f"scene-{number}", "number": number, "asset": asset,
                    "seed": art.get("seed"), "model": art.get("model"),
                    "tier": art.get("runtime_tier") or art.get("tier"),
                    "style_id": art.get("source_style_id") or art.get("style_id"),
                    "style_name": art.get("source_style_name"),
                    "prompt": art.get("prompt"), "alt": art.get("alt"),
                    "raw_sha256": art.get("source_raw_sha256"),
                    "asset_sha256": art.get("sha256"), "job_id": art.get("source_job_id"),
                    "form": art.get("form"), "aesthetic_refs": art.get("aesthetic_refs") or [],
                })
            for name in ("proof-audit.json", "scene-provenance.json", "BOOK-PROOF.md"):
                if (edition / name).is_file():
                    _copy_file(edition / name, metadata / name)
            now = datetime.now(timezone.utc).isoformat(timespec="seconds").replace("+00:00", "Z")
            files = manifest.get("files") or {}
            pdf_entry = files.get("interior.pdf") or {}
            epub_entry = files.get("interior.epub") or {}
            whole_book = _merge_whole_book(
                assets,
                [assets / cover["pdf_asset"] for cover in covers if cover.get("pdf_asset")],
                edition / "interior.pdf",
            )
            record = {
                "schema_version": PROOF_SCHEMA, "proof_id": edition_id, "edition_id": edition_id,
                "title": manifest.get("title") or source.get("title") or package_manifest.get("title"),
                "version": manifest.get("engine_package_version") or package_manifest.get("package_version"),
                "template_id": manifest.get("template_id") or package_manifest.get("template_id"),
                "book_type": manifest.get("book_type") or manifest.get("template_id"),
                "page_count": package_manifest.get("page_count") or len(page_images),
                "updated_at": now,
                "composition": {k: (v or {}).get("passed") for k, v in ((package_manifest.get("toolchain") or {}).get("pdf") or {}).get("composition_checks", {}).items() if isinstance(v, dict)},
                "package": {"pdf_sha256": pdf_entry.get("sha256") if isinstance(pdf_entry, dict) else pdf_entry,
                            "pdf_bytes": pdf_entry.get("bytes") if isinstance(pdf_entry, dict) else None,
                            "epub_sha256": epub_entry.get("sha256") if isinstance(epub_entry, dict) else epub_entry,
                            "epub_bytes": epub_entry.get("bytes") if isinstance(epub_entry, dict) else None,
                            **(whole_book or {})},
                "covers": covers, "scenes": scenes, "spreads": spreads,
                "preview": {"contact_sheet": "contact-sheet.png" if (assets / "contact-sheet.png").is_file() else None,
                            "cover_directions": "cover-directions.png" if (assets / "cover-directions.png").is_file() else None},
                "audit": {"passed": bool(audit.get("passed")), "failures": audit.get("failures") or [],
                          "warnings": audit.get("warnings") or [], "gates": _audit_gates(audit)},
                "metadata": {"proof_audit": "proof-audit.json" if (metadata / "proof-audit.json").is_file() else None,
                             "scene_provenance": "scene-provenance.json" if (metadata / "scene-provenance.json").is_file() else None,
                             "book_proof": "BOOK-PROOF.md" if (metadata / "BOOK-PROOF.md").is_file() else None},
            }
            _write_json(staging / "proof.json", record)
            if proof.exists():
                shutil.rmtree(proof)
            os.replace(staging, proof)
        except Exception:
            shutil.rmtree(staging, ignore_errors=True)
            raise
        self.rebuild_index()
        return record

    def rebuild_index(self) -> dict[str, Any]:
        entries = []
        if self.root.is_dir():
            for directory in sorted(self.root.iterdir()):
                if not directory.is_dir() or not PROOF_ID.fullmatch(directory.name):
                    continue
                proof_path = directory / "proof.json"
                if not proof_path.is_file():
                    continue
                try:
                    entries.append(_proof_summary(json.loads(proof_path.read_text(encoding="utf-8"))))
                except (OSError, json.JSONDecodeError, KeyError, TypeError):
                    continue
        entries.sort(key=lambda row: (row.get("title") or "", row.get("version") or "", row["proof_id"]))
        index = {
            "schema_version": PROOF_SCHEMA,
            "generated_at": datetime.now(timezone.utc).isoformat(timespec="seconds").replace("+00:00", "Z"),
            "count": len(entries),
            "proofs": entries,
        }
        _write_json(self.root / INDEX_NAME, index)
        return index

    def list(self) -> dict[str, Any]:
        index_path = self.root / INDEX_NAME
        if not index_path.is_file():
            return self.rebuild_index()
        return json.loads(index_path.read_text(encoding="utf-8"))

    def show(self, proof_id: str) -> dict[str, Any]:
        proof_path = self._proof_dir(proof_id) / "proof.json"
        if not proof_path.is_file():
            raise FileNotFoundError(f"proof not found: {proof_id}")
        return json.loads(proof_path.read_text(encoding="utf-8"))

    def asset_path(self, proof_id: str, relative: str) -> Path:
        base = self._proof_dir(proof_id) / "assets"
        clean = Path(relative)
        if clean.is_absolute() or ".." in clean.parts or not clean.parts:
            raise ValueError("proof asset path must be relative and contained")
        target = (base / clean).resolve(strict=True)
        if not target.is_relative_to(base.resolve()) or not target.is_file():
            raise ValueError("proof asset is outside the proof library")
        return target


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--proofs-dir", type=Path, required=True)
    commands = parser.add_subparsers(dest="command", required=True)
    ingest = commands.add_parser("ingest", help="copy a proof bundle into the Book Studio proof library")
    ingest.add_argument("--bundle", type=Path, required=True)
    ingest.add_argument("--store-dir", type=Path)
    ingest.add_argument("--edition-id")
    show = commands.add_parser("show", help="read one proof record")
    show.add_argument("proof_id")
    commands.add_parser("list", help="list proof summaries from the proof library")
    rebuild = commands.add_parser("rebuild", help="rebuild proof presentation records from retained editions")
    rebuild.add_argument("--store-dir", type=Path, required=True)
    rebuild.add_argument("--edition-id", action="append", default=[])
    commands.add_parser("reindex", help="rebuild the proof library index")
    args = parser.parse_args(argv)
    library = ProofLibrary(args.proofs_dir)
    try:
        if args.command == "ingest":
            result = library.ingest_bundle(args.bundle, store_dir=args.store_dir, edition_id=args.edition_id)
            print(json.dumps(_proof_summary(result), sort_keys=True))
        elif args.command == "show":
            print(json.dumps(library.show(args.proof_id), sort_keys=True))
        elif args.command == "rebuild":
            ids = args.edition_id or sorted(
                directory.name for directory in Path(args.store_dir).expanduser().resolve().iterdir()
                if directory.is_dir() and PROOF_ID.fullmatch(directory.name)
                and (directory / "proof-audit.json").is_file()
            )
            records = [library.rebuild_from_edition(args.store_dir, edition_id) for edition_id in ids]
            print(json.dumps({"rebuilt": [record["proof_id"] for record in records], "count": len(records)}, sort_keys=True))
        elif args.command == "reindex":
            print(json.dumps(library.rebuild_index(), sort_keys=True))
        else:
            print(json.dumps(library.list(), sort_keys=True))
    except (OSError, ValueError, json.JSONDecodeError) as error:
        print(f"proof library command failed: {error}", file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
