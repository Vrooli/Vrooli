"""Paired offline scoring for a fixed dictionary across an entire cohort."""
from collections import Counter
import re
import unicodedata

from audio_slots import values


def _surface(text):
    if not isinstance(text, str):
        raise ValueError("expected literal text")
    return " ".join(unicodedata.normalize("NFC", text).split())


def _inventory(terms):
    if isinstance(terms, str):
        raise ValueError("expected a dictionary, not one string")
    entries = [_surface(term) for term in terms]
    if not entries or not all(entries) or len({t.casefold() for t in entries}) != len(entries):
        raise ValueError("empty or conflicting dictionary")
    aliases = {term: [term] for term in entries}
    options = "|".join(map(re.escape, sorted(entries, key=len, reverse=True)))
    literal = re.compile(r"(?<!\w)(?<!\d[.,:])(?:" + options + r")(?!\w|[.,:]\d)")
    return aliases, literal


def compare(terms, references, baseline, candidate):
    """Compare paired, keyed transcripts. Empty reference means silence.

    Count exact spelling separately from folded presence. Include unexpected
    extra copies and losses even when another case improves. Do not emit text.
    """
    aliases, literal = _inventory(terms)
    if not references or references.keys() != baseline.keys() or references.keys() != candidate.keys():
        raise ValueError("expected complete paired dictionary observations")
    totals = Counter()
    rows = []
    for index, key in enumerate(references):
        reference, before, after = (m[key] for m in (references, baseline, candidate))
        ref, old, new = map(_surface, (reference, before, after))
        wanted, a, b = [Counter(literal.findall(t)) for t in (ref, old, new)]
        folded, fa, fb = [values(t, aliases) for t in (ref, old, new)]
        expected = wanted & b
        extra = b - wanted
        row = dict(requested=wanted.total(), correct=expected.total(),
                   gained=(expected - (wanted & a)).total(),
                   lost=((wanted & a) - expected).total(),
                   unexpected=extra.total(), new_unexpected=(extra - (a - wanted)).total(),
                   folded_correct=(folded & fb).total(),
                   folded_extra=(fb - folded).total(),
                   new_folded_extra=((fb - folded) - (fa - folded)).total(),
                   false_release=int(not ref and bool(new)),
                   new_release=int(not ref and not old and bool(new)),
                   exact=int(reference == after),
                   exact_lost=int(reference == before and reference != after))
        totals.update(row)
        rows.append(dict(index=index, **row))
    return dict(attempts=len(rows), totals=dict(totals), cases=rows)
