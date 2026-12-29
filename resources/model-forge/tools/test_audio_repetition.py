import unittest

import numpy as np

from audio_repetition import RepeatEvidence, repetition_evidence


class RepeatTests(unittest.TestCase):
    labels = ["-", "|", "A", "B", "C", "D"]

    def frames(self, copies=8):
        ids = [0]
        for label in ("A|B|C|" * copies):
            ids.extend([self.labels.index(label)] * 2 + [0])
        p = np.full((len(ids), len(self.labels)), .001)
        p[np.arange(len(ids)), ids] = .995
        return np.log(p)

    def test_rank_unusual_audio_at_the_same_phrase_position(self):
        from audio_repetition import repeat_word_distances

        frames = self.frames()
        text = "a b c " * 8
        n = 400 + 320 * (len(frames) - 1)
        pcm = np.zeros(n, dtype=np.int16)

        def distances(audio, draft=text):
            return repeat_word_distances(audio, frames, self.labels, draft)

        np.testing.assert_array_equal(distances(pcm), np.zeros(24))
        # A burst at the fifth B is six frames from either adjacent word.
        center = (1 + 4 * 18 + 6) * 320
        pcm[center + 100:center + 540] = 5000
        result = distances(pcm)
        self.assertEqual(int(result.argmax()), 13)
        self.assertEqual(np.count_nonzero(result), 1)
        self.assertIsNone(distances(pcm, text + "d"))
        self.assertIsNone(distances(pcm, "a b d " * 7))
        self.assertIsNone(distances(pcm, "a b z " * 8))
        with self.assertRaises(ValueError):
            distances(pcm[:-1])
        with self.assertRaises(ValueError):
            distances(pcm.astype(float))

    def test_complete_words_and_count_required(self):
        frames = self.frames()
        hit = repetition_evidence(frames, self.labels, "a b c! " * 8)
        self.assertEqual(hit.copies, 8)
        self.assertTrue(hit.supports_review)
        for candidate in ["a b d " * 8, "a b c " * 9, "a b c " * 7,
                          "a b c " * 8 + "d", "a " * 24]:
            self.assertIsNone(repetition_evidence(frames, self.labels, candidate))

    def test_blank_or_unsupported_evidence(self):
        frames = self.frames()
        self.assertIsNone(repetition_evidence(frames[:, [2, 1, 0, 3, 4, 5]],
                                              self.labels, "a b c " * 8))
        with self.assertRaises(ValueError):
            repetition_evidence(frames, self.labels[:-1], "a b c " * 8)
        with self.assertRaises(ValueError):
            repetition_evidence(frames[:0], self.labels, "a b c " * 8)

    def test_both_adjacent_counts_must_lose(self):
        for a, b in [(1, 0), (0, 1), (-1, 1), (1, -1)]:
            self.assertFalse(RepeatEvidence(8, a, b).supports_review)

    def test_unreachable_extra_copy_is_inconclusive(self):
        # A single frame per label fits eight copies but cannot fit nine.
        frames = self.frames()[1::3]
        self.assertIsNone(repetition_evidence(frames, self.labels, "a b c " * 8))

    def test_single_exception_needs_exact_words_and_acoustic_contrast(self):
        from dataclasses import replace
        for pos in (0, 4, 7):
            frames = self.frames()
            i = 1 + (pos * 6 + 4) * 3
            frames[i:i+2] = frames[i:i+2, [0, 1, 2, 3, 5, 4]]
            phrases = ["a b c"] * 8
            phrases[pos] = "a b d"
            candidate = " ".join(phrases)
            self.assertIsNone(repetition_evidence(frames, self.labels, "a b c " * 8))
            hit = repetition_evidence(frames, self.labels, candidate)
            self.assertIsNotNone(hit)
            self.assertTrue(hit.supports_review)
            self.assertGreater(hit.versus_uniform, 0)
            self.assertFalse(replace(hit, versus_uniform=-1).supports_review)
            self.assertFalse(replace(hit, versus_displaced=0).supports_review)

    def test_two_exceptions_in_greedy_audio_are_outside_scope(self):
        frames = self.frames()
        phrases = ["a b c"] * 8
        for pos in (1, 3):
            i = 1 + (pos * 6 + 4) * 3
            frames[i:i+2] = frames[i:i+2, [0, 1, 2, 3, 5, 4]]
            phrases[pos] = "a b d"
        self.assertIsNone(repetition_evidence(frames, self.labels, " ".join(phrases)))
        self.assertIsNone(repetition_evidence(frames, self.labels, "a b c " * 8))

    def test_position_support_never_certifies_disputed_context(self):
        frames = self.frames()
        for word in (2, 9):
            i = 1 + word * 6
            frames[i:i+2, :] = np.log(.001)
            frames[i:i+2, 5] = np.log(.995)
        candidate = "a b d " + "a b c " * 7
        hit = repetition_evidence(frames, self.labels, candidate)
        self.assertTrue(hit.supports_position)
        self.assertEqual(hit.disagreements, (9,))
        self.assertFalse(hit.supports_review)
        for wrong in (candidate.replace("a ", "d "), "a b c " * 7 + "a b d "):
            self.assertIsNone(repetition_evidence(frames, self.labels, wrong))


