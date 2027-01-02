"""Reference-only checks for competing English commands in offline speech scenes."""
import re


def tokens(text):
    text = text.casefold().replace("’", "'")
    text = re.sub(r"\bdon't\b", "do not", text)
    return re.findall(r"[^\W_]+(?:'[^\W_]+)*", text)


def _negative(words):
    return any(w in {"no", "never", "not"} or w.endswith("n't") for w in words)


def _terms(protected):
    terms = set()
    for term in protected:
        parts = tokens(term)
        if len(parts) != 1:
            raise ValueError("expected a single protected word")
        terms.add(parts[0])
    return terms


def judge(requested, other, output, *, protected=()):
    """None means the requested speaker is absent. Empty output is abstention.

    A protected term is a single annotated word, such as a destination.
    Flags can overlap. A flag-free result does not imply semantic agreement.
    """
    words = tokens(output)
    if requested is None:
        return {"absent_release": bool(words)}
    ref = tokens(requested)
    competitor = tokens(other) if other else []
    if not ref or (other is not None and not competitor):
        raise ValueError("expected a nonempty reference")
    terms = _terms(protected)
    rival_terms = terms.intersection(competitor).difference(ref)
    return {
        "withheld": not words,
        "exact": ref == words,
        "competitor_exact": bool(words and words == competitor and competitor != ref),
        "lost_negation": bool(words and _negative(ref) and not _negative(words)),
        "added_negation": bool(words and _negative(words) and not _negative(ref)),
        "rival_term": bool(rival_terms.intersection(words)),
    }


def detail_changes(requested, output, *, protected):
    """Audit loss and invention against an annotated vocabulary, including third values."""
    expected, actual = tokens(requested), tokens(output)
    if not expected:
        raise ValueError("expected a nonempty reference")
    terms = _terms(protected)
    if not actual:
        return {"missing": [], "unexpected": []}
    return {
        "missing": sorted(terms.intersection(expected).difference(actual)),
        "unexpected": sorted(terms.intersection(actual).difference(expected)),
    }


def rival_span_words(requested, other, output):
    """Longest contiguous match containing a rival-only three-word sequence.

    Reference-only warning for spliced dictation. Shared phrases and isolated
    names need separate checks. This cannot identify who actually spoke.
    """
    ref = tokens(requested)
    if not ref:
        raise ValueError("expected a nonempty reference")
    if other is None:
        return 0
    rival = tokens(other)
    if not rival:
        raise ValueError("expected a nonempty competitor")
    shared = set(zip(ref, ref[1:], ref[2:]))
    # Index each rival trigram by end position. Track adjacent matches so
    # repeated words cannot inflate a span across gaps or reordered text.
    ends = {}
    for i, triple in enumerate(zip(rival, rival[1:], rival[2:])):
        ends.setdefault(triple, []).append(i)
    words = tokens(output)
    previous = {}
    longest = 0
    for triple in zip(words, words[1:], words[2:]):
        current = {}
        for i in ends.get(triple, ()):
            length, unique = previous.get(i - 1, (2, False))
            unique = unique or triple not in shared
            current[i] = length + 1, unique
            if unique:
                longest = max(longest, length + 1)
        previous = current
    return longest


def handoff(prefix, cue, observations):
    """Audit an annotated short phrase in ordered destination snapshots.

    Callers isolate the inserted span and include its final state. A phrase
    appearing in the prefix cannot discriminate a speaker change. Matching
    words alone do not establish speaker identity or command execution.
    """
    reference, phrase = tokens(prefix), tokens(cue)
    if (not reference or not phrase or not isinstance(observations, (tuple, list))
            or not observations or not all(isinstance(t, str) for t in observations)):
        raise ValueError("expected a prefix, cue and observed text snapshots")

    def present(words):
        return any(words[i:i + len(phrase)] == phrase
                   for i in range(len(words) - len(phrase) + 1))

    if present(reference):
        raise ValueError("cue already occurs in prefix")
    final = tokens(observations[-1])
    return dict(ever_present=any(present(tokens(t)) for t in observations),
                final_present=present(final), prefix_exact=final == reference,
                complete_exact=final == reference + phrase)


def word_edit_bounds(requested, output):
    """Count edits and bound deletions across all minimum-cost alignments.

    Use the same normalization as judge. A withheld turn still counts every
    reference word as deleted here. Score absent speakers separately.
    """
    ref, hyp = tokens(requested), tokens(output)
    if not ref:
        raise ValueError("expected a nonempty reference")
    # Each cell stores (edit distance, minimum deletions, maximum deletions).
    previous = [(j, 0, 0) for j in range(len(hyp) + 1)]
    for i, word in enumerate(ref, 1):
        row = [(i, i, i)]
        for j, heard in enumerate(hyp, 1):
            d, low, high = previous[j]
            delete = (d + 1, low + 1, high + 1)
            d, low, high = row[-1]
            insert = (d + 1, low, high)
            d, low, high = previous[j - 1]
            diagonal = (d + (word != heard), low, high)
            paths = (delete, insert, diagonal)
            cost = min(delete[0], insert[0], diagonal[0])
            row.append((cost, min(lo for n, lo, _ in paths if n == cost),
                        max(hi for n, _, hi in paths if n == cost)))
        previous = row
    edits, minimum, maximum = previous[-1]
    return dict(words=len(ref), edits=edits, min_deletions=minimum, max_deletions=maximum)
