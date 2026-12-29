"""Offline speaker decisions on matched single-speaker challenges."""
from collections import Counter
from itertools import product


def _names(values):
    if not isinstance(values, (list, tuple)) or not values or not all(
            isinstance(v, str) and v and v.strip() == v for v in values):
        raise ValueError("expected a nonempty list of names")
    if len(set(values)) != len(values):
        raise ValueError("duplicate matrix label")
    return set(values)


def compare(rows, *, profiles, outsiders, scripts, styles, arms, baseline):
    """Require every voice under every script and style for every decision rule.

    Each row describes one single-speaker clip. Its decisions map each arm to
    one boolean per enrolled profile. A profile match to a different enrolled
    speaker is a wrong match even when the correct profile also passes.
    """
    known, unknown = _names(profiles), _names(outsiders)
    if known & unknown or baseline not in _names(arms):
        raise ValueError("expected disjoint identities and a named baseline")
    pending = set(product(known | unknown, _names(scripts), _names(styles)))
    seen = set()
    totals = {style: {arm: Counter() for arm in arms} for style in styles}
    for row in rows:
        key = row["voice"], row["script"], row["style"]
        if key not in pending:
            raise ValueError("unexpected or repeated challenge")
        pending.remove(key)
        pin = row["sha256"]
        if (not isinstance(pin, str) or len(pin) != 64 or
                any(c not in "0123456789abcdef" for c in pin) or pin in seen):
            raise ValueError("expected distinct challenge audio digests")
        seen.add(pin)
        decisions = row["decisions"]
        if not isinstance(decisions, dict) or decisions.keys() != set(arms):
            raise ValueError("incomplete decision rules")
        passed = {}
        for arm, matches in decisions.items():
            if (not isinstance(matches, dict) or matches.keys() != known or
                    any(type(v) is not bool for v in matches.values())):
                raise ValueError("expected every profile decision")
            passed[arm] = {v for v in known if matches[v]}
        voice = row["voice"]
        before = passed[baseline]
        for arm, hits in passed.items():
            wrong = hits - {voice}
            totals[row["style"]][arm].update(
                enrolled=int(voice in known), outsiders=int(voice in unknown),
                correct=int(voice in hits), exclusive=int(hits == {voice}),
                outsider_accepts=int(voice in unknown and bool(hits)),
                wrong_profiles=len(wrong), new_wrong_profiles=len(wrong - before),
                lost=int(voice in before - hits), recovered=int(voice in hits - before))
    if pending:
        raise ValueError("missing matched challenges")
    return totals
