"""Formal examples and boundaries for profile-backed print dimensions."""
from decimal import Decimal
from pathlib import Path
import sys
import unittest


ENGINE = Path(__file__).resolve().parents[2] / "src/book_studio/engine"
sys.path.insert(0, str(ENGINE))
from layout import resolve_print_layout
from platforms import _profiles, calculate_cover_dimensions, inside_gutter


PROFILE_ID = "kdp-paperback-us"


class PlatformCalculatorTests(unittest.TestCase):
    def setUp(self):
        self.profile = _profiles(PROFILE_ID)

    def test_published_eight_by_ten_premium_colour_example(self):
        result = calculate_cover_dimensions(self.profile, 32, "8", "10", "premium_color")
        self.assertEqual(result["spine_width_in"], Decimal("0.075"))
        self.assertEqual(result["wrap_width_in"], Decimal("16.325"))
        self.assertEqual(result["wrap_height_in"], Decimal("10.25"))

    def test_gutter_selection_at_each_page_count_band_boundary(self):
        expected = {
            24: Decimal("0.375"), 150: Decimal("0.375"),
            151: Decimal("0.5"), 300: Decimal("0.5"),
            301: Decimal("0.625"), 500: Decimal("0.625"),
            501: Decimal("0.75"), 700: Decimal("0.75"),
            701: Decimal("0.875"), 828: Decimal("0.875"),
        }
        for pages, gutter in expected.items():
            with self.subTest(pages=pages):
                self.assertEqual(inside_gutter(self.profile, pages), gutter)

    def test_78_79_80_page_signature_and_spine_thresholds(self):
        for pages in (78, 79, 80):
            with self.subTest(pages=pages):
                wrap = calculate_cover_dimensions(self.profile, pages, "8", "10", "premium_color")
                self.assertEqual(wrap["spine_text_allowed"], pages >= 79)
                for method in ("pod", "offset"):
                    if pages == 80:
                        self.assertEqual(resolve_print_layout(PROFILE_ID, pages, method)["total_pages"], 80)
                    else:
                        with self.assertRaisesRegex(ValueError, "book_print_page_count_invalid"):
                            resolve_print_layout(PROFILE_ID, pages, method)
                        multiple = 4 if method == "pod" else 8
                        blanks = (-pages) % multiple
                        planned = resolve_print_layout(
                            PROFILE_ID, pages, method,
                            {"append": blanks, "placement": "end", "reason": "complete print signature"},
                        )
                        self.assertEqual(planned["total_pages"], 80)

    def test_decimal_result_does_not_round_through_binary_float(self):
        result = calculate_cover_dimensions(self.profile, 32, "8", "10", "premium_color")
        self.assertIs(type(result["spine_width_in"]), Decimal)
        exact_spine = Decimal("32") * Decimal("0.002347")
        self.assertEqual(result["spine_width_in"], exact_spine.quantize(Decimal("0.001")))


if __name__ == "__main__":
    unittest.main()
