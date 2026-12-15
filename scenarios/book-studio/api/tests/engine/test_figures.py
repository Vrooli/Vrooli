import copy
import hashlib
import json
from pathlib import Path
import sys
import unittest

from PIL import Image, ImageDraw

ROOT = Path(__file__).resolve().parents[2] / "src/book_studio/engine"
sys.path.insert(0, str(ROOT))
from build_interior import image_ink_coverage, validate


class FigureSchemaAndGateTests(unittest.TestCase):
    def setUp(self):
        self.source = json.loads((ROOT / "sources/BK1-source.json").read_text())
        self.asset_path = ROOT / "tests/fixtures/.nb9-figure-gate.png"
        image = Image.new("RGB", (2800, 2200), "white")
        ImageDraw.Draw(image).ellipse((900, 700, 1900, 1700), fill="black")
        image.save(self.asset_path, format="PNG", optimize=False)
        asset_sha = hashlib.sha256(self.asset_path.read_bytes()).hexdigest()
        self.source["figures"] = [{
            "id": "nb9-test-asset", "path": "tests/fixtures/.nb9-figure-gate.png", "sha256": asset_sha,
            "origin": "synthetic gate fixture", "rights": "created for local validation fixture",
            "dpi": 300, "alt": "A black circle on a white background", "prompt": "synthetic gate fixture",
            "model": "none", "seed": 1,
        }]
        self.source["chapters"][0]["sections"].append({
            "type": "figure", "asset_id": "nb9-test-asset", "caption": "Gate fixture", "alt": "A black circle on a white background",
            "placement": "full", "width_pct": 100, "page_break": "avoid", "crop": "contain", "ink": "1bit",
        })

    def tearDown(self):
        self.asset_path.unlink(missing_ok=True)

    def test_valid_figure_has_asset_rights_alt_hash_dpi_and_ink_gate(self):
        validate(self.source)

    def test_missing_asset_and_missing_alt_are_rejected(self):
        source = copy.deepcopy(self.source)
        source["chapters"][0]["sections"][-1]["asset_id"] = "missing"
        with self.assertRaisesRegex(ValueError, "does not resolve in figures"):
            validate(source)
        source = copy.deepcopy(self.source)
        source["chapters"][0]["sections"][-1]["alt"] = " "
        with self.assertRaisesRegex(ValueError, "alt must be non-empty"):
            validate(source)

    def test_unknown_placement_and_139_dpi_asset_are_rejected(self):
        source = copy.deepcopy(self.source)
        source["chapters"][0]["sections"][-1]["placement"] = "poster"
        with self.assertRaisesRegex(ValueError, "placement is unsupported"):
            validate(source)
        source = copy.deepcopy(self.source)
        source["figures"][0]["dpi"] = 139
        with self.assertRaisesRegex(ValueError, "dpi must be at least 300"):
            validate(source)

    def test_effective_dpi_uses_asset_pixels_and_print_box(self):
        source = copy.deepcopy(self.source)
        image = Image.new("RGB", (100, 80), "white")
        image.save(self.asset_path, format="PNG", optimize=False)
        source["figures"][0]["sha256"] = hashlib.sha256(self.asset_path.read_bytes()).hexdigest()
        with self.assertRaisesRegex(ValueError, "asset resolves to .* dpi .* gate is 300 dpi"):
            validate(source)

    def test_width_overflow_and_excess_ink_are_rejected(self):
        source = copy.deepcopy(self.source)
        source["chapters"][0]["sections"][-1]["width_pct"] = 101
        with self.assertRaisesRegex(ValueError, "width_pct must be"):
            validate(source)
        source = copy.deepcopy(self.source)
        source["print"]= {"max_ink_coverage_pct": 10}
        with self.assertRaisesRegex(ValueError, "ink coverage .* exceeds declared"):
            validate(source)

    def test_blank_and_solid_black_one_bit_figure_assets_are_rejected(self):
        for color, expected in (("white", "figure asset is blank"), ("black", "figure asset is solid black")):
            with self.subTest(color=color):
                source = copy.deepcopy(self.source)
                image = Image.new("RGB", (2800, 2200), color)
                image.save(self.asset_path, format="PNG", optimize=False)
                source["figures"][0]["sha256"] = hashlib.sha256(self.asset_path.read_bytes()).hexdigest()
                with self.assertRaisesRegex(ValueError, expected):
                    validate(source)

    def test_ink_on_alpha_coverage_does_not_count_transparent_paper(self):
        image = Image.new("RGBA", (100, 100), (0, 0, 0, 0))
        ImageDraw.Draw(image).rectangle((0, 0, 19, 19), fill=(0, 0, 0, 255))
        image.save(self.asset_path, format="PNG", optimize=False)
        self.assertEqual(image_ink_coverage(self.asset_path), 4.0)


if __name__ == "__main__":
    unittest.main()
