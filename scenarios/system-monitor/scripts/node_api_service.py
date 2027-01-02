#!/usr/bin/env python3
"""Install and supervise the Vega node API on a remote machine.

Runs on the node itself. It preserves the running process environment, replaces
the binary atomically when one is supplied, installs a LaunchAgent on macOS (or
a systemd user unit / nohup fallback on Linux), and verifies /health.
"""
import argparse
import os
import plistlib
import shlex
import shutil
import signal
import stat
import subprocess
import sys
import time
import urllib.request
from pathlib import Path

LABEL = "com.vrooli.vega.system-monitor-api"


def parse_args():
    parser = argparse.ArgumentParser()
    parser.add_argument("--repo-root", required=True)
    parser.add_argument("--binary")
    parser.add_argument("--no-service", action="store_true")
    return parser.parse_args()


def read_env(pid: int) -> dict:
    env = {}
    if sys.platform == "linux":
        try:
            for item in Path(f"/proc/{pid}/environ").read_bytes().split(b"\0"):
                if b"=" in item:
                    key, value = item.decode(errors="replace").split("=", 1)
                    if key:
                        env[key] = value
        except OSError:
            pass
        return env
    try:
        text = subprocess.check_output(["ps", "eww", "-p", str(pid), "-o", "command="], text=True).strip()
    except (subprocess.CalledProcessError, OSError):
        return env
    for token in text.split()[1:]:
        if "=" not in token:
            continue
        key, value = token.split("=", 1)
        if key and all(ch.isalnum() or ch == "_" for ch in key):
            env[key] = value
    return env


def find_pids(binary: Path) -> list:
    target = str(binary.resolve())
    pids = []
    out = subprocess.run(["ps", "-axo", "pid=,command="], capture_output=True, text=True, check=False).stdout
    for line in out.splitlines():
        line = line.strip()
        if not line:
            continue
        parts = line.split(None, 1)
        if len(parts) != 2:
            continue
        pid, command = int(parts[0]), parts[1]
        if pid == os.getpid():
            continue
        first = command.split()[0]
        try:
            first_resolved = str(Path(first).resolve())
        except OSError:
            first_resolved = first
        if first == target or first_resolved == target or first == str(binary):
            pids.append(pid)
    return pids


def stop_pids(pids: list) -> None:
    for pid in pids:
        try:
            os.kill(pid, signal.SIGTERM)
        except ProcessLookupError:
            pass
    for _ in range(50):
        alive = []
        for pid in pids:
            try:
                os.kill(pid, 0)
                alive.append(pid)
            except ProcessLookupError:
                pass
        if not alive:
            return
        time.sleep(0.1)
    for pid in pids:
        try:
            os.kill(pid, signal.SIGKILL)
        except ProcessLookupError:
            pass
    time.sleep(0.2)


def wait_health(port: str) -> bool:
    deadline = time.time() + 15
    url = f"http://127.0.0.1:{port}/health"
    while time.time() < deadline:
        try:
            with urllib.request.urlopen(url, timeout=1.5) as response:
                if 200 <= response.status < 300:
                    return True
        except Exception:
            pass
        time.sleep(0.3)
    return False


