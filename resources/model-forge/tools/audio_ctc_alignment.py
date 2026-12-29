"""Offline CTC transcript scoring and alignment with blank at index zero."""
from dataclasses import dataclass

import numpy as np


@dataclass(frozen=True)
class Alignment:
    log_probability: float
    spans: tuple[tuple[int, int], ...]


def align(log_probs, labels):
    """Sum all CTC paths and return half-open label spans on the best path.

    A span is an emission interval, not the full duration of a spoken sound.
    Unreachable transcripts return None. Compare scores only on the same audio.
    """
    result = _forward(log_probs, labels, trace=True)
    if result is None:
        return None
    total, (best, back) = result
    probability = np.logaddexp.reduce(total[-2:])
    if not np.isfinite(probability):
        return None
    state = max(0, len(total) - 2) + int(best[-2:].argmax())
    path = np.empty(len(back), dtype=int)
    for t in range(len(back) - 1, -1, -1):
        path[t] = state
        state -= int(back[t, state])
    boundaries = np.searchsorted(path, np.arange(1, len(total) + 1))
    return Alignment(float(probability), tuple((int(boundaries[i]), int(boundaries[i + 1]))
                                               for i in range(0, len(boundaries) - 1, 2)))


def _forward(log_probs, labels, *, trace=False):
    """Final CTC state totals and optional Viterbi traceback."""
    frames = np.asarray(log_probs)
    if (frames.ndim != 2 or not frames.size or frames.dtype.kind != "f"
            or np.isnan(frames).any() or (frames > 0).any()
            or not np.allclose(np.logaddexp.reduce(frames.astype(float), axis=1), 0, atol=1e-5)):
        raise ValueError("expected normalized frame log probabilities")
    labels = tuple(labels)
    if any(isinstance(k, bool) or not isinstance(k, (int, np.integer))
           or not 0 < k < frames.shape[1] for k in labels):
        raise ValueError("expected nonblank label indices")
    if len(labels) + sum(a == b for a, b in zip(labels, labels[1:])) > len(frames):
        return None

    # Blank states alternate with labels. A two-state step skips the blank
    # only between different labels, so repeated letters stay distinguishable.
    states = np.zeros(2 * len(labels) + 1, dtype=int)
    states[1::2] = labels
    skip = np.zeros_like(states, dtype=bool)
    skip[2:] = states[2:] != states[:-2]
    total = np.full(len(states), -np.inf)
    total[0] = 0
    back = None
    if trace:
        best = total.copy()
        back = np.empty((len(frames), len(states)), dtype=np.uint8)
    edges = np.full((3, len(states)), -np.inf)

    def transitions(scores):
        edges[0] = scores
        edges[1, 1:] = scores[:-1]
        edges[2, 2:] = scores[:-2]
        edges[2, ~skip] = -np.inf

    for t, frame in enumerate(frames):
        emission = frame[states]
        transitions(total)
        total = np.logaddexp.reduce(edges, axis=0) + emission
        if trace:
            transitions(best)
            back[t] = edges.argmax(axis=0)
            best = edges.max(axis=0) + emission
    return total, (best, back) if trace else None



def _alphabet(labels):
    if not labels or labels[0] != "-" or "|" not in labels or len(set(labels)) != len(labels):
        raise ValueError("expected unique CTC alphabet with initial blank and word boundary")
    return {c: i for i, c in enumerate(labels)}


def _encode(words, indices):
    phrase = "|".join(words).upper()
    if not phrase or not all(indices.get(c) for c in phrase):
        return None
    return tuple(indices[c] for c in phrase)


def transcript_margin(frames, labels, first, second):
    """CTC log likelihood of first minus second on the same English waveform.

    Only complete hypotheses are scored. Return None for unsupported words
    or unreachable alignments. A margin is relative evidence, not confidence.
    """
    from audio_conflict import tokens

    indices = _alphabet(labels)
    if frames.ndim != 2 or frames.shape[1] != len(labels):
        raise ValueError("channel scores do not match CTC alphabet")
    a, b = (_encode(tokens(text), indices) for text in (first, second))
    if a is None or b is None:
        return None
    return _margin(frames, a, b)


def _margin(frames, first, second):
    a, b = _forward(frames, first), _forward(frames, second)
    if a is None or b is None:
        return None
    x, y = _score(a[0], len(first)), _score(b[0], len(second))
    return x - y if np.isfinite([x, y]).all() else None


def _score(total, length):
    # Every prefix ends in its last label or the following blank.
    end = 2 * length
    return float(np.logaddexp(total[end - 1], total[end]))


def prefix_scores(frames, labels, phrases):
    """Score nested nonempty word sequences over the same complete audio."""
    indices = _alphabet(labels)
    if frames.ndim != 2 or frames.shape[1] != len(labels):
        raise ValueError("channel scores do not match CTC alphabet")
    targets = [_encode(words, indices) for words in phrases]
    if not targets or None in targets:
        return None
    longest = targets[-1]
    if any(longest[:len(seq)] != seq for seq in targets):
        raise ValueError("expected prefixes of the final transcript")
    result = _forward(frames, longest)
    if result is None:
        return None
    scores = tuple(_score(result[0], len(seq)) for seq in targets)
    return scores if np.isfinite(scores).all() else None


def acoustic_conflict(mono, primary, independent, pins, labels, load):
    """Test complete English commands on two channels ordered by speaker rank.

    Caller checks speaker eligibility and expands digit spellings. Neither
    decoder may supply just half of a candidate pair. No text is rewritten.
    """
    from audio_conflict import tokens

    if len(pins) != 2 or len(primary) != 2 or len(independent) != 2:
        raise ValueError("expected two aligned channels")
    indices = _alphabet(labels)

    def prefers(pin, first, second):
        frames = load(pin)
        if frames.ndim != 2 or frames.shape[1] != len(labels):
            raise ValueError("channel scores do not match CTC alphabet")
        margin = _margin(frames, first, second)
        return margin is not None and margin > 0

    original = tokens(mono)
    rival = _encode(original, indices)
    if len(original) < 2 or not rival:
        return False
    for pair in (primary, independent):
        claimed, competing = map(tokens, pair)
        if len(claimed) < 2 or original == claimed or original != competing:
            continue
        target = _encode(claimed, indices)
        if (target and prefers(pins[0], target, rival)
                and prefers(pins[1], rival, target)):
            return True
    return False


def align_words(frames, labels, words):
    """Align normalized words, including one boundary label between words."""
    if frames.ndim != 2 or frames.shape[1] != len(labels):
        raise ValueError("channel scores do not match CTC alphabet")
    target = _encode(words, _alphabet(labels))
    return None if target is None else align(frames, target)
