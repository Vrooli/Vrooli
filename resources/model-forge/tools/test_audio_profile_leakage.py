import unittest

from audio_profile_leakage import measure


class ProfileLeakage(unittest.TestCase):
    aliases = {"eight": ["eight", "8"]}

    def test_value_equivalence_and_multiple_swaps(self):
        drafts = {"target": "book eight", "b": "book 8.", "c": "book eight", "d": "wait"}
        scores = measure(drafts, {"target": "Book eight", "guest": "Wait!"}, drafts, self.aliases)
        self.assertEqual(scores["present_exact"], 1)
        self.assertEqual(scores["swap_pairs"], 3)
        self.assertEqual(scores["swap_exact"], 2)
        self.assertEqual(scores["absent_exact_any"], 3)
        self.assertEqual(scores["exposed_present"], 1)

    def test_unknown_only_and_nonlexical_output(self):
        drafts = {"a": "", "b": "...", "c": "wait"}
        scores = measure(drafts, {"guest": "wait"}, drafts, self.aliases)
        self.assertEqual(scores["swap_pairs"], 0)
        self.assertEqual(scores["absent_nonempty"], 2)
        self.assertEqual(scores["absent_exact_any"], 1)

    def test_two_audible_profiles_count_each_pair(self):
        drafts = {"a": "hi", "b": "bye", "c": "hi"}
        scores = measure(drafts, {"a": "hi", "b": "bye"}, drafts, self.aliases)
        self.assertEqual(scores["swap_pairs"], 2)
        self.assertEqual(scores["swap_exact"], 1)

    def test_missing_controls_or_evidence_rejected(self):
        for bank, refs, outputs in [
            (["a", "b"], {"a": "hi"}, {"a": "hi"}),
            (["a", "a"], {"b": "hi"}, {"a": ""}),
            (["a"], {"a": "hi"}, {"a": "hi"}),
            (["a"], {"b": "..."}, {"a": ""}),
            (["a"], {"b": "hi"}, {"a": None}),
        ]:
            with self.assertRaises(ValueError):
                measure(bank, refs, outputs, self.aliases)
