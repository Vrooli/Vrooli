import unittest
from audio_presence_calibration import bound, candidates, cutoff, similarities


class CalibrationTest(unittest.TestCase):
    def test_release_floor_requires_a_strict_margin_and_preserves_verification(self):
        from math import nextafter
        from audio_presence_calibration import release_floor
        self.assertEqual(release_floor([.3, .8], [.2, .6], .4), .7)
        self.assertEqual(release_floor([.3], [.2], .4), .4)
        self.assertIsNone(release_floor([.3], [.3], .4))
        self.assertIsNone(release_floor([.8], [], .4))
        self.assertGreater(release_floor([nextafter(.5, 1.)], [.5], .4), .5)
        with self.assertRaises(ValueError):
            release_floor([float("nan")], [.2], .4)

    def test_release_route_uses_the_entire_capture(self):
        import numpy as np
        from audio_presence_calibration import release_route
        t = np.arange(16000) / 16000
        voice, rumble = (np.sin(2 * np.pi * hz * t) for hz in (500, 90))
        self.assertEqual(release_route(np.zeros_like(t)), "fast")
        self.assertEqual(release_route(np.r_[voice, rumble * .25]), "fast")
        self.assertEqual(release_route(np.r_[rumble, voice * .25]), "strong")

    def test_distinct_peak_times_do_not_imply_agreement(self):
        r = candidates([1., 0., 0.], [0., 1., 0.])
        self.assertEqual(r, dict(first=1., second=1., joint=.5, sustained=.5))
        self.assertEqual(candidates([1., 0.], [1., 0.])["sustained"], .5)

    def test_similarity_is_independent_of_vector_magnitude(self):
        self.assertEqual(similarities([[0, 1], [2, 0]], [4, 0]).tolist(), [0., 1.])

    def test_strict_bound_does_not_break_ties(self):
        self.assertEqual(bound([.9, .8, .7], [.1, .8, .8], 1),
                         dict(budget=1, false_accepts=0, retained=1))
        self.assertEqual(cutoff([.1, .8, .8], 2), .1)

    def test_invalid_trials_fail_closed(self):
        for a, b in [([1.], [1.]), ([0., 1.], [0.]), ([0., 2.], [0., 1.]),
                     ([float("nan"), .5], [.1, .2])]:
            with self.assertRaises(ValueError):
                candidates(a, b)
        for n in [-1, 1, True]:
            with self.assertRaises(ValueError):
                cutoff([.1], n)

    def test_hiding_solo_speaker_keeps_other_competitors_and_ties(self):
        from audio_presence_calibration import missing_speaker_control
        def compare(scores):
            return missing_speaker_control(scores, "reader", floor=.25, lead=.125)
        self.assertEqual(compare(dict(reader=.75, a=.5, b=.25)),
                         dict(eligible=2, local=1, all_known=0, speaker_missing=1))
        self.assertEqual(compare(dict(reader=.75, a=.5, b=.375))["speaker_missing"], 0)
        self.assertEqual(compare(dict(reader=.25, a=.75, b=.375))["all_known"], 1)
        for invalid in (dict(a=.8, b=.5, c=.2), dict(reader=.4, b=.3),
                        dict(reader=.4, a=.7, b=float("nan"))):
            with self.assertRaises(ValueError):
                compare(invalid)


class WindowExtrema(unittest.TestCase):
    def test_aligns_by_sample_including_final_short_stride(self):
        from audio_presence_calibration import window_extrema
        result = window_extrema({10: 1, 20: 0, 23: -.5}, {20: 1, 23: 0, 10: 0},
                                endpoints=iter([10, 20, 23]))
        self.assertEqual(result, dict(first_low=-.5, first_high=1, second_low=0,
                                      second_high=1, joint_low=-.25, joint_high=.5))

    def test_equal_counts_cannot_hide_shift_or_omission(self):
        from audio_presence_calibration import window_extrema
        a = {10: 1, 20: 0}
        for ticks, b in [([10, 20], {11: 0, 21: 1}), ([10, 20, 21], a),
                         ([10, 10, 20], a), ([20, 10], a), ([10, 20], {10: True, 20: 1}),
                         ([10, 20], {10: 0, 20: float("nan")})]:
            with self.assertRaises(ValueError):
                window_extrema(a, b, endpoints=ticks)


class FrameActivity(unittest.TestCase):
    def test_replacement_and_silence(self):
        from audio_presence_calibration import activity_counts
        labels = [[False, False], [True, False], [True, True]]
        scores = [[.7, .1], [.5, .8], [.6, 1.]]
        self.assertEqual(activity_counts(labels, scores, threshold=.5), {
            "quiet": dict(frames=1, exact=0, hits=0, missed=0, extra=1),
            "solo": dict(frames=1, exact=0, hits=0, missed=1, extra=1),
            "overlap": dict(frames=1, exact=1, hits=2, missed=0, extra=0),
        })

    def test_contiguous_windows_keep_profiles_separate(self):
        from audio_presence_calibration import peak_activity
        x = [[1., 0.], [0., .5], [1., 1.]]
        self.assertEqual(peak_activity(x, frames=2).tolist(), [.5, .75])
        for width in [0, True, 4]:
            with self.assertRaises(ValueError):
                peak_activity(x, frames=width)

    def test_bad_evidence(self):
        from audio_presence_calibration import activity_counts
        for x in ([[float("nan")]], [[1.1]], [[True]], [], [[.5, .5]]):
            with self.assertRaises(ValueError):
                activity_counts([[True]], x, threshold=.5)
        for y in ([[1]], [[True], [True]]):
            with self.assertRaises(ValueError):
                activity_counts(y, [[.5]], threshold=.5)
