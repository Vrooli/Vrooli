import unittest

from audio_enrolled_mask import enrollment_loss

try:
    import torch
except ImportError:
    torch = None


@unittest.skipIf(torch is None, "requires PyTorch training runtime")
class EnrolledMaskTests(unittest.TestCase):
    def setUp(self):
        self.power = torch.tensor([[[[1., 0.]], [[0., 1.]]]])
        self.correct = torch.cat([self.power, torch.zeros_like(self.power[:, :1])], 1)

    def test_swapping_profiles_requires_swapping_outputs(self):
        self.assertEqual(enrollment_loss(self.correct, self.power).item(), 0)
        swapped = self.correct[:, [1, 0, 2]]
        self.assertGreater(enrollment_loss(swapped, self.power).item(), .6)
        self.assertEqual(enrollment_loss(swapped, self.power.flip(1)).item(), 0)

    def test_absent_request_must_suppress_the_same_mixture(self):
        leak = self.correct.clone()
        leak[:, 2] = 1
        self.assertAlmostEqual(enrollment_loss(leak, self.power).item(), 1/3)
        self.assertGreater(enrollment_loss(torch.zeros_like(leak), self.power).item(), 0)

    def test_collapsed_outputs_have_distinct_gradients(self):
        pred = torch.full_like(self.correct, 1/3, requires_grad=True)
        enrollment_loss(pred, self.power).backward()
        self.assertLess(pred.grad[0, 0, 0, 0], 0)
        self.assertGreater(pred.grad[0, 1, 0, 0], 0)
        self.assertTrue((pred.grad[:, 2] > 0).all())

    def test_wrong_axes_are_rejected(self):
        for masks in (self.power, self.correct.transpose(1, 2), self.correct.double()):
            with self.assertRaises(ValueError):
                enrollment_loss(masks, self.power)


class ProfileMatrixTests(unittest.TestCase):
    def test_weakest_target_must_exceed_every_absent_profile(self):
        from audio_enrolled_mask import profile_response
        scores = dict(a=.6, b=.4, c=.1, d=.4)
        self.assertFalse(profile_response(scores, "ab", "abcd")["distinct"])
        scores["d"] = .2
        self.assertEqual(profile_response(scores, "ab", "abcd"),
                         dict(minimum_present=.4, maximum_absent=.2, distinct=True))
        with self.assertRaises(ValueError):
            profile_response(scores, "ab", "abcde")
        with self.assertRaises(ValueError):
            profile_response(scores, "aa", "abcd")
        scores["d"] = float("nan")
        with self.assertRaises(ValueError):
            profile_response(scores, "ab", "abcd")


@unittest.skipIf(torch is None, "requires PyTorch training runtime")
class ChannelCostsTests(unittest.TestCase):
    def setUp(self):
        from audio_enrolled_mask import channel_costs
        self.costs = channel_costs
        self.ref = torch.ones(1, 2, 4)
        self.stems = torch.zeros(1, 2, 2, 4)
        self.stems[0, 0, 0] = 1
        self.stems[0, 1, 1] = 1

    def test_identical_mixes_do_not_hide_a_speaker_swap(self):
        # Each receiver has the same mixture but only one contains wanted speech.
        w = torch.tensor([.5], requires_grad=True)
        d, l = self.costs(w, self.stems, self.ref)
        self.assertEqual((d.item(), l.item()), (.125, .125))
        (4 * d + l).sum().backward()
        self.assertAlmostEqual(w.grad.item(), -2.5)
        for weights, stems in ((1., self.stems), (0., self.stems.flip(2))):
            costs = self.costs(torch.tensor([weights]), stems, self.ref)
            self.assertEqual([x.item() for x in costs], [0, 0])

    def test_rival_only_and_silent_frames(self):
        self.ref[:, 0] = 0
        self.stems[:, 0] = 0
        w = torch.tensor([0.])
        d, l = self.costs(w, self.stems, self.ref)
        self.assertEqual((d.item(), l.item()), (0, 1))
        costs = self.costs(w, self.stems * 0, self.ref * 0)
        self.assertEqual([x.item() for x in costs], [0, 0])

    def test_rejects_misaligned_and_invalid_supervision(self):
        for w in ([1.1], [-.1], [float("nan")], [.1, .2]):
            with self.assertRaises(ValueError):
                self.costs(torch.tensor(w), self.stems, self.ref)
        with self.assertRaises(ValueError):
            self.costs(torch.ones(1), self.stems, self.ref[:, :, :-1])
        with self.assertRaises(ValueError):
            self.costs(torch.ones(1), self.stems * float("inf"), self.ref)


