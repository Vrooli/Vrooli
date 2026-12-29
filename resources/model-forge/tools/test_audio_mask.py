import unittest

import numpy as np

from audio_mask import ideal_mask, reconstruct


class MaskTests(unittest.TestCase):
    def test_exact_reconstruction_with_odd_length(self):
        x = np.random.default_rng(42).normal(size=8311)
        np.testing.assert_allclose(reconstruct(x, ideal_mask(x, x)), x, atol=1e-12)
        for mix in (x, x * 0):
            np.testing.assert_array_equal(reconstruct(mix, ideal_mask(mix, x * 0)), x * 0)

    def test_equal_power_and_integer_headroom(self):
        x = np.full(1025, 12000, dtype=np.int16)
        np.testing.assert_allclose(reconstruct(2*x, ideal_mask(2*x, x)), x, atol=1e-9)
        # The residual here exceeds int16. Subtraction must happen after conversion.
        np.testing.assert_allclose(reconstruct(-2*x, ideal_mask(-2*x, x)), -2400, atol=1e-9)

    def test_reject_misalignment_and_invalid_weights(self):
        x = np.ones(1000)
        with self.assertRaises(ValueError):
            ideal_mask(x, x[:-1])
        for mask in (np.ones(1), ideal_mask(x, x) * 1j, ideal_mask(x, x) + np.nan, ideal_mask(x, x) + 2):
            with self.assertRaises(ValueError):
                reconstruct(x, mask)


class SwapTests(unittest.TestCase):
    def test_switch_requires_both_directions(self):
        from audio_mask import score_swap
        a, b = np.random.default_rng(3).normal(size=(2, 2000))
        mix = a + b
        ok = score_swap(mix, [a, b], [0.4*a + 1, b*2])
        self.assertTrue(ok["switched"])
        self.assertGreater(min(ok["gain_db"]), 90)
        for estimates in ([a, a], [b, a], [a, b*0], [mix, mix]):
            self.assertFalse(score_swap(mix, [a, b], estimates)["switched"])
        with self.assertRaises(ValueError):
            score_swap(mix, [a, b], [a[:-1], b])


class SeparationCacheTests(unittest.TestCase):
    def setUp(self):
        self.pcm = np.arange(512, dtype="<i2")
        self.channels = np.ones((2, 512), dtype=np.float32)

    def load(self, observed, channels, corrupt=False):
        import io
        from audio_mask import load_separated
        from audio_scene import digest
        data = io.BytesIO()
        np.save(data, channels)
        raw = data.getvalue()
        return load_separated(observed, raw + (b"x" if corrupt else b""),
                              input_sha256=digest(self.pcm.tobytes()), output_sha256=digest(raw))

    def test_exact_observation_and_payload(self):
        np.testing.assert_array_equal(self.load(self.pcm, self.channels), self.channels)
        altered = self.pcm.copy()
        altered[108] += 1
        for wrong in [altered, self.pcm // 32, self.pcm.astype(float), self.pcm.reshape(2, -1)]:
            with self.subTest(dtype=wrong.dtype), self.assertRaises(ValueError):
                self.load(wrong, self.channels)
        with self.assertRaisesRegex(ValueError, "payload"):
            self.load(self.pcm, self.channels, corrupt=True)

    def test_reject_unaligned_or_nonfinite_channels(self):
        for bad in (self.channels[:, :-1], self.channels[:1], self.channels.T,
                    self.channels * np.nan, self.channels.astype(np.int16),
                    self.channels.astype(object)):
            with self.assertRaises(ValueError):
                self.load(self.pcm, bad)


class ChannelViewTests(unittest.TestCase):
    def test_align_polarity_gain_and_swaps_without_stems(self):
        from audio_mask import combine_views
        anchor = np.array([[.5, 0, -.5, 0], [0, -.1, 0, .25]])
        scaled = anchor * [[-3], [7]]
        out = combine_views([anchor, scaled[::-1], -scaled])
        np.testing.assert_allclose(out, anchor / np.max(abs(anchor), axis=1, keepdims=True))

    def test_reject_bad_inputs(self):
        from audio_mask import combine_views
        pair = np.eye(2, 4)
        for invalid in [[], [pair], [pair, pair.T], [pair, pair[:, :-1]],
                        [pair, pair * np.nan], [pair, pair * 0], [pair, pair + 1j]]:
            with self.assertRaises(ValueError):
                combine_views(invalid)

    def test_averages_distinct_estimates_after_alignment(self):
        from audio_mask import combine_views
        x = np.eye(2, 4)
        y = x.copy()
        y[1, 2] = 1
        expected = x.copy()
        expected[1, 2] = 1 / (1 + np.sqrt(2))
        np.testing.assert_allclose(combine_views([x, -y[::-1]]), expected)
