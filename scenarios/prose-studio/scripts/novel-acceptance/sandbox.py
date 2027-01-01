#!/usr/bin/env python3
"""Shared guard rules for the disposable novel-acceptance sandbox.

Every script in this directory that reads or writes an acceptance sandbox uses
these checks:

* the sandbox path is explicit, absolute, real (no symlink components) and
  outside the repository, the scenario tree and the live user home/libraries;
* the sandbox directory is private to the current user (mode 0700, owned by
  the effective uid);
* a valid guard marker proves the directory was created for disposable novel
  acceptance. A non-empty directory without that marker is unrecognized prior
  state and is refused without modification;
* the sandbox contains no symlinks, so a database or log path cannot redirect
  reads or writes into a live workspace.

`ensure` initializes a new/empty sandbox with its marker. `verify` is
read-only and never creates or repairs anything (used by monitoring).
"""
from __future__ import annotations

import argparse
import json
import os
import stat
import sys
from datetime import datetime, timezone
from pathlib import Path

MARKER_NAME = ".prose-novel-acceptance-sandbox.json"
MARKER_KIND = "prose-studio-novel-acceptance-sandbox"
MARKER_SCHEMA = 1
MARKER_PURPOSE = "disposable-novel-acceptance"

SCENARIO_ROOT = Path(__file__).resolve().parents[2]
REPO_ROOT = Path(__file__).resolve().parents[4]


class SandboxError(RuntimeError):
    """The supplied path is not a recognized disposable acceptance sandbox."""


def _within(path: Path, root: Path) -> bool:
    try:
        path.relative_to(root)
        return True
    except ValueError:
        return False


def _forbidden_roots() -> list[Path]:
    home = Path.home().resolve()
    roots = [
        SCENARIO_ROOT.resolve(),
        REPO_ROOT.resolve(),
        home,
        home / ".local" / "share" / "vrooli",
        home / ".config" / "vrooli",
        home / ".local" / "share" / "prose-studio",
        home / ".config" / "prose-studio",
    ]
    return roots


def _check_symlinks(path: Path) -> None:
    probe = path
    while True:
        if probe.is_symlink():
            raise SandboxError(f"refusing symlinked sandbox path: {probe}")
        if probe.parent == probe:
            break
        probe = probe.parent
    for dirpath, dirnames, filenames in os.walk(path, followlinks=False):
        for name in (*dirnames, *filenames):
            child = Path(dirpath) / name
            if child.is_symlink():
                raise SandboxError(
                    f"refusing symlink inside acceptance sandbox: {child}"
                )


def _check_directory(path: Path) -> None:
    try:
        info = os.lstat(path)
    except FileNotFoundError as error:
        raise SandboxError(f"sandbox does not exist: {path}") from error
    if stat.S_ISLNK(info.st_mode) or not stat.S_ISDIR(info.st_mode):
        raise SandboxError(f"sandbox must be a real directory: {path}")
    if info.st_uid != os.geteuid():
        raise SandboxError(
            f"sandbox {path} is owned by uid {info.st_uid}, not current uid {os.geteuid()}"
        )
    if info.st_mode & 0o077:
        raise SandboxError(
            f"sandbox {path} must be private to its owner (mode 0700, found {oct(info.st_mode & 0o777)})"
        )
    if info.st_mode & 0o700 != 0o700:
        raise SandboxError(f"sandbox {path} must be readable, writable and searchable by its owner")


def _validate_marker(path: Path) -> None:
    marker = path / MARKER_NAME
    try:
        info = os.lstat(marker)
    except FileNotFoundError as error:
        raise SandboxError(
            f"refusing unrecognized sandbox without guard marker {MARKER_NAME}: {path}"
        ) from error
    if stat.S_ISLNK(info.st_mode) or not stat.S_ISREG(info.st_mode):
        raise SandboxError(f"guard marker must be a regular file: {marker}")
    if info.st_uid != os.geteuid():
        raise SandboxError(
            f"guard marker {marker} is owned by uid {info.st_uid}, not current uid {os.geteuid()}"
        )
    if info.st_mode & 0o077:
        raise SandboxError(f"guard marker {marker} must be private (mode 0600)")
    try:
        data = json.loads(marker.read_text(encoding="utf-8"))
    except (OSError, ValueError) as error:
        raise SandboxError(f"guard marker {marker} is not valid JSON: {error}") from error
    if (
        data.get("schema") != MARKER_SCHEMA
        or data.get("kind") != MARKER_KIND
        or data.get("purpose") != MARKER_PURPOSE
    ):
        raise SandboxError(f"guard marker {marker} is not a recognized acceptance marker")
    if data.get("ownerUid") != os.geteuid():
        raise SandboxError(
            f"guard marker {marker} records ownerUid {data.get('ownerUid')!r}, not {os.geteuid()}"
        )


def _write_marker(path: Path) -> None:
    marker = path / MARKER_NAME
    payload = {
        "schema": MARKER_SCHEMA,
        "kind": MARKER_KIND,
        "purpose": MARKER_PURPOSE,
        "ownerUid": os.geteuid(),
        "createdAt": datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
    }
    flags = os.O_WRONLY | os.O_CREAT | os.O_EXCL
    if hasattr(os, "O_NOFOLLOW"):
        flags |= os.O_NOFOLLOW
    fd = os.open(marker, flags, 0o600)
    try:
        os.write(fd, (json.dumps(payload, indent=2, sort_keys=True) + "\n").encode("utf-8"))
        os.fsync(fd)
    finally:
        os.close(fd)


def ensure_sandbox(raw: str | os.PathLike[str], *, create: bool = True) -> Path:
    """Validate an explicit sandbox and optionally initialize an empty one."""
    raw_text = os.fspath(raw).strip() if raw is not None else ""
    if not raw_text:
        raise SandboxError("PROSE_NOVEL_SANDBOX must name an explicit disposable sandbox")
    expanded = Path(raw_text).expanduser()
    lexical = Path(os.path.abspath(expanded))
    if os.path.realpath(lexical) != str(lexical):
        raise SandboxError(f"refusing symlink in sandbox path: {raw_text}")
    for root in _forbidden_roots():
        if lexical == root or _within(lexical, root):
            raise SandboxError(
                f"refusing sandbox inside protected location {root}: {lexical}"
            )

    if lexical.exists():
        _check_directory(lexical)
        _check_symlinks(lexical)
        marker = lexical / MARKER_NAME
        if marker.exists() or marker.is_symlink():
            _validate_marker(lexical)
            return lexical
        if not create:
            raise SandboxError(
                f"refusing unrecognized sandbox without guard marker {MARKER_NAME}: {lexical}"
            )
        if any(lexical.iterdir()):
            raise SandboxError(
                f"refusing non-empty unmarked sandbox (unrecognized prior state): {lexical}"
            )
        _write_marker(lexical)
        return lexical

    if not create:
        raise SandboxError(f"sandbox does not exist: {lexical}")
    lexical.mkdir(mode=0o700, parents=True, exist_ok=False)
    os.chmod(lexical, 0o700)
    _write_marker(lexical)
    return lexical


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("ensure", "verify"))
    parser.add_argument("sandbox")
    args = parser.parse_args(argv)
    try:
        path = ensure_sandbox(args.sandbox, create=args.action == "ensure")
    except SandboxError as error:
        print(f"sandbox refused: {error}", file=sys.stderr)
        return 2
    print(path)
    return 0


if __name__ == "__main__":
    sys.exit(main())
