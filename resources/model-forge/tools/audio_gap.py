"""Offline token-gap diagnostics for normalized 16 kHz mono speech."""
from typing import NamedTuple

import numpy as np

from audio_speaker_windows import unit


class Gap(NamedTuple):
    index: int
    start: float
    end: float
    active: bool


def _samples(samples):
    x = np.asarray(samples)
    if x.ndim != 1 or x.dtype.kind != "f" or not np.isfinite(x).all():
        raise ValueError("expected finite mono floating-point samples")
    return x


def token_gaps(samples, timestamps):
    """Measure active interiors of gaps of at least three seconds.

    A timestamp is the start of a decoder token in seconds. Activity is
    energy evidence only. It cannot identify speech or authorize insertion.
    """
    x = _samples(samples)
    duration = len(x) / 16000
    times = np.asarray(timestamps, dtype=float)
    if (times.ndim != 1 or not np.isfinite(times).all() or
            (times < 0).any() or (times > duration).any() or (np.diff(times) < 0).any()):
        raise ValueError("expected ordered token timestamps within the recording")
    edges = [0., *times.tolist(), duration]
    windows = [(i, a, b) for i, (a, b) in enumerate(zip(edges, edges[1:]))
               if b - a >= 3 - 1e-8]
    if not windows:
        return []
    frames = x[:len(x) // 1600 * 1600].reshape(-1, 1600).astype(float)
    rms = np.sqrt(np.mean(frames ** 2, axis=1))
    floor = max(.001, np.percentile(rms, 10) * 10 ** .3)
    result = []
    for i, a, b in windows:
        interior = rms[round(10 * (a + .5)):round(10 * (b - .5))]
        result.append(Gap(i, a, b, bool(np.mean(interior > floor) >= .25)))
    return result


def retry_windows(gaps, sample_count, *, budget_samples):
    """Bound re-decoding cost and skip an unchanged full-file replay."""
    if type(budget_samples) is not int or budget_samples < 0:
        raise ValueError("expected a nonnegative sample budget")
    for gap in gaps:
        if not gap.active:
            continue
        start = max(0, round((gap.start - 1) * 16000))
        stop = min(sample_count, round((gap.end + 1) * 16000))
        cost = stop - start
        if 0 < cost < sample_count and cost <= budget_samples:
            budget_samples -= cost
            yield gap.index, start, stop


def recover_words(base, gap, window_start, tokens, timestamps):
    """Propose a whitespace-delimited insert from a timestamped Parakeet retry.

    Token times are local to the retry window. Keep a half-second interior
    margin, allowing word continuations to use half of that margin. Never
    shorten a repeated phrase to force a join.
    """
    if not 0 <= gap.index <= len(base) or not 0 <= window_start <= gap.start * 16000:
        raise ValueError("invalid insertion or window offset")
    times = np.asarray(timestamps, dtype=float) + window_start / 16000
    if (times.shape != (len(tokens),) or not np.isfinite(times).all()
            or (times < window_start / 16000).any() or (times > gap.end + 1).any()
            or (np.diff(times) < 0).any()):
        raise ValueError("invalid retry alignment")
    if not gap.active or gap.end - gap.start < 3 - 1e-8:
        return None
    left = "".join(base[:gap.index])
    right = "".join(base[gap.index:])
    if left and right and not left[-1].isspace() and not right[0].isspace():
        return None

    inside = np.flatnonzero((times >= gap.start + .5) & (times < gap.end - .5))
    if not len(inside):
        return None
    lo, hi = int(inside[0]), int(inside[-1]) + 1
    while lo and not tokens[lo][:1].isspace():
        lo -= 1
    while hi < len(tokens) and not tokens[hi][:1].isspace():
        hi += 1
    if times[lo] < gap.start + .25 or times[hi - 1] >= gap.end - .25:
        return None
    text = "".join(tokens[lo:hi]).strip()

    def words(s):
        return [word for part in s.casefold().split()
                if (word := "".join(c for c in part if c.isalnum()))]

    def overlaps(a, b):
        return any(a[-n:] == b[:n] for n in range(1, min(len(a), len(b)) + 1))

    middle = words(text)
    if not middle or overlaps(words(left), middle) or overlaps(middle, words(right)):
        return None
    return text


class Recovery(NamedTuple):
    text: str
    calls: int
    samples: int
    insertions: int


def context_similarity(samples, gap, embed):
    """Return the weakest match to up to five seconds of speech on each side.

    Local continuity is not speaker enrollment. Return no score when there
    is no usable adjacent context. embed accepts normalized 16 kHz mono.
    """
    start, end = round(gap.start * 16000), round(gap.end * 16000)
    if not 0 <= start < end <= len(samples) or end - start < 48000:
        raise ValueError("invalid context gap")
    sides = (samples[max(0, start - 88000):max(0, start - 8000)],
             samples[end + 8000:end + 88000])
    neighbors = [x for x in sides if len(x) >= 32000 and np.any(x)]
    inside = samples[start + 8000:end - 8000]
    if not neighbors or not np.any(inside):
        return None

    voice = unit(embed(inside))
    # A bystander may also occupy one side of a pause. Do not let that
    # match override contradictory evidence from the other side.
    return min(float(voice @ unit(embed(x))) for x in neighbors)


def recover_gaps(samples, tokens, timestamps, decode, *, budget_samples, accept_gap=None):
    """Replay bounded gaps. The callback returns token pieces and local starts."""
    if len(tokens) != len(timestamps):
        raise ValueError("token and timestamp counts differ")
    gaps = token_gaps(samples, timestamps)
    by_index = {gap.index: gap for gap in gaps}
    additions = {}
    calls = used = 0
    for index, start, stop in retry_windows(gaps, len(samples), budget_samples=budget_samples):
        pieces, times = decode(samples[start:stop])
        calls += 1
        used += stop - start
        if any(t > (stop - start) / 16000 for t in times):
            raise ValueError("timestamp exceeds retry audio")
        text = recover_words(tokens, by_index[index], start, pieces, times)
        if text and (accept_gap is None or accept_gap(by_index[index])):
            additions[index] = text

    parts = []
    for index in range(len(tokens) + 1):
        if index in additions:
            left = parts[-1] if parts else ""
            right = tokens[index] if index < len(tokens) else ""
            if left and not left[-1].isspace():
                parts.append(" ")
            parts.append(additions[index])
            if right and not right[0].isspace():
                parts.append(" ")
        if index < len(tokens):
            parts.append(tokens[index])
    return Recovery("".join(parts).lstrip(" "), calls, used, len(additions))


def pause_boundary(samples):
    """Propose one offline comparison cut in mono 16 kHz audio.

    A 320 ms quiet run must separate active spans of at least 720 ms
    between frame centers. Prefer the longest gap, then the later one.
    Silence alone provides no evidence of a speaker change.
    """
    x = _samples(samples)
    size = 320  # 20 ms
    if len(x) < size:
        return None
    frames = x[:len(x) // size * size].astype(float).reshape(-1, size)
    rms = np.sqrt(np.mean(frames ** 2, axis=1))
    background = np.quantile(rms, .1)
    active = np.flatnonzero(rms > background + .08 * (rms.max() - background))
    gaps = ((int(b - a), int(a + b + 1) * (size // 2))
            for a, b in zip(active, active[1:])
            if b - a >= 17 and a - active[0] >= 36 and active[-1] - b >= 36)
    return max(gaps, default=(0, None))[1]


def balanced_sections(samples):
    """Partition 16 kHz mono audio into gapless offline retry intervals.

    Keep cuts near equal divisions to avoid a short tail. Search three
    seconds each side for a pause, falling back to the lowest-energy
    100 ms frame. A cut is never evidence that a transcript is correct.
    """
    x = _samples(samples)
    rate = 16000
    count = (len(x) + 21 * rate - 1) // (21 * rate)
    start = 0
    sections = []
    for index in range(1, count):
        center = len(x) * index // count
        left = center - 3 * rate
        window = x[left:center + 3 * rate].astype(float)
        offset = pause_boundary(window)
        if offset is None:
            frame = rate // 10
            power = np.mean(window.reshape(-1, frame) ** 2, axis=1)
            offset = int(power.argmin()) * frame + frame // 2
        stop = left + offset
        sections.append((start, stop))
        start = stop
    if start < len(x):
        sections.append((start, len(x)))
    return sections
