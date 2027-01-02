#!/usr/bin/env python3
"""Durable poster library for Graphics Studio.

Rendered poster bytes, source art, specifications, floor reports and showcase
sheets live in Graphics Studio's declared data storage (`posters` subpath) with
content-addressed objects and a queryable catalog. The library is independent
of any temporary render folder: a poster can be listed, inspected, re-exported,
re-rendered from its recorded card/spec/artwork, or remixed into a new version.
"""
from __future__ import annotations

import base64
import datetime as dt
import hashlib
import html
import json
import os
import re
import shutil
import subprocess
import tempfile
from pathlib import Path
from types import SimpleNamespace

from . import model as poster_model
from . import render as poster_render

ROOT = poster_model.ROOT
FLOORS_CLI = poster_model.FLOORS_CLI
SCHEMA_CATALOG = "vrooli.poster-library.catalog/v1"
SCHEMA_WORK = "vrooli.poster-library.work/v1"
SCHEMA_VERSION = "vrooli.poster-library.version/v1"
SCHEMA_SHOWCASE = "vrooli.poster-library.showcase/v1"
FONT_MANIFEST = ROOT / "packages" / "design-fonts" / "fonts" / "manifest.json"
FONT_DIR = FONT_MANIFEST.parent


class LibraryError(Exception):
    pass


def default_store_dir() -> Path:
    override = os.environ.get("GRAPHICS_STUDIO_POSTER_LIBRARY") or os.environ.get("POSTER_LIBRARY_DIR")
    if override:
        return Path(override).expanduser().resolve()
    return Path.home() / ".vrooli" / "data" / "vrooli" / "graphics-studio" / "posters"


def utc_now() -> str:
    return dt.datetime.now(dt.timezone.utc).isoformat().replace("+00:00", "Z")


def slugify(value: str) -> str:
    slug = re.sub(r"[^a-z0-9]+", "-", (value or "").strip().lower()).strip("-")
    return slug or "poster"


