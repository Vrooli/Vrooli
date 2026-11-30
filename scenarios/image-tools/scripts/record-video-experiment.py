#!/usr/bin/env python3
"""Record a local experiment and its artifacts in an explicitly chosen directory.

The command runs inside a new private directory. A running receipt is written
before launch, so an interrupted run is distinguishable from a completed one.
This recorder does not provide compute admission or resume model checkpoints.
"""

import argparse
import datetime
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile


def utc_now():
    return datetime.datetime.now(datetime.timezone.utc).isoformat()


def write_receipt(path, value):
    temporary = path.with_suffix(".new")
    with temporary.open("w", encoding="utf-8") as stream:
        json.dump(value, stream, indent=2)
        stream.write("\n")
        stream.flush()
        os.fsync(stream.fileno())
    os.replace(temporary, path)


def file_info(path):
    if not path.is_file():
        raise ValueError(f"expected a regular file: {path}")
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(block)
    return {"bytes": path.stat().st_size, "sha256": digest.hexdigest()}


def artifact_info(run_dir, name):
    path = (run_dir / name).resolve(strict=True)
    if not path.is_relative_to(run_dir):
        raise ValueError(f"artifact must be a file inside the run directory: {name}")
    return {"path": str(path.relative_to(run_dir)), **file_info(path)}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--root", required=True, help="existing persistent directory for experiment records")
    parser.add_argument("--input", action="append", default=[], help="input file to identify by path and SHA-256 before launch")
    parser.add_argument("--artifact", action="append", default=[], help="expected output path relative to the run directory")
    parser.add_argument("command", nargs=argparse.REMAINDER, help="command after --, executed in the new directory")
    args = parser.parse_args()
    command = args.command[1:] if args.command[:1] == ["--"] else args.command
    if not command:
        parser.error("a command is required after --")
    root = Path(args.root).resolve(strict=True)
    temporary_root = Path(tempfile.gettempdir()).resolve()
    if not root.is_dir() or root == temporary_root or root.is_relative_to(temporary_root):
        parser.error("root must be an existing directory outside the temporary directory")
    try:
        inputs = []
        for name in args.input:
            path = Path(name).resolve(strict=True)
            inputs.append({"path": str(path), **file_info(path)})
    except (OSError, ValueError) as exc:
        parser.error(f"cannot identify input: {exc}")
    run_dir = Path(tempfile.mkdtemp(prefix="video-experiment-", dir=root)).resolve()
    receipt_path = run_dir / "receipt.json"
    receipt = {"version": 1, "state": "running", "started_at": utc_now(), "command": command, "inputs": inputs, "artifacts_expected": args.artifact}
    write_receipt(receipt_path, receipt)
    print(run_dir, flush=True)
    try:
        with (run_dir / "stdout.log").open("wb", buffering=0) as stdout, (run_dir / "stderr.log").open("wb", buffering=0) as stderr:
            result = subprocess.run(command, cwd=run_dir, stdout=stdout, stderr=stderr, check=False)
        receipt["exit_code"] = result.returncode
        if result.returncode:
            receipt["state"] = "failed"
        else:
            for item in inputs:
                if file_info(Path(item["path"])) != {"bytes": item["bytes"], "sha256": item["sha256"]}:
                    raise ValueError(f"input changed during experiment: {item['path']}")
            receipt["artifacts"] = [artifact_info(run_dir, name) for name in args.artifact]
            receipt["state"] = "complete"
    except (OSError, ValueError) as exc:
        receipt.update(state="failed", error=str(exc))
    receipt["finished_at"] = utc_now()
    write_receipt(receipt_path, receipt)
    return 0 if receipt["state"] == "complete" else 1


if __name__ == "__main__":
    sys.exit(main())
