import json
import unittest

from audio_speaker_fusion import fit, margin


class SpeakerFusionTests(unittest.TestCase):
    def test_strict_negative_boundary_survives_export_and_reordered_input(self):
        negatives = [{"match": .1, "pair": .3}, {"pair": .1, "match": .3}]
        positives = [{"match": .6, "pair": .7}, {"match": .9, "pair": .8}]
        model = fit(negatives + positives, [0, 0, 1, 1])
        saved = json.loads(json.dumps(model, sort_keys=True, allow_nan=False))
        self.assertEqual(max(margin(saved, row) for row in negatives), 0)
        self.assertGreater(min(margin(saved, row) for row in positives), 0)
        self.assertEqual(margin(saved, positives[0]), margin(saved, dict(reversed(list(positives[0].items())))))

    def test_rejects_missing_invalid_or_constant_evidence(self):
        a, b = {"voice": .3}, {"voice": .7}
        for rows, y in [([], []), ([a, b], [1, 1]), ([a, a], [0, 1]),
                        ([a, b], [0]), ([a, b], [0, 2]), ([a, b], [0, True]),
                        ([a, {"other": .3}], [0, 1])]:
            with self.assertRaises(ValueError):
                fit(rows, y)
        model = fit([a, b], [0, 1])
        for row in [{}, {"voice": 2}, {"voice": float("nan")}, {"voice": True},
                    {"voice": .3, "extra": .4}]:
            with self.assertRaises(ValueError):
                margin(model, row)
        with self.assertRaises(ValueError):
            margin(dict(model, threshold=float("-inf")), a)

    def test_separate_calibration_only_changes_floor(self):
        rows = [{"voice": v} for v in (.1, .2, .7, .9)]
        labels = [0, 0, 1, 1]
        original = fit(rows, labels)
        held = [{"voice": .35}, {"voice": .51}]
        calibrated = fit(rows, labels, calibration_negatives=iter(held))
        self.assertEqual(original["weights"], calibrated["weights"])
        self.assertGreater(margin(original, held[1]), 0)
        self.assertEqual(margin(calibrated, held[1]), 0)
        self.assertLess(margin(calibrated, held[0]), 0)
        self.assertGreater(margin(calibrated, rows[2]), 0)
        for invalid in ([], [{"voice": float("nan")}], [{"wrong": .4}]):
            with self.assertRaises(ValueError):
                fit(rows, labels, calibration_negatives=invalid)
