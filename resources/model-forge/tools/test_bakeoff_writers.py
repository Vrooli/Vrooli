#!/usr/bin/env python3
"""Tests for the writer bake-off scorer."""

from __future__ import annotations

import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

import bakeoff_writers as bw

FACT = "In 2026 Levent Alpoege announced a formal proof of the Riemann hypothesis."

CLEAN = (
    "In 2026 Levent Alpoege announced a formal proof of the Riemann hypothesis. "
    "He developed it with the model Claude, and the proof was machine-checked."
)
SLOPPY = (
    "The cornerstone of number theory moves the needle into a new era. "
    "It is important to note the profound, transformative tapestry of the primes."
)


class ScorerTests(unittest.TestCase):
    def test_slop_density_separates_slop_from_plain(self):
        self.assertGreater(bw.slop_per_100w(SLOPPY), 0)
        self.assertEqual(bw.slop_per_100w(CLEAN), 0)

    def test_repeated_shingles_flags_a_loop(self):
        sentence = "The proof was checked step by step and every line held together. "
        self.assertGreater(bw.repeated_shingles(sentence * 4), 0)
        self.assertEqual(bw.repeated_shingles(CLEAN), 0)

    def test_fact_coverage_rewards_the_supplied_fact(self):
        self.assertEqual(bw.fact_coverage(CLEAN, [FACT]), 1.0)
        self.assertEqual(bw.fact_coverage("The vendor shipped four thousand units.", [FACT]), 0.0)
        self.assertEqual(bw.fact_coverage("anything", []), 1.0)

    def test_score_writer_averages_the_detector(self):
        scores = {"a": 0.8, "b": 0.2}

        def fake_detector(text):
            return scores[text]

        row = bw.score_writer("m", ["a", "b"], [FACT], fake_detector)
        self.assertEqual(row["samples"], 2)
        self.assertAlmostEqual(row["mean_ai_likelihood"], 0.5, places=4)

    def test_score_writer_reports_none_when_the_detector_is_absent(self):
        row = bw.score_writer("m", ["a"], [], lambda _t: None)
        self.assertIsNone(row["mean_ai_likelihood"])

    def test_rank_orders_by_primary_and_puts_unknown_last(self):
        rows = [
            {"model": "slop", "mean_ai_likelihood": 0.7},
            {"model": "human", "mean_ai_likelihood": 0.1},
            {"model": "unknown", "mean_ai_likelihood": None},
        ]
        ordered = [r["model"] for r in bw.rank(rows)]
        self.assertEqual(ordered, ["human", "slop", "unknown"])


if __name__ == "__main__":
    unittest.main()
