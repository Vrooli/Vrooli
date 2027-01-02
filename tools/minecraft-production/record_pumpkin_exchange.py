#!/usr/bin/env python3
"""Record a resettable multi-actor cue scene against an isolated Pumpkin world."""

import argparse
from datetime import datetime, timezone
import errno
import hashlib
import json
import os
import re
import shutil
import subprocess
import sys
import time
import uuid
import socket
from pathlib import Path

from disk_job import disk_job


def world_source_sha256(world: Path) -> str:
    digest = hashlib.sha256()
    for path in sorted(p for p in world.rglob("*") if p.is_file()):
        rel = path.relative_to(world).as_posix().encode()
        digest.update(len(rel).to_bytes(4, "big")); digest.update(rel)
        digest.update(bytes.fromhex(hashlib.sha256(path.read_bytes()).hexdigest()))
    return digest.hexdigest()


def require_listener_owned_by(pumpkin_pid: int, pumpkin: Path, expected_port: int,
                              *, namespace_inode: int,
                              proc_root: Path = Path("/proc")) -> dict:
    """Bind the exact loopback LISTEN socket to the selected Pumpkin process."""
    if not isinstance(pumpkin_pid, int) or pumpkin_pid <= 0:
        raise RuntimeError("Pumpkin listener owner PID is invalid")
    process = proc_root / str(pumpkin_pid)
    try:
        process_namespace_inode = os.stat(process / "ns" / "net").st_ino
        if process_namespace_inode != namespace_inode:
            raise RuntimeError("Pumpkin listener owner PID belongs to a different network namespace")
        if not os.path.samefile(process / "exe", pumpkin):
            raise RuntimeError("Pumpkin listener owner PID runs a different executable")
        table = (process / "net" / "tcp").read_text()
    except RuntimeError:
        raise
    except OSError as exc:
        raise RuntimeError(f"Cannot inspect Pumpkin listener owner PID: {exc}") from exc

    expected_address = int.from_bytes(socket.inet_aton("127.0.0.1"), sys.byteorder)
    expected_local = f"{expected_address:08X}:{expected_port:04X}"
    listeners = []
    for line in table.splitlines()[1:]:
        fields = line.split()
        if len(fields) < 10 or fields[3] != "0A":  # TCP_LISTEN
            continue
        if fields[1].upper() == expected_local:
            listeners.append(fields[9])
    if len(listeners) != 1 or not listeners[0].isdigit():
        raise RuntimeError("Expected exactly one local Pumpkin listening socket in the PID namespace")

    socket_inode = listeners[0]
    owned = False
    try:
        for fd in (process / "fd").iterdir():
            try:
                if os.readlink(fd).strip() == f"socket:[{socket_inode}]":
                    owned = True
                    break
            except FileNotFoundError:
                # A short-lived unrelated descriptor may close during inspection.
                continue
    except OSError as exc:
        raise RuntimeError(f"Cannot inspect Pumpkin listener socket owners: {exc}") from exc
    if not owned:
        raise RuntimeError("Loopback listener socket is not owned by the selected Pumpkin PID")
    return {
        "pid": pumpkin_pid,
        "namespace_inode": process_namespace_inode,
        "executable_matches_pumpkin": True,
        "local_address": "127.0.0.1",
        "local_port": expected_port,
        "socket_inode": int(socket_inode),
    }


