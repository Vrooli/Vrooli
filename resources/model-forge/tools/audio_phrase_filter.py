"""Reference-free offline speaker filtering of a timestamped 16 kHz draft."""
from dataclasses import dataclass

import numpy as np

from audio_phrase_edit import replay
from audio_speaker_fusion import margin
from audio_speaker_enrollment import enrollment_views
from audio_speaker_phrases import phrases
from audio_speaker_windows import unit


@dataclass(frozen=True)
class Profile:
    wespeaker: np.ndarray
    ecapa: np.ndarray


def enroll(takes, wespeaker, ecapa):
    """Compute once per profile from aligned independent recordings."""
    clips = tuple(takes)
    def center(encode):
        return enrollment_views(encode(x) for x in clips)[0].copy()
    return Profile(center(wespeaker), center(ecapa))


def filter_draft(samples, tokens, times, model, profile, wespeaker, ecapa):
    """Return edited text and half-open token ranges. No persistent audio cache."""
    if len(tokens) != len(times):
        raise ValueError("expected one timestamp per token")
    groups = phrases(samples, times)
    cache = {}

    def voice(index):
        if index not in cache:
            cache[index] = unit(wespeaker(groups[index].samples))
        return cache[index]

    def power(clip):
        return float(np.mean(clip ** 2))

    def observations():
        for n, (i, j, isolated, clip) in enumerate(groups):
            if not isolated:
                continue
            a = round((float(times[i]) - .4) * 16000)
            b = round((float(times[j-1]) + .4) * 16000)
            if a < 16000 or b + 16000 > len(samples):
                continue
            ambient = max(power(samples[a-16000:a]), power(samples[b:b+16000]))
            level = power(clip)
            if not level or level < 10 * ambient:
                continue
            if not all(np.any(groups[k].samples) for k in (n-1, n+1)):
                continue
            v = voice(n)
            we = float(v @ profile.wespeaker)
            ec = float(unit(ecapa(clip)) @ profile.ecapa)

            def passes(context):
                return margin(model, dict(we=we, ec=ec, context=context)) > 0

            # The linear model uses max(left, right). Bound the missing
            # similarities before encoding either neighboring phrase.
            upper = 1.000001
            decision = passes(upper)
            left = right = -upper
            if passes(left) != decision:
                left = float(v @ voice(n-1))
                if passes(left) != decision:
                    right = float(v @ voice(n+1))
            yield dict(i=i, j=j, power=level, ambient=ambient,
                       we=we, ec=ec, sides=[left, right])

    return replay(tokens, observations(), model)
