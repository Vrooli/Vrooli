#!/usr/bin/env python3
"""Create and restore a complete stopped-service Nooch backup bundle."""

import argparse
import hashlib
import json
import os
from pathlib import Path
from pathlib import PurePosixPath
import shutil
import sqlite3
import tempfile
import zipfile

MAX_BACKUP_BYTES = 4 * 1024 * 1024 * 1024
MAX_BACKUP_FILES = 100_000


def files_under(root: Path):
    if not root.exists():
        return []
    paths = sorted(root.rglob("*"))
    if any(path.is_symlink() for path in paths):
        raise ValueError(f"storage directory contains a symbolic link: {root}")
    return [path for path in paths if path.is_file()]


def digest(path: Path) -> str:
    value = hashlib.sha256()
    with path.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            value.update(chunk)
    return value.hexdigest()


def snapshot_database(database: Path) -> Path:
    """Use SQLite's backup API so committed WAL pages are part of the bundle."""
    fd, name = tempfile.mkstemp(prefix="nooch-db-snapshot-", suffix=".sqlite")
    os.close(fd)
    snapshot = Path(name)
    try:
        source_uri = f"{database.resolve().as_uri()}?mode=ro"
        with sqlite3.connect(source_uri, uri=True) as source, sqlite3.connect(snapshot) as destination:
            source.backup(destination)
        validate_database(snapshot)
        return snapshot
    except Exception:
        snapshot.unlink(missing_ok=True)
        raise


def create(database: Path, data: Path, config: Path, output: Path, overwrite=False):
    for label, path in (("database", database), ("data directory", data), ("config directory", config)):
        if not path.exists():
            raise ValueError(f"{label} does not exist: {path}")
    if not database.is_file():
        raise ValueError("database must be a file")
    if output.exists() and not overwrite:
        raise ValueError(f"backup already exists (pass --overwrite to replace it): {output}")
    output_resolved = output.resolve()
    if any(root.resolve() == output_resolved or root.resolve() in output_resolved.parents for root in (database, data, config)):
        raise ValueError("backup output must be outside the database, DataDir, and ConfigDir")
    snapshot = snapshot_database(database)
    try:
        entries = {"database/database.sqlite": snapshot}
        entries.update({f"data/{path.relative_to(data).as_posix()}": path for path in files_under(data)})
        entries.update({f"config/{path.relative_to(config).as_posix()}": path for path in files_under(config)})
        manifest = {
            "format": "nooch.full-backup",
            "schemaVersion": 1,
            "files": {name: {"sha256": digest(path), "bytes": path.stat().st_size} for name, path in entries.items()},
        }
        output.parent.mkdir(parents=True, exist_ok=True)
        fd, temporary_name = tempfile.mkstemp(prefix=f".{output.name}.", suffix=".tmp", dir=output.parent)
        os.close(fd)
        temporary = Path(temporary_name)
        try:
            with zipfile.ZipFile(temporary, "w", compression=zipfile.ZIP_DEFLATED, allowZip64=True) as bundle:
                for name, path in entries.items():
                    bundle.write(path, name)
                bundle.writestr("manifest.json", json.dumps(manifest, indent=2) + "\n")
            temporary.chmod(0o600)
            os.replace(temporary, output)
        finally:
            temporary.unlink(missing_ok=True)
    finally:
        snapshot.unlink(missing_ok=True)


def validate(bundle: zipfile.ZipFile):
    names = bundle.namelist()
    if len(names) > MAX_BACKUP_FILES + 1:
        raise ValueError("backup contains too many files")
    if len(names) != len(set(names)):
        raise ValueError("backup contains duplicate paths")
    for name in names:
        path = PurePosixPath(name)
        if (not name or "\\" in name or "\x00" in name or path.is_absolute()
                or ".." in path.parts or ":" in path.parts[0]):
            raise ValueError("backup contains an unsafe path")
    try:
        manifest_info = bundle.getinfo("manifest.json")
    except KeyError as error:
        raise ValueError("backup is missing its manifest") from error
    if manifest_info.file_size > 1_000_000:
        raise ValueError("backup manifest is too large")
    manifest = json.loads(bundle.read("manifest.json"))
    if not isinstance(manifest, dict):
        raise ValueError("backup manifest must be an object")
    if manifest.get("format") != "nooch.full-backup" or manifest.get("schemaVersion") != 1:
        raise ValueError("unsupported backup format")
    listed = manifest.get("files", {})
    if not isinstance(listed, dict) or len(listed) > MAX_BACKUP_FILES:
        raise ValueError("backup manifest has an invalid file list")
    if set(names) != set(listed) | {"manifest.json"}:
        raise ValueError("backup file list does not match its manifest")
    total_bytes = 0
    for name, info in listed.items():
        path = PurePosixPath(name)
        if not (name == "database/database.sqlite" or path.parts[0] in ("data", "config")):
            raise ValueError(f"backup contains an unsupported path: {name}")
        try:
            expected_size = info["bytes"]
            expected_hash = info["sha256"]
            member_size = bundle.getinfo(name).file_size
        except (KeyError, TypeError) as error:
            raise ValueError(f"backup manifest entry is invalid: {name}") from error
        if not isinstance(expected_size, int) or expected_size < 0 or not isinstance(expected_hash, str):
            raise ValueError(f"backup manifest entry is invalid: {name}")
        total_bytes += member_size
        if total_bytes > MAX_BACKUP_BYTES:
            raise ValueError("backup exceeds its size limit")
        if member_size != expected_size:
            raise ValueError(f"backup integrity check failed: {name} has a wrong file size")
        value = hashlib.sha256()
        with bundle.open(name) as stream:
            for chunk in iter(lambda: stream.read(1024 * 1024), b""):
                value.update(chunk)
        if value.hexdigest() != expected_hash:
            raise ValueError(f"backup integrity check failed: {name}")
    if "database/database.sqlite" not in listed:
        raise ValueError("backup is missing its database")
    return listed