def require_private_network(receipt: dict, pumpkin: Path, expected_port: int,
                            *, namespace_inode: int, invocation_id: str,
                            world_sha256: str, pumpkin_pid: int,
                            proc_root: Path = Path("/proc"),
                            max_age_seconds: int = 60) -> dict:
    if receipt.get("schema") != "vrooli.private-game-capture-network-check/v3":
        raise RuntimeError("A v3 child-bound network proof with listener ownership is required")
    if receipt.get("status") != "pass" or receipt.get("network_namespace") != "bwrap --unshare-net":
        raise RuntimeError("A passing isolated-child network proof is required before client start")
    if receipt.get("namespace_inode") != namespace_inode:
        raise RuntimeError("Network proof belongs to a different network namespace")
    if receipt.get("invocation_id") != invocation_id:
        raise RuntimeError("Network proof belongs to a different capture invocation")
    if receipt.get("world_source_sha256") != world_sha256:
        raise RuntimeError("Network proof does not match the selected world source")
    if receipt.get("pumpkin_binary_sha256") != hashlib.sha256(pumpkin.read_bytes()).hexdigest():
        raise RuntimeError("Private-network receipt does not match the selected Pumpkin binary")
    if receipt.get("external_connect_errno") != 101 or receipt.get("external_connect_error") != "Network is unreachable":
        raise RuntimeError("Private-network receipt does not prove egress denial")
    local_probe = receipt.get("local_pumpkin_tcp_probe", {})
    peer = local_probe.get("peer_address", [None, None])
    local = local_probe.get("local_address", [None, None])
    if (local_probe.get("connected") is not True or peer[0] != "127.0.0.1" or
            peer[1] != expected_port or local[0] != "127.0.0.1" or
            not isinstance(local[1], int) or local[1] < 1):
        raise RuntimeError("Private-network receipt does not prove the expected local Pumpkin port")
    if receipt.get("local_pumpkin_listener") != f"127.0.0.1:{expected_port}":
        raise RuntimeError("Network proof listener port does not match this capture")
    interfaces = receipt.get("interfaces")
    if (not isinstance(interfaces, list) or not interfaces or
            any(not isinstance(line, str) or not line.split() for line in interfaces) or
            [line.split()[0] for line in interfaces] != ["lo"] or
            receipt.get("routes") != []):
        raise RuntimeError("Network proof does not establish a loopback-only namespace")
    recorded = datetime.fromisoformat(receipt["recorded_at"])
    age = (datetime.now(timezone.utc) - recorded.astimezone(timezone.utc)).total_seconds()
    if age < 0 or age > max_age_seconds:
        raise RuntimeError("Network proof is stale or future-dated")
    if receipt.get("pumpkin_pid") != pumpkin_pid:
        raise RuntimeError("Network proof belongs to a different Pumpkin PID")
    owner = require_listener_owned_by(pumpkin_pid, pumpkin, expected_port,
                                      namespace_inode=namespace_inode, proc_root=proc_root)
    if receipt.get("listener_owner") != owner:
        raise RuntimeError("Network proof does not bind the listening socket to this Pumpkin PID")
    return receipt


def prove_capture_network(pumpkin: Path, world: Path, port: int, invocation_id: str,
                          pumpkin_pid: int) -> dict:
    addresses = subprocess.check_output(["ip", "-brief", "address"], text=True)
    routes = subprocess.check_output(["ip", "route"], text=True)
    names = [line.split()[0] for line in addresses.splitlines() if line.split()]
    if names != ["lo"] or routes.strip():
        raise RuntimeError("Capture child is not in a loopback-only network namespace")
    namespace_inode = os.stat("/proc/self/ns/net").st_ino
    listener_owner = require_listener_owned_by(
        pumpkin_pid, pumpkin, port, namespace_inode=namespace_inode)
    with socket.create_connection(("127.0.0.1", port), timeout=3) as sock:
        local_probe = {"connected": True, "local_address": list(sock.getsockname()),
                       "peer_address": list(sock.getpeername()), "application_payload_sent": False}
    outside = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
    outside.settimeout(2)
    try:
        external_errno = outside.connect_ex(("1.1.1.1", 443))
    finally:
        outside.close()
    if external_errno != errno.ENETUNREACH:
        raise RuntimeError(f"External route probe was not denied before send: {external_errno}")
    return {
        "schema": "vrooli.private-game-capture-network-check/v3", "status": "pass",
        "network_namespace": "bwrap --unshare-net",
        "namespace_inode": namespace_inode,
        "invocation_id": invocation_id,
        "world_source_sha256": world_source_sha256(world),
        "pumpkin_binary_sha256": hashlib.sha256(pumpkin.read_bytes()).hexdigest(),
        "pumpkin_pid": pumpkin_pid, "listener_owner": listener_owner,
        "local_pumpkin_listener": f"127.0.0.1:{port}",
        "local_pumpkin_tcp_probe": local_probe,
        "interfaces": addresses.splitlines(), "routes": routes.splitlines(),
        "external_route_probe": "1.1.1.1:443", "external_connect_errno": external_errno,
        "external_connect_error": os.strerror(external_errno), "egress_packets_sent_by_probe": 0,
        "recorded_at": datetime.now(timezone.utc).isoformat(),
    }


