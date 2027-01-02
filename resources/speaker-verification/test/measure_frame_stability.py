#!/usr/bin/env python3
"""Sweep one Silero frame of digital silence on pinned, labeled local WAVs."""

from speaker_panel import EXPECTED, run_panel

FRAME = 512
OFFSETS = range(0, FRAME, 64)


def silence_offsets(pcm: bytes):
    for left in OFFSETS:
        yield bytes(2 * left) + pcm + bytes(2 * (FRAME - left))


def measure(clips: list[bytes], correct: str, decide) -> dict:
    """Compare each padded decision with its own unpadded baseline."""
    states = ("match", "reject", "insufficient", "error")
    baseline = dict.fromkeys(states, 0)
    shifted = dict.fromkeys(states, 0)
    agreement = retained = flips = evidence = identity = 0
    new_reviews = lost_reviews = 0
    for pcm in clips:
        original = decide(pcm)
        baseline[original] += 1
        outcomes = set()
        for padded in silence_offsets(pcm):
            result = decide(padded)
            shifted[result] += 1
            if result != "error":
                agreement += result == original
                retained += result == original == correct
                new_reviews += original == "reject" and result != "reject"
                lost_reviews += original in ("match", "insufficient") and result == "reject"
                outcomes.add(result)
        flips += len(outcomes) > 1
        evidence += "insufficient" in outcomes and len(outcomes) > 1
        identity += {"match", "reject"} <= outcomes
    return {
        "probes": len(clips),
        "trials": sum(shifted.values()),
        "baseline": baseline,
        "shifted": shifted,
        "changed_probes": flips,
        "sufficiency_flips": evidence,
        "verified_identity_flips": identity,
        "agreements": agreement,
        "correct_baseline_trials": baseline[correct] * len(OFFSETS),
        "retained": retained,
        "review_if_fallback": shifted["match"] + shifted["insufficient"],
        "new_reviews_if_fallback": new_reviews,
        "lost_reviews_if_fallback": lost_reviews,
    }


def sweep(panel: dict, decide) -> dict:
    result = {key: measure(panel[key], expected, decide) for key, expected in EXPECTED.items()}
    result["wrong_accepts"] = result["outside"]["shifted"]["match"]
    result["errors"] = sum(
        result[k][arm]["error"] for k in EXPECTED for arm in ("baseline", "shifted")
    )
    result["passed"] = all(result[k]["retained"] == result[k]["trials"] for k in EXPECTED)
    return result


def configure(parser):
    parser.add_argument("--centroid", action="store_true",
                        help="Compare with the normalized sum of two or more enrollment embeddings")


def run(args, server, panel, clips, decide, pins):
    return dict(offsets_samples=list(OFFSETS), frame_samples=FRAME, **sweep(panel, decide))


if __name__ == "__main__":
    raise SystemExit(run_panel(__doc__, __file__, configure, run))
