import json
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch

from book_studio.editions import EDITABLE, FIXED, FileEditionRepository, digest
from book_studio.review import FileNoteRepository, Reviews


class EditionReviewTests(unittest.TestCase):
    def setUp(self) -> None:
        directory = TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)
        self.editions = FileEditionRepository(self.root / "store")

    def package(self, kind: str, name: str) -> Path:
        directory = self.root / name
        directory.mkdir()
        if kind == EDITABLE:
            files = {
                "interior.pdf": b"editable PDF fixture",
                "interior.epub": b"editable EPUB fixture",
                "source.json": b"{}",
                "page-map.json": b'{"pages":[{"index":1,"blocks":[{"id":"intro"}]}]}',
            }
            key = "files"
            metadata: dict[str, object] = {}
        else:
            files = {
                "read-aloud-review.pdf": b"fixed layout PDF fixture",
                "read-aloud-review.epub": b"fixed layout EPUB fixture",
            }
            key = "files_sha256"
            metadata = {"pages": [{"pdf_page": 1}, {"pdf_page": 2}]}

        for filename, data in files.items():
            (directory / filename).write_bytes(data)
        manifest = directory / "source-manifest.json"
        manifest.write_text(json.dumps({
            "schema": kind,
            **metadata,
            key: {filename: digest(directory / filename) for filename in files},
        }), encoding="utf-8")
        return manifest

    def review(self) -> Reviews:
        return Reviews(FileEditionRepository(self.editions.root),
                       FileNoteRepository(self.root / "notes"))

    # [REQ:BOOK-P0-001]
    def test_import_is_idempotent_and_failed_import_does_not_publish(self) -> None:
        editable = self.package(EDITABLE, "editable")
        fixed = self.package(FIXED, "fixed")
        first = self.editions.import_package(editable, digest(editable))
        second = self.editions.import_package(fixed, digest(fixed))
        self.assertEqual(self.editions.import_package(fixed, digest(fixed)), second)
        self.assertEqual({first.kind, second.kind}, {"editable", "fixed-layout"})

        broken = self.package(EDITABLE, "broken")
        data = broken.read_text(encoding="utf-8")
        broken.write_text(data + "\n", encoding="utf-8")
        proof = broken.parent / "interior.pdf"
        proof.write_bytes(b"changed after manifest")
        with self.assertRaisesRegex(ValueError, "interior.pdf"):
            self.editions.import_package(broken, digest(broken))
        proof.unlink()
        with self.assertRaises(FileNotFoundError):
            self.editions.import_package(broken, digest(broken))
        self.assertEqual({path.name for path in self.editions.root.iterdir()},
                         {first.identity, second.identity})

    # [REQ:BOOK-P0-002] Repository-level evidence. Transport authorization is separate.
    def test_reopen_verified_artifacts_and_notes_by_edition(self) -> None:
        editable = self.package(EDITABLE, "editable")
        fixed = self.package(FIXED, "fixed")
        first = self.editions.import_package(editable, digest(editable))
        second = self.editions.import_package(fixed, digest(fixed))
        first_note = self.review().add(first.identity, 1, "intro", "Clarify the opener")
        second_note = self.review().add(second.identity, 2, None, "Check the colors")
        self.assertEqual(self.review().list(first.identity), [first_note])
        self.assertEqual(self.review().list(second.identity), [second_note])
        with self.assertRaises(ValueError):
            self.review().add(first.identity, 2, "intro", "Wrong page")
        with self.assertRaises(ValueError):
            self.review().add(second.identity, 3, None, "Outside the edition")
        with patch("book_studio.review.os.fsync", side_effect=OSError("write failure")):
            with self.assertRaises(OSError):
                self.review().add(second.identity, 1, None, "Interrupted")
        self.assertEqual(self.review().list(second.identity), [second_note])

        filename = "read-aloud-review.pdf"
        reopened = FileEditionRepository(self.editions.root)
        with reopened.open_artifact(second.identity, filename) as stream:
            self.assertEqual(stream.read(), b"fixed layout PDF fixture")
        (reopened.root / second.identity / filename).write_bytes(b"changed proof")
        with self.assertRaisesRegex(ValueError, "does not match"):
            with reopened.open_artifact(second.identity, filename):
                self.fail("changed proof bytes were exposed")
