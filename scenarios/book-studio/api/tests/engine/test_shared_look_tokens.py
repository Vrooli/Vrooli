import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

ENGINE = Path(__file__).resolve().parents[2] / "src/book_studio/engine"
BOOKS = {
    "BK1": (53, "c1490beb281ff79b58f4db096ba748ab3552ea64f46ff7b72679303cce8dfe0b"),
    "BK2": (114, "58ada0eccda6a45d515b8fa04fa5b4473d6cd91d7ca575f779ef8fcdf0fc4a0d"),
    "BK3": (77, "39fa33093fb16b60d6ecb12c7f28ef69be46856ddf9649b0f5b52b9dbeaa303e"),
    "BK4": (41, "2cb54ff471c5c6ae0e45d041fe6724019dbeb37f8aa84983444e3b3613387651"),
}
sys.path.insert(0, str(ENGINE))
from build_interior import build, format_trim
from platforms import resolve_format_trim


class SharedLookTokenTests(unittest.TestCase):
    def test_shared_token_stylesheet_preserves_all_four_books_text_pages(self):
        chrome = shutil.which("google-chrome")
        pdftotext = shutil.which("pdftotext")
        self.assertTrue(chrome and pdftotext, "Chrome and Poppler are required for rendered text-page proof")
        looks = json.loads((ENGINE / "data/looks.json").read_text(encoding="utf-8"))
        self.assertTrue({
            "BK1-season-coordination", "BK2-field-observation", "BK3-workplace-dialogue",
            "BK4-reflection", "noticing-journal", "picture-story", "season-planner-indexed",
            "season-planner-indexed-press", "season-planner-proof",
        } <= set(looks["tokens"]))
        self.assertFalse((ENGINE / "layouts/identities").exists())

        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            for book, (expected_pages, expected_hash) in BOOKS.items():
                source = json.loads((ENGINE / "sources" / f"{book}-source.json").read_text(encoding="utf-8"))
                customization = json.loads((ENGINE / "customizations" / f"{book}.json").read_text(encoding="utf-8"))
                trim = resolve_format_trim("trade", format_trim("trade", source))
                html = build(source, trim_override=trim, customization=customization)
                self.assertEqual(html.count("<style>"), 1)
                stylesheet = html.split("<style>", 1)[1].split("</style>", 1)[0]
                self.assertIn(":root{--book-ink:", stylesheet)
                html_path, pdf_path = root / f"{book}.html", root / f"{book}.pdf"
                html_path.write_text(html, encoding="utf-8")
                scratch = root / f"{book}-tmp"
                scratch.mkdir()
                env = os.environ.copy()
                env.update({"TMPDIR": str(scratch), "XDG_CACHE_HOME": str(root / ".cache")})
                subprocess.run([
                    chrome, "--headless", "--no-sandbox", "--disable-gpu", "--disable-dev-shm-usage",
                    "--no-pdf-header-footer", f"--user-data-dir={root / (book + '-profile')}",
                    f"--print-to-pdf={pdf_path}", html_path.as_uri(),
                ], check=True, capture_output=True, text=True, env=env)
                text = subprocess.run(
                    [pdftotext, "-layout", "-enc", "UTF-8", str(pdf_path), "-"],
                    check=True, capture_output=True,
                ).stdout
                pages = text.split(b"\f")
                while pages and not pages[-1].strip():
                    pages.pop()
                self.assertEqual(len(pages), expected_pages, book)
                self.assertEqual(hashlib.sha256(b"\f".join(pages)).hexdigest(), expected_hash, book)


if __name__ == "__main__":
    unittest.main()
