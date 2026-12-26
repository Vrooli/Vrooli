"""Tests for the supervisor's research/plan-health program (research home `programs/`).

Runs the program through Program Runtime's own standalone runner, the path research takes when
Program Runtime is down. Skipped where that home or runner is absent (another machine).
"""
import datetime as dt
import json
import sys
import tempfile
import unittest
from pathlib import Path

sys.dont_write_bytecode = True
REPO = Path(__file__).resolve().parents[5]
RUNNER = REPO / "scenarios" / "program-runtime" / "kernel" / "host"
PROGRAM = Path.home() / ".vrooli" / "research" / "programs" / "plan-health.json"
OLD = (dt.date.today() - dt.timedelta(days=40)).isoformat()

MISSION = """# T

Mode: build

## Operator intent (verbatim)

> Build T.

## End state

T works end to end.
"""
MODEL = {
    "schema": "research-desk.topic-model/v1",
    "topic": "planned",
    "workstreams": [
        {"id": "T1", "state": "open", "brief": "work/T1-api/BRIEF.md",
         "blocked_by": [{"what": "Capture breaks", "owner": "owner", "since": OLD}]},
        {"id": "T2", "state": "open", "brief": "work/T2/BRIEF.md"},
        {"id": "T3", "state": "landed"},
        {"id": "T9", "state": "open", "brief": "work/T9-ghost/BRIEF.md"},
    ],
}
@unittest.skipUnless(PROGRAM.is_file() and (RUNNER / "standalone.py").is_file(), "plan-health program or runner absent")
class PlanHealthTest(unittest.TestCase):
    def setUp(self):
        sys.path.insert(0, str(RUNNER))
        import standalone  # noqa: E402
        self.standalone = standalone
        self.tmp = tempfile.TemporaryDirectory()
        self.home = Path(self.tmp.name)
        for name in ("planned", "bare"):
            (self.home / "topics" / name).mkdir(parents=True)
            (self.home / "topics" / name / "MISSION.md").write_text(MISSION)
        (self.home / "topics" / "planned" / "model").mkdir()
        (self.home / "topics" / "planned" / "model" / "MODEL.json").write_text(json.dumps(MODEL))
        work = self.home / "topics" / "planned" / "work"
        (work / "T1-api").mkdir(parents=True)
        (work / "T1-api" / "BRIEF.md").write_text("brief")
        (self.home / "topics" / "planned" / "INBOX.md").write_text(f"# Inbox\n\n### {OLD}T05:00Z · from supervisor · priority\nDo X first.\n")

    def tearDown(self):
        self.tmp.cleanup()

    def run_program(self, **inputs):
        contract = json.loads(PROGRAM.read_text())
        text, envelope = self.standalone.execute(str(PROGRAM.with_suffix(".py")), {"research_root": str(self.home), **inputs}, contract)
        return envelope or json.loads(text.strip().splitlines()[-1])

    def test_reads_open_workstreams_and_briefs_from_the_model(self):
        e = self.run_program()
        self.assertEqual(e["status"], "ok")
        s = e["signals"]
        self.assertEqual((s["topics"], s["without_model"], s["open_workstreams"]), (2, 1, 3))
        rows = {r["topic"]: r for r in s["attention"]}
        found = " | ".join(rows["planned"]["findings"])
        self.assertIn("no model/MODEL.json", rows["bare"]["findings"])
        self.assertIn("2 open workstreams with no brief written: T2, T9", found)
        self.assertEqual(s["open_without_brief"], 2)
        self.assertIn("1 blockers standing over 14 days or undated: T1: Capture breaks (owner)", found)
        self.assertIn("inbox holds 1 undrained entries, oldest 40 days", found)
        self.assertEqual(s["undrained_inbox"], 1)

    def test_every_open_workstream_brief_must_be_written(self):
        model = json.loads((self.home / "topics" / "planned" / "model" / "MODEL.json").read_text())
        model["workstreams"].insert(0, {"id": "T0", "state": "open", "brief": "work/T0-first/BRIEF.md"})
        (self.home / "topics" / "planned" / "model" / "MODEL.json").write_text(json.dumps(model))
        rows = {r["topic"]: r for r in self.run_program()["signals"]["attention"]}
        self.assertIn("3 open workstreams with no brief written: T0, T2, T9", " | ".join(rows["planned"]["findings"]))

    def test_a_retired_topic_is_not_read(self):
        model = json.loads((self.home / "topics" / "planned" / "model" / "MODEL.json").read_text())
        model["retired"] = {"on": "2026-11-15", "why": "done"}
        (self.home / "topics" / "planned" / "model" / "MODEL.json").write_text(json.dumps(model))
        self.assertEqual(self.run_program()["signals"]["topics"], 1)

    def test_rejects_a_relative_root(self):
        contract = json.loads(PROGRAM.read_text())
        _, e = self.standalone.execute(str(PROGRAM.with_suffix(".py")), {"research_root": "relative"}, contract)
        self.assertEqual(e["status"], "failed")


if __name__ == "__main__":
    unittest.main()
