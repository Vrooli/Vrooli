from contextlib import redirect_stderr, redirect_stdout
from io import StringIO
import sys
import json
from pathlib import Path
import os
import tempfile
import unittest
import xml.etree.ElementTree as ET
from unittest.mock import patch
from zipfile import ZipFile

ENGINE = Path(__file__).resolve().parents[1] / "src/book_studio/engine"
sys.path.insert(0, str(ENGINE))
import package_book
from build_interior import validate_customization


class EpubCoverTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.cover = self.root / "cover.png"
        self.cover.write_bytes(b"cover bytes for the EPUB")

    def create(self, destination, *, cover_page_in_spine=True, cover=None, alt="Accessible cover"):
        return package_book.make_epub(
            '<html><head><title>Test book</title></head><body><p>Front matter</p><h2 class="chapter" id="chapter-1">Chapter</h2><p>Body</p></body></html>',
            title="Test book", language="en", chapters=[], identity="a" * 64,
            destination=destination, cover_asset=cover, cover_alt=alt,
            cover_page_in_spine=cover_page_in_spine,
        )

    def test_cover_manifest_spine_alt_and_bytes(self):
        output = self.root / "cover.epub"
        self.create(output, cover=self.cover)
        with ZipFile(output) as archive:
            package = ET.fromstring(archive.read("EPUB/package.opf"))
            manifest = {item.get("id"): item for item in package.findall(".//{*}manifest/{*}item")}
            spine = [item.get("idref") for item in package.findall(".//{*}spine/{*}itemref")]
            self.assertEqual(manifest["cover-image"].attrib["properties"], "cover-image")
            self.assertEqual(manifest["cover-image"].attrib["href"], "cover-art.png")
            self.assertEqual(manifest["cover-page"].attrib["href"], "cover.xhtml")
            self.assertEqual(spine[:2], ["cover-page", "book"])
            cover_page = ET.fromstring(archive.read("EPUB/cover.xhtml"))
            image = next(node for node in cover_page.iter() if node.tag.endswith("img"))
            self.assertEqual(image.attrib, {"src": "cover-art.png", "alt": "Accessible cover"})
            self.assertEqual(archive.read("EPUB/cover-art.png"), self.cover.read_bytes())
            self.assertEqual(archive.getinfo("EPUB/cover-art.png").date_time, (2026, 1, 1, 0, 0, 0))

    def test_cover_generation_is_deterministic_across_source_mtime(self):
        first, second = self.root / "first.epub", self.root / "second.epub"
        self.create(first, cover=self.cover)
        os.utime(self.cover, ns=(1_700_000_000_000_000_000, 1_700_000_000_000_000_000))
        self.create(second, cover=self.cover)
        self.assertEqual(first.read_bytes(), second.read_bytes())

    def test_cover_rejects_unsupported_format_and_blank_alt(self):
        gif = self.root / "cover.gif"
        gif.write_bytes(self.cover.read_bytes())
        unsupported = self.root / "unsupported.epub"
        with self.assertRaisesRegex(ValueError, r"unsupported EPUB cover format: \.gif"):
            self.create(unsupported, cover=gif)
        self.assertFalse(unsupported.exists())
        with self.assertRaisesRegex(ValueError, "requires reader-facing alternative text"):
            self.create(self.root / "blank-alt.epub", cover=self.cover, alt="  ")

    def test_chapter_split_keeps_cover_manifest_but_outside_reading_order(self):
        source = ENGINE / "sources/BK3-source.json"
        customization = ENGINE / "customizations/BK3.json"
        config = validate_customization(json.loads(customization.read_text()))
        book = json.loads(source.read_text())
        output_root = self.root / "package"
        args = ["package_book.py", str(source), "--customization", str(customization),
                "--format", "trade", "--version", "0.0.1", "--root", str(output_root),
                "--epub", "--epub-chapters"]
        errors = StringIO()
        with patch.object(sys, "argv", args), redirect_stdout(StringIO()), redirect_stderr(errors):
            status = package_book.main()
        self.assertEqual(status, 0, errors.getvalue())
        epubs = list(output_root.rglob("interior.epub"))
        self.assertEqual(len(epubs), 1)
        with ZipFile(epubs[0]) as archive:
            package = ET.fromstring(archive.read("EPUB/package.opf"))
            manifest = {item.get("id"): item for item in package.findall(".//{*}manifest/{*}item")}
            spine = [item.get("idref") for item in package.findall(".//{*}spine/{*}itemref")]
            self.assertIn("cover-image", manifest)
            self.assertIn("cover-page", manifest)
            self.assertNotIn("cover-page", spine)
            self.assertGreaterEqual(len(spine), 2)
            self.assertIn("EPUB/cover.xhtml", archive.namelist())
            cover_page = ET.fromstring(archive.read("EPUB/cover.xhtml"))
            image = next(node for node in cover_page.iter() if node.tag.endswith("img"))
            self.assertEqual(image.get("alt"), f"Cover artwork for {book['title']}")
            asset_name = manifest["cover-image"].get("href")
            asset = ENGINE / config["cover"]["art_asset"]
            self.assertEqual(archive.read(f"EPUB/{asset_name}"), asset.read_bytes())


if __name__ == "__main__":
    unittest.main()
