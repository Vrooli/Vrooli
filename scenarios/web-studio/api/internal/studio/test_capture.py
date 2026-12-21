"""Run with python3 -m unittest test_capture in the capture environment."""
import tempfile
import unittest
from pathlib import Path

from PIL import Image

from capture import html_capture


class PreviewTest(unittest.TestCase):
    def test_review_controls_are_docked_only_for_shells(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            for shell in (True, False):
                page = root / "index.html"
                marker = 'data-ws-region="topbar"' if shell else ''
                page.write_text(f"""<!doctype html><style>
                    body {{ margin:0; background:lime }}
                    header {{ height:100vh; background:red }}
                    html[data-ws-docked] header {{ display:none }}
                    </style><header {marker}></header><main>Product</main>""")
                html_capture(page.as_uri(), root)
                for name in ("desktop", "mobile", "thumb"):
                    with self.subTest(shell=shell, name=name), Image.open(root / (name + ".webp")) as image:
                        red, green, _ = image.getpixel((100, 100))
                        self.assertEqual(green > red, shell)
