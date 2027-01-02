import unittest

import numpy as np

from audio_speaker_phrases import phrases, suspect_ranges


class PhraseTest(unittest.TestCase):
    def setUp(self):
        self.audio = np.ones(96000, dtype='f')
        self.audio[32000:64000] = .25
        self.times = [.5, 2.5, 3, 5.]

    def ranges(self, a=.3, b=.2):
        return list(suspect_ranges(phrases(self.audio, self.times),
                                   [None, a, None], [None, b, None]))

    def test_token_boundaries(self):
        groups = phrases(self.audio, self.times)
        self.assertEqual([g[:3] for g in groups],
                         [(0, 1, False), (1, 3, True), (3, 4, False)])
        self.assertEqual(len(groups[1].samples), 20800)
        self.assertEqual(self.ranges(), [(1, 3)])
        self.times[0] += .01
        self.assertEqual(self.ranges(), [])

    def test_preserve_uncertain(self):
        for a, b in [(None, .1), (.1, None), (.1, .4), (.42415666580200195, .1)]:
            self.assertEqual(self.ranges(a, b), [])
        self.audio[32000:64000] = 0
        self.assertEqual(self.ranges(), [])
        self.audio[32000:64000] = .25
        self.audio[:16000] = .3
        self.assertEqual(self.ranges(), [])

    def test_reject_invalid(self):
        for t in [[-1], [7], [1, .2], [np.nan], [[1]], ['1']]:
            with self.assertRaises(ValueError):
                phrases(self.audio, t)
        for a in [np.nan, np.inf, -2]:
            with self.assertRaises(ValueError):
                self.ranges(a)
        with self.assertRaises(ValueError):
            list(suspect_ranges([], [], [0]))

    def test_edges(self):
        self.assertEqual(phrases(self.audio, []), [])
        groups = phrases(self.audio, [0, 0, 6])
        self.assertEqual([len(g.samples) for g in groups], [6400, 6400])
        self.assertEqual(list(suspect_ranges(groups, [0]*2, [0]*2)), [])
