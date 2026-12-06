"""Import a rendered chapter revision with its verified originating note."""

import argparse
import json
from pathlib import Path
import sys
from tempfile import TemporaryDirectory

from .editions import FileEditionRepository
from .review import FileNoteRepository
from .revision import verify_export


def intake_revision(raw: bytes, package: Path, store: Path, renderer: Path, version: str) -> dict:
    editions = FileEditionRepository(store)
    notes = FileNoteRepository(store / ".review-notes")
    draft = verify_export(editions, notes, json.loads(raw))
    base = editions.get(draft.edition_id)
    if version == base.version:
        raise ValueError("revision version must differ from the base")
    sys.path.insert(0, str(renderer.resolve(strict=True)))
    from import_edition import import_edition
    from renderer_adapter import digest, stable_json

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
    return {"edition_id": edition.identity, "base_edition_id": base.identity, "version": edition.version}


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("draft", type=Path)
    parser.add_argument("package", type=Path, help="shared renderer's trade proof directory")
    parser.add_argument("--store-dir", type=Path, required=True)
    parser.add_argument("--renderer-dir", type=Path, required=True,
                        help="trusted shared renderer adapter directory")
    parser.add_argument("--version", required=True)
    args = parser.parse_args()
    try:
        result = intake_revision(args.draft.read_bytes(), args.package, args.store_dir,
                                 args.renderer_dir, args.version)
    except (OSError, ImportError, ValueError, KeyError, TypeError) as error:
        parser.exit(2, f"{error}\n")
    print(json.dumps(result))


if __name__ == "__main__":
    main()
