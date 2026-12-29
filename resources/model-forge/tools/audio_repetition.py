"""Offline evidence for reviewing an English repetition suppressed as a loop."""
from dataclasses import dataclass

import numpy as np

from audio_conflict import tokens
from audio_ctc_alignment import prefix_scores


@dataclass(frozen=True)
class RepeatEvidence:
    copies: int
    versus_fewer: float
    versus_more: float
    versus_uniform: float | None = None
    versus_displaced: float | None = None
    disagreements: tuple[int, ...] = ()

    @property
    def supports_position(self):
        """Local contrast only. Other words can still be wrong."""
        return (self.versus_uniform is not None and self.versus_uniform > 0
                and self.versus_displaced is not None and self.versus_displaced > 0)

    @property
    def supports_review(self):
        return (not self.disagreements and self.versus_fewer > 0 and self.versus_more > 0
                and (self.versus_uniform is None or self.supports_position))


def repetition_evidence(frames, labels, candidate):
    """Require independent CTC words and compare both adjacent copy counts.

    Supply emissions for the complete candidate interval. An unsupported
    result is inconclusive. Even a positive result cannot authorize insertion.
    """
    if frames.ndim != 2 or not len(frames) or frames.shape[1] != len(labels):
        raise ValueError("expected nonempty CTC frames matching the alphabet")
    words = tokens(candidate)
    # Match the short loops targeted by the dictation suppression rule.
    for width in range(3, 7):
        copies, remainder = divmod(len(words), width)
        if copies < 8 or remainder:
            continue
        # At most one substituted word. Two of the first three phrases
        # must therefore match, even if the first phrase is exceptional.
        first, second = words[:width], words[width:2 * width]
        phrase = first if first == second else words[2 * width:3 * width]
        uniform = phrase * copies
        changes = [i for i, (a, b) in enumerate(zip(words, uniform)) if a != b]
        if len(set(phrase)) >= 3 and len(changes) <= 1:
            break
    else:
        return None

    # Collapse consecutive IDs before removing blanks. A rhythm match can
    # also come from machinery or a different phrase at the same tempo.
    ids = frames.argmax(axis=1)
    runs = ids[np.r_[True, ids[1:] != ids[:-1]]]
    decoded = "".join(labels[i] for i in runs if i).replace("|", " ")
    independent = tokens(decoded)
    if len(independent) != len(words):
        return None
    disagreements = tuple(i for i, word in enumerate(words) if independent[i] != word)
    if changes:
        index = changes[0]
        # Require the changed word and a strict majority for every column
        # of the surrounding pattern. Never repair a disagreement by voting.
        if index in disagreements or any(
            sum(i % width == col for i in disagreements) * 2 >= copies - (col == index % width)
            for col in range(width)
        ):
            return None
        return _exception_evidence(frames, labels, words, phrase, index, disagreements)
    if disagreements:
        return None

    scores = prefix_scores(frames, labels, (phrase * n for n in range(copies - 1, copies + 2)))
    if scores is None:
        return None
    fewer, current, more = scores
    return RepeatEvidence(copies, current - fewer, current - more)


def _exception_evidence(frames, labels, words, phrase, index, disagreements):
    """Keep the primary wording fixed. Test rivals on either side of the change."""
    width = len(phrase)
    copies = len(words) // width
    position = index // width
    changed = words[position * width:(position + 1) * width]
    before, after = position, copies - position - 1

    # The primary is identical for every contrast on these frames.
    primary = prefix_scores(frames, labels, [words])
    if primary is None:
        return None

    def margin(rival):
        score = prefix_scores(frames, labels, [rival])
        return None if score is None else primary[0] - score[0]

    uniform = margin(phrase * copies)
    if uniform is None:
        return None
    margins = []
    for delta in (-1, 1):
        rivals = [margin(phrase * left + changed + phrase * right)
                  for left, right in ((before + delta, after), (before, after + delta))
                  if min(left, right) >= 0]
        # The shorter rival might also drop the exception itself.
        if delta < 0:
            rivals.append(margin(phrase * (copies - 1)))
        if None in rivals:
            return None
        margins.append(min(rivals))
    base = phrase * copies
    rivals = [margin(words[:index] + words[index + 1:])]
    for other in range(index % width, len(words), width):
        if other != index:
            rivals.append(margin(base[:other] + [words[index]] + base[other + 1:]))
    if None in rivals:
        return None
    return RepeatEvidence(copies, *margins, versus_uniform=uniform,
                          versus_displaced=min(rivals), disagreements=disagreements)


@dataclass(frozen=True)
class SectionReview:
    reason: str
    samples_decoded: int = 0
    alternative: str | None = None


