"""Offline two-source supervision with an explicit absent enrollment."""


def enrollment_loss(masks, power):
    """Compare fixed-order A, B, absent predictions on each shared mixture.

    The first two masks should recover complementary power ratios. The third
    request must return silence even though the input mixture is unchanged.
    """
    import torch

    if (power.ndim != 4 or power.shape[1] != 2 or not power.numel()
            or masks.shape != (len(power), 3, *power.shape[2:])
            or masks.device != power.device or masks.dtype != power.dtype
            or masks.dtype not in (torch.float32, torch.float64)):
        raise ValueError("expected three masks and two aligned source powers")
    total = power.sum(1, keepdim=True)
    target = power / total.clamp_min(1e-8)
    weight = total.clamp_min(1e-8).pow(.3)
    weight = weight / weight.sum((2, 3), keepdim=True)
    present = ((masks[:, :2] - target).square() * weight).sum((2, 3)).mean()
    absent = (masks[:, 2:].square() * weight).sum((2, 3)).mean()
    return (2 * present + absent) / 3


def profile_response(ratios, present, profiles):
    """Audit all enrollment RMS ratios on one fixed two-speaker recording.

    Higher energy does not prove ownership. This is a negative control for
    conditioning that passes similar amounts of audio for every profile.
    """
    from math import isfinite

    people = set(profiles)
    targets = set(present)
    if (len(people) != len(profiles) or len(people) < 3 or set(ratios) != people
            or len(targets) != 2 or len(present) != 2 or not targets <= people):
        raise ValueError("expected a complete profile matrix with two distinct targets")
    if any(type(x) not in (float, int) or not isfinite(x) or x < 0 for x in ratios.values()):
        raise ValueError("expected finite nonnegative RMS ratios")
    weakest = min(ratios[k] for k in targets)
    strongest = max(ratios[k] for k in people - targets)
    return dict(minimum_present=weakest, maximum_absent=strongest,
                distinct=weakest > strongest)


def channel_costs(weights, stems, reference):
    """Return wanted-signal distortion and rival leakage for each training frame.

    Stems have shape (frames, 2 speakers, 2 receivers, samples), wanted first.
    Reference holds the corresponding two omni signals. Compare each speaker
    separately so phase cancellation in the mix cannot hide an error. Normalize
    against the same per-frame speech energy, leaving silent frames at zero
    when all stems are silent. Only simulated training data supplies the stems.
    """
    import torch

    if (stems.ndim != 4 or stems.shape[1:3] != (2, 2) or not stems.numel()
            or weights.shape != (len(stems),)
            or reference.shape != (len(stems), 2, stems.shape[-1])
            or stems.dtype not in (torch.float32, torch.float64)
            or any(x.device != stems.device or x.dtype != stems.dtype
                   for x in (weights, reference))):
        raise ValueError("expected aligned two-speaker two-receiver frames")
    if (not ((weights >= 0) & (weights <= 1)).all()
            or not torch.isfinite(stems).all() or not torch.isfinite(reference).all()):
        raise ValueError("expected finite speech and convex receiver weights")
    selected = torch.lerp(stems[:, :, 1], stems[:, :, 0], weights[:, None, None])
    energy = reference.square().sum((1, 2)).clamp_min(1e-8)
    distortion = (selected[:, 0] - reference[:, 0]).square().sum(1) / energy
    leakage = selected[:, 1].square().sum(1) / energy
    return distortion, leakage


def phase_sensitive_mask(mixture, target):
    """Offline real gain minimizing complex squared error per STFT bin.

    Only attenuation is allowed. A silent mixture cannot reconstruct a
    cancelled target, so use zero gain there. Requires isolated supervision.
    """
    import torch

    if (mixture.shape != target.shape or mixture.numel() == 0
            or mixture.device != target.device or mixture.dtype != target.dtype
            or mixture.dtype not in (torch.complex64, torch.complex128)
            or not torch.isfinite(mixture).all() or not torch.isfinite(target).all()):
        raise ValueError("expected matching finite complex spectra")
    power = mixture.abs().square()
    projection = (target * mixture.conj()).real
    return (projection / power.masked_fill(power == 0, 1)).clamp(0, 1)


def spatial_wiener(pair, mask):
    """Estimate the requested source at receiver zero from a shared soft mask.

    Offline full-recording covariance fit. The complex input is ordered
    (2 receivers, frequency, time), the real mask (frequency, time).
    The caller supplies synchronized, common-gain receiver spectra and must
    verify the returned spectrum's reconstructed waveform separately.
    """
    import torch

    if (pair.ndim != 3 or pair.shape[0] != 2 or not pair.numel()
            or pair.dtype not in (torch.complex64, torch.complex128)
            or mask.shape != pair.shape[1:] or mask.dtype != pair.real.dtype
            or pair.device != mask.device or not torch.isfinite(pair).all()
            or not ((mask >= 0) & (mask <= 1)).all()):
        raise ValueError("expected a finite receiver pair and aligned unit mask")
    x = pair.transpose(0, 1)
    covariance = x @ x.mH
    target = (x[:, :1] * mask[:, None]) @ x.mH
    # Relative diagonal loading handles near-coincident receivers. A silent
    # frequency bin has a zero cross-covariance and needs no amplification.
    power = covariance.diagonal(dim1=-2, dim2=-1).real.mean(-1)
    load = torch.where(power > 0, power * 1e-4, 1)
    regularized = covariance + load[:, None, None] * torch.eye(2, device=x.device)
    weights = torch.linalg.solve(regularized, target.mH)
    return (weights.mH @ x).squeeze(1)


def enrollment_contrast(present, absent):
    """Compare two unnormalized outputs on the same fixed mixture.

    Only the requested profile may vary. Separate energy suppression from
    waveform change so a gain-only response cannot mimic extraction.
    Silence has no waveform direction and is reported explicitly.
    """
    import numpy as np

    x, y = (np.asarray(v) for v in (present, absent))
    if (x.ndim != 1 or x.shape != y.shape or not x.size
            or any(v.dtype.kind not in "fiu" or not np.isfinite(v).all() for v in (x, y))):
        raise ValueError("expected aligned finite mono estimates")
    a, b = x.astype(float), y.astype(float)
    scale = max(np.abs(a).max(), np.abs(b).max())
    if scale:
        a /= scale
        b /= scale
    u, v = np.linalg.norm(a), np.linalg.norm(b)
    similarity = None
    if u and v:
        similarity = min(1., abs(float((a / u) @ (b / v))))
    return dict(similarity=similarity, present_louder=bool(u > v),
                present_silent=not u, absent_silent=not v)
