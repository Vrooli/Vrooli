import base64
import json
import sys
import tempfile
from pathlib import Path
import unittest
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "src" / "book_studio" / "engine"))
import build_interior


class TypePresetTests(unittest.TestCase):
    def test_reading_levels_resolve_stable_shared_font_ids(self):
        expected = {
            "picture-book": ("andika", "archivo", 22, 1.32),
            "early-reader": ("andika", "archivo", 18, 1.5),
            "middle-grade": ("literata", "archivo", 12, 1.4),
            "adult-trade": ("literata", "archivo", 11.5, 1.45),
            "workbook": ("andika", "archivo", 14, 1.4),
            "large-print": ("literata", "archivo", 18, 1.5),
        }
        for level, (body_id, display_id, body_pt, leading) in expected.items():
            with self.subTest(reading_level=level):
                preset, fonts = build_interior.resolve_type_preset(level)
                self.assertEqual(preset["body_font_id"], body_id)
                self.assertEqual(preset["display_font_id"], display_id)
                self.assertEqual(preset["body_pt"], body_pt)
                self.assertEqual(preset["leading"], leading)
                css = build_interior.embedded_font_css(fonts)
                self.assertIn(f'font-family:"{fonts["body"]["family"]}"', css)
                self.assertIn(f'font-family:"{fonts["display"]["family"]}"', css)
                self.assertIn("data:font/ttf;base64,", css)

    def test_customization_levels_follow_the_registry_and_unknown_levels_fail(self):
        presets = json.loads((ROOT / "src/book_studio/engine/data/type-presets.json").read_text(encoding="utf-8"))["presets"]
        schema = json.loads((ROOT / "src/book_studio/engine/customizations/schema.json").read_text(encoding="utf-8"))
        accepted = schema["properties"]["style"]["properties"]["reading_level"]["enum"]
        self.assertEqual({preset["reading_level"] for preset in presets}, set(accepted))

        for level in ("picture-book", "middle-grade", "adult-trade"):
            with self.subTest(reading_level=level):
                config = build_interior.validate_customization(json.loads((ROOT / "src/book_studio/engine/customizations/default.json").read_text(encoding="utf-8")))
                config["style"]["reading_level"] = level
                self.assertEqual(build_interior.validate_customization(config)["style"]["reading_level"], level)

        config = build_interior.validate_customization(json.loads((ROOT / "src/book_studio/engine/customizations/default.json").read_text(encoding="utf-8")))
        config["style"]["reading_level"] = "unregistered-reader"
        with self.assertRaisesRegex(ValueError, "must name a registered type preset: unregistered-reader"):
            build_interior.validate_customization(config)

    def test_old_named_font_override_is_rejected(self):
        customization = {
            "schema_version": 1,
            "id": "legacy",
            "revision": 1,
            "style": {"font_family": "Georgia"},
            "cover": {},
        }
        with self.assertRaisesRegex(ValueError, "font_family is retired"):
            build_interior.validate_customization(customization)

    def test_book_html_embeds_the_requested_preset_families(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            (root / "data").mkdir()
            (root / "layouts").mkdir()
            (root / "data" / "type-presets.json").write_text(
                (ROOT / "src" / "book_studio" / "engine" / "data" / "type-presets.json").read_text(),
                encoding="utf-8",
            )
            (root / "layouts" / "default.css").write_text(
                ".page { break-after: page; page-break-inside: avoid; break-inside: avoid-page; }\n"
                ".page section, .page figure { page-break-inside: avoid; break-inside: avoid-page; }\n"
                ".page { font-family: {{font_family}}; color: {{accent}}; background: {{paper}}; }\n",
                encoding="utf-8",
            )
            source = {
                "schema_version": 1,
                "title": "Reader",
                "subtitle": "A short sample",
                "reader_promise": "Read with confidence.",
                "language": "en",
                "trim": {"width_in": 8.5, "height_in": 11, "margin_in": 0.5},
                "provenance": {"external_assets": [], "generated_with_ai": False},
                "chapters": [{"title": "First words", "sections": [{"type": "paragraph", "text": "A clear sample paragraph."}]}],
            }
            trim = {"width_in": 8.5, "height_in": 11, "margin_in": 0.5, "body_pt": 12, "leading": 1.2, "heading_pt": 16, "writing_line_in": 0.25}
            customization = {
                "schema_version": 1,
                "id": "early-reader",
                "revision": 1,
                "style": {"reading_level": "early-reader", "accent": "#49637a", "paper": "#ffffff"},
                "cover": {"family": "unassigned", "composition": "unassigned", "palette": {}, "type_pairing": {"display": "Archivo", "body": "Andika"}, "grid": {}, "art_asset": None, "variants": {}},
            }
            with patch.object(build_interior, "ROOT", root):
                rendered = build_interior.build(source, trim_override=trim, customization=customization)
            preset, fonts = build_interior.resolve_type_preset("early-reader")
            self.assertIn('font-family:"Andika"', rendered)
            self.assertIn('font-family:"Archivo"', rendered)
            self.assertIn("font-size: 18pt", rendered)
            self.assertIn(base64.b64encode(fonts["body"]["bytes"]).decode("ascii"), rendered)
            self.assertEqual(rendered.count("<style>"), 1)
            self.assertIn(":root{--book-ink:", rendered)


if __name__ == "__main__":
    unittest.main()
