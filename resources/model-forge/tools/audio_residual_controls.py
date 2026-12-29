"""Offline matched-energy controls for a separator's known noise contribution."""

from audio_scene import RATE


def matched_noise(residual, white, *, shift_samples):
    """Vary residual timing and coloration at fixed total energy on the 16 kHz clock.

    Both inputs are aligned mono waveforms before any peak normalization.
    Use independent white noise or the original white noise stem. Add each
    result to the same retained speech stem. No source labels go to inference.
    """
    import torch

    if (residual.ndim != 1 or residual.numel() < 2 or white.shape != residual.shape
            or residual.device != white.device or residual.dtype != white.dtype
            or residual.dtype not in (torch.float32, torch.float64)
            or not torch.isfinite(residual).all() or not torch.isfinite(white).all()):
        raise ValueError("expected aligned finite mono float waveforms")
    length = residual.numel()
    if type(shift_samples) is not int or not 0 < shift_samples < length:
        raise ValueError("expected a nonzero circular shift shorter than the recording")
    size = RATE // 50
    pad = -length % size

    def frames(x):
        return torch.nn.functional.pad(x, (0, pad)).reshape(-1, size)

    source = frames(white)
    levels = source.norm(dim=1, keepdim=True)
    energy = residual.norm()
    if not energy or not levels.all():
        raise ValueError("expected nonzero residual and white noise in each reference frame")
    envelope = source * (frames(residual).norm(dim=1, keepdim=True) / levels)
    magnitude = torch.fft.rfft(residual).abs()
    phase = torch.fft.rfft(white).angle()
    controls = {
        "white": white * (energy / white.norm()),
        "envelope": envelope.flatten()[:length],
        "phase": torch.fft.irfft(torch.polar(magnitude, phase), n=length),
        "shifted": residual.roll(shift_samples),
    }
    if not torch.isfinite(energy) or any(
            not torch.isclose(x.norm(), energy, rtol=1e-5, atol=0) for x in controls.values()):
        raise ValueError("control did not preserve residual energy")
    return controls
