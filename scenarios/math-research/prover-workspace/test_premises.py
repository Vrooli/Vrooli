#!/usr/bin/env python3
"""Exercise premise discovery through a pinned draft with network access disabled."""

import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

from prepare import read_profile


WORKSPACE = Path(__file__).resolve().parent
TARGET = """import Mathlib.MeasureTheory.Function.Jacobian
import Mathlib.Combinatorics.SimpleGraph.Diam

def MathResearchTarget.Goal : Prop :=
  ∀ {V : Type} (G : SimpleGraph V) (u v : V), G.edist u v ≤ G.eccent u
"""
CHECKS = """
#check MeasureTheory.integral_image_eq_integral_abs_det_fderiv_smul
#check SimpleGraph.radius_le_eccent
#check SimpleGraph.edist_le_eccent

#find SimpleGraph.radius ?G ≤ SimpleGraph.eccent ?G _
#find SimpleGraph.edist ?G ?u _ ≤ SimpleGraph.eccent ?G ?u
#find (_ : Nat) = _

/-- error: Unknown constant `SimpleGraph.missing_premise` -/
#guard_msgs in
#check SimpleGraph.missing_premise

opaque MissingPremise : Prop := False
#guard_msgs in
#find MissingPremise

example : MathResearchTarget.Goal := by
  intro V G u v
  exact?
"""


class TestPinnedPremises(unittest.TestCase):
    def run_offline(self, root: Path, cwd: Path, *command: str) -> str:
        result = subprocess.run(
            ["bwrap", "--unshare-all", "--ro-bind", "/", "/", "--bind", str(root), str(root),
             "--proc", "/proc", "--dev", "/dev", "--", *command],
            cwd=cwd, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, timeout=120,
        )
        self.assertEqual(result.returncode, 0, result.stdout)
        return result.stdout

    def test_search_checks_and_explicit_proof(self):
        profile_name = os.environ.get("MATH_RESEARCH_TEST_PROVER_PROFILE", "")
        lake = read_profile(profile_name)["lake"]
        with tempfile.TemporaryDirectory(prefix="math-research-premises-") as tmp:
            root = Path(tmp)
            target = root / "Target.lean"
            target.write_text(TARGET, encoding="utf-8")
            proof = root / "Proof.lean"
            proof.write_text("by\n  intro V G u v\n  exact SimpleGraph.edist_le_eccent\n", encoding="utf-8")
            draft = root / "draft"
            self.run_offline(
                root, root, sys.executable, str(WORKSPACE / "prepare.py"), str(target), str(draft),
                "--proof", str(proof), "--profile", profile_name,
            )
            self.run_offline(root, draft, lake, "build", "MathResearchTarget")

            scratch = draft / "Premises.lean"
            with scratch.open("a", encoding="utf-8") as handle:
                handle.write(CHECKS)
            output = self.run_offline(root, draft, lake, "env", "lean", "--json", scratch.name)
            messages = [json.loads(line) for line in output.splitlines()]
            lines = scratch.read_text(encoding="utf-8").splitlines()

            def at(command: str) -> list[str]:
                line = lines.index(command) + 1
                return [message["data"] for message in messages if message["pos"]["line"] == line]

            jacobian, = at("#check MeasureTheory.integral_image_eq_integral_abs_det_fderiv_smul")
            self.assertIn("HasFDerivWithinAt", jacobian)
            self.assertIn("Set.InjOn", jacobian)
            self.assertIn("IsAddHaarMeasure", jacobian)
            for name in ("SimpleGraph.radius_le_eccent", "SimpleGraph.edist_le_eccent"):
                self.assertTrue(at(f"#check {name}")[0].startswith(name))
            self.assertTrue(any(text.startswith("SimpleGraph.radius_le_eccent:")
                                for text in at("#find SimpleGraph.radius ?G ≤ SimpleGraph.eccent ?G _")))
            self.assertTrue(any(text.startswith("SimpleGraph.edist_le_eccent:")
                                for text in at("#find SimpleGraph.edist ?G ?u _ ≤ SimpleGraph.eccent ?G ?u")))
            broad = at("#find (_ : Nat) = _")
            self.assertEqual(len(broad), 21)
            self.assertEqual(broad[-1], "maximum number of search results reached")
            self.assertIn("exact SimpleGraph.edist_le_eccent", at("  exact?")[0])

            self.assertEqual((draft / "MathResearchTarget.lean").read_bytes(), target.read_bytes())
            self.run_offline(root, draft, lake, "env", "lean", "-DwarningAsError=true", "Draft.lean")


if __name__ == "__main__":
    unittest.main()
