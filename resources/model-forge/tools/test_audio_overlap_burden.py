import unittest

from audio_overlap_burden import burden


class AlertBurden(unittest.TestCase):
    def test_release_tail_and_rearming(self):
        # Ends at 10,14,18,22,26,30,33. Active [14,18) and [26,33).
        self.assertEqual(burden(iter([.5, .6, .2, .7, .8, .9, .7]),
                                length=33, window=10, stride=4, hold=4),
                         dict(events=2, observed_samples=23, active_samples=11, longest_samples=7))

    def test_fewer_events_can_mean_more_interruption(self):
        args = dict(length=26, window=10, stride=4, hold=0, threshold=.8)
        sustained = burden([.8]*5, **args)
        intermittent = burden([.8, .7, .8, .7, .8], **args)
        self.assertEqual((sustained['events'], sustained['active_samples']), (1, 16))
        self.assertEqual((intermittent['events'], intermittent['active_samples']), (3, 8))

    def test_short_audio_and_invalid_evidence(self):
        args = dict(length=9, window=10, stride=4, hold=0)
        self.assertEqual(burden([], **args)['observed_samples'], 0)
        with self.assertRaises(ValueError):
            burden([.7], **args)
