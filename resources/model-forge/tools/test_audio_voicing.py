import unittest

import numpy as np

from audio_voicing import choose_draft, needs_second_decode, pitch_periodicity


class TestPitchPeriodicity(unittest.TestCase):
    def test_gain_and_padding_preserve_voiced_audio(self):
        # A sustained 160 Hz tone spans two FFT batches.
        x = .8 * np.sin(2 * np.pi * np.arange(64000) / 100)
        p = pitch_periodicity(x)
        self.assertGreater(p, .8)
        self.assertAlmostEqual(p, pitch_periodicity(x / 1000))
        self.assertAlmostEqual(p, pitch_periodicity(np.pad(x, 16000)))
        self.assertFalse(needs_second_decode("draft", p))

    def test_noise_needs_a_draft(self):
        # Broadband noise also has weak pitch. It cannot undo abstention.
        p = pitch_periodicity(np.random.default_rng(4).uniform(-1, 1, 16000))
        self.assertLess(p, .2)
        self.assertFalse(needs_second_decode("  ", p))
        self.assertTrue(needs_second_decode("draft", p))

    def test_little_or_no_signal(self):
        for samples in (np.zeros(16000), np.ones(160), np.ones(3519)):
            self.assertIsNone(pitch_periodicity(samples))
        for value in (None, np.nan, -.1, .45):
            self.assertFalse(needs_second_decode("draft", value))
        self.assertTrue(needs_second_decode("draft", .449))

    def test_invalid_signal(self):
        for bad in ([32767], [np.inf], [np.nan], [1.01], [[0.]]):
            with self.assertRaises(ValueError):
                pitch_periodicity(bad)


class TestDrafts(unittest.TestCase):
    def test_abstentions_survive_the_retry(self):
        self.assertEqual(choose_draft("", "hallucinated draft"), "")
        self.assertEqual(choose_draft("original draft", ""), "original draft")

    def test_keep_near_matches_and_incomplete_alternatives(self):
        original = "Send the parcel home today."
        for alt in ("send the parcel home today", "Send one parcel home today.",
                    "Send the heavy parcel home today.", "Send the parcel home.",
                    "Please remove it."):
            self.assertEqual(choose_draft(original, alt), original)

    def test_replace_materially_different_alternatives(self):
        self.assertEqual(choose_draft("write that down for me", "take this note please"),
                         "take this note please")

    def test_disagreement_about_negation_keeps_original(self):
        first = "Please don't turn it down."
        second = "Please do turn this down."
        self.assertEqual(choose_draft(first, second), first)
        self.assertEqual(choose_draft(second, first), second)
