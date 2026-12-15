"""Generated cover directions compose style data, art and licensed live type."""
import json
from pathlib import Path
import sys
import unittest

ROOT = Path(__file__).resolve().parents[2] / "src/book_studio/engine"
sys.path.insert(0, str(ROOT))

from cover_composer import (
    compose_generated_cover_html,
    cover_style,
    resolve_cover_direction,
)

ART = ROOT / "assets" / "covers" / "rain" / "v1-gouache-storybook-cover.png"


class GeneratedCoverDirectionTests(unittest.TestCase):
    def spec(self):
        return {
            "style_id": "gouache-storybook-cover",
            "title": "A Place Out of the Rain",
            "subtitle": "A read-aloud story",
            "author": "Vrooli Studio",
            "kicker": "A story for reading together",
            "art_path": str(ART),
            "reading_level": "picture-book",
            "promise": "A quiet read-aloud about noticing small creatures.",
            "back_copy": {"lead": "On a rainy night, Bea hears a tap.", "bullets": ["Warm storybook pages"]},
        }

    def test_cover_style_comes_from_shared_asset_generation_catalog(self):
        style = cover_style("gouache-storybook-cover")
        self.assertEqual(style["role"], "cover")
        self.assertTrue(style["aesthetic_refs"])
        self.assertTrue(style["prompt"]["cover_instructions"])
        with self.assertRaisesRegex(ValueError, "unknown asset-generation cover style"):
            cover_style("not-a-style")

    def test_generated_direction_measures_calm_zone_contrast_and_palette(self):
        resolved = resolve_cover_direction(self.spec())
        self.assertEqual(resolved["style_id"], "gouache-storybook-cover")
        self.assertGreaterEqual(resolved["zone_contrast"], 4.5)
        self.assertIn(resolved["title_zone"]["band"], {"top", "middle", "bottom"})
        for key in ("paper", "ink", "accent"):
            self.assertRegex(resolved["palette"][key], r"^#[0-9a-f]{6}$")
        self.assertEqual(len(resolved["art_sha256"]), 64)

    def test_generated_panels_embed_licensed_fonts_and_escape_copy(self):
        spec = self.spec()
        spec["title"] = "A <Place> & Rain"
        front, back, art = compose_generated_cover_html(spec)
        self.assertEqual(art, ART.resolve())
        self.assertIn("@font-face", front)
        self.assertIn('font-family:"Andika"', front)
        self.assertIn('font-family:"Archivo"', front)
        self.assertNotIn("Georgia", front)
        self.assertNotIn("Arial", front)
        self.assertIn("A &lt;Place&gt; &amp; Rain", front)
        self.assertIn("data:image/png;base64,", front)
        self.assertIn("data-style-id=\"gouache-storybook-cover\"", front)
        self.assertIn("On a rainy night, Bea hears a tap.", back)

    def test_generated_direction_rejects_external_art_and_bad_sha(self):
        spec = self.spec()
        spec["art_path"] = "/etc/passwd"
        with self.assertRaisesRegex(ValueError, "must live inside the Book Studio production root"):
            resolve_cover_direction(spec)
        spec = self.spec()
        spec["art_sha256"] = "0" * 64
        with self.assertRaisesRegex(ValueError, "does not match its declared SHA-256"):
            resolve_cover_direction(spec)

    def test_generated_direction_is_deterministic_and_honours_title_zone(self):
        spec = self.spec()
        first = resolve_cover_direction(spec)
        second = resolve_cover_direction(spec)
        self.assertEqual(first, second)
        spec["title_zone"] = "bottom"
        self.assertEqual(resolve_cover_direction(spec)["title_zone"]["band"] if "band" in resolve_cover_direction(spec)["title_zone"] else "bottom", "bottom")


if __name__ == "__main__":
    unittest.main()
