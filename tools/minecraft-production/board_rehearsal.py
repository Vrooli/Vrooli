#!/usr/bin/env python3
"""Rehearse an alternating shared-board experiment before booking capture."""

import argparse
import json
from pathlib import Path

from chicken_ca import DIRECTIONS, shared_steps


def rehearse(starts, turns, samples):
    current = [[x, z, DIRECTIONS[heading][2]] for x, z, heading in starts]
    dark, last_actor = set(), {}
    encounter = None
    cross_reads = 0
    checkpoints = []
    for turn, (actor, tile, was_dark, yaw, destination) in enumerate(shared_steps(turns, starts), 1):
        previous = last_actor.get(tile)
        if previous is not None and previous != actor:
            cross_reads += 1
            if encounter is None:
                encounter = dict(turn=turn, actor=actor, previous_actor=previous,
                                 tile=tile, was_dark=was_dark, destination=destination)
        last_actor[tile] = actor
        dark.symmetric_difference_update((tile,))
        current[actor] = [*destination, yaw]
        if turn in samples:
            checkpoints.append(dict(turn=turn, actors=[actor.copy() for actor in current],
                                    dark_tiles=sorted(dark), cross_reads=cross_reads))
    return dict(first_cross_read=encounter, checkpoints=checkpoints)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("experiment", type=Path)
    args = parser.parse_args()
    recipe = json.loads(args.experiment.read_text())
    turns, samples = recipe["turns"], set(recipe["checkpoints"])
    if not 1 <= turns <= 1_000_000 or not samples or min(samples) < 1 or max(samples) > turns:
        parser.error("Checkpoint turns must fall inside a positive experiment of up to 1,000,000 turns")
    result = rehearse(recipe["starts"], turns, samples)
    print(json.dumps(result, separators=(",", ":")))


if __name__ == "__main__":
    main()
