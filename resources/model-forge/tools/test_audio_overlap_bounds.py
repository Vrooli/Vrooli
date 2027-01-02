import unittest

from audio_overlap_bounds import feasibility


class BoundTests(unittest.TestCase):
    labels = {"solo": (None, 15, None, None), "speech": ("brief", 15, 10, 12)}

    def evaluate(self, scores, grace=3, required=None):
        return feasibility(self.labels, scores, window=10, stride=5, grace=grace,
                           required=required or {None: 1, "brief": 1})

    def test_tie_costs_a_false_alert_and_early_peak_cannot_count(self):
        r = self.evaluate({"solo": [.1, .8], "speech": [.99, .8]})
        self.assertTrue(r["impossible"])
        self.assertEqual(r["groups"]["brief"], dict(required_hits=1, max_hits=0, min_false_recordings=1))

    def test_grace_includes_boundary(self):
        rows = {"solo": [.1, .8], "speech": [.2, .9]}
        self.assertFalse(self.evaluate(rows)["impossible"])
        self.assertIsNone(self.evaluate(rows, grace=2)["groups"]["brief"]["min_false_recordings"])

    def test_rejects_missing_or_invalid_evidence(self):
        rows = {"solo": [.1, .2], "speech": [.1, .9]}
        for bad in [{"solo": [.1, .2]}, dict(rows, solo=[.1]), dict(rows, speech=[.2, float("nan")])]:
            with self.assertRaises(ValueError):
                self.evaluate(bad)
        for group in [None, "brief"]:
            with self.assertRaises(ValueError):
                self.evaluate(rows, required={None: 1, "brief": 1, group: 2})

    def test_bound_holds_for_every_cutoff_and_irregular_release(self):
        from audio_overlap import alerts
        from itertools import product
        timing = dict(length=17, window=10, stride=5)
        labels = {"noise": (None, 17, None, None), "pair": ("test", 17, 10, 17)}
        for values in product([.1, .7], repeat=6):
            scores = {"noise": values[:3], "pair": values[3:]}
            for hold in [0, 2, 3, 5, 6, 8]:
                bound = feasibility(labels, scores, window=10, stride=5, grace=0,
                                    required={None: 1, "test": 1}, hold=hold)["groups"]["test"]
                interval = feasibility(labels, scores, window=10, stride=5, grace=0,
                                       required={None: 1, "test": 1}, hold=max(0, hold-1),
                                       hold_until=hold+1)["groups"]["test"]
                self.assertGreaterEqual(interval["max_hits"], bound["max_hits"])
                for threshold in [0, .1, .7, 1]:
                    negative, positive = (alerts(row, **timing, hold=hold, threshold=threshold)
                                          for row in scores.values())
                    if any(t > 10 for t in positive):
                        self.assertLessEqual(bound["min_false_recordings"], int(bool(negative)))
                        if not negative:
                            self.assertEqual(bound["max_hits"], 1)
