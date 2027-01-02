"""The registry must replay legal lifecycle events and name an illegal transition."""

import sys
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from research_model.item_states import project  # noqa: E402


class ItemStates(unittest.TestCase):
    def test_legal_lifecycle_reaches_done(self):
        state, findings = project(["claim", "submit", "verify-pass"])
        self.assertEqual(state, "done")
        self.assertEqual(findings, [])

    def test_illegal_transition_is_a_named_finding_and_keeps_last_state(self):
        state, findings = project(["submit"])
        self.assertEqual(state, "open")
        self.assertEqual(findings, ["item_transition_illegal: open --submit--> no legal transition"])


if __name__ == "__main__":
    unittest.main()
