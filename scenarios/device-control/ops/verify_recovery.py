"""Check an isolated Device Control restore. Never launch, import or repair it."""
import argparse
from collections import Counter
from contextlib import closing
import hashlib
import json
import os
from pathlib import Path
import sqlite3
import stat
import sys
import uuid

from import_browser import check


def digest(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def verify_inputs(database, expected, original, projects, recordings):
    if not original.is_absolute() or ".." in original.parts:
        raise ValueError("Expected the original absolute data root")
    inputs = (database, projects, recordings)
    for i, path in enumerate(inputs):
        if path.resolve(strict=True) != path or path.is_relative_to(original) or original.is_relative_to(path):
            raise ValueError("Use absolute, non-aliased scratch paths outside the original root")
        if any(path.is_relative_to(other) for j, other in enumerate(inputs) if i != j):
            raise ValueError("Restore inputs overlap")
    if not projects.is_dir() or not recordings.is_dir():
        raise ValueError("Expected restored project and recording directories")
    info = database.stat()
    if not stat.S_ISREG(info.st_mode) or info.st_nlink != 1 or (info.st_mode | database.parent.stat().st_mode) & 0o077:
        raise ValueError("Expected a private scratch database and parent")
    for suffix in ("-wal", "-shm", "-journal"):
        if os.path.lexists(str(database) + suffix):
            raise ValueError("Require a consistent standalone SQLite copy")
    if digest(database) != expected:
        raise ValueError("Wrong database digest")


def reference(root, relative, directory=False, size=0):
    """Stat only known references. Do not follow links or read file bodies."""
    parts = relative.parts
    if not parts or relative.is_absolute() or ".." in parts:
        return "unsafe"
    flags = os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW
    fd = os.open(root, flags)
    try:
        for part in parts[:-1]:
            child = os.open(part, flags, dir_fd=fd)
            os.close(fd)
            fd = child
        info = os.stat(parts[-1], dir_fd=fd, follow_symlinks=False)
    except FileNotFoundError:
        return "missing"
    except OSError:
        return "unsafe_or_unreadable"
    finally:
        os.close(fd)
    if directory:
        return "present" if stat.S_ISDIR(info.st_mode) else "unsafe"
    if not stat.S_ISREG(info.st_mode):
        return "unsafe"
    if size and size != info.st_size:
        return "wrong_size"
    return "present" if info.st_size else "empty"


def indexed_files(db, original, projects, recordings):
    project_root = original / "projects"
    folders = {}
    results = {k: Counter() for k in ("projects", "workflows", "project_assets", "executions", "timelines")}
    for key, folder in db.execute("SELECT id, folder_path FROM projects"):
        path = Path(folder)
        if not path.is_absolute() or ".." in path.parts:
            state = "unsafe"
        elif path.is_relative_to(project_root):
            relative = path.relative_to(project_root)
            state = reference(projects, relative, directory=True)
            if state == "present":
                folders[key] = relative
        else:
            state = "external"
        results["projects"][state] += 1
    # The project-independent ad hoc index has no backing workflow file.
    queries = {
        "workflows": """SELECT project_id, file_path, 0,
                        project_id IS NULL AND folder_path='/__adhoc' FROM workflows""",
        "project_assets": "SELECT project_id, file_path, file_size, 0 FROM project_assets",
    }
    for table, query in queries.items():
        for key, path, size, independent in db.execute(query):
            if independent and not path:
                state = "independent_index"
            elif key not in folders:
                state = "outside_project_store"
            elif not path:
                state = "no_reference"
            else:
                state = reference(projects, folders[key] / path, size=size)
            results[table][state] += 1
    for key, path in db.execute("SELECT id, result_path FROM executions"):
        if not path:
            state = "no_reference"
        elif str(uuid.UUID(key)) != key or path != str(original / "recordings" / key / "result.json"):
            state = "unsafe"
        else:
            state = reference(recordings, Path(key, "result.json"))
            # Replay prefers the full timeline. A readable summary must not
            # mask a damaged, missing or aliased authoritative file.
            timeline = reference(recordings, Path(key, "timeline.proto.json"))
            results["timelines"][timeline] += 1
            if state == "missing" and timeline == "present":
                state = "timeline_only"
        results["executions"][state] += 1
    return results


def active_markers(db):
    # Migration-only indexes can predate Workbench. An upgraded store can
    # contain both owners and a fresh installation has no historical schedules.
    tables = {name for name, in db.execute("SELECT name FROM sqlite_schema WHERE type='table'")}
    pending = "status IN ('pending','running')"
    checks = {
        "device_control_sessions": "state='held'",
        "recording_sessions": "status='active'",
        "executions": pending,
    }
    if "schedules" in tables:
        checks["schedules"] = "is_active"
    if "schedules" not in tables or any(table.startswith("workbench_") for table in tables):
        checks.update(workbench_jobs="active", workbench_job_runs=pending,
                      workbench_runs="finished_at IS NULL")
    if tables.intersection({"workbench_release_checks", "workbench_release_runs"}):
        checks["workbench_release_runs"] = "finished_at IS NULL"
    return {table: db.execute(f"SELECT count(*) FROM {table} WHERE {condition}").fetchone()[0]
            for table, condition in checks.items()}


def verify(database, expected, original, projects, recordings):
    verify_inputs(database, expected, original, projects, recordings)
    # immutable is safe only for the quiescent, standalone scratch copy above.
    uri = database.as_uri() + "?mode=ro&immutable=1"
    with closing(sqlite3.connect(uri, uri=True)) as db:
        db.executescript("PRAGMA trusted_schema=OFF; PRAGMA query_only=ON; PRAGMA temp_store=MEMORY;")
        check(db)
        counts = {}
        for table in ("device_control_sessions", "device_control_audits", "projects", "workflows",
                      "project_assets", "executions", "recording_sessions", "timeline_entries"):
            counts[table] = db.execute(f"SELECT count(*) FROM {table}").fetchone()[0]
        active = active_markers(db)
        refs = indexed_files(db, original, projects, recordings)
    verify_inputs(database, expected, original, projects, recordings)
    review = any(active.values()) or any(
        status not in ("present", "independent_index") for group in refs.values() for status in group
    )
    return {"status": "review_required" if review else "references_checked",
            "database_sha256": expected, "counts": counts, "active_markers": active, "references": refs}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--database", required=True, type=Path, help="offline standalone SQLite copy")
    parser.add_argument("--sha256", required=True, help="digest from the protected source receipt")
    parser.add_argument("--original-data-root", required=True, type=Path, help="old root for path mapping only")
    for target in ("projects", "recordings"):
        parser.add_argument("--" + target, type=Path, required=True, help="restored scratch directory")
    args = parser.parse_args()
    try:
        result = verify(args.database, args.sha256, args.original_data_root, args.projects, args.recordings)
    except (OSError, sqlite3.Error, ValueError, TypeError, RuntimeError):
        print("Restore check failed. Verify standalone input paths, permissions, digest and SQLite integrity.",
              file=sys.stderr)
        return 1
    print(json.dumps(result, indent=2, sort_keys=True))
    return 2 if result["status"] == "review_required" else 0


if __name__ == "__main__":
    sys.exit(main())
