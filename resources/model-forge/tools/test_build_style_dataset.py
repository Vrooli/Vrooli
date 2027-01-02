#!/usr/bin/env python3
"""Tests for the style fine-tuning dataset builder."""

from __future__ import annotations

import json
import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

import build_style_dataset

DOC = (
    "The kettle clicked off before I found a clean mug, so I drank it from the jar. "
    "Rain had been at the window since five and I had stopped hearing it. "
    "Later, when the streetlights came on, nobody had moved the bin, and the note stayed where I left it. "
    "The mug I finally chose had a chip on the rim, which felt about right for the week. "
    "I wrote a second note and slid it under the door, then waited for the kettle again."
)


class StyleDatasetTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.corpus = self.root / "corpus"
        self.corpus.mkdir()
        for i in range(3):
            (self.corpus / f"doc-{i}.md").write_text(DOC + f" (part {i})", encoding="utf-8")

    def build(self, *extra):
        out = self.root / "rows.jsonl"
        spec = self.root / "spec.json"
        rights = self.root / "rights.json"
        code = build_style_dataset.main([
            "--corpus", str(self.corpus), "--out", str(out), "--spec", str(spec),
            "--rights", str(rights), "--output-dir", str(self.root / "dataset"),
            "--id", "test-style", "--style", "plain", *extra,
        ])
        self.assertEqual(code, 0)
        rows = [json.loads(line) for line in out.read_text().splitlines() if line.strip()]
        return rows, json.loads(spec.read_text())

    def test_completion_rows_carry_a_lead_and_remainder(self):
        rows, spec = self.build()
        self.assertEqual(len(rows), 3)
        for row in rows:
            self.assertIn("prompt", row)
            self.assertIn("response", row)
            self.assertEqual(row["style"], "plain")
            self.assertTrue(row["group"].startswith("doc-"))
        self.assertEqual(spec["schema"], "model-variant-dataset-spec/v1")
        self.assertEqual(spec["split"]["strategy"], "group_hash")
        self.assertEqual(spec["rights"]["uses"], ["model_training"])

    def test_text_format_emits_plain_lm_rows(self):
        rows, _ = self.build("--format", "text")
        self.assertTrue(all("text" in row and "prompt" not in row for row in rows))

    def test_short_corpus_is_rejected(self):
        (self.corpus / "tiny.md").write_text("Too short.", encoding="utf-8")
        with self.assertRaises(build_style_dataset.StyleError):
            build_style_dataset.build_rows(
                [("tiny", "Too short.")],
                build_style_dataset.parse_args([
                    "--corpus", str(self.corpus), "--out", "x", "--spec", "y", "--rights", "z",
                    "--output-dir", "w", "--min-words", "60"]))

    def test_leak_guard_rejects_a_suite_overlap(self):
        suite = self.root / "suite.json"
        rows, _ = self.build()
        suite.write_text(json.dumps({"cases": [{"input": rows[0]["prompt"]}]}), encoding="utf-8")
        with self.assertRaises(build_style_dataset.StyleError):
            build_style_dataset.guard_leakage(rows, str(suite))


if __name__ == "__main__":
    unittest.main()
