from pathlib import Path, PurePosixPath
import posixpath
import site
import sys
import tempfile
import unittest
from unittest.mock import patch
import xml.etree.ElementTree as ET
from zipfile import ZipFile

ROOT = Path(__file__).resolve().parents[2] / "src/book_studio/engine"
sys.path.insert(0, str(ROOT))
# The exporter runtime's third-party dependencies are installed in the user's
# package directory, which Python's -I mode intentionally omits.
sys.path.insert(0, site.getusersitepackages())
import package_book
from package_book import make_epub


class EpubAssetPathTests(unittest.TestCase):
    def test_asset_path_prefix_forms_share_one_xhtml_opf_and_zip_path(self):
        for source_path in (
            "assets/illustrations/test/figure.png",
            "illustrations/test/figure.png",
        ):
            with self.subTest(source_path=source_path), tempfile.TemporaryDirectory() as temp:
                root = Path(temp) / "source"
                source = root / source_path
                source.parent.mkdir(parents=True)
                source.write_bytes(b"figure bytes")
                destination = Path(temp) / "book.epub"
                html = f'<html><body><img src="{source_path}" alt="A test figure"></body></html>'
                with patch.object(package_book, "ROOT", root):
                    make_epub(
                        html,
                        title="Test",
                        language="en",
                        chapters=[],
                        identity="a" * 64,
                        destination=destination,
                        figure_assets=[{"path": source_path}],
                    )

                with ZipFile(destination) as archive:
                    xhtml = ET.fromstring(archive.read("EPUB/text/book.xhtml"))
                    opf = ET.fromstring(archive.read("EPUB/package.opf"))
                    image_src = next(node.attrib["src"] for node in xhtml.iter() if node.tag.endswith("img"))
                    image_href = next(
                        node.attrib["href"]
                        for node in opf.iter()
                        if node.tag.endswith("item") and node.attrib.get("media-type") == "image/png"
                    )
                    xhtml_target = posixpath.normpath(str(PurePosixPath("EPUB/text") / image_src))
                    opf_target = str(PurePosixPath("EPUB") / image_href)
                    self.assertEqual(xhtml_target, opf_target)
                    self.assertEqual(xhtml_target, "EPUB/assets/illustrations/test/figure.png")
                    self.assertIn(xhtml_target, archive.namelist())
                    self.assertEqual(archive.read(xhtml_target), b"figure bytes")
                    self.assertEqual(archive.getinfo(xhtml_target).date_time, (2026, 1, 1, 0, 0, 0))


if __name__ == "__main__":
    unittest.main()
