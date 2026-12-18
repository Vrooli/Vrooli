"""The project edition store owns retained books, exact ratings and the catalog."""
from __future__ import annotations

from pathlib import Path
import hashlib
import json
import os
import unittest

from book_studio.library import build_catalog

STORE = Path(os.environ.get(
    "BOOK_STUDIO_EDITION_STORE",
    Path.home() / ".vrooli/data/vrooli/book-studio/editions",
)).expanduser()


@unittest.skipUnless(STORE.is_dir(), "requires the retained Book Studio edition store")
class LibraryCatalogTests(unittest.TestCase):
    def test_catalog_indexes_books_editions_and_exact_reviews(self) -> None:
        catalog = build_catalog(STORE)
        self.assertGreaterEqual(catalog["counts"]["books"], 9)
        self.assertGreaterEqual(catalog["counts"]["editions"], 40)
        self.assertGreaterEqual(catalog["counts"]["ratings"], 7)
        self.assertIn("quality_snapshots", catalog["counts"])
        self.assertIn("open_findings", catalog["counts"])
        for book in catalog["books"]:
            self.assertIn("quality", book)
            for edition in book["editions"]:
                self.assertIn("quality", edition)
                self.assertIn("open_finding_ids", edition["quality"])
        titles = {book["title"] for book in catalog["books"]}
        for expected in ("A Season We Can Hold", "Birding Field Notes", "A Place Out of the Rain"):
            self.assertIn(expected, titles)
        by_key = {book["key"]: book for book in catalog["books"]}
        season = by_key["a-season-we-can-hold"]
        scores = [review.get("score") for review in season["ratings"]]
        self.assertIn(9, scores)
        rain = by_key["a-place-out-of-the-rain"]
        self.assertTrue(any(review.get("score") == 1 for review in rain["ratings"]))

    def test_imported_review_manifest_hashes_match_store_files(self) -> None:
        manifest_path = STORE / "reviews" / "manifest.json"
        if not manifest_path.is_file():
            self.skipTest("reviews have not been imported yet")
        manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
        self.assertEqual(manifest["schema_version"], 1)
        self.assertGreaterEqual(manifest["count"], 7)
        for review in manifest["verdicts"]:
            path = Path(review["store_path"])
            self.assertTrue(path.is_file(), path)
            self.assertEqual(hashlib.sha256(path.read_bytes()).hexdigest(), review["sha256"])
            self.assertTrue(review.get("source_path"))
            self.assertTrue(review.get("deliverable_id"))


if __name__ == "__main__":
    unittest.main()
