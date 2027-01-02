import unittest

from audio_residual_controls import matched_noise

try:
    import torch
except ImportError:
    torch = None


@unittest.skipIf(torch is None, "requires PyTorch")
class ResidualTests(unittest.TestCase):
    def test_matched_noise_including_an_odd_partial_frame(self):
        rng = torch.Generator().manual_seed(616)
        for length in (960, 977):
            noise = torch.randn(length, generator=rng)
            residual = torch.randn(length, generator=rng)
            residual[:320] = 0
            result = matched_noise(residual, noise, shift_samples=170)
            for x in result.values():
                self.assertEqual(x.shape, noise.shape)
                torch.testing.assert_close(x.norm(), residual.norm())
            for a, b in zip(result["envelope"].split(320), residual.split(320), strict=True):
                torch.testing.assert_close(a.norm(), b.norm())
            torch.testing.assert_close(result["shifted"].roll(-170), residual)
            torch.testing.assert_close(torch.fft.rfft(result["phase"]).abs(),
                                       torch.fft.rfft(residual).abs(), atol=3e-5, rtol=1e-5)
            torch.testing.assert_close(result["white"] / result["white"].norm(), noise / noise.norm())

    def test_invalid_controls(self):
        x = torch.ones(641)
        for y in (x[:-1], x.double(), x * float("nan"), x[:, None], x * 0,
                  torch.cat((x[:-1], torch.zeros(1)))):
            with self.assertRaises(ValueError):
                matched_noise(x, y, shift_samples=1)
        for shift in (0, True, len(x)):
            with self.assertRaises(ValueError):
                matched_noise(x, x, shift_samples=shift)
        with self.assertRaises(ValueError):
            matched_noise(x * 0, x, shift_samples=1)
