import datetime as dt
import hashlib
import json
import os
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import closeout  # noqa: E402
import packet  # noqa: E402
import model_checks  # noqa: E402
import result_contract  # noqa: E402
from test_mission_check import check_reading, mission, write_topic  # noqa: E402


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


    def test_reused_landing_path_cannot_settle_a_different_window(self):
        self.artifact = self.artifact.with_name("landing-receipt.json")
        self.scope["evidence_path"] = str(self.artifact.relative_to(self.home))
        self.write_json(self.folder / "PACKET.json", {"commission_id": "first", "spec": self.spec})
        def receipt(cid):
            self.persist_evidence(json.dumps({"schema": "research-landing-receipt/v2",
                                              "commission_id": cid, "value": "Measured"}))
        receipt("later")
        with self.assertRaisesRegex(ValueError, "does not belong"):
            self.midpoint()
        receipt("first")
        self.midpoint()
        receipt("later")
        with self.assertRaisesRegex(ValueError, "does not belong"):
            closeout.write_record(self.home, self.commission, self.draft(), now=self.end)
        at = self.end + dt.timedelta(minutes=20)
        commission = dict(self.commission, state="ended", ended_at=self.end.isoformat())
        stop = {"topic": "alpha", "disposition": "stop", "owner": "owner-a",
                "next_date": at.date().isoformat(), "reason": "Earlier evidence unavailable."}
        record = closeout.write_resolution(self.home, commission, stop, now=at)
        self.assertEqual((record["landing_test_result"], record["evidence"]), ("unknown", None))
        self.assertEqual(closeout.disposition(self.home, commission, at)["disposition"], "incomplete")

    def test_two_matching_failed_stops_retain_only_the_decision_after_evidence_rotation(self):
        self.persist_evidence("Failed")
        draft = self.draft(outcome="negative", landing_test_result="failed", disposition="stop")
        closeout.write_record(self.home, self.commission, draft, now=self.end)
        at = self.end + dt.timedelta(minutes=20)
        commission = dict(self.commission, state="ended", ended_at=self.end.isoformat())
        stop = {"topic": "alpha", "disposition": "stop", "owner": "owner-a",
                "next_date": at.date().isoformat(), "reason": "Stop after failed test."}
        resolution = closeout.write_resolution(self.home, commission, stop, now=at)
        self.persist_evidence("Measured in the successor")
        row, = self.read(at)
        self.assertTrue(row["blocking"])
        self.assertFalse(row["verified"] or row["evidence_verified"])
        self.assertNotIn("resolution", row)
        status = closeout.disposition(self.home, commission, at)
        self.assertEqual((status["disposition"], status["evidence"]), ("incomplete", []))
        self.assertIn("cannot be verified", status["reason"])
        for change in ({"prior_sha256": "0"*64}, {"disposition": "continue"},
                       {"evidence": {"sha256": "1"*64, "bytes": 23}}, {"landing_test_result": "passed"}):
            self.write_json(self.folder / "RESOLUTION.alpha.json", dict(resolution, **change))
            self.assertEqual(closeout.disposition(self.home, commission, at)["disposition"], "undisposed")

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

    def test_engine_sweep_requires_observed_stop_even_after_allowance(self):
        self.spec["manager_runner"] = "opencode"
        self.write_json(self.folder / "PACKET.json", {"commission_id": "first", "spec": self.spec})
        now = self.end + dt.timedelta(days=1)
        for state in (None, "unknown", "quiet", "live", "paused"):
            self.assertEqual(closeout.sweep(self.home, [{"id": "first", "state": state}], now), [])
            row = closeout.disposition(self.home, {"id": "first", "state": state}, now)
            self.assertIn("OpenCode", row["alert"])
            self.assertEqual(bool(row.get("runtime_hold")), state in (None, "unknown", "quiet"))
            self.assertNotEqual(row["disposition"], "undisposed")
        self.assertFalse((self.folder / "CLOSEOUT.json").exists())
        cli = subprocess.run([sys.executable, "-I", closeout.__file__, "--home", str(self.home), "sweep", "first"],
                             capture_output=True, text=True, timeout=10)
        self.assertEqual(cli.returncode, 1)
        self.assertIn("confirmed OpenCode stop", cli.stderr)
        self.assertFalse((self.folder / "CLOSEOUT.json").exists())
        stopped = {"id": "first", "state": "stopped"}
        self.assertIn("confirmed OpenCode stop", closeout.disposition(self.home, stopped, now)["next"])
        self.assertTrue(closeout.sweep(self.home, [stopped], now))
        self.assertTrue(closeout.read_closeout(self.home, stopped, now)[0]["blocking"])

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

    def managed_launch(self, runner):
        launch = json.loads((self.folder / "LAUNCH.json").read_text())
        launch = {"commission_id": launch["commission_id"], "steps": launch["steps"]}
        authority = {"source": "agent_provenance", "operation": "research.launch",
                     "target": "research-desk:commission/first", "checked_at": self.start.isoformat()}
        if runner == "opencode":
            launch.update(managed_session_id="ses_exact", goal_delivery="prompt_carried")
        else:
            launch.update(web_console_session_id="session", thread_id="thread")
        launch.update(schema="research-desk.launch/v1", authority=authority, managed_checks=[authority],
                      launched_by="desk", manager_runtime="agent-manager", manager_runner=runner,
                      managed_run_id="76a4082b-3973-4c03-91a5-1443ca3a67e3")
        self.write_json(self.folder / "LAUNCH.json", launch)

    def test_managed_launch_needs_the_original_accepted_authority_and_session(self):
        for runner in ("opencode", ""):
            self.managed_launch(runner)
            launch = json.loads((self.folder / "LAUNCH.json").read_text())
            def verify(rec):
                return closeout.managed_goal_step(rec, "first", runner, now=self.end)
            self.assertEqual(verify(launch), launch["steps"][1])
            for change in ({"managed_checks": []}, {"manager_runner": "" if runner else "opencode"},
                           {"authority": {**launch["authority"], "target": "research-desk:commission/other"}},
                           {"steps": launch["steps"] * 2}, {"steps": launch["steps"][1:]},
                           {"web_console_session_id": "mixed"} if runner else {"managed_session_id": "mixed"}):
                self.assertIsNone(verify({**launch, **change}), change)

    def test_goal_verification_preserves_dispatch_precision(self):
        self.managed_launch("opencode")
        launch = json.loads((self.folder / "LAUNCH.json").read_text())
        launch["authority"]["checked_at"] = "2026-11-30T07:00:00.123456789-05:00"
        launch["managed_checks"] = [launch["authority"]]
        sent, verified = launch["steps"]
        sent["at"] = "2026-11-30T12:00:00.123456789Z"
        verified["at"] = "2026-11-30T12:00:00.123456788Z"
        self.assertIsNone(closeout.managed_goal_step(launch, "first", "opencode", now=self.end))
        verified["at"] = sent["at"]
        self.assertEqual(closeout.managed_goal_step(launch, "first", "opencode", now=self.end), verified)

    def freeze_plan(self, *streams):
        topic, status, _ = model_checks.model.compute(self.home, "alpha", certify=False)
        rows = []
        for ws in streams:
            definition = next(w for w in topic.model["workstreams"] if w["id"] == ws)
            current = next(w for w in status["workstreams"] if w["id"] == ws)
            rows.append({"topic": "alpha", "ws": ws,
                         "result_contract": result_contract.snapshot(topic, current, definition)})
        self.write_json(self.folder / "PACKET.json", {"commission_id": "first", "spec": {
            "topics": ["alpha"], "manager_runtime": "agent-manager", "manager_runner": "opencode",
            "allowance_hours": 8}, "plan": {"rows": rows}})
        self.managed_launch("opencode")
        launch = json.loads((self.folder / "LAUNCH.json").read_text())
        run = launch["managed_run_id"]
        self.stop = {"id": "first", "folder": str(self.folder), "state": "COMMISSION_STATE_STOPPED",
                     "observed_manager": {"run_id": run, "session_id": launch["managed_session_id"]},
                     "ended": {"value": self.end.isoformat(), "evidence": {
                         "known": True, "source": "agent-manager:run/" + run}}}
        desk = patch.object(closeout, "desk_commission", return_value=self.stop)
        desk.start()
        self.addCleanup(desk.stop)
        return topic

    def test_missing_live_cells_cannot_reduce_frozen_scope(self):
        source_path = self.topic / "model/MODEL.json"
        source = json.loads(source_path.read_text())
        check = next(c for c in source["checks"] if c["id"] == "A1-C")
        check["results"] = {"files": "scores.json", "where": {"target": "<target>"}, "column": "value", "below": 10}
        self.write_json(source_path, source)
        self.freeze_plan("A1")
        frozen = json.loads((self.folder / "PACKET.json").read_text())
        with self.assertRaisesRegex(ValueError, "frozen targets differ"):
            model_checks.verify_finish_cells(self.home, frozen, {"id": "A1", "finish": {"checks": ["A1-C"]}},
                                             {"shape": "reach", "progress": {"cells": []}}, "alpha")

    def test_managed_finish_rechecks_receipt_inputs_and_pins_verified_evidence(self):
        source_path = self.topic / "model/MODEL.json"
        source = json.loads(source_path.read_text())
        check = next(c for c in source["checks"] if c["id"] == "A1-C")
        check["results"] = {"files": "scores.json", "where": {"target": "<target>"}, "column": "value", "below": 10}
        self.write_json(source_path, source)
        topic = self.freeze_plan("A1")
        scores = self.topic / "scores.json"
        def score(value):
            self.write_json(scores, [{"target": "host", "value": value}])
            os.utime(scores, (self.review.timestamp(), self.review.timestamp()))
        score(2)
        observed = model_checks.evaluate(self.topic, check["results"], "host")
        receipt = model_checks.record(topic, check, "host", "results", observed, check["results"])
        self.assertTrue(receipt["appended"], receipt)
        evidence = ["topics/alpha/scores.json"]
        score(42)
        row, = closeout.managed_finish_rows(self.home, "first")
        self.assertEqual(row["finish"], "finished")
        self.assertTrue(row["blocking"])
        stopped = dict(self.commission, state="stopped", ended_at=self.end.isoformat())
        def review():
            return closeout.lifecycle(self.home, {"now": self.end.isoformat(), "managed_review": True,
                                                   "commissions": [stopped]})
        self.assertIn("results_receipt_inputs_or_verdict_changed", review()[0]["message"])
        self.assertIn("1 of 1 automated targets unresolved", review()[0]["message"])
        self.assertFalse((self.folder / "SETTLEMENT.json").exists())
        with self.assertRaisesRegex(ValueError, "results_receipt_inputs_or_verdict_changed"):
            self.settle(self.commission, status="landed", evidence=evidence)
        score(2)
        self.assertIn("Independently review", review()[0]["message"])
        stopped["ended_at"] = (self.review - dt.timedelta(minutes=1)).isoformat()
        self.assertIn("measured after the claimed activity end", review()[0]["message"])
        self.assertIn("1/1 automated targets verified now, 0/1 measured by the run end", review()[2]["message"])
        stopped.pop("ended_at")
        self.assertIn("Confirm the original run end", review()[-1]["message"])
        stopped["ended_at"] = self.end.isoformat()
        # A verified gate measured after the claimed end cannot support that window.
        with self.assertRaisesRegex(ValueError, "after the claimed activity end"):
            self.settle(self.commission, status="landed", evidence=evidence,
                        activity_end=(self.review - dt.timedelta(minutes=1)).isoformat())
        model_bytes = source_path.read_bytes()
        check.pop("results")
        self.write_json(source_path, source)
        with self.assertRaisesRegex(ValueError, "source model differs"):
            self.settle(self.commission, status="landed", evidence=evidence)
        source_path.write_bytes(model_bytes)
        result = self.settle(self.commission, status="landed", evidence=evidence)
        gate, = result["verified_gates"]
        self.assertEqual((gate["target"], gate["state"], gate["sha256"]), ("host", "verified", receipt["sha256"]))
        self.assertEqual(self.home / gate["receipt"], Path(receipt["receipt"]))
        # The historical record is immutable while current verification can regress.
        Path(receipt["receipt"]).write_bytes(b"{}")
        self.assertEqual(review(), [])
        self.assertEqual(self.settle(self.commission, status="landed", evidence=evidence), result)
        current, = closeout.managed_finish_rows(self.home, "first")
        self.assertTrue(current["blocking"])
        self.assertEqual(current["checks"][0]["reason"], "submitted_receipt_digest_mismatch")
        summary = self.check_command("--summary")
        self.assertEqual(summary.returncode, 1)
        self.assertIn("0/1 automated targets verified", summary.stdout)
        self.assertIn("submitted_receipt_digest_mismatch", summary.stdout)

    def check_command(self, *args):
        return subprocess.run([sys.executable, "-I", str(Path(closeout.__file__)), "--home", str(self.home),
                               "check", "first", *args], capture_output=True, text=True)

    def test_check_never_passes_an_empty_evaluation(self):
        packet_path = self.folder / "PACKET.json"
        for contents in (None, "{", '{"commission_id":"other","spec":{"closeout":"x"}}',
                         '{"commission_id":"first","spec":{"topics":["alpha"]}}'):
            with self.subTest(contents=contents):
                packet_path.unlink(missing_ok=True)
                if contents:
                    packet_path.write_text(contents)
                check = self.check_command()
                self.assertEqual(check.returncode, 1)
                self.assertIn("No checkable closeout rows", check.stderr)
                self.assertEqual(check.stdout, "")

    def test_summary_preserves_check_status_and_independent_review(self):
        self.freeze_plan("A1")
        readings = self.topic / "model/readings.jsonl"
        for passed in (False, True):
            if passed:
                readings.write_text(json.dumps(check_reading("A1", at=self.review.isoformat())) + "\n")
            summary = self.check_command("--summary")
            detail = self.check_command()
            self.assertEqual(summary.returncode, detail.returncode, summary.stderr)
            self.assertEqual(summary.returncode, int(not passed), summary.stdout)
            self.assertIn(f"{int(not passed)} of 1 workstreams blocked", summary.stdout)
            self.assertIn("alpha/A1", summary.stdout)
            rows = json.loads(detail.stdout)
            self.assertIn("unsupported_dimensions", rows[0])
        rows[0]["unsupported_dimensions"] = ["product", "routes"]
        self.assertIn("alpha/A1 (product, routes)", closeout.check_summary(rows))
        self.assertTrue(closeout.dimension_review(rows))

    def test_managed_landing_checks_every_planned_model_finish(self):
        self.freeze_plan("A1", "A2")
        evidence = ["topics/alpha/model/readings.jsonl"]
        readings = self.home / evidence[0]
        readings.write_text(json.dumps(check_reading("A1", at=self.review.isoformat())) + "\n")
        check = subprocess.run([sys.executable, "-I", str(Path(closeout.__file__)), "--home", str(self.home),
                                "check", "first"], capture_output=True, text=True)
        self.assertEqual(check.returncode, 1, check.stderr)
        self.assertEqual([row["workstream_id"] for row in json.loads(check.stdout) if row["blocking"]], ["A2"])
        with self.assertRaisesRegex(ValueError, "alpha/A2"):
            self.settle(self.commission, status="landed", evidence=evidence)
        self.assertFalse((self.folder / "SETTLEMENT.json").exists())
        with readings.open("a") as out:
            out.write(json.dumps(check_reading("A2", at=self.review.isoformat())) + "\n")
        other = self.home / "topics/beta/result.md"
        other.parent.mkdir()
        other.write_text("Different topic")
        with self.assertRaisesRegex(ValueError, "topic evidence for alpha"):
            self.settle(self.commission, status="landed", evidence=["topics/beta/result.md"])
        result = self.settle(self.commission, status="landed", evidence=evidence)
        self.assertEqual(result["status"], "landed")
        readings.write_text("")
        self.assertEqual(self.settle(self.commission, status="landed", evidence=evidence), result)

    def test_opencode_settlement_requires_observed_original_stop(self):
        (self.folder / "STATE.md").write_text("No checks passed.")
        self.freeze_plan("A1")
        stopped = self.stop
        observed, ended = stopped["observed_manager"], stopped["ended"]
        for changes in ({"state": "COMMISSION_STATE_LIVE"}, {"state": "COMMISSION_STATE_PAUSED"},
                        {"state": "COMMISSION_STATE_UNKNOWN"}, {"id": "other"}, {"folder": "/other"},
                        {"observed_manager": None}, {"observed_manager": dict(observed, run_id="another")},
                        {"observed_manager": dict(observed, session_id="another")}, {"ended": {}},
                        {"ended": dict(ended, evidence={"known": True, "source": "allowance"})},
                        {"ended": dict(ended, value=self.review.isoformat())}):
            with self.subTest(changes=changes), patch.object(closeout, "desk_commission",
                                                           return_value=stopped | changes):
                with self.assertRaisesRegex(ValueError, "OpenCode"):
                    self.settle(dict(self.commission, state="stopped", observed_manager=observed))
                self.assertFalse((self.folder / "SETTLEMENT.json").exists())
        with patch.object(closeout, "desk_commission", return_value=stopped):
            result = self.settle(self.commission)
        self.assertEqual(result["observed_manager"], dict(observed, ended_at=ended["value"]))
        with patch.object(closeout, "desk_commission", side_effect=AssertionError("already settled")):
            self.assertEqual(self.settle(self.commission), result)

    def test_opencode_settle_cli_rechecks_desk_and_preserves_offline_retry(self):
        self.freeze_plan("A1")
        draft = self.home / "draft.json"
        self.write_json(draft, {"status": "superseded", "recorded_by": "reviewer", "reason": "Scope replaced",
                                "activity_start": self.start.isoformat(), "activity_end": self.end.isoformat(),
                                "evidence": ["cohorts/first/PACKET.json"], "observed_manager": self.stop})
        desk = self.home / "research-desk"
        desk.write_text(f"#!{sys.executable}\nimport sys,pathlib\n"
                        "assert sys.argv[1:] == ['commission','first','--json']\n"
                        "print(pathlib.Path(__file__).with_name('response.json').read_text())\n")
        desk.chmod(0o700)

        def run():
            return subprocess.run([sys.executable, "-I", str(Path(closeout.__file__)), "--home", str(self.home),
                                   "settle", "first", "--receipt", str(draft)], capture_output=True, text=True,
                                  env=dict(os.environ, PATH=str(self.home)))

        response = self.home / "response.json"
        for body in ("invalid", json.dumps({"commission": self.stop | {"state": "COMMISSION_STATE_LIVE"}})):
            response.write_text(body)
            rejected = run()
            self.assertEqual(rejected.returncode, 1)
            self.assertIn("OpenCode", rejected.stderr)
            self.assertFalse((self.folder / "SETTLEMENT.json").exists())
        self.write_json(response, {"commission": self.stop})
        accepted = run()
        self.assertEqual(accepted.returncode, 0, accepted.stderr)
        self.assertEqual(json.loads(accepted.stdout)["observed_manager"]["session_id"], "ses_exact")
        desk.unlink()
        self.assertEqual(run().stdout, accepted.stdout)

    def test_managed_launch_cannot_land_with_a_replaced_legacy_packet(self):
        self.freeze_plan("A1")
        self.write_json(self.folder / "PACKET.json", {"commission_id": "first", "spec": {"topics": ["alpha"]}})
        for damaged in (False, True):
            if damaged:
                (self.folder / "LAUNCH.json").write_text("{")
            with self.assertRaisesRegex(ValueError, "reconcile the original packet and launch"):
                self.settle(self.commission, status="landed", evidence=["topics/alpha/MISSION.md"])
            self.assertFalse((self.folder / "SETTLEMENT.json").exists())

    def test_managed_landing_needs_launch_and_plan_but_incomplete_is_available(self):
        self.write_json(self.folder / "PACKET.json", {"commission_id": "first",
                        "spec": {"manager_runtime": "agent-manager", "topics": ["alpha"]}})
        evidence = ["topics/alpha/MISSION.md"]
        self.managed_launch("")
        with self.assertRaisesRegex(ValueError, "explicit planned workstreams"):
            self.settle(self.commission, status="landed", evidence=evidence)
        (self.folder / "LAUNCH.json").unlink()
        with self.assertRaisesRegex(ValueError, "verified Desk launch"):
            self.settle(self.commission, status="landed", evidence=evidence)
        self.assertEqual(self.settle(self.commission, evidence=evidence)["status"], "incomplete")

    def test_sweep_reports_invalid_settlement_without_overwriting_it(self):
        path = self.folder / "SETTLEMENT.json"
        for content in ("{", '{"status": "landed"}'):
            path.write_text(content)
            rows = closeout.sweep(self.home, [dict(self.commission, state="ended")], now=self.end)
            self.assertEqual(len(rows), 1)
            self.assertIn("invalid SETTLEMENT.json", rows[0]["message"])
            self.assertEqual(path.read_text(), content)
            self.assertFalse((self.folder / "CLOSEOUT.json").exists())

    def test_settlement_cannot_suppress_contracted_verification(self):
        self.persist_evidence("Failed evidence")
        for status in ("landed", "incomplete", "superseded"):
            with self.subTest(status=status), self.assertRaisesRegex(ValueError, "structured closeout"):
                self.settle(self.commission, status=status, evidence=[self.scope["evidence_path"]])
        self.assertFalse((self.folder / "SETTLEMENT.json").exists())
        closeout.sweep(self.home, [dict(self.commission, state="ended")], now=self.end)
        self.assertTrue((self.folder / "CLOSEOUT.json").is_file())

    def test_missing_launch_can_record_incomplete_but_cannot_claim_contracted_success(self):
        (self.folder / "LAUNCH.json").unlink()
        evidence = [self.scope["evidence_path"]]
        with self.assertRaisesRegex(ValueError, "structured closeout"):
            self.settle(self.commission, status="landed", evidence=evidence)
        with self.assertRaisesRegex(ValueError, "structured closeout"):
            self.settle(dict(self.commission, launched_at=self.start.isoformat()), evidence=evidence)
        self.assertEqual(self.settle(self.commission, evidence=evidence)["status"], "incomplete")

    def test_unreadable_packet_cannot_fall_back_to_legacy_acceptance(self):
        (self.folder / "PACKET.json").write_text("{")
        with self.assertRaisesRegex(ValueError, "packet"):
            self.settle(self.commission, status="landed", evidence=[self.scope["evidence_path"]])
        self.assertFalse((self.folder / "SETTLEMENT.json").exists())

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
        row = closeout.disposition(self.home, commission, self.end)
        self.assertEqual(row["disposition"], "undisposed")
        self.assertTrue(row["settlement_invalid"])
        self.assertIn("Reconcile", row["next"])
        self.assertNotIn("settle legacy", row["next"])
        self.write_json(self.home / "cohorts" / "legacy" / "SETTLEMENT.json", dict(record, status=["landed"]))
        self.assertTrue(closeout.disposition(self.home, commission, self.end)["settlement_invalid"])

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

    def test_a_settled_unlaunched_contracted_commission_does_not_hold_a_new_launch(self):
        self.write_json(self.folder / "SETTLEMENT.json", {
            "schema": closeout.SETTLEMENT, "commission_id": "first", "status": "prepared",
            "as_of": self.start.isoformat(), "recorded_at": self.end.isoformat(), "recorded_by": "test",
            "reason": "The packet was built but never ran.", "evidence": ["cohorts/first/LAUNCH.json"]})
        self.assertEqual(self.read(), [])
        holds = closeout.lifecycle(self.home, {
            "now": self.end.isoformat(), "commissions": [self.commission],
            "candidate": {"id": "next", "topics": ["alpha"], "targets": []}})
        self.assertEqual(holds, [])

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
