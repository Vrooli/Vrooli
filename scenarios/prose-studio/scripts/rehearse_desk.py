#!/usr/bin/env python3
"""Rehearse database and review-owner recovery in private temporary directories."""
from __future__ import annotations

import argparse
from collections import Counter
from hashlib import sha256
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

import review_ledger as ledger


def fingerprint(owner: Path) -> dict[str, str]:
    """Include every file, even records superseded in the current ledger view."""
    files = {}
    for path in sorted(owner.rglob("*")):
        if path.is_symlink():
            raise ValueError("Use a resolved owner directory without symbolic links")
        if path.is_file():
            files[str(path.relative_to(owner))] = sha256(path.read_bytes()).hexdigest()
    return files


def verify(owner: Path, expected: dict[str, str]) -> dict:
    if not expected or fingerprint(owner) != expected:
        raise ValueError("Missing or changed review-owner files")
    records, _ = ledger._imports()
    scan = records.scan([owner])
    if scan["issues"] or any(not e["verdicts_valid"] for e in scan["entries"]):
        raise ValueError("Review-owner validation failed. Inspect the ledger with its owner.")
    visible = ledger.build(owner)
    judges = Counter()
    for path in owner.rglob("verdicts/*.json"):
        judge = json.loads(path.read_bytes())["judge"]
        judges[judge.split(":")[0]] += 1
    return {
        "files": len(expected),
        "verifiedCopies": visible["count"],
        "verdictFilesByJudge": dict(judges),
        "flags": sum(len(e["flags"]) for e in scan["entries"]),
        "openFindings": sum(len(item["open"]) for item in visible["items"]),
        "withdrawn": len(scan["withdrawn"]),
    }


def rehearse(database: Path, owner: Path) -> None:
    if not database.is_file() or not owner.is_dir():
        raise ValueError("Provide a consistent SQLite backup and its review owner directory")
    root = Path(__file__).resolve().parents[1]
    with tempfile.TemporaryDirectory(prefix="prose-recovery-") as temp:
        checkpoint = Path(temp) / "checkpoint"
        restored = Path(temp) / "restored"
        hashes = fingerprint(owner)
        baseline = verify(owner, hashes)
        shutil.copytree(owner, checkpoint, symlinks=True)
        if verify(checkpoint, hashes) != baseline:
            raise ValueError("Unexpected review content in checkpoint")
        subprocess.run(
            ["go", "test", "-count=1", "-v", "-run", "^TestDesk", "./internal/prose", "./handlers/studio"],
            cwd=root / "api", env={**os.environ, "PROSE_MIGRATION_BACKUP": str(database.resolve())}, check=True,
        )
        shutil.copytree(checkpoint, restored)
        if verify(restored, hashes) != baseline or verify(owner, hashes) != baseline:
            raise ValueError("The review owner changed during rehearsal")
        print("Review ledger recovered and original unchanged", json.dumps(baseline, sort_keys=True))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--backup", type=Path, required=True)
    parser.add_argument("--owner", type=Path, default=ledger.default_owner())
    args = parser.parse_args()
    rehearse(args.backup, args.owner)
