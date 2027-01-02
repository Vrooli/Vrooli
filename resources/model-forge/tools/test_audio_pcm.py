import io
import unittest
import wave

import numpy as np

from audio_pcm import model_wav


class ModelWav(unittest.TestCase):
    def test_peaks_saturate_without_wrapping_and_low_bits_survive(self):
        x = np.array([-2, -1, -1/32767, 0, 1/32767, 17/32767, 1, 2])
        for dtype in (np.float16, np.float32, np.float64):
            with wave.open(io.BytesIO(model_wav(x.astype(dtype)))) as stream:
                self.assertEqual(stream.getparams()[:4], (1, 2, 16000, len(x)))
                self.assertEqual(np.frombuffer(stream.readframes(len(x)), '<i2').tolist(),
                                 [-32767, -32767, -1, 0, 1, 17, 32767, 32767])

    def test_reject_invalid_audio(self):
        for bad in ([], [np.inf], [np.nan], [[0.]], [1], [1j]):
            with self.assertRaises(ValueError):
                model_wav(bad)
