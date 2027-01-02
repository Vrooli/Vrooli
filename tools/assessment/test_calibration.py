"""Critic calibration: a brief is run over planted defects, earns trust, and its number closes work without the operator."""
from __future__ import annotations

from pathlib import Path
import shutil
import sys
import tempfile
import unittest

HERE = Path(__file__).resolve().parent
for tool in (HERE, HERE.parent / "deliverable-records"):
    if str(tool) not in sys.path:
        sys.path.insert(0, str(tool))

import assessment  # noqa: E402
import calibrate  # noqa: E402
import deliverable_records as records  # noqa: E402

COPY = ("Hi Sam - your last note about the billing export stuck with me. I built a small tool that turns a messy "
        "invoice CSV into a one-page summary, and I ran it on the two sample files you shared. Would a ten-minute "
        "call this week be useful to see if it fits how you work?\n")


class ReferenceCriticTests(unittest.TestCase):
    def test_the_reference_critic_finds_every_planted_defect(self):
        row = calibrate.calibrate("critic:prose-reader-v1", ["python3", "tools/assessment/critics/prose_reader_v1.py"],
                                  HERE / "fixtures" / "prose.json")
        self.assertGreaterEqual(row["planted"], 3)
        self.assertEqual(row["found"], row["planted"])
        self.assertTrue(row["trusted"])

    def test_the_book_critic_calibrates_the_same_way(self):
        row = calibrate.calibrate("critic:book-reader-v1", ["python3", "tools/assessment/critics/book_reader_v1.py"],
                                  HERE / "fixtures" / "book.json")
        self.assertGreaterEqual(row["planted"], 3)
        self.assertEqual(row["found"], row["planted"])
        self.assertTrue(row["trusted"])

    @unittest.skipUnless(shutil.which("ffmpeg") and shutil.which("ffprobe"), "ffmpeg/ffprobe not installed")
    def test_the_film_critic_calibrates_from_generated_fixtures(self):
        row = calibrate.calibrate("critic:film-viewer-v1", ["python3", "tools/assessment/critics/film_viewer_v1.py"],
                                  HERE / "fixtures" / "film.json")
        self.assertGreaterEqual(row["planted"], 3)
        self.assertEqual(row["found"], row["planted"])
        self.assertTrue(row["trusted"])

    def test_the_web_critic_calibrates_the_same_way(self):
        row = calibrate.calibrate("critic:web-reviewer-v1", ["python3", "tools/assessment/critics/web_reviewer_v1.py"],
                                  HERE / "fixtures" / "web.json")
        self.assertGreaterEqual(row["planted"], 3)
        self.assertEqual(row["found"], row["planted"])
        self.assertTrue(row["trusted"])

    def test_calibration_makes_the_critic_trusted(self):
        config = assessment.Config.load()
        # The committed calibration.json is loaded by Config, so the prose critic is trusted with no operator.
        report = assessment.trust([], config)
        critic = report["critics"]["critic:prose-reader-v1"]
        self.assertEqual(critic["basis"], "seeded")
        self.assertTrue(critic["trusted"])

    def test_an_explicit_seeded_argument_still_overrides(self):
        config = assessment.Config.load()
        report = assessment.trust([], config, {})
        self.assertFalse(report["critics"]["critic:prose-reader-v1"]["trusted"])


class VersionGateTests(unittest.TestCase):
    """A failed check is a gate on the whole version: it caps a critic's number even on another aspect."""

    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.owner = Path(temp.name) / "owner"
        self.owner.mkdir()
        (self.owner / "copy.md").write_text(COPY, encoding="utf-8")
        self.entry = records.register(self.owner, {
            "deliverable_id": "copy-one", "version": "v1", "at": "2026-12-18", "path": "copy.md", "kind": "copy",
            "title": "Copy", "summary": "A draft.", "provenance": {"source": "owner", "ref": "RETURN.md"}})
        self.config = assessment.Config.load()

    def critic(self, aspect, score):
        records.record_verdict(self.owner, {
            "deliverable_id": "copy-one", "version": "v1", "sha256": self.entry["sha256"], "decision": "rate_only",
            "judge": "critic:prose-reader-v1", "source": "critic-file", "ref": f"card-{aspect}", "at": "2026-12-18T05:00:00Z",
            "aspect": aspect, "score": score})

    def check(self, aspect, score):
        records.record_verdict(self.owner, {
            "deliverable_id": "copy-one", "version": "v1", "sha256": self.entry["sha256"], "decision": "rate_only",
            "judge": "critic:check-tokens", "source": "critic-file", "ref": f"chk-{aspect}", "at": "2026-12-18T05:01:00Z",
            "aspect": aspect, "score": score})

    def assess(self):
        entry = records.scan([self.owner])["entries"][0]
        return assessment.assess_entry(entry, self.config, assessment.trust([entry], self.config))

    def test_a_passing_check_lets_the_critic_close(self):
        self.critic("overall", 10)
        result = self.assess()
        self.assertEqual(result["overall"]["basis"], "critic")
        self.assertTrue(result["can_close"])

    def test_a_failed_check_on_another_aspect_caps_the_critic(self):
        self.critic("overall", 9)
        self.check("mechanics", 4)  # failed (pass_at 10), different aspect
        result = self.assess()
        self.assertEqual(result["overall"]["basis"], "check")
        self.assertEqual(result["overall"]["n"], 4)
        self.assertFalse(result["can_close"])


