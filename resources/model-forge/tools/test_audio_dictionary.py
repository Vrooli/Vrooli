import json
import unittest

from audio_dictionary import compare


class DictionaryComparisonTests(unittest.TestCase):
    def test_equal_total_cannot_hide_loss_and_false_term(self):
        refs = dict(a="Use gRPC.", b="Use API.", c="Let them rest.")
        old = dict(a="Use gRPC.", b="Use api.", c=refs["c"])
        new = dict(a="Use GRPC.", b="Use API.", c="Let them REST.")
        report = compare(["gRPC", "API", "REST"], refs, old, new)
        t = report["totals"]
        self.assertEqual((t["correct"], t["gained"], t["lost"]), (1, 1, 1))
        self.assertEqual((t["new_unexpected"], t["new_folded_extra"]), (1, 0))
        self.assertEqual(t["exact_lost"], 2)
        self.assertNotIn("gRPC", json.dumps(report))

    def test_repetition_and_silence(self):
        ref = dict(a="Check REST API, then API.", b="")
        new = dict(a="Check REST API twice, then API API.", b="...")
        t = compare(["API", "REST API"], ref, ref, new)["totals"]
        self.assertEqual((t["correct"], t["new_unexpected"], t["new_release"]), (2, 1, 1))

    def test_boundaries_and_canonical_spelling(self):
        ref = {0: "Café 4.9."}
        out = {0: "Cafe\u0301 4.9.1."}
        t = compare(["Café", "4.9"], ref, ref, out)["totals"]
        self.assertEqual((t["correct"], t["lost"], t["exact"]), (1, 1, 0))

    def test_incomplete_or_ambiguous(self):
        ref = {0: "A"}
        for terms in ([], ["API", "Api"], [" "], "API"):
            with self.assertRaises(ValueError):
                compare(terms, ref, ref, ref)
        with self.assertRaises(ValueError):
            compare(["API"], ref, {}, ref)
