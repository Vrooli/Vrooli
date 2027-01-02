"""Replay supervision decisions without starting a manager or changing a research home."""
import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from research_model.interventions import owner_direction


class TestDirection(unittest.TestCase):
    def test_archived_audio_at9(self):
        # history/audio-tools-maturity-superseded/model/STATUS.json, first of 18 manual targets.
        check = "at9-audio-experiment-method-audit"
        definition = {"finish": {"checks": [check]}}
        cell = {"check": check, "target": "Audio Tools experiment runner", "state": "unrun", "route": "manual"}
        w = {"next": {"move": "measure", "stopped_by": {"metric": "check"}},
             "progress": {"cells": [cell]},
             "moves": {"recent": [{"did": m} for m in ("measure", "measure", "fix", "fix", "measure")]}}
        direction = owner_direction(w, definition)
        self.assertIn("3 recent measurement moves", direction)
        self.assertIn("Bind a reproducible source", direction)
        self.assertIn("Audio Tools experiment runner", direction)
        w["moves"]["recent"].clear()
        cell["route"] = "command"
        self.assertTrue(owner_direction(w, definition).startswith("Run the bound check"))
        cell["state"] = "pass"
        self.assertNotIn(check, owner_direction(w, definition))

    def test_retarget_only_on_model_signal(self):
        w = {"next": {"move": "push"}, "pace": {"behind": None}}
        self.assertIn("Keep going", owner_direction(w, {}))
        w["pace"]["behind"] = True
        self.assertIn("Recover", owner_direction(w, {}))
        w["next"]["move"] = "route"
        self.assertIn("different hypothesis", owner_direction(w, {}))
        w["next"]["move"] = None
        self.assertEqual("", owner_direction(w, {}))


if __name__ == "__main__":
    unittest.main()
