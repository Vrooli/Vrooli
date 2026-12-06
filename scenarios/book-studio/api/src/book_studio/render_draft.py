"""Stage a verified Book Studio draft with the shared production renderer."""

import argparse
import json
from pathlib import Path
import re
import sys
from tempfile import TemporaryDirectory

from .editions import FileEditionRepository, RETAINED_MANIFEST
from .review import FileNoteRepository
from .revision import verify_export


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("draft", type=Path)
    parser.add_argument("--store-dir", type=Path, required=True)
    parser.add_argument("--renderer-dir", type=Path, required=True,
                        help="trusted shared renderer adapter directory")
    parser.add_argument("--version", required=True)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]{0,63}", args.version):
        parser.error("invalid revision version")
    if args.output.name != args.version:
        parser.error("--output must end with the revision version for the shared exporter")
    try:
        editions = FileEditionRepository(args.store_dir)
        notes = FileNoteRepository(args.store_dir / ".review-notes")
        draft = verify_export(editions, notes, json.loads(args.draft.read_bytes()))
        edition = editions.verify(draft.edition_id)
        if args.version == edition.version:
            raise ValueError("use a version distinct from the base")
        with TemporaryDirectory(prefix="book-studio-render-inputs-") as temporary:
            base = Path(temporary)
            (base / "manifest.json").write_bytes(
                (editions.root / edition.identity / RETAINED_MANIFEST).read_bytes()
            )
            cover_names = [name for name in edition.files
                           if re.fullmatch(r"cover-art\.(svg|png|jpe?g|webp)", name)]
            if len(cover_names) > 1:
                raise ValueError("edition retains multiple cover art files")
            for name in ("engine-manifest.json", "renderer-inputs.json", *cover_names):
                if name in edition.files:
                    with editions.open_artifact(edition.identity, name) as stream:
                        (base / name).write_bytes(stream.read())
            with editions.open_artifact(edition.identity, "customization.json") as stream:
                customization = json.load(stream)
            with editions.open_artifact(edition.identity, "trim.json") as stream:
                trim = json.load(stream)
            sys.path.insert(0, str(args.renderer_dir.resolve(strict=True)))
            from renderer_adapter import render_version, verified_layout

            lock = verified_layout(base, customization)
            if lock is None:
                raise ValueError("retained base has no verified renderer configuration")
            rendered = render_version(args.version, draft.manuscript, customization, trim,
                                      args.output, lock, edition.label,
                                      **({"retained_cover": base / cover_names[0]} if cover_names else {}))
    except (OSError, ImportError, ValueError, KeyError, TypeError) as error:
        parser.exit(2, f"{error}\n")
    print(json.dumps({"version": args.version, "source_anchor": draft.source_anchor,
                      "preview_sha256": rendered["manifest"]["renderer_html_sha256"]}))


if __name__ == "__main__":
    main()
