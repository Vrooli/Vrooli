"""Offline cutover invariants. Tests operate only on private SQLite fixtures."""
from contextlib import closing
from pathlib import Path
import sqlite3
import tempfile
import unittest

from import_browser import HISTORY, SCHEMAS, build


class Cutover(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        base = Path(temp.name)
        self.source = base / 'browser.db'
        self.target = base / 'device.db'
        self.candidate = base / 'candidate.db'
        self.before = base / 'prior'
        self.after = base / 'current'
        self.before.mkdir()
        self.after.mkdir()
        (self.after / "result.json").write_text("{}")
        self.owner = sqlite3.connect(self.target)
        self.addCleanup(self.owner.close)
        self.owner.executescript("""
            CREATE TABLE device_control_sessions(id TEXT PRIMARY KEY, state TEXT, lease_token TEXT, expires_at TEXT);
            INSERT INTO device_control_sessions VALUES('one','held','token','2020-01-01T01:00:00Z');
        """)
        self.old = sqlite3.connect(self.source)
        self.addCleanup(self.old.close)
        self.old.execute('PRAGMA journal_mode=WAL')
        for domain in ('core', 'recording'):
            self.old.executescript((SCHEMAS / domain / 'schema.sql').read_text())
        self.old.executescript(HISTORY.read_text())
        self.old.execute("INSERT INTO projects (id,name,folder_path) VALUES('p','sample',?)", (str(self.before / "projects/sample"),))
        self.old.execute("INSERT INTO projects (id,name,folder_path) VALUES('other','external',?)", (str(base / "prior-unrelated"),))
        self.old.execute("INSERT INTO workflows (id,project_id,name,folder_path) VALUES('w','p','example','/')")
        self.old.execute("INSERT INTO executions (id,workflow_id,status,result_path) VALUES('e','w','completed',?)", (str(self.before / "result.json"),))
        self.old.executescript("""
            INSERT INTO recording_sessions (id) VALUES('r');
            INSERT INTO timeline_entries (id,type,timestamp,session_id,page_id,sequence) VALUES('0','action',CURRENT_TIMESTAMP,'r','page',1);
            INSERT INTO schedules(id,workflow_id,name,cron_expression) VALUES('s','w','daily','0 12 * * *');
            UPDATE schedules SET is_active = 1;
            INSERT INTO credit_usage(id,user_identity,billing_month,total_credits_used) VALUES('u','local-test','2026-10',17);
            INSERT INTO operation_log(id,user_identity,operation_type,credits_charged) VALUES('o','local-test','review',17);
            CREATE TABLE monetization_usage_outbox(status TEXT);
            INSERT INTO monetization_usage_outbox VALUES('pending'),('delivered');
        """)

    def migrate(self):
        return build(self.target, self.source, self.candidate, self.before, self.after)

    def test_wal_snapshot_preserves_evidence_without_authority(self):
        report = self.migrate()
        self.assertEqual(report['billing_attempts_left_with_source'], 1)
        self.assertEqual(report['unresolved_results'], 0)
        self.assertEqual(report['expired_device_turns'], 1)
        self.assertEqual(report['recording_markers_closed'], 1)
        self.assertEqual(self.candidate.stat().st_mode & 0o777, 0o600)
        with closing(sqlite3.connect(self.candidate)) as db:
            def row(sql):
                return db.execute(sql).fetchone()
            self.assertEqual(row('SELECT state,lease_token FROM device_control_sessions'), ('expired',''))
            self.assertEqual(row('SELECT status FROM recording_sessions'), ('closed',))
            self.assertEqual(row('SELECT session_id FROM timeline_entries'), ('r',))
            self.assertEqual(row('SELECT is_active FROM schedules'), (0,))
            self.assertEqual(row('SELECT result_path FROM executions'), (str(self.after/'result.json'),))
            self.assertEqual(row("SELECT folder_path FROM projects WHERE id='other'"), (str(self.after.parent/'prior-unrelated'),))
            self.assertEqual(row("SELECT total_credits_used FROM credit_usage"), (17,))
            self.assertEqual(row("SELECT credits_charged FROM operation_log"), (17,))
            self.assertIsNone(row("SELECT 1 FROM sqlite_master WHERE name='monetization_usage_outbox'"))
            self.assertIsNone(row("PRAGMA foreign_key_check"))
        self.assertEqual(self.old.execute("SELECT is_active FROM schedules").fetchone(), (1,))
        self.assertEqual(self.owner.execute("SELECT state FROM device_control_sessions").fetchone(), ('held',))
        with self.assertRaises(FileExistsError):
            self.migrate()

    def test_conflicts_never_publish_partial_output(self):
        for sql, reason in [
            ("UPDATE executions SET status='running'", 'unfinished'),
            ("UPDATE executions SET result_path='../secret'", 'Unsafe path'),
            ("ALTER TABLE workflows ADD COLUMN unrecognized TEXT", 'Unrecognized source'),
            ("CREATE TABLE new_evidence(a TEXT); INSERT INTO new_evidence VALUES('one')", 'migration policy'),
        ]:
            with self.subTest(reason=reason):
                # SQLite savepoints cannot span the snapshot reader. Rebuild
                # the source after each committed mutation instead.
                saved = self.old.serialize()
                self.old.executescript(sql)
                self.old.close()
                with self.assertRaisesRegex(ValueError,reason):
                    self.migrate()
                self.assertFalse(self.candidate.exists())
                self.source.write_bytes(saved)
                self.old=sqlite3.connect(self.source)
                self.addCleanup(self.old.close)

    def test_live_device_turn_and_nested_roots_are_rejected(self):
        with self.assertRaisesRegex(ValueError,'disjoint'):
            build(self.target,self.source,self.candidate,self.before,self.before/'new')
        self.owner.execute("UPDATE device_control_sessions SET expires_at='2099-05-01T01:00:00Z'")
        self.owner.commit()
        with self.assertRaisesRegex(ValueError,'current device'):
            self.migrate()
        self.assertFalse(self.candidate.exists())
