import json
import sys
from pathlib import Path
import unittest
from tempfile import TemporaryDirectory
from io import StringIO
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[2] / "src" / "book_studio" / "engine"
sys.path.insert(0, str(Path(__file__).resolve().parent))
sys.path.insert(0, str(ROOT))
from checks.fonts import inspect_pdf_fonts
from fixture_builders import build_fallback_font_pdf
import package_book


class _TestAdmission:
    """Keep this font-pipeline test local; capacity admission has its own tests."""

    initial_receipt = {"id": "synthetic-font-test", "owner_id": "test", "job_id": "test", "filesystems": []}
    _closed = False

    def __init__(self, _cli):
        pass

    def acquire(self, _paths):
        return self

    def check(self):
        pass

    def extend(self, _paths):
        raise AssertionError("small synthetic PDF must fit the test lease")

    def complete(self):
        self._closed = True
        return self.initial_receipt

    def close(self):
        pass


class PdfFontTests(unittest.TestCase):
    def test_seeded_fallback_pdf_fails_with_requested_and_embedded_families(self):
        with TemporaryDirectory() as temp:
            fallback_pdf = build_fallback_font_pdf(Path(temp) / "fallback.pdf")
            with self.assertRaisesRegex(
                ValueError,
                r"book_pdf_font_family_mismatch: requested registry families Literata; "
                r"embedded PDF families .*LiberationSans",
            ):
                inspect_pdf_fonts(fallback_pdf, ["Literata"])

    def test_package_book_embeds_the_requested_registry_families(self):
        with TemporaryDirectory() as temp:
            root = Path(temp)
            source_path = root / "synthetic-source.json"
            customization_path = root / "synthetic-customization.json"
            output_root = root / "packages"
            source_path.write_text(json.dumps({
                "schema_version": 1,
                "title": "Synthetic Font Proof",
                "subtitle": "Temporary test source",
                "reader_promise": "A short book used only to verify embedded font identity.",
                "language": "en",
                "trim": {"width_in": 6, "height_in": 9, "margin_in": 0.55},
                "provenance": {"content_origin": "test-generated synthetic text", "generated_with_ai": False, "external_assets": []},
                "chapters": [
                    {"title": "Closing Chapter" if index == 25 else f"Synthetic Chapter {index:02d}", "sections": [{"type": "paragraph", "text": f"Synthetic paragraph {index} supplies ordinary text to check that this PDF embeds the requested book body family from the shared registry. It also fills a single planned chapter page without using retained edition content."}]} for index in range(1, 26)
                ],
                "print": {"pagination": {"content_pages": 28, "method": "pod"}},
            }), encoding="utf-8")
            customization_path.write_text(json.dumps({
                "schema_version": 1,
                "id": "synthetic-font-proof",
                "revision": 1,
                "style": {"reading_level": "adult-trade", "accent": "#49637a", "paper": "#ffffff", "design_id": "default", "ornament": "plain", "ink_mode": "standard"},
                "cover": {"family": "synthetic", "composition": "synthetic", "palette": {}, "type_pairing": {"display": "Archivo", "body": "Literata"}, "grid": {}, "art_asset": None, "variants": {}},
            }), encoding="utf-8")
            stdout, stderr = StringIO(), StringIO()
            with patch.object(package_book, "CliDiskAdmission", _TestAdmission):
                result = package_book.main([
                    str(source_path), "--version", "0.0.1-test", "--root", str(output_root),
                    "--format", "trade", "--customization", str(customization_path), "--print-pdf",
                ], stdout=stdout, stderr=stderr)
            self.assertEqual(result, 0, stderr.getvalue())
            completion = json.loads(stdout.getvalue())
            package_path = Path(completion["package"])
            manifest = json.loads((package_path / "manifest.json").read_text(encoding="utf-8"))
            pdf_path = package_path / "interior.pdf"
            embedded = inspect_pdf_fonts(pdf_path, ["Archivo", "Literata"])
            self.assertEqual(embedded["requested_registry_families"], ["Archivo", "Literata"])
            names = embedded["embedded_pdf_families"]
            self.assertTrue(any("Archivo" in name for name in names), names)
            self.assertTrue(any("Literata" in name for name in names), names)
            package_fonts = manifest["toolchain"]["pdf"]["preflight"]["font_embedding"]
            self.assertEqual(package_fonts, embedded)
            self.assertEqual(manifest["toolchain"]["pdf"]["preflight"]["pages"], 28)
            self.assertEqual(completion["disk_admission_completion"]["id"], "synthetic-font-test")
            self.assertEqual(completion["disk_admission_receipt_delivery"]["status"], "retained")


if __name__ == "__main__":
    unittest.main()
