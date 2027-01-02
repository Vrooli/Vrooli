import unittest

import numpy as np

from audio_speaker_windows import (enrolled_quiet_scores, quiet_interval_agreement,
                                   quiet_interval_similarity, select_words, unit, windows)


class VoiceWindows(unittest.TestCase):
    def test_edge_context_is_shared(self):
        sizes = []
        def embed(x):
            sizes.append(len(x))
            return [0., 4.]
        x = np.ones(48000, dtype=float)
        bank = windows(x, embed)
        self.assertEqual(len(bank), 6)
        self.assertEqual(sizes, [48000])
        np.testing.assert_array_equal(bank[0], [0, 1])
        self.assertEqual(windows(x[:31000], embed), [])
        self.assertEqual(windows(np.zeros_like(x), embed), [None] * 6)
        self.assertEqual(sizes, [48000])

    def test_never_accept_word_fragments(self):
        tokens = [" go", " inter", "rupt", " now"]
        times = [0., .4, .5, 1.]
        bank = [[1., 0.], [0., 2.], [1., 0.]]
        self.assertEqual(select_words(tokens, times, bank, [1., 0.], .4), "go now")
        self.assertEqual(select_words(tokens, times, bank, [0., 1.], .4), "")
        self.assertEqual(select_words(tokens, times, [], [1., 0.], .4), "")

    def test_invalid_and_missing_evidence(self):
        for vector in ([], [0.], [[1]], [np.nan], [np.inf]):
            with self.assertRaises(ValueError):
                unit(vector)
        for times in ([1., 0.], [0.], [np.nan, 0.]):
            with self.assertRaises(ValueError):
                select_words([" a", " b"], times, [], [1], .4)
        self.assertEqual(select_words([" a"], [0.], [None], [1], .4), "")
        self.assertEqual(select_words([" a"], [0.], [[10., 10.]], [1., 0.], .8), "")

    def test_pool_preserves_uncertainty_and_separates_turns(self):
        from audio_speaker_windows import pool_turns
        bank = pool_turns([[1., 0.], [.6, .8], None, [-1., 0.]], .4)
        np.testing.assert_allclose(bank[:2], [[.8, .4], [.8, .4]])
        self.assertIsNone(bank[2])
        np.testing.assert_allclose(bank[3], [-1., 0.])
        self.assertEqual(select_words([" a"], [0.], bank, [1, 0], .85), "")
        self.assertEqual(select_words([" a"], [0.], bank, [1, 0], .75), "a")

    def test_adjacent_windows_do_not_share_samples_or_shift_at_edges(self):
        from audio_speaker_windows import boundary_similarity
        calls = []

        def embed(x):
            calls.append(x.tolist())
            return [x.mean(), 0.]

        x = np.array([1., 2., 3., 4., -1., -2., -3., -4.])
        actual = boundary_similarity(x, [1, 2, 4, 6, 7], 2, embed)
        self.assertEqual(actual, [None, 1., -1., 1., None])
        self.assertEqual(calls, [[1., 2.], [3., 4.], [-1., -2.], [-3., -4.]])

    def test_boundary_requires_both_sides(self):
        from audio_speaker_windows import boundary_similarity
        x = np.array([1., 1., 0., 0.])
        self.assertEqual(boundary_similarity(x, [2], 2, lambda _: [1.]), [None])
        for pos, width in [([1, 1], 1), ([3, 2], 1), ([1.2], 1), ([5], 2), ([-1], 1), ([1], 0)]:
            with self.assertRaises(ValueError):
                boundary_similarity(x, pos, width, lambda _: [1.])
        with self.assertRaises(ValueError):
            boundary_similarity(x * np.nan, [2], 2, lambda _: [1.])

    def test_final_sentence_cut_keeps_subwords_and_timing(self):
        from audio_speaker_windows import final_sentence_cut
        parts = [" Hello", ".", " We", " agree", "!", " Can", "cel", "."]
        times = [0., .2, .3, .4, .5, .6, .7, .8]
        cut = final_sentence_cut(parts, times)
        self.assertEqual(cut, (5, .6))
        self.assertEqual("".join(parts[cut[0]:]), " Cancel.")
        self.assertIsNone(final_sentence_cut([" 3", ".", "14", " units", "."], times[:5]))
        self.assertIsNone(final_sentence_cut([" Wait", ".", " "], times[:3]))
        self.assertIsNone(final_sentence_cut([], []))

    def test_final_sentence_cut_rejects_unaligned_tokens(self):
        from audio_speaker_windows import final_sentence_cut
        for times in [[0], [0, float("nan")], [.2, .1], [-.1, .1]]:
            with self.assertRaises(ValueError):
                final_sentence_cut([" Hello.", " Stop"], times)


