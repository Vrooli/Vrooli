"""Render and import a note-backed proof without selecting it."""

import argparse
from contextlib import closing
import hashlib
import importlib
import io
import json
from pathlib import Path
import re
import sqlite3
import sys
from tempfile import TemporaryDirectory

from .editions import Edition, FileEditionRepository, RETAINED_MANIFEST
from .review import FileNoteRepository
from .revision import ChapterDraft, verify_export


def retained_candidate(editions: FileEditionRepository, base: Edition,
                       draft: ChapterDraft, version: str) -> dict | None:
    matches = [edition for edition in editions.list()
               if edition.label == base.label and edition.version == version]
    if not matches:
        return None
    if len(matches) == 1:
        candidate = matches[0]
        if {"review-origin.json", "epubcheck.txt"} <= candidate.files.keys():
            candidate = editions.verify(candidate.identity)
            with editions.open_artifact(candidate.identity, "review-origin.json") as source:
                origin = json.load(source)
            with editions.open_artifact(candidate.identity, "source.json") as source:
                manuscript = json.load(source)
            if (origin.get("base_edition_id") == base.identity and origin.get("note_id") == draft.note_id
                    and origin.get("source_anchor") == draft.source_anchor
                    and origin.get("base_source_sha256") == draft.source_sha256
                    and manuscript == draft.manuscript):
                return {"edition_id": candidate.identity, "base_edition_id": base.identity, "version": version}
    raise ValueError("revision version already identifies another proof for this book")


def build_revision(raw: bytes, store: Path, renderer: Path, epubcheck: Path, version: str) -> dict:
    if not re.fullmatch(r"[0-9]{1,12}\.[0-9]{1,12}\.[0-9]{1,12}", version):
        raise ValueError("revision version must have three numeric components")
    renderer = renderer.resolve(strict=True)
    epubcheck = epubcheck.resolve(strict=True)
    if not epubcheck.is_file():
        raise ValueError("EPUBCheck must be a local JAR file")
    editions = FileEditionRepository(store)
    notes = FileNoteRepository(store / ".review-notes")
    draft = verify_export(editions, notes, json.loads(raw))
    base = editions.get(draft.edition_id)
    if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]*", base.label):
        raise ValueError("base edition must identify a renderer book")
    locks = editions.root / ".build-locks"
    locks.mkdir(mode=0o700, exist_ok=True)
    key = hashlib.sha256(f"{base.label}\0{version}".encode()).hexdigest()
    with closing(sqlite3.connect(locks / f"{key}.sqlite3", timeout=8)) as lock, lock:
        lock.execute("BEGIN IMMEDIATE")
        existing = retained_candidate(editions, base, draft, version)
        if existing is not None:
            return existing
        return render_revision(raw, editions, base, renderer, epubcheck, version)


def render_revision(raw: bytes, editions: FileEditionRepository, base: Edition,
                    renderer: Path, epubcheck: Path, version: str) -> dict:
    with editions.open_artifact(base.identity, "engine-manifest.json") as stream:
        engine = json.load(stream)
    book_format = engine["format"]
    if book_format not in {"source", "trade", "letter", "large_print"}:
        raise ValueError("retained base has an unsupported proof format")
    print_locators = bool(engine.get("toolchain", {}).get("pdf", {}).get("print_locators"))
    digital = engine.get("digital", {})
    epub_chapters = digital.get("spine_documents", 0) > 1
    section_starts = digital.get("section_starts", [])
    if not isinstance(section_starts, list) or any(
        not isinstance(anchor, str) or not anchor.strip() for anchor in section_starts
    ):
        raise ValueError("retained EPUB section starts must be a list of anchor IDs")
    with TemporaryDirectory(prefix="book-studio-proof-") as temporary:
        root = Path(temporary)
        preview = root / version
        proofs = root / "proofs"
        render_draft(raw, editions, renderer, version, preview)
        package = export_revision(
            preview, proofs, version, book_format, epubcheck=epubcheck,
            print_locators=print_locators, epub_chapters=epub_chapters,
            epub_section_starts=tuple(section_starts),
            epub_scalable_form_labels=digital.get("scalable_form_labels") is True,
            epub_scalable_prompt_labels=digital.get("scalable_prompt_labels") is True,
        )
        return intake_revision(raw, package, editions.root, renderer, version)


