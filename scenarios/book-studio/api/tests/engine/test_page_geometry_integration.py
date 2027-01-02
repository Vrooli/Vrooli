import base64
import io
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

from PIL import Image
from pypdf import PdfReader, PdfWriter
from pypdf.generic import RectangleObject

ENGINE = Path(__file__).resolve().parents[2] / "src/book_studio/engine"
sys.path.insert(0, str(ENGINE))
from package_book import inspect_pdf, page_geometry_plan
from layout import resolve_layout_request


class PageGeometryIntegrationTests(unittest.TestCase):
    profile_id = "kdp-paperback-us"
    trim = {"profile_id": profile_id, "width_in": 5, "height_in": 8, "margin_in": 0.55}
    pagination = {"method": "pod", "content_pages": 24}
    data = {"chapters": [{"sections": [{"placement": "full"}]}]}

    def make_pdf(self, path: Path) -> None:
        image = Image.new("RGB", (600, 600), "navy")
        encoded = io.BytesIO()
        image.save(encoded, format="PNG")
        image_data = base64.b64encode(encoded.getvalue()).decode("ascii")
        pages = []
        for page in range(24):
            words = "Book title and substantial readable interior content for page testing."
            if page == 0:
                words = "Geometry Integration Book " + words
            if page == 23:
                words += " Final Chapter"
            pages.append(
                f'<article class="page"><p>{words}</p>'
                f'<img src="data:image/png;base64,{image_data}" alt="" /></article>'
            )
        html = """<!doctype html><meta charset="utf-8"><style>
@page { size: 5in 8in; margin: .55in; }
* { box-sizing: border-box; }
body { margin: 0; font: 10pt Arial, sans-serif; }
.page { min-height: 6in; position: relative; break-after: page; }
.page:last-child { break-after: auto; }
.page img { position: absolute; right: .1in; top: 4in; width: 1in; height: 1in; }
</style>""" + "\n".join(pages)
        html_path = path.with_suffix(".html")
        html_path.write_text(html, encoding="utf-8")
        temp = path.parent / "chrome-tmp"
        temp.mkdir(exist_ok=True)
        env = os.environ.copy()
        env.update({"TMPDIR": str(temp), "XDG_CACHE_HOME": str(path.parent / ".cache")})
        subprocess.run([
            "google-chrome", "--headless", "--no-sandbox", "--disable-gpu", "--disable-dev-shm-usage",
            "--no-pdf-header-footer", f"--user-data-dir={path.parent / '.profile'}",
            f"--print-to-pdf={path}", html_path.as_uri(),
        ], check=True, capture_output=True, text=True, env=env)

    def seed_trim_box_mismatch(self, path: Path) -> None:
        reader = PdfReader(str(path))
        reader.pages[0].trimbox = RectangleObject([0, 0, 359, 576])
        writer = PdfWriter()
        writer.append_pages_from_reader(reader)
        temporary = path.with_suffix(".seeded.pdf")
        with temporary.open("wb") as output:
            writer.write(output)
        temporary.replace(path)

    def inspect(self, path: Path, plan: dict | None) -> dict:
        return inspect_pdf(path, self.trim, "Geometry Integration Book", "Final Chapter",
                           min_image_dpi=300, page_geometry_plan=plan)

    def test_clean_package_preflight_records_extracted_geometry(self):
        resolved = resolve_layout_request(self.profile_id, self.pagination)
        plan = page_geometry_plan(self.trim, resolved, self.data)
        with tempfile.TemporaryDirectory() as directory:
            pdf = Path(directory) / "interior.pdf"
            self.make_pdf(pdf)
            receipt = self.inspect(pdf, plan)
        geometry = receipt["page_geometry"]
        self.assertEqual(geometry["pages_checked"], 24)
        self.assertGreater(geometry["text_boxes_checked"], 0)
        self.assertEqual(geometry["raster_boxes_checked"], 24)
        self.assertEqual(geometry["profile"], self.profile_id)
        self.assertEqual(geometry["bleed_mode"], "no-bleed")
        self.assertEqual(geometry["verified_page_boxes_pt"]["trim"], [0.0, 0.0, 360.0, 576.0])
        self.assertIn("safe_gutter_plan", geometry["pagination"])

    def test_seeded_trim_box_mismatch_fails_before_preflight_receipt(self):
        resolved = resolve_layout_request(self.profile_id, self.pagination)
        plan = page_geometry_plan(self.trim, resolved, self.data)
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            pdf = root / "interior.pdf"
            self.make_pdf(pdf)
            self.seed_trim_box_mismatch(pdf)
            with self.assertRaisesRegex(ValueError, "trim box differs from spec"):
                self.inspect(pdf, plan)
            self.assertFalse((root / "manifest.json").exists())

    def test_missing_plan_fails_closed_before_pdf_receipt(self):
        with self.assertRaisesRegex(ValueError, "resolved pagination plan"):
            page_geometry_plan(self.trim, None, self.data)
        with tempfile.TemporaryDirectory() as directory:
            pdf = Path(directory) / "interior.pdf"
            with self.assertRaisesRegex(ValueError, "page geometry requires a resolved pagination plan"):
                self.inspect(pdf, None)
            self.assertFalse((Path(directory) / "manifest.json").exists())


if __name__ == "__main__":
    unittest.main()
