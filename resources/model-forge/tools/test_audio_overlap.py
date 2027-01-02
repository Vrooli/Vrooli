import unittest
from audio_overlap import alerts, endpoints


class OverlapTests(unittest.TestCase):
    def test_release_tail_is_not_a_full_step(self):
        self.assertEqual(list(endpoints(19, 10, 4)), [10, 14, 18, 19])
        self.assertEqual(list(endpoints(18, 10, 4)), [10, 14, 18])
        self.assertEqual(list(endpoints(9, 10, 4)), [])
        self.assertEqual(alerts([0, 0, .5, .8], length=19, window=10, stride=4, hold=4), [])

    def test_interruption_resets_hold_and_rearms(self):
        args = dict(length=34, window=10, stride=4)
        scores = [.6, .5, .7, .4, .8, .8, .9]
        self.assertEqual(alerts(scores, hold=4, **args), [14, 30])
        self.assertEqual(alerts(scores, hold=0, **args), [10, 26])
        self.assertEqual(alerts(scores, hold=12, **args), [])

    def test_incomplete_or_invalid_evidence(self):
        for seq in ([], [.5, .5], [False], [1.1], [float('nan')]):
            with self.assertRaises(ValueError):
                alerts(seq, length=10, window=10, stride=4, hold=0)
        for step in (0, 11, True):
            with self.assertRaises(ValueError):
                list(endpoints(10, 10, step))
