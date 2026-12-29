"""Offline phrase observations for testing first-pass speaker filters."""
from typing import NamedTuple

import numpy as np

from audio_speaker_windows import _samples


class Phrase(NamedTuple):
    first: int
    stop: int
    isolated: bool
    samples: np.ndarray


def phrases(samples, times):
    """Partition 16 kHz audio by token starts, retaining context at both ends."""
    x = _samples(samples)
    t = np.asarray(times)
    if (t.ndim != 1 or t.dtype.kind not in 'fiu' or not np.isfinite(t).all()
            or (t < 0).any() or (t > len(x) / 16000).any()
            or (t[1:] < t[:-1]).any()):
        raise ValueError("expected ordered token starts in seconds within audio")
    if not len(t):
        return []
    times = t.astype(float).tolist()
    bounds = [0] + [i for i in range(1, len(times))
                    if times[i] - times[i-1] >= 1.2] + [len(times)]
    groups = []
    for i, j in zip(bounds, bounds[1:]):
        a = max(0, round((times[i] - .4) * 16000))
        b = min(len(x), round((times[j-1] + .4) * 16000))
        isolated = bool(i and j < len(times) and times[i] - times[i-1] >= 2
                        and times[j] - times[j-1] >= 2)
        groups.append(Phrase(i, j, isolated, x[a:b]))
    return groups


def suspect_ranges(groups, wespeaker, ecapa):
    """Yield token ranges for paired scoring only. Missing evidence retains text."""
    def rms(group):
        return float(np.sqrt(np.mean(group.samples ** 2)))

    if len(groups) != len(wespeaker) or len(groups) != len(ecapa):
        raise ValueError("unaligned speaker evidence")
    for i in range(1, len(groups) - 1):
        group = groups[i]
        if not group.isolated:
            continue
        a, b = wespeaker[i], ecapa[i]
        if a is None or b is None:
            continue
        if not (-1.000001 <= a <= 1.000001 and -1.000001 <= b <= 1.000001):
            raise ValueError("invalid cosine similarity")
        if a < .42415666580200195 and b < .4:
            limit = 10**(-6/20) * min(rms(groups[i-1]), rms(groups[i+1]))
            if 0 < rms(group) <= limit:
                yield group.first, group.stop
