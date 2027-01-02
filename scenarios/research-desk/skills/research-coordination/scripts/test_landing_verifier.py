"""Focused tests for exact command and retained package marker checks."""
import importlib.util
import re
import sys
import unittest
from pathlib import Path

SCRIPT_DIR = Path(__file__).resolve().parent
TEMPLATE = SCRIPT_DIR.parent / "templates" / "landing_verifier.py"
spec = importlib.util.spec_from_file_location("landing_verifier_template", TEMPLATE)
verifier = importlib.util.module_from_spec(spec)
spec.loader.exec_module(verifier)
sys.path.insert(0, str(SCRIPT_DIR))
import landing  # noqa: E402


class LandingVerifierCommandTest(unittest.TestCase):
    def test_command_is_literal_even_when_it_contains_regex_metacharacters(self):
        expected = "cd scenarios/search-hub/api && GOWORK=off go test -run '^((TestA|TestB))$' -count=1"
        self.assertTrue(verifier.command_matches(expected, expected))
        self.assertFalse(verifier.command_matches("cd scenarios/search-hub/api && GOWORK=off go test -run 'TestA' -count=1", expected))
        self.assertFalse(verifier.command_matches("x" + expected, expected))

    def test_landing_help_distinguishes_literal_commands_from_regex_requirements(self):
        help_text = landing.__doc__ or ""
        self.assertIn("exact shell command text (compared literally", help_text)
        self.assertIn("regex metacharacters are ordinary characters", help_text)
        self.assertIn("`checks[].require` and", help_text)
        self.assertIn("`artifacts[].require` are regular expressions", help_text)
        self.assertNotIn("\"command\": regex", help_text)

    def test_go_package_marker_matches_retained_actual_output_shape(self):
        pattern = r"ok\s+search-hub/internal/routing"
        output = "PASS\nok   search-hub/internal/routing\t0.018s\n"
        self.assertRegex(output, re.compile(pattern, re.MULTILINE))
        self.assertNotRegex(output, re.compile(r"ok\s+search-hub/api/internal/routing", re.MULTILINE))


if __name__ == "__main__":
    unittest.main()
