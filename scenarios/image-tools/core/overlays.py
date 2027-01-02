"""Prove server enforcement with Go overlays, temporary SQLite and synthetic pixels."""

import json
import os
import subprocess
import tempfile
from pathlib import Path


API = Path(__file__).resolve().parents[1] / "api"


def verify(folder, faults):
    env = os.environ.copy()
    env["VROOLI_HOME"] = str(folder / "isolated")
    env.setdefault("GOMAXPROCS", "4")

    def test(*args):
        return subprocess.run(
            ["go", "test", "-count=1", *args], env=env, cwd=API, text=True,
            stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=240)

    tests = sorted({f[-1] for f in faults})
    packages = sorted({f[-2] for f in faults})
    clean = test("-v", "-run", "^(" + "|".join(tests) + ")$", *packages)
    if clean.returncode or any("--- PASS: " + name + " (" not in clean.stdout for name in tests):
        raise SystemExit("Clean control failed or missing a test\n" + clean.stdout)
    print("Clean control passed", flush=True)

    for label, rel, find, replacement, package, name in faults:
        source = API / rel
        text = source.read_text()
        if text.count(find) != 1:
            raise SystemExit(f"Expected one site for {label} in {rel}")
        mutant = folder / source.name
        mutant.write_text(text.replace(find, replacement))
        overlay = folder / "overlay.json"
        overlay.write_text(json.dumps({"Replace": {str(source): str(mutant)}}))
        broken = test(f"-overlay={overlay}", "-run", "^" + name + "$", package)
        if not broken.returncode or "--- FAIL: " + name + " (" not in broken.stdout:
            raise SystemExit(f"Expected {name} to catch {label}\n" + broken.stdout)
        print(f"{name} caught {label}", flush=True)
