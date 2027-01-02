"""Book Studio consumes the shared asset-generation route/style composer."""
from __future__ import annotations

from pathlib import Path
import sys
import unittest

ENGINE = Path(__file__).resolve().parents[2] / "src/book_studio/engine"
if str(ENGINE) not in sys.path:
    sys.path.insert(0, str(ENGINE))

from art_directions import compose_directions


class ArtDirectionBridgeTests(unittest.TestCase):
    def test_default_cover_brief_produces_multiple_distinct_style_directions(self) -> None:
        first = compose_directions(
            "cover",
            title="A Place Out of the Rain",
            subject="a child making room for a small moth in a rainy garden",
            book_type="picture-book",
            seed=7,
        )
        again = compose_directions(
            "cover",
            title="A Place Out of the Rain",
            subject="a child making room for a small moth in a rainy garden",
            book_type="picture-book",
            seed=7,
        )
        self.assertEqual(first, again)
        self.assertEqual(first["count"], 3)
        self.assertEqual(len(first["variants"]), 3)
        self.assertEqual(len({v["style_id"] for v in first["variants"]}), 3)
        for variant in first["variants"]:
            self.assertIn("no lettering", variant["prompt"])
            self.assertTrue(variant["route"]["why"])
            self.assertIn("live-type-composition", variant["post_routes"])
            self.assertTrue(variant["aesthetic_refs"])

    def test_illustration_direction_can_pin_form_and_keep_other_defaults(self) -> None:
        result = compose_directions(
            "illustration",
            title="Field Notes",
            subject="a quiet woodland path after rain",
            count=1,
            seed=4,
            styles=["gouache-picturebook-illustration"],
            sets={"palette": "twilight-cool"},
            keep_defaults=True,
            placement="spread",
            trim_width_in=8.5,
            trim_height_in=8.5,
        )
        variant = result["variants"][0]
        self.assertEqual(variant["form"]["palette"]["option"], "twilight-cool")
        self.assertEqual(variant["form"]["palette"]["source"], "set")
        self.assertEqual(variant["output"]["width_px"], 1536)
        self.assertEqual(variant["output"]["height_px"], 768)
        self.assertEqual(variant["route"]["id"], "image-tools-ai")
        self.assertIn("book-art-illustration", variant["image_tools"]["command"])


    def test_unset_form_axes_are_sampled_once_across_scenes(self):
        from art_directions import compose_illustration_plan
        plan = compose_illustration_plan(
            title="Rain", style="paper-cut-collage-illustration",
            spreads=[{"id": str(i), "scene": f"scene {i}"} for i in range(4)],
        )
        forms = [{key: axis["option"] for key, axis in item["form"].items()} for item in plan["items"]]
        self.assertTrue(forms[0])
        self.assertTrue(all(form == forms[0] for form in forms))

    def test_illustration_plan_assigns_unique_scenes_with_stable_seeds_and_shared_style(self) -> None:
        from art_directions import compose_illustration_plan
        plan = compose_illustration_plan(
            title="A Place Out of the Rain",
            style="gouache-picturebook-illustration",
            seed=9,
            book_type="picture-book",
            sets={"palette": "sunny-garden", "lighting": "golden-side", "surface": "pencil-gouache"},
            keep_defaults=True,
            trim_width_in=8.5,
            trim_height_in=8.5,
            cast="the same peach-winged moth and dark-haired child",
            spreads=[
                {"id": "spread-01", "page_type": "FB", "scene": "the moth on a rainy window at night"},
                {"id": "spread-02", "page_type": "HP", "scene": "the moth above an empty clay flowerpot"},
            ],
        )
        again = compose_illustration_plan(
            title="A Place Out of the Rain",
            style="gouache-picturebook-illustration",
            seed=9,
            book_type="picture-book",
            sets={"palette": "sunny-garden", "lighting": "golden-side", "surface": "pencil-gouache"},
            keep_defaults=True,
            trim_width_in=8.5,
            trim_height_in=8.5,
            cast="the same peach-winged moth and dark-haired child",
            spreads=[
                {"id": "spread-01", "page_type": "FB", "scene": "the moth on a rainy window at night"},
                {"id": "spread-02", "page_type": "HP", "scene": "the moth above an empty clay flowerpot"},
            ],
        )
        self.assertEqual(plan, again)
        self.assertEqual(plan["unique_scene_count"], 2)
        self.assertEqual(len({item["seed"] for item in plan["items"]}), 2)
        self.assertTrue(all(item["style_id"] == "gouache-picturebook-illustration" for item in plan["items"]))
        self.assertTrue(all(item["form"]["palette"]["source"] == "set" for item in plan["items"]))
        self.assertTrue(all("the same peach-winged moth" in item["prompt"] for item in plan["items"]))
        self.assertTrue(all(item["output"]["print_box_in"] == {"width": 17.0, "height": 8.5} for item in plan["items"]))
        with self.assertRaisesRegex(ValueError, "scene_duplicate"):
            compose_illustration_plan(
                title="A Place Out of the Rain", style="gouache-picturebook-illustration",
                spreads=[{"id": "a", "scene": "same"}, {"id": "b", "scene": "Same"}],
            )

if __name__ == "__main__":
    unittest.main()
