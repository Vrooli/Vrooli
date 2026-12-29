"""Fast contract checks for editable target text profiles."""
import copy
import json
import tempfile
import unittest
from pathlib import Path

from PIL import ImageChops
from text_profiles import collisions, validate_profiles
from visuals import Layout, frame

RUN = Path.home() / ".vrooli/research/topics/ai-video-production-and-funnels/runs/video-and-book-production-20261202/AV10/source"


class TextProfileTests(unittest.TestCase):
    def setUp(self):
        self.data = json.loads((RUN / "platform-profiles-v1.json").read_text())
        self.scene = json.loads((RUN / "board-rule-proof.json").read_text())["scenes"][0]

    def test_caption_cannot_cover_the_story_even_inside_safe_area(self):
        p = self.data["profiles"][0]
        scene = {"focus": [{"id": "hand", "rect": [.2,.4,.5,.6]}],
                 "overlays": [{"id": "caption", "rect": [.3,.5,.7,.6]}]}
        self.assertEqual(collisions(scene, p)["collisions"],
                         [{"kind": "covers_focus", "id": "hand", "overlay": "caption"}])
        scene["overlays"][0]["rect"] = [.3,.6,.7,.7]
        self.assertEqual(collisions(scene, p)["collisions"], [])
        scene["focus"][0]["rect"] = [.8,.4,.9,.5]
        self.assertEqual(collisions(scene, p)["collisions"][0]["kind"], "focus_behind_ui")

    def test_all_three_profiles_validate_and_title_fits_fixture_masks(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "profiles.json"
            path.write_text(json.dumps(self.data))
            profiles = validate_profiles(path)["profiles"]
        self.assertEqual({p["id"] for p in profiles},
                         {"tiktok-organic", "youtube-shorts", "youtube-landscape"})
        for profile in profiles:
            self.assertEqual(collisions(self.scene, profile)["collisions"], [])

    def test_planted_title_on_action_rail_is_detected(self):
        profile = copy.deepcopy(self.data["profiles"][0])
        profile["text"]["heading"]["box"] = [.88, .35, .98, .42]
        result = collisions(self.scene, profile)
        self.assertIn({"kind": "outside_safe_rect", "id": "safe_rect"}, result["collisions"])
        self.assertIn({"kind": "overlaps_ui", "id": "right-action-rail"}, result["collisions"])

    def test_unknown_font_rejected(self):
        broken = copy.deepcopy(self.data)
        broken["profiles"][0]["text"]["heading"]["font"] = "external-font"
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "profiles.json"
            path.write_text(json.dumps(broken))
            with self.assertRaisesRegex(ValueError, "font must be one of"):
                validate_profiles(path)

    def test_spring_heading_changes_position_without_source_recapture(self):
        profile = self.data["profiles"][0]
        project = {"id": "TEST", "series": "TEST"}
        early = frame(project, Layout(720, 1280), self.scene, 0, .2,
                      target_profile=profile).crop((0, 100, 650, 290))
        settled = frame(project, Layout(720, 1280), self.scene, 1, .2,
                        target_profile=profile).crop((0, 100, 650, 290))
        self.assertIsNotNone(ImageChops.difference(early, settled).getbbox())


if __name__ == "__main__":
    unittest.main()