class CritiqueTests(unittest.TestCase):
    """Running a declared critic brief over a version records its score as a critic verdict."""

    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.owner = Path(temp.name) / "owner"
        self.owner.mkdir()
        (self.owner / "copy.md").write_text(COPY, encoding="utf-8")
        self.entry = records.register(self.owner, {
            "deliverable_id": "copy-one", "version": "v1", "at": "2026-12-18", "path": "copy.md", "kind": "copy",
            "title": "Copy", "summary": "A draft.", "provenance": {"source": "owner", "ref": "RETURN.md"}})

    def test_the_brief_is_run_and_its_score_recorded(self):
        registry = {"critic:prose-reader-v1": {"command": ["python3", "tools/assessment/critics/prose_reader_v1.py"],
                                               "aspect": "overall"}}
        config = assessment.Config.load()
        rows = assessment.critique(records.scan([self.owner])["entries"], config, registry, apply=True)
        self.assertEqual(len(rows), 1)
        self.assertEqual(rows[0]["score"], 10)
        self.assertEqual(rows[0]["result"], "recorded")
        entry = records.scan([self.owner])["entries"][0]
        self.assertTrue(any(records.judge_of(e) == "critic:prose-reader-v1" for e in entry["critiques"]))
        # Idempotent: a second run records nothing new.
        again = assessment.critique(records.scan([self.owner])["entries"], config, registry, apply=True)
        self.assertEqual(again[0]["result"], "already recorded")


class DisagreementTests(unittest.TestCase):
    """The operator's ratings show where a critic ordered versions the other way, so its brief can be fixed."""

    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.owner = Path(temp.name) / "owner"
        self.owner.mkdir()
        self.shas = {}
        for version in ("v1", "v2"):
            (self.owner / f"{version}.md").write_text(COPY + version, encoding="utf-8")
            entry = records.register(self.owner, {
                "deliverable_id": "work", "version": version, "at": "2026-12-1" + version[-1], "path": f"{version}.md",
                "kind": "copy", "title": "Work", "summary": "A draft.",
                "provenance": {"source": "owner", "ref": "RETURN.md"}})
            self.shas[version] = entry["sha256"]

    def verdict(self, version, ref, score, judge):
        records.record_verdict(self.owner, {
            "deliverable_id": "work", "version": version, "sha256": self.shas[version], "decision": "rate_only",
            "judge": judge, "source": "critic-file" if judge != "operator" else "hub", "ref": ref,
            "at": f"2026-12-1{version[-1]}T05:00:00Z", "aspect": "overall", "score": score})

    def test_a_critic_that_reverses_the_operator_is_reported(self):
        self.verdict("v1", "op1", 4, "operator")
        self.verdict("v2", "op2", 9, "operator")
        self.verdict("v1", "c1", 9, "critic:prose-reader-v1")
        self.verdict("v2", "c2", 4, "critic:prose-reader-v1")
        entries = records.scan([self.owner])["entries"]
        gaps = assessment.disagreements(entries, "critic:prose-reader-v1")
        self.assertEqual(len(gaps), 1)
        self.assertEqual(gaps[0]["operator_better"], "v2")
        self.assertEqual(gaps[0]["operator_worse"], "v1")

    def test_a_critic_that_agrees_is_not_reported(self):
        self.verdict("v1", "op1", 4, "operator")
        self.verdict("v2", "op2", 9, "operator")
        self.verdict("v1", "c1", 3, "critic:prose-reader-v1")
        self.verdict("v2", "c2", 8, "critic:prose-reader-v1")
        entries = records.scan([self.owner])["entries"]
        self.assertEqual(assessment.disagreements(entries, "critic:prose-reader-v1"), [])


if __name__ == "__main__":
    unittest.main()