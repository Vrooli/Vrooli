"""Run with python3 -m unittest test_capture in the capture environment."""
import tempfile
import unittest
from pathlib import Path

from PIL import Image

from capture import html_capture, reading_check, rhythm_check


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


def opening(kicker=False, two_tone=False, left=1, size=5):
    return {"kicker": kicker, "twoTone": two_tone, "intro": True, "left": left, "size": size}


class RhythmTest(unittest.TestCase):
    def test_template_openings_warn_and_single_habits_only_inform(self):
        varied = [opening(left=n, size=n + 3) for n in range(5)]
        self.assertIsNone(rhythm_check(varied[:3]))
        self.assertEqual(rhythm_check(varied)["status"], "pass")
        self.assertEqual(rhythm_check([opening()] * 5)["status"], "info")
        self.assertEqual(rhythm_check([opening(kicker=True, left=n) for n in range(5)])["status"], "info")
        template = rhythm_check([opening(kicker=True, two_tone=True, left=n) for n in range(5)])
        self.assertEqual(template["status"], "warn")
        self.assertIn("5 small lines above headlines", template["note"])


class ReadingTest(unittest.TestCase):
    def test_long_openings_and_repeated_long_copy_warn(self):
        load = lambda *words: reading_check([{"heading": f"H{i}", "words": n} for i, n in enumerate(words)])
        self.assertIsNone(reading_check([]))
        self.assertEqual(load(0, 5, 12, 0)["status"], "pass")
        self.assertEqual(load(0, 5, 60, 0)["status"], "info")
        self.assertEqual(load(28, 5, 0, 0)["status"], "warn")
        wordy = load(10, 23, 43, 25)
        self.assertEqual(wordy["status"], "warn")
        self.assertIn('most under "H2" (43)', wordy["note"])

    def test_copy_is_counted_under_its_own_headline(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / "index.html").write_text("<!doctype html><h1>One</h1><p>" + "word " * 20 + "</p><p hidden>not shown</p><ul><li>a list item</li></ul><h2>Two</h2><p>three more words</p>")
            checks = {c["label"]: c for c in html_capture((root / "index.html").as_uri(), root)["checks"]}
            self.assertEqual(checks["Reading load"]["status"], "warn")
            self.assertIn("23 paragraph words across 2 headlines", checks["Reading load"]["note"])


class LinkedPagesTest(unittest.TestCase):
    def test_every_linked_page_is_checked_and_named(self):
        head = '<!doctype html><html lang="en"><meta name="viewport" content="width=device-width"><title>x</title>'
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            good = head + "<style>a{display:inline-block;width:90px;height:44px}</style><h1>Good</h1>"
            (root / "index.html").write_text(good + '<h2>Set</h2><a href="good.html#part">Good</a><a href="good.html">Again</a><a href="wide.html">Wide</a><a href="https://example.com/x.html">Out</a>')
            (root / "good.html").write_text(good)
            (root / "wide.html").write_text(head + '<h1>Wide</h1><p style="width:2000px">lorem ipsum</p>')
            result = html_capture((root / "index.html").as_uri(), root)
        self.assertEqual([p["page"] for p in result["linkedPages"]], ["good.html", "wide.html"])
        self.assertEqual(result["linkedPages"][0]["issues"], [])
        check = next(c for c in result["checks"] if c["label"] == "Linked pages")
        self.assertEqual(check["status"], "warn")
        for part in ("wide.html", "overflows at 1440", "placeholder copy"):
            self.assertIn(part, check["note"])