def main() -> int:
    args = parse_args()
    api_dir = Path(args.repo_root).expanduser().resolve() / "scenarios" / "system-monitor" / "api"
    target = api_dir / "system-monitor-api"
    if not target.exists() and not args.binary:
        print(f"Vega API binary not found at {target}", file=sys.stderr)
        return 1

    pids = find_pids(target)
    captured = read_env(pids[0]) if pids else {}

    home = os.environ.get("HOME") or str(Path.home())
    api_port = captured.get("API_PORT") or os.environ.get("API_PORT") or "16914"
    ui_port = captured.get("UI_PORT") or os.environ.get("UI_PORT") or "21232"
    env = {
        "API_PORT": api_port,
        "UI_PORT": ui_port,
        "HOME": home,
        "PATH": captured.get("PATH") or "/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin",
        "LANG": captured.get("LANG") or "C.UTF-8",
        "LC_ALL": captured.get("LC_ALL") or "C.UTF-8",
        "LC_CTYPE": captured.get("LC_CTYPE") or "C.UTF-8",
        "SCENARIO_MODE": captured.get("SCENARIO_MODE") or "true",
        "SCENARIO_NAME": "system-monitor",
        "SCENARIO_PATH": str(Path(args.repo_root).expanduser().resolve() / "scenarios" / "system-monitor"),
        "SCENARIO_DATA_DIR": str(Path(args.repo_root).expanduser().resolve() / "scenarios" / "system-monitor" / "data"),
        "VROOLI_SCENARIO": "system-monitor",
        "VROOLI_SCENARIO_DIR": str(Path(args.repo_root).expanduser().resolve() / "scenarios" / "system-monitor"),
        "VROOLI_ROOT": str(Path(args.repo_root).expanduser().resolve()),
        "VROOLI_SOURCE_ROOT": str(Path(args.repo_root).expanduser().resolve()),
        "VROOLI_STORAGE_NAMESPACE": "system-monitor",
        "VROOLI_VARIANT": "live",
        "VROOLI_LIFECYCLE_MANAGED": "true",
        "LIFECYCLE_PHASE": "develop",
    }
    for key, value in captured.items():
        if key in env:
            continue
        if key.startswith(("VROOLI_", "SCENARIO_", "OLLAMA_")) or key in {"API_PORT", "UI_PORT"}:
            if any(secret in key.upper() for secret in ("TOKEN", "SECRET", "PASSWORD", "KEY", "CREDENTIAL")):
                continue
            env[key] = value

    if args.binary:
        built = Path(args.binary).expanduser().resolve()
        if not built.exists():
            print(f"Built binary not found at {built}", file=sys.stderr)
            return 1
        if target.exists():
            shutil.copy2(target, str(target) + ".prev")
        tmp_target = str(target) + ".new"
        shutil.copy2(built, tmp_target)
        os.chmod(tmp_target, 0o755)
        os.replace(tmp_target, target)
        print(f"Installed {target} ({target.stat().st_size} bytes)")

    if args.no_service:
        print("Binary installed; service left untouched (--no-service).")
        return 0

    if sys.platform == "darwin":
        # Stop any previous supervised or manually launched process first.
        uid = os.getuid()
        subprocess.run(["launchctl", "bootout", f"gui/{uid}/{LABEL}"], check=False, capture_output=True)
        stop_pids(find_pids(target))
        logs_dir = Path(home) / ".vrooli" / "logs"
        logs_dir.mkdir(parents=True, exist_ok=True)
        log_path = logs_dir / "vega-system-monitor-api.log"
        plist_dir = Path(home) / "Library" / "LaunchAgents"
        plist_dir.mkdir(parents=True, exist_ok=True)
        plist_path = plist_dir / f"{LABEL}.plist"
        document = {
            "Label": LABEL,
            "ProgramArguments": [str(target)],
            "WorkingDirectory": str(api_dir),
            "EnvironmentVariables": env,
            "RunAtLoad": True,
            "KeepAlive": True,
            "ProcessType": "Background",
            "StandardOutPath": str(log_path),
            "StandardErrorPath": str(log_path),
        }
        with open(plist_path, "wb") as handle:
            plistlib.dump(document, handle)
        os.chmod(plist_path, 0o644)
        loaded = subprocess.run(["launchctl", "bootstrap", f"gui/{uid}", str(plist_path)], check=False, capture_output=True, text=True)
        if loaded.returncode != 0:
            fallback = subprocess.run(["launchctl", "load", "-w", str(plist_path)], check=False, capture_output=True, text=True)
            if fallback.returncode != 0:
                print(f"launchctl bootstrap failed: {loaded.stderr.strip()}; load failed: {fallback.stderr.strip()}", file=sys.stderr)
                return 1
        subprocess.run(["launchctl", "enable", f"gui/{uid}/{LABEL}"], check=False, capture_output=True)
    else:
        stop_pids(find_pids(target))
        unit_dir = Path(home) / ".config" / "systemd" / "user"
        unit_dir.mkdir(parents=True, exist_ok=True)
        unit_path = unit_dir / "vrooli-vega-system-monitor-api.service"
        env_lines = "\n".join(f"Environment={shlex.quote(f'{k}={v}')}" for k, v in sorted(env.items()))
        unit_path.write_text(
            "[Unit]\nDescription=Vega node API (system-monitor)\nAfter=network.target\n\n"
            f"[Service]\nType=simple\nWorkingDirectory={api_dir}\nExecStart={target}\nRestart=always\nRestartSec=2\n{env_lines}\n\n"
            "[Install]\nWantedBy=default.target\n"
        )
        systemd = subprocess.run(["systemctl", "--user", "daemon-reload"], check=False, capture_output=True, text=True)
        if systemd.returncode == 0:
            subprocess.run(["systemctl", "--user", "enable", "--now", "vrooli-vega-system-monitor-api.service"], check=False, capture_output=True)
        else:
            log_path = Path(home) / ".vrooli" / "logs" / "vega-system-monitor-api.log"
            log_path.parent.mkdir(parents=True, exist_ok=True)
            log = open(log_path, "ab")
            subprocess.Popen([str(target)], cwd=str(api_dir), env=env, stdin=subprocess.DEVNULL, stdout=log, stderr=log, start_new_session=True)

    if not wait_health(api_port):
        print(f"Node API did not become healthy on port {api_port}", file=sys.stderr)
        return 1
    print(f"Node API healthy on port {api_port} (pid {find_pids(target)})")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
