"""The requirement registry selects actual, isolated browser checks."""
from pathlib import Path
from unittest import TestCase

from browser_suite import browser_cases, case_env


class BrowserSuiteTest(TestCase):
    def test_selects_one_shared_journey_and_includes_clip_coverage(self):
        cases = browser_cases()
        self.assertEqual(cases["journeys.py"], ["IMG-P0-021", "IMG-P0-023"])
        self.assertIn("IMG-P0-022", cases["studio_clip.py"])
        self.assertFalse({"tryout.py", "purchase.py", "tour.py"} & cases.keys())

    def test_a_stale_environment_cannot_change_the_selected_scenario(self):
        old = {"IMAGE_TOOLS_TEST_SCRIPT": "old.py", "IMAGE_TOOLS_TEST_BUNDLE": "/old",
               "IMAGE_TOOLS_TRYOUT_ROOT": "/private", "IMAGE_TOOLS_SCALE": "1",
               "IMAGE_TOOLS_MODEL_AUTO_ACQUIRE": "true", "CHROME": "/chrome"}
        env = case_env(old, Path("/built"), "journeys.py")
        self.assertEqual(env["IMAGE_TOOLS_TEST_BUNDLE"], "/built")
        self.assertTrue(env["IMAGE_TOOLS_TEST_SCRIPT"].endswith("/browser/journeys.py"))
        self.assertEqual(env["IMAGE_TOOLS_MODEL_AUTO_ACQUIRE"], "false")
        self.assertNotIn("IMAGE_TOOLS_TRYOUT_ROOT", env)
        self.assertNotIn("IMAGE_TOOLS_SCALE", env)
        self.assertEqual(env["CHROME"], "/chrome")
        self.assertEqual(case_env({}, Path("/built"), "scale.py")["IMAGE_TOOLS_SCALE"], "1")
