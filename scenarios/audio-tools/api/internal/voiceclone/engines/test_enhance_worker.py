import unittest

import numpy as np

from enhance_worker import enhance


class TestEnhance(unittest.TestCase):
    def test_breathy_branch_across_lowpass_boundary(self):
        for rate in (8000, 12000, 14000, 14001, 16000, 48000):
            with self.subTest(rate=rate):
                noise = np.random.default_rng(42).normal(0, 0.04, rate + 1)
                x = np.diff(noise)
                out, stats = enhance(x, rate)
                self.assertEqual(stats["method"], "bandwidth-limited")
                self.assertEqual(out.shape, x.shape)
                self.assertTrue(np.isfinite(out).all())
                self.assertGreater(np.std(out), 0.01)


class TestPCM16(unittest.TestCase):
    def test_every_signed_sample_survives_wav_round_trip(self):
        import tempfile
        from pathlib import Path
        from enhance_worker import read_wav, write_wav

        pcm = np.arange(-32768, 32768, dtype=np.float64) / 32768
        with tempfile.TemporaryDirectory() as directory:
            path = str(Path(directory) / "samples.wav")
            write_wav(path, np.r_[-1.5, pcm, 1.0, 1.5], 16000)
            restored, rate = read_wav(path)
        self.assertEqual(rate, 16000)
        np.testing.assert_array_equal(restored, np.r_[pcm[0], pcm, pcm[-1], pcm[-1]])
