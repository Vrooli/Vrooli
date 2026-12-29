"""Tests for the Prose Studio review ledger view over the shared records."""
from __future__ import annotations

import json
from pathlib import Path
import sys
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import review_ledger as ledger  # noqa: E402

records, assessment = ledger._imports()

BODY = ("Hi there - this is a specific, useful note that clears every mechanical gate and reads "
        "like a real person wrote it for exactly one recipient who asked for help, with enough "
        "substance to be worth reading and nothing that needs a placeholder.\n")


class ReviewLedgerTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.owner = Path(self.temp.name) / "owner"
        self.owner.mkdir()
        (self.owner / "v1.md").write_text(BODY, encoding="utf-8")
        records.register(self.owner, {
            "deliverable_id": "outreach-demo-001", "version": "v1", "at": "2026-12-18", "path": "v1.md",
            "kind": "copy", "title": "Outreach first message · DEMO-001",
            "summary": "A first-touch outreach message awaiting review.",
            "review_requested": True, "review_prompt": "Would you send this?",
            "provenance": {"source": "content-desk-outreach", "ref": "packet.md"}})

    def score(self):
        config = assessment.Config.load()
        assessment.run_sensors(records.scan([self.owner])["entries"], config, apply=True)

    def test_lists_the_copy_with_its_number_and_open_findings(self):
        self.score()
        payload = ledger.build(self.owner)
        self.assertEqual(payload["count"], 1)
        item = payload["items"][0]
        self.assertEqual(item["deliverable_id"], "outreach-demo-001")
        self.assertEqual(item["number"]["basis"], "check")
        self.assertIsNotNone(item["number"]["n"])
        self.assertFalse(item["number"]["confident"])
        self.assertTrue(any(row["finding"] == "candidate's number is provisional" for row in item["open"]))
        self.assertIn("critic:prose-reader-v1", payload["trust"])

    def test_show_returns_the_exact_text_and_parts(self):
        self.score()
        item = ledger.show(self.owner, "outreach-demo-001")
        self.assertIn("specific, useful note", item["copy"])
        with self.assertRaisesRegex(ValueError, "flags changed"):
            ledger.record_verdict(self.owner, {"deliverable_id": "outreach-demo-001", "version": "v1",
                                             "review_binding": "outdated"})
        self.assertEqual(item["sha256"], records.scan([self.owner])["entries"][0]["manifest"]["sha256"])

    def test_records_an_operator_verdict_and_the_number_follows(self):
        self.score()
        entry = records.scan([self.owner])["entries"][0]
        ledger.record_verdict(self.owner, {
            "deliverable_id": "outreach-demo-001", "version": "v1", "sha256": entry["manifest"]["sha256"],
            "decision": "rate_only", "source": "hub", "ref": "review-demo-1", "at": "2026-12-18T05:00:00Z",
            "judge": "operator", "score": 8, "aspect": "prose"})
        item = ledger.show(self.owner, "outreach-demo-001")
        self.assertEqual(item["aspects"]["prose"]["basis"], "operator")
        self.assertEqual(item["aspects"]["prose"]["n"], 8)
        self.assertTrue(item["aspects"]["prose"]["confident"])

    def test_owners_come_from_the_shared_registry(self):
        rows = {row["id"]: row for row in ledger.owners()}
        self.assertIn("prose-studio", rows)
        self.assertEqual(rows["prose-studio"]["kind"], "scenario")

    def test_records_a_process_finding_and_a_part_finding(self):
        self.score()
        entry = records.scan([self.owner])["entries"][0]
        ledger.record_verdict(self.owner, {
            "deliverable_id": "outreach-demo-001", "version": "v1", "sha256": entry["manifest"]["sha256"],
            "decision": "feedback_only", "source": "hub", "ref": "review-demo-process", "at": "2026-12-18T05:01:00Z",
            "judge": "operator", "owner": "prose-studio", "note": "Cold openers like this read flat in general.",
            "parts": [{"kind": "passage", "ref": "passage-abc", "quote": "a specific, useful note"}]})
        item = ledger.show(self.owner, "outreach-demo-001")
        finding = item["verdicts"][0]
        self.assertEqual(finding["owner"], "prose-studio")
        self.assertEqual(finding["parts"][0]["kind"], "passage")
        self.assertEqual(finding["parts"][0]["quote"], "a specific, useful note")

    def test_show_reports_reviewer_and_rejects_stale_binding(self):
        self.score()
        item = ledger.show(self.owner, "outreach-demo-001")
        self.assertEqual(item["reviewer"], "prose-studio")

    def test_recorded_verdict_never_resolves_related_flags(self):
        self.score()
        (self.owner / "v1b.md").write_text(BODY, encoding="utf-8")
        records.register(self.owner, {
            "deliverable_id": "outreach-demo-002", "version": "v1", "at": "2026-12-18", "path": "v1b.md",
            "kind": "copy", "title": "Related draft", "summary": "A related draft.",
            "provenance": {"source": "content-desk-outreach", "ref": "packet2.md"}})
        ledger.propagate(self.owner, "outreach-demo-001", "prose", ["outreach-demo-002"],
                         by="prose-studio", severity="high", ref="verdict-9")
        before = ledger.show(self.owner, "outreach-demo-002")
        self.assertEqual(len(before["flags"]), 1)
        entry = next(row for row in records.scan([self.owner])["entries"]
                     if row["manifest"]["deliverable_id"] == "outreach-demo-002")
        ledger.record_verdict(self.owner, {
            "deliverable_id": "outreach-demo-002", "version": "v1",
            "sha256": entry["manifest"]["sha256"], "review_binding": before["review_binding"],
            "decision": "rate_only", "source": "hub", "ref": "review-after-flag",
            "at": "2026-12-18T05:01:00Z", "judge": "operator", "score": 8, "aspect": "overall"})
        after = ledger.show(self.owner, "outreach-demo-002")
        self.assertEqual(len(after["flags"]), 1)
        self.assertTrue(any(row["finding"] == "related work flagged" for row in after["open"]))

    def test_propagate_flags_a_related_draft_through_the_shared_writer(self):
        (self.owner / "v1b.md").write_text(BODY, encoding="utf-8")
        records.register(self.owner, {
            "deliverable_id": "outreach-demo-002", "version": "v1", "at": "2026-12-18", "path": "v1b.md",
            "kind": "copy", "title": "Related draft", "summary": "A related draft.",
            "provenance": {"source": "content-desk-outreach", "ref": "packet2.md"}})
        written = ledger.propagate(self.owner, "outreach-demo-001", "prose", ["outreach-demo-002"],
                                   by="prose-studio", severity="high", ref="verdict-9")
        self.assertEqual(len(written), 1)
        item = ledger.show(self.owner, "outreach-demo-002")
        self.assertEqual(len(item["flags"]), 1)
        self.assertEqual(item["flags"][0]["from"]["deliverable_id"], "outreach-demo-001")
        self.assertTrue(any(row["finding"] == "related work flagged" for row in item["open"]))


if __name__ == "__main__":
    unittest.main()
