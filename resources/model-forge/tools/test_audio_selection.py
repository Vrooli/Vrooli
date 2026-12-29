import unittest

from audio_selection import Decision, select


def choose(scores, duration=1, proof=.4):
    records = [{"score": {"v": proof}, "duration": duration},
               {"score": {"v": .98}, "duration": 3}]
    return select(scores, records, "v", selection_floor=.25, verification_floor=.4, min_seconds=1)


class SelectionTests(unittest.TestCase):
    def test_rank_and_equal_thresholds(self):
        self.assertEqual(choose([.25, .25]), Decision(0, "verified"))
        self.assertEqual(choose([.25, .26]), Decision(1, "verified"))

    def test_cannot_switch_to_passing_runner_up(self):
        self.assertEqual(choose([.35, .3], .99), Decision(0, "duration"))
        self.assertEqual(choose([.35, .3], proof=.39), Decision(0, "identity"))
        self.assertEqual(choose([.24, .23]), Decision(0, "selection"))

    def test_missing_or_corrupt_evidence(self):
        for invalid in [[], [.3], [.4, float("nan")], [.4, 1.1]]:
            with self.assertRaises(ValueError):
                choose(invalid)
        with self.assertRaises(ValueError):
            choose([.4, .3], duration=float("nan"))
