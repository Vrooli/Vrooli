from __future__ import annotations

import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

import cv2

ENGINE = Path(__file__).resolve().parents[2] / "src/book_studio/engine"
sys.path.insert(0, str(ENGINE))
import cover_composer
from cover import barcode
from checks import profile


class _Lease:
    def check(self): pass
    def complete(self): return {"test": True}
    def close(self): pass


class _Admission:
    def __init__(self, *_args, **_kwargs): pass
    def acquire(self, *_args, **_kwargs): return _Lease()


class EAN13Tests(unittest.TestCase):
    def test_calculates_twelve_digit_input_and_rejects_a_bad_check_digit(self):
        self.assertEqual(barcode.ean13_digits("978030640615"), "9780306406157")
        self.assertEqual(barcode.ean13_digits("9780306406157"), "9780306406157")
        self.assertEqual(barcode.isbn_ean13("978030640615"), "9780306406157")
        with self.assertRaisesRegex(ValueError, "Bookland"):
            barcode.isbn_ean13("4006381333931")
        for invalid in ("9780306406158", "97803064061", "97803064061570", "97803064061x"):
            with self.subTest(invalid=invalid), self.assertRaises(ValueError):
                barcode.ean13_digits(invalid)

    def test_existing_cover_renderer_pdf_decodes_isbn_ean13(self):
        printer = profile("cover.wrap_geometry")
        self.assertIsNotNone(printer)
        with tempfile.TemporaryDirectory(prefix="book-studio-ean13-") as temporary:
            root = Path(temporary)
            interior_html = root / "interior.html"
            interior_pdf = root / "interior.pdf"
            pages = "".join('<article style="height:9in;break-after:page">fixture</article>' for _ in range(25))
            interior_html.write_text(f'<style>@page{{size:6in 9in;margin:0}}body{{margin:0}}</style>{pages}', encoding="utf-8")
            subprocess.run([
                "google-chrome", "--headless", "--no-sandbox", "--disable-gpu", "--disable-dev-shm-usage",
                "--no-pdf-header-footer", f"--user-data-dir={root / 'chrome-profile'}",
                f"--print-to-pdf={interior_pdf}", interior_html.as_uri(),
            ], check=True, capture_output=True, text=True)
            spec_path = root / "spec.json"
            spec_path.write_text("{}", encoding="utf-8")
            spec = {
                "title": "EAN validation fixture", "subtitle": "scanner proof", "isbn": "9780306406157",
                "cover_design": next(iter(cover_composer.cover_families().values())),
                "back_copy": {"lead": "EAN-13 scanner fixture.", "bullets": []},
                "interior_pdf": str(interior_pdf), "trim_width_in": 6, "trim_height_in": 9,
                "paper": "white",
            }
            output = root / "cover.pdf"
            with patch.object(cover_composer, "CliDiskAdmission", _Admission):
                self.assertEqual(cover_composer._build_one(spec_path, output, spec_override=spec), 0)
            receipt = json.loads(output.with_suffix(".receipt.json").read_text(encoding="utf-8"))
            subprocess.run(["pdftoppm", "-f", "1", "-l", "1", "-png", "-r", "300", str(output), str(root / "cover")], check=True, capture_output=True, text=True)
            image_path = root / "cover-1.png"
            image = cv2.imread(str(image_path))
            self.assertIsNotNone(image)
            barcode_box = receipt["barcode_safe_area"]
            trim = receipt["trim"]
            geometry = receipt["geometry"]
            bleed = float(geometry["bleed_in"])
            left = trim["width_in"] - barcode_box["inset_from_trim_and_spine_in"] - barcode_box["width_in"]
            top = trim["height_in"] - barcode_box["inset_from_trim_and_spine_in"] - barcode_box["height_in"]
            x, y = round((bleed + left) * 300), round((bleed + top) * 300)
            crop = image[y:y + round(barcode_box["height_in"] * 300), x:x + round(barcode_box["width_in"] * 300)]
            scan_image = cv2.resize(crop, None, fx=0.4, fy=0.4, interpolation=cv2.INTER_AREA)
            decoded, _points, _straight = cv2.barcode_BarcodeDetector().detectAndDecode(scan_image)
            self.assertEqual(decoded, spec["isbn"])
            print(f"ean13_cover_decoded={decoded}")


if __name__ == "__main__":
    unittest.main()
