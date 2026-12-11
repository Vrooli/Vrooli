import io
import json
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import Mock, patch
from zipfile import ZipFile

from book_studio.build_revision import render_revision
from book_studio.editions import EDITABLE, FIXED, FileEditionRepository, digest
from book_studio.review import FileNoteRepository, PublisherPacketBindingError, Reviews, download_publisher_packet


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

    def test_publisher_packet_rejects_incomplete_sample_and_orphan_cover_receipts(self) -> None:
        for present, missing in (
            ("reader-sample.pdf", "reader-sample-receipt.json"),
            ("reader-sample-receipt.json", "reader-sample.pdf"),
            ("press-cover-receipt.json", "press-cover.pdf"),
        ):
            with self.subTest(present=present):
                manifest = self.package(EDITABLE, present)
                data = json.loads(manifest.read_text())
                path = manifest.parent / present
                path.write_bytes(b"optional artifact fixture")
                data["files"][present] = digest(path)
                manifest.write_text(json.dumps(data))
                edition = self.editions.import_package(manifest, digest(manifest))
                destination = manifest.parent / "publisher.zip"
                with self.assertRaises(ValueError) as error:
                    download_publisher_packet(self.editions, edition, destination)
                self.assertEqual(str(error.exception), f"{present} requires {missing}")
                self.assertFalse(destination.exists())

    def test_publisher_packet_reports_malformed_receipts_as_binding_conflicts(self) -> None:
        for fixture, name, contents in (
            ("invalid-json", "press-cover.pdf", b"{"),
            ("invalid-utf8", "reader-sample.pdf", b"\xff"),
            ("utf16-json", "reader-sample.pdf", "{}".encode("utf-16")),
        ):
            with self.subTest(fixture=fixture):
                manifest = self.package(EDITABLE, fixture)
                data = json.loads(manifest.read_text())
                receipt = name.removesuffix(".pdf") + "-receipt.json"
                for filename, payload in ((name, b"optional artifact fixture"), (receipt, contents)):
                    path = manifest.parent / filename
                    path.write_bytes(payload)
                    data["files"][filename] = digest(path)
                manifest.write_text(json.dumps(data))
                edition = self.editions.import_package(manifest, digest(manifest))
                destination = manifest.parent / "publisher.zip"
                with self.assertRaisesRegex(PublisherPacketBindingError, "is not valid JSON"):
                    download_publisher_packet(self.editions, edition, destination)
                self.assertFalse(destination.exists())

    def test_publisher_packet_preserves_unbound_cover_as_separate_review_proof(self) -> None:
        manifest = self.package(EDITABLE, "standalone-cover")
        data = json.loads(manifest.read_text())
        for name in ("press-cover.pdf", "publisher.epub", "publisher-listing.md", "publisher-epubcheck.txt"):
            path = manifest.parent / name
            path.write_bytes(b"review artifact fixture")
            data["files"][name] = digest(path)
        manifest.write_text(json.dumps(data))
        edition = self.editions.import_package(manifest, digest(manifest))
        destination = manifest.parent / "publisher.zip"
        download_publisher_packet(self.editions, edition, destination)
        with ZipFile(destination) as packet:
            self.assertEqual(set(packet.namelist()), {
                "print-interior.pdf", "publisher.epub", "listing-draft.md", "epubcheck.txt", "manifest.json",
            })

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

    # [REQ:BOOK-P1-001] A rebuild preserves the selected native export settings.
    def test_render_revision_preserves_recorded_epub_options(self) -> None:
        options = {
            "scalable_form_labels": "--epub-scalable-form-labels",
            "scalable_prompt_labels": "--epub-scalable-prompt-labels",
        }
        profiles = (
            ({}, set()),
            ({"spine_documents": 1}, set()),
            ({"spine_documents": 22, "scalable_form_labels": True}, {"scalable_form_labels"}),
            ({"spine_documents": 34, "scalable_prompt_labels": True}, {"scalable_prompt_labels"}),
            ({"spine_documents": 2, **dict.fromkeys(options, True)}, set(options)),
            ({"spine_documents": 24, "section_starts": ["form-13-5", "form-15-5"]}, set()),
        )
        for digital, enabled in profiles:
            with self.subTest(digital=digital):
                manifest = {"format": "trade", "digital": digital}
                editions = Mock(root=self.editions.root)
                editions.open_artifact.return_value = io.StringIO(json.dumps(manifest))
                base = Mock(identity="retained-base", label="example-book")
                renderer = self.root / "renderer"
                epubcheck = self.root / "epubcheck.jar"
                with patch("book_studio.build_revision.subprocess.run") as run, \
                        patch("book_studio.build_revision.intake_revision"):
                    render_revision(b"{}", editions, base, renderer, epubcheck, "0.9.3")
                self.assertEqual(run.call_count, 2)
                export = run.call_args_list[1].args[0]
                self.assertEqual(export[1], str(renderer / "export_revision.py"))
                self.assertEqual("--epub-chapters" in export, digital.get("spine_documents", 0) > 1)
                anchors = [export[index + 1] for index, value in enumerate(export)
                           if value == "--epub-section-start"]
                self.assertEqual(anchors, digital.get("section_starts", []))
                for setting, flag in options.items():
                    self.assertEqual(flag in export, setting in enabled)