def sha256_bytes(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def write_json_atomic(path: Path, value) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_suffix(path.suffix + ".tmp")
    tmp.write_text(json.dumps(value, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    tmp.replace(path)


def write_bytes_atomic(path: Path, data: bytes) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_suffix(path.suffix + ".tmp")
    tmp.write_bytes(data)
    tmp.replace(path)


def chrome_binary() -> str | None:
    for name in ("google-chrome", "chromium", "chromium-browser"):
        found = shutil.which(name)
        if found:
            return found
    return None


def png_size(path: Path) -> tuple[int, int]:
    data = path.read_bytes()[:24]
    if data[:8] != b"\x89PNG\r\n\x1a\n":
        raise LibraryError(f"{path} is not a PNG")
    return int.from_bytes(data[16:20], "big"), int.from_bytes(data[20:24], "big")


def screenshot_html(html_path: Path, png_path: Path, width: int, height: int) -> tuple[int, int] | None:
    chrome = chrome_binary()
    if not chrome:
        return None
    cmd = [
        chrome, "--headless=new", "--no-sandbox", "--disable-gpu", "--hide-scrollbars",
        f"--window-size={width},{height}", "--force-device-scale-factor=1",
        f"--screenshot={png_path}", html_path.resolve().as_uri(),
    ]
    shot = subprocess.run(cmd, capture_output=True, text=True)
    if shot.returncode != 0 or not png_path.is_file():
        raise LibraryError(f"chrome screenshot failed: {shot.stderr[-600:]}")
    actual = png_size(png_path)
    if actual != (width, height):
        raise LibraryError(f"rendered PNG is {actual[0]}x{actual[1]}, expected {width}x{height}")
    return actual


def run_floors(spec: dict, out_path: Path | None = None) -> tuple[dict, int]:
    with tempfile.TemporaryDirectory(prefix="poster-floors-") as td:
        spec_path = Path(td) / "poster-spec.json"
        spec_path.write_text(json.dumps(spec), encoding="utf-8")
        completed = subprocess.run(
            ["node", str(FLOORS_CLI), "evaluate", "--input", str(spec_path), "--domain", "poster", "--json"],
            cwd=ROOT, capture_output=True, text=True,
        )
        raw = completed.stdout or completed.stderr
        if out_path is not None:
            out_path.write_text(raw, encoding="utf-8")
        try:
            report = json.loads(completed.stdout)
        except Exception:  # noqa: BLE001
            report = {"summary": {"fail": 1}, "raw": raw}
        return report, completed.returncode


class PosterLibrary:
    def __init__(self, store_dir: Path | str | None = None):
        self.dir = Path(store_dir).expanduser().resolve() if store_dir else default_store_dir()
        self.dir.mkdir(parents=True, exist_ok=True)
        self.objects_dir = self.dir / "objects"
        self.works_dir = self.dir / "works"
        self.versions_dir = self.dir / "versions"
        self.showcases_dir = self.dir / "showcases"
        for d in (self.objects_dir, self.works_dir, self.versions_dir, self.showcases_dir):
            d.mkdir(parents=True, exist_ok=True)
        self.catalog_path = self.dir / "catalog.json"

    # ---- object storage -------------------------------------------------------

    def put_object(self, data: bytes, suffix: str = "") -> str:
        digest = sha256_bytes(data)
        path = self.objects_dir / digest[:2] / digest
        if not path.exists():
            write_bytes_atomic(path, data)
        return digest

    def put_file_object(self, path: Path) -> tuple[str, int]:
        data = path.read_bytes()
        return self.put_object(data), len(data)

    def object_path(self, digest: str) -> Path:
        return self.objects_dir / digest[:2] / digest

    def object_bytes(self, digest: str) -> bytes:
        path = self.object_path(digest)
        if not path.is_file():
            raise LibraryError(f"object {digest} is missing from the library store")
        data = path.read_bytes()
        if sha256_bytes(data) != digest:
            raise LibraryError(f"object {digest} failed its content hash check")
        return data

    # ---- records --------------------------------------------------------------

    def _load_dir(self, directory: Path) -> list[dict]:
        records = []
        if not directory.is_dir():
            return records
        for path in sorted(directory.glob("*.json")):
            try:
                records.append(json.loads(path.read_text(encoding="utf-8")))
            except Exception as exc:  # noqa: BLE001
                raise LibraryError(f"invalid record {path}: {exc}") from exc
        return records

    def list_works(self) -> list[dict]:
        return self._load_dir(self.works_dir)

    def list_versions(self) -> list[dict]:
        return self._load_dir(self.versions_dir)

    def list_showcases(self) -> list[dict]:
        return self._load_dir(self.showcases_dir)

    def get_work(self, work_id: str) -> dict:
        path = self.works_dir / f"{work_id}.json"
        if not path.is_file():
            raise LibraryError(f"work {work_id!r} not found")
        return json.loads(path.read_text(encoding="utf-8"))

    def get_version(self, version_id: str) -> dict:
        path = self.versions_dir / f"{version_id}.json"
        if not path.is_file():
            raise LibraryError(f"poster version {version_id!r} not found")
        return json.loads(path.read_text(encoding="utf-8"))

    def get_showcase(self, showcase_id: str) -> dict:
        path = self.showcases_dir / f"{showcase_id}.json"
        if not path.is_file():
            raise LibraryError(f"showcase {showcase_id!r} not found")
        return json.loads(path.read_text(encoding="utf-8"))

    def _ensure_work(self, work_id: str, title: str, tags: list[str] | None = None, series: str = "") -> dict:
        path = self.works_dir / f"{work_id}.json"
        now = utc_now()
        if path.is_file():
            work = json.loads(path.read_text(encoding="utf-8"))
            if title and title != work.get("title"):
                work["title"] = title
            if tags:
                work["tags"] = sorted(set(work.get("tags", [])) | set(tags))
            if series:
                work["series"] = series
            work["updated_at"] = now
        else:
            work = {
                "schema": SCHEMA_WORK,
                "id": work_id,
                "title": title or work_id,
                "series": series,
                "description": "",
                "tags": sorted(set(tags or [])),
                "version_ids": [],
                "latest_version_id": "",
                "created_at": now,
                "updated_at": now,
            }
        write_json_atomic(path, work)
        return work

    def _record_version(self, manifest: dict) -> None:
        write_json_atomic(self.versions_dir / f"{manifest['id']}.json", manifest)
        work = self.get_work(manifest["work_id"])
        if manifest["id"] not in work.get("version_ids", []):
            work.setdefault("version_ids", []).append(manifest["id"])
        work["version_ids"] = sorted(work["version_ids"])
        work["latest_version_id"] = manifest["id"]
        work["updated_at"] = utc_now()
        write_json_atomic(self.works_dir / f"{work['id']}.json", work)
        self.rebuild_catalog()

    def _next_version_number(self, work_id: str) -> int:
        versions = [v for v in self.list_versions() if v.get("work_id") == work_id]
        return max((int(v.get("version_number", 0)) for v in versions), default=0) + 1

    # ---- compose / remix ------------------------------------------------------

    def compose(
        self,
        *,
        title: str,
        headline: str,
        endline: str = "",
        brand: str = "VROOLI",
        archetype: str | None = None,
        palette: str | None = None,
        typeface: str | None = None,
        surface: str = "poster.feed",
        seed: int = 1,
        image: str | None = None,
        work_id: str | None = None,
        tags: list[str] | None = None,
        status: str = "review",
        series: str = "",
        provenance_note: str = "",
        parent_version_id: str = "",
        remix_axes: list[str] | None = None,
        no_fail: bool = False,
        export_dir: Path | None = None,
    ) -> dict:
        registry = poster_model.load_registry()
        args = SimpleNamespace(
            seed=seed, palette=palette, typeface=typeface, surface=surface,
            archetype=archetype, no_art=(not archetype and not image),
        )
        card = poster_model.pick_card(registry, args)
        work_slug = work_id or slugify(title or headline)
        if not work_id and not (self.works_dir / f"{work_slug}.json").exists():
            pass
        plan = poster_model.plan_poster(card, headline, endline, brand, image)
        spec = poster_model.plan_to_spec(plan)
        html_text = poster_render.build_html(plan)

        art_object = None
        art_manifest = {"requirement": card["archetype"].get("art_requirement"), "mode": card["archetype"]["layout_template"]}
        if image:
            image_path = Path(image).expanduser().resolve()
            art_sha, art_size = self.put_file_object(image_path)
            art_object = art_sha
            art_manifest.update({
                "object": art_sha, "size_bytes": art_size, "filename": image_path.name,
                "sha256": art_sha, "source_path": str(image_path),
                "provenance": provenance_note or "supplied artwork",
            })
        else:
            art_manifest["provenance"] = provenance_note or "procedural or typographic artwork generated by the poster compiler"

        version_number = self._next_version_number(work_slug)
        version_id = f"{work_slug}-v{version_number}"
        now = utc_now()

        with tempfile.TemporaryDirectory(prefix="poster-compose-") as td:
            tmp = Path(td)
            html_path = tmp / "poster.html"
            png_path = tmp / "poster.png"
            html_path.write_text(html_text, encoding="utf-8")
            report, floor_code = run_floors(spec)
            write_json_atomic(tmp / "poster-floor-report.json", report)
            summary = report.get("summary", {})
            if floor_code != 0 or summary.get("fail", 0) > 0:
                if not no_fail:
                    raise LibraryError(
                        f"poster floors failed for {version_id}: {json.dumps(summary)}; "
                        "inspect the spec or rerun with --no-fail for a draft"
                    )
            surface_spec = card["surface"]
            rendered = screenshot_html(html_path, png_path, surface_spec["width"], surface_spec["height"])
            if rendered is None:
                raise LibraryError("Chrome/Chromium is required to render poster PNG bytes into the library")
            png_bytes = png_path.read_bytes()
            html_bytes = html_text.encode("utf-8")

        png_sha = self.put_object(png_bytes, ".png")
        html_sha = self.put_object(html_bytes, ".html")
        record = {
            "schema": SCHEMA_VERSION,
            "id": version_id,
            "work_id": work_slug,
            "version_number": version_number,
            "label": f"v{version_number}",
            "title": title or headline,
            "series": series,
            "kind": "composed",
            "status": status,
            "tags": sorted(set(tags or [])),
            "created_at": now,
            "parent_version_id": parent_version_id,
            "remix_axes": sorted(remix_axes or []),
            "copy": {"headline": headline, "endline": endline, "brand": brand},
            "style": {
                "archetype": card["archetype"]["id"],
                "layout_template": card["archetype"]["layout_template"],
                "palette": card["palette"]["id"],
                "typeface": card["typeface"]["id"],
                "surface": surface_spec["id"],
                "seed": seed,
                "design_aesthetic": card["design_aesthetic"],
            },
            "art": art_manifest,
            "files": {
                "png": {"object": png_sha, "sha256": png_sha, "bytes": len(png_bytes), "width": surface_spec["width"], "height": surface_spec["height"], "mime_type": "image/png"},
                "html": {"object": html_sha, "sha256": html_sha, "bytes": len(html_bytes), "mime_type": "text/html"},
            },
            "floors": {
                "passed": summary.get("fail", 0) == 0,
                "summary": summary,
                "report": report,
            },
            "spec": spec,
            "card": card,
            "provenance": {
                "producer": "graphics-studio/poster_library",
                "pipeline": "poster_library",
                "compiler_version": "v2",
                "art_provenance": art_manifest.get("provenance", ""),
                "source_path": str(image) if image else "",
            },
        }
        self._ensure_work(work_slug, title or headline, tags or [], series)
        self._record_version(record)
        if export_dir is not None:
            self.export_version(version_id, export_dir)
        return record

    def remix(
        self,
        parent_version_id: str,
        *,
        title: str = "",
        headline: str = "",
        endline: str = "",
        brand: str = "",
        archetype: str = "",
        palette: str = "",
        typeface: str = "",
        surface: str = "",
        seed: int | None = None,
        image: str = "",
        tags: list[str] | None = None,
        no_fail: bool = False,
        export_dir: Path | None = None,
    ) -> dict:
        parent = self.get_version(parent_version_id)
        if parent.get("kind") != "composed" or not parent.get("copy"):
            raise LibraryError(
                f"version {parent_version_id} is a legacy file with no saved style card/spec; "
                "recreate it with `compose` then remix the new version"
            )
        work_id = parent["work_id"]
        work = self.get_work(work_id)
        style = parent.get("style", {})
        copy = parent.get("copy", {})
        axes: list[str] = []
        art_temp = None
        image_arg = image
        if not image_arg and parent.get("art", {}).get("object"):
            obj = parent["art"]["object"]
            tmp_dir = tempfile.mkdtemp(prefix="poster-remix-art-")
            art_temp = Path(tmp_dir) / (parent["art"].get("filename") or "art.png")
            art_temp.write_bytes(self.object_bytes(obj))
            image_arg = str(art_temp)
        try:
            overrides = {
                "title": title or parent.get("title", ""),
                "headline": headline or copy.get("headline", ""),
                "endline": endline if endline != "" else copy.get("endline", ""),
                "brand": brand or copy.get("brand", "VROOLI"),
                "archetype": archetype or style.get("archetype"),
                "palette": palette or style.get("palette"),
                "typeface": typeface or style.get("typeface"),
                "surface": surface or style.get("surface", "poster.feed"),
                "seed": seed if seed is not None else int(style.get("seed", 1)),
            }
            for key, new, old in (
                ("headline", headline, copy.get("headline", "")),
                ("endline", endline, copy.get("endline", "")),
                ("brand", brand, copy.get("brand", "")),
                ("archetype", archetype, style.get("archetype", "")),
                ("palette", palette, style.get("palette", "")),
                ("typeface", typeface, style.get("typeface", "")),
                ("surface", surface, style.get("surface", "")),
            ):
                if new and new != old:
                    axes.append(key)
            if seed is not None and int(seed) != int(style.get("seed", 1)):
                axes.append("seed")
            if image:
                axes.append("art")
            new_tags = sorted(set(parent.get("tags", [])) | set(tags or []) | {"remix"})
            return self.compose(
                title=overrides["title"],
                headline=overrides["headline"],
                endline=overrides["endline"],
                brand=overrides["brand"],
                archetype=overrides["archetype"],
                palette=overrides["palette"],
                typeface=overrides["typeface"],
                surface=overrides["surface"],
                seed=overrides["seed"],
                image=image_arg,
                work_id=work_id,
                tags=new_tags,
                status="review",
                series=work.get("series", ""),
                provenance_note=parent.get("art", {}).get("provenance", ""),
                parent_version_id=parent_version_id,
                remix_axes=axes,
                no_fail=no_fail,
                export_dir=export_dir,
            )
        finally:
            if art_temp is not None:
                shutil.rmtree(art_temp.parent, ignore_errors=True)

    # ---- ingest legacy / external files --------------------------------------

    def import_file(
        self,
        path: Path | str,
        *,
        work_id: str,
        title: str,
        version_label: str = "v1",
        tags: list[str] | None = None,
        status: str = "legacy",
        source: str = "",
        notes: str = "",
        html_path: Path | str | None = None,
        preview_path: Path | str | None = None,
        art_path: Path | str | None = None,
        style: dict | None = None,
        copy: dict | None = None,
        export_dir: Path | None = None,
    ) -> dict:
        png_path = Path(path).expanduser().resolve()
        if not png_path.is_file():
            raise LibraryError(f"poster file not found: {png_path}")
        data = png_path.read_bytes()
        digest = sha256_bytes(data)
        width = height = 0
        if png_path.suffix.lower() == ".png":
            width, height = png_size(png_path)
        else:
            try:
                from PIL import Image
                with Image.open(png_path) as im:
                    width, height = im.size
            except Exception:  # noqa: BLE001
                width = height = 0
        existing = [v for v in self.list_versions() if v.get("files", {}).get("png", {}).get("sha256") == digest and v.get("work_id") == work_id]
        if existing:
            return existing[0]
        version_number = self._next_version_number(work_id)
        version_id = f"{work_id}-{version_label}"
        if (self.versions_dir / f"{version_id}.json").exists():
            version_id = f"{work_id}-{version_label}-{version_number}"
        png_object = self.put_object(data, png_path.suffix.lower() or ".png")
        files = {
            "png": {
                "object": png_object, "sha256": digest, "bytes": len(data),
                "width": width, "height": height,
                "mime_type": "image/png" if png_path.suffix.lower() == ".png" else "image/jpeg",
            }
        }
        if html_path:
            hp = Path(html_path).expanduser().resolve()
            if hp.is_file():
                hbytes = hp.read_bytes()
                files["html"] = {"object": self.put_object(hbytes, ".html"), "sha256": sha256_bytes(hbytes), "bytes": len(hbytes), "mime_type": "text/html"}
        if preview_path:
            pp = Path(preview_path).expanduser().resolve()
            if pp.is_file():
                pbytes = pp.read_bytes()
                files["preview"] = {"object": self.put_object(pbytes, pp.suffix.lower() or ".png"), "sha256": sha256_bytes(pbytes), "bytes": len(pbytes), "mime_type": "image/png" if pp.suffix.lower() == ".png" else "image/jpeg"}
        art_manifest = {"requirement": "legacy", "mode": "baked", "provenance": "legacy poster evidence; renderer/spec not recorded with the original file"}
        if art_path:
            ap = Path(art_path).expanduser().resolve()
            if ap.is_file():
                asha, asize = self.put_file_object(ap)
                art_manifest = {"requirement": "external", "mode": "supplied", "object": asha, "sha256": asha, "bytes": asize, "filename": ap.name, "source_path": str(ap), "provenance": "archived source artwork for a composed poster"}
        record = {
            "schema": SCHEMA_VERSION,
            "id": version_id,
            "work_id": work_id,
            "version_number": version_number,
            "label": version_label,
            "title": title,
            "kind": "legacy" if status == "legacy" else "imported",
            "status": status,
            "tags": sorted(set(tags or [])),
            "created_at": utc_now(),
            "parent_version_id": "",
            "copy": copy or {},
            "style": style or {},
            "art": art_manifest,
            "files": files,
            "floors": None,
            "spec": None,
            "card": None,
            "provenance": {
                "producer": "graphics-studio/poster_library",
                "imported_from": str(png_path),
                "source": source or str(png_path),
                "original_sha256": digest,
                "notes": notes,
            },
        }
        self._ensure_work(work_id, title, tags or [])
        self._record_version(record)
        if export_dir is not None:
            self.export_version(version_id, export_dir)
        return record

    def import_compiled(
        self,
        directory: Path | str,
        *,
        work_id: str,
        title: str,
        tags: list[str] | None = None,
        status: str = "review",
        art_path: Path | str | None = None,
        provenance_note: str = "",
        export_dir: Path | None = None,
    ) -> dict:
        source_dir = Path(directory).expanduser().resolve()
        png = source_dir / "poster.png"
        html_path = source_dir / "poster.html"
        card_path = source_dir / "poster-card.json"
        spec_path = source_dir / "poster-spec.json"
        floor_path = source_dir / "poster-floor-report.json"
        if not png.is_file():
            raise LibraryError(f"compiled poster folder is missing poster.png: {source_dir}")
        card = json.loads(card_path.read_text()) if card_path.is_file() else {}
        spec = json.loads(spec_path.read_text()) if spec_path.is_file() else {}
        floor = json.loads(floor_path.read_text()) if floor_path.is_file() else {}
        data = png.read_bytes()
        digest = sha256_bytes(data)
        existing = [v for v in self.list_versions() if v.get("files", {}).get("png", {}).get("sha256") == digest]
        if existing:
            return existing[0]
        width, height = png_size(png)
        version_number = self._next_version_number(work_id)
        version_id = f"{work_id}-v{version_number}"
        png_obj = self.put_object(data, ".png")
        files = {"png": {"object": png_obj, "sha256": digest, "bytes": len(data), "width": width, "height": height, "mime_type": "image/png"}}
        if html_path.is_file():
            hb = html_path.read_bytes()
            files["html"] = {"object": self.put_object(hb, ".html"), "sha256": sha256_bytes(hb), "bytes": len(hb), "mime_type": "text/html"}
        art_manifest = {"requirement": card.get("archetype", {}).get("art_requirement", "unknown"), "mode": card.get("archetype", {}).get("layout_template", ""), "provenance": provenance_note or "compiled poster import"}
        if art_path:
            ap = Path(art_path).expanduser().resolve()
            if ap.is_file():
                asha, asize = self.put_file_object(ap)
                art_manifest.update({"object": asha, "sha256": asha, "bytes": asize, "filename": ap.name, "source_path": str(ap), "provenance": provenance_note or "source artwork imported with poster"})
        record = {
            "schema": SCHEMA_VERSION,
            "id": version_id,
            "work_id": work_id,
            "version_number": version_number,
            "label": f"v{version_number}",
            "title": title,
            "kind": "composed",
            "status": status,
            "tags": sorted(set(tags or [])),
            "created_at": utc_now(),
            "parent_version_id": "",
            "copy": {
                "headline": spec.get("headline", ""),
                "endline": spec.get("endline", ""),
                "brand": spec.get("brand", ""),
            },
            "style": {
                "archetype": card.get("archetype", {}).get("id") or spec.get("archetype", {}).get("id", ""),
                "layout_template": spec.get("layout_template", ""),
                "palette": card.get("palette", {}).get("id", ""),
                "typeface": card.get("typeface", {}).get("id", ""),
                "surface": card.get("surface", {}).get("id", "poster.feed"),
                "seed": card.get("seed", 1),
                "design_aesthetic": card.get("design_aesthetic", ""),
            },
            "art": art_manifest,
            "files": files,
            "floors": {"passed": floor.get("summary", {}).get("fail", 0) == 0, "summary": floor.get("summary", {}), "report": floor},
            "spec": spec,
            "card": card,
            "provenance": {
                "producer": "graphics-studio/poster_library",
                "imported_from": str(source_dir),
                "source": provenance_note or str(source_dir),
                "original_sha256": digest,
            },
        }
        self._ensure_work(work_id, title, tags or [])
        self._record_version(record)
        if export_dir is not None:
            self.export_version(version_id, export_dir)
        return record

    # ---- export ---------------------------------------------------------------

    def export_version(self, version_id: str, out_dir: Path | str) -> dict:
        out = Path(out_dir).expanduser().resolve()
        out.mkdir(parents=True, exist_ok=True)
        record = self.get_version(version_id)
        written = {}
        for key, fmeta in record.get("files", {}).items():
            suffix = {"png": ".png", "html": ".html", "preview": ".png"}.get(key, ".bin")
            name = f"poster{suffix}" if key in {"png"} else (f"poster{suffix}" if key == "html" else f"preview{suffix}")
            target = out / name
            target.write_bytes(self.object_bytes(fmeta["object"]))
            written[key] = str(target)
        (out / "manifest.json").write_text(json.dumps(record, indent=2) + "\n", encoding="utf-8")
        if record.get("card"):
            (out / "poster-card.json").write_text(json.dumps(record["card"], indent=2) + "\n", encoding="utf-8")
        if record.get("spec"):
            (out / "poster-spec.json").write_text(json.dumps(record["spec"], indent=2) + "\n", encoding="utf-8")
        if record.get("floors") and record["floors"].get("report"):
            (out / "poster-floor-report.json").write_text(json.dumps(record["floors"]["report"], indent=2) + "\n", encoding="utf-8")
        if record.get("art", {}).get("object"):
            art_target = out / (record["art"].get("filename") or "source-art.png")
            art_target.write_bytes(self.object_bytes(record["art"]["object"]))
            written["art"] = str(art_target)
        return written

    # ---- showcases ------------------------------------------------------------

    def showcase_create(
        self,
        *,
        title: str,
        version_ids: list[str] | None = None,
        work_ids: list[str] | None = None,
        tags: list[str] | None = None,
        cols: int = 4,
        width: int = 1600,
        showcase_id: str | None = None,
        note: str = "",
        export_dir: Path | None = None,
    ) -> dict:
        versions = self.list_versions()
        if version_ids:
            wanted = set(version_ids)
            selected = [v for v in versions if v["id"] in wanted]
            missing = wanted - {v["id"] for v in selected}
            if missing:
                raise LibraryError(f"unknown poster version(s): {', '.join(sorted(missing))}")
            order = {vid: idx for idx, vid in enumerate(version_ids)}
            selected.sort(key=lambda v: order.get(v["id"], 999))
        elif work_ids:
            selected = []
            for wid in work_ids:
                work = self.get_work(wid)
                latest = work.get("latest_version_id")
                if latest:
                    selected.append(self.get_version(latest))
        else:
            selected = []
            for work in sorted(self.list_works(), key=lambda w: w.get("id", "")):
                versions_for_work = [v for v in versions if v["work_id"] == work["id"]]
                if not versions_for_work:
                    continue
                if tags:
                    versions_for_work = [v for v in versions_for_work if set(tags) & set(v.get("tags", []))]
                    if not versions_for_work:
                        continue
                selected.append(sorted(versions_for_work, key=lambda v: int(v.get("version_number", 0)))[-1])
        if tags and version_ids:
            selected = [v for v in selected if set(tags) & set(v.get("tags", []))]
        if not selected:
            raise LibraryError("showcase needs at least one poster version")
        sid = showcase_id or slugify(title)
        if (self.showcases_dir / f"{sid}.json").exists():
            raise LibraryError(f"showcase {sid!r} already exists; choose another id or delete it first")
        ids = [v["id"] for v in selected]
        cols = max(1, int(cols))
        gap = 28
        pad = 64
        tile_w = (width - pad * 2 - gap * (cols - 1)) / cols
        first_ratio = None
        for v in selected:
            meta = v.get("files", {}).get("png", {})
            w = meta.get("width") or 1
            h = meta.get("height") or 1
            first_ratio = h / w
            break
        tile_h = tile_w * (first_ratio or (1350 / 1080))
        caption_h = 94
        rows = (len(selected) + cols - 1) // cols
        header_h = 140
        footer_h = 64
        height = int(round(header_h + rows * (tile_h + caption_h) + (rows - 1) * gap + pad + footer_h))

        fonts = {}
        manifest = json.loads(FONT_MANIFEST.read_text(encoding="utf-8"))
        for entry in manifest.get("fonts", []):
            path = FONT_DIR / Path(entry["file"]).name
            data = base64.b64encode(path.read_bytes()).decode("ascii")
            fonts[entry["family"]] = (
                f'@font-face{{font-family:"{entry["family"]}";src:url(data:font/ttf;base64,{data}) format("truetype");font-display:block}}'
            )
        cards_html = []
        for v in selected:
            png_meta = v.get("files", {}).get("png", {})
            png_uri = "data:image/png;base64," + base64.b64encode(self.object_bytes(png_meta["object"])).decode("ascii")
            floor_summary = (v.get("floors") or {}).get("summary", {})
            floor_label = "floors pass" if floor_summary.get("fail", 1) == 0 and floor_summary else "legacy / no spec"
            style = v.get("style", {})
            meta_bits = " · ".join(x for x in [style.get("archetype", ""), style.get("palette", ""), style.get("typeface", "")] if x)
            cards_html.append(f"""
<article class="card">
  <div class="image-wrap"><img src="{png_uri}" alt="{html.escape(v.get('title',''))}"></div>
  <div class="meta">
    <div class="card-title">{html.escape(v.get('title',''))}</div>
    <div class="card-sub">{html.escape(v['id'])} · {html.escape(meta_bits)}</div>
    <div class="card-tags">{html.escape(floor_label)}</div>
  </div>
</article>""")
        combined_css = "\n".join(fonts.values())
        doc = f"""<!doctype html>
<html lang="en"><head><meta charset="utf-8"><style>
{combined_css}
*{{box-sizing:border-box}}
html,body{{margin:0;padding:0;width:{width}px;height:{height}px;overflow:hidden;background:#f5f1e8;color:#1b1b18;font-family:'Archivo',sans-serif;font-optical-sizing:none}}
.sheet{{width:{width}px;height:{height}px;padding:{pad}px;display:flex;flex-direction:column;gap:24px}}
header{{display:flex;align-items:baseline;justify-content:space-between;gap:24px;border-bottom:2px solid #1b1b18;padding-bottom:18px}}
header h1{{margin:0;font-size:40px;letter-spacing:-.03em;font-weight:800;line-height:1}}
header .meta{{font-size:14px;letter-spacing:.08em;text-transform:uppercase;color:#69645a;text-align:right;line-height:1.45}}
.grid{{display:grid;grid-template-columns:repeat({cols}, 1fr);gap:{gap}px;align-items:start}}
.card{{display:flex;flex-direction:column;gap:10px}}
.image-wrap{{width:100%;aspect-ratio:{int(round(tile_w))}/{int(round(tile_h))};background:#e8e2d6;border:1px solid #d3cbbb;overflow:hidden;display:flex;align-items:center;justify-content:center}}
.image-wrap img{{width:100%;height:100%;object-fit:contain;display:block}}
.meta{{display:flex;flex-direction:column;gap:4px}}
.card-title{{font-weight:700;font-size:17px;line-height:1.15;letter-spacing:-.01em}}
.card-sub{{font-size:11px;line-height:1.35;color:#5f5a50;word-break:break-word}}
.card-tags{{font-size:10px;letter-spacing:.08em;text-transform:uppercase;color:#7b7568}}
footer{{margin-top:auto;display:flex;justify-content:space-between;font-size:11px;letter-spacing:.08em;text-transform:uppercase;color:#7b7568;border-top:1px solid #cfc7b6;padding-top:14px}}
</style></head><body><div class="sheet">
<header><div><div style="font-size:11px;letter-spacing:.16em;text-transform:uppercase;color:#7b7568;margin-bottom:10px">Graphics Studio · Poster Library</div><h1>{html.escape(title)}</h1></div><div class="meta">{len(selected)} posters<br>{cols} columns</div></header>
<div class="grid">{''.join(cards_html)}</div>
<footer><span>{html.escape(note or title)}</span><span>vrooli.poster-library.showcase/v1 · {len(selected)} versions</span></footer>
</div></body></html>"""
        with tempfile.TemporaryDirectory(prefix="poster-showcase-") as td:
            tmp = Path(td)
            html_path = tmp / "showcase.html"
            png_path = tmp / "showcase.png"
            html_path.write_text(doc, encoding="utf-8")
            rendered = screenshot_html(html_path, png_path, width, height)
            if rendered is None:
                raise LibraryError("Chrome/Chromium is required to render a showcase sheet")
            sheet_bytes = png_path.read_bytes()
        sheet_sha = self.put_object(sheet_bytes, ".png")
        html_bytes = doc.encode("utf-8")
        html_sha = self.put_object(html_bytes, ".html")
        now = utc_now()
        record = {
            "schema": SCHEMA_SHOWCASE,
            "id": sid,
            "title": title,
            "note": note,
            "version_ids": ids,
            "cols": cols,
            "created_at": now,
            "files": {
                "sheet": {"object": sheet_sha, "sha256": sheet_sha, "bytes": len(sheet_bytes), "width": width, "height": height, "mime_type": "image/png"},
                "html": {"object": html_sha, "sha256": html_sha, "bytes": len(html_bytes), "mime_type": "text/html"},
            },
            "provenance": {"producer": "graphics-studio/poster_library", "pipeline": "showcase", "source_versions": ids},
        }
        write_json_atomic(self.showcases_dir / f"{sid}.json", record)
        self.rebuild_catalog()
        if export_dir is not None:
            out = Path(export_dir).expanduser().resolve()
            out.mkdir(parents=True, exist_ok=True)
            (out / "showcase.png").write_bytes(sheet_bytes)
            (out / "showcase.html").write_bytes(html_bytes)
            (out / "manifest.json").write_text(json.dumps(record, indent=2) + "\n", encoding="utf-8")
        return record

    def export_showcase(self, showcase_id: str, out_dir: Path | str) -> dict:
        record = self.get_showcase(showcase_id)
        out = Path(out_dir).expanduser().resolve()
        out.mkdir(parents=True, exist_ok=True)
        written = {}
        for key, name in (("sheet", "showcase.png"), ("html", "showcase.html")):
            meta = record.get("files", {}).get(key)
            if meta:
                target = out / name
                target.write_bytes(self.object_bytes(meta["object"]))
                written[key] = str(target)
        (out / "manifest.json").write_text(json.dumps(record, indent=2) + "\n", encoding="utf-8")
        return written

    # ---- catalog / validation -------------------------------------------------

    def _version_summary(self, v: dict) -> dict:
        return {
            "id": v.get("id", ""),
            "work_id": v.get("work_id", ""),
            "version_number": v.get("version_number", 0),
            "label": v.get("label", ""),
            "title": v.get("title", ""),
            "kind": v.get("kind", ""),
            "status": v.get("status", ""),
            "tags": v.get("tags", []),
            "created_at": v.get("created_at", ""),
            "parent_version_id": v.get("parent_version_id", ""),
            "remix_axes": v.get("remix_axes", []),
            "copy": v.get("copy", {}),
            "style": v.get("style", {}),
            "art": {k: v.get("art", {}).get(k) for k in ("requirement", "mode", "provenance", "object", "filename") if v.get("art", {}).get(k) is not None},
            "files": v.get("files", {}),
            "floors": {"passed": (v.get("floors") or {}).get("passed"), "summary": (v.get("floors") or {}).get("summary", {})} if v.get("floors") else None,
            "provenance": {k: v.get("provenance", {}).get(k) for k in ("producer", "source", "imported_from", "art_provenance") if v.get("provenance", {}).get(k)},
        }

    def rebuild_catalog(self) -> dict:
        works = self.list_works()
        versions = self.list_versions()
        showcases = self.list_showcases()
        catalog = {
            "schema": SCHEMA_CATALOG,
            "updated_at": utc_now(),
            "works": sorted(works, key=lambda w: w.get("id", "")),
            "versions": [self._version_summary(v) for v in sorted(versions, key=lambda v: (v.get("work_id", ""), int(v.get("version_number", 0)), v.get("id", "")))],
            "showcases": sorted(showcases, key=lambda s: s.get("created_at", "")),
            "counts": {
                "works": len(works), "versions": len(versions), "showcases": len(showcases),
                "objects": len(list(self.objects_dir.glob("*/*"))),
                "bytes": sum(p.stat().st_size for p in self.objects_dir.glob("*/*") if p.is_file()),
            },
        }
        write_json_atomic(self.catalog_path, catalog)
        return catalog

    def validate(self) -> dict:
        errors: list[str] = []
        versions = self.list_versions()
        seen_ids: set[str] = set()
        referenced_objects: set[str] = set()
        for v in versions:
            vid = v.get("id", "?")
            if vid in seen_ids:
                errors.append(f"duplicate version id {vid}")
            seen_ids.add(vid)
            if not v.get("work_id"):
                errors.append(f"version {vid}: missing work_id")
            if not (self.works_dir / f"{v.get('work_id','')}.json").is_file():
                errors.append(f"version {vid}: work {v.get('work_id')!r} missing")
            for key, fmeta in v.get("files", {}).items():
                obj = fmeta.get("object", "")
                referenced_objects.add(obj)
                path = self.object_path(obj)
                if not path.is_file():
                    errors.append(f"version {vid}: file {key} object {obj} missing")
                elif fmeta.get("sha256") and sha256_bytes(path.read_bytes()) != fmeta["sha256"]:
                    errors.append(f"version {vid}: file {key} object {obj} failed hash check")
            if v.get("art", {}).get("object"):
                obj = v["art"]["object"]
                referenced_objects.add(obj)
                path = self.object_path(obj)
                if not path.is_file():
                    errors.append(f"version {vid}: art object {obj} missing")
                elif sha256_bytes(path.read_bytes()) != obj:
                    errors.append(f"version {vid}: art object {obj} failed hash check")
        for work in self.list_works():
            wid = work.get("id", "?")
            for vid in work.get("version_ids", []):
                if not (self.versions_dir / f"{vid}.json").is_file():
                    errors.append(f"work {wid}: version {vid} missing")
        for showcase in self.list_showcases():
            sid = showcase.get("id", "?")
            for vid in showcase.get("version_ids", []):
                if not (self.versions_dir / f"{vid}.json").is_file():
                    errors.append(f"showcase {sid}: version {vid} missing")
            for key, fmeta in showcase.get("files", {}).items():
                obj = fmeta.get("object", "")
                referenced_objects.add(obj)
                if not self.object_path(obj).is_file():
                    errors.append(f"showcase {sid}: file {key} object {obj} missing")
        # Orphan objects are reported, not failed: an operator may have staged one mid-import.
        stored_objects = {p.name for p in self.objects_dir.glob("*/*") if p.is_file()}
        orphans = sorted(stored_objects - referenced_objects)
        if self.catalog_path.is_file():
            cat = json.loads(self.catalog_path.read_text(encoding="utf-8"))
            if len(cat.get("versions", [])) != len(versions):
                errors.append("catalog version count is stale; run reindex")
            if len(cat.get("showcases", [])) != len(self.list_showcases()):
                errors.append("catalog showcase count is stale; run reindex")
        return {
            "ok": not errors,
            "errors": errors,
            "counts": {
                "works": len(self.list_works()), "versions": len(versions),
                "showcases": len(self.list_showcases()),
                "objects": len(stored_objects), "orphan_objects": len(orphans),
            },
            "orphans": orphans,
        }
