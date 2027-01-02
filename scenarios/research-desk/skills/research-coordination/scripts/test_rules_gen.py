"""Tests for rules_gen.py: the generated vocabulary files are current, and a stale one is named. Run: python3 -I test_rules_gen.py."""

from __future__ import annotations

import io
import json
import subprocess
import sys
import tempfile
import unittest
from contextlib import redirect_stdout
from fractions import Fraction
from pathlib import Path
from unittest import mock

sys.dont_write_bytecode = True
HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import rules_gen  # noqa: E402
from research_model import rules  # noqa: E402


class Generated(unittest.TestCase):
    def test_every_generated_file_is_current(self):
        done = subprocess.run([sys.executable, "-I", "-B", str(HERE / "rules_gen.py"), "--check"],
                              capture_output=True, text=True, timeout=120)
        self.assertEqual((done.returncode, done.stdout, done.stderr), (0, "", ""))

    def test_a_stale_file_is_named_and_nothing_is_written(self):
        with tempfile.TemporaryDirectory() as tmp:
            stale = Path(tmp) / "rules.py"
            stale.write_text("SHAPES = ('climb', 'define')\n")
            outputs = ((stale, rules_gen.python), *rules_gen.OUTPUTS[1:])
            with mock.patch.object(rules_gen, "OUTPUTS", outputs), redirect_stdout(io.StringIO()) as out:
                self.assertEqual(rules_gen.main(["--check"]), 1)
            self.assertEqual(out.getvalue(), f"stale: {stale} (run scripts/rules_gen.py)\n")
            self.assertEqual(stale.read_text(), "SHAPES = ('climb', 'define')\n")

    def test_the_evaluator_reads_each_registry_once(self):
        data = json.loads(rules_gen.RULES.read_text(encoding="utf-8"))
        item_states = json.loads(rules_gen.ITEM_STATES.read_text(encoding="utf-8"))
        interventions = json.loads(rules_gen.INTERVENTIONS.read_text(encoding="utf-8"))
        ids = {name: [v["id"] for v in block["values"]] for name, block in data["vocabulary"].items()}
        self.assertEqual(list(rules.SHAPES), ids["shape"])
        self.assertEqual(list(rules.MOVES), ids["move"])
        self.assertNotIn("define", rules.SHAPES)
        self.assertIn("handed-over", rules.TERMINAL)
        self.assertEqual(rules.MOVE_RUNG["raise-bar"], 6)
        self.assertEqual(list(rules.INTERVENTIONS), [row["id"] for row in interventions["rules"]])
        self.assertEqual([rules.INTERVENTION_PRIORITY[rule] for rule in rules.INTERVENTIONS],
                         list(range(1, len(interventions["rules"]) + 1)))
        self.assertEqual(set(rules.INTERVENTION_BUCKETS), set(interventions["buckets"]))
        self.assertEqual(rules.INTERVENTION_PREDICATE,
                         {row["id"]: row["predicate"] for row in interventions["rules"]})
        self.assertEqual(rules.INSTRUCTION, {row["id"]: row["action"] for row in interventions["rules"]})
        self.assertIn("def InterventionRule.action", rules_gen.lean(rules_gen.load()))
        self.assertEqual(list(rules.ITEM_STATES), [state["id"] for state in item_states["states"]])
        self.assertNotIn("item_state", data["vocabulary"])
        self.assertEqual(rules.TIE_WIDTH, Fraction(1, 2))


if __name__ == "__main__":
    unittest.main()
