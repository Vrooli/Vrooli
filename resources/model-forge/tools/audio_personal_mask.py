"""Offline closed-roster speech separation. A mask is not speaker verification."""

import hashlib
import json
from pathlib import Path


def build_model(count):
    """One shared separator, conditioned on the ordered enrollment index."""
    import torch
    from torch import nn

    class PersonalMask(nn.Module):
        def __init__(self):
            super().__init__()
            self.emb = nn.Embedding(count, 48)
            self.inp = nn.Sequential(nn.Linear(257, 128), nn.LayerNorm(128), nn.SiLU())
            self.rnn = nn.GRU(176, 128, 2, batch_first=True, bidirectional=True)
            self.head = nn.Sequential(nn.Linear(256, 257))

        def forward(self, magnitude, indices):
            rms = magnitude.square().mean((1, 2), keepdim=True).sqrt().clamp_min(1e-7)
            frames = self.inp(torch.log1p(10 * magnitude / rms).transpose(1, 2))
            speaker = self.emb(indices)[:, None].expand(-1, frames.size(1), -1)
            features, _ = self.rnn(torch.cat([frames, speaker], 2))
            return self.head(features).transpose(1, 2).sigmoid()

    return PersonalMask()


def _roster(names):
    if (not isinstance(names, list) or len(names) < 2
            or any(not isinstance(s, str) or not s.strip() for s in names)
            or len(set(names)) != len(names)):
        raise ValueError("expected distinct ordered profile IDs")
    return tuple(names)


def export(path, model, names):
    """Bind the embedding order and weights into one non-pickle artifact."""
    import numpy as np

    if len(_roster(names)) != model.emb.num_embeddings:
        raise ValueError("embedding count differs from roster")
    weights = {k: v.detach().cpu().numpy() for k, v in model.state_dict().items()}
    with Path(path).open("xb") as out:
        np.savez(out, roster_v1=json.dumps(names), **weights)
    return hashlib.sha256(Path(path).read_bytes()).hexdigest()


class Separator:
    """CPU research inference on one 16 kHz mono float recording at a time."""

    def __init__(self, path, sha256):
        import io
        import numpy as np
        import torch

        data = Path(path).read_bytes()
        if hashlib.sha256(data).hexdigest() != sha256:
            raise ValueError("model digest mismatch")
        with np.load(io.BytesIO(data), allow_pickle=False) as bundle:
            self.profiles = _roster(json.loads(bundle["roster_v1"].item()))
            model = build_model(len(self.profiles))
            weights = {k: torch.from_numpy(bundle[k]) for k in bundle.files if k != "roster_v1"}
            if any(w.dtype != torch.float32 or not torch.isfinite(w).all() for w in weights.values()):
                raise ValueError("expected finite float32 model parameters")
            model.load_state_dict(weights, strict=True)
        self.model = model.eval()
        self.window = torch.hann_window(512)

    def separate(self, pcm, profile, *, sample_rate):
        import torch

        index = self.profiles.index(profile)
        if (sample_rate != 16000 or pcm.ndim != 1 or not pcm.numel()
                or pcm.dtype != torch.float32 or pcm.device.type != "cpu"
                or not torch.isfinite(pcm).all() or pcm.abs().max() > 1):
            raise ValueError("expected normalized mono float32 CPU samples at 16 kHz")
        with torch.inference_mode():
            z = torch.stft(pcm[None], 512, 128, window=self.window,
                           return_complex=True, pad_mode="constant")
            mask = self.model(z.abs(), torch.tensor([index]))
            # Never peak-normalize here. Suppressed audio may be a different speaker.
            return torch.istft(z * mask, 512, 128, window=self.window, length=len(pcm))[0]
