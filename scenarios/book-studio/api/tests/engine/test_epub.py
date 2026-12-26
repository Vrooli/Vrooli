import json
from pathlib import Path
import sys
import tempfile
import unittest
import xml.etree.ElementTree as ET
from zipfile import ZipFile

ROOT = Path(__file__).resolve().parents[2] / "src/book_studio/engine"
sys.path.insert(0, str(ROOT))
from build_interior import build, format_trim, validate
from package_book import make_epub
from tools.split_epub_chapters import split


class EpubTests(unittest.TestCase):
    def test_epub3_is_well_formed_and_has_all_chapter_navigation(self):
        source = validate(json.loads((ROOT / "sources/BK1-source.json").read_text()))
        config = json.loads((ROOT / "customizations/BK1.json").read_text())
        document = build(source, format_trim("letter", source), customization=config)
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp) / "book.epub"
            receipt = make_epub(document, title=source["title"], language="English", chapters=source["chapters"], identity="a" * 64, destination=path)
            with ZipFile(path) as archive:
                self.assertEqual(archive.namelist()[0], "mimetype")
                opf = ET.fromstring(archive.read("EPUB/package.opf"))
                xhtml = ET.fromstring(archive.read("EPUB/text/book.xhtml"))
                nav = ET.fromstring(archive.read("EPUB/nav.xhtml"))
                for document in (xhtml, nav):
                    self.assertEqual(document.get("lang"), source["language"])
                    self.assertEqual(document.get("{http://www.w3.org/XML/1998/namespace}lang"), source["language"])
                    self.assertEqual([node.tag.rsplit("}", 1)[-1] for node in document], ["head", "body"])
                links = [a.attrib["href"] for a in nav.iter() if a.tag.endswith("a")]
                for link in links:
                    document_path, target = link.split("#", 1)
                    document = ET.fromstring(archive.read(f"EPUB/{document_path}"))
                    destination = next((node for node in document.iter() if node.get("id") == target), None)
                    self.assertIsNotNone(destination)
                    if target.startswith("chapter-"):
                        self.assertEqual(destination.tag, "{http://www.w3.org/1999/xhtml}h2")
                self.assertEqual(sum("#chapter-" in link for link in links), len(source["chapters"]))
                record_count = sum(section["type"] == "record" for chapter in source["chapters"] for section in chapter["sections"])
                self.assertGreater(record_count, 0)
                self.assertEqual(sum("#form-" in link for link in links), record_count)
                self.assertIn("A Season We Can Hold", "".join(xhtml.itertext()))
                self.assertEqual(opf.find(".//{http://purl.org/dc/elements/1.1/}language").text, "en")
            self.assertEqual(receipt["chapters_in_nav"], len(source["chapters"]))
            self.assertGreater(receipt["bytes"], 1024)

    def test_epub_paragraph_links_preserve_print_copy_and_resolve_in_digital(self):
        source = json.loads((ROOT / "sources/BK1-source.json").read_text())
        chapter = source["chapters"][0]
        chapter["sections"] = [
            {"type": "paragraph", "text": "Print page 4.", "epub_text": [
                {"text": "Read the "},
                {"text": "example", "target": "chapter-1/section-2"},
                {"text": " and open the "},
                {"text": "form", "target": "chapter-1/section-3/record-1"},
                {"text": "."},
            ]},
            {"type": "paragraph", "text": "Worked example."},
            {"type": "record", "title": "Entry", "repeat_count": 1, "fields": [{"label": "Date", "lines": 1}]},
        ]
        config = json.loads((ROOT / "customizations/BK1.json").read_text())
        validate(source)
        document = build(source, format_trim("letter", source), customization=config)
        self.assertIn("Print page 4.", document)
        self.assertNotIn('href="#form-1-3-label"', document)
        with tempfile.TemporaryDirectory() as temp:
            args = dict(title=source["title"], language="en", chapters=source["chapters"],
                        identity="a" * 64, destination=Path(temp) / "book.epub")
            make_epub(document, **args)
            with ZipFile(args["destination"]) as archive:
                xhtml = ET.fromstring(archive.read("EPUB/text/book.xhtml"))
            paragraph = xhtml.find(".//{*}p[@data-source-id='chapter-1/section-1']")
            self.assertEqual("".join(paragraph.itertext()), "Read the example and open the form.")
            self.assertEqual([node.get("href") for node in paragraph],
                             ["#source-chapter-1-section-2", "#form-1-3-label"])
            for link in paragraph:
                self.assertIsNotNone(xhtml.find(f".//*[@id='{link.get('href')[1:]}']"))
            chapter["sections"][0]["epub_text"][1]["target"] = "chapter-1/section-999"
            with self.assertRaisesRegex(ValueError, "EPUB paragraph target is missing"):
                make_epub(document, **args)


    def test_split_spine_resolves_local_and_cross_chapter_links(self):
        source = json.loads((ROOT / "sources/BK1-source.json").read_text())
        source["chapters"] = source["chapters"][:2]
        source["chapters"][0]["sections"] = [
            {"type": "paragraph", "text": "Print guidance.", "epub_text": [
                {"text": "This chapter", "target": "chapter-1/section-2"},
                {"text": " or "},
                {"text": "next chapter", "target": "chapter-2/section-1"},
            ]},
            {"type": "paragraph", "text": "Local target."},
        ]
        source["chapters"][1]["sections"] = [
            {"type": "paragraph", "text": "Cross-chapter target."},
        ]
        config = json.loads((ROOT / "customizations/BK1.json").read_text())
        validate(source)
        document = build(source, format_trim("letter", source), customization=config)

        with tempfile.TemporaryDirectory() as temp:
            before = Path(temp) / "single.epub"
            after = Path(temp) / "chapters.epub"
            make_epub(document, title=source["title"], language="en", chapters=source["chapters"],
                      identity="a" * 64, destination=before)
            self.assertEqual(split(before, after), 3)
            with ZipFile(after) as archive:
                package = ET.fromstring(archive.read("EPUB/package.opf"))
                spine = package.findall("{*}spine/{*}itemref")
                self.assertEqual([node.get("idref") for node in spine], ["book-0", "book-1", "book-2"])
                chapter = ET.fromstring(archive.read("EPUB/text/part-01.xhtml"))
                paragraph = chapter.find(".//{*}p[@data-source-id='chapter-1/section-1']")
                self.assertEqual("".join(paragraph.itertext()), "This chapter or next chapter")
                self.assertEqual(
                    [node.get("href") for node in paragraph],
                    ["#source-chapter-1-section-2", "part-02.xhtml#source-chapter-2-section-1"],
                )
                second = ET.fromstring(archive.read("EPUB/text/part-02.xhtml"))
                target = second.find(".//*[@id='source-chapter-2-section-1']")
                self.assertEqual(target.text, "Cross-chapter target.")
                nav = ET.fromstring(archive.read("EPUB/nav.xhtml"))
                self.assertEqual(
                    [node.get("href") for node in nav.iter("{http://www.w3.org/1999/xhtml}a")],
                    ["text/part-01.xhtml#chapter-1-heading", "text/part-02.xhtml#chapter-2-heading"],
                )


if __name__ == "__main__":
    unittest.main()
