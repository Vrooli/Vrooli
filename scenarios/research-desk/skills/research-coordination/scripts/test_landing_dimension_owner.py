"""Focused proof for frozen managed-child landing-role bindings."""

import datetime as dt
import hashlib
import json
import sys
import tempfile
import unittest
from types import SimpleNamespace
from unittest import mock
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import landing  # noqa: E402
import result_contract  # noqa: E402


class LandingDimensionOwnerTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.home = Path(self.temp.name) / "research"
        self.topic, self.stream, self.commission = "topic-a", "W1", "commission-a"
        self.folder = self.home / "topics" / self.topic / "work" / self.stream
        self.folder.mkdir(parents=True)
        (self.folder / "BRIEF.md").write_text("# Bounded owner brief\n")
        self.rule = {"portfolio_gate": "gate", "next_task": "produce the result", "owner": "owner",
                     "landing_test": "the required result artifact passes its source owner",
                     "artifacts": {"result": {"path": "evidence/result.txt", "require": [r"^RESULT: alpha$"],
                                                "min_bytes": 8}}}
        self.contract = landing.write(self.home, self.topic, self.stream, self.rule)
        self.binding = landing.resolve_dimension_binding(self.home, self.topic, self.stream, "result")
        self.launch_time = dt.datetime.now(dt.timezone.utc) - dt.timedelta(minutes=2)
        self._write_launch()
        self._write_artifact("RESULT: alpha\n")
        self._write_receipt()

    def _write_launch(self):
        target = landing.target(self.contract)
        cohort = self.home / "cohorts" / self.commission
        cohort.mkdir(parents=True, exist_ok=True)
        (cohort / "PACKET.json").write_text(json.dumps({
            "schema": "research-desk.packet/v1", "commission_id": self.commission,
            "spec": {"manager_runtime": "agent-manager", "landing_targets": [target]},
        }))
        at = self.launch_time.isoformat()
        authority = {"source": "agent_provenance", "actor_kind": "agent", "actor_id": "manager-run",
                     "operation": "research.launch", "target": f"research-desk:commission/{self.commission}",
                     "grant_id": "grant", "checked_at": at}
        (cohort / "LAUNCH.json").write_text(json.dumps({
            "schema": "research-desk.launch/v1", "commission_id": self.commission, "launched_by": "desk",
            "managed_run_id": "76a4082b-3973-4c03-91a5-1443ca3a67e3", "web_console_session_id": "session",
            "thread_id": "thread", "steps": [{"step": "goal_sent", "at": at}, {"step": "goal_verified", "at": at}],
            "failed": None, "authority": authority, "managed_checks": [authority],
        }))

    def _write_artifact(self, text):
        self.role_file = self.folder / "evidence/result.txt"
        self.role_file.parent.mkdir(parents=True, exist_ok=True)
        self.role_file.write_text(text)
        stamp = self.launch_time.timestamp() + 10
        self.role_file.touch()
        import os
        os.utime(self.role_file, (stamp, stamp))

    def _write_receipt(self):
        receipt = self.folder / "evidence/landing-receipt.json"
        digest = hashlib.sha256(self.role_file.read_bytes()).hexdigest()
        receipt.write_text(json.dumps({
            "schema": "research-landing-receipt/v2", "workstream": self.stream,
            "commission_id": self.commission, "claim": "The scoped result landed.",
            "limits": "This does not establish broader progress.", "queue": "W1: landed",
            "checks": [], "artifacts": [{"role": "result", "path": "evidence/result.txt", "sha256": digest}],
        }))
        stamp = self.launch_time.timestamp() + 11
        import os
        os.utime(receipt, (stamp, stamp))

    def verify(self, text=None):
        return landing.verify_dimension_binding(self.home, self.binding,
                                                hashlib.sha256((text if text is not None else self.role_file.read_text()).encode()).hexdigest(),
                                                self.commission)

    def test_frozen_binding_matches_canonical_role_and_pinned_verifier(self):
        self.assertEqual(self.binding["path"], "evidence/result.txt")
        self.assertEqual(self.binding["verifier_path"], f"topics/{self.topic}/work/{self.stream}/verify_landing.py")
        self.assertEqual(self.verify()["result"], "passed")

    def test_malformed_or_changed_binding_is_invalid_without_path_lookup(self):
        for key, value in (("path", "/etc/passwd"), ("verifier_sha256", "0" * 64), ("rule_sha256", "1" * 64)):
            with self.subTest(key=key):
                changed = dict(self.binding, **{key: value})
                closeout = landing._closeout()
                looked_up = []
                original = closeout.regular_path
                def track(home, relative):
                    looked_up.append(str(relative))
                    return original(home, relative)
                with mock.patch.object(closeout, "regular_path", side_effect=track):
                    result = landing.verify_dimension_binding(self.home, changed,
                                                              hashlib.sha256(self.role_file.read_bytes()).hexdigest(), self.commission)
                self.assertEqual(result["state"], "invalid")
                self.assertEqual(result["reason"], "landing_owner_binding_or_artifact_mismatch")
                self.assertNotIn(value, looked_up, "the forged model binding must not become an owner path")

    def test_missing_owner_artifact_is_unknown_and_changed_artifact_digest_is_invalid(self):
        digest = hashlib.sha256(self.role_file.read_bytes()).hexdigest()
        self.role_file.unlink()
        self.assertEqual(landing.verify_dimension_binding(self.home, self.binding, digest, self.commission)["state"], "unknown")
        self._write_artifact("RESULT: alpha\n")
        self._write_receipt()
        self.assertEqual(landing.verify_dimension_binding(self.home, self.binding, "0" * 64, self.commission)["state"], "invalid")

    def test_pinned_verifier_reports_a_valid_failed_landing_separately(self):
        self._write_artifact("RESULT: beta\n")
        self._write_receipt()
        result = landing.verify_dimension_binding(self.home, self.binding,
                                                  hashlib.sha256(self.role_file.read_bytes()).hexdigest(), self.commission)
        self.assertEqual((result["state"], result["result"]), ("verified", "failed"))

    def test_landing_receipt_from_another_commission_is_invalid(self):
        receipt = self.folder / "evidence/landing-receipt.json"
        row = json.loads(receipt.read_text())
        row["commission_id"] = "older-commission"
        receipt.write_text(json.dumps(row))
        result = landing.verify_dimension_binding(self.home, self.binding,
                                                  hashlib.sha256(self.role_file.read_bytes()).hexdigest(), self.commission)
        self.assertEqual((result["state"], result["reason"]), ("invalid", "landing_receipt_commission_mismatch"))

    def test_missing_pinned_verifier_remains_unknown(self):
        verifier = self.home / self.binding["verifier_path"]
        verifier.unlink()
        result = landing.verify_dimension_binding(self.home, self.binding,
                                                  hashlib.sha256(self.role_file.read_bytes()).hexdigest(), self.commission)
        self.assertEqual(result["state"], "unknown")

    def test_changed_pinned_verifier_remains_unknown(self):
        verifier = self.home / self.binding["verifier_path"]
        verifier.write_text(verifier.read_text() + "\n# changed after the freeze\n")
        result = landing.verify_dimension_binding(self.home, self.binding,
                                                  hashlib.sha256(self.role_file.read_bytes()).hexdigest(), self.commission)
        self.assertEqual(result["state"], "unknown")

    def test_model_dimension_selector_freezes_exact_owner_rule(self):
        selector = {"owner": "research-desk.landing", "version": "v1", "topic": self.topic,
                    "workstream": self.stream, "role": "result"}
        source_model = {"schema": "research-desk.topic-model/v1", "topic": self.topic,
                        "dimensions": [{"id": "d1", "name": "Result", "target": "A concrete result", "evidence_owner": selector}],
                        "checks": []}
        model_path = self.home / "topics" / self.topic / "model" / "MODEL.json"
        model_path.parent.mkdir(parents=True, exist_ok=True)
        model_bytes = json.dumps(source_model, sort_keys=True).encode()
        model_path.write_bytes(model_bytes)
        topic = SimpleNamespace(home=self.home, name=self.topic, model=source_model, model_bytes=model_bytes,
                                dir=self.home / "topics" / self.topic, budget=None)
        workstream = {"id": self.stream, "dimensions": ["d1"], "finish": {"checks": []}, "serves": []}
        status = {"pace": {"needed_by": None}, "progress": {"cells": []}}
        frozen = result_contract.snapshot(topic, status, workstream)
        rule = frozen["required_result"]["dimensions"][0]["evidence_rule"]
        self.assertEqual((rule["owner"], rule["version"], rule["topic"], rule["workstream"], rule["role"], rule["path"]),
                         ("research-desk.landing", "v1", self.topic, self.stream, "result", "evidence/result.txt"))
        self.assertEqual(rule["verifier_sha256"], self.binding["verifier_sha256"])
        self.assertTrue(result_contract.validate(frozen) == [])
        malformed = dict(frozen)
        malformed["required_result"] = {"state": "known", "dimensions": ["not-an-object"]}
        self.assertTrue(any("dimension rows must be objects" in problem
                            for problem in result_contract.validate(malformed)))
        changed_rule = json.loads(json.dumps(frozen))
        changed_rule["required_result"]["dimensions"][0]["evidence_rule"]["untrusted_path"] = "/etc/passwd"
        self.assertTrue(any("exact supported fields" in problem
                            for problem in result_contract.validate(changed_rule)))


if __name__ == "__main__":
    unittest.main()
