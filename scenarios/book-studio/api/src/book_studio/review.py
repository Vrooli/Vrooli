"""Edition-scoped review annotations for editable and fixed-layout proofs."""

import argparse
from dataclasses import asdict, dataclass
from hashlib import file_digest
import json
import os
from pathlib import Path
import re
import shutil
import sqlite3
import subprocess
import sys
from tempfile import NamedTemporaryFile
from typing import Protocol
from uuid import uuid4
from zipfile import BadZipFile, ZipFile, ZipInfo
from xml.etree import ElementTree

from . import companions
from .editions import Edition, FileEditionRepository, digest


@dataclass(frozen=True)
class Note:
    id: str
    edition_id: str
    page: int
    block_id: str | None
    text: str
    kind: str = "human"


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


def page_story(document: bytes) -> list[str]:
    """Return plain paragraph copy from a fixed-layout story page."""
    try:
        root = ElementTree.fromstring(document)
    except ElementTree.ParseError:
        return []
    story = root.find(".//{*}div[@class='story']")
    return ["".join(p.itertext()) for p in story.findall("{*}p")] if story is not None else []


class Reviews:
    def __init__(self, editions: FileEditionRepository, notes: NoteRepository):
        self.editions = editions
        self.notes = notes

    def display_title(self, edition: Edition) -> str:
        if edition.kind != "editable":
            return edition.label
        try:
            with self.editions.open_artifact(edition.identity, "source.json") as stream:
                source = json.load(stream)
        except (OSError, ValueError):
            return edition.label
        title = source.get("title") if isinstance(source, dict) else None
        return title.strip() if isinstance(title, str) and title.strip() else edition.label

    def revision_origin(self, edition_id: str) -> dict | None:
        edition = self.editions.get(edition_id)
        if "review-origin.json" not in edition.files:
            return None
        with self.editions.open_artifact(edition_id, "review-origin.json") as stream:
            origin = json.load(stream)
        if not isinstance(origin, dict) or not isinstance(origin.get("base_edition_id"), str):
            raise ValueError("revision origin has no base edition")
        return origin

    def revision_base(self, edition_id: str) -> str | None:
        origin = self.revision_origin(edition_id)
        return origin["base_edition_id"] if origin else None

    def revision_pages(self, edition_id: str) -> list[dict[str, object]]:
        origin = self.revision_origin(edition_id)
        if origin is None:
            raise ValueError("edition has no revision base")
        base_id = origin["base_edition_id"]
        candidate_edition = self.editions.get(edition_id)
        if candidate_edition.kind == "fixed-layout":
            return self.fixed_copy_pages(base_id, edition_id)
        with self.editions.open_artifact(base_id, "page-map.json") as stream:
            base = {page["id"]: page for page in json.load(stream)["pages"]}
        with self.editions.open_artifact(edition_id, "page-map.json") as stream:
            candidate = {page["id"]: page for page in json.load(stream)["pages"]}
        base_pdf = {anchor["page"]: anchor["pdf_pages"] for anchor in self.anchors(base_id)}
        rows = [
            {"id": page_id,
             "base_pdf_pages": base_pdf.get(base[page_id]["index"], []) if page_id in base else [],
             "base_page": base[page_id]["index"] if page_id in base else None,
             "candidate_page": candidate[page_id]["index"] if page_id in candidate else None}
            for page_id in dict.fromkeys([*candidate, *base])
            if base.get(page_id) != candidate.get(page_id)
        ]
        anchor = origin.get("source_anchor")
        if anchor:
            for row in rows:
                old, new = ([
                    block["text"] for block in pages.get(row["id"], {}).get("blocks", [])
                    if block.get("attrs", {}).get("data-source-id") == anchor
                ] for pages in (base, candidate))
                if len(old) == len(new) == 1 and old != new:
                    row["copy"] = {"before": old, "after": new}
        return rows

    def fixed_copy_pages(self, base_id: str, candidate_id: str) -> list[dict[str, object]]:
        base = self.editions.get(base_id)
        candidate = self.editions.get(candidate_id)
        pages = base.epub_pages
        if (not pages or not all(pages) or len(set(pages)) != len(pages)
                or pages != candidate.epub_pages):
            raise ValueError("fixed-layout copy comparison requires matching page documents")
        with (self.editions.open_artifact(base_id, base.proof_files[1]) as before,
              self.editions.open_artifact(candidate_id, candidate.proof_files[1]) as after,
              ZipFile(before) as old, ZipFile(after) as new):
            names = set(old.namelist())
            if (names != set(new.namelist()) or len(names) != len(old.namelist())
                    or len(names) != len(new.namelist()) or not set(pages) <= names):
                raise ValueError("fixed-layout EPUB contents differ outside the page map")
            changed = {name for name in names if old.read(name) != new.read(name)}
            if not changed <= set(pages):
                raise ValueError("fixed-layout copy revision changes non-page EPUB assets")
            rows = []
            for page, member in enumerate(pages, start=1):
                if member in changed:
                    row = {"id": member, "base_page": page, "base_pdf_pages": [page], "candidate_page": page}
                    before, after = page_story(old.read(member)), page_story(new.read(member))
                    if before and after and before != after:
                        row["copy"] = {"before": before, "after": after}
                    rows.append(row)
            return rows

    def anchors(self, edition_id: str) -> list[dict[str, object]]:
        edition = self.editions.get(edition_id)
        if edition.kind == "fixed-layout":
            panels = {}
            for panel_id, page in edition.panels.items():
                panels.setdefault(page, []).append({"id": panel_id, "label": panel_id.rsplit("-", 1)[-1]})
            return [{"page": page, "pdf_pages": [page], "blocks": panels.get(page, [])}
                    for page in edition.pages]

        with self.editions.open_artifact(edition_id, "page-map.json") as stream:
            page_map = json.load(stream)
        with self.editions.open_artifact(edition_id, "source.json") as stream:
            source = json.load(stream)
        sections = {
            f"chapter-{chapter_number}/section-{section_number}": section
            for chapter_number, chapter in enumerate(source.get("chapters", []), 1)
            for section_number, section in enumerate(chapter.get("sections", []), 1)
        }
        physical = {}
        if "pdf-page-map.json" in edition.files:
            with self.editions.open_artifact(edition_id, "pdf-page-map.json") as stream:
                mapping = json.load(stream)
            if (mapping.get("logical_page_map_hash") != page_map.get("page_map_hash") or
                    mapping.get("pdf_sha256") != edition.files["interior.pdf"]):
                raise ValueError("PDF page map does not identify this edition")
            physical = {row["logical_page"]: row["physical_pages"]
                        for row in mapping["logical_pages"]}
        def review_block(block):
            result = {"id": block["id"], "label": block.get("text", "").strip()[:120] or block["id"]}
            section = sections.get(block.get("attrs", {}).get("data-source-id"))
            if section is not None:
                result["replacement_supported"] = section.get("type") in {"paragraph", "subheading"}
                if section.get("type") == "paragraph" and section.get("epub_text"):
                    result["separate_epub_text"] = True
            return result

        return [
            {"page": sheet["index"], "pdf_pages": physical.get(sheet["index"], []),
             "blocks": [review_block(block) for block in sheet["blocks"]]}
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
            if page not in edition.pages or (block_id is not None and edition.panels.get(block_id) != page):
                raise ValueError("fixed-layout notes require a retained page and matching panel")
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

    def preflight(self, edition_id: str) -> dict:
        edition = self.editions.get(edition_id)
        pdf_name = edition.proof_files[0]
        with self.editions.open_artifact(edition_id, pdf_name) as stream:
            return self._preflight_pdf(edition, Path(stream.name))

    def _preflight_pdf(self, edition: Edition, path: Path) -> dict:
        from pypdf import PdfReader
        from .engine.checks.image_bounds import inspect_pdf_images
        reader = PdfReader(str(path), strict=True)
        images = inspect_pdf_images(path, fail_on_bounds=False)
        by_page: dict[int, list[list[float]]] = {}
        for image in images["placements"]:
            by_page.setdefault(image["page"], []).append(image["bbox_pt"])
        findings = []
        for number, page in enumerate(reader.pages, 1):
            trim = tuple(float(value) for value in (page.get("/TrimBox") or page.mediabox))
            bleed = tuple(float(value) for value in (page.get("/BleedBox") or page.mediabox))
            if trim == bleed:
                findings.append({"page": number, "rule_id": "bleed", "text": "No bleed: BleedBox matches TrimBox."})
            x0, y0, x1, y1 = (float(value) for value in page.mediabox)
            area = (x1 - x0) * (y1 - y0)
            covered = 0.0
            for box in by_page.get(number, []):
                left, bottom, right, top = box
                covered += max(0.0, min(right, x1) - max(left, x0)) * max(0.0, min(top, y1) - max(bottom, y0))
            share = min(1.0, covered / area) if area else 0.0
            findings.append({"page": number, "rule_id": "art-area-share", "text": f"Art area share: {share:.1%} raster placement area."})
            outside = [placement for placement in images["placements"]
                       if placement["page"] == number and placement["out_of_bounds"]]
            if outside:
                findings.append({"page": number, "rule_id": "art-bounds",
                                 "text": f"Raster art extends beyond page bounds ({len(outside)} placement(s))."})
        fonts = subprocess.run(["pdffonts", str(path)], check=True, capture_output=True, text=True).stdout
        rows = [line.split() for line in fonts.splitlines()[2:] if line.split()]
        fallback = sorted({row[0] for row in rows if len(row) >= 5 and row[4].lower() != "yes"})
        findings.append({"page": 1, "rule_id": "fallback-fonts",
                         "text": "Fallback fonts: " + (", ".join(fallback) if fallback else "none detected; listed PDF fonts are embedded.")})
        notes = self.notes.list(edition.identity)
        saved = []
        for finding in findings:
            page = finding["page"]
            if page not in edition.pages and edition.kind == "fixed-layout":
                continue
            text = finding["text"]
            if not any(note.kind == "machine" and note.page == page and note.text == text for note in notes):
                note = Note(uuid4().hex, edition.identity, page, None, text, "machine")
                self.notes.save(note)
                saved.append(asdict(note))
        return {"edition_id": edition.identity, "findings": findings, "saved": saved}

    def resolve_pdf(self, sha256: str) -> str:
        if not re.fullmatch(r"[0-9a-f]{64}", sha256):
            raise ValueError("expected PDF SHA-256")
        matches = []
        for edition in self.editions.list():
            filename = edition.proof_files[0]
            if edition.files.get(filename) == sha256:
                matches.append(edition.identity)
        if len(matches) != 1:
            raise ValueError("PDF must match exactly one retained edition")
        return matches[0]

    def list(self, edition_id: str) -> list[Note]:
        return self.notes.list(self.editions.get(edition_id).identity)


class PublisherPacketBindingError(ValueError):
    """An optional publisher artifact is missing its verified binding."""


def verify_publisher_binding(editions: FileEditionRepository, edition: Edition,
                             name: str, receipt: str, interior_field: str, artifact_field: str) -> None:
    with editions.open_artifact(edition.identity, receipt) as stream:
        try:
            binding = json.loads(stream.read().decode("utf-8"))
        except (json.JSONDecodeError, UnicodeDecodeError) as error:
            raise PublisherPacketBindingError(f"{receipt} is not valid JSON") from error
    if (not isinstance(binding, dict)
            or binding.get(interior_field) != edition.files[edition.proof_files[0]]
            or binding.get(artifact_field) != edition.files[name]):
        raise PublisherPacketBindingError(f"{name} receipt does not bind this exact print interior and artifact")


def download_publisher_packet(editions: FileEditionRepository, edition: Edition,
                              destination: Path) -> dict:
    members = {
        "print-interior.pdf": edition.proof_files[0],
        "publisher.epub": "publisher.epub",
        "listing-draft.md": "publisher-listing.md",
        "epubcheck.txt": "publisher-epubcheck.txt",
    }
    for member, name, receipt, interior_field, artifact_field in (
        ("print-cover.pdf", "press-cover.pdf", "press-cover-receipt.json", "interior_sha256", "wrap_sha256"),
        ("reader-sample.pdf", "reader-sample.pdf", "reader-sample-receipt.json", "source_sha256", "sample_sha256"),
    ):
        has_artifact = name in edition.files
        has_receipt = receipt in edition.files
        if has_receipt and not has_artifact:
            raise PublisherPacketBindingError(f"{receipt} requires {name}")
        if name == "reader-sample.pdf" and has_artifact and not has_receipt:
            raise PublisherPacketBindingError(f"{name} requires {receipt}")
        # A retained cover can be a standalone review proof. Its receipt opts it into the publisher packet.
        if not has_receipt:
            continue
        verify_publisher_binding(editions, edition, name, receipt, interior_field, artifact_field)
        members[member] = name
        members[receipt] = receipt
    manifest = {"edition_id": edition.identity,
                "files_sha256": {member: edition.files[source] for member, source in members.items()}}
    with NamedTemporaryFile(dir=destination.parent, prefix=".publisher-packet-", delete=False) as output:
        staging = Path(output.name)
        try:
            with ZipFile(output, "w") as packet:
                for member, name in members.items():
                    with (editions.open_artifact(edition.identity, name) as source,
                          packet.open(ZipInfo(member), "w") as target):
                        shutil.copyfileobj(source, target)
                packet.writestr(ZipInfo("manifest.json"), json.dumps(manifest, sort_keys=True) + "\n")
            output.flush()
            os.fsync(output.fileno())
            output.close()
            with ZipFile(staging) as packet:
                for member, expected in manifest["files_sha256"].items():
                    with packet.open(member) as source:
                        if file_digest(source, "sha256").hexdigest() != expected:
                            raise ValueError(f"publisher packet changed while copying {member}")
            sha256 = digest(staging)
            os.link(staging, destination)
        finally:
            staging.unlink(missing_ok=True)
    return {"edition_id": edition.identity, "file": "publisher-packet.zip",
            "sha256": sha256, "destination": str(destination)}


def download_whole_book(editions: FileEditionRepository, edition: Edition,
                        destination: Path) -> dict:
    """Serve a cover-first reading proof when retained cover art is available.

    The edition store remains the source of truth: a retained ``whole-book.pdf`` is
    preferred, otherwise the first retained cover wrap is prepended live to the
    interior PDF. Editions without retained cover art fall back to the interior
    so the review surface never hides a book.
    """
    files = edition.files
    if "whole-book.pdf" in files:
        with editions.open_artifact(edition.identity, "whole-book.pdf") as proof:
            with NamedTemporaryFile(dir=destination.parent, prefix=".whole-book-", delete=False) as output:
                staging = Path(output.name)
                try:
                    shutil.copyfileobj(proof, output)
                    output.flush()
                    os.fsync(output.fileno())
                    output.close()
                    if digest(staging) != files["whole-book.pdf"]:
                        raise ValueError("whole-book proof changed during download")
                    os.link(staging, destination)
                finally:
                    staging.unlink(missing_ok=True)
        return {"edition_id": edition.identity, "file": "whole-book.pdf",
                "sha256": files["whole-book.pdf"], "cover_included": True,
                "destination": str(destination)}

    interior_name = edition.proof_files[0]
    cover_candidates = sorted(
        name for name in files
        if name.endswith(".pdf") and (
            name.startswith("covers/") or name == "press-cover.pdf" or name == "cover.pdf"
        )
    )
    cover_name = cover_candidates[0] if cover_candidates else None
    with NamedTemporaryFile(dir=destination.parent, prefix=".whole-book-", delete=False) as output:
        staging = Path(output.name)
        try:
            if cover_name:
                from pypdf import PdfReader, PdfWriter

                writer = PdfWriter()
                with editions.open_artifact(edition.identity, cover_name) as cover:
                    for page in PdfReader(cover).pages:
                        writer.add_page(page)
                with editions.open_artifact(edition.identity, interior_name) as interior:
                    for page in PdfReader(interior).pages:
                        writer.add_page(page)
                writer.write(output)
                output.flush()
                os.fsync(output.fileno())
                output.close()
            else:
                with editions.open_artifact(edition.identity, interior_name) as interior:
                    shutil.copyfileobj(interior, output)
                output.flush()
                os.fsync(output.fileno())
                output.close()
            os.link(staging, destination)
        finally:
            staging.unlink(missing_ok=True)
    return {"edition_id": edition.identity, "file": destination.name,
            "sha256": digest(destination), "cover_included": bool(cover_name),
            "cover": cover_name, "interior": interior_name,
            "destination": str(destination)}


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--store-dir", type=Path, required=True,
                        help="edition directory used during import")
    commands = parser.add_subparsers(dest="command", required=True)
    commands.add_parser("editions", help="list imported editions")
    draft = commands.add_parser("draft", help="prepare manuscript text from an anchored note")
    draft.add_argument("edition_id")
    draft.add_argument("note_id")
    draft.add_argument("--build-version")
    promote = commands.add_parser("promote", help="select a verified successor of the current edition")
    promote.add_argument("base_id")
    promote.add_argument("candidate_id")
    add = commands.add_parser("add", help="save a note on an imported edition")
    add.add_argument("edition_id")
    add.add_argument("--page", required=True, type=int)
    add.add_argument("--block-id")
    body = add.add_mutually_exclusive_group(required=True)
    body.add_argument("--text")
    body.add_argument("--stdin", action="store_true", help="read note text from standard input")
    changes = commands.add_parser("revision-pages", help="compare the retained logical page maps")
    changes.add_argument("edition_id")
    anchors = commands.add_parser("anchors", help="list review anchors and mapped PDF pages")
    anchors.add_argument("edition_id")
    preflight = commands.add_parser("preflight", help="inspect and save machine review findings")
    preflight.add_argument("edition_id")
    resolve_pdf = commands.add_parser("resolve-pdf", help=argparse.SUPPRESS)
    resolve_pdf.add_argument("sha256")
    listing = commands.add_parser("list", help="read the notes on an imported edition")
    listing.add_argument("edition_id")
    download = commands.add_parser("download", help="copy a verified PDF or EPUB from an imported edition")
    download.add_argument("edition_id")
    download.add_argument("format", choices=("pdf", "epub", "publisher-epub", "publisher-listing", "publisher-packet",
                                             "reader-sample", "whole-book", "interactive"))
    download.add_argument("destination", type=Path)
    args = parser.parse_args()
    editions = FileEditionRepository(args.store_dir)
    reviews = Reviews(editions,
                      FileNoteRepository(args.store_dir / ".review-notes"))
    try:
        if args.command == "editions":
            from .selection import EditionSelection

            selected = EditionSelection(editions).current_by_book()
            result = [{"edition_id": edition.identity, "kind": edition.kind,
                       "label": edition.label, "title": reviews.display_title(edition), "version": edition.version,
                       "epub_available": len(edition.proof_files) > 1,
                       "base_edition_id": reviews.revision_base(edition.identity),
                       "publisher_epub": "publisher.epub" in edition.files,
                       "publisher_listing": "publisher-listing.md" in edition.files,
                       "reader_sample": {"reader-sample.pdf", "reader-sample-receipt.json"} <= edition.files.keys(),
                       "selected": edition.kind == "editable" and selected.get(edition.label) == edition.identity}
                      for edition in editions.list()]
        elif args.command == "draft":
            from .revision import MAX_TEXT_LENGTH, prepare_chapter_draft

            replacement = sys.stdin.read(MAX_TEXT_LENGTH + 1)
            if len(replacement) > MAX_TEXT_LENGTH:
                raise ValueError("replacement exceeds 4,000 characters")
            result = asdict(prepare_chapter_draft(editions, reviews.notes, args.edition_id,
                                                  args.note_id, replacement))
            if args.build_version:
                from .build_revision import build_revision

                result = build_revision(
                    json.dumps(result).encode(), args.store_dir,
                    Path(os.environ["BOOK_STUDIO_RENDERER_DIR"]), Path(os.environ["BOOK_STUDIO_EPUBCHECK_JAR"]),
                    args.build_version,
                )
        elif args.command == "promote":
            from .selection import EditionSelection

            result = {"selected_edition_id": EditionSelection(editions).promote(args.base_id, args.candidate_id)}
        elif args.command == "add":
            note_text = sys.stdin.read(2001) if args.stdin else args.text
            if len(note_text) > 2000:
                raise ValueError("enter a note of 1–2000 characters")
            result = asdict(reviews.add(args.edition_id, args.page, args.block_id, note_text))
        elif args.command == "list":
            result = [asdict(note) for note in reviews.list(args.edition_id)]
        elif args.command == "revision-pages":
            result = reviews.revision_pages(args.edition_id)
        elif args.command == "anchors":
            result = reviews.anchors(args.edition_id)
        elif args.command == "preflight":
            result = reviews.preflight(args.edition_id)
        elif args.command == "resolve-pdf":
            result = {"edition_id": reviews.resolve_pdf(args.sha256)}
        elif args.format == "publisher-packet":
            result = download_publisher_packet(editions, editions.get(args.edition_id), args.destination)
        elif args.format == "interactive":
            result = companions.download(editions, args.edition_id, args.destination)
        elif args.format == "whole-book":
            result = download_whole_book(editions, editions.get(args.edition_id), args.destination)
        else:
            edition = editions.get(args.edition_id)
            filename = {
                "pdf": edition.proof_files[0],
                "publisher-epub": "publisher.epub", "publisher-listing": "publisher-listing.md",
                "reader-sample": "reader-sample.pdf",
            }.get(args.format)
            if args.format == "epub" and len(edition.proof_files) > 1:
                filename = edition.proof_files[1]
            if filename is None:
                raise ValueError(f"edition has no {args.format} artifact")
            if args.format == "reader-sample":
                receipt = "reader-sample-receipt.json"
                if filename in edition.files or receipt in edition.files:
                    if filename not in edition.files or receipt not in edition.files:
                        raise PublisherPacketBindingError("reader sample requires both the PDF and its receipt")
                    verify_publisher_binding(editions, edition, filename, receipt, "source_sha256", "sample_sha256")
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
    except PublisherPacketBindingError as error:
        parser.exit(3, f"{error}\n")
    except (OSError, ValueError, KeyError, TypeError, sqlite3.Error, subprocess.SubprocessError, BadZipFile) as error:
        parser.exit(2, f"{error}\n")
    print(json.dumps(result, ensure_ascii=False))


if __name__ == "__main__":
    main()
