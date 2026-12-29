import unittest

import numpy as np

from audio_gap import Gap, retry_windows, token_gaps


class TokenGaps(unittest.TestCase):
    def test_empty_and_short(self):
        for n in (0, 1, 1599, 47999):
            self.assertEqual(token_gaps(np.zeros(n), []), [])

    def test_activity_threshold_and_edges(self):
        x = np.zeros(96000)
        x[16000:24000] = .05
        self.assertEqual(token_gaps(x, [3]), [Gap(0, 0, 3, True), Gap(1, 3, 6, False)])
        x[22400:] = 0
        self.assertFalse(token_gaps(x, [3])[0].active)
        self.assertFalse(token_gaps(np.full(48000, .05), [])[0].active)

    def test_reject_invalid_trace(self):
        for times in ([2, 1], [-1], [4], [float("nan")], [[1]]):
            with self.assertRaises(ValueError):
                token_gaps(np.zeros(48000), times)
        for x in (np.zeros((2, 1)), np.array([np.inf]), np.zeros(4, dtype=int)):
            with self.assertRaises(ValueError):
                token_gaps(x, [])

    def test_budget_includes_context_and_skips_whole_input(self):
        gaps = [Gap(0, 0, 3, True), Gap(1, 3, 6, True)]
        self.assertEqual(list(retry_windows(gaps, 96000, budget_samples=64000)), [(0, 0, 64000)])
        self.assertEqual(list(retry_windows(gaps, 96000, budget_samples=63999)), [])
        self.assertEqual(list(retry_windows(gaps[:1], 48000, budget_samples=50000)), [])


class WordRecovery(unittest.TestCase):
    def recover(self, tokens, times, *, base=("We", " home"), index=1):
        from audio_gap import recover_words
        return recover_words(base, Gap(index, 2, 6, True), 16000, tokens, times)

    def test_restore_word_edges_and_attached_punctuation(self):
        self.assertEqual(self.recover([" We", " walk", "ed", " slow", "ly", ".", " Home"],
                                      [1., 1.36, 1.6, 4.48, 4.6, 4.72, 5.]),
                         "walked slowly.")

    def test_never_split_base_or_expand_into_context(self):
        self.assertIsNone(self.recover([" missing"], [3], base=("pre", "fix")))
        self.assertIsNone(self.recover([" spread", "ing"], [1.1, 1.7]))
        self.assertIsNone(self.recover([" spread", "ing"], [4.3, 4.95]))
        self.assertIsNone(self.recover(["."], [3]))
        self.assertIsNone(self.recover([], []))

    def test_decline_ambiguous_repeat_without_deduplicating_content(self):
        self.assertIsNone(self.recover([" we", " walked"], [1.7, 2.1]))
        self.assertIsNone(self.recover([" near", " HOME."], [3, 4]))
        self.assertEqual(self.recover([" very", " very", " far"], [2, 3, 4]), "very very far")

    def test_invalid_alignment(self):
        for times in ([], [float("nan")], [-1], [7]):
            with self.assertRaises(ValueError):
                self.recover([" walk"], times)


class BoundedRecovery(unittest.TestCase):
    def test_callback_receives_only_budgeted_audio(self):
        from audio_gap import recover_gaps, Recovery
        x = np.zeros(160000)
        x[16000:32000] = .1
        x[112000:144000] = .1

        def decode(audio):
            np.testing.assert_array_equal(audio, x[:64000])
            return [" Please", " keep"], [.55, 1.8]

        result = recover_gaps(x, [" this", " safe"], [3., 6.], decode, budget_samples=64000)
        self.assertEqual(result, Recovery("Please keep this safe", 1, 64000, 1))

    def test_empty_retry_is_charged_and_preserves_draft(self):
        from audio_gap import recover_gaps, Recovery
        x = np.zeros(128000)
        x[80000:110000] = .1
        tokens, times = [" Stay", " here."], [1., 4.]
        result = recover_gaps(x, tokens, times, lambda clip: ([], []), budget_samples=80000)
        self.assertEqual(result, Recovery("Stay here.", 1, 80000, 0))
        result = recover_gaps(x, tokens, times, lambda clip: ([" Now."], [2.]), budget_samples=80000)
        self.assertEqual(result.text, "Stay here. Now.")


