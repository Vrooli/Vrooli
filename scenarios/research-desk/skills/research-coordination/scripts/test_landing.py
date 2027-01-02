import datetime as dt
import hashlib
import json
import os
import subprocess
import sys
import tempfile
import time
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import landing  # noqa: E402

GO_LOG = "=== RUN   TestA1Slice\n--- PASS: TestA1Slice (0.20s)\nPASS\nok  \texample.com/a1\t0.2s\n"
SPEC = {"portfolio_gate": "cap.example", "next_task": "Build the A1 slice and retain its focused test log.",
        "owner": "alpha A1 owner", "landing_test": "The A1 slice passes its focused suite and refuses a planted bad input.",
        "checks": {
            "focused-suite": {"command": "go test -count=1 ./a1/...", "require": [r"^--- PASS: TestA1Slice\b",
                                                                                         r"^ok\s+example\.com/a1\b"]},
            "planted-bad-input": {"command": "go test -run TestA1RejectsBadInput ./a1/...", "expect": "fail",
                                  "require": [r"A1: bad input refused"]}},
        "artifacts": {"checkpoint": {"path": "CHECKPOINT.md", "min_bytes": 40,
                                     "require": [r"^## A1 result\b", r"TestA1Slice"]}}}


class LandingTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.home = Path(self.tmp.name)
        self.folder = self.home / "topics" / "alpha" / "work" / "A1"
        self.folder.mkdir(parents=True)
        (self.folder / "BRIEF.md").write_text("# A1\n", encoding="utf-8")

    def tearDown(self):
        self.tmp.cleanup()

    def commission(self, cid="window-1", contract=None, launched=None):
        """A managed commission whose packet binds alpha/A1 to the published verifier."""
        contract = contract or json.loads((self.folder / "LANDING.json").read_text(encoding="utf-8"))
        folder = self.home / "cohorts" / cid
        folder.mkdir(parents=True)
        bound = {"topic": "alpha", "id": "A1", "verification": contract["verification"]}
        (folder / "PACKET.json").write_text(json.dumps({"schema": "research-desk.packet/v1", "commission_id": cid,
                                                        "spec": {"manager_runtime": "agent-manager",
                                                                 "landing_targets": [bound]}}))
        at = (launched or dt.datetime.now(dt.timezone.utc) - dt.timedelta(minutes=30)).isoformat()
        authority = {"source": "agent_provenance", "actor_kind": "agent", "actor_id": "manager-run",
                     "operation": "research.launch", "target": f"research-desk:commission/{cid}",
                     "grant_id": "research-owner", "checked_at": at}
        launch = {"schema": "research-desk.launch/v1", "commission_id": cid, "launched_by": "desk",
                  "managed_run_id": "76a4082b-3973-4c03-91a5-1443ca3a67e3",
                  "web_console_session_id": "web-session-1", "thread_id": "thread-1",
                  "steps": [{"step": "goal_sent", "at": at}, {"step": "goal_verified", "at": at}],
                  "failed": None, "authority": authority, "managed_checks": [authority]}
        (folder / "LAUNCH.json").write_text(json.dumps(launch))
        return cid

    def rewrite_launch(self, cid, **changes):
        path = self.home / "cohorts" / cid / "LAUNCH.json"
        launch = json.loads(path.read_text(encoding="utf-8"))
        launch.update(changes)
        path.write_text(json.dumps(launch), encoding="utf-8")

    def retained(self, rel, text, *, age=None):
        path = self.folder / rel
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text, encoding="utf-8")
        if age is not None:
            old = time.time() - age
            os.utime(path, (old, old))
        return hashlib.sha256(path.read_bytes()).hexdigest()

    def receipt(self, cid="window-1", *, log=GO_LOG, command="go test -count=1 ./a1/...", age=None,
                checkpoint="# Checkpoint\n\n## A1 result\n\nTestA1Slice passed on the served build.\n"):
        return {"schema": landing.RECEIPT, "workstream": "A1", "commission_id": cid, "claim": "The A1 slice works.",
                "limits": "Local fixture only.", "queue": "A1 row: landed",
                "checks": [{"id": "focused-suite", "command": command, "exit_code": 0, "log": "evidence/suite.log",
                            "sha256": self.retained("evidence/suite.log", log, age=age)},
                           {"id": "planted-bad-input", "command": "go test -run TestA1RejectsBadInput ./a1/...",
                            "exit_code": 1, "log": "evidence/bad.log",
                            "sha256": self.retained("evidence/bad.log", "--- FAIL: TestA1RejectsBadInput\nA1: bad input refused\nFAIL\n")}],
                "artifacts": [{"role": "checkpoint", "path": "CHECKPOINT.md",
                               "sha256": self.retained("CHECKPOINT.md", checkpoint)}]}

    def verify(self, receipt):
        evidence = self.folder / landing.EVIDENCE
        evidence.parent.mkdir(exist_ok=True)
        evidence.write_text(json.dumps(receipt), encoding="utf-8")
        run = subprocess.run([sys.executable, "-I", str(self.folder / landing.VERIFIER), str(evidence)],
                             cwd=self.folder, capture_output=True, text=True, check=False)
        return run.returncode, run.stdout.strip(), run.stderr

    def test_the_pinned_verifier_passes_real_bound_evidence_and_refuses_every_hollow_variant(self):
        contract = landing.write(self.home, "alpha", "A1", SPEC)
        self.assertEqual(contract["evidence_path"], "topics/alpha/work/A1/evidence/landing-receipt.json")
        self.assertEqual(contract["verification"]["sha256"],
                         hashlib.sha256((self.folder / landing.VERIFIER).read_bytes()).hexdigest())
        self.assertEqual(landing.write(self.home, "alpha", "A1", SPEC), contract)
        self.assertEqual(landing.check(self.home, "alpha", "A1"), [])
        cid = self.commission()
        self.assertEqual(self.verify(self.receipt(cid))[:2], (0, "passed"))
        hollow = {
            "command `true`": (lambda: self.receipt(cid, command="true"), "is not the pinned command"),
            "different literal command": (lambda: self.receipt(cid, command="go test ./a1"), "is not the pinned command"),
            "log saying only ok": (lambda: self.receipt(cid, log="ok\n"), "does not show"),
            "a failure line": (lambda: self.receipt(cid, log=GO_LOG + "--- FAIL: TestB\n"), "shows a failure"),
            "a log older than the launch": (lambda: self.receipt(cid, age=3600), "predates the commission's launch"),
            "filler checkpoint": (lambda: self.receipt(cid, checkpoint="# Checkpoint\n\nTODO TODO TODO TODO TODO TODO\n"),
                                  "does not show"),
            "an unbound commission": (lambda: self.receipt("someone-else"), "no exact Research Desk packet"),
        }
        for label, (build, why) in hollow.items():
            with self.subTest(label):
                code, out, err = self.verify(build())
                self.assertEqual((code, out), (1, "failed"))
                self.assertIn(why, err)
        moved = self.receipt(cid)
        moved["artifacts"][0]["path"] = "elsewhere.md"
        self.assertIn("must be at CHECKPOINT.md", self.verify(moved)[2])
        tampered = self.receipt(cid)
        (self.folder / "CHECKPOINT.md").write_text("# Edited later\n", encoding="utf-8")
        self.assertIn("does not match its recorded sha256", self.verify(tampered)[2])

    def test_terminal_agent_manager_run_and_self_report_do_not_establish_research_landing(self):
        """Runtime completion is Agent Manager evidence; landing is proved by pinned research evidence."""
        landing.write(self.home, "alpha", "A1", SPEC)
        cid = self.commission()
        receipt = self.receipt(cid)
        receipt["claim"] = "The run completed successfully and its goal was met."
        receipt["run_status"] = "completed"
        receipt["run_goal_status"] = "success"
        receipt["checks"] = []
        receipt["artifacts"] = []

        code, output, error = self.verify(receipt)

        self.assertEqual((code, output), (1, "failed"))
        self.assertIn("check focused-suite is not recorded", error)
        self.assertIn("artifact checkpoint is not recorded", error)

    def test_opencode_landing_checks_packet_and_engine_session(self):
        landing.write(self.home, "alpha", "A1", SPEC)
        cid = self.commission()
        self.rewrite_launch(cid, manager_runner="opencode", managed_session_id="ses_engine")
        self.assertIn("mismatched managed runner", self.verify(self.receipt(cid))[2])
        path = self.home / "cohorts" / cid / "PACKET.json"
        packet = json.loads(path.read_text())
        packet["spec"]["manager_runner"] = "opencode"
        path.write_text(json.dumps(packet))
        self.assertIn("engine session binding", self.verify(self.receipt(cid))[2])
        self.rewrite_launch(cid, web_console_session_id=None, thread_id=None)
        self.assertIn("engine session binding", self.verify(self.receipt(cid))[2])
        self.rewrite_launch(cid, goal_delivery="prompt_carried")
        self.assertEqual(self.verify(self.receipt(cid))[0], 0)

    def test_landing_requires_the_exact_successful_managed_run_and_launch_effect(self):
        landing.write(self.home, "alpha", "A1", SPEC)

        missing_run = self.commission("missing-run")
        self.rewrite_launch(missing_run, managed_run_id=None)
        self.assertIn("no canonical managed_run_id", self.verify(self.receipt(missing_run))[2])

        noncanonical_run = self.commission("noncanonical-run")
        self.rewrite_launch(noncanonical_run, managed_run_id="76A4082B-3973-4C03-91A5-1443CA3A67E3")
        self.assertIn("no canonical managed_run_id", self.verify(self.receipt(noncanonical_run))[2])

        for field, value, phrase in (
                ("operation", "research.control", "mismatched research.launch authority"),
                ("target", "research-desk:commission:foreign", "mismatched research.launch authority"),
                ("actor_id", "other-run", "not one of its retained managed checks"),
                ("source", "", "mismatched research.launch authority"),
                ("checked_at", "2026-12-08T12:00:00Z", "successful managed launch bound to its authority timing")):
            with self.subTest(field=field):
                cid = self.commission("bad-authority-" + field)
                launch = json.loads((self.home / "cohorts" / cid / "LAUNCH.json").read_text(encoding="utf-8"))
                launch["authority"][field] = value
                checks = launch["managed_checks"]
                if field == "checked_at":
                    checks = [dict(launch["authority"])]
                self.rewrite_launch(cid, authority=launch["authority"], managed_checks=checks)
                self.assertIn(phrase, self.verify(self.receipt(cid))[2])

        mismatch = self.commission("missing-managed-check")
        self.rewrite_launch(mismatch, managed_checks=[])
        self.assertIn("not one of its retained managed checks", self.verify(self.receipt(mismatch))[2])

        failed = self.commission("failed-managed-launch")
        self.rewrite_launch(failed, failed={"step": "goal_verified", "reason": "unavailable"})
        self.assertIn("no exact successful Desk launch record", self.verify(self.receipt(failed))[2])

        native = self.commission("native-launch")
        self.rewrite_launch(native, launched_by="hand", managed_run_id=None)
        self.assertIn("no exact successful Desk launch record", self.verify(self.receipt(native))[2])

        historical = self.commission("historical-launch")
        self.rewrite_launch(historical, schema=None)
        self.assertIn("no exact successful Desk launch record", self.verify(self.receipt(historical))[2])

    def test_a_landing_receipt_replayed_across_commissions_is_stale_for_the_new_managed_run(self):
        landing.write(self.home, "alpha", "A1", SPEC)
        first = self.commission("first-run", launched=dt.datetime.now(dt.timezone.utc) - dt.timedelta(minutes=1))
        replay = self.receipt(first)
        time.sleep(0.02)
        second = self.commission("second-run", launched=dt.datetime.now(dt.timezone.utc))
        replay["commission_id"] = second

        code, output, error = self.verify(replay)

        self.assertEqual((code, output), (1, "failed"))
        self.assertIn("predates the commission's launch", error)

    def test_literal_commands_keep_metacharacters_and_exact_noops_are_refused(self):
        command = "  grep -E '^((TestA|TestB)).*$' file.txt  "
        spec = dict(SPEC, checks={"suite": {"command": command, "require": [r"^--- PASS: TestA"]}},
                    artifacts={})
        contract = landing.write(self.home, "alpha", "A1", spec)
        self.assertEqual(landing.rules(spec)["checks"]["suite"]["command"], command.strip())
        self.assertIn("TestA|TestB", (self.folder / landing.VERIFIER).read_text(encoding="utf-8"))
        self.assertIn(".*$", (self.folder / landing.VERIFIER).read_text(encoding="utf-8"))
        self.assertEqual(contract["verification"]["path"], "topics/alpha/work/A1/verify_landing.py")

        another_folder = self.home / "topics" / "alpha" / "work" / "A2"
        another_folder.mkdir(parents=True)
        (another_folder / "BRIEF.md").write_text("# A2\n", encoding="utf-8")
        for noop in landing.HOLLOW_COMMANDS:
            with self.subTest(noop=noop), self.assertRaisesRegex(ValueError, "non-empty literal|hollow no-op"):
                landing.write(self.home, "alpha", "A2",
                              dict(SPEC, checks={"suite": {"command": noop, "require": ["TestA"]}},
                                   artifacts={}))

    def test_log_and_artifact_requirements_remain_regex_checked(self):
        invalid = (
            ({"command": "go test ./a1/...", "require": [".*"]}, "admits the hollow"),
            ({"command": "go test ./a1/...", "require": [r"\bok\b"]}, "admits the hollow"),
            ({"command": "go test ./a1/...", "require": [r"\d+ passed"]}, "admits the hollow"),
            ({"command": "go test ./a1/...", "require": []}, "require must list"),
            ({"command": "go test ./a1/...", "require": ["x"], "expect": "maybe"}, "expect must be"),
        )
        for check, why in invalid:
            with self.subTest(check=check), self.assertRaisesRegex(ValueError, why):
                landing.write(self.home, "alpha", "A1", dict(SPEC, checks={"suite": check}, artifacts={}))

    def test_a_pinned_verifier_or_contract_is_never_rewritten(self):
        landing.write(self.home, "alpha", "A1", SPEC)
        other = dict(SPEC, checks={"other": {"command": "pytest tests/test_a1.py", "require": [r"test_a1\.py::test_slice PASSED"]}})
        with self.assertRaisesRegex(ValueError, "never rewritten"):
            landing.write(self.home, "alpha", "A1", other)
        with self.assertRaisesRegex(ValueError, "another contract"):
            landing.write(self.home, "alpha", "A1", dict(SPEC, owner="someone else"))
        with self.assertRaisesRegex(ValueError, "BRIEF.md"):
            landing.write(self.home, "alpha", "A2", SPEC)

    def test_check_reports_non_protocol_and_retired_verifiers_and_skips_aliases(self):
        landing.write(self.home, "alpha", "A1", SPEC)
        contract = json.loads((self.folder / "LANDING.json").read_text(encoding="utf-8"))
        for source, why in (("import sys\nprint('missing', file=sys.stderr)\nraise SystemExit(1)\n", "must print `failed` and exit 1"),
                            ("RECEIPT = 'research-landing-receipt/v1'\nprint('failed')\nraise SystemExit(1)\n", "retired v1 template")):
            (self.folder / landing.VERIFIER).write_text(source, encoding="utf-8")
            contract["verification"]["sha256"] = hashlib.sha256(source.encode()).hexdigest()
            (self.folder / "LANDING.json").write_text(json.dumps(contract), encoding="utf-8")
            found = landing.check(self.home, "alpha", "A1")
            self.assertEqual(len(found), 1)
            self.assertIn(why, found[0])
        (self.home / "topics" / "alpha-alias").symlink_to(self.home / "topics" / "alpha")
        self.assertEqual(list(landing.contracts(self.home)), [("alpha", "A1")])


if __name__ == "__main__":
    unittest.main()
