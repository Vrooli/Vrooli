#!/usr/bin/env python3
"""Prove a capture sandbox has no egress and can reach only its local Pumpkin server."""

import argparse
from datetime import datetime, timezone
import errno
import hashlib
import json
import os
from pathlib import Path
import shutil
import signal
import socket
import subprocess
import sys
import time

from disk_job import disk_job


def varint(value: int) -> bytes:
    out = bytearray()
    while True:
        byte = value & 0x7F
        value >>= 7
        if value:
            out.append(byte | 0x80)
        else:
            out.append(byte)
            return bytes(out)


def read_varint(sock: socket.socket) -> int:
    value = 0
    for shift in range(0, 35, 7):
        byte = sock.recv(1)
        if not byte:
            raise RuntimeError("Pumpkin closed before a status response")
        current = byte[0]
        value |= (current & 0x7F) << shift
        if current & 0x80 == 0:
            return value
    raise RuntimeError("Invalid Minecraft VarInt from Pumpkin")


def read_exact(sock: socket.socket, count: int) -> bytes:
    chunks = bytearray()
    while len(chunks) < count:
        chunk = sock.recv(count - len(chunks))
        if not chunk:
            raise RuntimeError("Pumpkin closed during the status response")
        chunks.extend(chunk)
    return bytes(chunks)


def local_pumpkin_tcp(port: int) -> dict:
    with socket.create_connection(("127.0.0.1", port), timeout=3) as sock:
        return {"connected": True, "local_address": list(sock.getsockname()),
                "peer_address": list(sock.getpeername()),
                "application_payload_sent": False}


def isolated(work: Path, pumpkin: Path, port: int) -> dict:
    world = work / "server"
    world.mkdir(parents=True, exist_ok=True)
    (world / "pumpkin.toml").write_text(f'''\
seed = "20261222"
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
    log_path = work / "pumpkin-private-network.log"
    result: dict = {}
    proc = None
    try:
        addresses = subprocess.check_output(["ip", "-brief", "address"], text=True)
        routes = subprocess.check_output(["ip", "route"], text=True)
        names = [line.split()[0] for line in addresses.splitlines() if line.split()]
        if names != ["lo"] or routes.strip():
            raise RuntimeError(f"Sandbox has non-loopback network state: addresses={addresses!r}, routes={routes!r}")
        with log_path.open("w") as log:
            proc = subprocess.Popen([str(pumpkin)], cwd=world, stdout=log,
                                    stderr=subprocess.STDOUT, stdin=subprocess.PIPE, text=True)
            deadline = time.monotonic() + 30
            while time.monotonic() < deadline:
                if proc.poll() is not None:
                    raise RuntimeError(f"Pumpkin exited {proc.returncode}: {log_path.read_text(errors='replace')[-2000:]}")
                if "Server is now running" in log_path.read_text(errors="replace"):
                    break
                time.sleep(.1)
            else:
                raise TimeoutError("Pumpkin readiness was not observed")
            local_tcp = local_pumpkin_tcp(port)
            outside = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
            outside.settimeout(2)
            external_result = outside.connect_ex(("1.1.1.1", 443))
            outside.close()
            if external_result != errno.ENETUNREACH:
                raise RuntimeError(f"External route probe was not denied before send: {external_result}")
            result = {
                "schema": "vrooli.private-game-capture-network-check/v1",
                "status": "pass", "network_namespace": "bwrap --unshare-net",
                "interfaces": addresses.splitlines(), "routes": routes.splitlines(),
                "local_pumpkin_listener": f"127.0.0.1:{port}",
                "local_pumpkin_tcp_probe": local_tcp,
                "external_route_probe": "1.1.1.1:443", "external_connect_errno": external_result,
                "external_connect_error": os.strerror(external_result),
                "egress_packets_sent_by_probe": 0,
                "pumpkin_pid": proc.pid,
                "pumpkin_binary_sha256": hashlib.sha256(pumpkin.read_bytes()).hexdigest(),
                "recorded_at": datetime.now(timezone.utc).isoformat(),
            }
    except Exception as exc:
        result = {"schema": "vrooli.private-game-capture-network-check/v1",
                  "status": "fail", "error": f"{type(exc).__name__}: {exc}"}
    finally:
        if proc is not None and proc.poll() is None:
            try:
                proc.stdin.write("stop\n")
                proc.stdin.flush()
                proc.wait(timeout=12)
            except (BrokenPipeError, subprocess.TimeoutExpired):
                proc.send_signal(signal.SIGINT)
                try:
                    proc.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    proc.kill()
                    proc.wait()
    if proc is not None:
        result["pumpkin_exit_code"] = proc.returncode
        result["stopped"] = proc.poll() is not None
        if result["pumpkin_exit_code"] != 0 or not result["stopped"]:
            result["status"] = "fail"
    (work / "private-network-receipt.json").write_text(json.dumps(result, indent=2) + "\n")
    return result


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--pumpkin", type=Path, required=True)
    parser.add_argument("--work", type=Path, required=True)
    parser.add_argument("--port", type=int, default=25590)
    parser.add_argument("--isolated-child", action="store_true", help=argparse.SUPPRESS)
    args = parser.parse_args()
    pumpkin = args.pumpkin.resolve(strict=True)
    work = args.work.expanduser().resolve()
    work.mkdir(parents=True, exist_ok=True)
    if args.isolated_child:
        result = isolated(work, pumpkin, args.port)
        print(json.dumps(result, indent=2))
        if result["status"] != "pass":
            raise SystemExit(1)
        return
    if not shutil.which("bwrap"):
        raise RuntimeError("bwrap is required to prove private capture network isolation")
    command = [
        "bwrap", "--unshare-net", "--ro-bind", "/", "/", "--bind", "/tmp", "/tmp",
        "--bind", str(work), str(work), "--chdir", str(work),
        sys.executable, str(Path(__file__).resolve()), "--pumpkin", str(pumpkin),
        "--work", str(work), "--port", str(args.port), "--isolated-child",
    ]
    with disk_job(work, "minecraft-network-admission", 1024 ** 3):
        subprocess.run(command, check=True)


if __name__ == "__main__":
    main()
