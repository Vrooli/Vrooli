import datetime as dt
import hashlib
import json
import os
import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import closeout  # noqa: E402
import packet  # noqa: E402
from test_mission_check import mission, write_topic  # noqa: E402


class CloseoutTest(unittest.TestCase):
    def test_archived_work_plan_is_readable_only_via_explicit_same_topic_history(self):
        index = self.home / "history/MOVED.json"
        index.parent.mkdir(exist_ok=True)
        old = "topics/alpha/work/README.md"
        dest = "topics/alpha/history/plan.md"
        (self.home / dest).parent.mkdir(exist_ok=True)
        (self.home / dest).write_text("preserved plan")
        (self.home / old).unlink(missing_ok=True)
        self.assertIsNone(closeout.historical_citation(self.home, old))
        for target in ("ATTENTION.md", "../other", "topics/alpha/history/../MISSION.md", dest):
            index.write_text(json.dumps({"moves": {old: target}}))
            self.assertEqual(closeout.historical_citation(self.home, old), dest if target == dest else None)
        self.assertFalse(closeout.evidence_file(self.home, old))
        (self.home / dest).unlink()
        (self.home / dest).symlink_to(self.home / "ATTENTION.md")
        self.assertIsNone(closeout.historical_citation(self.home, old))

    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.home = Path(temp.name)
        self.topic = write_topic(self.home, "alpha", mission())
        (self.home / "ATTENTION.md").write_text("# Attention\n\n## Actionable now\n", encoding="utf-8")
        self.folder = self.home / "cohorts" / "first"
        self.folder.mkdir(parents=True)
        self.start = dt.datetime(2026, 11, 30, 12, tzinfo=dt.timezone.utc)
        self.review = self.start + dt.timedelta(hours=4, minutes=5)
        self.end = self.start + dt.timedelta(hours=8)
        self.scope = {"topic": "alpha", "id": "A1", "next_task": "Run a fresh comparison", "owner": "owner-a",
                      "destination": "Verify a bounded outcome", "evidence_path": "topics/alpha/work/A1/result.md",
                      "landing_test": "Compare the measured output to the retained baseline", "midpoint": "half-allowance",
                      "portfolio_gate": "O8"}
        self.artifact = self.home / self.scope["evidence_path"]
        self.artifact.parent.mkdir(parents=True)
        self.verifier = self.artifact.with_name("verify.py")
        self.verifier.write_text("import sys\nfrom pathlib import Path\n"
                                 "artifact = Path(sys.argv[1])\n"
                                 "ok = '.deliverables' in artifact.parts or 'Measured' in artifact.read_text()\n"
                                 "print('passed' if ok else 'failed')\nraise SystemExit(0 if ok else 1)\n")
        self.scope["verification"] = {"path": str(self.verifier.relative_to(self.home)),
                                      "sha256": hashlib.sha256(self.verifier.read_bytes()).hexdigest()}
        self.spec = {"topics": ["alpha"], "allowance_hours": 8, "closeout": closeout.CLOSEOUT,
                     "landing_targets": [self.scope], "stance_quotes": ["Keep evidence private."]}
        self.write_json(self.folder / "PACKET.json", {"commission_id": "first", "spec": self.spec})
        self.commission = {"id": "first", "state": "quiet"}
        self.write_json(self.folder / "LAUNCH.json", {"commission_id": "first", "steps": [
            {"step": "goal_sent", "at": self.start.isoformat()},
            {"step": "goal_verified", "at": (self.start + dt.timedelta(seconds=5)).isoformat()},
        ]})
        self.persist_evidence("Measured evidence")

    def persist_evidence(self, content):
        self.artifact.write_text(content, encoding="utf-8")
        written = (self.start + dt.timedelta(hours=2)).timestamp()
        os.utime(self.artifact, (written, written))

    def write_json(self, target, content):
        target.write_text(json.dumps(content), encoding="utf-8")

    def draft(self, **overrides):
        row = {"topic": "alpha", "outcome": "positive", "landing_test_result": "passed", "disposition": "accept",
               "owner": "owner-a", "next_date": self.end.date().isoformat(), "reason": "The bounded comparison passed."}
        return {"returns": [dict(row, **overrides)]}

    def read(self, now=None):
        return closeout.read_closeout(self.home, self.commission, now or self.end)

    def midpoint(self, result="passed"):
        draft = {"reviews": [{"topic": "alpha", "landing_test_result": result}]}
        return closeout.write_record(self.home, self.commission, draft, midpoint=True, now=self.review)

    def test_packet_round_trip_persists_one_exact_bound_target_and_manager_instructions(self):
        path = self.home / "spec.json"
        self.write_json(path, self.spec)
        built = packet.cmd_build(self.home, str(path))
        self.assertTrue(built["ok"], built["errors"])
        folder = Path(built["folder"])
        spec = json.loads((folder / "PACKET.json").read_text())["spec"]
        self.assertEqual(spec["landing_targets"], [self.scope])
        self.assertEqual(spec["order"], {"alpha": ["A1"]})
        charter = (folder / "README.md").read_text()
        self.assertIn("portfolio gate `O8`", charter)
        self.assertIn("closeout.py", charter)
        self.assertIn("hard midpoint", charter)

    def test_overdue_is_distinct_from_paper_history_and_clears_with_exact_positive_return(self):
        (self.folder / "STATE.md").write_text("Paper closeout says everything passed.")
        self.assertEqual(self.read(self.review), [])
        self.assertEqual(self.read()[0]["state"], "overdue")
        self.midpoint()
        record = closeout.write_record(self.home, self.commission, self.draft(), now=self.end)
        row = self.read()[0]
        self.assertEqual((row["portfolio_gate"], row["workstream_id"], row["state"]), ("O8", "A1", "verified"))
        self.assertFalse(row["blocking"])
        self.assertEqual(record, closeout.write_record(self.home, self.commission, self.draft(), now=self.end))
        self.assertEqual(record, closeout.write_record(self.home, self.commission, self.draft(), now=self.end + dt.timedelta(days=1)))
        with self.assertRaisesRegex(ValueError, "already exists"):
            closeout.write_record(self.home, self.commission, self.draft(reason="Changed decision"), now=self.end)
        self.persist_evidence("Different evidence at the same path and timestamp")
        self.assertEqual(self.read()[0]["state"], "invalid")
        self.spec.pop("closeout")
        self.write_json(self.folder / "PACKET.json", {"commission_id": "first", "spec": self.spec})
        self.assertEqual(self.read(), [])

    def test_negative_and_unknown_are_explicit_and_remain_holds(self):
        with self.assertRaisesRegex(ValueError, "accept requires"):
            closeout.write_record(self.home, self.commission, self.draft(outcome="negative"), now=self.end)
        self.persist_evidence("Unusable comparison")
        draft = self.draft(outcome="negative", landing_test_result="failed", disposition="rescope")
        closeout.write_record(self.home, self.commission, draft, now=self.end)
        row = self.read()[0]
        self.assertEqual(row["state"], "negative")
        self.assertTrue(row["verified"] and row["evidence_verified"] and row["blocking"])
        (self.folder / "CLOSEOUT.json").unlink()
        self.artifact.unlink()
        draft = self.draft(outcome="unknown", landing_test_result="missing", disposition="hold")
        closeout.write_record(self.home, self.commission, draft, now=self.end)
        row = self.read()[0]
        self.assertEqual(row["state"], "unknown")
        self.assertTrue(row["verified"] and not row["evidence_verified"] and row["blocking"])

    def test_midpoint_uses_verified_clock_and_exact_binding(self):
        draft = {"reviews": [{"topic": "alpha", "landing_test_result": "passed"}]}
        with self.assertRaisesRegex(ValueError, "hard midpoint"):
            closeout.write_record(self.home, self.commission, draft, midpoint=True, now=self.start + dt.timedelta(hours=3))
        first = closeout.write_record(self.home, self.commission, draft, midpoint=True, now=self.review)
        self.assertTrue(closeout.midpoint_passed(self.home, self.commission, self.spec, self.scope, self.review))
        self.assertFalse(closeout.midpoint_passed(self.home, self.commission, self.spec, self.scope, self.review - dt.timedelta(seconds=1)))
        first["reviews"][0]["portfolio_gate"] = "other gate"
        self.write_json(self.folder / "MIDPOINT.json", first)
        self.assertFalse(closeout.midpoint_passed(self.home, self.commission, self.spec, self.scope, self.review))

    def test_negative_evidence_cannot_use_a_symlink_or_other_workstream(self):
        outside = self.topic / "borrowed.md"
        self.artifact.rename(outside)
        self.artifact.symlink_to(outside)
        with self.assertRaisesRegex(ValueError, "exact nonempty post-launch evidence"):
            closeout.write_record(self.home, self.commission, self.draft(outcome="negative", disposition="hold"), now=self.end)
        wrong = dict(self.scope, evidence_path="topics/alpha/work/B1/result.md")
        with self.assertRaisesRegex(packet.Fail, "invalid landing target"):
            packet.normalize_spec(dict(self.spec, landing_targets=[wrong]), self.home, packet.load_limits())

    def test_registered_manifest_requires_exact_primary_bytes(self):
        records = closeout.deliverable_records()
        owner = self.artifact.parent
        records.register(owner, {"deliverable_id": "draft", "version": "v1", "title": "Draft",
                                 "summary": "The bounded comparison reports its measurement.",
                                 "kind": "report", "at": "2026-11-30", "path": self.artifact.name,
                                 "provenance": {"source": "owner-evidence", "ref": self.artifact.name}})
        manifest = owner / ".deliverables/draft/v1/manifest.json"
        at = (self.start + dt.timedelta(hours=3)).timestamp()
        os.utime(manifest, (at, at))
        self.scope["evidence_path"] = str(manifest.relative_to(self.home))
        self.write_json(self.folder / "PACKET.json", {"commission_id": "first", "spec": self.spec})
        self.assertEqual(closeout.verifier_file(self.home, self.scope),
                         (self.verifier, self.scope["verification"]["sha256"]))
        self.midpoint()
        closeout.write_record(self.home, self.commission, self.draft(), now=self.end)
        self.assertEqual(self.read()[0]["state"], "verified")
        self.persist_evidence("Primary replaced without updating the frozen manifest.")
        self.assertEqual(self.read()[0]["state"], "invalid")

    def test_nested_manifest_cannot_land_a_new_portfolio_evidence_claim(self):
        owner = self.artifact.parent / "evidence"
        owner.mkdir()
        self.artifact.rename(owner / self.artifact.name)
        closeout.deliverable_records().register(owner, {
            "deliverable_id": "draft", "version": "v1", "title": "Draft", "kind": "report",
            "summary": "The bounded comparison reports its measurement.",
            "at": "2026-11-30", "path": self.artifact.name,
            "provenance": {"source": "owner-evidence", "ref": self.artifact.name},
        })
        manifest = owner / ".deliverables/draft/v1/manifest.json"
        at = (self.start + dt.timedelta(hours=3)).timestamp()
        os.utime(manifest, (at, at))
        self.scope["evidence_path"] = str(manifest.relative_to(self.home))
        with self.assertRaisesRegex(packet.Fail, "use the workstream's .deliverables"):
            packet.normalize_spec(self.spec, self.home, packet.load_limits())

        self.write_json(self.folder / "PACKET.json", {"commission_id": "first", "spec": self.spec})
        with self.assertRaisesRegex(ValueError, "use the workstream's .deliverables"):
            self.midpoint()
        self.assertFalse((self.folder / "MIDPOINT.json").exists())

    def test_claimed_pass_is_rejected_by_real_verifier_and_missing_midpoint(self):
        with self.assertRaisesRegex(ValueError, "passing exact midpoint"):
            closeout.write_record(self.home, self.commission, self.draft(), now=self.start + dt.timedelta(hours=2, minutes=5))
        self.persist_evidence("The observed comparison failed.")
        with self.assertRaisesRegex(ValueError, "verifier reported failed"):
            self.midpoint()
        self.midpoint("failed")
        self.assertEqual(self.read(self.review + closeout.MIDPOINT_GRACE)[0]["state"], "midpoint-missing")
        with self.assertRaisesRegex(ValueError, "passing exact midpoint"):
            closeout.write_record(self.home, self.commission, self.draft(), now=self.end)
        self.assertFalse((self.folder / "CLOSEOUT.json").exists())

    def test_passed_midpoint_cannot_be_replaced_and_final_evidence_is_retested(self):
        original = self.midpoint()
        self.assertEqual(original, self.midpoint())
        self.persist_evidence("Negative test sample")
        with self.assertRaisesRegex(ValueError, "authoritative MIDPOINT"):
            self.midpoint("failed")
        with self.assertRaisesRegex(ValueError, "verifier reported failed"):
            closeout.write_record(self.home, self.commission, self.draft(), now=self.end)
        self.persist_evidence("Measured follow-up evidence")
        closeout.write_record(self.home, self.commission, self.draft(), now=self.end)
        self.assertEqual(self.read()[0]["state"], "verified")

    def test_negative_stop_settles_and_resolution_preserves_partial(self):
        negative = self.draft(outcome="negative", disposition="stop")
        closeout.write_record(self.home, self.commission, negative, now=self.start + dt.timedelta(hours=3))
        row = self.read()[0]
        self.assertEqual(row["state"], "negative")
        self.assertFalse(row["blocking"])

        (self.folder / "CLOSEOUT.json").unlink()
        partial = self.draft(outcome="partial", disposition="rescope")
        closeout.write_record(self.home, self.commission, partial, now=self.end)
        at = self.end + dt.timedelta(days=1)
        resolution = {"topic": "alpha", "disposition": "continue", "owner": "owner-a",
                      "next_date": at.date().isoformat(), "reason": "Retained evidence supports an exact follow-up."}
        self.assertTrue(self.read(at)[0]["blocking"])
        record = closeout.write_resolution(self.home, self.commission, resolution, now=at)
        self.assertEqual(closeout.write_resolution(self.home, self.commission, resolution, now=at), record)
        row = self.read(at)[0]
        self.assertEqual(row["state"], "partial")
        self.assertFalse(row["blocking"])
        self.assertEqual(row["resolution"]["resolved_at"], at.isoformat())
        path = self.folder / "CLOSEOUT.json"
        path.write_text(path.read_text() + "\n")
        self.assertTrue(self.read(at)[0]["blocking"])

    def test_changing_verifier_cannot_earn_a_receipt(self):
        self.verifier.write_text("print('passed')\n")
        with self.assertRaisesRegex(ValueError, "pinned verifier is missing or changed"):
            self.midpoint()


    def test_manual_resolution_reopens_if_its_evidence_no_longer_matches(self):
        (self.folder / "LAUNCH.json").unlink()
        self.commission.update(state="ended", launched_at=self.start.isoformat())
        draft = {"topic": "alpha", "disposition": "continue", "owner": "owner-a",
                 "next_date": self.end.date().isoformat(), "reason": "The retained comparison supports a follow-up."}
        self.assertTrue(self.read()[0]["blocking"])
        closeout.write_resolution(self.home, self.commission, draft, now=self.end)
        self.assertFalse(self.read()[0]["blocking"])
        current = closeout.disposition(self.home, self.commission, now=self.end)
        self.assertEqual(current["disposition"], "landed")
        self.assertTrue(current["source"].endswith("RESOLUTION.alpha.json"))
        self.assertEqual(current["recorded_at"], self.end.isoformat())
        self.assertEqual(current["evidence"], [self.read()[0]["evidence_path"]])
        self.persist_evidence("Measured evidence with a different fingerprint")
        row = self.read()[0]
        self.assertTrue(row["blocking"])
        self.assertNotIn("resolution", row)
        self.assertIn("check first", closeout.disposition(self.home, self.commission, now=self.end)["next"])
        self.assertEqual(closeout.disposition(self.home, self.commission, now=self.end)["disposition"], "undisposed")

    # Disposition: every ended commission says how it ended.

    def ended_without_closeout(self):
        self.artifact.unlink()
        return dict(self.commission, state="ended")

    def test_sweep_closes_an_ended_contracted_commission_that_left_no_evidence(self):
        commission = self.ended_without_closeout()
        before = closeout.disposition(self.home, commission, self.end)
        self.assertEqual(before["disposition"], "undisposed")
        self.assertIn("sweep", before["next"])
        swept = closeout.sweep(self.home, [commission], now=self.end + dt.timedelta(minutes=20))
        self.assertEqual(swept[0]["commission_id"], "first")
        record = json.loads((self.folder / "CLOSEOUT.json").read_text())["returns"][0]
        self.assertEqual((record["outcome"], record["landing_test_result"], record["disposition"]),
                         ("unknown", "missing", "hold"))
        after = closeout.disposition(self.home, commission, self.end + dt.timedelta(hours=1))
        self.assertEqual(after["disposition"], "incomplete")
        self.assertIn("no post-launch evidence", after["reason"])
        self.assertEqual(after["owner"], "owner-a")
        self.assertEqual(closeout.sweep(self.home, [commission], now=self.end + dt.timedelta(hours=1)), [])

    def test_owner_stop_releases_the_scope_without_claiming_a_landing(self):
        commission = self.ended_without_closeout()
        closeout.sweep(self.home, [commission], now=self.end + dt.timedelta(minutes=20))
        at = self.end + dt.timedelta(days=1)
        self.assertTrue(self.read(at)[0]["blocking"])
        stop = {"topic": "alpha", "disposition": "stop", "owner": "owner-a", "next_date": at.date().isoformat(),
                "reason": "The comparison is rescoped under a new contract."}
        record = closeout.write_resolution(self.home, commission, stop, now=at)
        self.assertEqual((record["landing_test_result"], record["evidence"]), ("missing", None))
        self.assertFalse(self.read(at)[0]["blocking"])
        self.assertEqual(closeout.disposition(self.home, commission, at)["disposition"], "incomplete")
        with self.assertRaisesRegex(ValueError, "continue needs a passing landing test"):
            closeout.check_resolution_fields(dict(stop, disposition="continue"), at, "missing")

    def test_sweep_lands_only_a_passing_midpoint_and_final_test(self):
        self.midpoint()
        commission = dict(self.commission, state="ended")
        closeout.sweep(self.home, [commission], now=self.end + dt.timedelta(minutes=20))
        self.assertEqual(closeout.disposition(self.home, commission, self.end + dt.timedelta(hours=1))["disposition"], "landed")

    def test_live_commission_past_midpoint_without_a_receipt_is_alerted_not_disposed(self):
        live = dict(self.commission, state="live")
        row = closeout.disposition(self.home, live, self.review + dt.timedelta(minutes=30))
        self.assertEqual(row["disposition"], "open")
        self.assertIn("past its midpoint", row["alert"])
        self.assertIsNone(closeout.disposition(self.home, live, self.start + dt.timedelta(hours=1))["alert"])

    def legacy(self, ident="legacy"):
        folder = self.home / "cohorts" / ident
        folder.mkdir()
        (folder / "STATE.md").write_text("Done: nothing verifiable landed.\n", encoding="utf-8")
        self.write_json(folder / "PACKET.json", {"commission_id": ident, "spec": {"topics": ["alpha"]}})
        return {"id": ident, "state": "ended"}

    def settle(self, commission, **overrides):
        draft = {"status": "incomplete", "reason": "The run wrote notes only.", "owner": "alpha owner",
                 "next": "Write A1's landing contract before the next window.", "recorded_by": "test",
                 "activity_start": self.start.isoformat(), "activity_end": self.end.isoformat(),
                 "evidence": [f"cohorts/{commission['id']}/STATE.md"]}
        return closeout.write_settlement(self.home, commission, dict(draft, **overrides), now=self.end + dt.timedelta(days=1))

    def test_settlement_records_an_uncontracted_end_and_is_immutable(self):
        commission = self.legacy()
        self.assertEqual(closeout.disposition(self.home, commission, self.end)["disposition"], "undisposed")
        with self.assertRaisesRegex(ValueError, "owner and next"):
            self.settle(commission, next="")
        with self.assertRaisesRegex(ValueError, "topic evidence"):
            self.settle(commission, status="landed")
        record = self.settle(commission)
        self.assertEqual(self.settle(commission), record)
        with self.assertRaisesRegex(ValueError, "already exists"):
            self.settle(commission, reason="A different story.")
        row = closeout.disposition(self.home, commission, self.end)
        self.assertEqual((row["disposition"], row["owner"]), ("incomplete", "alpha owner"))
        self.assertEqual(closeout.sweep(self.home, [commission], now=self.end), [])

    def test_historical_settlement_words_read_as_dispositions(self):
        commission = self.legacy()
        record = {"schema": closeout.SETTLEMENT, "commission_id": "legacy", "status": "closed_partial",
                  "as_of": self.end.isoformat(), "activity_start": self.start.isoformat(),
                  "activity_end": self.end.isoformat(), "recorded_at": self.end.isoformat(), "recorded_by": "run",
                  "reason": "Closed early.", "evidence": ["cohorts/legacy/STATE.md"]}
        self.write_json(self.home / "cohorts" / "legacy" / "SETTLEMENT.json", record)
        self.assertEqual(closeout.disposition(self.home, commission, self.end)["disposition"], "incomplete")
        self.write_json(self.home / "cohorts" / "legacy" / "SETTLEMENT.json", dict(record, evidence=["../outside"]))
        self.assertEqual(closeout.disposition(self.home, commission, self.end)["disposition"], "undisposed")

    def test_superseded_and_uncontracted_ends_are_reported_by_the_sweep(self):
        commission = self.legacy()
        self.write_json(self.home / "cohorts" / "legacy" / "LAUNCH.json", {
            "commission_id": "legacy", "steps": [{"step": "goal_sent", "at": self.start.isoformat()},
                                                {"step": "goal_verified", "at": self.start.isoformat()}]})
        self.assertEqual(closeout.sweep(self.home, [commission], now=self.end)[0]["message"],
                         "ended without the closeout contract; record its settlement")
        self.write_json(self.home / "cohorts" / "legacy" / "LAUNCH.json", {"commission_id": "legacy", "superseded_by": "next"})
        row = closeout.disposition(self.home, commission, self.end)
        self.assertEqual((row["disposition"], row["reason"]), ("superseded", "superseded by next"))

    def test_an_unlaunched_draft_settles_only_as_superseded_by_a_named_packet(self):
        draft = self.legacy("draft-r1")
        self.legacy("draft-r2")
        unrun = {"status": "superseded", "activity_start": None, "activity_end": None}
        with self.assertRaisesRegex(ValueError, "superseded_by a named one"):
            self.settle(draft, **unrun)
        with self.assertRaisesRegex(ValueError, "superseded_by a named one"):
            self.settle(draft, **dict(unrun, status="incomplete", superseded_by="draft-r2"))
        with self.assertRaisesRegex(ValueError, "commission folder"):
            self.settle(draft, **dict(unrun, superseded_by="draft-r9"))
        record = self.settle(draft, **dict(unrun, superseded_by="draft-r2"))
        self.assertNotIn("activity_start", record)
        row = closeout.disposition(self.home, dict(draft, state="prepared"), self.end)
        self.assertEqual((row["disposition"], row["source"]), ("superseded", "cohorts/draft-r1/SETTLEMENT.json"))
        launched = self.legacy("launched")
        self.write_json(self.home / "cohorts" / "launched" / "LAUNCH.json", {"commission_id": "launched"})
        with self.assertRaisesRegex(ValueError, "unlaunched packet"):
            self.settle(launched, **dict(unrun, superseded_by="draft-r2"))


if __name__ == "__main__":
    unittest.main()
