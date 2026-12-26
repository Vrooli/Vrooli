import json
from pathlib import Path
import sys
import unittest

ROOT = Path(__file__).resolve().parents[2] / "src/book_studio/engine"
sys.path.insert(0, str(ROOT))
from build_interior import assert_paged_contract, build, format_trim, validate, validate_customization


class PagedContractTests(unittest.TestCase):
    def setUp(self):
        self.sources = [json.loads(p.read_text()) for p in ((ROOT / "sources" / f"BK{i}-source.json") for i in range(1, 5))]
        self.css = (ROOT / "data/looks/template.css").read_text()

    def test_all_four_books_all_formats_have_only_sibling_pages(self):
        self.assertEqual(len(self.sources), 4)
        for book_id, source in enumerate(self.sources, 1):
            validate(source)
            for fmt in ("letter", "trade", "large_print"):
                with self.subTest(book=source["title"], format=fmt):
                    customization = json.loads((ROOT / "customizations" / f"BK{book_id}.json").read_text())
                    doc = build(source, trim_override=format_trim(fmt, source), customization=customization)
                    result = assert_paged_contract(doc, doc.split("<style>", 1)[1].split("</style>", 1)[0])
                    self.assertGreater(result["semantic_pages"], len(source["chapters"]))
                    self.assertEqual(result["nested_pages"], 0)
                    self.assertTrue(result["normal_flow"])

    def test_adversarial_content_and_fallback_font_stay_in_normal_flow(self):
        source = json.loads((ROOT / "sources/BK1-source.json").read_text())
        source["chapters"][0]["title"] = "A long heading " * 250
        source["chapters"][0]["sections"].extend([
            {"type": "paragraph", "text": "A long response paragraph " * 300},
            {"type": "prompt", "label": "Maximum response space", "lines": 12},
            {"type": "record", "title": "Maximum repeated record", "repeat_count": 100, "fields": [{"label": "Maximum field", "lines": 8}]},
        ])
        config = validate_customization(json.loads((ROOT / "customizations/field-notes.json").read_text()))
        doc = build(validate(source), trim_override=format_trim("large_print", source), customization=config)
        css = doc.split("<style>", 1)[1].split("</style>", 1)[0]
        result = assert_paged_contract(doc, css)
        self.assertEqual(result["nested_pages"], 0)
        self.assertGreaterEqual(result["semantic_pages"], 100)
        self.assertIn("Arial", css)
        self.assertNotIn("<img", doc.lower())  # absent optional art is a supported state

    def test_four_identity_token_sets_are_registered_and_inherit_variant_classes(self):
        expected = {"BK1-season-coordination", "BK2-field-observation", "BK3-workplace-dialogue", "BK4-reflection"}
        looks = json.loads((ROOT / "data/looks.json").read_text(encoding="utf-8"))["tokens"]
        self.assertTrue(expected <= set(looks), f"Missing base look tokens: {expected - set(looks)}")
        for book_id in range(1, 5):
            cfg = json.loads((ROOT / "customizations" / f"BK{book_id}.json").read_text())
            source = json.loads((ROOT / "sources" / f"BK{book_id}-source.json").read_text())
            doc = build(source, format_trim("letter", source), customization=cfg)
            resolved = validate_customization(cfg)
            self.assertIn(f"interior-style-{resolved['style']['design_id']}", doc)
            self.assertIn("decorated", doc)
            self.assertIn("chapter h2", doc)
            self.assertEqual(doc.count("<style>"), 1)
        self.assertFalse((ROOT / "layouts/identities").exists())

    def test_static_contract_rejects_legacy_nested_sheet_and_escape_mechanisms(self):
        with self.assertRaisesRegex(ValueError, "nested .page"):
            assert_paged_contract('<article class="page"><article class="page"></article></article>', '.page { break-after: page; }')
        with self.assertRaisesRegex(ValueError, "normal-flow"):
            assert_paged_contract('<article class="page"></article>', '.page { break-after: page; position: absolute; }')


if __name__ == "__main__":
    unittest.main()
