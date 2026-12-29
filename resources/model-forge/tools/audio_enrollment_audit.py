"""Attribute enrollment replay changes to text, release or both. No serving decisions."""
import argparse
from collections import Counter, defaultdict
import json
from pathlib import Path

from audio_enrollment_gate import replay_contract
from audio_replay import _load, _pin
from audio_conflict import tokens
from audio_selection import select


# Single English cardinals only. Never use the annotated answers for matching.
_CARDINALS = {word: str(i) for i, word in enumerate(
    "zero one two three four five six seven eight nine ten eleven twelve thirteen "
    "fourteen fifteen sixteen seventeen eighteen nineteen".split())}
_CARDINALS.update({word: str(10 * i) for i, word in enumerate(
    "twenty thirty forty fifty sixty seventy eighty ninety".split(), 2)})


_SPELLINGS = {value: word for word, value in _CARDINALS.items()}


def _command(words):
    return tuple(_CARDINALS.get(word, word) for word in words)


_MATCHES = ("disjoint", "exclusive", "corroborated", "unanimous")


def channel_conflict(mono_text, channels, readings, voice, *, match="disjoint", **thresholds):
    """Offline warning when only the other separated channel supports a phrase.

    Use independently decoded channels, keyed by verified audio digest. No
    reference transcript is needed. The exclusive comparison ignores shared phrases.
    Corroborated also requires two distinct disputed word pairs in both
    decoders. Unanimous requires both decoders to agree on each channel's
    full command and only the competing one to match the mono transcript.
    A negative result does not prove ownership.
    """
    if match not in _MATCHES:
        raise ValueError("unknown channel comparison")
    return _conflicts(mono_text, channels, readings, voice, thresholds,
                      primary=match in ("corroborated", "unanimous"))[match]


def _conflicts(mono_text, channels, readings, voice, thresholds, *, primary=True, ctc=None):
    """Rank the channels once, then compare the warnings on that same selection."""
    if len(channels) != 2:
        raise ValueError("expected two separated channels")
    words = []
    for part in channels:
        if primary and not isinstance(part.get("text"), str):
            raise ValueError("missing primary transcript")
        pin = _pin(part["verified_sha256"])
        reading = readings.get(pin)
        if (pin != part["decoded_sha256"] or not isinstance(reading, dict)
                or reading.get("pin") != pin or not isinstance(reading.get("text"), str)):
            raise ValueError("independent transcript does not match channel audio")
        words.append(tokens(reading["text"]))
    decision = select([p["selection"] for p in channels], channels, voice, **thresholds)
    target = decision.channel
    other = 1 - target
    hits = dict.fromkeys(_MATCHES, False)
    if ctc is not None:
        hits["ctc"] = False
    if (not decision.allowed
            or channels[other]["score"][voice] >= thresholds["verification_floor"]):
        return hits

    if ctc is not None:
        from audio_ctc_alignment import acoustic_conflict

        def spell(sequence):
            return " ".join(_SPELLINGS.get(w, w) for w in sequence)

        order = (target, other)
        hits["ctc"] = acoustic_conflict(
            spell(tokens(mono_text)), [spell(tokens(channels[i]["text"])) for i in order],
            [spell(words[i]) for i in order], [channels[i]["verified_sha256"] for i in order], *ctc)
    if len(words[target]) < 2:
        return hits

    def phrases(sequence):
        return set(zip(sequence, sequence[1:]))

    mono = tokens(mono_text)
    output = phrases(mono)
    selected, competing = phrases(words[target]), phrases(words[other])
    disputed = output & (competing - selected)
    hits["disjoint"] = bool(disputed) and output.isdisjoint(selected)
    hits["exclusive"] = bool(disputed) and output.isdisjoint(selected - competing)
    if primary:
        first = [tokens(part["text"]) for part in channels]
        support = phrases(first[other]) - phrases(first[target])
        hits["corroborated"] = hits["exclusive"] and len(disputed & support) >= 2
        claimed, rival = _command(words[target]), _command(words[other])
        hits["unanimous"] = (len(rival) >= 2 and claimed != rival and rival == _command(mono)
                             and claimed == _command(first[target]) and rival == _command(first[other]))
    return hits


def _warning_counts(report, records, readings, thresholds, ctc):
    """Score warnings on original releases, independently of the candidate gate."""
    if not isinstance(readings, dict):
        raise ValueError("expected independent transcripts keyed by audio digest")
    indexed = {(row["id"], row["arm"]): row for row in records}
    opposite = set(report["opposite"]["baseline"])
    counts = defaultdict(lambda: defaultdict(Counter))
    for row in report["replay"]["cases"]:
        key = row["id"]
        mono = indexed[key, "baseline"]["channels"]
        candidate = indexed[key, "candidate"]
        if len(mono) != 1 or mono[0]["verified_sha256"] != row["mix_sha256"]:
            raise ValueError("expected original mono recording as baseline")
        hits = _conflicts(mono[0]["text"], candidate["channels"], readings, candidate["voice"], thresholds, ctc=ctc)
        decision = row["baseline"]
        if not decision["released"]:
            continue
        labels = ["correct" if decision["released_match"] else "wrong"]
        if key in opposite:
            labels.append("opposite")
        labels.extend(flag for flag in decision["flags"] if flag in ("rival_span", "absent_release"))
        for label in labels:
            totals = counts[row["kind"]][label]
            totals["total"] += 1
            totals.update(hits)
    return counts


