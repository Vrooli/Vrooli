#!/usr/bin/env python3
"""Stage and record a village film in an isolated Minecraft Java 26.3 world."""

import argparse
from collections import defaultdict
from contextlib import ExitStack
from hashlib import file_digest
import json
import math
import os
from pathlib import Path
import re
import shutil
import signal
import subprocess
import time

from chicken_ca import DARK, LIGHT, steps
from disk_job import disk_job

CAM = "ProductionCam"
ACTOR = "@e[type=minecraft:chicken,tag=ca_actor,limit=1]"
SPECTATOR_EYE_HEIGHT = 1.62
WITNESS = "@e[type=minecraft:villager,tag=ca_witness,limit=1]"
SCENES = (
    ("hook", 0.25, ("01-hook",)),
    ("village", 9, ("02-village",)),
    ("white", 19, ("03-white-right",)),
    ("loop", 28, ("04-loop-steps-2-4",)),
    ("black", 38, ("05-black-left-step-5",)),
    ("mess", 46, ("06-timelapse-steps-6-159",)),
    ("reveal", 55, ("07a-highway-board", "07b-highway-cycle", "07c-highway-repeat")),
    ("close", 65, ("08-villager-reaction", "09-chicken-reaction")),
)
SERVER_SHA1 = "33680f5f2ac32864d6d7cf5e56a705fdb3e05f4c"


def pose(eye, subject):
    dx, dy, dz = (b - a for a, b in zip(eye, subject))
    return (eye[0], eye[1] - SPECTATOR_EYE_HEIGHT, eye[2], math.degrees(math.atan2(-dx, dz)),
            -math.degrees(math.atan2(dy, math.hypot(dx, dz))))


def camera_path(keyframes, t):
    """Interpolate timestamped eye and aim points with time-aware cubic Hermite."""
    for index, (end, right) in enumerate(keyframes[1:], 1):
        if t > end:
            continue
        start, left = keyframes[index - 1]
        prev_time, prev = keyframes[max(0, index - 2)]
        next_time, following = keyframes[min(index + 1, len(keyframes) - 1)]
        span = end - start
        u = max(0, (t - start) / span)
        values = []
        for a, b, p, n in zip(left, right, prev, following):
            m0 = (b - p) * span / (end - prev_time) if index > 1 else 0
            m1 = (n - a) * span / (next_time - start) if index + 1 < len(keyframes) else 0
            values.append((2*u**3 - 3*u**2 + 1)*a + (u**3 - 2*u**2 + u)*m0
                          + (-2*u**3 + 3*u**2)*b + (u**3 - u**2)*m1)
        return pose(values[:3], values[3:])
    return pose(keyframes[-1][1][:3], keyframes[-1][1][3:])


def snapshot(moves, count):
    dark = set()
    for cell, _, _, _ in moves[:count]:
        dark.symmetric_difference_update((cell,))
    return dark


def spans(cells):
    rows = defaultdict(list)
    for x, z in cells:
        rows[z].append(x)
    for z, row in sorted(rows.items()):
        start = end = min(row)
        for x in sorted(row)[1:]:
            if x != end + 1:
                yield start, end, z
                start = x
            end = x
        yield start, end, z


