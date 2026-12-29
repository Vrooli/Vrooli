"""Offline acoustic recurrence measurement for mono 16 kHz dictation."""
from typing import NamedTuple

import numpy as np


class Recurrence(NamedTuple):
    similarity: float
    lag_samples: int


def _pcm16(pcm):
    x = np.asarray(pcm)
    if x.ndim != 1 or x.dtype.kind != "i" or np.any((x < -32768) | (x > 32767)):
        raise ValueError("expected signed PCM16 sample values in one channel")
    return x


def recurrence(pcm):
    """Find the strongest positive recurrence at 0.5–4 s, or None if unobservable.

    Input is mono signed PCM16 in integer sample units. The feature measures
    timing regularity, including periodic non-speech sounds. It cannot tell
    which words were spoken or authorize a transcript change.
    """
    return _recurrence(_pcm16(pcm), paired=False)


def _recurrence(x, *, paired):
    hop = 160
    # Require two periods of the shortest lag and one analysis window.
    if len(x) < 100 * hop + 400:
        return None
    frames = np.lib.stride_tricks.sliding_window_view(x, 400)[::hop]
    # A 512-point transform yields eight bins per 250 Hz band through 6 kHz.
    power = np.abs(np.fft.rfft(frames * np.hanning(400), 512, axis=1)[:, :192]) ** 2
    bands = power.reshape(len(frames), 24, 8).sum(axis=2)
    features = np.log1p(bands / max(1, bands.max() * 1e-5))
    features -= features.mean(axis=0)
    # Zero-pad for linear autocorrelation. Normalize by total centered energy
    # so a match of a short suffix cannot dominate the score.
    size = 1 << (2 * len(frames) - 1).bit_length()
    spectrum = np.fft.rfft(features, size, axis=0)
    corr = np.fft.irfft((np.abs(spectrum) ** 2).sum(axis=1), size)
    if corr[0] <= 1e-12 * len(frames):
        return None
    # A 400-sample window excludes partial frames at the end. With two
    # equal spans the true period is exactly half the *samples*, one hop
    # beyond the usual half-frame limit. Keep the original search range
    # for general recurrence measurements used by existing recipes.
    half = len(x) // (2 * hop) if paired else len(frames) // 2
    stop = min(half + 1, 401)
    lag = 50 + int(np.argmax(corr[50:stop]))
    if corr[lag] <= 0:
        return Recurrence(0.0, 0)
    return Recurrence(float(corr[lag] / corr[0]), lag * hop)


class PausePair(NamedTuple):
    """Sample spans are half-open in the original PCM, excluding the pause."""

    left: tuple[int, int]
    right: tuple[int, int]
    similarity: float


def pause_pairs(pcm) -> list[PausePair]:
    """Measure recurrence across adjacent activity spans in a decoder window.

    Match the English energy replay settings (20 ms frames, RMS 8, 1.2 s
    silence). Exclude spans shorter than one second without joining across
    them. The lag search runs on the concatenated spans without the gap.
    Incomplete trailing frames are outside this diagnostic.
    """
    x = _pcm16(pcm)
    frame = 320
    frames = x[:len(x) // frame * frame].reshape(-1, frame).astype(float)
    active = np.flatnonzero(np.mean(frames ** 2, axis=1) >= 8 ** 2)
    if not active.size:
        return []
    groups = np.split(active, np.flatnonzero(np.diff(active) > 60) + 1)
    spans = [(int(g[0]) * frame, (int(g[-1]) + 1) * frame) for g in groups]
    pairs = []
    for left, right in zip(spans, spans[1:]):
        if min(left[1] - left[0], right[1] - right[0]) < 16000:
            continue
        hit = _recurrence(np.concatenate((x[slice(*left)], x[slice(*right)])), paired=True)
        if hit is not None:
            pairs.append(PausePair(left, right, hit.similarity))
    return pairs
