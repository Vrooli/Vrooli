import unittest

import numpy as np

from audio_periodicity import pause_pairs, recurrence


class TestRecurrence(unittest.TestCase):
    def test_period_is_measured_in_samples(self):
        # Non-speech can be periodic too. The period here is exactly 0.8 s.
        burst = np.random.default_rng(8).integers(-4000, 4000, 12800, dtype=np.int16)
        signal = np.tile(burst, 5)
        hit = recurrence(signal)
        self.assertEqual(hit.lag_samples, 12800)
        self.assertGreater(hit.similarity, .7)
        self.assertAlmostEqual(hit.similarity, recurrence(signal * 2).similarity)
        self.assertLess(recurrence(np.random.default_rng(9).permutation(signal)).similarity, .1)

    def test_unobservable(self):
        self.assertIsNone(recurrence(np.ones(32000, dtype=np.int16)))
        self.assertIsNone(recurrence(np.zeros(32000, dtype=np.int16)))
        self.assertIsNone(recurrence(np.arange(16399, dtype=np.int32)))

    def test_invalid_input(self):
        for bad in ([[0]], [0.0], [np.nan], [32768], [-32769], [True]):
            with self.assertRaises(ValueError):
                recurrence(bad)


class TestPausePairs(unittest.TestCase):
    def setUp(self):
        self.phrase = np.random.default_rng(56).integers(-4000, 4000, 19200, dtype=np.int16)
        self.gap = np.zeros(19200, dtype=np.int16)

    def test_threshold_and_offsets(self):
        x, gap = self.phrase, self.gap
        self.assertEqual(pause_pairs(np.concatenate((x, gap[320:], x))), [])
        audio = np.concatenate((gap, x, gap, x, gap, x, x[:77]))
        first, second = pause_pairs(audio)
        self.assertEqual(first.left, (19200, 38400))
        self.assertEqual(first.right, (57600, 76800))
        self.assertEqual(second.left, first.right)
        self.assertEqual(second.right, (96000, 115200))
        self.assertAlmostEqual(first.similarity, second.similarity)
        self.assertGreater(first.similarity, .3)
        self.assertEqual(pause_pairs(audio[:-77]), [first, second])

    def test_short_interruption_cannot_create_a_distant_match(self):
        x, gap = self.phrase, self.gap
        self.assertEqual(pause_pairs(np.concatenate((x, gap, x[:6400], gap, x))), [])
        self.assertEqual(pause_pairs(gap), [])
        self.assertEqual(pause_pairs(x[:0]), [])
        with self.assertRaises(ValueError):
            pause_pairs(x.astype(float))