class Shoot:
    def __init__(self, args, stack):
        self.args = args
        self.stack = stack
        self.root = args.take
        self.game = self.root / "client"
        self.world = self.root / "server"
        self.events = []
        self.shots = []
        self.batch_id = 0
        self.root.mkdir()
        self.world.mkdir()
        self.game.mkdir()

    def spawn(self, argv, name, **kwargs):
        log = self.root / (name + ".log")
        with log.open("w") as output:
            proc = subprocess.Popen(argv, stdout=output, stderr=subprocess.STDOUT, **kwargs)
        self.stack.callback(self.stop, proc)
        return proc, log

    @staticmethod
    def stop(proc):
        if proc.poll() is not None:
            return
        try:
            if proc.stdin:
                proc.stdin.write("stop\n")
                proc.stdin.flush()
            else:
                proc.send_signal(signal.SIGINT)
            proc.wait(timeout=12)
        except (BrokenPipeError, subprocess.TimeoutExpired):
            proc.kill()
            proc.wait()

    @staticmethod
    def wait(log, pattern, proc, seconds=90, offset=0):
        deadline = time.monotonic() + seconds
        with log.open(errors="replace") as stream:
            stream.seek(offset)
            while time.monotonic() < deadline:
                line = stream.readline()
                while line:
                    match = re.search(pattern, line)
                    if match:
                        return match
                    line = stream.readline()
                if proc.poll() is not None:
                    break
                time.sleep(.025)
        raise RuntimeError(f"Missing {pattern!r} in {log}. Process status: {proc.poll()}")

    def send(self, *lines):
        self.server.stdin.write("\n".join(lines) + "\n")
        self.server.stdin.flush()

    def check(self, line, expected, seconds=10):
        offset = self.server_log.stat().st_size
        self.send(line)
        return self.wait(self.server_log, expected, self.server, seconds, offset)

    def batch(self, lines, allowed_failures=0):
        self.batch_id += 1
        tag = f"capture-batch-{self.batch_id}-done"
        offset = self.server_log.stat().st_size
        self.send(*lines, "say " + tag)
        self.wait(self.server_log, tag, self.server, 90, offset)
        with self.server_log.open() as log:
            log.seek(offset)
            failures = [line.strip() for line in log if
                        re.search(r"not loaded|outside of the world|Unknown or incomplete|Test failed|No entity was found",
                                  line, re.IGNORECASE)]
        if len(failures) > allowed_failures:
            raise RuntimeError(f"World command batch {self.batch_id}: {failures[:5]}")

    def start(self):
        a = self.args
        (self.world / "eula.txt").write_text("eula=true\n")
        (self.world / "server.properties").write_text(
            f"server-ip=127.0.0.1\nserver-port={a.port}\nonline-mode=false\n"
            f"level-seed={a.seed}\ngamemode=spectator\nforce-gamemode=true\n"
            f"view-distance={a.render_distance}\nsimulation-distance=5\n"
            "spawn-protection=0\nwhite-list=false\nenforce-secure-profile=false\nbroadcast-console-to-ops=false\n")
        java = str(a.client / "jre/bin/java")
        self.server, self.server_log = self.spawn(
            [java, "-Xmx3G", "-XX:ActiveProcessorCount=6", "-jar", str(a.server), "nogui"],
            "server", cwd=self.world, stdin=subprocess.PIPE, text=True)
        self.wait(self.server_log, r"Done \(", self.server)
        self.send("gamerule minecraft:advance_time false", "gamerule minecraft:advance_weather false",
                  "gamerule minecraft:spawn_mobs false", "weather clear", "time set 1200")

        ox, oy, oz = a.origin
        located = {}
        for kind, target in (("biome", a.biome), ("structure", a.structure)):
            if target:
                match = self.check(f"execute positioned {ox} {oy} {oz} run locate {kind} {target}",
                                   r"The nearest .*? is at \[(-?\d+), (~|-?\d+), (-?\d+)\]", 90)
                x, y, z = match.groups()
                located[kind] = {"id": target, "xz": [int(x), int(z)],
                                 "y": None if y == "~" else int(y)}
        selected = located.get("structure") or located.get("biome")
        self.anchor = tuple(selected["xz"]) if selected else (ox, oz)
        x, z = self.anchor
        (self.root / "location.json").write_text(json.dumps(
            {"seed": a.seed, "origin": a.origin, "located": located, "anchor": self.anchor},
            indent=2) + "\n")
        self.send(f"setworldspawn {x} 100 {z}")
        width, height = a.size
        options = {"overrideWidth": width, "overrideHeight": height, "fullscreen": "false",
                   "enableVsync": "false", "renderDistance": a.render_distance,
                   "simulationDistance": 5, "maxFps": a.fps, "renderClouds": '"false"',
                   "fov": -0.5, "entityShadows": "true", "bobView": "false",
                   "gamma": getattr(a, "gamma", 0.55), "tutorialStep": "none"}
        if a.profile:
            for name in ("mods", "config", "shaderpacks", "resourcepacks", "options.txt"):
                source = a.profile / name
                if source.is_dir():
                    shutil.copytree(source, self.game / name)
                elif source.is_file():
                    shutil.copy2(source, self.game / name)
        if a.shader:
            if not (self.game / "shaderpacks" / a.shader).exists():
                raise ValueError("Shader pack is missing from the supplied profile")
            config = self.game / "config/iris.properties"
            config.parent.mkdir(exist_ok=True)
            previous = config.read_text().splitlines() if config.exists() else []
            settings = [line for line in previous if line.split("=", 1)[0] not in
                        ("enableShaders", "shaderPack")]
            config.write_text("\n".join([*settings, "enableShaders=true", f"shaderPack={a.shader}"]) + "\n")
        options_file = self.game / "options.txt"
        existing = options_file.read_text().splitlines() if options_file.exists() else []
        options_file.write_text("\n".join(
            [line for line in existing if line.split(":", 1)[0] not in options]
            + [f"{key}:{value}" for key, value in options.items()]) + "\n")
        display = self.root / "display"
        with display.open("w") as fd:
            xserver, _ = self.spawn(
                ["Xvfb", "-displayfd", str(fd.fileno()), "-screen", "0",
                 f"{width}x{height}x24", "-nolisten", "tcp", "-noreset"], "xvfb",
                pass_fds=(fd.fileno(),))
        number = self.wait(display, r"\d+", xserver, 10)[0]
        self.env = {**os.environ, "DISPLAY": ":" + number, "SDL_VIDEODRIVER": "x11"}
        if a.software_gl:
            self.env["LIBGL_ALWAYS_SOFTWARE"] = "1"
        if a.zink:
            self.env.update(MESA_LOADER_DRIVER_OVERRIDE="zink", LIBGL_KOPPER_DRI2="1",
                            __GLX_VENDOR_LIBRARY_NAME="mesa")
            self.env.pop("LIBGL_ALWAYS_SOFTWARE", None)
        if shutil.which("glxinfo"):
            with (self.root / "graphics.log").open("w") as log:
                for key in ("MESA_LOADER_DRIVER_OVERRIDE", "LIBGL_KOPPER_DRI2",
                            "__GLX_VENDOR_LIBRARY_NAME", "LIBGL_ALWAYS_SOFTWARE"):
                    print(f"{key}={self.env.get(key, '')}", file=log, flush=True)
                subprocess.run(["glxinfo", "-B"], stdout=log, stderr=subprocess.STDOUT,
                               env=self.env, timeout=15, check=False)
        launcher = json.loads(a.launcher.read_text()) if a.launcher else {
            "classpath": (a.client / "classpath").read_text().strip(),
            "main_class": "net.minecraft.client.main.Main",
        }
        self.client, self.client_log = self.spawn(
            [java, "-Xmx3G", "-XX:ActiveProcessorCount=8", "--enable-native-access=ALL-UNNAMED",
             "--add-exports", "java.base/jdk.internal.misc=ALL-UNNAMED",
             f"-Dorg.lwjgl.system.SharedLibraryExtractPath={self.game / 'natives'}",
             *launcher.get("jvm_args", []), "-cp", launcher["classpath"], launcher["main_class"],
             "--username", CAM, "--version", "26.3", "--gameDir", str(self.game),
             "--assetsDir", str(a.client / "assets"), "--assetIndex", "34",
             "--uuid", "a823a5d93b724bb18834cca113ec318a", "--accessToken", "0",
             "--width", str(width), "--height", str(height),
             "--quickPlayMultiplayer", f"127.0.0.1:{a.port}"], "client", cwd=self.game, env=self.env)
        self.wait(self.server_log, f"{CAM} joined the game", self.server)
        self.wait(self.client_log, r"(Loaded .* advancements|Changing view distance)",
                  self.client, 60)
        time.sleep(2)
        subprocess.run(["xdotool", "key", "F1"], env=self.env, check=True)
        if a.shader:
            self.wait(self.client_log,
                      rf"(?i)(?:Using|Loaded) shader ?pack:?\s+{re.escape(a.shader.removesuffix('.zip'))}",
                      self.client, 30)

    def teleport(self, values):
        if self.client.poll() is not None:
            raise RuntimeError(f"Camera client exited ({self.client.returncode}). See {self.client_log}")
        self.send(f"tp {CAM} " + " ".join(f"{value:.4f}" for value in values))

    def surface(self, x, z):
        self.teleport((x, 120, z, 0, 65))
        time.sleep(2)
        self.send(f"execute positioned {x} 100 {z} positioned over motion_blocking_no_leaves "
                  'run summon marker ~ ~ ~ {Tags:["height_probe"]}')
        match = self.check("data get entity @e[tag=height_probe,limit=1] Pos[1]",
                           r"following entity data: (-?[0-9.]+)d")
        self.send("kill @e[tag=height_probe]")
        return int(float(match[1]))

    def clip(self, name, keyframes, action=None, settle=1.5):
        a = self.args
        keyframes = a.camera_plan.get(name, keyframes)
        self.teleport(camera_path(keyframes, 0))
        time.sleep(settle)
        width, height = a.size
        recorder, log = self.spawn(
            ["ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "warning", "-nostats", "-progress", "pipe:1", "-probesize", "32", "-analyzeduration", "0", "-f", "x11grab",
             "-draw_mouse", "0", "-framerate", str(a.fps), "-video_size", f"{width}x{height}",
             "-i", self.env["DISPLAY"], "-c:v", "libx264", "-threads", "4", "-preset",
             "veryfast", "-tune", "zerolatency", "-crf", "17", "-pix_fmt", "yuv420p", "-movflags", "+faststart",
             str(self.root / (name + ".mp4"))], name, env=self.env)
        first = self.wait(log, r"out_time_us=([0-9]+)", recorder, 15)
        # x11grab emits its first frame when ffmpeg initializes the encoder.
        start = time.monotonic() - (int(first[1]) / 1_000_000 - 1 / a.fps)

        def play(until):
            nonlocal elapsed
            while elapsed < until:
                elapsed = time.monotonic() - start
                if recorder.poll() is not None:
                    raise RuntimeError(f"Recorder exited during {name}. See {log}")
                self.teleport(camera_path(keyframes, elapsed))
                time.sleep(min(.05, max(0, until - elapsed)))
            return round(time.monotonic() - start, 3)

        elapsed = 0
        if action:
            action(play, lambda: time.monotonic() - start)
        play(keyframes[-1][0])
        self.stop(recorder)
        path = self.root / (name + ".mp4")
        probe = json.loads(subprocess.check_output(
            ["ffprobe", "-v", "error", "-show_entries", "format=duration:stream=width,height,nb_frames",
             "-of", "json", str(path)], text=True))
        duration = float(probe["format"]["duration"])
        if duration < keyframes[-1][0] - .25 or not probe["streams"]:
            raise RuntimeError(f"Short or missing capture: {path}")
        self.shots.append({"clip": path.name, "duration": duration, "keyframes": keyframes})
        self.write_timing()

    def write_timing(self):
        available = {shot["clip"] for shot in self.shots}
        scenes = [
            {"beat": beat, "suggested_timeline_start_s": start,
             "clips": [clip + ".mp4" for clip in clips if clip + ".mp4" in available]}
            for beat, start, clips in SCENES
        ]
        path = self.root / "timing.json"
        draft = path.with_suffix(".tmp")
        draft.write_text(json.dumps(
            {"timing_clock": "Clip-local wall-clock seconds aligned to FFmpeg’s first progress report. Server acknowledgments can precede the first visible frame.",
             "scenes": scenes, "shots": self.shots, "events": self.events},
            indent=2) + "\n")
        draft.replace(path)