def delivery_transitions(cases):
    """Partition validated requests by group, kind and paired delivery outcomes."""
    def outcome(row, arm):
        decision = row[arm]
        if not decision["released"]:
            return "withheld"
        if row["kind"] == "absent":
            return "absent_release"
        return "exact" if decision["released_match"] else "incorrect"

    groups = {}
    for row in cases:
        group = groups.setdefault(row["group"], {})
        table = group.setdefault(row["kind"], {})
        before = outcome(row, "baseline")
        table.setdefault(before, Counter())[outcome(row, "candidate")] += 1
    return groups


def _agreement_audit(cases):
    """Compare both released texts using the replay's annotated value identities."""
    counts = defaultdict(Counter)
    errors = []
    for row in cases:
        before, after = row["baseline"], row["candidate"]
        cohort = counts[row["kind"]]
        if not (before["released"] and after["released"]):
            cohort["withheld"] += 1
        elif before["text_id"] != after["text_id"]:
            cohort["disagreed"] += 1
        elif before["released_match"] and after["released_match"]:
            cohort["correct"] += 1
        else:
            cohort["wrong"] += 1
            errors.append(dict(id=row["id"], flags=sorted(set(before["flags"] + after["flags"]))))
    return dict(counts=counts, errors=sorted(errors, key=lambda e: e["id"]))


def _stage_counts(cases):
    """Partition every request by transcript availability and the actual release decision."""
    counts = {}
    for row in cases:
        cohort = counts.setdefault(row["kind"], {})
        for arm in ("baseline", "candidate"):
            decision = row[arm]
            if row["kind"] == "absent":
                location = "absent"
            elif decision["selected_match"]:
                location = "selected"
            elif decision["available_match"]:
                location = "other_channel"
            else:
                location = "no_match"
            outcome = decision["reason"]
            if outcome == "verified":
                outcome = "released" if decision["released"] else "verified_empty"
            cohort.setdefault(arm, {}).setdefault(location, Counter())[outcome] += 1
    return counts


def audit(plan, records, contract, *, readings=None, ctc=None, agreement=False, stages=False):
    """Inspect selected words even when withheld. Never swap verification evidence."""
    records = list(records)
    report = replay_contract(plan, records, contract)
    decision = report["gate"]
    replay = report["replay"]
    transitions = []
    counts = defaultdict(Counter)
    pairs = defaultdict(list)

    for row in replay["cases"]:
        key = row["id"]
        words = {}
        totals = counts[row["kind"]]
        totals["n"] += 1
        for arm in ("baseline", "candidate"):
            d = row[arm]
            words[arm] = d["text_id"]
            if row["kind"] != "absent":
                exact = d["selected_match"]
                totals[arm + "_selected_exact"] += exact
                totals[arm + "_released_exact"] += exact and d["released"]
                totals[arm + "_withheld_exact"] += exact and not d["released"]
        if row["kind"] == "overlap":
            pairs[row["mix_sha256"]].append(words)
        before, after = row["baseline"], row["candidate"]
        changed = words["baseline"] != words["candidate"]
        totals["changed_text"] += changed
        if before["released"] == after["released"]:
            if changed and before["released"] and row["kind"] != "absent":
                totals["text_wins"] += after["selected_match"]
                totals["text_losses"] += before["selected_match"]
            continue
        direction = "opened" if after["released"] else "closed"
        totals[direction] += 1
        totals[direction + "_same_text"] += not changed
        transitions.append(dict(id=key, direction=direction, text_changed=changed,
                                before=before["reason"], after=after["reason"],
                                candidate_flags=after["flags"]))

    # Compare lexical changes rather than tiny PCM differences or punctuation.
    both = [pair for pair in pairs.values() if len(pair) == 2]
    distinct = {arm: sum(a[arm] != b[arm] for a, b in both) for arm in plan["arms"]}
    result = dict(gate=decision, counts=counts, delivery=delivery_transitions(replay["cases"]),
                  paired=len(both), distinct_text=distinct,
                  transitions=sorted(transitions, key=lambda t: t["id"]))
    if stages:
        result["stages"] = _stage_counts(replay["cases"])
    if agreement:
        result["agreement"] = _agreement_audit(replay["cases"])
    if ctc is not None and readings is None:
        raise ValueError("independent readings required for CTC comparison")
    if readings is not None:
        result["warnings"] = _warning_counts(report, records, readings, plan["thresholds"], ctc)
    return result


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    for name in ("contract", "plan", "records"):
        parser.add_argument(name, type=Path)
    parser.add_argument("--readings", type=Path, help="independent channel transcripts keyed by SHA-256")
    parser.add_argument("--agreement", action="store_true",
                        help="report shared mistakes separately from disagreements and withheld text")
    parser.add_argument("--stages", action="store_true",
                        help="cross-tabulate exact transcript location and release decision for every request")
    args = parser.parse_args()
    readings = _load(args.readings.read_bytes()) if args.readings else None
    if args.readings and not isinstance(readings, dict):
        parser.error("expected an object of independent readings")
    report = audit(_load(args.plan.read_bytes()), _load(args.records.read_bytes()),
                   _load(args.contract.read_bytes()),
                   readings=readings, agreement=args.agreement, stages=args.stages)
    print(json.dumps(report, indent=2, sort_keys=True, allow_nan=False))
