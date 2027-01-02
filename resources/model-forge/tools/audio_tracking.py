"""Offline steering experiments for a synchronized 6 cm, 16 kHz pair."""

import numpy as np
from scipy.ndimage import shift

from audio_array import _receiver_pair, cancel_off_axis, near_center_lag
from audio_scene import RATE, SPEED


def _steer(pair, distance):
    lag = near_center_lag(pair)
    if lag is None:
        return np.zeros(pair.shape[1])
    # Approximate spherical spreading at the assumed mouth distance.
    gain = 1 - lag * SPEED / RATE / distance
    aligned = shift(pair[1], lag, order=5) * gain
    return cancel_off_axis(np.stack([pair[0], aligned]))


def steer_pair(samples, *, distance_m=.35, tracking=False):
    """Extract central speech offline, assuming the other reader is off axis.

    Tracking re-estimates the delay in two-second windows one second apart.
    Each window needs future audio. No output establishes speaker identity.
    """
    if type(distance_m) not in (int, float) or not np.isfinite(distance_m) or distance_m < .05:
        raise ValueError("expected a finite distance of at least 5 cm")
    if type(tracking) is not bool:
        raise ValueError("expected a boolean tracking mode")
    pair = _receiver_pair(samples, 1024)
    if not tracking:
        return _steer(pair, distance_m)

    size = pair.shape[1]
    output = np.zeros(size)
    # Periodic Hann windows sum to one at half overlap, including both ends.
    window = np.hanning(2 * RATE + 1)[:-1]
    for center in range(0, size + RATE, RATE):
        start, end = max(0, center - RATE), min(size, center + RATE)
        block = pair[:, start:end]
        if end - start < 1024:
            block = np.pad(block, ((0, 0), (0, 1024 - (end - start))))
        weight = window[start - center + RATE:end - center + RATE]
        output[start:end] += weight * _steer(block, distance_m)[:end - start]
    return output
