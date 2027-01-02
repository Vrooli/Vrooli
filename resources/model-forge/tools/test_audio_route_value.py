import unittest
from dataclasses import asdict
import json

from audio_route_value import Policy, cross_fit, fit, support


class RouteValueTest(unittest.TestCase):
    def test_grouped_holdout_excludes_siblings_and_keeps_empty_queries(self):
        queries = [{"one": {"score": 1}}] * 3 + [{}]
        labels = [{"one": 1}, {"one": 1}, {"one": -1}, {}]
        self.assertEqual(cross_fit(["a", "a", "b", "b"], queries, labels),
                         [None, None, "one", None])

    def test_round_trip_named_features_and_abstention(self):
        model = fit([({"a": 0, "b": 1}, -1), ({"a": 1, "b": 0}, 1)])
        restored = Policy(**json.loads(json.dumps(asdict(model), sort_keys=True)))
        self.assertEqual(restored.choose({0: {"b": 0, "a": 1}, 1: {"b": 1, "a": 0}}), 0)
        self.assertIsNone(restored.choose({0: {"b": 1, "a": 0}}))
        self.assertIsNone(Policy({"a": 1}, 0).choose({"x": {"a": 0}}))

    def test_incomplete_or_nonfinite_feedback_is_invalid(self):
        rows = [{"one": {"score": 0.5}}] * 2
        for labels in [[{}, {}], [{"one": 1}, {"one": float("nan")}]]:
            with self.assertRaises(ValueError):
                cross_fit(["a", "b"], rows, labels)
        with self.assertRaises(ValueError):
            cross_fit(["a", "a"], rows, [{"one": 1}] * 2)
        with self.assertRaises(ValueError):
            Policy({"score": 1}, 0).choose({"x": {"reference": 1}})

    def test_withheld_or_omitted_drafts_cannot_boost_agreement(self):
        routes = {0: (True, "Keep it"), 1: (True, "Keep it."),
                  2: (False, "Keep it"), 3: (True, "")}
        expected = {"support": .5, "admitted": .5}
        self.assertEqual(support(routes), {0: expected, 1: expected})
        del routes[1]
        self.assertAlmostEqual(support(routes)[0]["support"], 1/3)
        self.assertEqual(support({}), {})
        with self.assertRaises(ValueError):
            support({0: ("false", "Don't send")})
