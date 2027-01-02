"""Replay the related-work flag and finding-lifecycle vectors against the Python mirror (`review.py`)."""
from __future__ import annotations

import json
from pathlib import Path
import sys
import unittest

HERE = Path(__file__).resolve().parent
if str(HERE) not in sys.path:
    sys.path.insert(0, str(HERE))

import review  # noqa: E402


class RelatedWorkVectorTests(unittest.TestCase):
    """A rule changed in Lean without the Python (or the reverse) fails here."""

    def setUp(self):
        self.document = json.loads((HERE / "vectors.json").read_text())

    def test_the_engine_matches_the_model_on_every_flag_vector(self):
        self.assertTrue(self.document["flags"])
        for case in self.document["flags"]:
            with self.subTest(flag=case):
                self.assertEqual(review.flag_open(case["dismissed"], case["targetConfident"]), case["open"])

    def test_the_engine_matches_the_model_on_every_disposition_vector(self):
        self.assertTrue(self.document["dispositions"])
        for case in self.document["dispositions"]:
            with self.subTest(disposition=case):
                self.assertEqual(review.disposition_open(case["disposition"]), case["open"])

    def test_a_provisional_number_never_closes_a_flag(self):
        # The rule the model proves: only a *confident* target number closes a flag, so a check-only target stays open.
        self.assertTrue(review.flag_open(False, False))
        self.assertFalse(review.flag_open(True, False))
        self.assertFalse(review.flag_open(False, True))

    def test_a_promised_revision_keeps_a_finding_open(self):
        self.assertTrue(review.disposition_open("revising"))
        self.assertFalse(review.disposition_open("applied"))
        self.assertFalse(review.disposition_open("declined"))


if __name__ == "__main__":
    unittest.main()
