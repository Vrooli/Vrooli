"""Import and reopen immutable Studio review packages."""

import argparse
from collections.abc import Iterator
from contextlib import contextmanager
from dataclasses import dataclass
from hashlib import file_digest
import json
from pathlib import Path, PurePosixPath
import re
import shutil
import tempfile
from typing import BinaryIO


EDITABLE = "book-studio.version-manifest.v1"
PANEL = "book-studio.fixed-layout-review-handoff.v1"
FIXED = "book-studio.fixed-layout-page-review-handoff.v1"
FIXED_PDF = "book-studio.fixed-layout-pdf-review-handoff.v1"
SHA256 = re.compile(r"[0-9a-f]{64}")
RETAINED_MANIFEST = ".edition.json"


def digest(path: Path) -> str:
    with path.open("rb") as stream:
        return file_digest(stream, "sha256").hexdigest()


@dataclass(frozen=True)
class Edition:
    identity: str
    kind: str
    files: dict[str, str]
    pages: tuple[int, ...]
    label: str
    version: str | None
    proof_files: tuple[str, ...]
    panels: dict[str, int]
    epub_pages: tuple[str, ...]

    @classmethod
    def read(cls, manifest: Path, expected: str) -> "Edition":
        if not SHA256.fullmatch(expected) or digest(manifest) != expected:
            raise ValueError("manifest SHA-256 mismatch")
        document = json.loads(manifest.read_bytes())
        if not isinstance(document, dict):
            raise ValueError("edition manifest must be an object")
        schema = document.get("schema")
        panels = {}
        epub_pages = ()
        if schema == PANEL:
            kind = "fixed-layout"
            files = document["files_sha256"]
            proof_files = ("issue-print.pdf", "issue-review.epub")
            required = set(proof_files)
            panels = {panel_id: anchor["page"] for panel_id, anchor in document["anchors"].items()}
            if not panels or any(not re.fullmatch(r"story-[1-9][0-9]*/panel-[1-9][0-9]*", panel_id)
                                 or type(page) is not int or not 1 <= page <= 10_000
                                 for panel_id, page in panels.items()):
                raise ValueError("invalid fixed-layout panel anchors")
            pages = tuple(range(1, max(panels.values()) + 1))
        elif schema == FIXED:
            kind = "fixed-layout"
            files = document["files_sha256"]
            proof_files = ("read-aloud-review.pdf", "read-aloud-review.epub")
            required = set(proof_files)
            pages = tuple(page["pdf_page"] for page in document["pages"])
            epub_pages = tuple(page.get("epub_path", "") for page in document["pages"])
            if (not pages or any(type(page) is not int for page in pages) or
                    pages != tuple(range(1, len(pages) + 1))):
                raise ValueError("fixed-layout pages must be consecutive from page one")
        elif schema == FIXED_PDF:
            kind = "fixed-layout"
            files = document["files_sha256"]
            proof_files = ("read-aloud-review.pdf",)
            required = set(proof_files)
            if not isinstance(files, dict) or set(files) != required:
                raise ValueError("PDF-only editions may retain only the source PDF")
            page_rows = document.get("pages")
            if (document.get("anchor_model") != "pdf-page-only" or not isinstance(page_rows, list) or
                    not page_rows or any(not isinstance(row, dict) or set(row) != {"pdf_page"}
                                         or type(row["pdf_page"]) is not int for row in page_rows)):
                raise ValueError("PDF-only editions require explicit physical-page anchors and no panel IDs")
            pages = tuple(row["pdf_page"] for row in page_rows)
            if pages != tuple(range(1, len(pages) + 1)):
                raise ValueError("PDF-only page anchors must match consecutive physical PDF pages")
        elif document.get("schema") == EDITABLE:
            kind = "editable"
            files = document["files"]
            proof_files = ("interior.pdf", "interior.epub")
            required = {*proof_files, "source.json", "page-map.json"}
            pages = ()
        else:
            raise ValueError("unsupported edition manifest schema")
        if not isinstance(files, dict) or not required <= files.keys():
            raise ValueError("edition is missing required proof files")
        for name, expected_file in files.items():
            path = PurePosixPath(name)
            if (path.is_absolute() or str(path) != name or name == "." or
                    ".." in path.parts or "\\" in name or ":" in name or
                    path.parts[0] in {manifest.name, RETAINED_MANIFEST} or
                    not isinstance(expected_file, str) or not SHA256.fullmatch(expected_file)):
                raise ValueError(f"invalid retained file entry {name!r}")
        label = document.get("title" if kind == "fixed-layout" else "book", "")
        version = document.get("version") if kind == "editable" else None
        if not isinstance(label, str) or (version is not None and not isinstance(version, str)):
            raise ValueError("invalid edition label or version")
        return cls(expected, kind, files, pages, label, version, proof_files, panels, epub_pages)


