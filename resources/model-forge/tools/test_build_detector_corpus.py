#!/usr/bin/env python3
"""Unit tests for the detector-corpus collector's text handling (no network)."""

from __future__ import annotations

import argparse
import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

import build_detector_corpus as bdc

GOOD = ("A paragraph with real sentences should survive extraction because it is long enough and "
        "reads like prose. It has several clauses, some punctuation, and no code. " + "Padding words " * 8 + "end.")


class ExtractionTests(unittest.TestCase):
    def test_extract_skips_headings_code_and_short_blocks(self):
        text = (
            "# Heading\n\n"
            "```\ncode block that should be dropped\n```\n\n"
            "Too short.\n\n"
            f"{GOOD}\n"
        )
        paragraphs = bdc.extract_paragraphs(text, min_words=30, max_words=200)
        self.assertEqual(len(paragraphs), 1)
        self.assertTrue(paragraphs[0].startswith("A paragraph with real sentences"))

    def test_clean_response_strips_a_meta_preamble(self):
        self.assertEqual(bdc.clean_response("Here is the rewritten passage:\nThe sky is blue."),
                         "The sky is blue.")
        self.assertEqual(bdc.clean_response("The sky is blue."), "The sky is blue.")

    def test_collect_human_groups_by_document_and_caps_per_doc(self):
        with tempfile.TemporaryDirectory() as temp:
            repo = Path(temp)
            unique_a = [GOOD.replace("Padding", f"Alpha{i}") for i in range(3)]
            (repo / "a.md").write_text("\n\n".join(unique_a) + "\n", encoding="utf-8")
            (repo / "b.md").write_text(GOOD.replace("Padding", "Beta") + "\n", encoding="utf-8")
            args = argparse.Namespace(seed=1, min_words=30, max_words=200, max_human=10, max_per_doc=2)
            rows = bdc.collect_human(repo, ["*.md"], args)
            self.assertTrue(rows)
            self.assertTrue(all(row["label"] == 0 and row["task"] == "human" for row in rows))
            per_doc: dict[str, int] = {}
            for row in rows:
                per_doc[row["group"]] = per_doc.get(row["group"], 0) + 1
            self.assertLessEqual(max(per_doc.values()), 2)
            self.assertEqual(set(per_doc), {"a.md", "b.md"})

    def test_collect_human_deduplicates(self):
        with tempfile.TemporaryDirectory() as temp:
            repo = Path(temp)
            (repo / "a.md").write_text(f"{GOOD}\n\n{GOOD}\n", encoding="utf-8")
            args = argparse.Namespace(seed=1, min_words=30, max_words=200, max_human=10, max_per_doc=5)
            rows = bdc.collect_human(repo, ["*.md"], args)
            self.assertEqual(len({row["text"] for row in rows}), len(rows))


if __name__ == "__main__":
    unittest.main()
