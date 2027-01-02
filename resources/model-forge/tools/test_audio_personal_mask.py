import tempfile
import unittest
from pathlib import Path

from audio_personal_mask import Separator, build_model, export

try:
    import torch
except ImportError:
    torch = None


@unittest.skipIf(torch is None, "requires PyTorch")
class PersonalMaskTest(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.path = Path(directory.name) / "local.npz"
        self.model = build_model(2)
        self.pin = export(self.path, self.model, ["z", "a"])
        self.engine = Separator(self.path, self.pin)

    def test_exact_length_and_no_amplification_of_silence(self):
        # A zero-logit mask is exactly one half, independent of the input.
        with torch.no_grad():
            for param in self.engine.model.parameters():
                param.zero_()
        for pcm in [torch.zeros(1), torch.linspace(-.01, .01, 1643)]:
            got = self.engine.separate(pcm, "a", sample_rate=16000)
            torch.testing.assert_close(got, pcm / 2, atol=1e-7, rtol=1e-6)

    def test_profile_order_and_identity(self):
        self.assertEqual(self.engine.profiles, ("z", "a"))
        pcm = torch.rand(1600)
        with torch.no_grad():
            z = torch.stft(pcm[None], 512, 128, window=torch.hann_window(512),
                           return_complex=True, pad_mode="constant")
            mask = self.model(z.abs(), torch.tensor([1]))
            expected = torch.istft(z * mask, 512, 128, window=torch.hann_window(512), length=1600)
        torch.testing.assert_close(self.engine.separate(pcm, "a", sample_rate=16000), expected[0])
        with self.assertRaises(ValueError):
            self.engine.separate(pcm, "unknown", sample_rate=16000)

    def test_reject_misbound_artifact(self):
        with self.assertRaisesRegex(ValueError, "digest"):
            Separator(self.path, "0" * 64)
        for names in [["a", "a"], ["z", "a", "b"]]:
            with self.assertRaises(ValueError):
                export(self.path, self.model, names)

    def test_invalid_audio(self):
        for x, rate in [(torch.zeros(10), 8000), (torch.zeros(2, 8), 16000),
                        (torch.tensor([float("nan")]), 16000), (torch.tensor([1.1]), 16000)]:
            with self.assertRaises(ValueError):
                self.engine.separate(x, "a", sample_rate=rate)
