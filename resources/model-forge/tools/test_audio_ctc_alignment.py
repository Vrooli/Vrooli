import itertools
import unittest

import numpy as np

from audio_ctc_alignment import align


class AlignmentTests(unittest.TestCase):
    def test_matches_all_paths_including_blank_and_repeated_letters(self):
        frames = np.random.default_rng(127).dirichlet(np.ones(3), size=5)
        groups = {}
        for path in itertools.product(range(3), repeat=len(frames)):
            target = tuple(k for k, _ in itertools.groupby(path) if k)
            likelihood = np.prod(frames[np.arange(len(path)), path])
            groups.setdefault(target, []).append((likelihood, path))
        for target, candidates in groups.items():
            result = align(np.log(frames), target)
            self.assertAlmostEqual(np.exp(result.log_probability), sum(p for p, _ in candidates))
            path = max(candidates)[1]
            reconstructed = np.zeros(len(path), dtype=int)
            self.assertEqual(len(result.spans), len(target))
            for label, (start, end) in zip(target, result.spans):
                self.assertLess(start, end)
                reconstructed[start:end] = label
            np.testing.assert_array_equal(reconstructed, path)

    def test_impossible_alignment_yields_no_evidence(self):
        self.assertIsNone(align(np.log(np.full((2, 2), .5)), [1, 1]))
        self.assertIsNone(align(np.array([[0., -np.inf]]), [1]))

    def test_corrupt_inputs(self):
        x = np.log(np.full((3, 2), .5))
        for seq in ([0], [True], [-1], [1.1], [2]):
            with self.assertRaises(ValueError):
                align(x, seq)
        for invalid in (x[0], x[:0], x * np.nan, np.ones_like(x), x * 2):
            with self.assertRaises(ValueError):
                align(invalid, [1])

    def test_opposing_channel_hypotheses_need_both_acoustic_preferences(self):
        from audio_ctc_alignment import acoustic_conflict
        labels = list("-|AB")
        pins = ["a"*64, "b"*64]

        def emissions(text):
            x = np.full((len(text), len(labels)), .01)
            for i, char in enumerate(text):
                x[i, labels.index(char)] = .97
            return np.log(x)

        scores = dict(zip(pins, [emissions("A|B"), emissions("B|A")]))
        def check(mono="B A", primary=("A B", "B A")):
            return acoustic_conflict(mono, primary, ("A A", "B B"), pins, labels, scores.__getitem__)

        self.assertTrue(check())
        self.assertFalse(check("A B"))
        self.assertFalse(check("B A", ("A B", "B B")))
        self.assertFalse(check("B A", ("A C", "B A")))
        scores[pins[1]] = scores[pins[0]]
        self.assertFalse(check())

    def test_transcript_margin_is_signed_and_requires_both_hypotheses(self):
        from audio_ctc_alignment import transcript_margin
        labels = list("-|AB")
        frames = np.log(np.array([[.01, .01, .96, .02],
                                  [.01, .97, .01, .01],
                                  [.01, .01, .03, .95]]))
        def margin(a, b):
            return transcript_margin(frames, labels, a, b)
        self.assertAlmostEqual(margin("A B", "B A"), np.log(.96*.95/(.02*.03)))
        self.assertAlmostEqual(margin("b a", "A B"), -margin("A B", "B A"))
        self.assertEqual(margin("A B!", "a b"), 0)
        for invalid in ("", "a 7", "A C", "a a a", "bbb"):
            self.assertIsNone(margin("a b", invalid))
            self.assertIsNone(margin(invalid, "a b"))
        with self.assertRaises(ValueError):
            transcript_margin(frames, labels[:-1], "a", "b")


class PrefixTests(unittest.TestCase):
    def test_prefixes_equal_complete_independent_alignments(self):
        from audio_ctc_alignment import prefix_scores
        labels = list("-|AB")
        rng = np.random.default_rng(75)
        phrases = [["AA"], ["AA", "AB"], ["AA", "AB", "B"]]
        for n in (9, 10, 30, 70):
            p = rng.dirichlet(np.ones(len(labels)), size=n)
            frames = np.log(p)
            scores = prefix_scores(frames, labels, phrases)
            expected = [align(frames, [labels.index(c) for c in "|".join(words)])
                        for words in phrases]
            if None in expected:
                self.assertIsNone(scores)
            else:
                self.assertEqual(scores, tuple(a.log_probability for a in expected))
        with self.assertRaises(ValueError):
            prefix_scores(frames, labels, [["B"], ["AB"]])
        self.assertIsNone(prefix_scores(frames, labels, [["C"]]))
        self.assertIsNone(prefix_scores(np.array([[-np.inf, -np.inf, 0., -np.inf]]),
                                        labels, [["B"]]))

    def test_unreachable_rival_cannot_supply_infinite_margin(self):
        from audio_ctc_alignment import transcript_margin
        frames = np.array([[-np.inf, -np.inf, 0., -np.inf]])
        self.assertIsNone(transcript_margin(frames, list("-|AB"), "A", "B"))
