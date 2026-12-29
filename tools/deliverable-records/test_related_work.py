"""Related-work flags: a finding on one version that opens work on another, and its dismissal."""
from __future__ import annotations

import json
from pathlib import Path
import sys
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import deliverable_records as records  # noqa: E402


class RelatedWorkTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.owner = Path(self.temp.name) / "owner"
        self.owner.mkdir()
        for identity, body in (("source-work", "The source draft with the defect.\n"),
                               ("target-work", "A related draft that may share the defect.\n")):
            (self.owner / f"{identity}.md").write_text(body, encoding="utf-8")
            records.register(self.owner, {
                "deliverable_id": identity, "version": "v1", "at": "2026-12-18", "path": f"{identity}.md",
                "kind": "copy", "title": identity, "summary": "A draft.",
                "provenance": {"source": "owner", "ref": "RETURN.md"}})

    def flag(self, **over):
        row = {"deliverable_id": "target-work", "version": "v1", "aspect": "prose",
               "from": {"deliverable_id": "source-work", "version": "v1", "ref": "verdict-1"},
               "severity": "high", "by": "critic:prose-reader-v1", "at": "2026-12-18T05:00:00Z"}
        row.update(over)
        return row

    def entry(self, identity):
        return next(e for e in records.scan([self.owner])["entries"]
                    if e["manifest"]["deliverable_id"] == identity)

    def test_a_flag_opens_related_work_and_carries_no_score(self):
        written = records.record_flag(self.owner, self.flag())
        self.assertEqual(written["id"], records._flag_name(records._flag(self.flag()))[:-5])
        target = self.entry("target-work")
        self.assertEqual(len(records.flags(target)), 1)
        self.assertEqual(records.flags(target)[0]["aspect"], "prose")
        self.assertFalse(records.flag_dismissed(target, records.flags(target)[0]))
        # A flag is not evidence: it never appears among the judgements the number is computed from.
        self.assertEqual(records.judgements(target), [])

    def test_the_source_version_carries_no_flag(self):
        records.record_flag(self.owner, self.flag())
        self.assertEqual(records.flags(self.entry("source-work")), [])

    def test_a_dismissal_closes_one_flag(self):
        written = records.record_flag(self.owner, self.flag())
        records.record_dismissal(self.owner, {
            "deliverable_id": "target-work", "version": "v1", "flag_id": written["id"],
            "by": "prose-studio", "note": "This draft does not share the source defect.", "at": "2026-12-18T05:05:00Z"})
        target = self.entry("target-work")
        self.assertTrue(records.flag_dismissed(target, records.flags(target)[0]))

    def test_recording_the_same_flag_twice_is_idempotent(self):
        first = records.record_flag(self.owner, self.flag())
        second = records.record_flag(self.owner, self.flag())
        self.assertEqual(first, second)
        self.assertEqual(len(records.flags(self.entry("target-work"))), 1)

    def test_an_unknown_severity_is_refused(self):
        with self.assertRaises(records.RecordError):
            records.record_flag(self.owner, self.flag(severity="critical"))

    def test_a_dismissal_needs_a_recorded_flag(self):
        with self.assertRaises(records.RecordError):
            records.record_dismissal(self.owner, {
                "deliverable_id": "target-work", "version": "v1", "flag_id": "0" * 64,
                "by": "prose-studio", "note": "no such flag", "at": "2026-12-18T05:05:00Z"})

    def test_parts_mark_a_finding_about_a_part_of_a_version(self):
        source = self.entry("source-work")
        records.record_verdict(self.owner, {
            "deliverable_id": "source-work", "version": "v1", "sha256": source["manifest"]["sha256"],
            "decision": "revise", "source": "hub", "ref": "verdict-1", "at": "2026-12-18T05:00:00Z",
            "note": "The second paragraph is weak.", "parts": [{"kind": "page", "ref": "22", "quote": "the second paragraph"}]})
        stored = self.entry("source-work")["verdicts"][0]
        self.assertEqual(stored["parts"], [{"kind": "page", "ref": "22", "quote": "the second paragraph"}])

    def test_duplicate_parts_are_refused(self):
        source = self.entry("source-work")
        with self.assertRaises(records.RecordError):
            records.record_verdict(self.owner, {
                "deliverable_id": "source-work", "version": "v1", "sha256": source["manifest"]["sha256"],
                "decision": "feedback_only", "source": "hub", "ref": "verdict-2", "at": "2026-12-18T05:00:00Z",
                "note": "twice", "parts": [{"kind": "page", "ref": "3"}, {"kind": "page", "ref": "3"}]})


if __name__ == "__main__":
    unittest.main()
