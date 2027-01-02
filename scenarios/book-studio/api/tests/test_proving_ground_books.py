"""Read the retained proving-ground PDFs directly from the edition store."""
from __future__ import annotations

import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import unittest

from book_studio.editions import FileEditionRepository


STORE = Path(os.environ.get(
    "BOOK_STUDIO_EDITION_STORE",
    Path.home() / ".vrooli/data/vrooli/book-studio/editions",
)).expanduser()
PINNED_BOOKS = STORE / (
    "bk-24-pinned-artifacts/topic/runs/direct-maturation/portfolio-review/"
    "2026-12-01/books"
)

# BK1 is the 46-page trade proving ground. BK2-4 are referenced by their
# retained store identities so a changed edition cannot silently replace one.
EDITIONS = (
    ("BK1 birding-field-notes", "1eb2c17eb3b0677da88235a5e7dbadc68fd8eae881348133a8053454cd3ee78c", 46, 57),
    ("a-season-we-can-hold", "082582ac341f005a3567670ddca734af38cab0bd274adb3a7ef3c22e5ed65db0", 26, 27),
    ("five-minutes-of-noticing", "f2355bb45b87b8f530420a476e973fce5b4806e6c5a071eae83ac655458a2efb", 37, 38),
    ("say-it-clearly-at-work", "db6655e7fdbe32804e2bfc22b0708eedb9da5423d7f9938b4ea703699882a5c6", 19, 52),
)
PDF_CASES = (
    ("A Place Out of the Rain", "a-place-out-of-the-rain/complete-book.pdf",
     "9c62651209df0dc372aba8f5a7ad30cd63a55eec0163d0040b10042d31c7b37a", 34),
    ("Tap, Tap", "tap-tap/complete-book.pdf",
     "98dbe93295d417abdc4e67434a7dffc979e837d88a82b9fa671a94f7a0f97d3d", 9),
)


def sha256(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def pdf_page_count(path: Path) -> int:
    result = subprocess.run(
        ["pdfinfo", "-box", str(path)], check=True, capture_output=True, text=True,
    )
    match = re.search(r"^Pages:\s+(\d+)\s*$", result.stdout, re.MULTILINE)
    if not match:
        raise AssertionError(f"pdfinfo did not report a page count for {path}")
    return int(match.group(1))


@unittest.skipUnless(STORE.is_dir() and PINNED_BOOKS.is_dir(),
                     "requires retained Book Studio proving-ground store")
class ProvingGroundBooksTests(unittest.TestCase):
    def test_engine_reads_trade_editions_by_id_and_hash(self) -> None:
        editions = FileEditionRepository(STORE)
        for label, identity, logical_pages, physical_pages in EDITIONS:
            with self.subTest(book=label, edition_id=identity):
                edition = editions.verify(identity)
                self.assertEqual(edition.identity, identity)
                self.assertEqual(edition.label, label.removeprefix("BK1 ") if label.startswith("BK1 ") else label)
                with editions.open_artifact(identity, "interior.pdf") as stream:
                    pdf_bytes = stream.read()
                self.assertEqual(sha256(pdf_bytes), edition.files["interior.pdf"])
                page_map = json.loads(
                    (STORE / identity / "page-map.json").read_text(encoding="utf-8")
                )
                self.assertEqual(len(page_map["pages"]), logical_pages)
                self.assertEqual(pdf_page_count(STORE / identity / "interior.pdf"), physical_pages)

    def test_preflight_reads_fixed_layout_proofs_from_pinned_store(self) -> None:
        for title, relative_path, expected_hash, expected_pages in PDF_CASES:
            with self.subTest(book=title, pdf_sha256=expected_hash):
                path = PINNED_BOOKS / relative_path
                data = path.read_bytes()
                self.assertEqual(sha256(data), expected_hash)
                self.assertEqual(pdf_page_count(path), expected_pages)


if __name__ == "__main__":
    unittest.main()
