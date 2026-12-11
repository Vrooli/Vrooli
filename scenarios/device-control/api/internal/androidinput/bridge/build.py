#!/usr/bin/env python3
"""Build or verify the embedded Android shell helper with the owned SDK."""
import argparse
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

HERE = Path(__file__).resolve().parent
SDK = Path(os.environ.get("ANDROID_SDK_ROOT") or Path.home() / ".vrooli/resources/android-sdk")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--write", action="store_true", help="replace the generated jar")
    args = parser.parse_args()
    javac = shutil.which("javac")
    d8 = SDK / "build-tools/35.0.0/d8"
    if not javac or not d8.is_file():
        raise SystemExit("javac and Android SDK build-tools 35.0.0 are required")
    with tempfile.TemporaryDirectory(prefix="vrooli-input-bridge-") as tmp:
        directory = Path(tmp)
        subprocess.run([javac, "--release", "8", "-d", str(directory), str(HERE / "InputBridge.java")], check=True)
        result = directory / "input-bridge.jar"
        subprocess.run([str(d8), "--min-api", "26", "--output", str(result), str(directory / "InputBridge.class")], check=True)
        generated = result.read_bytes()
        target = HERE / "input-bridge.jar"
        if args.write:
            target.write_bytes(generated)
            print(f"Wrote {target}")
        elif not target.is_file() or target.read_bytes() != generated:
            raise SystemExit("embedded input bridge differs; run build.py --write")
        else:
            print("Embedded input bridge is current")


if __name__ == "__main__":
    main()
