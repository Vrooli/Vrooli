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
            "focused-suite": {"command": r"go test (?:-count=1 )?\./a1/\.\.\.", "require": [r"^--- PASS: TestA1Slice\b",
                                                                                         r"^ok\s+example\.com/a1\b"]},
            "planted-bad-input": {"command": r"go test -run TestA1RejectsBadInput \./a1/\.\.\.", "expect": "fail",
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
        """A launched commission whose packet binds alpha/A1 to the published verifier."""
        contract = contract or json.loads((self.folder / "LANDING.json").read_text(encoding="utf-8"))
        folder = self.home / "cohorts" / cid
        folder.mkdir(parents=True)
        bound = {"topic": "alpha", "id": "A1", "verification": contract["verification"]}
        (folder / "PACKET.json").write_text(json.dumps({"commission_id": cid, "spec": {"landing_targets": [bound]}}))
        at = (launched or dt.datetime.now(dt.timezone.utc) - dt.timedelta(minutes=30)).isoformat()
        (folder / "LAUNCH.json").write_text(json.dumps({"commission_id": cid, "steps": [
            {"step": "goal_sent", "at": at}, {"step": "goal_verified", "at": at}]}))
        return cid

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
            "log saying only ok": (lambda: self.receipt(cid, log="ok\n"), "does not show"),
            "a failure line": (lambda: self.receipt(cid, log=GO_LOG + "--- FAIL: TestB\n"), "shows a failure"),
            "a log older than the launch": (lambda: self.receipt(cid, age=3600), "predates the commission's launch"),
            "filler checkpoint": (lambda: self.receipt(cid, checkpoint="# Checkpoint\n\nTODO TODO TODO TODO TODO TODO\n"),
                                  "does not show"),
            "an unbound commission": (lambda: self.receipt("someone-else"), "does not bind"),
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

    def test_generic_patterns_that_a_hollow_result_satisfies_are_refused(self):
        for check, why in (({"command": ".*", "require": [r"TestA1"]}, "admits the hollow"),
                           ({"command": r"go test \./a1", "require": [r"\bok\b"]}, "admits the hollow"),
                           ({"command": r"go test \./a1", "require": [r"\d+ passed"]}, "admits the hollow"),
                           ({"command": r"go test \./a1", "require": []}, "require must list"),
                           ({"command": r"go test \./a1", "require": ["x"], "expect": "maybe"}, "expect must be")):
            with self.subTest(check=check), self.assertRaisesRegex(ValueError, why):
                landing.write(self.home, "alpha", "A1", dict(SPEC, checks={"suite": check}, artifacts={}))
        self.assertFalse((self.folder / landing.VERIFIER).exists())

    def test_a_pinned_verifier_or_contract_is_never_rewritten(self):
        landing.write(self.home, "alpha", "A1", SPEC)
        other = dict(SPEC, checks={"other": {"command": r"pytest tests/test_a1\.py", "require": [r"test_a1\.py::test_slice PASSED"]}})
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
