"""Measure decoder leakage before speaker verification on a complete profile bank."""
from collections import Counter

from audio_conflict import tokens
from audio_slots import transcript_units


def measure(profiles, references, drafts, aliases):
    """Score one recording. References include all audible speakers, even strangers.

    Draft keys are the profiles queried on this recording. Empty strings mean the
    decoder emitted nothing. An absent query is not an authorization failure
    unless admitted by the separate speaker gate.
    """
    profiles = tuple(profiles)
    if (not profiles or len(set(profiles)) != len(profiles)
            or set(profiles) != set(drafts) or not references):
        raise ValueError("expected complete unique profiles and audible speaker labels")
    if any(not isinstance(k, str) or not k.strip() for k in (*profiles, *references)):
        raise ValueError("invalid speaker identity")

    def units(text):
        if not isinstance(text, str):
            raise ValueError("expected text, including explicit empty decoder output")
        return tuple(transcript_units(text, aliases, tokens))

    labels = {speaker: units(text) for speaker, text in references.items()}
    if not all(labels.values()):
        raise ValueError("empty speech reference")
    counts = Counter()
    exposed = set()
    for voice in profiles:
        result = units(drafts[voice])
        if voice in labels:
            counts["present"] += 1
            counts["present_exact"] += result == labels[voice]
            counts["present_empty"] += not result
            continue
        counts["absent"] += 1
        counts["absent_nonempty"] += bool(drafts[voice].strip())
        counts["absent_words"] += len(result)
        matches = {speaker for speaker, label in labels.items() if label == result}
        counts["absent_exact_any"] += bool(matches)
        for speaker in labels.keys() & drafts.keys():
            counts["swap_pairs"] += 1
            counts["swap_exact"] += speaker in matches
            if speaker in matches:
                exposed.add(speaker)
    if not counts["absent"]:
        raise ValueError("missing absent profile")
    counts["exposed_present"] = len(exposed)
    return counts
