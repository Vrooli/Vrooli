import json
import unittest

import dictation_benchmark as bench


class AlignmentTests(unittest.TestCase):
    def test_repeated_word_is_one_substitution(self):
        _, wer, counts, matched = bench.align("go go go".split(), "go no go".split())
        self.assertEqual(counts, dict(substitutions=1, deletions=0, insertions=0))
        self.assertEqual(wer, 1 / 3)
        self.assertEqual(matched, {0, 2})

    def test_unequal_replacement_separates_insertions(self):
        _, _, counts, _ = bench.align(["blue"], ["bright", "red"])
        self.assertEqual(counts, dict(substitutions=1, deletions=0, insertions=1))

    def terms(self, source, result, glossary, variants=None):
        ref, pred = source.split(), result.split()
        ops, _, _, matched = bench.align(ref, pred)
        return bench.score_terms(ref, pred, ops, matched, glossary, variants or {})

    def test_repeated_term_and_wrong_variant(self):
        row = self.terms("nova and nova", "nova and no va", ["nova"], {"nova": ["no va"]})
        self.assertEqual([d["status"] for d in row["term_details"]], ["correct", "wrong_swap"])

    def test_phrase_requires_contiguous_match(self):
        row = self.terms("new york", "new old york", ["new york"])
        self.assertEqual(row["term_missed"], 1)

    def test_longest_phrase_owns_nested_terms_on_both_sides(self):
        row = self.terms("new york", "new york", ["new york", "york"])
        self.assertEqual(row["term_correct"], 1)
        self.assertEqual(row["term_inserted_unexpected"], 0)

    def test_adjacent_substitutions_do_not_share_wrong_swap(self):
        row = self.terms("alpha beta", "delta other", ["alpha", "beta", "delta"])
        self.assertEqual(row["term_wrong_swaps"], 1)
        self.assertEqual(row["term_missed"], 1)


class ReplayTests(unittest.TestCase):
    def setUp(self):
        self.manifest = {"sets": [{"id": "set", "cases": [{"id": "one", "reference": "go go go"}]}]}
        self.archive = {
            "schema": "audio-tools.dictation-benchmark-result/v1",
            "manifest_sha256": "pin",
            "overall": {"cases": 1},
            "cases": [{"id": "one", "set_id": "set", "edited_text": "go go go",
                       "tts": {"text": "go no go", "exit_code": 0, "timed_out": False,
                               "first_text_ms": 10, "first_partial_ms": None, "total_ms": 20}}],
        }

    def replay(self):
        return bench.rescore(self.manifest, "pin", json.dumps(self.archive).encode())

    def test_raw_and_edited_scores_are_separate(self):
        result = self.replay()
        self.assertEqual(result["overall"]["corpus_wer"], 0)
        self.assertEqual(result["cases"][0]["wer_raw_before_second_pass"], 0.3333)
        self.assertNotIn("tts", result["cases"][0])

    def test_refuses_mismatched_reference(self):
        self.archive["manifest_sha256"] = "different"
        with self.assertRaisesRegex(ValueError, "hashes"):
            self.replay()

    def test_refuses_duplicate_case(self):
        self.archive["cases"] *= 2
        with self.assertRaisesRegex(ValueError, "duplicate"):
            self.replay()
