import json
from pathlib import Path
import sys
import unittest
from tempfile import TemporaryDirectory

from pypdf import PdfWriter

ROOT = Path(__file__).resolve().parents[2] / "src/book_studio/engine"
sys.path.insert(0, str(ROOT))
from pdf_image_bounds import inspect_pdf_images
from fixture_builders import build_image_bounds_fixtures


class PDFImageBoundsTests(unittest.TestCase):
    def test_direct_and_nested_raster_art_stay_inside_and_escape_fails_closed(self):
        with TemporaryDirectory() as temp:
            fixture_root = build_image_bounds_fixtures(Path(temp))
            receipt = json.loads((fixture_root / "receipt.json").read_text())
            for name in ("within", "nested"):
                with self.subTest(fixture=name):
                    result = inspect_pdf_images(fixture_root / f"{name}.pdf")
                    self.assertEqual(result["image_xobjects_checked"], 1)
                    self.assertEqual(result["out_of_bounds"], 0)
                    self.assertFalse(result["placements"][0]["out_of_bounds"])
                    self.assertEqual(result["placements"][0]["pixel_size"], [120, 80])
                    self.assertEqual(result["placements"][0]["effective_dpi"], 96.0)
            form = inspect_pdf_images(fixture_root / "form-within.pdf")
            self.assertEqual(form["image_xobjects_checked"], 1)
            self.assertEqual(form["placements"][0]["bbox_pt"], [100.0, 200.0, 300.0, 400.0])
            self.assertEqual(form["placements"][0]["pixel_size"], [1, 1])
            self.assertEqual(form["placements"][0]["effective_dpi"], 0.36)
            for name in ("escape", "form-escape"):
                with self.subTest(fixture=name), self.assertRaisesRegex(ValueError, "raster images extend beyond trim page bounds"):
                    inspect_pdf_images(fixture_root / f"{name}.pdf")
            self.assertEqual(receipt["status"], "image-bounds-gate-proved")

    def test_vector_only_pdf_has_zero_raster_placements(self):
        import tempfile

        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp) / "vector-only.pdf"
            writer = PdfWriter()
            writer.add_blank_page(width=432, height=648)
            with path.open("wb") as output:
                writer.write(output)
            result = inspect_pdf_images(path)
        self.assertEqual(result["image_xobjects_checked"], 0)
        self.assertEqual(result["out_of_bounds"], 0)


if __name__ == "__main__":
    unittest.main()
