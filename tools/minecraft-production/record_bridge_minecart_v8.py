#!/usr/bin/env python3
"""PRIVATE SOURCE CANDIDATE v8: bridge rescue with explicit actor tagging and native rail-cart crossing.

This copy is private and requires manager exact-source review and fresh
resource/disk admission before any execution. Actor identity is assigned after
spawn through a position-bounded type selector, then checked before teleport.
"""

import argparse
from contextlib import ExitStack
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import time

from disk_job import disk_job
from record_village import Shoot, keyframes


def marker(shoot, clip, target_s, actor, command, action, clock, index):
    shoot.server_log.stat()
    offset = shoot.server_log.stat().st_size
    tag = f"av8-bridge-{clip}-{index:02d}-confirmed"
    commands = list(command) if isinstance(command, (tuple, list)) else [command]
    shoot.send(*commands, f"say {tag}")
    shoot.wait(shoot.server_log, re.escape(tag), shoot.server, 8, offset)
    with shoot.server_log.open(errors="replace") as log:
        log.seek(offset)
        output = log.read()
    if re.search(r"not loaded|outside of the world|Unknown or incomplete|Test failed|No entity (?:was )?found",
                 output, re.IGNORECASE):
        raise RuntimeError(f"Bridge cue {index} failed: {output[-1000:]}")
    shoot.events.append({"clip": clip + ".mp4", "actor": actor, "action": action,
                         "target_s": target_s, "server_marker_s": round(clock(), 3),
                         "server_marker": tag, "command": command})


def sample_cart(shoot, target_s, clock, index):
    """Retain an authoritative server position sample for future motion review."""
    shoot.server_log.stat()
    offset = shoot.server_log.stat().st_size
    tag = f"av8-bridge-cart-position-{index:02d}"
    command = "data get entity @e[tag=av8_cart,limit=1] Pos"
    shoot.send(command, f"say {tag}")
    shoot.wait(shoot.server_log, re.escape(tag), shoot.server, 8, offset)
    with shoot.server_log.open(errors="replace") as log:
        log.seek(offset)
        output = log.read()
    match = re.search(
        r"following entity data:\s*\[\s*(-?[0-9.eE+]+)[dD]?\s*,\s*"
        r"(-?[0-9.eE+]+)[dD]?\s*,\s*(-?[0-9.eE+]+)[dD]?\s*\]",
        output, re.IGNORECASE)
    if not match or re.search(r"No entity (?:was )?found|Unknown or incomplete|Test failed",
                              output, re.IGNORECASE):
        raise RuntimeError(f"Minecart position sample {index} failed: {output[-1000:]}")
    position = tuple(float(component) for component in match.groups())
    shoot.events.append({"clip": "05-crossing.mp4", "actor": "av8_cart",
                         "action": "authoritative server position sample",
                         "target_s": target_s, "server_marker_s": round(clock(), 3),
                         "server_marker": tag, "command": command,
                         "position": position})
    return position


def action_track(shoot, clip, cues):
    def run(play, clock):
        for index, (at, actor, command, label) in enumerate(cues, 1):
            play(at)
            marker(shoot, clip, at, actor, command, label, clock, index)
    return run


def spawn_tagged(shoot, entity_type, tag, position, summon_data, yaw):
    """Spawn one actor, assign identity at its exact location, then verify it."""
    x, y, z = position
    shoot.batch([f"summon {entity_type} {x} {y} {z} {summon_data}"])
    shoot.batch([
        f"execute positioned {x} {y} {z} run tag "
        f"@e[type={entity_type},sort=nearest,limit=1,distance=..1] add {tag}"
    ])
    shoot.check(f"execute if entity @e[tag={tag},limit=1]", r"Test passed")
    shoot.batch([f"tp @e[tag={tag},limit=1] {x} {y} {z} {yaw} 0"])