class SectionReviewTests(unittest.TestCase):
    context = "Please keep the original file and send it to Alice"
    primary = context + " " + "one two three " * 16

    def check(self, pieces, *, primary=None, budget=400000):
        from audio_repetition import section_review
        calls = []
        def decode(start, stop):
            self.assertEqual(start, calls[-1] if calls else 0)
            calls.append(stop)
            return pieces[len(calls)-1]
        hit = section_review(np.zeros(400000), primary or self.primary, decode,
                             budget_samples=budget, protected=["Alice", "Ben"])
        self.assertEqual(hit.samples_decoded, calls[-1] if calls else 0)
        return hit

    def test_budget_and_ordinary_drafts_never_decode(self):
        self.assertEqual(self.check([], budget=399999).reason, "budget")
        self.assertEqual(self.check([], primary=self.context).reason, "ordinary")
        self.assertEqual(self.check([], primary="a b c " * 17).reason, "insufficient context")

    def test_comparison_preserves_context_and_disputes(self):
        self.assertEqual(self.check([self.context, "tomorrow"]).alternative, self.context + " tomorrow")
        for a, b in [(self.context, "not tomorrow"), (self.context, "Ben"),
                     ("completely unrelated", "words"), (self.context, "")]:
            self.assertIsNone(self.check([a,b]).alternative)

    def test_stop_on_first_loop_and_count_boundary(self):
        self.assertEqual(self.check(["one two three " * 3]).reason, "persistent repetition")
        self.assertEqual(self.check([self.context + " one two three one two three one two",
                                     "three"]).reason, "persistent repetition")


class AnchoredCountTests(unittest.TestCase):
    def test_check_both_directions_with_surrounding_context(self):
        from audio_repetition import anchored_count_evidence
        labels = list("-|ABCD")
        def text(n):
            return "D A D " + "A B C " * n + "D B D"
        ids = [i for char in text(9).replace(" ", "|") for i in [labels.index(char), 0]]
        frames = np.full((len(ids), len(labels)), .001)
        frames[np.arange(len(ids)), ids] = .995
        frames = np.log(frames)
        primary = text(15).replace("D B D", "A B D B D")
        def check(other):
            return anchored_count_evidence(frames, labels, primary, other)
        self.assertTrue(check(text(9)).supports_review)
        for n in (1, 8):
            hit = anchored_count_evidence(frames, labels, text(n), text(9))
            self.assertIsNotNone(hit)
            self.assertTrue(hit.supports_review)
            self.assertEqual(hit.copies, 9)
        self.assertIsNone(anchored_count_evidence(frames, labels, text(0), text(9)))
        for n in (8, 10):
            self.assertFalse(check(text(n)).supports_review)
        for other in [primary, text(9)[:-6], text(9) + " D", text(9).replace("D A D", "D B D")]:
            self.assertIsNone(check(other))