def render_draft(raw: bytes, editions: FileEditionRepository,
                 renderer: Path, version: str, output: Path) -> dict:
    """Stage a verified draft through the renderer API in this process."""
    draft = verify_export(editions, FileNoteRepository(editions.root / ".review-notes"), json.loads(raw))
    edition = editions.verify(draft.edition_id)
    if version == edition.version:
        raise ValueError("use a version distinct from the base")
    with TemporaryDirectory(prefix="book-studio-render-inputs-") as temporary:
        inputs = Path(temporary)
        (inputs / "manifest.json").write_bytes(
            (editions.root / edition.identity / RETAINED_MANIFEST).read_bytes()
        )
        cover_names = [name for name in edition.files
                       if re.fullmatch(r"cover-art\.(svg|png|jpe?g|webp)", name)]
        if len(cover_names) > 1:
            raise ValueError("edition retains multiple cover art files")
        for name in ("engine-manifest.json", "renderer-inputs.json", *cover_names):
            if name in edition.files:
                with editions.open_artifact(edition.identity, name) as stream:
                    (inputs / name).write_bytes(stream.read())
        with editions.open_artifact(edition.identity, "customization.json") as stream:
            customization = json.load(stream)
        with editions.open_artifact(edition.identity, "trim.json") as stream:
            trim = json.load(stream)
        lock = verified_layout(inputs, customization)
        if lock is None:
            raise ValueError("retained base has no verified renderer configuration")
        rendered = render_version(version, draft.manuscript, customization, trim,
                                  output, lock, edition.label, renderer,
                                  inputs / cover_names[0] if cover_names else None)
    return {"version": version, "source_anchor": draft.source_anchor,
            "preview_sha256": rendered["manifest"]["renderer_html_sha256"]}


def export_revision(revision: Path, output: Path, version: str, book_format: str,
                    *, digital_only: bool = False, epubcheck: Path | None = None,
                    print_locators: bool = False, epub_chapters: bool = False,
                    epub_scalable_form_labels: bool = False,
                    epub_scalable_prompt_labels: bool = False,
                    epub_section_starts: tuple[str, ...] = ()) -> Path:
    """Package the exact preview through the scenario engine in this process."""
    if digital_only and print_locators:
        raise ValueError("Print locators require a PDF export")
    manifest = json.loads((revision / "manifest.json").read_bytes())
    if manifest.get("version") != revision.name:
        raise ValueError("Studio manifest version differs from the revision directory")
    if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+(?:-[a-z0-9.-]+)?", version):
        raise ValueError("invalid package version")
    for name in ("source.json", "trim.json", "customization.json", "interior.html"):
        if digest((revision / name).read_bytes()) != manifest["files"].get(name):
            raise ValueError(f"{name} differs from the Studio manifest")
    preview = (revision / "interior.html").read_bytes()
    config = json.loads((revision / "customization.json").read_bytes())
    lock = verified_layout(revision, config)
    if not lock:
        raise ValueError("revision does not retain verifiable renderer inputs")

    output.mkdir(parents=True, exist_ok=True)
    with TemporaryDirectory(prefix=".studio-export-", dir=output) as temporary:
        stage = Path(temporary)
        customization = stage / "customization.json"
        customization.write_bytes(stable_json(config))
        packages = stage / "packages"
        command = [
            str(revision / "source.json"), "--root", str(packages),
            "--version", version, "--format", book_format, "--layout", lock["layout"],
            "--trim", str(revision / "trim.json"), "--source-version", revision.name,
            "--customization", str(customization), "--epub",
        ]
        cover = lock.get("cover") or {}
        if cover.get("path"):
            retained = revision / f"cover-art{Path(cover['path']).suffix.lower()}"
            if retained.name in manifest["files"]:
                expected = manifest["files"][retained.name]
                if expected != cover["sha256"] or digest(retained.read_bytes()) != expected:
                    raise ValueError("retained cover does not match the renderer lock")
                command.extend(["--cover-art-file", str(retained), "--cover-art-sha256", expected])
        if not digital_only:
            command.append("--print-pdf")
        if print_locators:
            command.append("--print-locators")
        if epub_chapters:
            command.append("--epub-chapters")
        for anchor in epub_section_starts:
            command.extend(["--epub-section-start", anchor])
        if epub_scalable_form_labels:
            command.append("--epub-scalable-form-labels")
        if epub_scalable_prompt_labels:
            command.append("--epub-scalable-prompt-labels")
        if epubcheck:
            command.extend(["--epubcheck", str(epubcheck.resolve(strict=True))])
        engine = _engine_module("package_book")
        stdout, stderr = io.StringIO(), io.StringIO()
        status = engine.main(command, stdout=stdout, stderr=stderr)
        if status:
            raise ValueError(f"Book Engine export failed: {stderr.getvalue().strip()}")
        candidates = list(packages.glob(f"*/{version}/{book_format}"))
        if len(candidates) != 1:
            raise ValueError(f"packager did not produce one edition: {stdout.getvalue()}")
        package = candidates[0]
        if (package / "interior.html").read_bytes() != preview:
            raise ValueError("exported HTML does not match the exact Studio preview")
        proof = json.loads((package / "manifest.json").read_bytes())
        expected_files = ["interior.epub"]
        if not digital_only:
            expected_files.append("interior.pdf")
        if print_locators:
            locators = proof.get("toolchain", {}).get("pdf", {}).get("print_locators")
            if not locators or not locators.get("chapters") or not locators.get("running_folios"):
                raise ValueError("Print locators were not verified by Book Engine")
            expected_files.append("interior-print.html")
        if epubcheck:
            check = proof["digital"]["conformance"]
            if check["status"] != "passed" or check["report"] != "epubcheck.txt":
                raise ValueError("EPUB conformance was not verified by Book Engine")
            expected_files.append(check["report"])
        for name in expected_files:
            if digest((package / name).read_bytes()) != proof["files"][name]["sha256"]:
                raise ValueError(f"exported {name} differs from the engine manifest")
        destination = output / package.relative_to(packages)
        destination.parent.mkdir(parents=True, exist_ok=True)
        if destination.exists():
            raise FileExistsError(destination)
        package.rename(destination)
    return destination


