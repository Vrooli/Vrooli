"""Offline speaker-presence bounds for fixed matrices of enrollment trials."""
from math import isfinite


def _trials(present, profiles, scores):
    voices = set(profiles)
    if not present or not voices or len(voices) != len(profiles):
        raise ValueError("expected recordings and distinct profiles")
    if scores.keys() != {(h, p) for h in present for p in voices}:
        raise ValueError("incomplete profile matrix")
    if any(type(s) not in (int, float) or not isfinite(s) for s in scores.values()):
        raise ValueError("expected finite margins")
    for h, targets in present.items():
        if not targets or not set(targets) < voices or len(set(targets)) != len(targets):
            raise ValueError("expected distinct targets and at least one absent enrollment")
        for p in voices:
            yield h, p, p in targets, scores[h, p]


def confusions(present, profiles, scores):
    """Group absent-profile admissions by the full audible speaker set.

    A mixed clip cannot attribute an error to either speaker independently.
    Include the denominator and recording IDs for replay. This measures
    admission only. Use audit to check the resulting transcripts.
    """
    counts = {}
    for h, p, expected, margin in _trials(present, profiles, scores):
        if expected:
            continue
        key = tuple(sorted(present[h])), p
        row = counts.setdefault(key, dict(trials=0, accepted=[]))
        row["trials"] += 1
        if margin > 0:
            row["accepted"].append(h)
    return [dict(audible=list(audible), requested=p, trials=row["trials"],
                 accepted=sorted(row["accepted"]))
            for (audible, p), row in sorted(counts.items())]


def audit(present, profiles, scores, transcripts):
    """Replay a strict positive-margin decision for every recording and profile.

    present maps recording IDs to expected speakers. scores and transcripts
    use (recording, profile) keys. Only accepted absent requests need text.
    The oracle uses the highest observed absent margin and cannot be deployed.
    """
    positives, negatives = [], []
    false = set()
    for h, p, expected, s in _trials(present, profiles, scores):
        if expected:
            positives.append(s)
        else:
            negatives.append(s)
            if s > 0:
                false.add((h, p))
    if transcripts.keys() != false or any(not isinstance(t, str) for t in transcripts.values()):
        raise ValueError("expected decoded text for every accepted absent request")
    ceiling = max(negatives)
    return dict(targets=len(positives), retained=sum(s > 0 for s in positives),
                absent=len(negatives), false_accepts=len(false),
                contaminated_recordings=len({h for h, _ in false}),
                nonempty=sum(bool(t.strip()) for t in transcripts.values()),
                words=sum(len(t.split()) for t in transcripts.values()),
                best_retained_without_false_accepts=sum(s > ceiling for s in positives))
