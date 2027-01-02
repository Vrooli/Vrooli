"""Reference-side scoring of annotated dictation values, never a decoder prompt."""
from collections import Counter
import re


def _matches(text, aliases):
    """Return ordered, non-overlapping literal aliases, preferring the longest at each position.

    Keep punctuation inside a value, e.g. 6:15 is distinct from 6.15. Each alias
    must identify one value. An annotation inventory defines the detection scope.
    """
    lookup = {}
    for value, variants in aliases.items():
        if not value or not variants or isinstance(variants, str):
            raise ValueError("expected a value and a list of spoken or written forms")
        for variant in variants:
            key = " ".join(variant.casefold().split())
            if not key or lookup.setdefault(key, value) != value:
                raise ValueError("empty or ambiguous alias")
    if not lookup:
        raise ValueError("expected at least one annotated value")
    alternatives = "|".join(map(re.escape, sorted(lookup, key=len, reverse=True)))
    # Do not accept a fragment of a longer version, decimal, time or
    # grouped number. Sentence punctuation remains a valid boundary.
    pattern = r"(?<!\w)(?<!\d[.,:])(?:" + alternatives + r")(?!\w|[.,:]\d)"
    normalized = " ".join(text.casefold().split())
    return normalized, ((m, lookup[m.group()]) for m in re.finditer(pattern, normalized))


def sequence(text, aliases):
    """Ordered annotated values, ignoring all intervening words."""
    _, matches = _matches(text, aliases)
    return [value for _, value in matches]


def transcript_units(text, aliases, tokenize):
    """Keep ordinary words and annotated values in separate namespaces for comparison."""
    normalized, matches = _matches(text, aliases)
    units = []
    start = 0
    for match, value in matches:
        units.extend(("word", w) for w in tokenize(normalized[start:match.start()]))
        units.append(("value", value))
        start = match.end()
    units.extend(("word", w) for w in tokenize(normalized[start:]))
    return units


def values(text, aliases):
    return Counter(sequence(text, aliases))


def changes(reference, hypothesis, aliases, *, ordered=False):
    """Report multiplicity changes separately from full-turn abstention."""
    before = sequence(reference, aliases)
    after = sequence(hypothesis, aliases)
    expected, actual = Counter(before), Counter(after)
    if not hypothesis.strip():
        return {"missing": [], "unexpected": []}
    if ordered and expected == actual and before != after:
        return {"missing": [], "unexpected": [], "reordered": True}
    return {"missing": sorted((expected - actual).elements()),
            "unexpected": sorted((actual - expected).elements())}


def residual_only(draft, *, retained, residual, aliases):
    """Flag draft values heard only in the complementary mask decode.

    Reference-side diagnostic for paired views of one speaker request.
    A shared value or missing detection cannot establish word ownership.
    """
    heard = set(sequence(residual, aliases)) - set(sequence(retained, aliases))
    return [value for value in sequence(draft, aliases) if value in heard]