def keyframes(duration, *views):
    return [(duration * index / (len(views) - 1), (*eye, *aim))
            for index, (eye, aim) in enumerate(views)]


def scout(shoot):
    x, z = shoot.anchor
    ground = shoot.surface(x, z)
    print(f"Village anchor: {x} {ground} {z}", flush=True)
    shoot.clip("00-scout", keyframes(7,
        ((x - 36, ground + 44, z - 41), (x, ground, z)),
        ((x + 3, ground + 50, z - 52), (x, ground, z)),
        ((x + 35, ground + 43, z - 38), (x, ground, z))), settle=9)


class Board:
    def __init__(self, shoot, x, y, z, scale, bounds):
        self.shoot = shoot
        self.x, self.y, self.z = x, y, z
        self.scale = scale
        lx, hx, lz, hz = bounds
        x0, z0 = x + lx*scale, z + lz*scale
        x1, z1 = x + (hx+1)*scale - 1, z + (hz+1)*scale - 1
        shoot.batch([
            f"fill {x0-2} {y+1} {z0-2} {x1+2} {y+5} {z1+2} air",
            f"fill {x0-2} {y-1} {z0-2} {x1+2} {y} {z1+2} stripped_spruce_wood",
            f"fill {x0-1} {y} {z0-1} {x1+1} {y} {z1+1} polished_blackstone",
            f"fill {x0} {y} {z0} {x1} {y} {z1} {LIGHT}",
        ])
        self.checked((0, 0), LIGHT)

    def patch(self, x0, x1, z, block):
        bx = self.x + x0*self.scale
        ex = self.x + (x1+1)*self.scale - 1
        bz = self.z + z*self.scale
        return f"fill {bx} {self.y} {bz} {ex} {self.y} {bz+self.scale-1} {block}"

    def cell(self, cell):
        x, z = cell
        return self.x + x*self.scale + self.scale/2, self.y + 1, self.z + z*self.scale + self.scale/2

    def checked(self, cell, block):
        x, y, z = self.cell(cell)
        self.shoot.check(f"execute if block {math.floor(x)} {y-1} {math.floor(z)} {block}",
                         r"Test passed")

    def seed(self, dark):
        self.shoot.batch([self.patch(lo, hi, z, DARK) for lo, hi, z in spans(dark)])
        # Verify every dark cell after staging. The white fill establishes the complement.
        commands = []
        for cell in sorted(dark):
            x, y, z = self.cell(cell)
            commands.append(f"execute if block {math.floor(x)} {y-1} {math.floor(z)} {DARK}")
        self.shoot.batch(commands)

    def place_actor(self, cell, yaw):
        x, y, z = self.cell(cell)
        return f"tp {ACTOR} {x} {y} {z} {yaw} 0"

    def move(self, number, move, clip, clock, play, turn_time, holds, verify=True):
        cell, was_dark, yaw, destination = move
        before, after = (DARK, LIGHT) if was_dark else (LIGHT, DARK)
        if verify:
            self.checked(cell, before)
        play(turn_time)
        self.shoot.send(self.place_actor(cell, yaw))
        turn = clock()
        play(turn_time + holds[0])
        self.shoot.send(self.patch(cell[0], cell[0], cell[1], after))
        if verify:
            self.checked(cell, after)
        flip = clock()
        play(turn_time + holds[0] + holds[1])
        if verify:
            start = self.cell(cell)
            end = self.cell(destination)
            for frame in range(1, 9):
                u = frame / 8
                x, y, z = (a + (b-a)*u for a, b in zip(start, end))
                self.shoot.send(f"tp {ACTOR} {x:.3f} {y:.3f} {z:.3f} {yaw} 0")
                play(turn_time + sum(holds) + frame * .055)
        else:
            self.shoot.send(self.place_actor(destination, yaw))
        arrived = clock()
        self.shoot.events.append({
            "clip": clip + ".mp4", "step": number, "cell": cell, "next_cell": destination,
            "before": before, "after": after, "turn": "left" if was_dark else "right",
            "turn_s": round(turn, 3), "flip_s": round(flip, 3), "arrive_s": round(arrived, 3),
            "verified_in_world": verify,
        })


