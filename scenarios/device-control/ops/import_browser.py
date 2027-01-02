#!/usr/bin/env python3
"""Prepare a new Device Control database from two local owner databases.

Uses SQLite's backup API to include the WAL. Never overwrites a database or
starts work. Stop both owners before the final copy. Keep the originals until
the deployed service and all referenced artifacts have been checked.
"""
import argparse
import contextlib
import json
import os
from pathlib import Path
import sqlite3
import tempfile

SCHEMAS = Path(__file__).resolve().parents[1] / "api" / "browser" / "internal"
HISTORY = Path(__file__).with_name("import_history.sql")
TABLES = (
    "projects", "workflows", "project_assets", "executions", "capture_requests",
    "execution_resume_claims", "schedules", "settings", "credit_usage",
    "operation_log", "recording_sessions", "timeline_entries", "session_checkpoints",
    "ux_interaction_traces", "ux_cursor_paths", "ux_execution_metrics",
)
PATHS = {"projects": "folder_path", "executions": "result_path"}


def snapshot(source, destination):
    uri = Path(source).resolve(strict=True).as_uri() + "?mode=ro"
    with contextlib.closing(sqlite3.connect(uri, uri=True)) as original:
        original.backup(destination, pages=1024)


def check(connection):
    if connection.execute("PRAGMA integrity_check").fetchone() != ("ok",):
        raise ValueError("SQLite integrity check failed")
    if connection.execute("PRAGMA foreign_key_check").fetchone():
        raise ValueError("Invalid foreign key in migration")


def build(device, browser, output, from_root, to_root):
    output = Path(output).absolute()
    if output.exists() or output.is_symlink():
        raise FileExistsError(output)
    old_root, new_root = Path(from_root).resolve(), Path(to_root).resolve()
    if old_root.is_relative_to(new_root) or new_root.is_relative_to(old_root):
        raise ValueError("Artifact roots must be disjoint")
    before, after = str(old_root) + os.sep, str(new_root) + os.sep
    with tempfile.TemporaryDirectory(dir=output.parent) as stage:
        path = Path(stage) / "candidate.db"
        old = Path(stage) / "browser.db"
        with contextlib.closing(sqlite3.connect(old)) as source:
            snapshot(browser, source)
            check(source)
        with contextlib.closing(sqlite3.connect(path)) as db:
            snapshot(device, db)
            check(db)
            db.execute("PRAGMA journal_mode=DELETE")
            db.execute("PRAGMA foreign_keys=ON")
            db.execute("ATTACH DATABASE ? AS previous", (old.as_uri()+"?mode=ro",))
            tables = {t for t, in db.execute("SELECT name FROM previous.sqlite_master WHERE type='table'")}
            # Adding a table to the source requires an explicit disposition. Never
            # silently discard evidence introduced by a later release.
            extras = tables.difference(TABLES, {"monetization_usage_outbox", "sqlite_sequence"})
            for table in extras:
                escaped = table.replace('"', '""')
                if db.execute(f'SELECT 1 FROM previous."{escaped}" LIMIT 1').fetchone():
                    raise ValueError(f"Nonempty browser table needs a migration policy: {table}")
            if not {"projects", "workflows", "executions"} <= tables:
                raise ValueError("Expected a browser workflow database")
            if not db.execute("SELECT 1 FROM main.sqlite_master WHERE name='device_control_sessions'").fetchone():
                raise ValueError("Expected a Device Control database")
            if db.execute("SELECT 1 FROM previous.executions WHERE status IN ('pending','running') LIMIT 1").fetchone():
                raise ValueError("Resolve unfinished work before migration")
            for name, column in PATHS.items():
                for value, in db.execute(f'SELECT "{column}" FROM previous."{name}" WHERE "{column}" IS NOT NULL'):
                    if value and (".." in Path(value).parts or not Path(value).is_absolute()):
                        raise ValueError(f"Unsafe path in {name}.{column}")
            for domain in ("core", "recording", "recovery", "lifecycle"):
                db.executescript((SCHEMAS / domain / "schema.sql").read_text())
            db.executescript(HISTORY.read_text())
            # Copy explicit domain tables only. Old delivery attempts remain with
            # their original billing owner, never enqueued by the new process.
            counts = {}
            db.execute("BEGIN IMMEDIATE")
            db.execute("PRAGMA defer_foreign_keys=ON")
            # Operator input leases are process-bound. Do not transfer a current
            # device turn, restart an old schedule or pretend a browser is live.
            columns = {row[1] for row in db.execute("PRAGMA main.table_info(device_control_sessions)")}
            verifier = "lease_digest" if "lease_digest" in columns else "lease_token"
            expired = db.execute(f"""
                UPDATE main.device_control_sessions SET state='expired', {verifier}=''
                WHERE state='held' AND julianday(expires_at)<=julianday('now')
            """).rowcount
            if db.execute("SELECT 1 FROM main.device_control_sessions WHERE state='held' LIMIT 1").fetchone():
                raise ValueError("Resolve current device turns before migration")
            for name in TABLES:
                if name not in tables:
                    continue
                if db.execute(f'SELECT 1 FROM main."{name}" LIMIT 1').fetchone():
                    raise ValueError(f"Refusing to merge a non-empty target table: {name}")
                target = [row[1] for row in db.execute(f'PRAGMA main.table_info("{name}")')]
                source = {row[1] for row in db.execute(f'PRAGMA previous.table_info("{name}")')}
                columns = [c for c in target if c in source]
                if source.difference(target):
                    raise ValueError(f"Unrecognized source columns in {name}")
                fields = ", ".join(f'"{c}"' for c in columns)
                values = []
                args = []
                for column in columns:
                    if column == PATHS.get(name):
                        values.append(f'CASE WHEN substr("{column}",1,?)=? THEN ? || substr("{column}",?) ELSE "{column}" END')
                        args.extend((len(before), before, after, len(before)+1))
                    elif name == "schedules" and column == "is_active":
                        values.append("0")
                    else:
                        values.append(f'"{column}"')
                db.execute(f'INSERT INTO main."{name}" ({fields}) SELECT {", ".join(values)} FROM previous."{name}"', args)
                counts[name] = db.execute(f'SELECT count(*) FROM main."{name}"').fetchone()[0]
                if counts[name] != db.execute(f'SELECT count(*) FROM previous."{name}"').fetchone()[0]:
                    raise ValueError(f"Incomplete migration: {name}")
            closed = db.execute("""
                UPDATE main.recording_sessions SET status='closed', closed_at=CURRENT_TIMESTAMP
                WHERE status='active'
            """).rowcount
            db.commit()
            check(db)
            held = 0
            if "monetization_usage_outbox" in tables:
                held = db.execute("SELECT count(*) FROM previous.monetization_usage_outbox WHERE status != 'delivered'").fetchone()[0]
            missing = sum(not Path(p).is_file() for p, in db.execute("SELECT result_path FROM main.executions WHERE result_path IS NOT NULL AND result_path != ''"))
        path.chmod(0o600)
        os.link(path, output)
    return {
        "counts": counts,
        "billing_attempts_left_with_source": held,
        "unresolved_results": missing,
        "recording_markers_closed": closed,
        "expired_device_turns": expired,
    }


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    for field in ("device", "browser", "output", "from-root", "to-root"):
        parser.add_argument("--"+field, type=Path, required=True)
    print(json.dumps(build(**vars(parser.parse_args())), indent=2))