def validate_database(path: Path):
    """Reject unusable or unrelated SQLite files before replacing live data."""
    try:
        connection = sqlite3.connect(f"{path.resolve().as_uri()}?mode=ro", uri=True)
        try:
            result = connection.execute("PRAGMA integrity_check").fetchone()
            if result is None or result[0] != "ok":
                raise ValueError("backup database failed SQLite integrity_check")
            table = connection.execute(
                "SELECT 1 FROM sqlite_master WHERE type='table' AND name='workspaces'"
            ).fetchone()
            if table is None:
                raise ValueError("backup database is missing the Nutrition Planner schema")
        finally:
            connection.close()
    except sqlite3.Error as error:
        raise ValueError(f"backup database is not a usable SQLite database: {error}") from error


def restore(bundle_path: Path, database: Path, data: Path, config: Path):
    home = Path.home().resolve()
    raw_targets = (database, data, config)
    if any(path.is_symlink() for path in raw_targets):
        raise ValueError("restore destinations cannot be symbolic links")
    targets = tuple(path.resolve() for path in raw_targets)
    if (len(set(targets)) != 3
            or any(a == b or a in b.parents or b in a.parents for i, a in enumerate(targets) for b in targets[i + 1:])
            or any(path == Path(path.anchor) or path == home or path in home.parents for path in targets)):
        raise ValueError("database, data, and config destinations must be separate paths")
    if ((targets[0].exists() and not targets[0].is_file())
            or any(path.exists() and not path.is_dir() for path in targets[1:])):
        raise ValueError("database destination must be a file; DataDir and ConfigDir destinations must be directories")
    with zipfile.ZipFile(bundle_path) as bundle:
        listed = validate(bundle)
        parents = [path.parent for path in targets]
        for parent in parents:
            parent.mkdir(parents=True, exist_ok=True)
        staged = []
        backups = []
        installed = []
        try:
            for target in targets:
                fd, name = tempfile.mkstemp(prefix=f".{target.name}.restore-", dir=target.parent)
                os.close(fd)
                stage = Path(name)
                stage.unlink()
                if target == targets[0]:
                    with bundle.open("database/database.sqlite") as source, stage.open("wb") as destination:
                        shutil.copyfileobj(source, destination)
                    stage.chmod(0o600)
                    validate_database(stage)
                else:
                    stage.mkdir(mode=0o700)
                    prefix = "data" if target == targets[1] else "config"
                    for name in listed:
                        path = PurePosixPath(name)
                        if path.parts[0] != prefix or len(path.parts) == 1:
                            continue
                        output = stage.joinpath(*path.parts[1:])
                        output.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
                        with bundle.open(name) as source, output.open("wb") as destination:
                            shutil.copyfileobj(source, destination)
                        output.chmod(0o600)
                    for directory in sorted((p for p in stage.rglob("*") if p.is_dir()), key=lambda p: len(p.parts), reverse=True):
                        directory.chmod(0o700)
                staged.append(stage)
            for target in targets:
                if target.exists():
                    backup = Path(tempfile.mkdtemp(prefix=f".{target.name}.previous-", dir=target.parent))
                    backup.rmdir()
                    os.replace(target, backup)
                    backups.append((target, backup))
                else:
                    backups.append((target, None))
            for target, stage in zip(targets, staged):
                os.replace(stage, target)
                installed.append(target)
        except Exception:
            for target in reversed(installed):
                if target.is_dir() and not target.is_symlink():
                    shutil.rmtree(target)
                else:
                    target.unlink(missing_ok=True)
            for target, backup in reversed(backups):
                if backup is not None and backup.exists():
                    os.replace(backup, target)
            raise
        else:
            for _, backup in backups:
                if backup is not None:
                    if backup.is_dir() and not backup.is_symlink():
                        shutil.rmtree(backup)
                    else:
                        backup.unlink(missing_ok=True)
        finally:
            for stage in staged:
                if stage.exists():
                    if stage.is_dir():
                        shutil.rmtree(stage)
                    else:
                        stage.unlink()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="command", required=True)
    make = sub.add_parser("create")
    make.add_argument("--database", type=Path, required=True)
    make.add_argument("--data-dir", type=Path, required=True)
    make.add_argument("--config-dir", type=Path, required=True)
    make.add_argument("--output", type=Path, required=True)
    make.add_argument("--overwrite", action="store_true", help="replace an existing backup archive")
    put = sub.add_parser("restore")
    put.add_argument("--bundle", type=Path, required=True)
    put.add_argument("--database", type=Path, required=True)
    put.add_argument("--data-dir", type=Path, required=True)
    put.add_argument("--config-dir", type=Path, required=True)
    args = parser.parse_args()
    if args.command == "create":
        create(args.database, args.data_dir, args.config_dir, args.output, args.overwrite)
    else:
        restore(args.bundle, args.database, args.data_dir, args.config_dir)


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, zipfile.BadZipFile, json.JSONDecodeError) as error:
        raise SystemExit(f"nooch full backup: {error}")
