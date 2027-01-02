import unittest

import numpy as np

from audio_speaker_enrollment import calibrate_profile, enrollment_views, profile_score, stable_match


class EnrollmentTest(unittest.TestCase):
    def test_equal_weight_and_order(self):
        views = enrollment_views(np.diag([2., 4., 9.]))
        np.testing.assert_allclose(views[0], np.ones(3) / np.sqrt(3))
        np.testing.assert_allclose(views[1:], (1 - np.eye(3)) / np.sqrt(2))

    def test_invalid_takes(self):
        for take in ([0, 0], [float("inf"), 0], [1], [2, 0], [-1, 0]):
            with self.assertRaises(ValueError):
                enrollment_views([[1, 0], [0, 1], take])
        with self.assertRaises(ValueError):
            enrollment_views(np.eye(2))

    def test_abstention(self):
        good = [.8] * 5
        weak = [.8] * 4 + [.5]
        self.assertEqual(stable_match({"a": good, "b": weak}, .5), "a")
        for bank in ({}, {"a": weak}, {"a": good, "b": good}):
            self.assertIsNone(stable_match(bank, .5))
        for bad in ([], [.6]*3, [np.nan]*4, [1.1]*4):
            with self.assertRaises(ValueError):
                stable_match({"a": good, "b": bad}, .5)
        with self.assertRaises(ValueError):
            stable_match({}, np.nan)

    def test_profile_floor_and_equal_identity_weight(self):
        takes = [[1, .1], [1, 0], [1, -.1]]
        other = [[0, 1], [.1, 1]]
        kw = dict(present=[[1, .2]], absent=[[.3, 1]])
        model = calibrate_profile(takes, [other], **kw)
        repeated = calibrate_profile(takes, [other * 3], **kw)
        self.assertAlmostEqual(model["floor"], repeated["floor"])
        self.assertGreater(profile_score(model, [3, 0]), model["floor"])
        self.assertLess(profile_score(model, [.3, 1]), model["floor"])
        overlap = calibrate_profile(takes, [other], present=[[0, 1]], absent=[[1, 0]])
        self.assertLessEqual(profile_score(overlap, [1, 0]), overlap["floor"])

    def test_profile_rejects_missing_controls_and_bad_geometry(self):
        with self.assertRaises(ValueError):
            calibrate_profile(np.eye(3), [[[1, 1, 0]]], present=[], absent=[[0, 0, 1]])
        with self.assertRaises(ValueError):
            profile_score({"center": [0], "views": np.eye(4)}, [1, 0, 0, 0])

    def test_shared_veto_only_tightens_and_keeps_conditioning(self):
        from audio_speaker_enrollment import shared_veto_floors

        def model(axis, floor):
            return {"views": [axis] * 4, "center": [0, 0], "floor": floor}

        bank = {"a": model([1, 0], .9), "b": model([0, 1], .1)}
        # The outsider's highest raw similarity is .8. A separated estimate
        # requested for b only belongs to b, even if it resembles a more.
        floors = shared_veto_floors(bank, [[4, 3]], separated={"b": [[1, 0]]})
        self.assertEqual(floors, {"a": .9, "b": .8})
        self.assertEqual(bank["b"]["floor"], .1)
        self.assertFalse(profile_score(bank["b"], [3, 4]) > floors["b"])
        self.assertEqual(shared_veto_floors(bank, [[4, 3]], separated={"b": [[0, 1]]}),
                         {"a": 1., "b": 1.})

    def test_shared_veto_requires_calibration_evidence(self):
        from audio_speaker_enrollment import shared_veto_floors

        model = {"views": [[1, 0]] * 4, "center": [0, 0], "floor": .5}
        for bank, raw, conditioned in (
            ({}, [[1, 0]], {}),
            ({"a": model}, [], {}),
            ({"a": model}, [[1, 0]], {"other": [[1, 0]]}),
            ({"a": dict(model, floor=np.nan)}, [[1, 0]], {}),
            ({"a": model}, [[1, 0]], {"a": [[np.inf, 0]]}),
        ):
            with self.assertRaises(ValueError):
                shared_veto_floors(bank, raw, separated=conditioned)
