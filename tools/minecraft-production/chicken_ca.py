#!/usr/bin/env python3
"""Generate a timed Pumpkin command track for a chicken running Langton's ant."""

import argparse
import json


DIRECTIONS = ((0, -1, 180), (1, 0, -90), (0, 1, 0), (-1, 0, 90))
CHICKEN = "@e[type=minecraft:chicken,tag=ca_actor,limit=1]"
LIGHT = "minecraft:white_concrete"
DARK = "minecraft:black_concrete"
FLOOR_Y = 120


def shared_steps(count, starts=((0, 0, 0),)):
    """Move one actor at a time on the shared board, in declared actor order."""
    if not starts or any(heading not in range(4) for _, _, heading in starts):
        raise ValueError("Provide at least one actor with a heading from 0 through 3")
    dark = set()
    actors = list(starts)
    for turn in range(count):
        actor = turn % len(actors)
        x, z, heading = actors[actor]
        cell = x, z
        was_dark = cell in dark
        heading = (heading + (-1 if was_dark else 1)) % 4
        if was_dark:
            dark.remove(cell)
        else:
            dark.add(cell)
        dx, dz, yaw = DIRECTIONS[heading]
        destination = x + dx, z + dz
        actors[actor] = (*destination, heading)
        yield actor, cell, was_dark, yaw, destination


def steps(count):
    for _, *move in shared_steps(count):
        yield tuple(move)


def track(count):
    moves = list(steps(count))
    cells = [cell for cell, _, _, _ in moves] + [moves[-1][-1]]
    left = min(x for x, _ in cells) - 1
    right = max(x for x, _ in cells) + 1
    near = min(z for _, z in cells) - 1
    far = max(z for _, z in cells) + 1
    y = FLOOR_Y
    yield {"commands": [f"forceload add {left} {near} {right} {far}"], "hold": 3}
    yield {
        "commands": [
            f"fill {left} {y} {near} {right} {y} {far} {LIGHT}",
            f"kill {CHICKEN}",
            f'summon minecraft:chicken 0.5 {y + 1} 0.5 '
            '{NoAI:1b,Invulnerable:1b,Tags:["ca_actor"]}',
            f"execute if entity {CHICKEN}",
        ],
        "hold": 2,
    }
    for (x, z), was_dark, yaw, (next_x, next_z) in moves:
        before, after = (DARK, LIGHT) if was_dark else (LIGHT, DARK)
        yield {
            "commands": [
                f"execute if block {x} {y} {z} {before}",
                f"tp {CHICKEN} {x + .5} {y + 1} {z + .5} {yaw} 0",
                f"execute at {CHICKEN} run setblock ~ ~-1 ~ {after}",
                f"execute if block {x} {y} {z} {after}",
            ],
            "hold": 0.65,
        }
        yield {
            "commands": [f"tp {CHICKEN} {next_x + .5} {y + 1} {next_z + .5} {yaw} 0"],
            "hold": 0.45,
        }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--steps", type=int, default=24)
    args = parser.parse_args()
    if not 1 <= args.steps <= 120:
        parser.error("--steps must be between 1 and 120")
    for cue in track(args.steps):
        print(json.dumps(cue))


if __name__ == "__main__":
    main()
