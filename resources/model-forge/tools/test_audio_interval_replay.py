import unittest
import numpy as np
from audio_interval_replay import swap_interval


class IntervalReplay(unittest.TestCase):
    def test_complementary_swap_and_untouched_controls(self):
        x = np.full(32, 100, dtype=np.int16)
        y = np.tile([-100, 100], 16)
        original = y.copy()
        out, weight = swap_interval(x, y, 10, 20, pad=1, fade=2)
        self.assertTrue(0 < weight < 1)
        for key, control, source in [('restore','channel','isolated'), ('damage','isolated','channel')]:
            np.testing.assert_array_equal(out[key][:8], out[control][:8])
            np.testing.assert_array_equal(out[key][23:], out[control][23:])
            np.testing.assert_array_equal(out[key][9:21], out[source][9:21])
        self.assertEqual(out['restore'][21], 100)
        self.assertEqual(out['restore'][22], 0)
        np.testing.assert_array_equal(y, original)
        np.testing.assert_array_equal(out['restore'] + out['damage'], x + y)

    def test_polarity_gain_and_boundary(self):
        x = np.array([32767, -32768] * 20)
        out, _ = swap_interval(x, -x/2, 0, 4, pad=1, fade=3)
        for v in out.values():
            np.testing.assert_array_equal(v, out['isolated'])
            self.assertLessEqual(abs(v).max(), 32000)

    def test_bad_timing_and_unusable_signals(self):
        x = np.ones(10000)
        for y, start, end in [(x,0,0), (x,False,100), (x,1,10001), (x,0,10000),
                              (x[:-1],0,20), (x*0,0,20), (x*np.nan,0,20), (x*50000,0,20)]:
            with self.assertRaises(ValueError):
                swap_interval(x, y, start, end)

    def test_match_power_with_full_fades_and_no_overlap(self):
        from audio_interval_replay import displaced_interval
        x = np.zeros(50)
        x[5:10] = -4
        x[20:25] = 4
        x[32:37] = 3
        start = displaced_interval(x, 20, 25, pad=2, fade=1, step=1)
        self.assertEqual(start, 5)
        weights = [swap_interval(x, x, s, s+5, pad=2, fade=1)[1] for s in (start, 20)]
        self.assertAlmostEqual(*weights)

    def test_no_shortened_or_overlapping_control(self):
        from audio_interval_replay import displaced_interval
        x = np.ones(24)
        for a, b in [(1, 5), (18, 23), (7, 17)]:
            self.assertIsNone(displaced_interval(x, a, b, pad=2, fade=1, step=1))
        for step in (False, 0, -1):
            with self.assertRaises(ValueError):
                displaced_interval(x, 4, 8, step=step)
        with self.assertRaises(ValueError):
            displaced_interval(x * np.nan, 4, 8)
