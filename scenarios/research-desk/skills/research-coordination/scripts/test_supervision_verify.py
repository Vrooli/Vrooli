"""Canaries for the finite recommendation contract checked by Lean."""

from pathlib import Path
import sys
from tempfile import TemporaryDirectory
import unittest

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).resolve().parent))
import supervision_verify as verifier  # noqa: E402


class SupervisionVerifierTest(unittest.TestCase):
    def attest(self, **kwargs):
        try:
            return verifier.attest(**kwargs)
        except verifier.runner.VerificationUnavailable as exc:
            self.skipTest(str(exc))

    def test_selector_agrees_for_every_input(self):
        receipt = self.attest()
        self.assertEqual(receipt["status"], "verified")
        self.assertEqual(receipt["inputs"], 864)
        self.assertEqual(len(receipt["axiom_audit"]), len(verifier.THEOREMS))
        self.assertEqual(receipt["time_canaries"], [
            "cap exhaustion", "same-mode fallback renewal", "cause-switch cumulative allocation",
            "earlier evidence expiry", "fallback refusal", "unknown pace",
            "parent allowance fallback", "invalid prior history", "strict fallback allowance end",
            "goal/mode history binding", "Optimize discriminator continuation",
            "non-Optimize discriminator refusal",
        ])
        self.assertIn(
            "'Supervision.TimeAuthorization.allTimeCanariesValid' does not depend on any axioms",
            receipt["axiom_audit"],
        )

    def test_impossible_monitor_and_recover_outputs_are_refused(self):
        original = verifier.SELECTOR.read_text(encoding="utf-8")
        mutations = (
            (
                'if runtime == "failed":\n        decision = ("recover", "confirmed_execution_failure", True)',
                'if runtime == "unknown":\n'
                '        decision = ("monitor", "verified_target", True)\n'
                '    elif runtime == "failed":\n'
                '        decision = ("recover", "confirmed_execution_failure", True)',
                "Mode.monitor",
            ),
            (
                'if runtime == "failed":',
                'if runtime != "healthy":',
                "Mode.recover",
            ),
            (
                'if prior_bounded_probe and decision[1] == "bounded_ambition_probe":',
                'if False and decision[1] == "bounded_ambition_probe":',
                "Trigger.bounded_ambition_probe",
            ),
        )
        with TemporaryDirectory() as temp:
            changed = Path(temp) / "supervision_policy.py"
            for anchor, replacement, invalid_mode in mutations:
                with self.subTest(invalid_mode=invalid_mode):
                    self.assertIn(anchor, original)
                    changed.write_text(original.replace(anchor, replacement, 1), encoding="utf-8")
                    with self.assertRaises(verifier.runner.VerificationError) as failure:
                        self.attest(selector_path=changed)
                    if invalid_mode.startswith("Trigger."):
                        self.assertTrue(any(
                            "true" in row and invalid_mode in row for row in failure.exception.failing
                        ), failure.exception)
                    else:
                        self.assertTrue(any(
                            "Runtime.unknown" in row and invalid_mode in row
                            for row in failure.exception.failing
                        ), failure.exception)


if __name__ == "__main__":
    unittest.main()
