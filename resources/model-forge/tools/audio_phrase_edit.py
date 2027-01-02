"""Offline text projection for isolated speaker decisions on ASR token starts."""
import math
from typing import NamedTuple

from audio_speaker_fusion import margin


class Edit(NamedTuple):
    first: int
    stop: int


def _boundary(tokens, index):
    # An attached stop belongs to the preceding word, even if its timestamp
    # is in the next acoustic group. Never cross a decimal or continuation.
    while index < len(tokens) and tokens[index] in (".", "!", "?"):
        index += 1
    if index < len(tokens) and tokens[index].startswith(" "):
        return index
    return None


def project(tokens, ranges):
    """Return half-open token cuts for complete interior phrases only.

    Retain a single neutral period as a separator when the retained prefix
    has no stop. Do not carry over a removed speaker's question or emphasis.
    Ambiguous joins preserve the original phrase.
    """
    if not all(isinstance(t, str) and t for t in tokens):
        raise ValueError("expected nonempty token pieces")
    edits = []
    merged = []
    previous = 0
    for start, end in ranges:
        if (type(start) is not int or type(end) is not int
                or not previous <= start < end <= len(tokens)):
            raise ValueError("expected ordered nonoverlapping token ranges")
        if merged and start == previous:
            merged[-1] = (merged[-1][0], end)
        else:
            merged.append((start, end))
        previous = end
    for start, end in merged:
        if not start or end == len(tokens):
            continue
        first, stop = _boundary(tokens, start), _boundary(tokens, end)
        if first is None or stop is None or first >= end:
            continue
        if not any(c.isalnum() for t in tokens[first:end] for c in t):
            continue
        if (stop == end + 1 and tokens[end] == "."
                and tokens[first - 1][-1].isalnum()):
            stop = end
        edits.append(Edit(first, stop))
    return edits


def select(model, groups, *, contrast=True):
    """Score cached isolated groups without references or placement labels."""
    for group in groups:
        left, right = group["sides"]
        if not all(math.isfinite(v) and abs(v) <= 1.000001 for v in (left, right)):
            raise ValueError("invalid adjacent voice evidence")
        row = dict(we=group["we"], ec=group["ec"], context=max(left, right))
        power, noise = group["power"], group["ambient"]
        if not all(math.isfinite(v) and v >= 0 for v in (power, noise)):
            raise ValueError("invalid phrase power")
        if margin(model, row) > 0 and power > 0 and (not contrast or power >= 10 * noise):
            yield group["i"], group["j"]


def replay(tokens, groups, model, *, contrast=True):
    """Apply all accepted edits to the original token stream exactly once."""
    edits = project(tokens, select(model, groups, contrast=contrast))
    kept = []
    cursor = 0
    for first, stop in edits:
        kept.extend(tokens[cursor:first])
        cursor = stop
    kept.extend(tokens[cursor:])
    return "".join(kept).lstrip(), edits
