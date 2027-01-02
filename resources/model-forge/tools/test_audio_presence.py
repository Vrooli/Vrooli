import unittest
from audio_presence import audit


class ProfileAudit(unittest.TestCase):
    def setUp(self):
        self.present = {"clip": ["a", "b"]}
        self.scores = {("clip", p): s for p, s in zip("abcde", [2, 1, 1, .3, 0])}
        self.texts = {("clip", "c"): "two words", ("clip", "d"): ""}

    def run_audit(self):
        return audit(self.present, "abcde", self.scores, self.texts)

    def test_ties_empty_decode_and_repeated_false_accepts(self):
        self.assertEqual(self.run_audit(), dict(
            targets=2, retained=2, absent=3, false_accepts=2,
            contaminated_recordings=1, nonempty=1, words=2,
            best_retained_without_false_accepts=1))

    def test_missing_accepted_negative_cannot_be_silence(self):
        del self.texts["clip", "d"]
        with self.assertRaises(ValueError):
            self.run_audit()

    def test_missing_negative_and_invalid_score(self):
        for bad in [None, float("nan"), True]:
            self.scores["clip", "e"] = bad
            with self.assertRaises(ValueError):
                self.run_audit()
        del self.scores["clip", "e"]
        with self.assertRaises(ValueError):
            self.run_audit()

    def test_clean_matrix_reports_zero_leakage(self):
        self.texts.clear()
        for p in "cde":
            self.scores["clip", p] = -1
        self.assertEqual(self.run_audit()["false_accepts"], 0)

class ProfileConfusions(unittest.TestCase):
    def test_keep_mixed_attribution_and_zero_admissions(self):
        from audio_presence import confusions
        truth = {"x": ["a"], "y": ["b", "a"], "z": ["a", "b"]}
        scores = {(h, p): 0 for h in truth for p in "abc"}
        scores["z", "c"] = scores["x", "c"] = scores["x", "a"] = 1
        self.assertEqual(confusions(truth, "abc", scores), [
            dict(audible=["a"], requested="b", trials=1, accepted=[]),
            dict(audible=["a"], requested="c", trials=1, accepted=["x"]),
            dict(audible=["a", "b"], requested="c", trials=2, accepted=["z"]),
        ])
        del scores["y", "b"]
        with self.assertRaises(ValueError):
            confusions(truth, "abc", scores)