def local_views(x, y, z, duration, *views):
    return keyframes(duration, *[(tuple(a+b for a, b in zip((x, y, z), eye)),
                                  tuple(a+b for a, b in zip((x, y, z), aim)))
                                 for eye, aim in views])


def action_for(board, moves, clip, indices, first, interval, holds, verify=True):
    def action(play, clock):
        for index, number in enumerate(indices):
            board.move(number, moves[number-1], clip, clock, play,
                       first + index * interval, holds, verify)
    return action


def film(shoot):
    a = shoot.args
    x, z = shoot.anchor
    ground = shoot.surface(x, z)
    bx, bz = x + a.board_offset[0], z + a.board_offset[1]
    by = shoot.surface(bx, bz) + a.board_raise - 1
    moves = list(steps(a.late_step + 208))
    board = Board(shoot, bx, by, bz, 2, (-4, 4, -4, 4))
    sx, sy, sz = board.cell((0, 0))
    portrait = a.size[0] < a.size[1]
    witness_x, witness_z = (1.05, 2.45) if portrait else (2.7, 1.5)

    def views(duration, *vs):
        return local_views(sx, sy, sz, duration, *vs)

    shoot.batch([
        "time set 1300",
        f'summon chicken {sx} {sy} {sz} {{NoAI:1b,Invulnerable:1b,Tags:["ca_actor"]}}',
        f'summon villager {sx+witness_x} {sy} {sz+witness_z} '
        '{NoAI:1b,Invulnerable:1b,Tags:["ca_witness"],VillagerData:{profession:"minecraft:farmer",'
        'type:"minecraft:plains",level:1}}',
        f"tp {WITNESS} {sx+witness_x} {sy} {sz+witness_z} 133 12",
        board.place_actor((0, 0), 170),
    ])
    shoot.clip("01-hook", views(11,
        ((-.45, .78, -2.0), (.22, .68, .3)),
        ((-.2, .72, -1.7), (.16, .65, .26)),
        ((.13, .69, -1.45), (.13, .64, .23))))
    shoot.clip("02-village", local_views(x, ground, z, 12,
        ((-46, 30, -53), (1, 13, 5)),
        ((-29, 30, -52), (3, 13, 9)),
        ((-7, 27, -45), (6, 12, 10))), settle=4)

    shoot.clip("03-white-right", views(11,
        ((-3.6, 3.5, -4.8), (.55, 0, .15)),
        ((-2.4, 3.8, -4.7), (.75, 0, .2)),
        ((-1.2, 3.9, -4.5), (1.1, 0, .2))),
        action_for(board, moves, "03-white-right", range(1, 2), 2.9, 0, (1.75, 1.4)))

    shoot.clip("04-loop-steps-2-4", views(12,
        ((-3.2, 6.7, -5), (1, 0, 1)),
        ((-2.4, 7.2, -4.3), (1, 0, 1)),
        ((-1.8, 6.6, -4.3), (.55, 0, .55))),
        action_for(board, moves, "04-loop-steps-2-4", range(2, 5), 2, 2.3, (.75, .8)))

    shoot.clip("05-black-left-step-5", views(10.5,
        ((-3.5, 3.1, -3.7), (-.35, 0, .3)),
        ((-2.7, 2.9, -3.3), (-.25, 0, .2)),
        ((-2, 3, -3.2), (-.7, .1, .1))),
        action_for(board, moves, "05-black-left-step-5", range(5, 6), 3.1, 0, (1.65, 1.1)))

    shoot.clip("06-timelapse-steps-6-159", views(12,
        ((0, 36 if portrait else 22, -.15), (0, 0, 0)),
        ((0, 38 if portrait else 23.5, -.15), (0, 0, 0))),
        action_for(board, moves, "06-timelapse-steps-6-159", range(6, 160), 1.25, .059, (0, 0), False))
    # Cross-check the accelerated clip's final state, including cells that flipped back.
    dark = snapshot(moves, 159)
    for cell in sorted({move[0] for move in moves[:159]}):
        board.checked(cell, DARK if cell in dark else LIGHT)

    shoot.send(board.place_actor((0, 0), 170), f"tp {WITNESS} {sx+witness_x} {sy} {sz+witness_z} 133 12")
    shoot.clip("08-villager-reaction", views(10,
        ((witness_x-1.6, 1.65, witness_z-2.45), (witness_x, 1.42, witness_z)),
        ((witness_x-1.05, 1.65, witness_z-2.3), (witness_x, 1.42, witness_z))))
    shoot.clip("09-chicken-reaction", views(10,
        ((-1.4, .7, -2.25), (0, .58, 0)),
        ((-.35, .7, -1.63), (0, .56, 0))))

    highway(shoot, moves)