def intake_revision(raw: bytes, package: Path, store: Path, renderer: Path, version: str) -> dict:
    """Import the package with its verified originating note in this process."""
    editions = FileEditionRepository(store)
    notes = FileNoteRepository(store / ".review-notes")
    draft = verify_export(editions, notes, json.loads(raw))
    base = editions.get(draft.edition_id)
    if version == base.version:
        raise ValueError("revision version must differ from the base")
    sys.path.insert(0, str(renderer.resolve(strict=True)))
    sys.modules["renderer_adapter"] = sys.modules[__name__]
    from import_edition import import_edition

    with TemporaryDirectory(prefix="book-studio-revision-") as temporary:
        revision = import_edition(package, Path(temporary), version)
        manifest_path = revision / "manifest.json"
        manifest = json.loads(manifest_path.read_bytes())
        if manifest["book"] != base.label:
            raise ValueError("rendered package belongs to another book")
        if json.loads((revision / "source.json").read_bytes()) != draft.manuscript:
            raise ValueError("rendered package does not match the verified draft")
        engine = json.loads((revision / "engine-manifest.json").read_bytes())
        if expected := engine["files"].get("epubcheck.txt"):
            report = (package / "epubcheck.txt").read_bytes()
            if {"bytes": len(report), "sha256": digest(report)} != expected:
                raise ValueError("validation report does not match the engine manifest")
            (revision / "epubcheck.txt").write_bytes(report)
            manifest["files"]["epubcheck.txt"] = expected["sha256"]
        origin = stable_json({
            "base_edition_id": base.identity,
            "base_source_sha256": draft.source_sha256,
            "note_id": draft.note_id,
            "source_anchor": draft.source_anchor,
        })
        (revision / "review-origin.json").write_bytes(origin)
        manifest["files"]["review-origin.json"] = digest(origin)
        payload = stable_json(manifest)
        manifest_path.write_bytes(payload)
        edition = editions.import_package(manifest_path, digest(payload))
    return {"edition_id": edition.identity, "base_edition_id": base.identity,
            "version": edition.version}


def digest(value: bytes) -> str:
    return hashlib.sha256(value).hexdigest()


def stable_json(value: object) -> bytes:
    return (json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":")) + "\n").encode()


def _engine_module(name: str):
    engine = Path(__file__).parent / "engine"
    sys.path.insert(0, str(engine))
    return importlib.import_module(name)


