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
import uuid


def boot_identity():
    """Return a host-local boot discriminator, or None when unavailable."""
    try:
        machine = str(uuid.UUID(Path('/etc/machine-id').read_text().strip()))
        boot = str(uuid.UUID(Path('/proc/sys/kernel/random/boot_id').read_text().strip()))
        return {"machine": machine, "boot": boot}
    except (OSError, ValueError):
        return None


def process_identity(pid):
    """Linux start tick disambiguates reused PIDs; other systems return None."""
    try:
        stat = Path(f"/proc/{pid}/stat").read_text()
        # The comm field is parenthesized and may itself contain spaces.
        fields = stat[stat.rindex(')') + 2:].split()
        return {"pid": pid, "start_ticks": fields[19]}
    except (OSError, ValueError, IndexError):
        return None


def inspect_receipt(receipt):
    """Classify without altering the receipt, files, processes, or leases."""
    state = receipt.get("state")
    if state != "running":
        return {"classification": "terminal" if state in ("complete", "failed") else "unknown", "state": state}
    old, current = receipt.get("boot_identity"), boot_identity()
    if not isinstance(old, dict) or not current:
        return {"classification": "unknown", "reason": "boot identity unavailable"}
    try:
        old_machine = str(uuid.UUID(old["machine"]))
        old_boot = str(uuid.UUID(old["boot"]))
        if uuid.UUID(old_machine).int == 0 or uuid.UUID(old_boot).int == 0:
            raise ValueError("nil boot identity")
    except (KeyError, ValueError, TypeError, AttributeError):
        return {"classification": "unknown", "reason": "invalid boot identity"}
    if old_machine != current["machine"]:
        return {"classification": "unknown", "reason": "receipt belongs to another machine"}
    if old_boot != current["boot"]:
        return {"classification": "interrupted_previous_boot"}
    owner = receipt.get("recorder_identity")
    if not isinstance(owner, dict) or not isinstance(owner.get("pid"), int) or not isinstance(owner.get("start_ticks"), str):
        return {"classification": "unknown", "reason": "recorder identity unavailable"}
    observed = process_identity(owner["pid"])
    if observed == owner:
        return {"classification": "recorder_live"}
    if not Path("/proc/self/stat").exists():
        return {"classification": "unknown", "reason": "process identity unavailable"}
    return {"classification": "recorder_not_observed_child_unknown"}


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
    parser.add_argument("--root", help="existing persistent directory for experiment records")
    parser.add_argument("--inspect", help="read a receipt and classify its recorded state without changing it")
    parser.add_argument("--input", action="append", default=[], help="input file to identify by path and SHA-256 before launch")
    parser.add_argument("--artifact", action="append", default=[], help="expected output path relative to the run directory")
    parser.add_argument("command", nargs=argparse.REMAINDER, help="command after --, executed in the new directory")
    args = parser.parse_args()
    if args.inspect:
        if args.root or args.input or args.artifact or args.command:
            parser.error("--inspect cannot be combined with a new experiment")
        try:
            with Path(args.inspect).open(encoding="utf-8") as stream:
                receipt = json.load(stream)
            if not isinstance(receipt, dict):
                raise ValueError("receipt must be a JSON object")
            print(json.dumps(inspect_receipt(receipt), indent=2))
            return 0
        except (OSError, ValueError) as exc:
            parser.error(f"cannot inspect receipt: {exc}")
    if not args.root:
        parser.error("--root is required for a new experiment")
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
    receipt = {"version": 2, "state": "running", "started_at": utc_now(), "command": command, "inputs": inputs, "artifacts_expected": args.artifact, "boot_identity": boot_identity(), "recorder_identity": process_identity(os.getpid())}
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
