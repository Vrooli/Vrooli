"""Recovery checks use only synthetic, unmounted project and recording trees."""
from contextlib import closing
from pathlib import Path
import sqlite3
import tempfile
import unittest
import uuid

from import_browser import SCHEMAS
from verify_recovery import digest, verify


class RecordingRestore(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        root = Path(temp.name).resolve()
        self.db = root / "copy.db"
        self.original = root / "original"
        self.projects = root / "projects"
        self.projects.mkdir()
        self.recordings = root / "recordings"
        key = str(uuid.uuid4())
        folder = self.recordings / key
        folder.mkdir(parents=True)
        self.result = folder / "result.json"
        self.result.write_text("{}")
        self.timeline = folder / "timeline.proto.json"
        self.timeline.write_text("{}")
        result_path = self.original / "recordings" / key / "result.json"
        with closing(sqlite3.connect(self.db)) as db:
            native = SCHEMAS.parents[1] / "internal"
            for schema in (native / "control", native / "workbench", SCHEMAS / "core", SCHEMAS / "recording"):
                db.executescript((schema / "schema.sql").read_text())
            db.execute("INSERT INTO workflows(id,name,folder_path) VALUES('w','One','/__adhoc')")
            db.execute("INSERT INTO executions(id,workflow_id,status,result_path) VALUES(?,'w','completed',?)",
                       (key, str(result_path)))
            db.commit()
        self.db.chmod(0o600)
        self.expected = digest(self.db)

    def check_copy(self, outcome):
        report = verify(self.db, self.expected, self.original, self.projects, self.recordings)
        self.assertEqual(report["status"], outcome)
        self.assertEqual(digest(self.db), self.expected)
        return report["references"]

    def test_full_timeline_is_checked_even_when_the_summary_exists(self):
        self.assertEqual(self.check_copy("references_checked")["timelines"], {"present": 1})
        self.timeline.write_bytes(b"")
        self.assertEqual(self.check_copy("review_required")["timelines"], {"empty": 1})
        self.timeline.unlink()
        self.assertEqual(self.check_copy("review_required")["timelines"], {"missing": 1})
        self.timeline.symlink_to(self.result)
        self.assertEqual(self.check_copy("review_required")["timelines"], {"unsafe": 1})

    def test_timeline_only_is_not_full_recovery(self):
        self.result.unlink()
        self.assertEqual(self.check_copy("review_required")["executions"], {"timeline_only": 1})
        self.assertFalse(self.result.exists())

    def test_active_schedules_and_historical_markers_are_independent(self):
        with closing(sqlite3.connect(self.db)) as db:
            db.execute("INSERT INTO workbench_jobs(owner,id,revision,spec,active,remaining) VALUES('o','j',1,'{}',1,2)")
            db.execute("INSERT INTO workbench_job_runs(owner,id,job_id,revision,spec,due_at,expires_at,status) "
                       "VALUES('o','r','j',1,'{}',10,20,'pending')")
            db.execute("CREATE TABLE schedules(is_active INTEGER)")
            db.execute("INSERT INTO schedules VALUES(0)")
            db.commit()
        self.expected = digest(self.db)
        markers = verify(self.db, self.expected, self.original, self.projects, self.recordings)["active_markers"]
        self.assertEqual(markers["schedules"], 0)
        self.assertEqual(markers["workbench_jobs"], 1)
        self.assertEqual(markers["workbench_job_runs"], 1)
        self.check_copy("review_required")

    def test_reject_changed_snapshot(self):
        self.expected = "0" * 64
        with self.assertRaisesRegex(ValueError, "digest"):
            verify(self.db, self.expected, self.original, self.projects, self.recordings)