def highway(shoot, moves):
    a = shoot.args
    x, z = shoot.anchor
    portrait = a.size[0] < a.size[1]
    seed = snapshot(moves, a.late_step)
    late_moves = moves[a.late_step:a.late_step+104]
    next_cycle = moves[a.late_step+104:a.late_step+208]
    cells = seed | {c for m in late_moves + next_cycle for c in (m[0], m[3])}
    lx, hx = min(x for x, _ in cells)-2, max(x for x, _ in cells)+2
    lz, hz = min(z for _, z in cells)-2, max(z for _, z in cells)+2
    hx0, hz0 = x + a.highway_offset[0], z + a.highway_offset[1]
    samples = [(hx0+u, hz0+v) for u in (lx, 0, hx) for v in (lz, 0, hz)]
    hy = max(shoot.surface(u, v) for u, v in samples) + 2
    mid_x, mid_z = (lx + hx) / 2, (lz + hz) / 2
    shoot.teleport((hx0+mid_x, hy + 85, hz0+mid_z, 0, 90))
    time.sleep(4)
    board = Board(shoot, hx0, hy, hz0, 1, (lx, hx, lz, hz))
    board.seed(seed)
    initial_cell, _, _, _ = late_moves[0]
    xx, yy, zz = board.cell(initial_cell)
    if not a.highway_overview_only:
        shoot.check(f"kill {ACTOR}", "Killed")
    shoot.batch([
        f'summon chicken {xx} {yy} {zz} {{NoAI:1b,Invulnerable:1b,Tags:["ca_actor"]}}',
        board.place_actor(initial_cell, moves[a.late_step-1][2]),
        "time set 1900",
    ])
    end_cell = late_moves[-1][3]
    dx, dz = (b - c for b, c in zip(end_cell, initial_cell))
    repeated = all((cell[0]+dx, cell[1]+dz) == other[0] and dark_before == other[1]
                   and yaw == other[2]
                   for (cell, dark_before, yaw, _), other in zip(late_moves, next_cycle))
    stage = {"after_completed_step": a.late_step, "next_step": a.late_step+1,
             "dark_cells": sorted(seed), "board_origin": [hx0, hy, hz0],
             "first_cell": initial_cell, "period": 104, "period_displacement": [dx, dz],
             "next_period_matches": repeated}
    (shoot.root / "highway-checkpoint.json").write_text(json.dumps(stage, indent=2) + "\n")

    overview_height = max(125 if portrait else 69, (hx-lx)*(1.95 if portrait else 1.1))
    shift_x = min(0, mid_x)
    shift_z = max(0, mid_z - 1)
    close_height = 19 if portrait else 12
    shoot.clip("07a-highway-board", local_views(hx0+shift_x, hy+1, hz0+shift_z, 9,
        ((-9, overview_height, -.3), (-.5, 0, 0)),
        ((-16, overview_height, -.3), (-7, 0, 0)),
        ((-20, overview_height-12, -.3), (-14, 0, 0))), settle=4)
    if a.highway_overview_only:
        return
    shoot.clip("07b-highway-cycle", local_views(xx, yy, zz, 13,
        ((-7, close_height, -7), (2.8, 0, .4)),
        ((-7.2, close_height+.7, -5), (2.4, 0, .6)),
        ((-8.7, close_height+2.6, -3), (1.3, 0, 1))),
        action_for(board, moves, "07b-highway-cycle", range(a.late_step+1, a.late_step+105),
                   1.6, .088, (.014, .02), False))
    def verify_cycle(clip, cycle, final_step):
        final = snapshot(moves, final_step)
        for cell in sorted({move[0] for move in cycle}):
            board.checked(cell, DARK if cell in final else LIGHT)
        shoot.events.append({"clip": clip + ".mp4", "verified_final_step": final_step,
                             "verified_final_dark_cell_count": len(final)})
        shoot.write_timing()

    verify_cycle("07b-highway-cycle", late_moves, a.late_step+104)
    shoot.clip("07c-highway-repeat", local_views(xx+dx, yy, zz+dz, 13,
        ((-4.8, close_height-1.2, -6), (2.5, 0, .15)),
        ((-5.5, close_height-.5, -5), (2.45, 0, .4)),
        ((-6.5, close_height+.4, -4), (1.7, 0, 1))),
        action_for(board, moves, "07c-highway-repeat", range(a.late_step+105, a.late_step+209),
                   1.6, .088, (.014, .02), False))
    verify_cycle("07c-highway-repeat", next_cycle, a.late_step+208)