def verified_layout(base: Path, customization: dict) -> dict | None:
    """Verify retained layout inputs against the scenario-owned engine."""
    studio_manifest = json.loads((base / "manifest.json").read_bytes())
    lock_file = base / "renderer-inputs.json"
    engine_file = base / "engine-manifest.json"
    engine = None
    if lock_file.is_file():
        raw = lock_file.read_bytes()
        if digest(raw) != studio_manifest["files"].get(lock_file.name):
            raise ValueError("retained renderer lock does not match the Studio manifest")
        lock = json.loads(raw)
    elif engine_file.is_file() and engine_file.name in studio_manifest.get("files", {}):
        raw = engine_file.read_bytes()
        if digest(raw) != studio_manifest["files"][engine_file.name]:
            raise ValueError("retained engine manifest does not match the Studio manifest")
        engine = json.loads(raw)
        lock = {"layout": engine["layout"], "files": {
            name: engine["files"][name]["sha256"]
            for name in ("layout.css", "identity.css") if name in engine["files"]
        }}
    else:
        return None
    layout = lock["layout"]
    if Path(layout).name != layout:
        raise ValueError("retained edition has an invalid layout name")
    builder = _engine_module("build_interior")
    design = builder.validate_customization(customization)["style"].get("design_id", "default")
    root = Path(__file__).parent / "engine"
    paths = {"layout.css": root / "layouts" / f"{layout}.css"}
    if design != "default":
        paths["identity.css"] = root / "layouts" / "identities" / f"{design}.css"
    if {name: digest(path.read_bytes()) for name, path in paths.items()} != lock["files"]:
        raise ValueError("active engine styles differ from the imported edition")
    cover = lock.get("cover")
    if cover is None and engine is not None:
        metadata = engine["customization"]
        cover = {"path": metadata["cover"].get("art_asset"),
                 "sha256": metadata.get("cover_art_sha256")}
        lock["cover"] = cover
    if cover is not None:
        asset = cover["path"]
        if asset is not None:
            retained = base / f"cover-art{Path(asset).suffix.lower()}"
            if retained.name in studio_manifest["files"]:
                path, trusted_root = retained.resolve(strict=True), base.resolve()
            else:
                path, trusted_root = (root / asset).resolve(strict=True), root.resolve()
            if not path.is_relative_to(trusted_root) or digest(path.read_bytes()) != cover["sha256"]:
                raise ValueError("active engine cover art differs from the imported edition")
        customization["cover"]["art_asset"] = asset
    return lock


def render_version(version: str, source: dict, customization: dict, trim: dict,
                   destination: Path, renderer_lock: dict, book_id: str, renderer: Path,
                   retained_cover: Path | None = None) -> dict:
    """Build preview artifacts through the scenario's validated engine."""
    builder = _engine_module("build_interior")
    sys.path.insert(0, str(renderer.resolve(strict=True)))
    page_map = importlib.import_module("page_map").build_page_map
    destination.mkdir(parents=True, exist_ok=False)
    try:
        builder.validate_customization(customization)
        html = builder.build(source, trim_override=trim, layout=renderer_lock["layout"],
                             customization=customization)
        mapped = page_map(html, version)
        payloads = {
            "source.json": stable_json(source), "customization.json": stable_json(customization),
            "trim.json": stable_json(trim), "interior.html": html.encode("utf-8"),
            "page-map.json": stable_json(mapped),
        }
        if renderer_lock:
            payloads["renderer-inputs.json"] = stable_json(renderer_lock)
        if retained_cover:
            payloads[retained_cover.name] = retained_cover.read_bytes()
        for name, content in payloads.items():
            (destination / name).write_bytes(content)
        manifest = {
            "schema": "book-studio.version-manifest.v1", "book": book_id, "version": version,
            "source_sha256": digest(payloads["source.json"]),
            "customization_sha256": digest(payloads["customization.json"]),
            "trim_sha256": digest(payloads["trim.json"]),
            "renderer_html_sha256": digest(payloads["interior.html"]),
            "page_map_hash": mapped["page_map_hash"],
            "files": {name: digest(content) for name, content in payloads.items()},
        }
        (destination / "manifest.json").write_bytes(stable_json(manifest))
        return {"manifest": manifest, "page_map": mapped, "html": html}
    except Exception:
        import shutil
        shutil.rmtree(destination, ignore_errors=True)
        raise


def build_page_map(html: str, version: str) -> dict:
    return importlib.import_module("page_map").build_page_map(html, version)


def changed_pages(old_map: dict, new_map: dict) -> list[dict]:
    old = {page["id"]: page["html_sha256"] for page in old_map["pages"]}
    new = {page["id"]: page["html_sha256"] for page in new_map["pages"]}
    return [{"page_id": page_id, "change": "added" if page_id not in old else "changed"}
            for page_id, content_hash in new.items() if old.get(page_id) != content_hash] + [
        {"page_id": page_id, "change": "removed"} for page_id in old if page_id not in new
    ]


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("draft", type=Path)
    parser.add_argument("--store-dir", type=Path, required=True)
    parser.add_argument("--renderer-dir", type=Path, required=True)
    parser.add_argument("--epubcheck", type=Path, required=True)
    parser.add_argument("--version", required=True)
    args = parser.parse_args()
    try:
        result = build_revision(args.draft.read_bytes(), args.store_dir, args.renderer_dir,
                                args.epubcheck, args.version)
    except (OSError, ValueError, KeyError, TypeError, sqlite3.Error) as error:
        parser.exit(2, f"{error}\n")
    print(json.dumps(result))


if __name__ == "__main__":
    main()
