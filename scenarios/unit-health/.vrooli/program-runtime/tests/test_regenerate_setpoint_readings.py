"""The readings generator writes its own file and never edits the skill that owns the rows."""
import importlib.util
import sys
import tempfile
import unittest
from pathlib import Path

sys.dont_write_bytecode = True
SCRIPT = Path(__file__).resolve().parents[3] / "scripts" / "regenerate-setpoint-readings.py"
spec = importlib.util.spec_from_file_location("regenerate_setpoint_readings", SCRIPT)
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)


class RegenerateSetpointReadings(unittest.TestCase):
    def run_once(self, table_rows, envelope_rows):
        work = Path(tempfile.mkdtemp())
        skill = work / "SKILL.md"
        text = "### 2. Setpoint\n\n| Row | Sensor | Band |\n|---|---|---|\n" + "".join(
            f"| {name} | sensor | band |\n" for name in table_rows) + "\n### 3. Sensors\n"
        skill.write_text(text)
        out = work / "readings.md"
        rows = [{"row": name, "reading": {"a": 1}, "in_band": None} for name in envelope_rows]
        module.rewrite(skill, {"signals": {"rows": rows}}, "2026-11-20", out)
        self.assertEqual(text, skill.read_text())
        return out.read_text()

    def test_readings_are_written_in_table_order_and_state_the_missing_band(self):
        got = self.run_once(["b-row", "a-row"], ["a-row", "b-row"])
        self.assertLess(got.index("| b-row |"), got.index("| a-row |"))
        self.assertEqual(2, got.count('2026-11-20: {"a":1} (no band; target undecided)'))

    def test_a_row_the_table_lacks_is_refused(self):
        with self.assertRaisesRegex(ValueError, "no row for: new"):
            self.run_once(["old"], ["old", "new"])

    def test_a_row_the_envelope_lacks_is_refused(self):
        with self.assertRaisesRegex(ValueError, "does not report setpoint rows: gone"):
            self.run_once(["old", "gone"], ["old"])


if __name__ == "__main__":
    unittest.main()
