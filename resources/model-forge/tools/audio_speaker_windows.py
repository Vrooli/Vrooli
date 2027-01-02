"""Offline voice similarity around timestamped words, independent of references."""
import numpy as np


def unit(vector):
    v = np.asarray(vector, dtype=float)
    norm = np.linalg.norm(v)
    if v.ndim != 1 or not np.isfinite(norm) or not norm:
        raise ValueError("invalid speaker embedding")
    return v / norm


def _samples(samples):
    x = np.asarray(samples)
    if x.ndim != 1 or x.dtype.kind != "f" or not np.isfinite(x).all():
        raise ValueError("expected finite mono float samples")
    return x


def _reader(x, size, embed):
    cache = {}

    def read(start):
        if start not in cache:
            clip = x[start:start + size]
            cache[start] = unit(embed(clip)) if np.any(clip) else None
        return cache[start]

    return read


def boundary_similarity(samples, boundaries, width, embed):
    """Cosines across disjoint windows at sample offsets. Missing evidence is None."""
    x = _samples(samples)
    if type(width) is not int or width <= 0:
        raise ValueError("expected positive window length in samples")
    read = _reader(x, width, embed)
    result = []
    previous = -1
    for cut in boundaries:
        if type(cut) is not int or not previous < cut <= len(x):
            raise ValueError("expected increasing sample offsets within the recording")
        previous = cut
        if cut < width or cut + width > len(x):
            result.append(None)
            continue
        left, right = read(cut - width), read(cut)
        result.append(None if left is None or right is None else float(left @ right))
    return result


def windows(samples, embed, *, width=48000):
    """One observation per half second, shifted inward at edges on the 16 kHz clock."""
    x = _samples(samples)
    if type(width) is not int or width < 8000 or width % 2:
        raise ValueError("expected an even observation width of at least half a second")
    if len(x) < min(width, 32000):
        return []
    read = _reader(x, width, embed)
    output = []
    for midpoint in range(4000, len(x) + 4000, 8000):
        start = max(0, min(midpoint - width // 2, len(x) - width))
        output.append(read(start))
    return output


def select_words(tokens, times, observations, profile, floor):
    """Use minimum cosine across all token starts to avoid partial words."""
    if len(tokens) != len(times) or not -1 <= floor <= 1:
        raise ValueError("invalid alignment or floor")
    voice = unit(profile)
    scores = []
    for v in observations:
        if v is None:
            scores.append(-np.inf)
            continue
        # A mean of unit embeddings retains the confidence loss from disagreement.
        norm = np.linalg.norm(v)
        if not np.isfinite(norm):
            raise ValueError("invalid observation")
        scores.append(float(v @ voice) / max(1., norm))
    kept, group = [], []
    last = 0
    passed = True
    for piece, t in zip(tokens, times):
        if not np.isfinite(t) or t < last:
            raise ValueError("expected ordered token starts in seconds")
        last = t
        if piece[:1].isspace():
            if passed:
                kept.extend(group)
            group, passed = [], True
        group.append(piece)
        i = int(t * 2)
        passed = passed and i < len(scores) and scores[i] > floor
    if passed:
        kept.extend(group)
    return "".join(kept).strip()


def pool_turns(observations, floor):
    """Merge the most similar adjacent voice runs until no pair clears floor."""
    if not 0 <= floor <= 1:
        raise ValueError("invalid merge floor")
    runs = [(1, None if v is None else unit(v)) for v in observations]
    while len(runs) > 1:
        centers = [None if v is None else unit(v) for _, v in runs]
        pairs = [(float(a @ b), i) for i, (a, b) in enumerate(zip(centers, centers[1:]))
                 if a is not None and b is not None]
        if not pairs:
            break
        score, i = max(pairs)
        if score <= floor:
            break
        n, a = runs[i]
        m, b = runs[i + 1]
        runs[i:i + 2] = [(n + m, a + b)]
    return [None if v is None else v / n for n, v in runs for _ in range(n)]


def final_sentence_cut(tokens, starts):
    """Propose (token index, seconds) for a separate final speaker check.

    For whitespace-delimited ASR output. A punctuation boundary is only a
    candidate for measurement and carries no evidence of a speaker change.
    """
    if len(tokens) != len(starts) or not all(isinstance(t, str) for t in tokens):
        raise ValueError("expected aligned tokens and start times")
    previous = 0.
    for t in starts:
        if not np.isfinite(t) or t < previous:
            raise ValueError("expected ordered nonnegative token starts")
        previous = t
    # Preserve continuation pieces, including the fractional part of a number.
    has_word = False
    for i in range(len(tokens) - 1, 0, -1):
        has_word |= any(ch.isalnum() for ch in tokens[i])
        if has_word and tokens[i][:1].isspace() and tokens[i - 1].endswith((".", "!", "?")):
            return i, starts[i]
    return None


def _quiet_interval(samples):
    x = _samples(samples)
    if np.any(np.abs(x) > 1):
        raise ValueError("expected normalized samples")
    minimum = 8000  # Half a second each for the interval and both flanks.
    if len(x) < 3 * minimum:
        return None
    frame = 320
    frames = x[:len(x) // frame * frame].reshape(-1, frame).astype(float)
    rms = np.sqrt(np.mean(frames ** 2, axis=1))
    threshold = max(200 / 32768, .2 * np.percentile(rms, 90))
    loud = np.flatnonzero(rms > threshold)
    if len(loud) < 2:
        return None
    i = np.argmax(np.diff(loud))
    start, end = frame * (loud[i] + 1), frame * loud[i + 1]
    if min(start, end - start, len(x) - end) < minimum or not np.any(x[start:end]):
        return None
    return x[:start], x[start:end], x[end:]


def quiet_interval_similarity(samples, embed):
    """Compare the longest internal low-energy interval with its flanks.

    Input is normalized 16 kHz mono. This offline measurement assumes a
    single dominant voice on both sides. It cannot establish identity or
    distinguish an intended phrase from a recording of the same voice.
    """
    parts = _quiet_interval(samples)
    if parts is None:
        return None
    left, middle, right = parts
    context = unit(embed(np.concatenate((left, right))))
    return float(unit(embed(middle)) @ context)


def quiet_interval_agreement(samples, embed):
    """Require voice continuity with each neighbor independently.

    Return the weaker cosine, or None when context is missing or the
    interval exceeds five seconds. The encoder sees at most nine seconds.
    Interval detection still scans the entire normalized 16 kHz clip.
    """
    parts = _quiet_interval(samples)
    if parts is None:
        return None
    left, middle, right = parts
    if len(middle) > 80000:
        return None
    voice = unit(embed(middle))
    return min(float(voice @ unit(embed(side)))
               for side in (left[-32000:], right[:32000]))


def enrolled_quiet_scores(samples, enhanced, embed, profile):
    """Score original flanks and an enhanced interior against one voice.

    Both clips must be aligned normalized mono 16 kHz. Locate the interval
    on original audio only. Return (start, end, three cosines) in source
    sample order, or None without an interval. A silent part has no score.
    Scores are for offline comparisons and do not authorize dropping audio.
    """
    y = _samples(enhanced)
    parts = _quiet_interval(samples)
    if len(y) != len(samples) or np.any(np.abs(y) > 1):
        raise ValueError("expected normalized enhancement of the same length")
    voice = unit(profile)
    if parts is None:
        return None
    left, middle, right = parts
    start = len(left)
    end = start + len(middle)
    scores = tuple(float(voice @ unit(embed(clip))) if np.any(clip) else None
                   for clip in (left, y[start:end], right))
    return start, end, scores
