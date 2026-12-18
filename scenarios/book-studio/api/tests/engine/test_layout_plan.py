import json
from pathlib import Path
import unittest

from build_interior import build, format_trim
from layout import resolve_print_layout


ENGINE = Path(__file__).resolve().parents[2] / "src/book_studio/engine"
PROFILE = "kdp-paperback-us"


class PrintLayoutPlanTests(unittest.TestCase):
    def test_inside_margin_comes_from_the_selected_profile_page_band(self):
        self.assertEqual(resolve_print_layout(PROFILE, 24, "pod")["profile_inside_margin_in"], 0.375)
        self.assertEqual(resolve_print_layout(PROFILE, 152, "pod")["profile_inside_margin_in"], 0.5)

    def test_gutter_exclusion_is_applied_separately_from_profile_minimum(self):
        layout = resolve_print_layout(PROFILE, 24, "pod")
        self.assertEqual(layout["profile_inside_margin_in"], 0.375)
        self.assertEqual(layout["gutter_clearance_in"], 0.5)
        self.assertEqual(layout["applied_inside_margin_in"], 0.5)

    def test_thirty_page_source_fails_with_named_signature_reason(self):
        source = json.loads((ENGINE / "sources/BK3-source.json").read_text(encoding="utf-8"))
        source["print"] = {"pagination": {"content_pages": 30, "method": "pod"}}
        trim = format_trim("trade", source)
        with self.assertRaisesRegex(ValueError, "book_print_page_count_invalid: 30 pod pages"):
            build(source, trim_override=trim)

    def test_explicit_blank_plan_pads_to_pod_and_offset_signature_sizes(self):
        for method, multiple in (("pod", 4), ("offset", 8)):
            with self.subTest(method=method):
                layout = resolve_print_layout(
                    PROFILE, 30, method, {"append": 2, "placement": "end", "reason": "complete print signature"},
                )
                self.assertEqual(layout["total_pages"], 32)
                self.assertEqual(layout["total_pages"] % multiple, 0)
                self.assertEqual(layout["blank_pages"]["append"], 2)

    def test_layout_emits_mirrored_inside_margins_and_planned_blank_pages(self):
        source = json.loads((ENGINE / "sources/BK3-source.json").read_text(encoding="utf-8"))
        config = json.loads((ENGINE / "customizations/BK3.json").read_text(encoding="utf-8"))
        html = build(
            source, trim_override=format_trim("trade", source), customization=config,
            print_layout_plan={"content_pages": 30, "method": "pod", "blank_page_plan": {"append": 2, "placement": "end", "reason": "signature completion"}},
        )
        css = html.split("<style>", 1)[1].split("</style>", 1)[0]
        self.assertIn("@page:right { margin-left: 0.5in;", css)
        self.assertIn("@page:left { margin-left: 0.55in; margin-right: 0.5in; }", css)
        self.assertEqual(html.count('class="page intentional-blank"'), 2)


if __name__ == "__main__":
    unittest.main()
