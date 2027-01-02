from contextlib import redirect_stderr, redirect_stdout
import io
import json
from pathlib import Path
import posixpath
import sys
import tempfile
import unittest
from unittest.mock import patch
from xml.etree import ElementTree as ET
from zipfile import ZipFile

ROOT = Path(__file__).resolve().parents[2] / "src/book_studio/engine"
sys.path.insert(0, str(ROOT))
import package_book
from tools import split_epub_chapters


class EpubAnswerLinkTests(unittest.TestCase):
    source = ROOT / "sources/BK3-source.json"
    customization = ROOT / "customizations/BK3.json"

    def package(self, output, chapters):
        args = [
            "package_book.py", str(self.source), "--customization", str(self.customization),
            "--format", "trade", "--version", "0.0.1", "--root", str(output), "--epub",
        ]
        if chapters:
            args.append("--epub-chapters")
        errors = io.StringIO()
        with patch.object(sys, "argv", args), redirect_stdout(io.StringIO()), redirect_stderr(errors):
            result = package_book.main()
        return result, errors.getvalue()

    def test_export_verifies_every_pair_in_both_reading_orders(self):
        count = len(json.loads(self.source.read_text())["answer_key"])
        self.assertGreaterEqual(count, 2)
        for chapters in (False, True):
            with self.subTest(chapters=chapters), tempfile.TemporaryDirectory() as temp:
                output = Path(temp)
                status, error = self.package(output, chapters)
                self.assertEqual(status, 0, error)
                manifest, = output.rglob("manifest.json")
                receipt = json.loads(manifest.read_text())["digital"]
                self.assertEqual(receipt["exercise_answer_pairs_verified"], count)

    def test_export_rejects_links_to_other_valid_questions_before_publication(self):
        answers = json.loads(self.source.read_text())["answer_key"]
        first, second = (row["question_id"] for row in answers[:2])
        split = split_epub_chapters.split

        for origin, target in (("exercise", "answer"), ("answer", "exercise")):
            with self.subTest(origin=origin), tempfile.TemporaryDirectory() as temp:
                def change_link(src, dest):
                    count = split(src, dest)
                    scratch = dest.with_suffix(".modified")
                    changed = 0
                    target_documents = []
                    linked_document = None
                    with ZipFile(dest) as original, ZipFile(scratch, "w") as modified:
                        for entry in original.infolist():
                            data = original.read(entry)
                            if entry.filename.endswith(".xhtml"):
                                tree = ET.fromstring(data)
                                if tree.find(f".//*[@id='{target}-{second}']") is not None:
                                    target_documents.append(entry.filename)
                                element = tree.find(f".//*[@id='{origin}-{first}']")
                                if element is not None:
                                    link = element.find(f".//{{*}}a[@class='{target}-shortcut']")
                                    self.assertIsNotNone(link)
                                    href = link.get("href")
                                    self.assertTrue(href.endswith(f"#{target}-{first}"))
                                    relative = href.rsplit("#", 1)[0]
                                    linked_document = (posixpath.normpath(posixpath.join(posixpath.dirname(entry.filename), relative))
                                                       if relative else entry.filename)
                                    link.set("href", f"{relative}#{target}-{second}")
                                    data = ET.tostring(tree, encoding="utf-8", xml_declaration=True)
                                    changed += 1
                            modified.writestr(entry, data)
                    self.assertEqual(changed, 1)
                    self.assertEqual(target_documents, [linked_document])
                    scratch.replace(dest)
                    return count

                output = Path(temp)
                with patch.object(split_epub_chapters, "split", change_link):
                    status, error = self.package(output, chapters=True)
                self.assertEqual(status, 2, error)
                self.assertIn(f"{origin}-{first} shortcut must point to {target}-{first}", error)
                self.assertFalse(list(output.rglob("manifest.json")))
                self.assertFalse(list(output.rglob("interior.epub")))


if __name__ == "__main__":
    unittest.main()
