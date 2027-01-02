"""Keep vendor print specifications sourced, explicit, and data-owned."""
from __future__ import annotations

import json
import importlib.util
from copy import deepcopy
from pathlib import Path
import re
import sys
import unittest
from decimal import Decimal
from unittest.mock import patch
from urllib.parse import urlparse


ENGINE = Path(__file__).resolve().parents[1] / "src/book_studio/engine"
DATA = ENGINE / "data"
CHECKED_ON = "2026-12-11"


class PrintProfileTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.platforms = json.loads((DATA / "platforms.json").read_text())
        cls.printers = json.loads((DATA / "printers.json").read_text())

    def test_platform_rows_keep_the_documented_cover_geometry(self):
        rows = {row["id"]: row for row in self.platforms["platforms"]}
        self.assertEqual(set(rows), {"kdp-paperback-us", "kdp-hardcover-us"})
        paperback = rows["kdp-paperback-us"]
        factors = paperback["spine_factor_in_per_page_by_paper"]
        self.assertEqual(factors, {
            "white": "0.002252", "cream": "0.0025", "groundwood": "0.00235",
            "standard_color": "0.002252", "premium_color": "0.002347",
        })
        self.assertEqual(paperback["bleed_in"]["cover_trim_edges"], "0.125")
        self.assertEqual(paperback["minimum_cover_page_count"], 24)
        self.assertEqual(paperback["minimum_pages_for_spine_text"], 79)
        self.assertEqual(paperback["trim_sizes_in"], [
            ["5", "8"], ["5.06", "7.81"], ["5.25", "8"], ["5.5", "8.5"],
            ["6", "9"], ["6.14", "9.21"], ["6.69", "9.61"], ["7", "10"],
            ["7.44", "9.69"], ["7.5", "9.25"], ["8", "10"], ["8.25", "6"],
            ["8.25", "8.25"], ["8.27", "11.69"], ["8.5", "8.5"], ["8.5", "11"],
        ])
        self.assertEqual(paperback["custom_trim_range_in"], {"width": ["4", "8.5"], "height": ["6", "11.69"]})
        self.assertEqual(paperback["margin_bands_by_page_count"], [
            {"from": 24, "through": 150, "inside_gutter_in": "0.375", "outside_no_bleed_in": "0.25", "outside_with_bleed_in": "0.375"},
            {"from": 151, "through": 300, "inside_gutter_in": "0.5", "outside_no_bleed_in": "0.25", "outside_with_bleed_in": "0.375"},
            {"from": 301, "through": 500, "inside_gutter_in": "0.625", "outside_no_bleed_in": "0.25", "outside_with_bleed_in": "0.375"},
            {"from": 501, "through": 700, "inside_gutter_in": "0.75", "outside_no_bleed_in": "0.25", "outside_with_bleed_in": "0.375"},
            {"from": 701, "through": 828, "inside_gutter_in": "0.875", "outside_no_bleed_in": "0.25", "outside_with_bleed_in": "0.375"},
        ])
        self.assertEqual(paperback["minimum_font_pt"], 7)
        self.assertEqual(paperback["barcode_box"]["suggested_size_in"], ["2", "1.2"])
        self.assertEqual(paperback["barcode_box"]["minimum_size_in"], ["1.4", "0.8"])
        self.assertEqual(paperback["barcode_box"]["minimum_clearance_from_spine_and_trim_in"], "0.25")
        self.assertEqual(paperback["safe_zone_in"]["cover_text_from_trim"], "0.125")
        self.assertEqual(paperback["safe_zone_in"]["minimum_border_inset"], "0.25")
        self.assertIsNone(paperback["tac_limit_percent"])
        self.assertIsNone(paperback["pdf_standard"])
        self.assertEqual(set(paperback["unspecified_specs"]), {"tac_limit_percent", "pdf_standard"})

    def test_hardcover_profile_keeps_its_documented_limits_and_explicit_gaps(self):
        hardcover = next(row for row in self.platforms["platforms"] if row["id"] == "kdp-hardcover-us")
        self.assertEqual(hardcover["binding"], "case-laminate hardcover")
        self.assertEqual(hardcover["bleed_in"], {
            "interior_trim_edges": "0.125", "interior_bind_edge": "0", "cover_wrap_past_cover_edge": "0.51",
        })
        self.assertEqual(hardcover["trim_sizes_in"], [["5.5", "8.5"], ["6", "9"], ["6.14", "9.21"], ["7", "10"], ["8.25", "11"]])
        self.assertEqual(hardcover["margin_bands_by_page_count"], [
            {"from": 75, "through": 150, "inside_gutter_in": "0.375", "outside_no_bleed_in": "0.25", "outside_with_bleed_in": "0.375"},
            {"from": 151, "through": 300, "inside_gutter_in": "0.5", "outside_no_bleed_in": "0.25", "outside_with_bleed_in": "0.375"},
            {"from": 301, "through": 500, "inside_gutter_in": "0.625", "outside_no_bleed_in": "0.25", "outside_with_bleed_in": "0.375"},
            {"from": 501, "through": 550, "inside_gutter_in": "0.75", "outside_no_bleed_in": "0.25", "outside_with_bleed_in": "0.375"},
        ])
        self.assertEqual(hardcover["minimum_font_pt"], 7)
        self.assertIn("https://kdp.amazon.com/en_US/help/topic/G201834230", hardcover["source_urls"])
        self.assertIn("https://kdp.amazon.com/en_US/help/topic/GVBQ3CMEQW3W2VL6", hardcover["source_urls"])
        self.assertEqual(hardcover["barcode_box"]["size_in"], ["2", "1.2"])
        self.assertEqual(hardcover["barcode_box"]["minimum_from_bottom_in"], "0.76")
        self.assertEqual(hardcover["barcode_box"]["minimum_from_spine_hinge_in"], "0.25")
        self.assertEqual(hardcover["spine_factor_in_per_page_by_paper"], {
            "white": None, "cream": None, "premium_color_white": None,
            "calculation": "KDP cover calculator/template generator returns the cover and spine dimensions for the selected trim, page count, paper, and ink.",
        })
        self.assertIsNone(hardcover["tac_limit_percent"])
        self.assertIn("PDF/X", hardcover["pdf_standard"])
        self.assertEqual(hardcover["safe_zone_in"]["cover_text_and_images_from_book_edge"], "0.635")
        self.assertEqual(hardcover["safe_zone_in"]["spine_hinge_width"], "0.4")
        self.assertEqual(hardcover["safe_zone_in"]["cover_wrap_past_front_cover"], "0.51")
        self.assertEqual(set(hardcover["unspecified_specs"]), {"spine_factor_in_per_page_by_paper", "tac_limit_percent"})

    def test_ingramspark_profile_keeps_documented_specs_and_explicit_gaps(self):
        ingram = next(row for row in self.printers["printers"] if row["id"] == "ingramspark-print-book")
        self.assertEqual(ingram["binding_options"], ["perfect-bound paperback", "case laminate hardcover"])
        self.assertEqual(ingram["bleed_in"], {
            "interior_trim_edges": "0.125", "interior_bind_edge": "0",
            "paperback_cover_edges": "0.125", "case_laminate_cover_wrap": "0.625",
        })
        self.assertEqual([item["size"] for item in ingram["trim_sizes_in"]], [["5", "7"], ["5", "8"], ["5.5", "8.5"], ["6", "9"], ["8.5", "11"]])
        self.assertEqual(ingram["gutter_in"], "0.5")
        self.assertEqual(ingram["margin_bands_by_page_count"], [{
            "from": None, "through": None, "outer_and_inside_recommended_minimum_in": "0.5",
            "bind_side_additional_white_strip_in": "0.125", "scope": "One recommendation; the guide does not publish page-count bands.",
        }])
        self.assertEqual(ingram["spine_dimensions_method"], "Use the IngramSpark Weight and Spine Width Calculator or the ISBN-specific cover template; no paper-specific factor is published in the checked file guide.")
        self.assertEqual(ingram["barcode_box"]["size_in"], ["1.75", "1"])
        self.assertEqual(ingram["barcode_box"]["placement"], "keep clear on back cover; IngramSpark places barcode if publisher does not supply it")
        self.assertEqual(ingram["tac_limit_percent"], 240)
        self.assertIn("recommended", ingram["tac_limit_kind"])
        self.assertEqual(ingram["pdf_standard"], ["PDF/X-1a:2001", "PDF/X-3:2002"])
        self.assertEqual(ingram["safe_zone_in"]["cover_type_safety_from_trim"], "0.25")
        self.assertEqual(ingram["safe_zone_in"]["text_block_margin_recommended"], "0.5")
        self.assertEqual(ingram["safe_zone_in"]["hardcover_edge_safety_from_board_edge"], "0.25")
        self.assertIsNone(ingram["spine_factor_in_per_page_by_paper"])
        self.assertIsNone(ingram["minimum_font_pt"])
        self.assertEqual(set(ingram["unspecified_specs"]), {"spine_factor_in_per_page_by_paper", "minimum_font_pt"})

    def test_short_run_default_is_a_concrete_sourced_mixam_product(self):
        rows = {row["id"]: row for row in self.printers["printers"]}
        self.assertEqual(set(rows), {"ingramspark-print-book", "mixam-short-run-saddle-stitch-5x7"})
        mixam = rows["mixam-short-run-saddle-stitch-5x7"]
        self.assertEqual(mixam["binding_options"], ["saddle stitch (staple)"])
        self.assertEqual(mixam["trim_sizes_in"], [["5", "7"]])
        self.assertEqual((mixam["page_count_bands_by_paper"][0]["from"],
                          mixam["page_count_bands_by_paper"][0]["through"]), (4, 96))
        self.assertEqual(mixam["bleed_in"]["interior_all_trim_edges"], "0.125")
        self.assertEqual(mixam["safe_zone_in"]["minimum_from_trim"], "0.2")
        self.assertEqual(mixam["safe_zone_in"]["recommended_from_trim"], "0.25")
        self.assertEqual(mixam["safe_zone_in"]["recommended_from_binding"], "0.5")
        self.assertEqual(mixam["margin_bands_by_page_count"][0]["recommended_outer_margin_in"], "0.25")
        self.assertEqual(mixam["margin_bands_by_page_count"][0]["recommended_bind_side_margin_in"], "0.5")
        self.assertEqual(mixam["page_count_bands_by_paper"], [
            {"paper": "satin", "weights_lb_text": [70, 80, 100], "from": 4, "through": 96},
            {"paper": "gloss", "weights_lb_text": [70, 80, 100], "from": 4, "through": 96},
            {"paper": "uncoated", "weights_lb_text": [50, 60, 70, 80, 100], "from": 4, "through": 96},
            {"paper": "recycled-uncoated", "weights_lb_text": [60], "from": 4, "through": 96},
            {"paper": "recycled-uncoated", "weights_lb_text": [70, 80], "from": 4, "through": 68},
            {"paper": "recycled-uncoated", "weights_lb_text": [100], "from": 4, "through": 48},
        ])
        self.assertEqual(mixam["color_space"], "CMYK")
        self.assertEqual(mixam["cover_page_count"], 4)
        self.assertIn("order-specific template", mixam["pdf_input"])
        for field in ("gutter_in", "spine_factor_in_per_page_by_paper", "minimum_font_pt", "barcode_box", "tac_limit_percent", "pdf_standard"):
            self.assertIsNone(mixam[field], field)
            self.assertIn(field, mixam["unspecified_specs"])

    def test_every_profile_is_dated_and_links_only_to_official_vendors(self):
        for row in self.platforms["platforms"] + self.printers["printers"]:
            with self.subTest(profile=row["id"]):
                self.assertTrue({
                    "bleed_in", "trim_sizes_in", "margin_bands_by_page_count",
                    "spine_factor_in_per_page_by_paper", "minimum_font_pt", "barcode_box",
                    "tac_limit_percent", "pdf_standard", "safe_zone_in", "unspecified_specs",
                } <= row.keys())
                self.assertEqual(row["checked_on"], CHECKED_ON)
                self.assertTrue(row["source"])
                self.assertTrue(row["source_urls"])
                for url in [row["source"], *row["source_urls"]]:
                    host = urlparse(url).hostname or ""
                    self.assertTrue(any(host == domain or host.endswith("." + domain)
                                        for domain in ("amazon.com", "kdp.amazon.com", "ingramspark.com", "mixam.com")), url)

    def test_every_explicit_null_has_a_field_specific_reason(self):
        for row in self.platforms["platforms"] + self.printers["printers"]:
            with self.subTest(profile=row["id"]):
                reasons = row.get("unspecified_specs", {})
                for field, value in row.items():
                    if value is None:
                        self.assertTrue(reasons.get(field), f"{row['id']}.{field} needs a reason")
                    elif isinstance(value, dict) and any(item is None for item in value.values()):
                        self.assertTrue(reasons.get(field), f"{row['id']}.{field} null members need a reason")
                    elif isinstance(value, list):
                        for index, item in enumerate(value):
                            if isinstance(item, dict) and any(member is None for member in item.values()):
                                self.assertTrue(item.get("scope"), f"{row['id']}.{field}[{index}] null members need a reason")

    def test_wrap_behavior_reads_vendor_values_from_the_selected_profile(self):
        legacy_assignments = re.compile(r"^\s*(?:BLEED_IN\s*=\s*0\.125|SPINE_FACTORS\s*=)", re.MULTILINE)
        for path in ENGINE.rglob("*.py"):
            with self.subTest(path=path.relative_to(ENGINE)):
                self.assertIsNone(legacy_assignments.search(path.read_text(encoding="utf-8")), str(path))

        source = (ENGINE / "cover_composer.py").read_text(encoding="utf-8")
        self.assertIn("calculate_cover_dimensions(_paperback_profile()", source)
        calculator = (ENGINE / "platforms.py").read_text(encoding="utf-8")
        for data_access in (
            'profile["bleed_in"]["cover_trim_edges"]',
            'profile["minimum_cover_page_count"]',
            'profile["minimum_pages_for_spine_text"]',
            'profile["spine_factor_in_per_page_by_paper"]',
            'profile.get("trim_sizes_in", [])',
            'profile.get("custom_trim_range_in", {})',
        ):
            with self.subTest(data_access=data_access):
                self.assertIn(data_access, calculator)
        self.assertIn('_paperback_profile()["barcode_box"]', source)
        self.assertIn('barcode["suggested_size_in"]', source)
        self.assertIn('barcode["minimum_clearance_from_spine_and_trim_in"]', source)

        spec = importlib.util.spec_from_file_location("bk36_cover_composer", ENGINE / "cover_composer.py")
        module = importlib.util.module_from_spec(spec)
        sys.modules[spec.name] = module
        spec.loader.exec_module(module)
        profile = deepcopy(self.platforms["platforms"][0])
        profile["bleed_in"]["cover_trim_edges"] = "0.2"
        profile["minimum_cover_page_count"] = 25
        profile["minimum_pages_for_spine_text"] = 82
        profile["spine_factor_in_per_page_by_paper"]["white"] = "0.003"
        with patch.object(module, "_paperback_profile", return_value=profile):
            result = module.cover_dimensions(82, 6, 9, "white")
            self.assertEqual(result["bleed_in"], Decimal("0.2"))
            self.assertEqual(result["spine_width_in"], Decimal("0.246"))
            self.assertTrue(result["spine_text_allowed"])
            self.assertFalse(module.cover_dimensions(81, 6, 9, "white")["spine_text_allowed"])
            with self.assertRaises(ValueError):
                module.cover_dimensions(24, 6, 9, "white")
        with patch.object(module, "_paperback_profile", return_value=module._paperback_profile()):
            self.assertTrue(module.cover_dimensions(79, 6, 9, "white")["spine_text_allowed"])
            self.assertFalse(module.cover_dimensions(78, 6, 9, "white")["spine_text_allowed"])


if __name__ == "__main__":
    unittest.main()