def stage(shoot):
    village_x, village_z = shoot.anchor
    x, z = village_x + 200, village_z + 200
    stage_y = shoot.surface(x + 2, z + 10) + 1
    selected = set(shoot.args.shot or [
        "01-gap-wide", "02-west-signal", "03-east-answer", "04-path-reveal", "05-crossing", "06-together"
    ])
    full_sequence = selected == {
        "01-gap-wide", "02-west-signal", "03-east-answer", "04-path-reveal", "05-crossing", "06-together"
    }
    # A selected-shot replay begins from its documented continuity state. The
    # complete sequence below instead builds and crosses the bridge on camera.
    pickup_crossing = "05-crossing" in selected and "04-path-reveal" not in selected
    pickup_ending = "06-together" in selected and "05-crossing" not in selected
    west = (x + 0.5, stage_y, z + 5.5)
    east = (x + 4.5, stage_y, z + 13.5)
    arrival_z_offset = shoot.args.arrival_z_offset
    if pickup_ending and not 5.0 <= arrival_z_offset <= 6.0:
        raise ValueError("--arrival-z-offset must seed the stopped-cart replay on near-bank rails z+5..z+6")
    cart_z = z + (arrival_z_offset if pickup_ending else 14.5)
    traveler = (x + 2.5, stage_y, cart_z)
    cart = (x + 2.5, stage_y, cart_z)
    shoot.batch([
        "weather clear", "time set 1000",
        f"fill {x-7} {stage_y} {z+2} {x+5} {stage_y+8} {z+17} air",
        # A river runs across the bridge route; the three widths give it uneven banks,
        # so the scene reads as a crossing rather than a rectangular basin.
        f"fill {x-7} {stage_y-3} {z+8} {x-4} {stage_y-2} {z+9} water",
        f"fill {x-3} {stage_y-3} {z+7} {x+2} {stage_y-2} {z+11} water",
        f"fill {x+3} {stage_y-3} {z+8} {x+5} {stage_y-2} {z+10} water",
        f"fill {x-7} {stage_y-4} {z+8} {x-4} {stage_y-4} {z+9} stone",
        f"fill {x-3} {stage_y-4} {z+7} {x+2} {stage_y-4} {z+11} stone",
        f"fill {x+3} {stage_y-4} {z+8} {x+5} {stage_y-4} {z+10} stone",
        f"fill {x-7} {stage_y-1} {z+7} {x+5} {stage_y-1} {z+11} air",
        f"fill {x+1} {stage_y-1} {z+3} {x+3} {stage_y-1} {z+6} spruce_planks",
        f"fill {x+1} {stage_y-1} {z+12} {x+3} {stage_y-1} {z+16} spruce_planks",
        f"fill {x+1} {stage_y-1} {z+7} {x+3} {stage_y-1} {z+11} air",
        # The center rail is part of the bridge route. The powered sections
        # receive a redstone-block feed beneath the deck; near-bank powered
        # rails begin unpowered so they brake the incoming cart.
        f"setblock {x+2} {stage_y} {z+5} powered_rail[shape=north_south,powered=false]",
        f"setblock {x+2} {stage_y} {z+6} powered_rail[shape=north_south,powered=false]",
        f"setblock {x+2} {stage_y} {z+12} rail[shape=north_south]",
        f"setblock {x+2} {stage_y-1} {z+13} redstone_block",
        f"setblock {x+2} {stage_y} {z+13} powered_rail[shape=north_south,powered=true]",
        f"setblock {x+2} {stage_y} {z+14} rail[shape=north_south]",
        f"setblock {x+2} {stage_y} {z+15} rail[shape=north_south]",
        f"setblock {x+2} {stage_y} {z+4} stone_bricks",
        f"fill {x+1} {stage_y-2} {z+8} {x+1} {stage_y-2} {z+8} spruce_log[axis=y]",
        f"fill {x+3} {stage_y-2} {z+10} {x+3} {stage_y-2} {z+10} spruce_log[axis=y]",
    ])
    # v7 summoned all entities with Tags in NBT, then immediately selected each
    # by tag in one command batch. In take-13, the Toolsmith summon was logged,
    # but the first tagged teleport returned no entity; v6's same NBT/tag pair
    # did work. Assign tags explicitly in isolated round trips so creation,
    # identity assignment and existence checks are separately fail-closed.
    spawn_tagged(shoot, "minecraft:villager", "av8_west", west,
                 '{NoAI:1b,Invulnerable:1b,VillagerData:{profession:"minecraft:toolsmith",type:"minecraft:plains",level:1}}', 0)
    spawn_tagged(shoot, "minecraft:villager", "av8_east", east,
                 '{NoAI:1b,Invulnerable:1b,VillagerData:{profession:"minecraft:fletcher",type:"minecraft:plains",level:1}}', 180)
    spawn_tagged(shoot, "minecraft:villager", "av8_traveler", traveler,
                 '{NoAI:1b,Invulnerable:1b,VillagerData:{profession:"minecraft:farmer",type:"minecraft:plains",level:1}}', 0)
    spawn_tagged(shoot, "minecraft:minecart", "av8_cart", cart,
                 '{Invulnerable:1b}', 0)
    if not full_sequence and (pickup_crossing or pickup_ending):
        # Standalone S05/S06 replay starts from the state reached before that
        # shot in a full run. This setup is outside the recorded clip.
        shoot.batch([
            *(f"fill {x+1} {stage_y-1} {z+step} {x+3} {stage_y-1} {z+step} spruce_planks" for step in range(7, 12)),
            *(f"setblock {x+2} {stage_y} {z+step} "
              f"{'powered_rail[shape=north_south,powered=true]' if step == 10 else 'rail[shape=north_south]'}"
              for step in range(7, 12)),
            f"setblock {x+2} {stage_y-1} {z+10} redstone_block",
        ])
    for tag in ("av8_west", "av8_east", "av8_traveler", "av8_cart"):
        shoot.check(f"execute if entity @e[tag={tag},limit=1]", r"Test passed")
    if pickup_ending:
        shoot.batch([
            "ride @e[tag=av8_traveler,limit=1] mount @e[type=minecraft:minecart,tag=av8_cart,limit=1]"
        ])
    shoot.batch([
        "item replace entity @e[tag=av8_west,limit=1] weapon.mainhand with spruce_planks",
        "item replace entity @e[tag=av8_east,limit=1] weapon.mainhand with spruce_planks",
    ])
    shoot.events = []
    cart_motion = {"spawn_position": cart, "arrival_position": cart if pickup_ending else None,
                   "selected_ending_replay": pickup_ending, "arrival_z_offset": arrival_z_offset}
    wide = keyframes(5.5, ((x-7, stage_y+4, z-1), (x+2, stage_y+1.2, z+9)),
                     ((x-5, stage_y+3.3, z+1), (x+2, stage_y+1.2, z+9)))
    west_close = keyframes(4.2, ((x-3, stage_y+3.5, z+2), (x+0.5, stage_y+1.7, z+5.5)),
                            ((x-3, stage_y+3.5, z+2), (x+0.5, stage_y+1.7, z+5.5)))
    # Hold the east response from the same negative-X bank side as the opening,
    # construction, crossing, and ending shots; this avoids an unmotivated axis flip.
    east_close = keyframes(5.6, ((x-3, stage_y+3.5, z+11), (x+4.5, stage_y+1.7, z+13.5)),
                            ((x-3, stage_y+3.5, z+11), (x+4.5, stage_y+1.7, z+13.5)))
    # Hold the exact S05 start camera transform so the construction-to-crossing
    # cut preserves camera position, axis, and bank landmarks.
    construction = keyframes(8.2,
                             ((x-5, stage_y+2.7, z+15), (x+2.5, stage_y+1, z+9)),
                             ((x-5, stage_y+2.7, z+15), (x+2.5, stage_y+1, z+9)))
    tracking = keyframes(6.2,
                         ((x-5, stage_y+2.7, z+15), (x+2.5, stage_y+1, z+9)),
                         ((x-4, stage_y+2.4, z+9), (x+2.5, stage_y+1, z+8)),
                         ((x-5, stage_y+2.7, z+3), (x+2.5, stage_y+1, z+4)))
    ending = keyframes(4.5, ((x-4, stage_y+2.7, z+2), (x+2.5, stage_y+1.1, z+9.5)),
                       ((x-4, stage_y+2.7, z+2), (x+2.5, stage_y+1.1, z+9.5)))

    if "01-gap-wide" in selected:
        shoot.clip("01-gap-wide", wide, settle=0.8)
    if "02-west-signal" in selected:
        shoot.clip("02-west-signal", west_close, action_track(shoot, "02-west-signal", [
            (1, "west_builder", f"tp @e[tag=av8_west,limit=1] {west[0]} {west[1]} {west[2]} 180 0", "turns toward the missing crossing"),
            (2, "west_builder", f"setblock {x} {stage_y} {z+6} lantern", "places a signal lantern on the near bank"),
        ]), settle=0.8)
    if "03-east-answer" in selected:
        shoot.clip("03-east-answer", east_close, action_track(shoot, "03-east-answer", [
            (1, "east_builder", f"tp @e[tag=av8_east,limit=1] {east[0]} {east[1]} {east[2]} 0 0", "looks across to the west builder"),
            (2, "east_builder", f"setblock {x+4} {stage_y} {z+12} lantern", "answers with a signal lantern on the far bank"),
        ]), settle=0.8)
    path_cues = []
    for offset, (at, owner, zstep) in enumerate([
        (1, "west_builder", 7), (2.5, "east_builder", 8),
        (4, "west_builder", 9), (5.5, "east_builder", 10),
        (7, "both", 11),
    ], 3):
        actor = "av8_west" if owner == "west_builder" else "av8_east"
        track_block = ("powered_rail[shape=north_south,powered=true]" if zstep == 10
                       else "rail[shape=north_south]")
        center_track = (
            *((f"setblock {x+2} {stage_y-1} {z+zstep} redstone_block",) if zstep == 10 else ()),
            f"setblock {x+2} {stage_y} {z+zstep} {track_block}",
        )
        if owner == "both":
            command = (
                f"tp @e[tag=av8_west,limit=1] {x+1.5} {stage_y} {z+8} 270 0",
                f"tp @e[tag=av8_east,limit=1] {x+3.5} {stage_y} {z+10} 90 0",
                *(f"setblock {x+lane} {stage_y-1} {z+zstep} spruce_planks" for lane in (1, 2, 3)),
                *center_track,
            )
        else:
            safe_z = z+6 if owner == "west_builder" and zstep == 7 else z+7 if owner == "west_builder" else z+12 if zstep == 11 else z+11
            actor_x = x+1.5 if owner == "west_builder" else x+3.5
            command = (
                f"tp @e[tag={actor},limit=1] {actor_x} {stage_y} {safe_z} "
                f"{270 if owner == 'west_builder' else 90} 0",
                *(f"setblock {x+lane} {stage_y-1} {z+zstep} spruce_planks" for lane in (1, 2, 3)),
                *center_track,
            )
        path_cues.append((at, owner, command,
                          f"lays shared three-plank bridge row {offset-2} and its center rail"))
    if "04-path-reveal" in selected:
        shoot.clip("04-path-reveal", construction, action_track(shoot, "04-path-reveal", path_cues), settle=0.8)

    def cross(play, clock):
        # A mounted villager rides the native powered-rail track. Position
        # samples come from server entity data; any stuck/derailed/overshot cart
        # fails this diagnostic instead of silently producing a crossing claim.
        play(0.25)
        marker(shoot, "05-crossing", 0.25, "traveler",
               "ride @e[tag=av8_traveler,limit=1] mount @e[type=minecraft:minecart,tag=av8_cart,limit=1]",
               "traveler mounts the waiting cart at the far bank", clock, 8)
        start_position = sample_cart(shoot, 0.45, clock, 1)

        play(0.8)
        marker(shoot, "05-crossing", 0.8, "west_builder",
               (f"setblock {x+2} {stage_y-1} {z+14} redstone_block",
                f"setblock {x+2} {stage_y} {z+14} powered_rail[shape=north_south,powered=true]"),
               "powers the starting rail after the passenger is ready", clock, 9)

        positions = []
        for index, target in enumerate((1.2, 1.9, 2.6, 3.3, 4.0, 4.7, 5.4, 5.95), 2):
            play(target)
            positions.append(sample_cart(shoot, target, clock, index))
        start_x, start_y, start_z = start_position
        final_x, final_y, final_z = positions[-1]
        last_step = abs(positions[-1][2] - positions[-2][2])
        travel = start_z - final_z
        if (abs(start_x - cart[0]) > 0.75 or abs(start_y - stage_y) > 0.5
                or abs(final_x - cart[0]) > 0.75 or abs(final_y - stage_y) > 0.5
                or not (z + 5.0 <= final_z <= z + 6.0) or travel < 7.0 or last_step > 0.25):
            raise RuntimeError(
                f"Minecart failed the near-bank stop gate: final_pos={positions[-1]}, "
                f"expected_x={cart[0]}, z_range=[{z+5.0},{z+6.0}], "
                f"start_pos={start_position}, travel={travel:.3f}, last_step={last_step:.3f}"
            )
        cart_motion["arrival_position"] = positions[-1]
        cart_motion["position_samples"] = [start_position, *positions]
        cart_motion["arrival_z_offset"] = final_z - z
    if "05-crossing" in selected:
        shoot.clip("05-crossing", tracking, cross, settle=0.8)
    if "06-together" in selected:
        shoot.clip("06-together", ending, action_track(shoot, "06-together", [
            (0.45, "traveler", "ride @e[tag=av8_traveler,limit=1] dismount",
             "traveler dismounts after the cart reaches the near-bank brake section"),
            (0.9, "west_builder", f"setblock {x+2} {stage_y} {z+5} lantern", "places a lantern beside the arriving traveler"),
            (1.7, "traveler", "tp @e[tag=av8_traveler,limit=1] ~ ~ ~ 90 0", "turns in place toward the near-bank builder"),
            (2.5, "west_builder", "tp @e[tag=av8_west,limit=1] ~ ~ ~ 270 0", "turns in place to answer the traveler"),
            (3.3, "east_builder", "tp @e[tag=av8_east,limit=1] ~ ~ ~ 135 0", "turns in place toward the arriving traveler across the bridge"),
        ]), settle=0.8)

    source_path = Path(__file__).resolve()
    source_sha = hashlib.sha256(source_path.read_bytes()).hexdigest()
    supports = [source_path.with_name(n) for n in ("record_village.py", "chicken_ca.py", "disk_job.py", "stage_client.py")]
    bundle = shoot.root / "source"
    bundle.mkdir()
    for path in [source_path, *supports]:
        shutil.copy2(path, bundle / path.name)
    (shoot.root / "scene-source.json").write_text(json.dumps({
        "scene": "The Signal Before Morning · bridge rescue pickup",
        "world_seed": shoot.args.seed,
        "setting": "Fresh plains world with generated surroundings, an irregular river channel, three-wide timber approaches, and a center gap filled row-by-row with a center minecart rail",
        "crossing_mechanism": {
            "type": "native minecart on north_south rail",
            "traveler_walks": False,
            "far_start_z": z + 14.5,
            "near_bank_brake_rails_z": [z + 6, z + 5],
            "near_bank_bumper_z": z + 4,
            "powered_sections_z": [z + 13, z + 10],
            "release_cue": "S05 passenger mounts, then the starting powered rail is activated",
            "teleport_position_updates": 0,
            "validation": "server Pos samples at nine timepoints; diagnostic fails if start/final leave rail height/centerline, travel is under 7 blocks, final position is outside z+5..z+6, or last 0.55s displacement exceeds 0.25 blocks"
        },
        "minecart_state": {
            **cart_motion,
            "selected_replay_parameter": "--arrival-z-offset",
            "fresh_producer_replay_requires_prior_server_endpoint": True
        },
        "fresh_world_per_take": True,
        "world_anchor": {"x": village_x, "z": village_z},
        "stage_origin": {"x": x, "y": stage_y, "z": z},
        "selected_shots": sorted(selected),
        "clock": "clip-local seconds from FFmpeg first-progress report; each shot has its own clock",
        "runner_source": f"source/{source_path.name}", "runner_source_sha256": source_sha,
        "support_sources": [{"path":f"source/{p.name}","sha256":hashlib.sha256(p.read_bytes()).hexdigest()} for p in supports],
        "actors": [
            {"id":"west_builder","entity_tag":"av8_west","position":west},
            {"id":"east_builder","entity_tag":"av8_east","position":east},
            {"id":"traveler","entity_tag":"av8_traveler","position":traveler},
            {"id":"minecart","entity_tag":"av8_cart","position":cart},
        ],
        "camera_keyframes": {shot["clip"]:shot["keyframes"] for shot in shoot.shots},
        "cues":shoot.events,
        "status":"capture candidate only; normal-speed motion, stop, rider continuity and readability require review",
        "permitted_use":"local-research-only"
    }, indent=2)+"\n")
    shoot.write_timing()