@unittest.skipIf(torch is None, "requires PyTorch training runtime")
class PhaseSensitiveTests(unittest.TestCase):
    def test_rotated_target_cancellation_and_clipping(self):
        from audio_enrolled_mask import phase_sensitive_mask
        mix = torch.tensor([2j, 1j, 1j, 0j, 1j])
        target = torch.tensor([3+1j, -2j, 2j, 1j, 1+0j])
        gain = phase_sensitive_mask(mix, target)
        torch.testing.assert_close(gain, torch.tensor([.5, 0., 1., 0., 0.]))
        for candidate in torch.linspace(0, 1, 21):
            self.assertTrue(((gain*mix-target).abs() <= (candidate*mix-target).abs()).all())

    def test_rejects_broadcast_nonfinite_and_magnitude_inputs(self):
        from audio_enrolled_mask import phase_sensitive_mask
        mix = torch.tensor([1j, 2j])
        for bad in (mix[:1], mix.abs(), mix * float('nan')):
            with self.assertRaises(ValueError):
                phase_sensitive_mask(mix, bad)


@unittest.skipIf(torch is None, "requires PyTorch training runtime")
class SpatialFilterTests(unittest.TestCase):
    def test_separates_sources_with_distinct_spatial_signatures(self):
        from audio_enrolled_mask import spatial_wiener
        # First and second halves correspond to opposite receiver phases.
        pair = torch.tensor([[[1, 1, 2, 2]], [[1j, 1j, -2j, -2j]]], dtype=torch.complex64)
        mask = torch.tensor([[1., 1., 0., 0.]])
        for scale in (1., .0001, 100.):
            wanted = spatial_wiener(pair * scale, mask) / scale
            torch.testing.assert_close(wanted, pair[0] * mask, rtol=.001, atol=.001)
            other = spatial_wiener(pair * scale, 1-mask) / scale
            torch.testing.assert_close(other, pair[0] * (1-mask), rtol=.001, atol=.001)

    def test_no_output_for_silence_or_absent_mask(self):
        from audio_enrolled_mask import spatial_wiener
        pair = torch.ones(2, 4, 5, dtype=torch.complex128)
        mask = torch.zeros_like(pair[0].real)
        for samples, gains in [(pair, mask), (pair * 0, 1-mask)]:
            torch.testing.assert_close(spatial_wiener(samples, gains), pair[0] * 0)
        self.assertTrue(torch.isfinite(spatial_wiener(pair, 1-mask)).all())

    def test_requires_aligned_finite_inputs(self):
        from audio_enrolled_mask import spatial_wiener
        pair = torch.ones(2, 4, 5, dtype=torch.complex64)
        mask = torch.ones_like(pair[0].real)
        for samples, gains in [(pair[:1], mask), (pair.real, mask), (pair, mask.T),
                               (pair, -mask), (pair, mask*2), (pair, mask*float("nan")),
                               (pair*float("inf"), mask)]:
            with self.assertRaises(ValueError):
                spatial_wiener(samples, gains)


class EnrollmentContrastTests(unittest.TestCase):
    def test_gain_or_polarity_alone_does_not_separate(self):
        from audio_enrolled_mask import enrollment_contrast
        report = enrollment_contrast([8, -4], [-2, 1])
        self.assertTrue(report["present_louder"])
        self.assertAlmostEqual(report["similarity"], 1)
        self.assertEqual(enrollment_contrast([1, 0], [0, 1])["similarity"], 0)

    def test_silence_is_distinct_from_orthogonal_outputs(self):
        from audio_enrolled_mask import enrollment_contrast
        report = enrollment_contrast([1, 0], [0, 0])
        self.assertIsNone(report["similarity"])
        self.assertTrue(report["absent_silent"])
        self.assertFalse(report["present_silent"])
        self.assertFalse(enrollment_contrast([0], [0])["present_louder"])
        for other in ([], [1, 2], [float("inf")], [True]):
            with self.assertRaises(ValueError):
                enrollment_contrast([1], other)
