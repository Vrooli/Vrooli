"""A related-work flag opens a routed worklist row on the target, and closes on dismissal or its own evidence."""
from __future__ import annotations

from pathlib import Path
import sys
import tempfile
import unittest

HERE = Path(__file__).resolve().parent
for tool in (HERE, HERE.parent / "deliverable-records"):
    if str(tool) not in sys.path:
        sys.path.insert(0, str(tool))

import assessment  # noqa: E402
import deliverable_records as records  # noqa: E402


class FlagWorklistTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.owner = Path(self.temp.name) / "owner"
        self.owner.mkdir()
        self.target_body = ("Hi there - a specific, useful note that clears every mechanical gate and reads like a "
                            "person wrote it for exactly one recipient who asked for help, with enough substance to "
                            "be worth reading and nothing that needs a placeholder.\n")
        (self.owner / "target.md").write_text(self.target_body, encoding="utf-8")
        self.target = records.register(self.owner, {
            "deliverable_id": "target-copy", "version": "v1", "at": "2026-12-18", "path": "target.md",
            "kind": "copy", "title": "Target copy", "summary": "A draft.", "review_requested": True,
            "provenance": {"source": "owner", "ref": "RETURN.md"}})
        self.config = assessment.Config.load()

    def entries(self):
        return records.scan([self.owner])["entries"]

    def rows(self):
        entries = self.entries()
        trust = assessment.trust(entries, self.config)
        return assessment.worklist(entries, self.config, trust)

    def test_a_flag_opens_a_routed_row_and_a_dismissal_closes_it(self):
        flag = records.record_flag(self.owner, {
            "deliverable_id": "target-copy", "version": "v1", "aspect": "prose",
            "from": {"deliverable_id": "source-copy", "version": "v1", "ref": "v-1"},
            "severity": "high", "by": "critic:prose-reader-v1", "at": "2026-12-18T05:00:00Z"})
        rows = self.rows()
        flagged = [r for r in rows if r["finding"] == "related work flagged"]
        self.assertEqual(len(flagged), 1)
        self.assertEqual(flagged[0]["severity"], "high")
        self.assertEqual(flagged[0]["owner"], "prose-studio")
        records.record_dismissal(self.owner, {
            "deliverable_id": "target-copy", "version": "v1", "flag_id": flag["id"],
            "by": "prose-studio", "note": "Does not share the defect.", "at": "2026-12-18T05:05:00Z"})
        self.assertEqual([r for r in self.rows() if r["finding"] == "related work flagged"], [])

    def test_a_confident_number_on_the_aspect_closes_the_flag(self):
        records.record_flag(self.owner, {
            "deliverable_id": "target-copy", "version": "v1", "aspect": "prose",
            "from": {"deliverable_id": "source-copy", "version": "v1", "ref": "v-1"},
            "severity": "medium", "by": "critic:prose-reader-v1", "at": "2026-12-18T05:00:00Z"})
        self.assertTrue([r for r in self.rows() if r["finding"] == "related work flagged"])
        records.record_verdict(self.owner, {
            "deliverable_id": "target-copy", "version": "v1", "sha256": self.target["sha256"],
            "decision": "rate_only", "source": "hub", "ref": "review-1", "at": "2026-12-18T05:10:00Z",
            "judge": "operator", "score": 9, "aspect": "prose"})
        self.assertEqual([r for r in self.rows() if r["finding"] == "related work flagged"], [])

    def test_a_provisional_number_does_not_close_the_flag(self):
        records.record_flag(self.owner, {
            "deliverable_id": "target-copy", "version": "v1", "aspect": "mechanics",
            "from": {"deliverable_id": "source-copy", "version": "v1", "ref": "v-1"},
            "severity": "medium", "by": "critic:prose-reader-v1", "at": "2026-12-18T05:00:00Z"})
        # A mechanical check only steers; it never closes a flag.
        assessment.run_sensors(self.entries(), self.config, apply=True)
        self.assertTrue([r for r in self.rows() if r["finding"] == "related work flagged"])


if __name__ == "__main__":
    unittest.main()
