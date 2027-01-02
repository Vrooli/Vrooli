"""Differentiable counterpart to audio_mask.reconstruct for offline training."""
from audio_mask import _WINDOW


def reconstruct(mixture, mask):
    """Preserve reference padding, phase and original length through backpropagation."""
    import torch

    size = _WINDOW["nperseg"]
    hop = size - _WINDOW["noverlap"]
    if (mixture.ndim != 1 or mixture.numel() < size
            or mixture.dtype not in (torch.float32, torch.float64)
            or not torch.isfinite(mixture).all()):
        raise ValueError("expected a finite mono float waveform of at least one window")
    length = mixture.numel()
    frames = 1 + (length + hop - 1) // hop
    if (mask.shape != (size // 2 + 1, frames) or mask.device != mixture.device
            or mask.dtype != mixture.dtype or not ((mask >= 0) & (mask <= 1)).all()):
        raise ValueError("expected aligned mask weights in [0, 1] with matching device and dtype")
    window = torch.hann_window(size, dtype=mixture.dtype, device=mixture.device)
    # SciPy zero-extends the last partial hop. Torch otherwise drops it.
    padded = torch.nn.functional.pad(mixture, (0, -length % hop))
    spectrum = torch.stft(padded, size, hop, window=window, pad_mode="constant", return_complex=True)
    return torch.istft(spectrum * mask, size, hop, window=window, length=length)


def paired_loss(predicted, power, *, squared=True):
    """Score complementary masks with one source assignment per utterance.

    power contains aligned STFT powers of both training stems, before mixing.
    The network sees only the mixture. Supervision must never reach inference.
    """
    import torch

    if (predicted.ndim != 3 or not predicted.numel()
            or power.shape != (len(predicted), 2, *predicted.shape[1:])
            or power.device != predicted.device or predicted.dtype != power.dtype
            or predicted.dtype not in (torch.float32, torch.float64)):
        raise ValueError("expected aligned floating-point batch, frequency and frame axes")
    total = power.sum(1)
    target = power[:, 0] / total.clamp_min(1e-8)
    weight = total.clamp_min(1e-8).pow(.3)

    def error(reference):
        delta = predicted - reference
        residual = delta.square() if squared else delta.abs()
        return (residual * weight).sum((1, 2)) / weight.sum((1, 2))

    return torch.minimum(error(target), error(1 - target)).mean()