class WindowWidths(unittest.TestCase):
    def test_short_windows_keep_half_second_clock_and_tail(self):
        observed = []
        def embed(x):
            observed.append((x[0], len(x)))
            return [1, 0]
        x = np.arange(18000, dtype=float)
        self.assertEqual(len(windows(x, embed, width=8000)), 3)
        self.assertEqual(observed, [(0, 8000), (8000, 8000), (10000, 8000)])
        observed.clear()
        self.assertEqual(len(windows(x, embed, width=16000)), 3)
        self.assertEqual(observed, [(0, 16000), (2000, 16000)])
        self.assertEqual(windows(x[:7999], embed, width=8000), [])

    def test_invalid_width(self):
        for width in (True, -1, 7998, 8001, 16000.):
            with self.assertRaises(ValueError):
                windows(np.ones(32000), lambda x: [1], width=width)


class QuietInterval(unittest.TestCase):
    def test_compares_only_interior_with_both_flanks(self):
        clips = []
        def embed(clip):
            clips.append(clip)
            return [3, 4] if len(clips) == 1 else [0, 2]

        a = np.ones(8000)
        b = a / 1000
        x = np.concatenate((a, b, -a))
        self.assertAlmostEqual(quiet_interval_similarity(x, embed), .8)
        np.testing.assert_array_equal(clips[0], np.concatenate((a, -a)))
        np.testing.assert_array_equal(clips[1], b)

    def test_requires_nonempty_interior_and_context(self):
        a = np.ones(8000)
        b = a / 1000
        for x in (a, np.tile(a, 4), np.tile(b, 4), np.r_[a, a * 0, a],
                  np.r_[a[:-320], b, a, a], np.r_[a, a, b[:-320], a],
                  np.r_[a, a, b, a[:-1]]):
            self.assertIsNone(quiet_interval_similarity(x, self.fail))

    def test_rejects_invalid_pcm_and_embedding(self):
        a = np.ones(8000)
        for x in (a * 2, a * np.nan, a.astype(np.int16), a[:, None]):
            with self.assertRaises(ValueError):
                quiet_interval_similarity(x, self.fail)
        with self.assertRaises(ValueError):
            quiet_interval_similarity(np.r_[a, a / 1000, a], lambda _: [0])

    def test_weaker_neighbor_limits_agreement(self):
        a = np.ones(64000)
        b = np.full(80000, .001)
        clips = []
        def embed(x):
            clips.append(x)
            return [1, 0] if x[0] > 0 else [0, 1]

        for sign in (-1, 1):
            clips.clear()
            x = np.r_[sign * a, b, -sign * a]
            self.assertEqual(quiet_interval_agreement(x, embed), 0)
            self.assertEqual(list(map(len, clips)), [80000, 32000, 32000])
        self.assertEqual(quiet_interval_agreement(np.r_[a, b, a], embed), 1)
        for x in (a, np.r_[a, b, b[:320], a]):
            self.assertIsNone(quiet_interval_agreement(x, self.fail))


class EnrolledQuietScores(unittest.TestCase):
    def test_measures_only_the_original_context_and_enhanced_middle(self):
        a = np.ones(8000)
        original = np.r_[a, .001 * a, -a]
        enhanced = np.r_[-a, .5 * a, a]
        def embed(clip):
            return [0, 2] if clip[0] == .5 else [clip[0], 0]

        untouched = original.copy()
        self.assertEqual(enrolled_quiet_scores(original, enhanced, embed, [3, 0]),
                         (8000, 16000, (1., 0., -1.)))
        np.testing.assert_array_equal(original, untouched)
        self.assertEqual(enrolled_quiet_scores(original, enhanced * 0, embed, [-3, 0]),
                         (8000, 16000, (-1., None, 1.)))

    def test_missing_or_misaligned_evidence(self):
        x = np.ones(32000)
        self.assertIsNone(enrolled_quiet_scores(x, x, self.fail, [1]))
        for y in (x[:-1], x * np.nan, x * 2, x[:, None]):
            with self.assertRaises(ValueError):
                enrolled_quiet_scores(x, y, self.fail, [1])
