"""The requirement registry selects actual, isolated browser checks."""
from pathlib import Path
from unittest import TestCase

from browser_suite import browser_cases, case_env


class BrowserSuiteTest(TestCase):
    def test_selects_one_shared_journey_and_includes_clip_coverage(self):
        cases = browser_cases()
        self.assertEqual(cases["journeys.py"], ["IMG-P0-021", "IMG-P0-023"])
        self.assertIn("IMG-P0-022", cases["studio_clip.py"])
        self.assertIn("IMG-P0-022", cases["studio_tools.py"])
        self.assertIn("IMG-P0-022", cases["studio_finish.py"])
        self.assertFalse({"tryout.py", "purchase.py", "tour.py"} & cases.keys())

    def test_a_stale_environment_cannot_change_the_selected_scenario(self):
        old = {"IMAGE_TOOLS_TEST_SCRIPT": "old.py", "IMAGE_TOOLS_TEST_BUNDLE": "/old",
               "IMAGE_TOOLS_TRYOUT_ROOT": "/private", "IMAGE_TOOLS_SCALE": "1",
               "IMAGE_TOOLS_MODEL_AUTO_ACQUIRE": "true", "IMAGE_TOOLS_COLD": "1",
               "IMAGE_TOOLS_TEST_SHOP": "https://example.invalid", "CHROME": "/chrome"}
        env = case_env(old, Path("/built"), "journeys.py")
        self.assertEqual(env["IMAGE_TOOLS_TEST_BUNDLE"], "/built")
        self.assertTrue(env["IMAGE_TOOLS_TEST_SCRIPT"].endswith("/browser/journeys.py"))
        self.assertEqual(env["IMAGE_TOOLS_MODEL_AUTO_ACQUIRE"], "false")
        self.assertNotIn("IMAGE_TOOLS_TRYOUT_ROOT", env)
        self.assertNotIn("IMAGE_TOOLS_SCALE", env)
        self.assertEqual(env["CHROME"], "/chrome")
        indexed = case_env(old, Path("/built"), "scale.py")
        self.assertEqual(indexed["IMAGE_TOOLS_SCALE"], "1")
        self.assertNotIn("IMAGE_TOOLS_COLD", indexed)
        self.assertNotIn("IMAGE_TOOLS_TEST_SHOP", indexed)

    def test_shared_build_runs_each_case_even_when_the_first_fails(self):
        from contextlib import redirect_stdout
        from io import StringIO
        import json
        import subprocess
        from unittest.mock import patch
        from browser_suite import execute

        calls = []

        def run(command, **options):
            calls.append((command, options))
            if len(calls) == 4:
                root = Path(options["env"]["TMPDIR"])
                self.assertEqual(root, Path(options["env"]["GOTMPDIR"]))
                (root / "unreaped-catalog.db").write_text("fixture")
            elif len(calls) == 5:
                self.assertFalse(Path(calls[3][1]["env"]["GOTMPDIR"]).exists())
            return subprocess.CompletedProcess(command, 1 if len(calls) == 4 else 0)

        output = StringIO()
        with patch("browser_suite.subprocess.run", run), redirect_stdout(output):
            self.assertEqual(execute({"scale.py": ["small"], "activity.py": ["large"]}), 1)
        result = json.loads(output.getvalue())
        self.assertEqual([row["passed"] for row in result.values()], [False, True])
        self.assertEqual(len(calls), 5)
        api_path = calls[1][0][3]
        self.assertTrue(Path(api_path).is_absolute())
        self.assertEqual(calls[3][0], calls[4][0])
        self.assertEqual(calls[3][0][-2:], ["-browser-api", api_path])
        self.assertEqual(calls[3][1]["env"]["IMAGE_TOOLS_SCALE"], "1")
        self.assertNotIn("IMAGE_TOOLS_SCALE", calls[4][1]["env"])
        self.assertTrue(calls[4][1]["env"]["IMAGE_TOOLS_TEST_SCRIPT"].endswith("/activity.py"))
