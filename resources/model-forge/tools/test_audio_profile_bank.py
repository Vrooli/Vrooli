import unittest

from audio_profile_bank import build, extraction_loss, load_bank, spatial_extract

try:
    import torch
except ImportError:
    torch = None


@unittest.skipIf(torch is None, "requires PyTorch training runtime")
class ProfileBankTests(unittest.TestCase):
    def test_roster_and_shape(self):
        roster = ["first", "second", "third"]
        model = build(roster)
        roster.reverse()
        self.assertEqual(model.profiles, ("first", "second", "third"))
        masks, presence = model(torch.ones(2, 5, 257, dtype=torch.complex64))
        self.assertEqual(masks.shape, (2, 3, 5, 257))
        self.assertEqual(presence.shape, (2, 3))
        for bad in ([], ["a", "a"], [" "], "abc"):
            with self.assertRaises(ValueError):
                build(bad)

    def test_distinguishes_profiles_and_suppresses_absent_output(self):
        stems = torch.tensor([[[[1., 0.]]], [[[0., 1.]]]], dtype=torch.complex64)
        mix = stems.sum(0)
        assignments = torch.tensor([[0], [1]])
        logits = torch.zeros(1, 3, 1, 2, requires_grad=True)
        presence = torch.zeros(1, 3, requires_grad=True)
        loss = extraction_loss(mix, logits, presence, stems, assignments)
        loss.backward()
        self.assertEqual(logits.grad.sign().tolist(), [[[[-1, 1]], [[1, -1]], [[1, 1]]]])
        self.assertEqual(presence.grad.sign().tolist(), [[-1, -1, 1]])
        for ids in ([[1], [1]], [[-1], [2]], [[0], [4]]):
            with self.assertRaises(ValueError):
                extraction_loss(mix, logits, presence, stems, torch.tensor(ids))
        outsider = extraction_loss(mix, logits, presence, stems, torch.full_like(assignments, 3))
        self.assertTrue((torch.autograd.grad(outsider, presence)[0] > 0).all())

    def test_checkpoint_binds_profile_order(self):
        from io import BytesIO

        original = build(["a", "b"]).eval()
        data = BytesIO()
        torch.save(dict(profiles=original.profiles, weights=original.state_dict()), data)
        data.seek(0)
        with self.assertRaisesRegex(ValueError, "profile order"):
            load_bank(data, ["b", "a"])
        data.seek(0)
        restored = load_bank(data, ["a", "b"])
        self.assertFalse(restored.training)
        spectrum = torch.ones(1, 3, 257, dtype=torch.complex64)
        torch.testing.assert_close(restored(spectrum), original(spectrum))

    def test_spatial_phase_and_reference(self):
        # Each voice speaks alone once, then both speak simultaneously.
        # One reaches mic two in quadrature, the other in phase.
        pair = torch.tensor([[[1], [1], [2]], [[1j], [1], [1+1j]]], dtype=torch.complex64)
        masks = torch.eye(2).unsqueeze(-1)
        result = spatial_extract(pair[:, :2], masks)
        torch.testing.assert_close(result, masks.to(pair.dtype), rtol=0, atol=.005)
        self.assertTrue(torch.isfinite(spatial_extract(pair, torch.ones(1, 3, 1))).all())
        self.assertFalse(spatial_extract(pair, torch.zeros(1, 3, 1)).any())

    def test_spatial_rejects_bad_masks(self):
        pair = torch.ones(2, 4, 3, dtype=torch.complex64)
        for masks in (torch.ones(1, 3, 4), torch.zeros(0, 4, 3),
                      torch.full((1, 4, 3), float("nan")), torch.full((1, 4, 3), 1.1)):
            with self.assertRaises(ValueError):
                spatial_extract(pair, masks)