class ContextTest(unittest.TestCase):
    def test_opposing_neighbor_cannot_be_overruled_by_a_match(self):
        from audio_gap import context_similarity
        gap = Gap(0, 6, 10, True)
        x = np.ones(16 * 16000)
        x[10 * 16000:] = -1

        def embed(samples):
            return [float(samples.mean()), 0]

        for scene in (x, x[::-1]):
            self.assertEqual(context_similarity(scene, gap, embed), -1)
        # An edge omission can have only one usable neighbor.
        self.assertEqual(context_similarity(x, Gap(0, 0, 4, True), embed), 1)
        self.assertEqual(context_similarity(x, Gap(0, 12, 16, True), embed), -1)

    def test_score_uses_interior_and_excludes_edges(self):
        from audio_gap import context_similarity
        x = np.ones(16 * 16000)
        x[6 * 16000:10 * 16000] = -1
        sizes = []

        def embed(clip):
            sizes.append(len(clip))
            self.assertTrue(np.all(clip == clip[0]))
            return [2 * clip[0], 0]

        self.assertEqual(context_similarity(x, Gap(0, 6, 10, True), embed), -1)
        self.assertEqual(sizes, [48000, 80000, 80000])
        self.assertIsNone(context_similarity(x, Gap(0, 0, 16, True), embed))
        with self.assertRaises(ValueError):
            context_similarity(x, Gap(0, 6, 10, True), lambda _: [np.nan])

    def test_declined_insert_charges_retry_and_preserves_text(self):
        from audio_gap import recover_gaps, Recovery, context_similarity
        x = np.zeros(128000)
        x[80000:110000] = .1

        def accept(gap):
            score = context_similarity(x, gap, lambda _: [1])
            return score is not None and score > .4

        result = recover_gaps(x, [" Stay", " here."], [1., 4.],
                              lambda clip: ([" Now."], [2.]), budget_samples=80000,
                              accept_gap=accept)
        self.assertEqual(result, Recovery("Stay here.", 1, 80000, 0))


class PauseBoundaryTests(unittest.TestCase):
    def test_gap_size_and_support(self):
        from audio_gap import pause_boundary
        def recording(left, gap, right):
            return np.repeat([1.] * left + [.01] * gap + [1.] * right, 320)
        self.assertEqual(pause_boundary(recording(37, 16, 37)), 45 * 320)
        for counts in [(37, 15, 37), (36, 16, 37), (37, 16, 36)]:
            self.assertIsNone(pause_boundary(recording(*counts)))

    def test_tie_prefers_later_gap_and_ignores_tail(self):
        from audio_gap import pause_boundary
        signal = np.repeat(([1.] * 40 + [0.] * 20) * 2 + [1.] * 40, 320)
        self.assertEqual(pause_boundary(np.r_[signal, np.ones(13)]), 110 * 320)
        for x in (np.zeros(16000), np.ones(17), np.ones(80000)):
            self.assertIsNone(pause_boundary(x))
        with self.assertRaises(ValueError):
            pause_boundary(np.array([float("nan")]))


class BalancedSections(unittest.TestCase):
    def test_unbroken_coverage_including_partial_frames(self):
        from audio_gap import balanced_sections
        self.assertEqual(balanced_sections(np.zeros(0)), [])
        for n in (1, 336000, 336001, 672001, 2283723):
            intervals = balanced_sections(np.zeros(n))
            self.assertEqual(len(intervals), (n + 335999) // 336000)
            cursor = 0
            for start, stop in intervals:
                self.assertEqual(start, cursor)
                self.assertGreater(stop, start)
                self.assertLessEqual(stop - start, 27 * 16000 + 1)
                cursor = stop
            self.assertEqual(cursor, n)

    def test_pause_and_low_energy_fallback(self):
        from audio_gap import balanced_sections
        x = np.ones(40 * 16000)
        x[18 * 16000:19 * 16000] = 0
        self.assertEqual(balanced_sections(x)[0][1], int(18.5 * 16000))
        x[:] = 1
        x[21 * 16000:21 * 16000 + 1600] = .1
        self.assertEqual(balanced_sections(x)[0][1], 21 * 16000 + 800)
        with self.assertRaises(ValueError):
            balanced_sections(np.array([np.nan]))
