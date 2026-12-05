"""Edition-scoped review annotations for editable and fixed-layout proofs."""

import argparse
from dataclasses import asdict, dataclass
import json
import os
from pathlib import Path
import shutil
import sys
from tempfile import NamedTemporaryFile
from typing import Protocol
from uuid import uuid4

from .editions import FileEditionRepository, digest


@dataclass(frozen=True)
class Note:
    id: str
    edition_id: str
    page: int
    block_id: str | None
    text: str


class NoteRepository(Protocol):
    def save(self, note: Note) -> None: ...
    def list(self, edition_id: str) -> list[Note]: ...


class FileNoteRepository:
    def __init__(self, root: Path):
        self.root = root

    def save(self, note: Note) -> None:
        directory = self.root / note.edition_id
        directory.mkdir(parents=True, mode=0o700, exist_ok=True)
        with NamedTemporaryFile(mode="w", encoding="utf-8", dir=directory,
                                prefix=".note-", delete=False) as stream:
            staging = Path(stream.name)
            try:
                json.dump(asdict(note), stream, ensure_ascii=False)
                stream.flush()
                os.fsync(stream.fileno())
                os.link(staging, directory / f"{note.id}.json")
            finally:
                staging.unlink(missing_ok=True)

    def list(self, edition_id: str) -> list[Note]:
        directory = self.root / edition_id
        return [Note(**json.loads(path.read_bytes())) for path in sorted(directory.glob("*.json"))]


class Reviews:
    def __init__(self, editions: FileEditionRepository, notes: NoteRepository):
        self.editions = editions
        self.notes = notes

    def anchors(self, edition_id: str) -> list[dict[str, object]]:
        edition = self.editions.get(edition_id)
        if edition.kind == "fixed-layout":
            return [{"page": page, "pdf_pages": [page], "blocks": []}
                    for page in edition.pages]

        with self.editions.open_artifact(edition_id, "page-map.json") as stream:
            page_map = json.load(stream)
        physical = {}
        if "pdf-page-map.json" in edition.files:
            with self.editions.open_artifact(edition_id, "pdf-page-map.json") as stream:
                mapping = json.load(stream)
            if (mapping.get("logical_page_map_hash") != page_map.get("page_map_hash") or
                    mapping.get("pdf_sha256") != edition.files["interior.pdf"]):
                raise ValueError("PDF page map does not identify this edition")
            physical = {row["logical_page"]: row["physical_pages"]
                        for row in mapping["logical_pages"]}
        return [
            {"page": sheet["index"], "pdf_pages": physical.get(sheet["index"], []),
             "blocks": [{"id": block["id"], "label": block.get("text", "").strip()[:120] or block["id"]}
                        for block in sheet["blocks"]]}
            for sheet in page_map["pages"]
        ]

    def add(self, edition_id: str, page: int, block_id: str | None, text: str) -> Note:
        if type(page) is not int or page < 1:
            raise ValueError("review page must be a positive integer")
        text = text.strip()
        if not 1 <= len(text) <= 2000:
            raise ValueError("enter a note of 1–2000 characters")
        edition = self.editions.get(edition_id)
        if edition.kind == "fixed-layout":
            if page not in edition.pages or block_id is not None:
                raise ValueError("fixed-layout notes require a retained page")
        else:
            with self.editions.open_artifact(edition_id, "page-map.json") as stream:
                pages = json.load(stream)["pages"]
            if not block_id or not any(
                sheet["index"] == page and any(block["id"] == block_id for block in sheet["blocks"])
                for sheet in pages
            ):
                raise ValueError("editable notes require a retained block on the indicated page")
        note = Note(uuid4().hex, edition.identity, page, block_id, text)
        self.notes.save(note)
        return note

    def list(self, edition_id: str) -> list[Note]:
        return self.notes.list(self.editions.get(edition_id).identity)


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--store-dir", type=Path, required=True,
                        help="edition directory used during import")
    commands = parser.add_subparsers(dest="command", required=True)
    commands.add_parser("editions", help="list imported editions")
    add = commands.add_parser("add", help="save a note on an imported edition")
    add.add_argument("edition_id")
    add.add_argument("--page", required=True, type=int)
    add.add_argument("--block-id")
    body = add.add_mutually_exclusive_group(required=True)
    body.add_argument("--text")
    body.add_argument("--stdin", action="store_true", help="read note text from standard input")
    anchors = commands.add_parser("anchors", help="list review anchors and mapped PDF pages")
    anchors.add_argument("edition_id")
    listing = commands.add_parser("list", help="read the notes on an imported edition")
    listing.add_argument("edition_id")
    download = commands.add_parser("download", help="copy a verified PDF or EPUB from an imported edition")
    download.add_argument("edition_id")
    download.add_argument("format", choices=("pdf", "epub"))
    download.add_argument("destination", type=Path)
    args = parser.parse_args()
    editions = FileEditionRepository(args.store_dir)
    reviews = Reviews(editions,
                      FileNoteRepository(args.store_dir / ".review-notes"))
    try:
        if args.command == "editions":
            result = [{"edition_id": edition.identity, "kind": edition.kind,
                       "label": edition.label, "version": edition.version}
                      for edition in editions.list()]
        elif args.command == "add":
            note_text = sys.stdin.read(2001) if args.stdin else args.text
            if len(note_text) > 2000:
                raise ValueError("enter a note of 1–2000 characters")
            result = asdict(reviews.add(args.edition_id, args.page, args.block_id, note_text))
        elif args.command == "list":
            result = [asdict(note) for note in reviews.list(args.edition_id)]
        elif args.command == "anchors":
            result = reviews.anchors(args.edition_id)
        else:
            edition = editions.get(args.edition_id)
            stem = "interior" if edition.kind == "editable" else "read-aloud-review"
            filename = f"{stem}.{args.format}"
            with editions.open_artifact(edition.identity, filename) as proof:
                with NamedTemporaryFile(dir=args.destination.parent, prefix=".proof-", delete=False) as output:
                    staging = Path(output.name)
                    try:
                        shutil.copyfileobj(proof, output)
                        output.flush()
                        os.fsync(output.fileno())
                        output.close()
                        if digest(staging) != edition.files[filename]:
                            raise ValueError("proof changed during download")
                        os.link(staging, args.destination)
                    finally:
                        staging.unlink(missing_ok=True)
            result = {"edition_id": edition.identity, "file": filename,
                      "sha256": edition.files[filename], "destination": str(args.destination)}
    except (OSError, ValueError, KeyError, TypeError) as error:
        parser.exit(2, f"{error}\n")
    print(json.dumps(result, ensure_ascii=False))


if __name__ == "__main__":
    main()