class FileEditionRepository:
    """Store a complete edition in one directory named by its manifest hash."""

    def __init__(self, root: Path):
        self.root = root.resolve()

    def import_package(self, manifest: Path, expected: str) -> Edition:
        manifest = manifest.resolve(strict=True)
        edition = Edition.read(manifest, expected)
        self.root.mkdir(parents=True, exist_ok=True, mode=0o700)
        destination = self._directory(edition.identity)
        if destination.exists():
            return self._verify(destination, edition)

        with tempfile.TemporaryDirectory(prefix=".import-", dir=self.root) as work:
            stage = Path(work) / "edition"
            stage.mkdir(mode=0o700)
            shutil.copyfile(manifest, stage / RETAINED_MANIFEST)
            for name in edition.files:
                source = (manifest.parent / name).resolve(strict=True)
                if not source.is_relative_to(manifest.parent) or not source.is_file():
                    raise ValueError(f"retained file is outside the package or not a file: {name}")
                target = stage / name
                target.parent.mkdir(parents=True, exist_ok=True)
                shutil.copyfile(source, target)
            self._verify(stage, edition)
            try:
                stage.rename(destination)
            except OSError:
                if not destination.is_dir():
                    raise
                return self._verify(destination, edition)
        return edition

    def get(self, identity: str) -> Edition:
        directory = self._directory(identity)
        return Edition.read(self._artifact_path(directory, RETAINED_MANIFEST), identity)

    def list(self) -> list[Edition]:
        if not self.root.exists():
            return []
        return [self.get(path.name) for path in sorted(self.root.iterdir())
                if SHA256.fullmatch(path.name)]

    def verify(self, identity: str) -> Edition:
        return self._verify(self._directory(identity), self.get(identity))

    @contextmanager
    def open_artifact(self, identity: str, name: str) -> Iterator[BinaryIO]:
        edition = self.get(identity)
        if name not in edition.files:
            raise FileNotFoundError(name)
        path = self._artifact_path(self._directory(identity), name)
        with path.open("rb") as stream:
            if file_digest(stream, "sha256").hexdigest() != edition.files[name]:
                raise ValueError(f"retained file does not match its manifest: {name}")
            stream.seek(0)
            yield stream

    def _directory(self, identity: str) -> Path:
        if not SHA256.fullmatch(identity):
            raise ValueError("invalid edition identity")
        directory = self.root / identity
        if directory.is_symlink():
            raise ValueError("edition directory must not be a symbolic link")
        return directory

    @staticmethod
    def _artifact_path(directory: Path, name: str) -> Path:
        path = (directory / name).resolve(strict=True)
        if not path.is_relative_to(directory) or not path.is_file():
            raise ValueError(f"retained file is outside the edition or not a file: {name}")
        return path

    def _verify(self, directory: Path, edition: Edition) -> Edition:
        if directory.is_symlink():
            raise ValueError("edition directory must not be a symbolic link")
        expected_files = {RETAINED_MANIFEST: edition.identity, **edition.files}
        for name, expected in expected_files.items():
            path = self._artifact_path(directory, name)
            if digest(path) != expected:
                raise ValueError(f"retained file does not match its manifest: {name}")
        return edition


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("manifest", type=Path)
    parser.add_argument("--sha256", required=True)
    parser.add_argument("--store-dir", type=Path, required=True)
    args = parser.parse_args()
    try:
        edition = FileEditionRepository(args.store_dir).import_package(args.manifest, args.sha256)
    except (OSError, ValueError, KeyError, TypeError) as error:
        parser.exit(2, f"{error}\n")
    print(json.dumps({"edition_id": edition.identity, "kind": edition.kind,
                      "files": len(edition.files)}))


if __name__ == "__main__":
    main()
