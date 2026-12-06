"""Render and import a note-backed proof without selecting it."""

import argparse
from contextlib import closing
import hashlib
import json
from pathlib import Path
import re
import sqlite3
import subprocess
import sys
from tempfile import TemporaryDirectory

from .editions import Edition, FileEditionRepository
from .intake_revision import intake_revision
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
    export_options = ["--epubcheck", str(epubcheck)]
    if engine.get("toolchain", {}).get("pdf", {}).get("print_locators"):
        export_options.append("--print-locators")
    digital = engine.get("digital", {})
    if digital.get("spine_documents", 0) > 1:
        export_options.append("--epub-chapters")
    section_starts = digital.get("section_starts", [])
    if not isinstance(section_starts, list) or any(
        not isinstance(anchor, str) or not anchor.strip() for anchor in section_starts
    ):
        raise ValueError("retained EPUB section starts must be a list of anchor IDs")
    for anchor in section_starts:
        export_options.extend(["--epub-section-start", anchor])
    if digital.get("scalable_form_labels") is True:
        export_options.append("--epub-scalable-form-labels")
    if digital.get("scalable_prompt_labels") is True:
        export_options.append("--epub-scalable-prompt-labels")
    with TemporaryDirectory(prefix="book-studio-proof-") as temporary:
        root = Path(temporary)
        snapshot = root / "draft.json"
        snapshot.write_bytes(raw)
        preview = root / version
        proofs = root / "proofs"
        options = ["--store-dir", str(editions.root), "--renderer-dir", str(renderer),
                   "--version", version]
        subprocess.run([sys.executable, "-m", "book_studio.render_draft", str(snapshot),
                        *options, "--output", str(preview)], stdout=sys.stderr, check=True, timeout=15)
        subprocess.run([sys.executable, str(renderer / "export_revision.py"), str(preview),
                        "--output", str(proofs), "--version", version, "--format", book_format,
                        *export_options],
                       stdout=sys.stderr, check=True, timeout=60)
        package = proofs / base.label / version / book_format
        return intake_revision(raw, package, editions.root, renderer, version)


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
    except (OSError, ValueError, KeyError, TypeError, sqlite3.Error, subprocess.SubprocessError) as error:
        parser.exit(2, f"{error}\n")
    print(json.dumps(result))


if __name__ == "__main__":
    main()
