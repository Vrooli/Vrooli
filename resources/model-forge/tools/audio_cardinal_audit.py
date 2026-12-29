"""Preflight English single-cardinal annotations before pinning speaker replays."""
import argparse
import json
from pathlib import Path

from audio_enrollment_audit import _CARDINALS
from audio_replay import _load
from audio_slots import sequence


def missing_cardinals(plan):
    """List reference values whose word and digit forms lack a shared slot.

    This checks the inventory only. It never rewrites transcripts, infers
    aliases from decoder output or changes a pinned experiment.
    """
    inventory = {word: [word, digits] for word, digits in _CARDINALS.items()}
    seen = {word for case in plan["cases"] for field in ("reference", "other")
            if case.get(field) for word in sequence(case[field], inventory)}
    aliases = plan["aliases"]

    def slot(value):
        return sequence(value, aliases) if aliases else []

    owners = {}
    for word, digits in _CARDINALS.items():
        for variant in (word, digits):
            for key in slot(variant):
                owners.setdefault(key, set()).add(word)
    missing = {}
    for word in sorted(seen):
        digits = _CARDINALS[word]
        spoken, written = slot(word), slot(digits)
        if not spoken or spoken != written or owners[spoken[0]] != {word}:
            missing[word] = digits
    return missing


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("replay", type=Path)
    args = parser.parse_args()
    gaps = missing_cardinals(_load(args.replay.read_bytes()))
    print(json.dumps({"missing_cardinals": gaps}, sort_keys=True))
    raise SystemExit(int(bool(gaps)))
