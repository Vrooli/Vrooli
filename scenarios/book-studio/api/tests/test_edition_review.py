import io
import json
import hashlib
from pathlib import Path
from tempfile import TemporaryDirectory
from types import SimpleNamespace
import unittest
from unittest.mock import Mock, patch
from zipfile import ZipFile
from pypdf import PdfWriter

from book_studio import companions
from book_studio.build_revision import render_revision
from book_studio.editions import EDITABLE, FIXED, FIXED_PDF, FileEditionRepository, digest
from book_studio.intake_pdf import import_pdf
from book_studio.review import (
    FileNoteRepository,
    PublisherPacketBindingError,
    Reviews,
    download_publisher_packet,
    download_whole_book,
)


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

    def test_companion_requires_matching_pdf_and_unchanged_lesson(self) -> None:
        manifest = self.package(FIXED, "pair")
        identity = self.editions.import_package(manifest, digest(manifest)).identity
        html = self.root / "interactive.html"
        html.write_bytes(b"<p>Choose</p>")
        root = self.editions.root
        self.assertFalse(companions.available(root, identity))
        with self.assertRaisesRegex(ValueError, "PDF does not match"):
            companions.register(root, identity, manifest, html)
        companions.register(root, identity, manifest.parent / "read-aloud-review.pdf", html)
        self.assertTrue(companions.available(root, identity))
        companions.download(self.editions, identity, self.root / "copy")
        self.assertEqual((self.root / "copy").read_bytes(), html.read_bytes())
        next((root / ".companions" / identity).glob("*.html")).write_bytes(b"changed")
        with self.assertRaisesRegex(ValueError, "checksum"):
            companions.download(self.editions, identity, self.root / "bad")
        self.assertFalse((self.root / "bad").exists())

    def test_pdf_only_intake_creates_physical_page_anchors_without_panel_ids(self) -> None:
        writer = PdfWriter()
        writer.add_blank_page(width=612, height=792)
        writer.add_blank_page(width=612, height=792)
        stream = io.BytesIO()
        writer.write(stream)
        raw = stream.getvalue()
        sha256 = hashlib.sha256(raw).hexdigest()
        receipt = import_pdf(raw, sha256, self.editions.root)
        edition = self.editions.get(receipt["edition_id"])

        self.assertEqual(FIXED_PDF, json.loads((self.editions.root / edition.identity / ".edition.json").read_text())["schema"])
        self.assertEqual((1, 2), edition.pages)
        self.assertEqual({}, edition.panels)
        self.assertEqual([1, 2], [anchor["page"] for anchor in self.review().anchors(edition.identity)])
        self.assertTrue(all(not anchor["blocks"] for anchor in self.review().anchors(edition.identity)))
        with self.editions.open_artifact(edition.identity, edition.proof_files[0]) as stored:
            self.assertEqual(raw, stored.read())
        with self.assertRaisesRegex(ValueError, "SHA-256 mismatch"):
            import_pdf(raw, "0" * 64, self.editions.root)

    def test_preflight_saves_idempotent_machine_notes_on_page_anchors(self) -> None:
        manifest = self.package(FIXED, "preflight")
        pdf = manifest.parent / "read-aloud-review.pdf"
        writer = PdfWriter()
        writer.add_blank_page(width=612, height=792)
        writer.add_blank_page(width=612, height=792)
        with pdf.open("wb") as stream:
            writer.write(stream)
        document = json.loads(manifest.read_text())
        document["files_sha256"][pdf.name] = digest(pdf)
        manifest.write_text(json.dumps(document), encoding="utf-8")
        edition = self.editions.import_package(manifest, digest(manifest))
        reviews = self.review()

        with patch("book_studio.engine.checks.image_bounds.inspect_pdf_images", return_value={"placements": []}):
            first = reviews.preflight(edition.identity)
            second = reviews.preflight(edition.identity)

        self.assertTrue(any("No bleed" in row["text"] for row in first["findings"]))
        self.assertTrue(any("Fallback fonts:" in row["text"] for row in first["findings"]))
        self.assertTrue(any("Art area share:" in row["text"] for row in first["findings"]))
        self.assertEqual(5, len(first["saved"]))
        self.assertEqual([], second["saved"])
        self.assertTrue(all(note.kind == "machine" and note.page in (1, 2)
                            for note in reviews.list(edition.identity)))

    def test_whole_book_prepends_retained_cover_and_falls_back_to_interior(self) -> None:
        from pypdf import PdfReader

        manifest = self.package(EDITABLE, "whole-book")
        directory = manifest.parent

        def write_pdf(path: Path, pages: int, width: float = 612) -> None:
            writer = PdfWriter()
            for _ in range(pages):
                writer.add_blank_page(width=width, height=792)
            with path.open("wb") as stream:
                writer.write(stream)

        write_pdf(directory / "interior.pdf", 2)
        data = json.loads(manifest.read_text())
        data["files"]["interior.pdf"] = digest(directory / "interior.pdf")
        manifest.write_text(json.dumps(data), encoding="utf-8")
        edition = self.editions.import_package(manifest, digest(manifest))
        destination = directory / "whole-fallback.pdf"
        result = download_whole_book(self.editions, edition, destination)
        self.assertFalse(result["cover_included"])
        self.assertEqual(len(PdfReader(destination).pages), 2)

        package = self.package(EDITABLE, "whole-book-cover")
        directory = package.parent
        write_pdf(directory / "interior.pdf", 2)
        (directory / "covers").mkdir()
        write_pdf(directory / "covers" / "v1-cover.pdf", 1, width=1247)
        data = json.loads(package.read_text())
        data["files"]["interior.pdf"] = digest(directory / "interior.pdf")
        data["files"]["covers/v1-cover.pdf"] = digest(directory / "covers" / "v1-cover.pdf")
        package.write_text(json.dumps(data), encoding="utf-8")
        edition = self.editions.import_package(package, digest(package))
        destination = directory / "whole-cover.pdf"
        result = download_whole_book(self.editions, edition, destination)
        self.assertTrue(result["cover_included"])
        self.assertEqual(result["cover"], "covers/v1-cover.pdf")
        pages = PdfReader(destination).pages
        self.assertEqual(len(pages), 3)
        self.assertAlmostEqual(float(pages[0].mediabox.width), 1247.0)
        self.assertAlmostEqual(float(pages[1].mediabox.width), 612.0)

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
    def test_render_revision_runs_the_single_in_process_chain(self) -> None:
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
                with patch("book_studio.build_revision.render_draft") as render, \
                        patch("book_studio.build_revision.export_revision") as export, \
                        patch("book_studio.build_revision.intake_revision") as intake:
                    export.return_value = self.root / "package"
                    render_revision(b"{}", editions, base, renderer, epubcheck, "0.9.3")
                render.assert_called_once()
                export.assert_called_once()
                intake.assert_called_once_with(b"{}", self.root / "package", editions.root, renderer, "0.9.3")
                options = export.call_args.kwargs
                self.assertEqual(options["epub_chapters"], digital.get("spine_documents", 0) > 1)
                self.assertEqual(options["epub_section_starts"], tuple(digital.get("section_starts", [])))
                for setting, flag in options.items():
                    if setting in ("epub_scalable_form_labels", "epub_scalable_prompt_labels"):
                        source_setting = setting.removeprefix("epub_")
                        self.assertEqual(flag, source_setting in enabled)

    def test_revision_build_has_one_scenario_module_and_no_script_hops(self) -> None:
        source_root = Path(__file__).parents[1] / "src" / "book_studio"
        legacy_chain = ("render_draft.py", "build_revision.py", "intake_revision.py",
                        "renderer_adapter.py", "export_revision.py")
        self.assertEqual(len(legacy_chain), 5)
        chain_modules = legacy_chain
        present = [name for name in chain_modules if (source_root / name).is_file()]
        self.assertEqual(present, ["build_revision.py"])
        source = (source_root / "build_revision.py").read_text(encoding="utf-8")
        self.assertNotIn("subprocess.run", source)
        self.assertNotIn("import subprocess", source)
        self.assertNotIn("PACKAGE", source)
        self.assertNotIn("book_studio.render_draft", source)
        self.assertNotIn("export_revision.py", source)

    def test_export_calls_scenario_packager_in_process_and_preserves_html(self) -> None:
        from book_studio.build_revision import digest, export_revision

        revision = self.root / "preview" / "0.9.3"
        output = self.root / "proofs"
        revision.mkdir(parents=True)
        files = {
            "source.json": b"{}", "trim.json": b"{}", "customization.json": b"{}",
            "interior.html": b"<html><body>proof</body></html>",
        }
        for name, content in files.items():
            (revision / name).write_bytes(content)
        manifest = {"version": "0.9.3", "files": {name: digest(content) for name, content in files.items()}}
        (revision / "manifest.json").write_text(json.dumps(manifest), encoding="utf-8")

        def package(argv, *, stdout, stderr):
            root = Path(argv[argv.index("--root") + 1])
            package_dir = root / "example-book" / "0.9.3" / "trade"
            package_dir.mkdir(parents=True)
            exported = {"interior.html": files["interior.html"],
                        "interior.pdf": b"pdf", "interior.epub": b"epub"}
            for name, content in exported.items():
                (package_dir / name).write_bytes(content)
            proof = {"files": {name: {"sha256": digest(content)}
                               for name, content in exported.items()}}
            (package_dir / "manifest.json").write_text(json.dumps(proof), encoding="utf-8")
            stdout.write(str(package_dir))
            return 0

        with patch("book_studio.build_revision.verified_layout", return_value={"layout": "default"}), \
                patch("book_studio.build_revision._engine_module", return_value=SimpleNamespace(main=package)) as engine:
            result = export_revision(revision, output, "0.9.3", "trade")

        self.assertEqual((result / "interior.html").read_bytes(), files["interior.html"])
        self.assertEqual((result / "interior.pdf").read_bytes(), b"pdf")
        engine.assert_called_once_with("package_book")
