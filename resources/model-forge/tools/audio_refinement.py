"""Offline selection among aligned two-channel drafts. Never authorizes serving."""
from audio_conflict import tokens


def borrows_rival(original, rival, replacement):
    """Detect a word unique to the original competing channel entering the draft."""
    exclusive = set(tokens(rival)).difference(tokens(original))
    return not exclusive.isdisjoint(tokens(replacement))


def choose(decisions, drafts):
    """Return a route index, or None for an unverified original.

    Order is blind separation, ratio reconstruction, learned reconstruction.
    The caller must establish common input, channel alignment and profile.
    The output always identifies one existing draft, never a splice.
    """
    if (len(decisions) != 3 or len(drafts) != 3
            or any(d.channel not in (0, 1) for d in decisions)
            or any(not isinstance(pair, (tuple, list)) or len(pair) != 2
                   or not all(isinstance(t, str) for t in pair) for pair in drafts)):
        raise ValueError("expected three aligned two-channel decisions and drafts")
    original, ratio, learned = drafts
    if not decisions[0].allowed:
        return None
    i = decisions[0].channel
    if any(not d.allowed or d.channel != i for d in decisions[1:]):
        return 0
    candidate = ratio[i]
    if not tokens(candidate) or candidate.split() != learned[i].split():
        return 0
    if candidate.split() == original[i].split() or borrows_rival(original[i], original[1-i], candidate):
        return 0
    return 1


def acoustic_support(original, candidate, pins, labels, load):
    """Require strict CTC preference on both verified waveforms of the same speaker.

    The caller must verify the original and candidate for the same channel
    and profile first. This check supplies no speaker or release authority.
    """
    from audio_ctc_alignment import transcript_margin

    if len(pins) != 2 or not all(pins) or pins[0] == pins[1]:
        return False
    if not tokens(original) or not tokens(candidate) or tokens(original) == tokens(candidate):
        return False
    for pin in pins:
        margin = transcript_margin(load(pin), labels, candidate, original)
        if margin is None or margin <= 0:
            return False
    return True
