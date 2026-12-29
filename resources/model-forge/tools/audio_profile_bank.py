"""Offline fixed-roster speech extraction. Profile order is part of the weights."""


def build(profiles):
    """Predict every enrolled mask and presence logit in one bidirectional pass.

    Input is a complex 512-point STFT (batch, time, 257). Train on normalized
    16 kHz PCM with a 160-sample hop. New identities require retraining.
    """
    import torch
    from torch import nn

    if (not isinstance(profiles, (tuple, list)) or not profiles
            or not all(isinstance(p, str) and p.strip() for p in profiles)
            or len(set(profiles)) != len(profiles)):
        raise ValueError("expected ordered, unique profile identifiers")

    class Bank(nn.Module):
        def __init__(self):
            super().__init__()
            self.profiles = tuple(profiles)
            self.front = nn.Sequential(nn.Linear(257, 160), nn.LayerNorm(160), nn.SiLU())
            self.core = nn.GRU(160, 128, 2, bidirectional=True, batch_first=True)
            self.head = nn.Linear(256, len(self.profiles) * 257)
            self.presence = nn.Linear(256, len(self.profiles))

        def forward(self, spectrum):
            if (spectrum.ndim != 3 or not spectrum.numel()
                    or spectrum.shape[-1] != 257 or not spectrum.is_complex()):
                raise ValueError("expected batched complex time-frequency spectra")
            frames = self.front((spectrum.abs() + .01).log())
            hidden, _ = self.core(frames)
            masks = self.head(hidden).view(*spectrum.shape[:2], len(self.profiles), 257)
            return masks.transpose(1, 2), self.presence(hidden.mean(1))

    return Bank()


def extraction_loss(mixture, logits, presence, sources, assignments):
    """Joint magnitude and identity loss for two distinct source speakers.

    Each source has a profile index or the sentinel equal to roster size
    for an outsider. Every nonparticipating profile has a silence target.
    The mixture can include noise absent from the isolated speech labels.
    """
    import torch
    from torch.nn import functional as F

    if (mixture.ndim != 3 or not mixture.numel() or not mixture.is_complex()
            or presence.ndim != 2 or presence.shape[0] != len(mixture)
            or not presence.numel() or logits.shape != (*presence.shape, *mixture.shape[1:])
            or sources.shape != (2, *mixture.shape) or sources.dtype != mixture.dtype
            or assignments.shape != (2, len(mixture)) or assignments.dtype != torch.long
            or logits.dtype != mixture.real.dtype or presence.dtype != logits.dtype
            or any(v.device != mixture.device for v in (sources, assignments, logits, presence))):
        raise ValueError("expected aligned mixture, masks, source pair and profile labels")
    count = presence.shape[1]
    if (torch.any((assignments < 0) | (assignments > count))
            or torch.any((assignments[0] == assignments[1]) & (assignments[0] < count))):
        raise ValueError("invalid or repeated enrolled identity")
    ids = F.one_hot(assignments, count + 1)[..., :count].to(logits.dtype)
    active = ids.sum(0)
    target = (sources.abs()[:, :, None] * ids[..., None, None]).sum(0)
    estimate = logits.sigmoid() * mixture.abs()[:, None]
    error = ((estimate + .001).sqrt() - (target + .001).sqrt()).square().mean((2, 3))
    return (error * (1 + 3 * active)).mean() + .8 * F.binary_cross_entropy_with_logits(presence, active)


def load_bank(path, profiles):
    """Restore a CPU inference model only for the requested profile order."""
    import torch

    model = build(profiles)
    checkpoint = torch.load(path, map_location="cpu", weights_only=True)
    saved = checkpoint.get("profiles") if isinstance(checkpoint, dict) else None
    if not isinstance(saved, (list, tuple)) or tuple(saved) != model.profiles:
        raise ValueError("checkpoint profile order does not match requested roster")
    model.load_state_dict(checkpoint["weights"])
    return model.eval()


def spatial_extract(pair, masks):
    """Souden MVDR on a synchronous STFT pair using soft profile masks.

    Inputs are complex [2, frames, bins] and real probabilities
    [profiles, frames, bins]. Each output uses the first mic as reference.
    A normalized covariance discards absolute mask scale, so these outputs
    must never be used as evidence that a requested speaker is present.
    """
    import torch

    if (pair.ndim != 3 or pair.shape[0] != 2 or pair.dtype not in
            (torch.complex64, torch.complex128) or masks.ndim != 3
            or masks.shape[1:] != pair.shape[1:] or not masks.numel()
            or masks.dtype != pair.real.dtype or masks.device != pair.device
            or not torch.isfinite(pair).all() or not ((masks >= 0) & (masks <= 1)).all()):
        raise ValueError("expected finite stereo spectra and aligned profile probabilities")

    x = pair.permute(2, 1, 0)
    weights = masks.transpose(1, 2).unsqueeze(-1)

    def covariance(w):
        # Samples are rows. X^H W X is the conjugate of the usual spatial
        # covariance, so the solved column applies directly to the samples.
        return x.mH @ (x * w) / w.sum(-2, keepdim=True).clamp_min(1e-8)

    def trace(matrix):
        return matrix.diagonal(dim1=-2, dim2=-1).real.sum(-1, keepdim=True)

    target = covariance(weights)
    noise = covariance(1 - weights)
    load = (trace(noise) * .001 + 1e-7).unsqueeze(-1)
    identity = torch.eye(2, dtype=masks.dtype, device=pair.device)
    gain = torch.linalg.solve(noise + load * identity, target)
    column = gain[..., 0] / trace(gain).clamp_min(1e-12)
    return (x @ column.unsqueeze(-1)).squeeze(-1).transpose(1, 2)
