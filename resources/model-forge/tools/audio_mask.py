"""Offline separation evidence and ideal ratio labels for Model Forge scenes. Never a serving input."""
import io

import numpy as np
from scipy.signal import stft, istft

from audio_scene import RATE, digest

_WINDOW = dict(fs=RATE, nperseg=512, noverlap=384)


def load_separated(observed_pcm, payload, *, input_sha256, output_sha256):
    """Bind cached separator outputs to the exact 16 kHz capture used for training."""
    pcm = np.asarray(observed_pcm)
    if pcm.ndim != 1 or not pcm.size or pcm.dtype != np.dtype("<i2"):
        raise ValueError("expected 16 kHz mono little-endian PCM16")
    if digest(pcm.tobytes()) != input_sha256:
        raise ValueError("separator input differs from observed PCM")
    if digest(payload) != output_sha256:
        raise ValueError("separator payload hash mismatch")
    if not payload.startswith(np.lib.format.MAGIC_PREFIX):
        raise ValueError("expected one NPY array")
    channels = np.load(io.BytesIO(payload), allow_pickle=False)
    if (channels.shape != (2, pcm.size) or channels.dtype.kind != "f"
            or not np.isfinite(channels).all()):
        raise ValueError("expected two finite floating-point channels aligned to observation")
    return channels


def spectrum(signal):
    signal = np.asarray(signal, dtype=np.float64)
    if signal.ndim != 1 or signal.size < _WINDOW["nperseg"] or not np.isfinite(signal).all():
        raise ValueError("expected at least 512 finite mono samples at 16 kHz")
    return stft(signal, **_WINDOW)[2]


def ideal_mask(mixture, target):
    """Return a power ratio per frequency and frame for aligned, same-gain stems."""
    mix = np.asarray(mixture, dtype=np.float64)
    clean = np.asarray(target, dtype=np.float64)
    if mix.shape != clean.shape:
        raise ValueError("target must align with mixture")
    power = abs(spectrum(clean)) ** 2
    total = power + abs(spectrum(mix - clean)) ** 2
    return np.divide(power, total, out=np.zeros_like(power), where=total > 0)


def reconstruct(mixture, mask):
    """Apply an estimated or ideal mask, preserving mixture phase and sample count."""
    z = spectrum(mixture)
    mask = np.asarray(mask)
    if np.iscomplexobj(mask) or mask.shape != z.shape or not np.all((mask >= 0) & (mask <= 1)):
        raise ValueError("expected one finite weight in [0, 1] per time-frequency bin")
    return istft(z * mask, **_WINDOW)[1][:len(mixture)]


def _si_sdr(target, estimate):
    # Center before projection. Silence must never win by avoiding residual energy.
    clean = target - target.mean()
    output = estimate - estimate.mean()
    power = clean @ clean
    if power <= 0:
        raise ValueError("expected a nonconstant reference")
    if not output.any():
        return -100.0
    projected = clean * ((output @ clean) / power)
    error = output - projected
    floor = max(output @ output, np.finfo(float).tiny) * 1e-10
    ratio = max(projected @ projected, floor) / max(error @ error, floor)
    return float(10 * np.log10(ratio))


def score_swap(mixture, targets, estimates):
    """Score two enrollments on one mixture, in the same order as their stems.

    A successful switch requires each output to improve on the mixture and
    match its requested stem more closely than the competing stem.
    """
    if len(targets) != 2 or len(estimates) != 2:
        raise ValueError("expected two stems and two estimates")
    signals = [np.asarray(s, dtype=np.float64) for s in (mixture, *targets, *estimates)]
    if any(s.ndim != 1 or not s.size or s.shape != signals[0].shape or not np.isfinite(s).all()
           for s in signals):
        raise ValueError("expected finite, aligned mono signals")
    mix, a, b, first, second = signals
    gains, margins = [], []
    for target, other, estimate in ((a, b, first), (b, a, second)):
        score = _si_sdr(target, estimate)
        gains.append(score - _si_sdr(target, mix))
        margins.append(score - _si_sdr(other, estimate))
    return dict(gain_db=gains, margin_db=margins, switched=min(gains + margins) > 0)


def combine_views(views):
    """Average time-aligned separator pairs in the first view's order and polarity."""
    anchor = None
    count = 0
    for count, view in enumerate(views, 1):
        pair = np.asarray(view)
        if (pair.ndim != 2 or pair.shape[0] != 2 or not pair.size
                or pair.dtype.kind not in 'iuf'
                or (anchor is not None and pair.shape != anchor.shape)):
            raise ValueError("expected equal-length pairs of real waveforms")
        pair = pair.astype(np.float64)
        peak = np.max(abs(pair), axis=1, keepdims=True)
        if not np.isfinite(peak).all() or not peak.all():
            raise ValueError("expected finite non-silent channels")
        pair /= peak
        pair /= np.linalg.norm(pair, axis=1, keepdims=True)
        if anchor is None:
            anchor = pair
            total = anchor.copy()
            continue
        similarity = abs(anchor @ pair.T)
        if similarity[:, ::-1].trace() > similarity.trace():
            pair = pair[::-1]
        polarity = np.sum(anchor * pair, axis=1, keepdims=True)
        total += np.where(polarity < 0, -pair, pair)
    if count < 2:
        raise ValueError("expected at least two views")
    return total / np.max(abs(total), axis=1, keepdims=True)