def capture(args):
    args.server = args.server or args.client / "server.jar"
    args.gamma = 1.0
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
    with ExitStack() as stack:
        shoot = Shoot(args, stack)
        shoot.start()
        stage(shoot)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--client", type=Path, required=True)
    parser.add_argument("--server", type=Path)
    parser.add_argument("--take", type=Path, required=True)
    parser.add_argument("--seed", default="20261202")
    parser.add_argument("--port", type=int, default=25590)
    parser.add_argument("--render-distance", type=int, default=10)
    parser.add_argument("--size", nargs=2, type=int, default=(720,1280))
    parser.add_argument("--fps", type=int, default=30)
    parser.add_argument("--arrival-z-offset", type=float, default=5.5,
                        help="S06 fresh-world replay start relative to the chosen anchor; set from the prior S05 server endpoint")
    parser.add_argument("--shot", action="append", choices=[
        "01-gap-wide", "02-west-signal", "03-east-answer", "04-path-reveal", "05-crossing", "06-together"
    ], help="Capture one or more selected shots in a fresh world; defaults to the full sequence")
    parser.add_argument("--zink", action="store_true")
    parser.add_argument("--software-gl", action="store_true")
    parser.add_argument("--await-admission", action="store_true",
                        help="print PID/start identity and wait for a pre-granted disk lease without writing capture output")
    parser.add_argument("--admission-timeout-seconds", type=int, default=3600,
                        help="maximum no-write wait for the disk lease (default: 3600)")
    parser.add_argument("--lease-file", type=Path, default=Path("/tmp/av8-minecart-v7-disk.lease"))
    args = parser.parse_args()
    args.server = args.server or args.client / "server.jar"
    args.gamma = 1.0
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
    if args.await_admission:
        stat = Path("/proc/self/stat").read_text().rsplit(")", 1)[1].split()[19]
        print(json.dumps({"pid":os.getpid(),"process_start":stat,"lease_file":str(args.lease_file),"take":str(args.take)}),flush=True)
        if args.admission_timeout_seconds <= 0:
            raise ValueError("Admission timeout must be positive")
        deadline = time.monotonic() + args.admission_timeout_seconds
        while not args.lease_file.exists() and time.monotonic() < deadline:
            time.sleep(0.5)
        if not args.lease_file.exists():
            raise TimeoutError(f"Disk admission did not arrive within {args.admission_timeout_seconds}s; no output was written")
    if args.await_admission:
        try:
            args.take.parent.mkdir(parents=True, exist_ok=True)
            with ExitStack() as stack:
                shoot = Shoot(args, stack)
                shoot.start()
                stage(shoot)
        finally:
            subprocess.run(["vrooli", "capacity", "disk-complete", "--lease-file", str(args.lease_file),
                            "--cleanup-verified"], check=True)
    elif args.lease_file.exists():
        args.take.parent.mkdir(parents=True, exist_ok=True)
        with ExitStack() as stack:
            shoot = Shoot(args, stack)
            shoot.start()
            stage(shoot)
    else:
        with disk_job(args.take, "minecraft-bridge-capture", 2*1024**3), ExitStack() as stack:
            args.take.parent.mkdir(parents=True, exist_ok=True)
            shoot = Shoot(args, stack)
            shoot.start()
            stage(shoot)
    print(f"Captured fresh-world bridge pickup at {args.take}", flush=True)


if __name__ == "__main__":
    main()