def section_review(samples, primary, decode, *, budget_samples, protected=()):
    """Offline comparison only. Never replace the primary or authorize insertion.

    Decode each balanced 16 kHz interval at most once. Stop paying for
    additional sections as soon as the alternative itself repeats.
    """
    from collections import Counter
    from audio_conflict import detail_changes, judge
    from audio_gap import balanced_sections

    def triples(words):
        return Counter(zip(words, words[1:], words[2:]))

    if type(budget_samples) is not int or budget_samples < 0:
        raise ValueError("expected a nonnegative sample budget")
    original = triples(tokens(primary))
    if max(original.values(), default=0) < 16:
        return SectionReview("ordinary")
    anchors = {key for key, count in original.items() if count == 1}
    if len(anchors) < 3:
        return SectionReview("insufficient context")
    if len(samples) > budget_samples:
        return SectionReview("budget")
    sections = balanced_sections(samples)
    if len(sections) < 2:
        return SectionReview("single section")

    observed = Counter()
    tail = []
    pieces = []
    for start, stop in sections:
        text = decode(start, stop)
        words = tokens(text)
        if not words:
            return SectionReview("empty section", stop)
        # Carry the two boundary words so a loop split by a cut still counts.
        observed.update(triples(tail + words))
        if max(observed.values(), default=0) >= 3:
            return SectionReview("persistent repetition", stop)
        tail = (tail + words)[-2:]
        pieces.append(text.strip())

    if 2 * len(anchors.intersection(observed)) < len(anchors):
        return SectionReview("disputed context", len(samples))
    alternative = " ".join(pieces)
    flags = judge(primary, None, alternative)
    if (flags["lost_negation"] or flags["added_negation"]
            or any(detail_changes(primary, alternative, protected=protected).values())):
        return SectionReview("disputed details", len(samples))
    return SectionReview("compare", len(samples), alternative)


def anchored_count_evidence(frames, labels, primary, independent):
    """Check an independent count proposal between shared context words.

    Both decoders must contain the phrase. Only the primary can end a
    loop mid-copy. No missing ending or new phrase may be inferred.
    Compare the proposed count against both neighbors on the full audio.
    """
    original, candidate = tokens(primary), tokens(independent)
    if len(original) == len(candidate):
        return None
    adding = len(candidate) > len(original)
    long, short = (candidate, original) if adding else (original, candidate)
    end = next((i for i, word in enumerate(short) if word != long[i]), len(short))
    suffix = short[end:]
    if len(suffix) < 3 or long[-len(suffix):] != suffix:
        return None
    extra = long[end:-len(suffix)]
    for width in range(3, 7):
        if end < 3 + width or len(extra) < width or (adding and len(extra) % width):
            continue
        phrase = short[end - width:end]
        if len(set(phrase)) < 3 or any(w != phrase[i % width] for i, w in enumerate(extra)):
            continue
        start = end
        while start >= width and short[start-width:start] == phrase:
            start -= width
        copies = (len(candidate) - len(suffix) - start) // width
        if copies < 8 or start < 3:
            continue
        scores = []
        for delta in (-1, 0, 1):
            words = short[:start] + phrase * (copies + delta) + suffix
            score = prefix_scores(frames, labels, [words])
            if score is None:
                return None
            scores.append(score[0])
        fewer, current, more = scores
        return RepeatEvidence(copies, current - fewer, current - more)
    return None


def repeat_word_distances(pcm16, frames, labels, candidate):
    """Locate unusual sounds in uniform repeats for offline playback review.

    Expects mono 16 kHz PCM16 and time-matched Wav2Vec2 emissions (400
    samples per frame, stride 320). Each output compares a normalized word
    with its peers at the same phrase position. Noise alone can dominate
    this distance. It gives no confidence or transcription decision.
    """
    from audio_ctc_alignment import align_words

    if pcm16.ndim != 1 or pcm16.dtype != np.int16 or len(pcm16) < 400:
        raise ValueError("expected mono PCM16 with at least one frame")
    if len(frames) != 1 + (len(pcm16) - 400) // 320:
        raise ValueError("emission count does not match audio")
    words = tokens(candidate)
    for width in range(3, 7):
        copies, remainder = divmod(len(words), width)
        phrase = words[:width]
        if copies >= 8 and not remainder and len(set(phrase)) >= 3 and phrase * copies == words:
            break
    else:
        return None
    alignment = align_words(frames, labels, words)
    if alignment is None:
        return None

    # Summarize spectral shape in 20 bands, removing overall gain per frame.
    windows = np.lib.stride_tricks.sliding_window_view(pcm16, 400)[::320]
    power = abs(np.fft.rfft(windows * np.hanning(400), axis=1)[:, :200]) ** 2
    shape = np.log1p(power.reshape(len(frames), 20, 10).sum(axis=2))
    shape -= shape.mean(axis=1, keepdims=True)
    shape /= np.maximum(np.linalg.norm(shape, axis=1, keepdims=True), 1e-8)

    # CTC peaks are brief. Include 60 ms before and 80 ms after.
    vectors = []
    offset = 0
    for word in words:
        spans = alignment.spans[offset:offset + len(word)]
        vectors.append([shape[max(0, start - 3):end + 4].mean(axis=0) for start, end in spans])
        offset += len(word) + 1
    distances = np.empty(len(words))
    for position in range(width):
        peers = np.asarray(vectors[position::width])
        delta = peers - np.median(peers, axis=0)
        distances[position::width] = np.linalg.norm(delta, axis=2).mean(axis=1)
    return distances
