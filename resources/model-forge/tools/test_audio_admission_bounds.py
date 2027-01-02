import unittest
from audio_admission_bounds import unavoidable


class AdmissionBounds(unittest.TestCase):
    def test_separate_floors_and_monotone_rules_have_different_limits(self):
        exact = {"one": dict(a=.1, b=.8), "two": dict(a=.8, b=.1)}
        wrong = {"tie": dict(a=.1, b=.8), "cross": dict(a=.4, b=.4),
                 "below": dict(a=.09, b=1), "higher": dict(a=.9, b=.8)}
        result = unavoidable(exact, wrong, fields=["a", "b"])
        self.assertEqual(result["independent_floors"], ["cross", "higher", "tie"])
        self.assertEqual(result["monotone_witnesses"], {"higher": ["one", "two"], "tie": ["one"]})

    def test_no_silent_omission(self):
        good = {"case": {"a": .5}}
        for bad in [good, {}, {"other": {}}, {"other": {"a": True}}, {"other": {"a": float("nan")}}]:
            with self.assertRaises(ValueError):
                unavoidable(good, bad, fields=["a"])

    def test_retention_counts_unique_exact_cases_even_with_repeated_blockers(self):
        from audio_admission_bounds import retention_ceiling
        exact = {"left": dict(a=.1, b=.8), "right": dict(a=.8, b=.1)}
        bad = {"tie": dict(a=.1, b=.8), "higher": dict(a=.2, b=.9)}
        self.assertEqual(retention_ceiling(exact, bad, fields=["a", "b"]),
                         dict(exact=2, maximum=1, blocked=["left"]))
        self.assertEqual(retention_ceiling(exact, bad, fields=["b"])["maximum"], 0)
        self.assertEqual(retention_ceiling(exact, {"low": dict(a=.01)}, fields=["a"])["maximum"], 2)
