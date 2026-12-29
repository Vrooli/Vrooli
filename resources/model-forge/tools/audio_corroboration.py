"""Lazy, offline comparison of verified blind and reconstructed speech drafts."""
from dataclasses import dataclass

from audio_conflict import tokens


@dataclass(frozen=True)
class Comparison:
    original: str | None
    chosen: str | None
    reason: str


def _agreement_key(text):
    # Tokenization alone equates "-12" with "12" and "1.5" with "1 5".
    # Permit case and terminal prose punctuation, retaining internal marks.
    normalized = " ".join(text.lower().split())
    if len(normalized) > 1 and normalized[-1] in ".!" and normalized[-2].isalpha():
        normalized = normalized[:-1]
    return normalized


def consensus(first, second, pins, decode):
    """Require agreement between two separately selected views of one request.

    Supply the selected pin from each view, after independent channel ranking
    for the same profile. Blind source order need not agree across views.
    Disagreement withholds both drafts. This is an offline policy only.
    """
    if not first.allowed or not second.allowed:
        return Comparison(None, None, "withheld")
    if len(pins) != 2 or not all(isinstance(p, str) and p.strip() for p in pins):
        raise ValueError("expected two selected waveform pins")
    if pins[0] == pins[1]:
        return Comparison(None, None, "same_waveform")
    original = decode(pins[0])
    if not tokens(original):
        return Comparison(original, None, "empty")
    if _agreement_key(original) != _agreement_key(decode(pins[1])):
        return Comparison(original, None, "disagreement")
    return Comparison(original, original, "corroborated")


def compare(first, second, pins, primary, secondary):
    """Run only the decodes needed for one requested speaker.

    Decisions must concern the same profile on two aligned channel pairs.
    Supply the two waveform pins for the channel selected by the first
    decision. Decoder callbacks receive a pin and return an entire draft.
    A withheld request has no draft. An empty decoder result stays distinct.
    """
    if not first.allowed:
        return Comparison(None, None, "withheld")
    if len(pins) != 2 or not all(isinstance(p, str) and p for p in pins):
        raise ValueError("expected two waveform pins")
    original = primary(pins[0])
    if not second.allowed or first.channel != second.channel:
        return Comparison(original, original, "unverified_alternative")
    if pins[0] == pins[1]:
        return Comparison(original, original, "same_waveform")
    candidate = primary(pins[1])
    replacement = tokens(candidate)
    if not replacement or replacement == tokens(original):
        return Comparison(original, original, "no_lexical_change")
    for pin in pins:
        if _agreement_key(secondary(pin)) != _agreement_key(candidate):
            return Comparison(original, original, "disagreement")
    return Comparison(original, candidate, "corroborated")
