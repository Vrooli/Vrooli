"""Offline routing on 16 kHz mono audio. Pitch strength cannot identify a speaker."""
import numpy as np

from audio_conflict import judge, tokens


def pitch_periodicity(samples):
    """Median pitch-range autocorrelation on active 40 ms frames, or None.

    Use normalized floating-point audio as returned by audio_gap_replay.audio.
    A quiet voiced recording should measure like the same recording at full gain.
    """
    x = np.asarray(samples)
    if x.ndim != 1 or x.dtype.kind != "f" or not np.isfinite(x).all() or np.any(abs(x) > 1):
        raise ValueError("expected normalized mono audio")
    if len(x) < 640:
        return None
    frames = np.lib.stride_tricks.sliding_window_view(x, 640)[::320]
    power = np.einsum("ij,ij->i", frames, frames, dtype=np.float64)
    active = np.flatnonzero(power > .01 * power.max())
    if active.size < 10:
        return None

    # Zero-pad for linear autocorrelation. Limit FFT workspace on long recordings.
    window = np.hanning(640)
    peaks = np.empty(active.size)
    for i in range(0, active.size, 128):
        block = frames[active[i:i+128]] * window
        spectrum = np.fft.rfft(block, n=1280)
        corr = np.fft.irfft(abs(spectrum) ** 2)
        # Lags 46–228 samples cover roughly 70–350 Hz.
        energy = corr[:, 0]
        peaks[i:i+128] = np.divide(corr[:, 46:229].max(axis=1), energy,
                                   out=np.zeros_like(energy), where=energy > 0)
    return float(np.median(peaks))


def needs_second_decode(text, periodicity, *, threshold=.45):
    """Request another hypothesis for an existing draft with weak pitch.

    A diagnostic request cannot override an abstention or authorize delivery.
    """
    return bool(text.strip() and periodicity is not None and 0 <= periodicity < threshold)


def choose_draft(original, alternative):
    """Keep near matches. Decline likely truncation or a change in negation.

    Both hypotheses must have already passed the same text policy. Only the
    original draft and its alternative enter this comparison.
    """
    a, b = tokens(original), tokens(alternative)
    if not a or 5 * len(b) < 4 * len(a):
        return original
    # One substitution, insertion or deletion leaves identical prefix and suffix.
    # Only a yes/no check is needed. Avoid the full edit-distance matrix.
    short, long = sorted((a, b), key=len)
    if len(long) - len(short) <= 1:
        i = next((i for i, word in enumerate(short) if word != long[i]), len(short))
        remaining = short[i+1:] if len(short) == len(long) else short[i:]
        if remaining == long[i+1:]:
            return original
    flags = judge(original, None, alternative)
    return original if flags["lost_negation"] or flags["added_negation"] else alternative