def require_admission_receipt(path: Path) -> dict:
    receipt = json.loads(path.read_text())
    if receipt.get("status") != "pass":
        raise RuntimeError("A passing private-network admission receipt is required")
    recorded = datetime.fromisoformat(receipt["recorded_at"])
    age = (datetime.now(timezone.utc) - recorded.astimezone(timezone.utc)).total_seconds()
    if age < -60 or age > 24 * 60 * 60:
        raise RuntimeError("Private-network admission receipt is future-dated or older than 24 hours")
    return receipt


def record(client_root: Path, take: Path, pumpkin: Path, port: int, mode: str) -> None:
    take.mkdir(parents=True, exist_ok=False)
    started_at = datetime.now(timezone.utc).isoformat()
    world = take / "world"
    game = take / "client"
    world.mkdir()
    game.mkdir()
    (world / "pumpkin.toml").write_text(f'''\
seed = "20261127"
default_gamemode = "Spectator"
[networking.java]
address = "127.0.0.1:{port}"
encryption = false
online_mode = false
view_distance = 4
simulation_distance = 4
[networking.bedrock]
enabled = false
[networking.management]
enabled = false
[telemetry]
enabled = false
[update_checker]
enabled = false
''')
    (game / "options.txt").write_text(
        "overrideWidth:720\noverrideHeight:1280\nfullscreen:false\nenableVsync:false\n"
        "renderDistance:4\nsimulationDistance:4\nmaxFps:30\ncloudStatus:off\n"
        "gamma:0.9\nentityShadows:true\nbobView:false\n")

    processes: list[tuple[str, subprocess.Popen]] = []

    def spawn(args, name, **kwargs):
        log = take / f"{name}.log"
        fd = log.open("w")
        proc = subprocess.Popen(args, stdout=fd, stderr=subprocess.STDOUT, **kwargs)
        processes.append((name, proc))
        return proc, log, fd

    def wait_for(log: Path, pattern: str, proc: subprocess.Popen, seconds: int = 60):
        deadline = time.monotonic() + seconds
        while time.monotonic() < deadline:
            content = log.read_text(errors="replace") if log.exists() else ""
            match = re.search(pattern, content)
            if match:
                return match
            if proc.poll() is not None:
                raise RuntimeError(f"{log.name} exited {proc.returncode}: {content[-3000:]}")
            time.sleep(.2)
        raise TimeoutError(f"Timed out waiting for {pattern!r} in {log}")

    clips: list[dict] = []
    events: list[dict] = []
    setup = [
        "time set day", "weather clear",
        # Keep the full set in spawn chunk [0, 0]. Pumpkin reported the
        # negative-neighbor chunks unloaded even after acknowledging forceload.
        "fill 0 119 0 15 119 15 minecraft:grass_block",
        "fill 0 120 0 15 120 15 minecraft:dark_oak_planks",
        "fill 5 120 10 11 120 10 minecraft:gray_concrete",
        "fill 5 120 10 5 120 10 minecraft:sea_lantern",
        "fill 11 120 10 11 120 10 minecraft:sea_lantern",
        "summon minecraft:villager 2.5 121 8.5 {NoAI:1b,Invulnerable:1b,Tags:[\"av8_drummer\"],VillagerData:{profession:\"minecraft:toolsmith\",type:\"minecraft:plains\",level:1}}",
        "summon minecraft:villager 12.5 121 8.5 {NoAI:1b,Invulnerable:1b,Tags:[\"av8_bellkeeper\"],VillagerData:{profession:\"minecraft:fletcher\",type:\"minecraft:plains\",level:1}}",
    ]
    try:
        display_file = take / "display"
        with display_file.open("w") as fd:
            xvfb, xvfb_log, xvfb_fd = spawn(
                ["Xvfb", "-displayfd", str(fd.fileno()), "-screen", "0", "720x1280x24",
                 "-nolisten", "tcp", "-noreset"],
                "xvfb", pass_fds=(fd.fileno(),))
        wait_for(display_file, r"\d+", xvfb, 10)
        env = {**os.environ, "DISPLAY": ":" + display_file.read_text().strip(),
               "SDL_VIDEODRIVER": "x11", "LIBGL_ALWAYS_SOFTWARE": "1"}
        server, server_log, server_fd = spawn(
            [str(pumpkin)], "pumpkin", cwd=world, stdin=subprocess.PIPE, text=True)
        wait_for(server_log, r"Server is now running", server, 30)
        invocation_id = uuid.uuid4().hex
        network_proof = prove_capture_network(pumpkin, world, port, invocation_id, server.pid)
        proof_path = take / "capture-network-proof.json"
        proof_path.write_text(json.dumps(network_proof, indent=2) + "\n")
        require_private_network(json.loads(proof_path.read_text()), pumpkin, port,
                                namespace_inode=os.stat("/proc/self/ns/net").st_ino,
                                invocation_id=invocation_id,
                                world_sha256=world_source_sha256(world),
                                pumpkin_pid=server.pid)

        java = str(client_root / "jre/bin/java")
        client, client_log, client_fd = spawn([
            java, "-Xmx2G", "-XX:ActiveProcessorCount=6", "--enable-native-access=ALL-UNNAMED",
            "--add-exports", "java.base/jdk.internal.misc=ALL-UNNAMED",
            "-Dorg.lwjgl.system.SharedLibraryExtractPath=" + str(game / "natives"),
            "-cp", (client_root / "classpath").read_text().strip(),
            "net.minecraft.client.main.Main", "--username", "ProductionCam",
            "--version", "26.3", "--gameDir", str(game),
            "--assetsDir", str(client_root / "assets"), "--assetIndex", "34",
            "--uuid", "a823a5d93b724bb18834cca113ec318a", "--accessToken", "0",
            "--width", "720", "--height", "1280",
            "--quickPlayMultiplayer", f"127.0.0.1:{port}"],
            "client", cwd=game, env=env)
        wait_for(server_log, r"ProductionCam.*joined|joined.*ProductionCam|logged in", server, 90)
        wait_for(client_log, r"(Loaded .* advancements|Changing view distance)", client, 60)
        # The known-good chicken route lets Pumpkin's initial spawn chunks
        # settle for four seconds before moving the camera, then two seconds
        # after the move. Keep that same readiness cadence here.
        time.sleep(4)

        def command(line: str, expected: str, timeout: float = 8):
            offset = server_log.stat().st_size
            server.stdin.write(line + "\n")
            server.stdin.flush()
            deadline = time.monotonic() + timeout
            while time.monotonic() < deadline:
                with server_log.open(errors="replace") as stream:
                    stream.seek(offset)
                    text = stream.read()
                if re.search(expected, text):
                    return text
                if re.search(r"Test failed|not loaded|Unknown or incomplete|No entity was found", text,
                             re.IGNORECASE):
                    raise RuntimeError(f"Command did not meet its confirmation: {line}\n{text[-1500:]}")
                time.sleep(.02)
            raise TimeoutError(f"No {expected!r} confirmation for: {line}")

        def marker(line: str, actor: str, action: str, target_s: float,
                   events: list[dict], t0: float, clock_offset: float):
            cue_id = len(events) + 1
            acknowledgements = []
            for command_line in line.splitlines():
                if command_line.startswith("fill "):
                    expected = r"filled"
                elif command_line.startswith("tp "):
                    expected = r"Teleported"
                else:
                    raise RuntimeError(f"Unsupported cue command: {command_line}")
                acknowledgements.append(command(command_line, expected, 12))
            events.append({"id": cue_id, "actor": actor, "action": action,
                           "target_s": round(clock_offset + target_s, 3),
                           "confirmed_s": round(clock_offset + time.monotonic() - t0, 3),
                           "server_acknowledgements": acknowledgements,
                           "command": line})

        # The validated Pumpkin capture route frames the initial view from high above world spawn;
        # this keeps the staging chunks active before block edits are issued.
        command("tp ProductionCam 1.0 145 1.0 180 90", r"Teleported")
        time.sleep(2)
        for line in setup:
            if line.startswith("time set"):
                expected = r"1000 tick"
            elif line == "weather clear":
                expected = r"weather to clear"
            elif line.startswith("fill "):
                expected = r"filled"
            else:
                expected = r"Summoned"
            command(line, expected, 20)
        command("execute if entity @e[tag=av8_drummer,limit=1]", r"Test passed")
        command("execute if entity @e[tag=av8_bellkeeper,limit=1]", r"Test passed")
        command("tp @e[tag=av8_drummer,limit=1] 2.5 121 8.5 90 0", r"Teleported")
        command("tp @e[tag=av8_bellkeeper,limit=1] 12.5 121 8.5 -90 0", r"Teleported")
        if mode == "selected-shot-replay":
            command("fill 9 120 10 9 120 10 minecraft:sea_lantern", r"filled")
            command("tp @e[tag=av8_bellkeeper,limit=1] 12.5 121 8.5 180 0", r"Teleported")
        time.sleep(1.5)
        subprocess.run(["xdotool", "key", "F1"], env=env, check=True)
        time.sleep(.5)

        def segment(name: str, duration: float, cues: list[tuple[float, str, str, str]],
                    camera: str, camera_command: str, clock_offset: float):
            command(camera_command, r"Teleported")
            time.sleep(.7)
            clip = take / f"{name}.mp4"
            rec, rec_log, rec_fd = spawn([
                "ffmpeg", "-nostdin", "-y", "-hide_banner", "-loglevel", "warning",
                "-f", "x11grab", "-draw_mouse", "0",
                "-framerate", "30", "-video_size", "720x1280", "-i", env["DISPLAY"],
                "-t", str(duration), "-c:v", "libx264", "-threads", "4",
                "-preset", "veryfast", "-crf", "17", "-pix_fmt", "yuv420p", str(clip)],
                f"capture-{name}", env=env)
            t0 = time.monotonic()
            (take / f"{name}.clock.json").write_text(json.dumps({
                "segment": name, "camera": camera, "duration_s": duration,
                "clock_origin": "monotonic immediately after FFmpeg process start",
                "timeline_offset_s": clock_offset, "fps": 30,
                "camera_command": camera_command}, indent=2) + "\n")
            for target_s, actor, action, command_line in cues:
                remaining = t0 + target_s - time.monotonic()
                if remaining > 0:
                    time.sleep(remaining)
                marker(command_line, actor, action, target_s, events, t0, clock_offset)
            rec.wait(timeout=duration + 15)
            if rec.returncode != 0 or not clip.is_file() or clip.stat().st_size < 10000:
                raise RuntimeError(f"Capture failed for {name}: {rec_log.read_text(errors='replace')[-2000:]}")
            probe = subprocess.check_output([
                "ffprobe", "-v", "error", "-show_entries", "format=duration",
                "-show_entries", "stream=width,height,r_frame_rate", "-of", "json", str(clip)], text=True)
            clips.append({"id": name, "path": clip.name, "sha256": hashlib.sha256(clip.read_bytes()).hexdigest(),
                          "bytes": clip.stat().st_size, "probe": json.loads(probe),
                          "duration_s": duration, "camera": camera})

        # The first pass has a wrong early answer, a held reaction, then a coordinated reveal.
        if mode == "full":
            segment("wide", 9, [
                (3, "drummer", "turns toward the unlit break", 
                 "tp @e[tag=av8_drummer,limit=1] 2.5 121 8.5 45 0"),
                (6, "bellkeeper", "answers too early and faces away", 
                 "fill 9 120 10 9 120 10 minecraft:sea_lantern\ntp @e[tag=av8_bellkeeper,limit=1] 12.5 121 8.5 180 0"),
            ], "wide two-actor set", "tp ProductionCam 7.5 126 -5 0 20", 0)
            segment("reaction", 6, [
                (1.5, "drummer", "waits and looks back instead of copying the early beat", 
                 "tp @e[tag=av8_drummer,limit=1] 2.5 121 8.5 90 0"),
            ], "medium drummer reaction", "tp ProductionCam 2.5 123 4.5 0 4", 9)
            segment("reveal", 15, [
                (1, "drummer", "sets the first shared beat", "fill 6 120 10 6 120 10 minecraft:sea_lantern"),
                (3, "bellkeeper", "returns on the second beat", "fill 7 120 10 7 120 10 minecraft:sea_lantern"),
                (5, "drummer", "keeps the shared pattern", "fill 8 120 10 8 120 10 minecraft:sea_lantern"),
                (7, "bellkeeper", "completes the next beat", "fill 10 120 10 10 120 10 minecraft:sea_lantern"),
                (9, "both", "turn toward the lit path together",
                 "tp @e[tag=av8_drummer,limit=1] 2.5 121 8.5 0 0\ntp @e[tag=av8_bellkeeper,limit=1] 12.5 121 8.5 180 0"),
            ], "lower three-quarter reveal holding actors and path", "tp ProductionCam 7.5 127 2.5 0 32", 15)
        else:
            # Fresh world reset, rebuild the incorrect early answer and replay the selected ending.
            segment("selected-shot-replay", 15, [
                (1, "drummer", "replays first shared beat", "fill 6 120 10 6 120 10 minecraft:sea_lantern"),
                (3, "bellkeeper", "replays answering beat", "fill 7 120 10 7 120 10 minecraft:sea_lantern"),
                (5, "drummer", "replays the pattern", "fill 8 120 10 8 120 10 minecraft:sea_lantern"),
                (7, "bellkeeper", "replays the last step", "fill 10 120 10 10 120 10 minecraft:sea_lantern"),
                (9, "both", "replays the shared reaction",
                 "tp @e[tag=av8_drummer,limit=1] 2.5 121 8.5 0 0\ntp @e[tag=av8_bellkeeper,limit=1] 12.5 121 8.5 180 0"),
            ], "selected closing reveal", "tp ProductionCam 7.5 127 2.5 0 32", 0)

    finally:
        if "server" in locals() and server.poll() is None:
            try:
                server.stdin.write("stop\n")
                server.stdin.flush()
                server.wait(timeout=12)
            except (BrokenPipeError, subprocess.TimeoutExpired):
                server.terminate()
                try:
                    server.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    server.kill()
                    server.wait()
        for name, proc in reversed(processes):
            if proc.poll() is None:
                proc.terminate()
                try:
                    proc.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    proc.kill()
                    proc.wait()
        cleanup = [{"name": name, "pid": proc.pid, "returncode": proc.poll(),
                    "stopped": proc.poll() is not None}
                   for name, proc in processes]
        (take / "runtime-cleanup.json").write_text(json.dumps({
            "schema": "vrooli.private-game-capture-cleanup/v1",
            "started_at": started_at,
            "stopped_at": datetime.now(timezone.utc).isoformat(),
            "processes": cleanup,
            "status": "pass" if all(item["stopped"] for item in cleanup) else "fail",
        }, indent=2) + "\n")
        for fd_name in ("xvfb_fd", "server_fd", "client_fd"):
            fd = locals().get(fd_name)
            if fd:
                fd.close()
    files = []
    for path in sorted(world.rglob("*")):
        if path.is_file() and not path.name.endswith(".part"):
            files.append({"path": path.relative_to(world).as_posix(),
                          "sha256": hashlib.sha256(path.read_bytes()).hexdigest(),
                          "bytes": path.stat().st_size})
    snapshot_hash = hashlib.sha256(json.dumps(files, sort_keys=True, separators=(",", ":")).encode()).hexdigest()
    source_file = Path(__file__).resolve()
    source_copy = take / "source" / source_file.name
    source_copy.parent.mkdir(parents=True, exist_ok=True)
    shutil.copy2(source_file, source_copy)
    manifest = {
        "schema": "vrooli.game-capture/v1", "engine": "Minecraft Java 26.3",
        "server_repo": "https://github.com/Pumpkin-MC/Pumpkin",
        "server_ref": "release 0.2.2+26.3-26.60 (resource artifact; commit not pinned in resource metadata)",
        "server": "Pumpkin Rust 0.2.2+26.3-26.60",
        "server_sha256": hashlib.sha256(pumpkin.read_bytes()).hexdigest(),
        "runner_source": str(source_file), "runner_source_sha256": hashlib.sha256(source_file.read_bytes()).hexdigest(),
        "runner_source_copy": f"source/{source_file.name}",
        "world_source_sha256": snapshot_hash, "world_source_files": files,
        "seed": "20261127", "reset_world_per_take": True, "reset_mode": mode,
        "world_snapshot_sha256": snapshot_hash,
        "synthetic_camera_identity": "ProductionCam", "online_mode": False,
        "actors": [
            {"id": "drummer", "tag": "av8_drummer", "position": [0.5, 121, 8.5], "role": "toolsmith villager"},
            {"id": "bellkeeper", "tag": "av8_bellkeeper", "position": [15.5, 121, 8.5], "role": "fletcher villager"},
        ],
        "clips": clips, "events": events,
        "fps": 30, "frame_size": [720, 1280],
        "sound": "silent capture plates; edit and sound not included",
        "status": "private game capture; no taste or whole-film verdict",
    }
    (take / "scene-source.json").write_text(json.dumps(manifest, indent=2) + "\n")


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--client", type=Path, required=True,
                        help="Staged Minecraft Java 26.3 client")
    parser.add_argument("--pumpkin", type=Path,
                        help="Verified Pumpkin executable; defaults to resource-pumpkin capture-executable")
    parser.add_argument("--take", type=Path, required=True, help="New take directory")
    parser.add_argument("--port", type=int, default=25589)
    parser.add_argument("--mode", choices=("full", "selected-shot-replay"), default="full")
    parser.add_argument("--network-receipt", type=Path,
                        help="Fresh passing proof from private_network_check.py")
    parser.add_argument("--isolated-child", action="store_true", help=argparse.SUPPRESS)
    args = parser.parse_args()
    binary = args.pumpkin or Path(subprocess.check_output(
        ["resource-pumpkin", "capture-executable"], text=True).strip())
    client = args.client.resolve(strict=True)
    take = args.take.expanduser().resolve()
    binary = binary.resolve(strict=True)
    if args.network_receipt is None:
        raise RuntimeError("--network-receipt is required; no client will start without verified egress denial")
    network_receipt = args.network_receipt.resolve(strict=True)
    require_admission_receipt(network_receipt)
    if args.isolated_child:
        record(client, take, binary, args.port, args.mode)
        return
    if not shutil.which("bwrap"):
        raise RuntimeError("bwrap is required to keep this private capture offline")
    if not take.parent.is_dir():
        raise FileNotFoundError(f"Take parent must already exist: {take.parent}")
    command = [
        "bwrap", "--unshare-net", "--ro-bind", "/", "/",
        "--bind", "/tmp", "/tmp",
        "--bind", str(take.parent), str(take.parent),
        "--chdir", str(Path.cwd()),
        sys.executable, str(Path(__file__).resolve()),
        "--client", str(client), "--pumpkin", str(binary), "--take", str(take),
        "--port", str(args.port), "--mode", args.mode,
        "--network-receipt", str(network_receipt), "--isolated-child",
    ]
    with disk_job(take, "minecraft-pumpkin-exchange", 1024 ** 3):
        subprocess.run(command, check=True)


if __name__ == "__main__":
    main()
