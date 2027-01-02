"""Compare presence rules on aligned embedding windows without decoding text."""
from math import isfinite

import numpy as np

from audio_speaker_windows import unit


def similarities(windows, profile):
    """Return one cosine per window, aligned by the caller's audio offsets."""
    if len(windows) < 2:
        raise ValueError("expected at least two voice observations")
    return np.stack([unit(v) for v in windows]) @ unit(profile)


def _aligned(first, second):
    a, b = np.asarray(first), np.asarray(second)
    if (a.ndim != 1 or a.size < 2 or b.shape != a.shape
            or any(x.dtype.kind not in 'fiu' or not np.all(np.abs(x) <= 1 + 1e-6)
                   for x in (a, b))):
        raise ValueError("expected aligned arrays of finite cosine similarities")
    return a, b, (a.astype(float) + b.astype(float)) / 2


def window_extrema(first, second, *, endpoints):
    """Compare two score maps on the complete planned sample clock.

    The joint extrema are taken after averaging scores at each endpoint.
    This prevents a peak in one interval corroborating a different interval.
    """
    ticks = tuple(endpoints)
    if (any(type(t) is not int or t <= 0 for t in ticks)
            or any(b <= a for a, b in zip(ticks, ticks[1:]))):
        raise ValueError("expected increasing positive sample offsets")
    for scores in (first, second):
        if (not isinstance(scores, dict) or scores.keys() != set(ticks)
                or any(type(t) is not int or type(s) not in (int, float)
                       for t, s in scores.items())):
            raise ValueError("expected one score per planned endpoint")
    a, b, mean = _aligned([first[t] for t in ticks], [second[t] for t in ticks])
    return dict(first_low=float(min(a)), first_high=float(max(a)),
                second_low=float(min(b)), second_high=float(max(b)),
                joint_low=float(min(mean)), joint_high=float(max(mean)))


def candidates(first, second):
    """Compare independent maxima and agreement on the same audio."""
    a, b, mean = _aligned(first, second)
    return dict(first=float(max(a)), second=float(max(b)), joint=float(max(mean)),
                sustained=float(np.sort(mean)[-2:].mean()))


def cutoff(negatives, budget=0):
    """Lowest observed strict cutoff admitting at most budget negatives.

    Only calibration negatives can set a decision rule. Applying this to
    evaluation negatives measures an optimistic bound, never a deployable cut.
    """
    if type(budget) is not int or not 0 <= budget < len(negatives):
        raise ValueError("expected a budget below the negative trial count")
    if any(type(x) not in (int, float) or not isfinite(x) for x in negatives):
        raise ValueError("invalid negative score")
    return sorted(negatives, reverse=True)[budget]


def release_floor(positive, negative, minimum):
    """Calibrate on train only. Never relax verification or admit a tied negative."""
    if not 0 <= minimum <= 1 or any(not 0 <= x <= 1 for x in (*positive, *negative)):
        raise ValueError("expected scores and minimum between zero and one")
    if not negative:
        return None
    high = cutoff(negative)
    low = min((x for x in positive if x > high), default=None)
    if low is None:
        return None
    # Between adjacent floating-point scores, the midpoint can round down.
    return max(minimum, (high + low) / 2, float(np.nextafter(high, 1.)))


def release_route(samples):
    """Choose the 160 Hz high-pass only for sustained low-frequency pressure."""
    from audio_mask import spectrum

    power = abs(spectrum(samples)) ** 2
    total = power.sum()
    # 512 samples at 16 kHz. The last selected bin is at 156.25 Hz.
    return "strong" if total and power[:6].sum() >= .75 * total else "fast"


def bound(positive, negative, budget):
    """Report achieved false accepts explicitly because ties are indivisible."""
    if not positive or any(type(x) not in (int, float) or not isfinite(x) for x in positive):
        raise ValueError("expected finite positive trial scores")
    threshold = cutoff(negative, budget)
    return dict(budget=budget, false_accepts=sum(x > threshold for x in negative),
                retained=sum(x > threshold for x in positive))


def missing_speaker_control(scores, speaker, *, floor, lead):
    """Count false matches on a solo interval before and after hiding its speaker.

    Keep the requested profile and every other distractor fixed. This requires
    a labeled speaker and at least two other profiles, and is offline only.
    """
    if (not isinstance(scores, dict) or len(scores) < 3
            or not all(isinstance(k, str) and k.strip() for k in scores)
            or speaker not in scores
            or any(type(v) not in (int, float) or not isfinite(v) or abs(v) > 1 + 1e-6
                   for v in scores.values())
            or type(floor) not in (int, float) or not -1 <= floor <= 1
            or type(lead) not in (int, float) or not 0 <= lead <= 2):
        raise ValueError("expected solo speaker, distractors and finite comparison criteria")
    wrong = {k: v for k, v in scores.items() if k != speaker}
    above = [k for k, v in wrong.items() if v > floor]
    missing = [k for k in above if wrong[k] > max(v for u, v in wrong.items() if u != k) + lead]
    known = [k for k in missing if wrong[k] > scores[speaker] + lead]
    return dict(eligible=len(wrong), local=len(above), all_known=len(known),
                speaker_missing=len(missing))


def _activity_scores(scores):
    x = np.asarray(scores)
    if (x.ndim != 2 or min(x.shape) == 0 or x.dtype.kind != "f"
            or not np.all((x >= 0) & (x <= 1))):
        raise ValueError("expected a finite frame by profile probability matrix")
    return x


def peak_activity(scores, *, frames):
    """Strongest complete contiguous window per profile, including the last."""
    x = _activity_scores(scores)
    if type(frames) is not int or not 1 <= frames <= len(x):
        raise ValueError("expected a complete activity window")
    return np.lib.stride_tricks.sliding_window_view(x, frames, axis=0).mean(
        axis=-1, dtype=np.float64).max(axis=0)


def activity_counts(truth, scores, *, threshold):
    """Count profile decisions on the simulator frame clock before routing.

    Partition by actual simultaneous speakers. A wrong speaker replacing
    a correct one counts as both a false activation and a miss.
    """
    labels = np.asarray(truth)
    x = _activity_scores(scores)
    if labels.shape != x.shape or labels.dtype.kind != "b":
        raise ValueError("expected aligned boolean activity labels")
    if type(threshold) not in (int, float) or not 0 <= threshold <= 1:
        raise ValueError("expected a probability threshold")
    found = x > threshold
    n = labels.sum(axis=1)
    result = {}
    for key, mask in (("quiet", n == 0), ("solo", n == 1), ("overlap", n > 1)):
        ref, hyp = labels[mask], found[mask]
        result[key] = dict(frames=len(ref), exact=int((ref == hyp).all(axis=1).sum()),
                           hits=int((ref & hyp).sum()), missed=int((ref & ~hyp).sum()),
                           extra=int((~ref & hyp).sum()))
    return result
