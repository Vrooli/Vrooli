#!/usr/bin/env python3
"""Tests for the de-slop (AI->human) dataset builder."""

from __future__ import annotations

import json
import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

import build_humanize_dataset


class HumanizeDatasetTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)

    def write_corpus(self, rows):
        path = self.root / "corpus.jsonl"
        with path.open("w", encoding="utf-8") as handle:
            for row in rows:
                handle.write(json.dumps(row) + "\n")
        return path

    def test_pairs_each_ai_row_with_its_human_source(self):
        corpus = self.write_corpus([
            {"id": "h0", "text": "Human paragraph one.", "label": 0, "group": "doc-a"},
            {"id": "a0", "text": "AI rewrite one.", "label": 1, "group": "doc-a"},
            {"id": "h1", "text": "Human paragraph two.", "label": 0, "group": "doc-b"},
            {"id": "a1", "text": "AI rewrite two.", "label": 1, "group": "doc-b"},
        ])
        out = self.root / "humanize.jsonl"
        build_humanize_dataset.main(["--corpus", str(corpus), "--out", str(out)])
        rows = [json.loads(line) for line in out.read_text().splitlines()]
        self.assertEqual(len(rows), 2)
        for row in rows:
            self.assertEqual(row["messages"][0]["role"], "user")
            self.assertEqual(row["messages"][1]["role"], "assistant")
            self.assertIn("reads like a person", row["messages"][0]["content"])
        self.assertEqual(rows[0]["messages"][1]["content"], "Human paragraph one.")

    def test_per_group_cap_limits_pairs(self):
        corpus = self.write_corpus(
            [{"id": "h", "text": "Human.", "label": 0, "group": "doc"}] +
            [{"id": f"a{i}", "text": f"AI {i}.", "label": 1, "group": "doc"} for i in range(5)]
        )
        out = self.root / "humanize.jsonl"
        build_humanize_dataset.main(["--corpus", str(corpus), "--out", str(out), "--per-group", "2"])
        rows = out.read_text().splitlines()
        self.assertEqual(len(rows), 2)

    def test_no_human_rows_is_rejected(self):
        corpus = self.write_corpus([{"id": "a", "text": "AI only.", "label": 1, "group": "doc"}])
        with self.assertRaises(build_humanize_dataset.HumanizeError):
            build_humanize_dataset.main(["--corpus", str(corpus), "--out", str(self.root / "x.jsonl")])


if __name__ == "__main__":
    unittest.main()
