import unittest
import numpy as np

from audio_word_energy import contributions, word_evidence


class WordEnergyTests(unittest.TestCase):
    def setUp(self):
        self.a = np.ones(3200)
        self.b = np.tile([1., -1.], 1600)
        self.parts = contributions(self.a + 3 * self.b, [8*self.a, -self.b])
        self.words = [{"word":" run", "start":0., "end":.05},
                      {"word":"ning", "start":.05, "end":.10},
                      {"word":".", "start":.10, "end":.11}]

    def test_channel_scale_sign_and_requested_voice(self):
        np.testing.assert_allclose(self.parts, [self.a, 3*self.b])
        segments = [{"words":self.words}]
        self.assertEqual(word_evidence(self.parts, segments, 0), ["opposite"])
        self.assertEqual(word_evidence(self.parts, segments, 1), ["no_veto"])
        self.assertEqual(word_evidence(self.parts[::-1], segments, 1), ["opposite"])

    def test_rejects_misalignment_and_does_not_infer_from_silence_or_rank_one(self):
        with self.assertRaises(ValueError):
            contributions(self.a[:-1], [self.a, self.b])
        same = contributions(self.a, [self.b, self.b])
        self.assertIsNone(same)
        for parts in [same, np.zeros_like(self.parts)]:
            self.assertEqual(word_evidence(parts, [{"words":self.words}], 0), ["unknown"])

    def test_no_borrowing_timing_from_adjacent_words(self):
        for end in [.01, .25, float("nan"), -1, None]:
            words = [dict(self.words[0], end=end), dict(self.words[1], word=" word")]
            self.assertEqual(word_evidence(self.parts, [{"words":words}], 0), ["unknown", "unknown"])
        invalid = [self.words[0], dict(self.words[1], start=.03)]
        self.assertEqual(word_evidence(self.parts, [{"words":invalid}], 0), ["unknown"])


class SpeechBandGapTests(unittest.TestCase):
    def test_recovers_relative_energy_despite_channel_normalization(self):
        from audio_word_energy import speech_band_gap_db
        time = np.arange(16000) / 16000
        a = np.sin(2*np.pi*900*time)
        b = np.sin(2*np.pi*1500*time)
        for channels in ([a, b], [b*9, -a/4]):
            gap = speech_band_gap_db(a + 4*b, channels)
            self.assertAlmostEqual(gap, 20*np.log10(4), delta=.03)

    def test_missing_evidence_is_not_equal_energy(self):
        from audio_word_energy import speech_band_gap_db
        a, b = np.eye(2, 300)
        self.assertIsNone(speech_band_gap_db(a, [a, a]))
        self.assertIsNone(speech_band_gap_db(a, [a, b]))
        with self.assertRaises(ValueError):
            speech_band_gap_db(a, [a, b*np.nan])
