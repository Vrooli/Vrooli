"""Per-request speaker selection for offline paired waveform experiments."""
from dataclasses import dataclass
from math import isfinite


@dataclass(frozen=True)
class Decision:
    channel: int
    reason: str

    @property
    def allowed(self):
        return self.reason == "verified"


def select(scores, verification, voice, *, selection_floor, verification_floor, min_seconds):
    """Rank untrimmed channels before speech duration and trimmed identity checks.

    Both arrays must describe the same ordered channels. No reference text,
    source identity labels or decoder output participates in this decision.
    """
    if not scores or len(scores) != len(verification):
        raise ValueError("expected aligned channel records")
    def cosine(x):
        if isinstance(x, bool) or not isfinite(x) or not -1 <= x <= 1:
            raise ValueError("expected finite cosine similarity")
        return x

    cosine(selection_floor)
    cosine(verification_floor)
    if isinstance(min_seconds, bool) or not isfinite(min_seconds) or min_seconds <= 0:
        raise ValueError("expected positive minimum duration")
    for score, record in zip(scores, verification):
        cosine(score)
        cosine(record["score"][voice])
        duration = record["duration"]
        if isinstance(duration, bool) or not isfinite(duration) or duration < 0:
            raise ValueError("expected finite nonnegative duration")
    i = max(range(len(scores)), key=scores.__getitem__)
    if scores[i] < selection_floor:
        return Decision(i, "selection")
    if verification[i]["duration"] < min_seconds:
        return Decision(i, "duration")
    if verification[i]["score"][voice] < verification_floor:
        return Decision(i, "identity")
    return Decision(i, "verified")
