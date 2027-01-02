import unittest

from audio_replay_coverage import assess, lost_units
import test_audio_replay


class Coverage(unittest.TestCase):
    def test_counts_and_aliases(self):
        aliases = {"time": ["six fifteen", "6:15"]}
        self.assertEqual(lost_units("Go at six fifteen", "Go at 6:15 now",
                                   "Go at six fifteen", aliases), 0)
        self.assertEqual(lost_units("go go", "go go now", "go", aliases), 1)
        self.assertEqual(lost_units("go", "go go", "go", aliases), 0)

    def test_detects_omissions_and_new_flags_on_already_wrong_text(self):
        fixture = test_audio_replay.SpeakerReplay()
        fixture.setUp()
        plan = fixture.plan
        plan["aliases"] = {"wait": ["wait"], "staff": ["staff"]}
        case = plan["cases"][2]
        case.update(reference="Do not apply to temporary staff.", other="Apply to temporary staff.")
        for r in fixture.rows:
            if r["id"] == "overlap":
                r["channels"][0]["text"] = ("Do not apply to temporary staff today."
                                             if r["arm"] == "baseline" else "Apply to staff.")
        report = assess(plan, iter(fixture.rows))
        self.assertEqual(report["cases"][2]["lost_reference_units"], 3)
        self.assertIn("lost_negation", report["cases"][2]["introduced"])
        self.assertIn("reference_coverage_loss", report["groups"]["dev"]["rejections"])
        self.assertNotIn("lost_reference_units", report["cases"][1])
        fixture.rows[0]["channels"][0]["verified_sha256"] = "d"*64
        with self.assertRaisesRegex(ValueError, "signals differ"):
            assess(plan, fixture.rows)
