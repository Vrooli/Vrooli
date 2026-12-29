"""Measure both requested speakers on the same mixture, including withheld turns."""
from collections import Counter, defaultdict
from audio_conflict import tokens
from audio_replay import compare
from audio_slots import transcript_units


def enrollment_pairs(plan, records, *, expected):
    """Compare complete dual-enrollment cohorts, keeping individual replay gates."""
    records = list(records)
    replay = compare(plan, records, require_annotations=True)
    outcomes = {d["id"]: d for d in replay["cases"]}
    channels = {(r["id"], r["arm"]): r["channels"] for r in records}
    pairs = defaultdict(list)
    for case in plan["cases"]:
        if outcomes[case["id"]]["kind"] == "overlap":
            pairs[case["mix_sha256"]].append(case)

    def units(text):
        return transcript_units(text, plan["aliases"], tokens)

    counts = defaultdict(Counter)
    changes = []
    opposite = {arm: [] for arm in plan["arms"]}
    for mix, cases in pairs.items():
        if len(cases) == 1:
            continue
        if len(cases) != 2:
            raise ValueError("expected two speakers per paired recording")
        a, b = cases
        if (a["group"] != b["group"] or a["enrollment_sha256"] == b["enrollment_sha256"]
                or units(a["reference"]) == units(b["reference"])
                or units(a["reference"]) != units(b["other"])
                or units(b["reference"]) != units(a["other"])):
            raise ValueError("expected reciprocal labels and distinct enrollments")
        group = counts[a["group"]]
        group["pairs"] += 1
        exact = {}
        for arm in plan["arms"]:
            decisions = [outcomes[c["id"]][arm] for c in cases]
            selected = [channels[c["id"], arm][d["channel"]] for c, d in zip(cases, decisions)]
            # Keep the historical lexical flags. Also compare annotated
            # values so "room sixteen" and "room 16" identify the same rival.
            correct = True
            for case, channel, decision in zip(cases, selected, decisions):
                actual = units(channel["text"])
                correct &= actual == units(case["reference"])
                if decision["released"] and actual == units(case["other"]):
                    opposite[arm].append(case["id"])
                    group[arm + "_opposite_releases"] += 1
            released = all(d["released"] for d in decisions)
            exact[arm] = correct and released
            group[arm + "_distinct_audio"] += selected[0]["decoded_sha256"] != selected[1]["decoded_sha256"]
            group[arm + "_selected_exact"] += correct
            group[arm + "_released"] += released
            group[arm + "_exact"] += exact[arm]
        if exact["baseline"] != exact["candidate"]:
            direction = "wins" if exact["candidate"] else "losses"
            group[direction] += 1
            changes.append(dict(mix_sha256=mix, direction=direction))
    if (not expected or any(type(n) is not int or n < 1 for n in expected.values())
            or {g: c["pairs"] for g, c in counts.items()} != expected):
        raise ValueError("incomplete dual-enrollment cohort")
    return dict(groups=dict(counts), changes=changes, opposite=opposite, replay=replay)
