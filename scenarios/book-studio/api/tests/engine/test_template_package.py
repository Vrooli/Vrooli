"""Template-book packaging runs through package_book source detection."""
import json
from pathlib import Path
import sys
import tempfile
import unittest
from zipfile import ZipFile

ROOT = Path(__file__).resolve().parents[2] / "src/book_studio/engine"
sys.path.insert(0, str(ROOT))

from package_book import main as package_main

SAMPLE = ROOT / "source" / "template-picture-book-sample.json"


class TemplatePackageTests(unittest.TestCase):
    def test_template_source_packages_html_plan_assets_and_epub(self):
        with tempfile.TemporaryDirectory(prefix="template-package-test-") as temp:
            root = Path(temp) / "packages"
            code = package_main([str(SAMPLE), "--version", "0.1.0", "--root", str(root), "--epub"])
            self.assertEqual(code, 0)
            destination = root / "a-place-out-of-the-rain" / "0.1.0" / "source"
            manifest = json.loads((destination / "manifest.json").read_text(encoding="utf-8"))
            self.assertEqual(manifest["template_id"], "picture-book")
            self.assertEqual(manifest["page_count"], 32)
            self.assertIn("interior.html", manifest["files"])
            self.assertIn("interior.epub", manifest["files"])
            self.assertIn("source/art/moth/scene-1.png", manifest["files"])
            self.assertIn("<article class=\"sheet", (destination / "interior.html").read_text(encoding="utf-8"))
            with ZipFile(destination / "interior.epub") as epub:
                names = epub.namelist()
                self.assertEqual(names[0], "mimetype")
                self.assertIn("EPUB/text/book.xhtml", names)
                self.assertIn("EPUB/assets/source/art/moth/scene-1.png", names)
                book = epub.read("EPUB/text/book.xhtml").decode("utf-8")
                self.assertIn("../assets/source/art/moth/scene-1.png", book)

    def test_template_package_refuses_to_overwrite_exact_version(self):
        with tempfile.TemporaryDirectory(prefix="template-package-test-") as temp:
            root = Path(temp) / "packages"
            self.assertEqual(package_main([str(SAMPLE), "--version", "0.1.0", "--root", str(root)]), 0)
            self.assertEqual(package_main([str(SAMPLE), "--version", "0.1.0", "--root", str(root)]), 2)


if __name__ == "__main__":
    unittest.main()
