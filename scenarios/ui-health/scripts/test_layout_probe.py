"""Offline browser checks for UI Health's bounded layout sample."""

import os
from pathlib import Path
import unittest

from playwright.sync_api import sync_playwright


CAPTURE = Path(__file__).resolve().parents[1] / "api/internal/uiruntime/capture"


class LayoutProbeTest(unittest.TestCase):
    def test_toolbar_hint(self):
        source = "".join((CAPTURE / name).read_text() for name in ("common.js", "layout.js"))
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(executable_path=os.getenv("CHROME_BIN"))
            page = browser.new_page(offline=True)
            page.set_content("""
                <style>input {font:16px monospace;width:100px;box-sizing:border-box;padding:0 10px}
                #hidden::placeholder {opacity:0}</style>
                <input id="long" type="search" placeholder="Search attention…">
                <input id="short" placeholder="Search">
                <input id="filled" placeholder="Search attention…" value="private">
                <input id="hidden" placeholder="Search attention…">
                <input id="icon" aria-label="Search">""")
            rows = page.evaluate("() => { const result = (() => {" + source + "})(); return result.layout.elements; }")
            fields = {r["nodeKey"]: r for r in rows if r["tag"] == "input"}
            self.assertGreater(fields["#long"]["placeholderOverflowPx"], 50)
            self.assertEqual(fields["#short"]["placeholderOverflowPx"], 0)
            for key in ("#filled", "#hidden", "#icon"):
                self.assertIsNone(fields[key].get("placeholderOverflowPx"))
            self.assertNotIn("private", str(fields))
            self.assertNotIn("Search attention", str(fields))
            browser.close()

    def test_inspector_after_long_collection(self):
        source = "".join((CAPTURE / name).read_text() for name in ("common.js", "layout.js"))
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(executable_path=os.getenv("CHROME_BIN"))
            page = browser.new_page(offline=True)
            page.set_content(
                "<div>row</div>" * 500
                + '<section inert data-rcl-collection-inspector><iframe id="inactive"></iframe></section>'
                + '<section data-rcl-collection-inspector style="height:600px">'
                + '<iframe id="document" sandbox style="border:none"></iframe></section>'
                + '<section data-rcl-collection-inspector><iframe id="shared"></iframe><footer>More</footer></section>'
            )
            measure = "() => { const result = (() => {" + source + "})(); return result.layout.elements; }"
            rows = page.evaluate(measure)
            self.assertLessEqual(len(rows), 250)
            frames = {row["nodeKey"]: row for row in rows if row["tag"] == "iframe"}
            self.assertEqual(list(frames), ["#document"])
            self.assertEqual(frames["#document"]["inspectorFrameHeight"], 600)
            self.assertEqual(frames["#document"]["rect"]["height"], 150)

            # Active modal actions must retain priority over background inspectors.
            page.evaluate("""() => {
                const dialog = document.createElement('dialog');
                dialog.innerHTML = '<button>Action</button>'.repeat(260);
                document.body.append(dialog);
                dialog.showModal();
            }""")
            rows = page.evaluate(measure)
            self.assertEqual(len(rows), 250)
            self.assertEqual(sum(row["tag"] == "button" for row in rows), 249)
            browser.close()


if __name__ == "__main__":
    unittest.main()
