from __future__ import annotations

import copy
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import unittest
import sys
import xml.etree.ElementTree as ET

from book_studio.engine.source.picture_book import compile_picture_book, load_catalogs, render_picture_book_html


ENGINE = Path(__file__).resolve().parents[1] / "src/book_studio/engine"
SOURCE_FILE = ENGINE / "source/a-place-out-of-the-rain.json"
RAIN_SHA256 = "9c62651209df0dc372aba8f5a7ad30cd63a55eec0163d0040b10042d31c7b37a"
STORE = Path(os.environ.get(
    "BOOK_STUDIO_EDITION_STORE",
    Path.home() / ".vrooli/data/vrooli/book-studio/editions",
)).expanduser()
RAIN_PDF = STORE / (
    "bk-24-pinned-artifacts/topic/runs/direct-maturation/portfolio-review/"
    "2026-12-01/books/a-place-out-of-the-rain/complete-book.pdf"
)


def _text(value: str) -> str:
    return " ".join(value.split())


@unittest.skipUnless(RAIN_PDF.is_file(), "requires the retained Rain proving-ground PDF")
class PictureBookSourceTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        cls.source = json.loads(SOURCE_FILE.read_text(encoding="utf-8"))
        cls.plans, cls.layouts = load_catalogs()
        cls.compiled = compile_picture_book(cls.source, cls.plans, cls.layouts)

    def test_rain_compiles_to_a_reproducible_32_page_dummy(self) -> None:
        compiled_again = compile_picture_book(self.source, self.plans, self.layouts)
        self.assertEqual(self.compiled, compiled_again)
        self.assertEqual(self.compiled["page_count"], 32)
        self.assertEqual(self.compiled["spread_count"], 14)
        self.assertGreaterEqual(self.compiled["distinct_layout_count"], 3)
        layout_ids = [spread["layout_id"] for spread in self.compiled["spreads"]]
        self.assertTrue(all(left != right for left, right in zip(layout_ids, layout_ids[1:])))
        art_spreads = [spread for spread in self.compiled["spreads"] if spread["art_reference"]]
        self.assertEqual(len(art_spreads), 14)
        self.assertTrue(all(spread["art_area_fraction"] >= 0.5 for spread in art_spreads))

    def test_invalid_adjacency_and_art_coverage_fail_closed(self) -> None:
        repeated = copy.deepcopy(self.source)
        repeated["spreads"][1]["layout_id"] = repeated["spreads"][0]["layout_id"]
        with self.assertRaisesRegex(ValueError, "picture_book_adjacent_layout_repeat"):
            compile_picture_book(repeated, self.plans, self.layouts)

        missing_art = copy.deepcopy(self.source)
        missing_art["spreads"][0]["art_reference"] = None
        with self.assertRaisesRegex(ValueError, "picture_book_art_reference_missing"):
            compile_picture_book(missing_art, self.plans, self.layouts)

        missing_file = copy.deepcopy(self.source)
        missing_file["spreads"][0]["art_reference"]["path"] = "source/art/does-not-exist.png"
        with self.assertRaisesRegex(ValueError, "picture_book_art_reference_missing"):
            compile_picture_book(missing_file, self.plans, self.layouts)

        invalid_art = copy.deepcopy(self.source)
        invalid_art["spreads"][0]["art_reference"]["sha256"] = "0" * 64
        with self.assertRaisesRegex(ValueError, "picture_book_art_reference_invalid"):
            compile_picture_book(invalid_art, self.plans, self.layouts)

        insufficient = copy.deepcopy(self.layouts)
        next(row for row in insufficient["layouts"] if row["id"] == "art-left-text-right")["art_area_fraction"] = 0.49
        with self.assertRaisesRegex(ValueError, "picture_book_art_coverage_invalid"):
            compile_picture_book(self.source, self.plans, insufficient)

    def test_rain_copy_and_art_refs_resolve_to_the_hash_pinned_proof(self) -> None:
        data = RAIN_PDF.read_bytes()
        self.assertEqual(hashlib.sha256(data).hexdigest(), self.source["review_pdf_sha256"])
        self.assertEqual(self.source["review_pdf_sha256"], RAIN_SHA256)

        for spread in self.source["spreads"]:
            with self.subTest(spread=spread["id"]):
                art = spread["art_reference"]
                asset = ENGINE / art["path"]
                self.assertTrue(asset.is_relative_to(ENGINE.resolve()))
                self.assertTrue(asset.is_file())
                self.assertEqual(hashlib.sha256(asset.read_bytes()).hexdigest(), art["sha256"])
                self.assertTrue(art["source_manifest_sha256"])
                self.assertTrue(art["origin"] and art["rights"] and art["model"] and art["prompt"])
                text_page = spread["review_text_page_number"]
                extracted = subprocess.run(
                    ["pdftotext", "-f", str(text_page), "-l", str(text_page), "-layout", str(RAIN_PDF), "-"],
                    check=True, capture_output=True, text=True,
                ).stdout
                self.assertIn(_text(spread["copy"]), _text(extracted))

    def test_production_renderer_builds_32_pages_with_art_on_every_spread(self) -> None:
        retained_before = hashlib.sha256(RAIN_PDF.read_bytes()).hexdigest()
        document, compiled = render_picture_book_html(self.source)
        for index, spread in enumerate(compiled["spreads"], start=1):
            layout_class = f'layout-{spread["layout_id"]}'
            for chapter_number in (index * 2 - 1, index * 2):
                self.assertIn(f'class="page chapter {layout_class}" id="chapter-{chapter_number}"', document)
        self.assertEqual(document.count('class="page chapter layout-'), 28)
        with tempfile.TemporaryDirectory(prefix="book-studio-rain-") as directory:
            staging = Path(directory)
            for spread in self.source["spreads"]:
                art = spread["art_reference"]
                target = staging / art["path"]
                target.parent.mkdir(parents=True, exist_ok=True)
                shutil.copyfile(ENGINE / art["path"], target)
            html_path = staging / "interior.html"
            pdf_path = staging / "interior.pdf"
            html_path.write_text(document, encoding="utf-8")
            chrome_tmp = staging / "chrome-tmp"
            chrome_tmp.mkdir()
            env = os.environ.copy()
            env.update({"TMPDIR": str(chrome_tmp), "XDG_CACHE_HOME": str(staging / ".cache"), "FONTCONFIG_CACHE": str(staging / ".font-cache")})
            subprocess.run([
                "google-chrome", "--headless", "--no-sandbox", "--disable-gpu", "--disable-dev-shm-usage",
                "--disable-application-cache", "--disable-extensions", "--disable-background-networking",
                "--disable-default-apps", "--disable-sync", "--disable-component-update", "--no-first-run",
                "--disable-crash-reporter", "--disk-cache-size=1", "--media-cache-size=1", "--no-pdf-header-footer",
                f"--user-data-dir={staging / '.chrome-profile'}", f"--disk-cache-dir={staging / '.chrome-cache'}",
                f"--print-to-pdf={pdf_path}", html_path.as_uri(),
            ], check=True, capture_output=True, text=True, env=env)

            info = subprocess.run(["pdfinfo", "-box", str(pdf_path)], check=True, capture_output=True, text=True).stdout
            self.assertRegex(info, r"(?m)^Pages:\s+32\s*$")
            self.assertRegex(info, r"(?m)^Page size:\s+360(?:\.0+)? x 360(?:\.0+)? pts\s*$")
            image_listing = subprocess.run(["pdfimages", "-list", str(pdf_path)], check=True, capture_output=True, text=True).stdout
            image_rows = []
            for line in image_listing.splitlines():
                columns = line.split()
                if len(columns) >= 14 and columns[2] == "image":
                    image_rows.append((int(columns[0]), int(columns[3]), int(columns[4]), float(columns[12]), float(columns[13])))
            self.assertEqual([row[0] for row in image_rows], [3 + 2 * index for index in range(14)])
            image_pages = set()
            for page, width_px, height_px, x_ppi, y_ppi in image_rows:
                # Each spread is two 594-pt square pages. Image bounds are measured
                # from embedded raster dimensions and the PDF's effective DPI.
                image_area_pts = (width_px / x_ppi * 72) * (height_px / y_ppi * 72)
                spread_area_pts = 2 * 360 * 360
                self.assertGreaterEqual(image_area_pts / spread_area_pts, 0.5)
                self.assertGreaterEqual(min(x_ppi, y_ppi), 300)
                image_pages.add(page)
            self.assertEqual(len(image_pages), 14)
            with tempfile.TemporaryDirectory(prefix="book-studio-art-extract-") as extraction:
                extracted_art = Path(extraction) / "art"
                subprocess.run(["pdfimages", "-png", "-f", "3", "-l", "3", str(pdf_path), str(extracted_art)], check=True, capture_output=True, text=True)
                raster_assets = list(Path(extraction).glob("art-*.png"))
                self.assertEqual(len(raster_assets), 1)
                from PIL import Image
                with Image.open(raster_assets[0]) as image:
                    self.assertGreater(image.width, 1000)
                    self.assertGreater(image.height, 1000)
                    self.assertIsNotNone(image.getbbox())

            text = subprocess.run(["pdftotext", "-layout", str(pdf_path), "-"], check=True, capture_output=True, text=True).stdout
            self.assertTrue(text.strip())
            for page, matter in zip(text.rstrip("\f").split("\f")[-2:], self.source["back_matter"], strict=True):
                self.assertEqual(_text(page), _text(matter["title"] + " " + matter["text"]))
            for index, spread in enumerate(compiled["spreads"]):
                text_page = 4 + index * 2
                page_text = subprocess.run(
                    ["pdftotext", "-f", str(text_page), "-l", str(text_page), "-layout", str(pdf_path), "-"],
                    check=True, capture_output=True, text=True,
                ).stdout
                self.assertIn(_text(spread["copy"]), _text(page_text))

                bbox = subprocess.run(
                    ["pdftotext", "-f", str(text_page), "-l", str(text_page), "-bbox", str(pdf_path), "-"],
                    check=True, capture_output=True, text=True,
                ).stdout
                words = [node.attrib for node in ET.fromstring(bbox).iter() if node.tag.endswith("word")]
                self.assertTrue(words, f"spread {index + 1} must extract text bounds")
                zone = spread["zone"]
                if zone["x"] + zone["width"] / 2 < 0.5:
                    left, right = zone["x"] * 2, (zone["x"] + zone["width"]) * 2
                else:
                    left = (max(zone["x"], 0.5) - 0.5) * 2
                    right = (min(zone["x"] + zone["width"], 1.0) - 0.5) * 2
                bounds = {
                    "xMin": min(float(word["xMin"]) for word in words),
                    "xMax": max(float(word["xMax"]) for word in words),
                    "yMin": min(float(word["yMin"]) for word in words),
                    "yMax": max(float(word["yMax"]) for word in words),
                }
                zone_bounds = {"xMin": left * 360, "xMax": right * 360, "yMin": zone["y"] * 360, "yMax": (zone["y"] + zone["height"]) * 360}
                self.assertGreaterEqual(bounds["xMin"] + 2, zone_bounds["xMin"])
                self.assertLessEqual(bounds["xMax"] - 2, zone_bounds["xMax"])
                self.assertGreaterEqual(bounds["yMin"] + 2, zone_bounds["yMin"])
                self.assertLessEqual(bounds["yMax"] - 2, zone_bounds["yMax"])

            # The production build function and the same Chrome PDF exporter used
            # by package_book.main create output only in this temporary directory.
            self.assertEqual(hashlib.sha256(RAIN_PDF.read_bytes()).hexdigest(), retained_before)
            print(f"picture_book_pdf_sha256={hashlib.sha256(pdf_path.read_bytes()).hexdigest()}")


if __name__ == "__main__":
    unittest.main()