def load_camera_plan(path):
    plan = json.loads(path.read_text())
    if not isinstance(plan, dict):
        raise ValueError("Camera plan must map clip names to keyframe lists")
    for name, frames in plan.items():
        if len(frames) < 2 or frames[0][0] != 0:
            raise ValueError(f"{name}: need at least two keyframes starting at zero")
        previous = -1
        for t, values in frames:
            if not math.isfinite(t) or t <= previous or len(values) != 6:
                raise ValueError(f"{name}: expected increasing times and six coordinates")
            if not all(map(math.isfinite, values)) or values[:3] == values[3:]:
                raise ValueError(f"{name}: expected distinct, finite eye and aim points")
            previous = t
    return plan


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--client", type=Path, required=True)
    parser.add_argument("--server", type=Path, help="Official 26.3 server JAR (default: CLIENT/server.jar)")
    parser.add_argument("--take", type=Path, required=True, help="New clip output directory")
    parser.add_argument("--seed", default="20261127")
    parser.add_argument("--origin", nargs=3, type=int, metavar=("X", "Y", "Z"),
                        help="Direct anchor or origin for terrain search (default: 0 80 0)")
    parser.add_argument("--biome", help="Locate the nearest biome with this ID from the origin")
    parser.add_argument("--structure", help="Locate the nearest structure ID or #tag from the origin")
    parser.add_argument("--board-offset", nargs=2, type=int, default=(-20, -13), metavar=("DX", "DZ"))
    parser.add_argument("--board-raise", type=int, default=3)
    parser.add_argument("--highway-offset", nargs=2, type=int, default=(85, 16),
                        metavar=("DX", "DZ"))
    parser.add_argument("--late-step", type=int, default=10400)
    parser.add_argument("--port", type=int, default=25587)
    parser.add_argument("--render-distance", type=int, choices=range(5, 33), default=14)
    parser.add_argument("--size", nargs=2, type=int, default=(720, 1280), metavar=("WIDTH", "HEIGHT"))
    parser.add_argument("--fps", type=int, choices=(24, 25, 30, 48, 60), default=30)
    parser.add_argument("--camera-plan", type=Path, help="JSON mapping clips to timestamped eye and aim points")
    parser.add_argument("--profile", type=Path, help="Existing matching client profile to copy")
    parser.add_argument("--launcher", type=Path, help="JSON with classpath, main_class and optional jvm_args")
    parser.add_argument("--shader", help="Iris shader pack filename in the supplied profile")
    graphics = parser.add_mutually_exclusive_group()
    graphics.add_argument("--software-gl", action="store_true")
    graphics.add_argument("--zink", action="store_true", help="Use hardware OpenGL over Vulkan in Xvfb")
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--scout", action="store_true")
    mode.add_argument("--highway-overview-only", action="store_true",
                      help="Stage the late checkpoint and record its aerial plate alone")
    args = parser.parse_args()
    if args.origin is None:
        args.origin = (0, 80, 0)
        if not args.biome and args.structure is None:
            args.structure = "minecraft:village_plains"
    args.server = args.server or args.client / "server.jar"
    if args.profile:
        if args.launcher is None and (args.profile / "launcher.json").is_file():
            args.launcher = args.profile / "launcher.json"
        receipt = args.profile / "profile-receipt.json"
        if args.shader is None and receipt.is_file():
            args.shader = json.loads(receipt.read_text()).get("shader")
    try:
        args.camera_plan = load_camera_plan(args.camera_plan) if args.camera_plan else {}
    except (OSError, ValueError, TypeError, IndexError) as error:
        parser.error(f"Invalid camera plan: {error}")
    if args.shader and (not args.launcher or not args.profile or Path(args.shader).name != args.shader):
        parser.error("--shader requires --launcher, --profile and a shader pack filename")
    if any(value < 2 or value % 2 for value in args.size):
        parser.error("--size requires positive even dimensions")
    if not 1024 <= args.port <= 65535 or not 10400 <= args.late_step <= 11800:
        parser.error("Use a port in 1024–65535 and a late step in 10400–11800")
    if any(char in args.seed for char in "\r\n\\"):
        parser.error("Seed cannot contain a newline or backslash")
    for name in ("biome", "structure"):
        value = getattr(args, name)
        if value and not re.fullmatch(r"#?[a-z0-9_.-]+(?::[a-z0-9_./-]+)?", value):
            parser.error(f"Invalid {name} identifier")
    for name in ("client", "server", "launcher", "profile"):
        value = getattr(args, name)
        if value:
            setattr(args, name, value.resolve(strict=True))
    with args.server.open("rb") as server:
        if file_digest(server, "sha1").hexdigest() != SERVER_SHA1:
            parser.error("--server must match the official 26.3 release")
    args.take = args.take.resolve()
    args.take.parent.mkdir(parents=True, exist_ok=True)
    with disk_job(args.take, "village-capture", 2 * 1024**3), ExitStack() as stack:
        shoot = Shoot(args, stack)
        shoot.start()
        if args.scout:
            scout(shoot)
        elif args.highway_overview_only:
            highway(shoot, list(steps(args.late_step + 208)))
        else:
            film(shoot)


if __name__ == "__main__":
    main()
