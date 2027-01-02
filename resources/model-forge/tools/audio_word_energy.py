"""Offline energy evidence for two aligned, independently normalized speech estimates."""
import math
import numpy as np

from audio_scene import RATE


def contributions(mixture, channels):
    """Estimate common-scale contributions without access to the clean stems."""
    x = np.asarray(mixture, dtype=float)
    y = np.asarray(channels, dtype=float)
    if (x.ndim != 1 or not x.size or y.shape != (2, x.size)
            or not np.isfinite(x).all() or not np.isfinite(y).all()):
        raise ValueError("expected finite mono capture and two aligned channels")
    gain, _, rank, _ = np.linalg.lstsq(y.T, x, rcond=None)
    if rank != 2:
        return None
    return y * gain[:, None]


def _lexical_groups(segments):
    # Whisper words can be fragments. Join continuations inside a segment,
    # ignoring standalone punctuation when assigning an acoustic interval.
    for segment in segments:
        group = []
        for part in segment.get("words", []):
            text = part["word"]
            if text[:1].isspace() and group:
                yield group
                group = []
            if any(c.isalnum() for c in text):
                group.append(part)
        if group:
            yield group


def word_evidence(parts, segments, selected):
    """Compare local energy without authorizing any edit or claiming identity."""
    if type(selected) is not int or selected not in (0, 1):
        raise ValueError("expected a selected channel")
    results = []
    for group in _lexical_groups(segments):
        intervals = [(p.get("start"), p.get("end")) for p in group]
        if parts is None or any(
                type(t) not in (float, int) or not math.isfinite(t) or t < 0
                for pair in intervals for t in pair):
            results.append("unknown")
            continue
        start, end = round(intervals[0][0] * RATE), round(intervals[-1][1] * RATE)
        if (any(b <= a for a, b in intervals)
                or any(x[1] > y[0] for x, y in zip(intervals, intervals[1:]))
                or end > parts.shape[1] or end - start < RATE * 80 // 1000):
            results.append("unknown")
            continue
        power = np.square(parts[:, start:end]).sum(axis=1)
        if not power.any():
            results.append("unknown")
        elif power[1 - selected] >= 4 * power[selected]:
            results.append("opposite")
        else:
            results.append("no_veto")
    return results


def speech_band_gap_db(mixture, channels):
    """Absolute speech-band energy difference of two mixture contributions.

    Use only as an offline diagnostic on known two-speaker scenes. A large
    gap can reflect real differences in loudness. It does not identify a
    speaker. Return None if either contribution cannot be measured.
    """
    from scipy.signal import butter, sosfilt

    parts = contributions(mixture, channels)
    if parts is None:
        return None
    band = butter(3, [300, 6000], fs=RATE, btype="bandpass", output="sos")
    energy = np.sum(sosfilt(band, parts)**2, axis=1)
    if not np.isfinite(energy).all() or energy.min() <= 0:
        return None
    return float(10 * np.ptp(np.log10(energy)))
