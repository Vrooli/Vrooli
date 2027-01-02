#!/usr/bin/env python3
"""Capture a repeatable two-actor exchange in an isolated Java world."""

import argparse
from contextlib import ExitStack
import hashlib
import json
import re
import shutil
import time
from pathlib import Path

from disk_job import disk_job
from record_village import Shoot, keyframes


def exchange(shoot):
    village_x, village_z = shoot.anchor
    x, z = village_x + 42, village_z + 14
    stage_y = shoot.surface(x + 4, z + 2) + 1
    props_y = stage_y
    west = (x + 0.5, stage_y, z + 0.5)
    east = (x + 8.5, stage_y, z + 0.5)
    camera = keyframes(32,
        ((x - 3, stage_y + 12, z - 23), (x + 4, stage_y, z + 2)),
        ((x - 4, stage_y + 8, z - 12), (x + 4, stage_y, z + 2)),
        ((x - 1, stage_y + 6, z - 10), (x + 4, stage_y, z + 2)),
        ((x + 4, stage_y + 18, z + 4), (x + 4, stage_y, z + 2)),
    )
    shoot.batch([
        "weather clear", "time set 13000",
        f"fill {x-5} {stage_y} {z-6} {x+13} {stage_y+7} {z+9} air",
        f"fill {x-5} {stage_y-1} {z-6} {x+13} {stage_y-1} {z+9} stripped_spruce_wood",
        f"summon villager {west[0]} {west[1]} {west[2]} {{NoAI:1b,Invulnerable:1b,Tags:[\"av8_drummer\"],VillagerData:{{profession:\"minecraft:toolsmith\",type:\"minecraft:plains\",level:1}}}}",
        f"summon villager {east[0]} {east[1]} {east[2]} {{NoAI:1b,Invulnerable:1b,Tags:[\"av8_bellkeeper\"],VillagerData:{{profession:\"minecraft:fletcher\",type:\"minecraft:plains\",level:1}}}}",
        f"setblock {x+1} {props_y} {z+3} note_block",
        f"setblock {x+11} {props_y} {z+3} note_block",
        *[f"setblock {x+i} {props_y} {z+5} air" for i in range(1, 8)],
        f"setblock {x+7} {props_y} {z+4} air",
        f"execute positioned {x+4} {stage_y} {z+2} as @e[type=minecraft:villager,tag=!av8_drummer,tag=!av8_bellkeeper,distance=..24] run kill @s",
        f"setblock {x+1} {props_y} {z-3} sea_lantern",
        f"setblock {x+7} {props_y} {z-3} sea_lantern",
        f"tp @e[tag=av8_drummer,limit=1] {west[0]} {west[1]} {west[2]} 45 0",
        f"tp @e[tag=av8_bellkeeper,limit=1] {east[0]} {east[1]} {east[2]} -135 0",
    ])
    shoot.check("execute if entity @e[tag=av8_drummer,limit=1]", r"Test passed")
    shoot.check("execute if entity @e[tag=av8_bellkeeper,limit=1]", r"Test passed")
    shoot.events = []

    cues = [
        (3, "drummer", f"tp @e[tag=av8_drummer,limit=1] {west[0]} {west[1]} {west[2]} 90 0", "starts the pattern"),
        (5, "drummer", f"setblock {x+2} {props_y} {z+5} sea_lantern", "lights the first beat"),
        (6.2, "bellkeeper", f"setblock {x+7} {props_y} {z+4} sea_lantern", "answers early; the phrases do not meet"),
        (7, "bellkeeper", f"tp @e[tag=av8_bellkeeper,limit=1] {east[0]} {east[1]} {east[2]} 180 0", "looks back at the drummer"),
        (10, "drummer", f"tp @e[tag=av8_drummer,limit=1] {west[0]} {west[1]} {west[2]} 45 0", "waits and watches the reply"),
        (14, "bellkeeper", f"setblock {x+1} {props_y} {z+5} sea_lantern", "sets the first shared beat"),
        (16, "drummer", f"setblock {x+2} {props_y} {z+5} sea_lantern", "answers on time"),
        (18, "bellkeeper", f"setblock {x+3} {props_y} {z+5} sea_lantern", "keeps the pattern"),
        (20, "drummer", f"setblock {x+4} {props_y} {z+5} sea_lantern", "matches the response"),
        (22, "bellkeeper", f"setblock {x+5} {props_y} {z+5} sea_lantern", "completes the next beat"),
        (24, "drummer", f"setblock {x+6} {props_y} {z+5} sea_lantern", "finishes the visible path"),
        (26, "both", f"tp @e[tag=av8_drummer,limit=1] {west[0]} {west[1]} {west[2]} 0 0", "turns toward the shared result"),
        (26.1, "both", f"tp @e[tag=av8_bellkeeper,limit=1] {east[0]} {east[1]} {east[2]} 180 0", "shares the reaction"),
    ]

    def play_action(play, clock):
        for index, (target, actor, command, action) in enumerate(cues, 1):
            play(target)
            marker = f"av8-exchange-cue-{index:02d}-confirmed"
            offset = shoot.server_log.stat().st_size
            shoot.send(command, f"say {marker}")
            shoot.wait(shoot.server_log, re.escape(marker), shoot.server, 5, offset)
            with shoot.server_log.open(errors="replace") as log:
                log.seek(offset)
                output = log.read()
            if re.search(r"not loaded|outside of the world|Unknown or incomplete|Test failed|No entity was found",
                         output, re.IGNORECASE):
                raise RuntimeError(f"Cue {index} failed in the server log: {output[-1000:]}")
            shoot.events.append({
                "clip": "exchange.mp4", "actor": actor, "action": action,
                "target_s": target, "server_marker_s": round(clock(), 3),
                "server_marker": marker, "command": command,
            })

    shoot.clip("exchange", camera, action=play_action, settle=1)
    source_path = Path(__file__).resolve()
    source_sha = hashlib.sha256(source_path.read_bytes()).hexdigest()
    support_paths = [source_path.with_name(name) for name in
                     ("record_village.py", "chicken_ca.py", "disk_job.py", "stage_client.py")]
    source_bundle = shoot.root / "source"
    source_bundle.mkdir()
    shutil.copy2(source_path, source_bundle / source_path.name)
    for support_path in support_paths:
        shutil.copy2(support_path, source_bundle / support_path.name)
    (shoot.root / "scene-source.json").write_text(json.dumps({
        "scene": "The Festival That Finds Its Beat · two-actor rehearsal",
        "world_seed": shoot.args.seed,
        "fresh_world_per_take": True,
        "clock": "clip-local seconds from FFmpeg first-progress report",
        "runner_source": f"source/{source_path.name}",
        "runner_source_sha256": source_sha,
        "support_sources": [
            {"path": f"source/{path.name}", "sha256": hashlib.sha256(path.read_bytes()).hexdigest()}
            for path in support_paths
        ],
        "actors": [
            {"id": "drummer", "entity_tag": "av8_drummer", "world_position": west},
            {"id": "bellkeeper", "entity_tag": "av8_bellkeeper", "world_position": east},
        ],
        "camera_keyframes": camera,
        "cues": shoot.events,
        "status": "real game capture; rehearsal has no soundtrack or final film assessment",
    }, indent=2) + "\n")
    shoot.write_timing()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--client", type=Path, required=True)
    parser.add_argument("--server", type=Path)
    parser.add_argument("--take", type=Path, required=True)
    parser.add_argument("--seed", default="20261202")
    parser.add_argument("--port", type=int, default=25589)
    parser.add_argument("--render-distance", type=int, default=10)
    parser.add_argument("--size", nargs=2, type=int, default=(720, 1280))
    parser.add_argument("--fps", type=int, default=30)
    parser.add_argument("--gamma", type=float, default=0.8)
    parser.add_argument("--zink", action="store_true")
    parser.add_argument("--software-gl", action="store_true")
    args = parser.parse_args()
    args.server = args.server or args.client / "server.jar"
    args.gamma = min(1.0, max(0.0, args.gamma))
    args.origin = (0, 80, 0)
    args.biome = None
    args.structure = "minecraft:village_plains"
    args.camera_plan = {}
    args.profile = None
    args.launcher = None
    args.shader = None
    args.late_step = 10400
    args.highway_offset = (85, 16)
    args.board_offset = (-20, -13)
    args.board_raise = 3
    args.take = args.take.resolve()
    args.take.parent.mkdir(parents=True, exist_ok=True)
    with disk_job(args.take, "minecraft-exchange-capture", 2 * 1024**3), ExitStack() as stack:
        shoot = Shoot(args, stack)
        shoot.start()
        exchange(shoot)
    print(f"Captured fresh-world exchange at {args.take}", flush=True)


if __name__ == "__main__":
    main()
