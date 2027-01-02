"""Tests for the actionable gap worklist (`model.py gaps`). Run: python3 -I test_gaps.py."""

from __future__ import annotations

import io
import json
from contextlib import redirect_stdout
from pathlib import Path
import shutil
import sys
import tempfile
import unittest

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).resolve().parent))
import model  # noqa: E402

DATA = Path(__file__).resolve().parent / "testdata" / "model"
KINDS = {"run-check", "bind-check", "climb-tier", "climb-critic", "measure-reading", "not-started",
         "route-measurement", "blocked", "source-file", "topic-gap", "other"}


class GapsCommand(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.home = Path(self.tmp.name)
        (self.home / "cohorts").mkdir()
        shutil.copytree(DATA, self.home / "topics")

    def run_gaps(self, *args):
        out = io.StringIO()
        with redirect_stdout(out):
            code = model.main(["gaps", "--home", str(self.home), *args, "--json"])
        return code, json.loads(out.getvalue())

    def test_gap_worklist_counts_actions_and_groups_blocks(self):
        code, result = self.run_gaps("--topic", "niche-book-production")
        self.assertEqual(code, 0)
        self.assertEqual(result["total"], sum(r["count"] for r in result["by_action"]))
        self.assertEqual(result["by_topic"][0]["topic"], "niche-book-production")
        self.assertEqual(result["by_topic"][0]["total"], result["total"])
        kinds = {row["action"] for row in result["by_action"]}
        self.assertTrue(kinds <= KINDS, kinds)
        self.assertIn("bind-check", kinds)
        actions = result["by_topic"][0]["actions"]
        self.assertEqual(sum(1 for a in actions if a["kind"] == "bind-check"),
                         next(r["count"] for r in result["by_action"] if r["action"] == "bind-check"))

    def test_paused_topic_does_not_report_route_measurement_gaps(self):
        topic = "ai-video-production-and-funnels"
        path = self.home / "topics" / topic / "model" / "MODEL.json"
        model_json = json.loads(path.read_text(encoding="utf-8"))
        model_json["capabilities"][0]["routes"].append({"id": "unmeasured-tts", "name": "Unmeasured", "tool": "test", "blocked_by": []})
        for ws in model_json["workstreams"]:
            ws["state"] = "paused"
        path.write_text(json.dumps(model_json, indent=2), encoding="utf-8")
        code, result = self.run_gaps("--topic", topic)
        self.assertEqual(code, 0)
        kinds = {row["action"] for row in result["by_action"]}
        self.assertNotIn("route-measurement", kinds)
        for ws in model_json["workstreams"]:
            ws["state"] = "open"
        path.write_text(json.dumps(model_json, indent=2), encoding="utf-8")
        code, result = self.run_gaps("--topic", topic)
        self.assertEqual(code, 0)
        self.assertIn("route-measurement", {row["action"] for row in result["by_action"]})

    def test_gap_worklist_reads_all_topics_and_prints_a_summary(self):
        out = io.StringIO()
        with redirect_stdout(out):
            code = model.main(["gaps", "--home", str(self.home), "--json"])
        result = json.loads(out.getvalue())
        self.assertEqual(code, 0)
        self.assertGreaterEqual(len(result["by_topic"]), 2)
        self.assertEqual(result["total"], sum(t["total"] for t in result["by_topic"]))
        out = io.StringIO()
        with redirect_stdout(out):
            code = model.main(["gaps", "--home", str(self.home)])
        self.assertEqual(code, 0)
        self.assertIn("open model gaps", out.getvalue())
        self.assertIn("Run `model.py gaps", out.getvalue())


if __name__ == "__main__":
    unittest.main()
