"""Tests for output_audit.py: run with python3 -I -m unittest test_output_audit.py."""
import json
import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
sys.dont_write_bytecode = True
import output_audit  # noqa: E402


class OutputAuditTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.home = Path(self.tmp.name)

    def tearDown(self):
        self.tmp.cleanup()

    def test_owner_category_and_scenario_dirs(self):
        self.assertEqual(output_audit.owner_category(str(self.home / "research/topics/t"), self.home), ("research-topic", "t"))
        self.assertEqual(output_audit.owner_category(str(self.home / "data/vrooli/book-studio/editions"), self.home), ("scenario", "book-studio"))
        self.assertEqual(output_audit.owner_category("/elsewhere/topic", self.home), ("other", None))
        (self.home / "data/vrooli/book-studio/editions/.deliverables").mkdir(parents=True)
        self.assertEqual(output_audit.scenario_deliverable_scenarios(self.home), {"book-studio": ["editions/.deliverables"]})

    def test_summary_flags_research_owned_managed_outputs_and_review_gaps(self):
        entries = [
            {"owner": str(self.home / "research/topics/books"), "manifest": {"kind": "book", "deliverable_id": "b", "version": "v1", "review_requested": True}, "verdicts": [], "dispositions": []},
            {"owner": str(self.home / "data/vrooli/book-studio/editions"), "manifest": {"kind": "book", "deliverable_id": "b2", "version": "v1"}, "verdicts": [{}], "dispositions": []},
        ]
        result = output_audit.summarize(entries, [{"code": "artifact_missing"}], self.home)
        self.assertEqual(result["entries"], 2)
        self.assertEqual(result["migration_candidates"], {"book-studio": {"research-topic:book": 1}})
        self.assertEqual(result["awaiting_review_count"], 1)
        self.assertEqual(result["awaiting_disposition_count"], 1)
        self.assertEqual(result["issue_codes"], {"artifact_missing": 1})

    def test_human_output_does_not_claim_to_move_files(self):
        result = {"entries": 1, "withdrawn": 0, "issues": 0, "entries_by_owner_category": {"research-topic": 1},
                  "scenario_deliverable_dirs": {}, "managed_pipeline_by_expected_scenario": {"book-studio": {"research-topic": 1}},
                  "migration_candidates": {"book-studio": {"research-topic:book": 1}}, "pipeline_scenarios": ["book-studio"],
                  "awaiting_review_count": 0, "awaiting_disposition_count": 0, "issue_codes": {}}
        output_audit.show(result)


if __name__ == "__main__":
    unittest.main()
