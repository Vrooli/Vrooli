import unittest

import numpy as np

from audio_phrase_filter import Profile, enroll, filter_draft


class FilterTest(unittest.TestCase):
    def setUp(self):
        self.profile = Profile(np.array([1., 0.]), np.array([1., 0.]))
        self.x = np.zeros(96000, dtype='f')
        self.x[:12000] = .3
        self.x[37000:42000] = .5
        self.x[-16000:] = .8
        self.tokens = [" Wait", " Stranger", "!", " Next"]
        self.times = [.5, 2.5, 5.5, 5.6]

    def classify(self, sign, threshold, left, right):
        calls = []
        def we(clip):
            peak = round(float(clip.max()), 1)
            calls.append(peak)
            v = {.3: left, .5: 1., .8: right}[peak]
            return [v, np.sqrt(1-v*v)]
        model = dict(threshold=threshold, weights=dict(we=0., ec=0., context=sign))
        text, edits = filter_draft(self.x, self.tokens, self.times, model,
                                   self.profile, we, lambda x: [1., 0.])
        return text, len(calls)

    def test_bounds_match_full_decision(self):
        for sign in [-1, 0, 1]:
            for threshold in [-2., -.5, 0., .5, 2.]:
                for left in [-1., 0., 1.]:
                    for right in [-1., 0., 1.]:
                        text, calls = self.classify(sign, threshold, left, right)
                        drop = sign * max(left, right) > threshold
                        self.assertEqual(text, "Wait Next" if drop else "Wait Stranger! Next")
                        if not sign or abs(threshold) > 1:
                            self.assertEqual(calls, 1)
        self.assertEqual(self.classify(-1, 0., 1., -1.)[1], 2)

    def test_skip_unsupported_audio(self):
        self.x[:] = .1
        self.assertEqual(self.classify(1, -2, 1, 1), ("Wait Stranger! Next", 0))
        self.x[:] = 0
        self.assertEqual(self.classify(1, -2, 1, 1), ("Wait Stranger! Next", 0))

    def test_enrollment_and_alignment(self):
        takes = np.eye(4)
        p = enroll(iter(takes), lambda x: x, lambda x: x)
        np.testing.assert_allclose(p.ecapa, [.5]*4)
        np.testing.assert_allclose(p.wespeaker, p.ecapa)
        with self.assertRaises(ValueError):
            enroll([takes[0]]*4, lambda x: x, lambda x: x)
        self.times.pop()
        with self.assertRaises(ValueError):
            self.classify(1, 0, 1, 1)
