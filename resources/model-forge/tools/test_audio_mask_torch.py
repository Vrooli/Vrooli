import unittest
import numpy as np
import audio_mask
from audio_mask_torch import reconstruct

try:
    import torch
except ImportError:
    torch = None


@unittest.skipIf(torch is None, "requires PyTorch training runtime")
class TrainingMaskTests(unittest.TestCase):
    def test_matches_reference_at_partial_and_complete_hops(self):
        rng = np.random.default_rng(243)
        for length in (512, 513, 639, 640, 8311):
            x = rng.normal(size=length)
            weights = rng.random(audio_mask.spectrum(x).shape)
            expected = audio_mask.reconstruct(x, weights)
            for dtype in (torch.float32, torch.float64):
                with self.subTest(length=length, dtype=dtype):
                    actual = reconstruct(torch.tensor(x, dtype=dtype), torch.tensor(weights, dtype=dtype))
                    np.testing.assert_allclose(actual.numpy(), expected, atol=1e-6)

    def test_backward_reaches_final_partial_frame(self):
        x = torch.zeros(1025, dtype=torch.float64)
        x[-1] = 1
        w = torch.full((257, 10), .4, dtype=x.dtype, requires_grad=True)
        output = reconstruct(x, w)
        output[-1].backward()
        self.assertAlmostEqual(w.grad.sum().item(), 1)
        self.assertGreater(w.grad[:, -1].sum().item(), 0)

    def test_invalid_masks_and_waveforms(self):
        x = torch.ones(512)
        w = torch.ones(257, 5)
        for bad in (w[:-1], w.double(), w * float("nan"), -w, w * 1.1):
            with self.assertRaises(ValueError):
                reconstruct(x, bad)
        for bad in (x[None], x[:-1], x.long(), x * float("inf")):
            with self.assertRaises(ValueError):
                reconstruct(bad, w)

    def test_assignment_is_per_utterance_and_never_per_frame(self):
        from audio_mask_torch import paired_loss
        a = torch.tensor([[[1., 0.]], [[0., 1.]]])
        stems = torch.stack([a, 1-a], 1)
        for squared in [False, True]:
            self.assertEqual(paired_loss(a, stems, squared=squared).item(), 0.)
            self.assertEqual(paired_loss(a, stems.flip(1), squared=squared).item(), 0.)
            self.assertEqual(paired_loss(a[:1].repeat(2, 1, 1), stems, squared=squared).item(), 0.)
            pred = torch.ones_like(a, requires_grad=True)
            loss = paired_loss(pred, stems, squared=squared)
            self.assertEqual(loss.item(), .5)
            loss.backward()
            self.assertTrue(torch.isfinite(pred.grad).all())
        with self.assertRaises(ValueError):
            paired_loss(a, stems[:, :1])
