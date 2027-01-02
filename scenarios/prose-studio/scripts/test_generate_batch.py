#!/usr/bin/env python3
"""Tests for the batch generator's pure helpers."""

from __future__ import annotations

import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

import generate_batch as gb


class BuildPayloadTests(unittest.TestCase):
    def test_document_job_wraps_the_document(self):
        url, payload = gb.build_payload({
            "id": "d", "mode": "document", "profile_key": "p", "title": "T",
            "outline": [{"intent": "i", "summary": "s", "target_words": 10}],
        })
        self.assertEqual(url, gb.DOC_URL)
        self.assertEqual(payload["document"]["id"], "d")
        self.assertEqual(payload["document"]["outline"][0]["intent"], "i")

    def test_generate_job_asks_for_candidates(self):
        url, payload = gb.build_payload({"id": "g", "mode": "generate", "profile_key": "p", "query": "q"})
        self.assertEqual(url, gb.GEN_URL)
        self.assertTrue(payload["include_candidates"])

    def test_missing_fields_are_rejected(self):
        with self.assertRaises(gb.BatchError):
            gb.build_payload({"id": "x", "mode": "document", "title": "T"})
        with self.assertRaises(gb.BatchError):
            gb.build_payload({"id": "x", "mode": "generate", "profile_key": "p"})
        with self.assertRaises(gb.BatchError):
            gb.build_payload({"id": "x", "mode": "weird"})


class ExtractTextTests(unittest.TestCase):
    def test_document_returns_assembled_text(self):
        self.assertEqual(gb.extract_text("document", {"document": {"assembledText": " hi "}}), "hi")

    def test_generate_returns_first_non_empty_candidate(self):
        response = {"candidates": [{"text": ""}, {"text": " line one\nline two "}]}
        self.assertEqual(gb.extract_text("generate", response), "line one\nline two")

    def test_error_response_raises(self):
        with self.assertRaises(gb.BatchError):
            gb.extract_text("document", {"code": "invalid_argument", "message": "nope"})


class ReflowTests(unittest.TestCase):
    def test_one_sentence_per_line(self):
        text = "In this town, nobody smiles. The clock strikes eight. Then the lights go out."
        self.assertEqual(
            gb.reflow_script(text),
            "In this town, nobody smiles.\nThe clock strikes eight.\nThen the lights go out.",
        )

    def test_beats_are_kept_as_stanzas(self):
        text = "First beat line one. First beat line two.\n\nSecond beat line one."
        self.assertEqual(
            gb.reflow_script(text),
            "First beat line one.\nFirst beat line two.\n\nSecond beat line one.",
        )

    def test_dialogue_quotes_stay_attached(self):
        text = 'I said, "What is going on?" The officer left.'
        self.assertEqual(
            gb.reflow_script(text),
            'I said, "What is going on?"\nThe officer left.',
        )


class OutdirTests(unittest.TestCase):
    def test_owner_defaults_a_durable_outdir(self):
        self.assertEqual(
            gb.resolve_outdir({}, "/data/prose-studio", None),
            Path("/data/prose-studio/deliverables/_drafts"),
        )

    def test_runtime_home_resolves_the_scenario_data_dir(self):
        self.assertEqual(
            gb.resolve_outdir({}, None, "/home/x/.vrooli"),
            Path("/home/x/.vrooli/data/vrooli/prose-studio/deliverables/_drafts"),
        )

    def test_explicit_outdir_wins(self):
        self.assertEqual(gb.resolve_outdir({"outdir": "/tmp/keep"}, "/ignored", None), Path("/tmp/keep"))

    def test_no_location_is_refused(self):
        with self.assertRaises(gb.BatchError):
            gb.resolve_outdir({}, None, None)


if __name__ == "__main__":
    unittest.main()
