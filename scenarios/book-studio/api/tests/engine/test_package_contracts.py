import hashlib
import json
from pathlib import Path
import sys
import tempfile
import unittest

from pypdf import PdfReader, PdfWriter
from pypdf.generic import DecodedStreamObject, DictionaryObject, NameObject

ROOT = Path(__file__).resolve().parents[2] / "src/book_studio/engine"
sys.path.insert(0, str(ROOT))
from build_interior import assert_paged_contract, validate_trim_override
from package_book import detect_blank_pages, freeze_pdf_metadata


class PackageContractTests(unittest.TestCase):
    def test_studio_trim_override_is_validated_and_rejected_when_incomplete(self):
        trim = json.loads((ROOT / "tests/fixtures/trim-studio.json").read_text())
        self.assertEqual(validate_trim_override(trim)["body_pt"], 11.0)
        with self.assertRaisesRegex(ValueError, "exactly"):
            validate_trim_override({**trim, "trim_id": "trade"})
        with self.assertRaisesRegex(ValueError, "printable area"):
            validate_trim_override({**trim, "margin_in": 3.0})

    def test_pdf_metadata_freeze_produces_identical_bytes_for_different_build_times(self):
        with tempfile.TemporaryDirectory() as temp:
            base = Path(temp)
            inputs = []
            for index, timestamp in enumerate(("D:20261124183027Z", "D:20261124183038Z")):
                writer = PdfWriter()
                writer.add_blank_page(width=432, height=648)
                writer.add_metadata({"/Title": "fixture", "/CreationDate": timestamp, "/ModDate": timestamp})
                path = base / f"input-{index}.pdf"
                with path.open("wb") as output:
                    writer.write(output)
                inputs.append(path)
            for path in inputs:
                freeze_pdf_metadata(path)
            self.assertEqual(hashlib.sha256(inputs[0].read_bytes()).hexdigest(), hashlib.sha256(inputs[1].read_bytes()).hexdigest())
            metadata = PdfReader(str(inputs[0])).metadata
            self.assertEqual(metadata["/CreationDate"], "D:20000101000000Z")
            self.assertEqual(metadata["/ModDate"], "D:20000101000000Z")

    def test_pdf_blank_page_detector_finds_clipped_writing_line_fragment(self):
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp) / "clipped-line.pdf"
            writer = PdfWriter()
            page = writer.add_blank_page(width=432, height=648)
            stream = DecodedStreamObject()
            stream.set_data(b"q\n10000 10000 40 1 re\nf\nQ\n")
            page[NameObject("/Contents")] = stream
            with path.open("wb") as output:
                writer.write(output)
            self.assertEqual(detect_blank_pages(path), [1])

    def test_pdf_blank_page_detector_accepts_a_valid_text_page(self):
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp) / "valid.pdf"
            writer = PdfWriter()
            page = writer.add_blank_page(width=432, height=648)
            font = DictionaryObject({
                NameObject("/Type"): NameObject("/Font"),
                NameObject("/Subtype"): NameObject("/Type1"),
                NameObject("/BaseFont"): NameObject("/Helvetica"),
            })
            page[NameObject("/Resources")] = DictionaryObject({
                NameObject("/Font"): DictionaryObject({NameObject("/F1"): font})
            })
            stream = DecodedStreamObject()
            stream.set_data(b"BT /F1 12 Tf 20 20 Td (Valid page content) Tj ET")
            page[NameObject("/Contents")] = stream
            with path.open("wb") as output:
                writer.write(output)
            self.assertEqual(detect_blank_pages(path), [])

    def test_page_contract_requires_atomic_semantic_sections(self):
        document = '<article class="page"><section class="prompt">Question</section></article>'
        safe_css = ".page { break-after: page; page-break-inside: avoid; break-inside: avoid-page; } .page section, .page figure { page-break-inside: avoid; break-inside: avoid-page; }"
        self.assertEqual(assert_paged_contract(document, safe_css)["nested_pages"], 0)
        with self.assertRaisesRegex(ValueError, "semantic page must stay together"):
            assert_paged_contract(document, ".page { break-after: page; }")


if __name__ == "__main__":
    unittest.main()
