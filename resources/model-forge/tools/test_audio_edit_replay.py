import json
import unittest

from audio_replay import compare_edits


class EditReplay(unittest.TestCase):
    def setUp(self):
        self.plan = dict(schema="model-forge.edit-replay/v1",
                         arms=dict(baseline="a"*64, candidate="b"*64), cases=[])
        self.rows = []

    def add(self, before, after, reference="Rose"):
        n = len(self.rows)
        query = dict(id=str(n), voice="alice", enrollment_sha256="e"*64,
                     mix_sha256=f"{n:064x}", selection_sha256="f"*64)
        self.plan["cases"].append(dict(**query, group="quiet", reference=reference, other="Red"))
        for arm, replacement in zip(("baseline", "candidate"), (before, after)):
            self.rows.append(dict(**query, arm=arm, route_sha256=self.plan["arms"][arm],
                                  replacement=replacement))

    def score(self):
        return compare_edits(self.plan, reversed(self.rows))["groups"]["quiet"]

    def test_more_correct_with_more_mistakes_is_rejected(self):
        self.add(None, "Rose")
        self.add(None, "Red")
        self.add("Blue", "rose")
        self.add(None, "Rose", reference=None)
        group = self.score()
        self.assertEqual((group["wins"], group["losses"]), (1, 0))
        self.assertEqual(group["new_wrong"], 3)
        self.assertEqual(group["removed_wrong"], 1)
        self.assertEqual(group["candidate"]["competitor"], 1)
        self.assertEqual(group["candidate"]["wrong"], 1)
        self.assertEqual(group["candidate"]["unsolicited"], 1)
        self.assertIn("more_errors", group["rejections"])
        report = json.dumps(compare_edits(self.plan, self.rows))
        for secret in ("Rose", "Blue", "Red", "alice"):
            self.assertNotIn(secret, report)

    def test_abstaining_on_every_request_is_not_a_win(self):
        self.add("Rose", None)
        self.add("Blue", None)
        group = self.score()
        self.assertIn("no_exact_gain", group["rejections"])
        self.assertEqual(group["losses"], 1)
        self.assertEqual(group["candidate"]["held"], 2)

    def test_bad_evidence(self):
        self.add(None, "Rose")
        for key in ("selection_sha256", "route_sha256", "mix_sha256", "enrollment_sha256", "voice", "replacement"):
            with self.subTest(key=key), self.assertRaises(ValueError):
                compare_edits(self.plan, [self.rows[0], dict(self.rows[1], **{key: " "})])
        for bad in (self.rows[:1], self.rows*2):
            with self.assertRaises(ValueError):
                compare_edits(self.plan, bad)

    def test_unchanged_error_and_changed_error_are_distinct(self):
        self.add("Blue", "Blue")
        self.add("Blue", "Red")
        self.add(None, "Rose")
        group = self.score()
        self.assertEqual((group["new_wrong"], group["removed_wrong"]), (1, 1))
        self.assertEqual(group["rejections"], ["incorrect_proposal"])

    def test_exact_gain_does_not_authorize_serving(self):
        self.add(None, "Rose")
        report = compare_edits(self.plan, self.rows)
        self.assertEqual(report["groups"]["quiet"]["rejections"], [])
        self.assertEqual(report["scope"], "offline_edit_diagnostic")

    def test_audit_distinguishes_hidden_losses_and_correct_abstention(self):
        self.add("Rose", None)
        self.add(None, "Rose")
        self.add("Blue", "Rose")
        self.add("Red", None, reference=None)
        report = compare_edits(self.plan, self.rows, audit=True)
        group = report["groups"]["quiet"]
        self.assertEqual(group["rejections"], ["lost_exact"])
        self.assertEqual((group["requests"], group["controls"]), (3, 1))
        self.assertEqual(group["candidate"]["held_requests"], 1)
        self.assertEqual(group["candidate"]["held_controls"], 1)
        self.assertEqual(report["cases"][0], dict(index=0, group="quiet", control=False,
                                                  baseline="exact", candidate="held", changed=True))
        self.assertNotIn("alice", json.dumps(report))

    def test_control_only_groups_require_silence_not_recognition_gains(self):
        self.add("Blue", None, reference=None)
        report = compare_edits(self.plan, self.rows, audit=True)
        self.assertEqual(report["groups"]["quiet"]["rejections"], [])
        self.assertEqual(report["rejections"], ["no_requested_edits"])

    def test_edit_check_cli_preserves_reports_and_returns_failure(self):
        import subprocess
        import sys
        import tempfile
        from pathlib import Path

        self.add(None, "Rose")
        with tempfile.TemporaryDirectory() as d:
            plan, rows = Path(d)/"plan", Path(d)/"rows"
            plan.write_text(json.dumps(self.plan))
            cmd = [sys.executable, str(Path(__file__).with_name("audio_replay.py")), str(plan), str(rows)]
            for text, status in (("Rose", 0), ("Red", 1)):
                self.rows[1]["replacement"] = text
                rows.write_text("".join(json.dumps(row)+"\n" for row in self.rows))
                result = subprocess.run(cmd + ["--check-edits"], capture_output=True, text=True)
                self.assertEqual(result.returncode, status, result.stderr)
                self.assertEqual(json.loads(result.stdout)["cases"][0]["changed"], True)
            legacy = subprocess.check_output(cmd)
            self.assertNotIn("cases", json.loads(legacy))
            rows.write_text(json.dumps(self.rows[0])+"\n")
            invalid = subprocess.run(cmd + ["--check-edits"], capture_output=True, text=True)
            self.assertEqual(invalid.returncode, 2)
            self.assertEqual(invalid.stdout, "")
            self.assertIn("missing paired request", invalid.stderr)
