"""Tests for research_model/certificate.py and shadow.py (SPEC §10). Run: python3 -I test_certificate.py.

The proving ground is the wave-1 topic models in testdata/model/. Lean is never needed to see staleness or to degrade:
a missing, wrong or timed-out Lean is the planted fault, made through VROOLI_LEAN or the runner's subprocess call.
"""

from __future__ import annotations

import hashlib
import io
import json
import os
import shutil
import stat
import subprocess
import sys
import tempfile
import time
import unittest
from contextlib import redirect_stderr, redirect_stdout
from pathlib import Path
from unittest import mock

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).resolve().parent))
import model  # noqa: E402
import model_verify  # noqa: E402
from research_model import certificate, shadow  # noqa: E402

DATA = Path(__file__).resolve().parent / "testdata" / "model"
ROOT = Path(__file__).resolve().parent.parent
BOOKS, VIDEO, DEVICES, INCOME = ("niche-book-production", "ai-video-production-and-funnels",
                                 "device-control-and-ambient-devices", "portfolio-income-modeling")
OLD = "0" * 64


def receipt(**changes) -> dict:
    """The shape model_verify.attest returns, bound to the installed checker unless a field says otherwise."""
    return {"status": "verified", "lean": "Lean (version 4.33.1, test)", **certificate.identity(), "proof_sha256": "p" * 64,
            "summary_sha256": "s" * 64, "axiom_audit": [], "theorems": list(model_verify.THEOREMS),
            "checked": {"workstreams": 1}, "boundary": "test", **changes}


class Home(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.home = Path(self.tmp.name) / "home"
        (self.home / "cohorts").mkdir(parents=True)
        shutil.copytree(DATA, self.home / "topics")

    def folder(self, topic: str) -> Path:
        return self.home / "topics" / topic / "model"

    def run_main(self, *argv, env=None):
        out, err = io.StringIO(), io.StringIO()
        with redirect_stdout(out), redirect_stderr(err), mock.patch.dict(os.environ, env or {}):
            try:
                code = model.main([*argv, "--home", str(self.home)])
            except SystemExit as exc:
                code = exc.code
        return code, out.getvalue(), err.getvalue()

    def status(self, topic: str, *, env=None, verified=None) -> dict:
        """`model.py status` over the real evaluator; `verified` stands in for Lean's receipt."""
        patch = mock.patch.object(model_verify, "receipt", return_value=verified) if verified else mock.MagicMock()
        with patch:
            code, _, err = self.run_main("status", "--topic", topic, env=env)
        self.assertEqual(code, 0, err)
        return json.loads((self.folder(topic) / "STATUS.json").read_text())

    def stale(self, *extra) -> dict:
        code, out, err = self.run_main("certify", "--stale", "--json", *extra)
        self.assertEqual(code, 0, err)
        return json.loads(out)

    def put_certificate(self, topic: str, **changes) -> dict:
        status = self.status(topic, verified=receipt())
        status["certificate"] = {**status["certificate"], **changes}
        (self.folder(topic) / "STATUS.json").write_text(json.dumps(status))
        return status


class Staleness(Home):
    def test_a_status_from_an_older_checker_is_listed_and_explained(self):
        self.put_certificate(DEVICES, checker_sha256=OLD)
        self.put_certificate(BOOKS)  # certified by the installed checker
        rows = {r["topic"]: r for r in self.stale()["stale"]}
        self.assertEqual(set(rows), {DEVICES, VIDEO, INCOME})  # the other two have no STATUS at all
        self.assertEqual(rows[DEVICES]["label"], certificate.OLDER)
        self.assertEqual(rows[VIDEO]["label"], "no certificate")
        code, out, _ = self.run_main("explain", "--topic", DEVICES)
        self.assertIn(f"certificate: {certificate.OLDER}", out)
        code, out, _ = self.run_main("explain", "--topic", DEVICES, "--json")
        read = json.loads(out)["certificate"]
        self.assertEqual((read["status"], read["current"], read["label"]), ("verified", False, certificate.OLDER))
        code, out, _ = self.run_main("explain", "--topic", BOOKS, "--json")
        self.assertIs(json.loads(out)["certificate"]["current"], True)
        self.assertNotIn("certificate:", self.run_main("explain", "--topic", BOOKS)[1])

    def test_an_older_plan_kernel_alone_makes_a_certificate_stale(self):
        self.put_certificate(DEVICES, kernel_sha256=OLD)
        self.assertEqual([r["topic"] for r in self.stale("--topic", DEVICES)["stale"]], [DEVICES])

    def test_readers_get_current_filled_in_without_it_being_stored(self):
        self.put_certificate(DEVICES, checker_sha256=OLD)
        path = self.folder(DEVICES) / "STATUS.json"
        self.assertNotIn("current", json.loads(path.read_text())["certificate"])
        self.assertIs(certificate.read_status(path)["certificate"]["current"], False)
        self.put_certificate(DEVICES)
        self.assertIs(certificate.read_status(path)["certificate"]["current"], True)
        self.assertIsNone(certificate.read_status(self.home / "nothing.json"))

    def test_an_unreadable_installed_checker_is_unknown_not_stale_not_current(self):
        self.put_certificate(DEVICES)
        with mock.patch.object(certificate, "identity", side_effect=model_verify.VerificationError("half installed")):
            read, lines = certificate.explain_reading(self.folder(DEVICES))
        self.assertIsNone(read["current"])
        self.assertEqual(len(lines), 1)

    def test_certify_wants_one_mode(self):
        self.assertEqual(self.run_main("certify")[0], 2)
        self.assertEqual(self.run_main("certify", "--stale", "--shadow", str(ROOT))[0], 2)


class Degrade(Home):
    def lean_missing(self):
        return {model_verify.runner.ENV: str(Path(self.tmp.name) / "no-lean")}

    def test_lean_missing_keeps_the_last_verified_certificate_and_stops_nothing(self):
        before = self.status(INCOME, verified=receipt(checker_sha256=OLD, proof_sha256="a" * 64))
        code, out, err = self.run_main("status", "--topic", INCOME, env=self.lean_missing())
        self.assertEqual(code, 0, err)  # unverified is not a failure
        self.assertIn("Lean structural certificate unverified", out)
        cert = json.loads((self.folder(INCOME) / "STATUS.json").read_text())["certificate"]
        self.assertEqual(cert["status"], "unverified")
        self.assertIn("no-lean", cert["reason"] + "")
        self.assertEqual(cert["last_verified"]["at"], before["computed_at"])
        self.assertEqual((cert["last_verified"]["checker_sha256"], cert["last_verified"]["proof_sha256"]), (OLD, "a" * 64))
        explained = json.loads(self.run_main("explain", "--topic", INCOME, "--json")[1])
        self.assertEqual(explained["certificate"]["status"], "unverified")
        self.assertIn("last verified", explained["certificate"]["label"])
        self.assertIn("an older checker", explained["certificate"]["label"])
        self.assertIn(INCOME, [r["topic"] for r in self.stale()["stale"]])

    def test_a_second_outage_keeps_the_original_last_verified(self):
        before = self.status(INCOME, verified=receipt())
        first = self.status(INCOME, env=self.lean_missing())["certificate"]
        second = self.status(INCOME, env=self.lean_missing())["certificate"]
        self.assertEqual(second["last_verified"], first["last_verified"])
        self.assertEqual(second["last_verified"]["at"], before["computed_at"])

    def test_the_first_certificate_ever_can_be_unverified(self):
        cert = self.status(INCOME, env=self.lean_missing())["certificate"]
        self.assertEqual((cert["status"], cert["last_verified"]), ("unverified", None))
        self.assertIn("never verified before", certificate.reading({"certificate": cert}, certificate.identity())["label"])

    def test_a_wrong_lean_version_is_unverified(self):
        stub = Path(self.tmp.name) / "lean"
        stub.write_text("#!/bin/sh\necho 'Lean (version 4.0.1, x86_64-unknown-linux-gnu)'\n")
        stub.chmod(stub.stat().st_mode | stat.S_IXUSR)
        cert = self.status(INCOME, env={model_verify.runner.ENV: str(stub)})["certificate"]
        self.assertEqual(cert["status"], "unverified")
        self.assertIn("Expected Lean", cert["reason"])

    def test_a_lean_that_times_out_is_unverified(self):
        timeout = subprocess.TimeoutExpired(["lean"], 300)
        with mock.patch.object(model_verify.runner.subprocess, "run", side_effect=timeout):
            cert = self.status(INCOME)["certificate"]
        self.assertEqual(cert["status"], "unverified")

    def refuse(self, **fields):
        refused = {"status": "refused", "reason": "Lean refused the status certificate", "failing": [], **fields}
        with mock.patch.object(model_verify, "receipt", return_value=refused):
            return self.run_main("status", "--topic", INCOME)[0], json.loads(
                (self.folder(INCOME) / "STATUS.json").read_text())["certificate"]

    def test_a_refusal_naming_failing_claims_stays_refused_and_keeps_last_verified(self):
        before = self.status(INCOME, verified=receipt())
        code, cert = self.refuse(failing=["plan"])
        self.assertEqual((code, cert["status"], cert["last_verified"]["at"]), (1, "refused", before["computed_at"]))
        self.assertIn("last verified", certificate.reading({"certificate": cert}, certificate.identity())["label"])
        code, again = self.refuse(failing=["plan"])  # a second refusal still points at the last verified receipt
        self.assertEqual(again["last_verified"], cert["last_verified"])

    def test_a_refusal_naming_no_claim_is_the_checker_failing_so_unverified_and_stops_nothing(self):
        """The 21:50Z outage: sorryAx in two proofs refused every status; no claim was wrong."""
        before = self.status(INCOME, verified=receipt())
        code, cert = self.refuse(reason="Lean refused the status certificate; axioms outside the allowed set: ['sorryAx']")
        self.assertEqual((code, cert["status"]), (0, "unverified"))
        self.assertIn("the checker itself failed", cert["reason"])
        self.assertIn("sorryAx", cert["reason"])
        self.assertEqual(cert["last_verified"]["at"], before["computed_at"])

    def test_a_window_plan_degrades_the_same_way(self):
        for failing, status, code in (([], "unverified", 0), (["plan"], "refused", 1)):
            refused = {"status": "refused", "reason": "Lean refused", "failing": failing}
            with mock.patch.object(model_verify, "receipt", return_value=refused):
                got, out, err = self.run_main("plan", "--topics", INCOME, "--hours", "10", "--owners", "1", "--json")
            self.assertEqual((got, json.loads(out)["certificate"]["status"]), (code, status), err)

    def test_while_an_install_stands_certificates_are_unverified_without_running_lean(self):
        self.status(INCOME, verified=receipt())
        marker = Path(self.tmp.name) / ".install-in-progress"
        marker.write_text("{}")
        with mock.patch.object(certificate, "INSTALLING", marker), \
                mock.patch.object(model_verify, "receipt", side_effect=AssertionError("Lean must not run")):
            code, _, err = self.run_main("status", "--topic", INCOME)
        self.assertEqual(code, 0, err)
        cert = json.loads((self.folder(INCOME) / "STATUS.json").read_text())["certificate"]
        self.assertEqual((cert["status"], cert["reason"]), ("unverified", "an upgrade is installing"))
        self.assertTrue(cert["last_verified"])

    def test_an_install_marker_left_by_a_crash_expires(self):
        marker = Path(self.tmp.name) / ".install-in-progress"
        marker.write_text("{}")
        with mock.patch.object(certificate, "INSTALLING", marker):
            self.assertTrue(certificate.installing())
            old = time.time() - certificate.INSTALL_WINDOW - 1
            os.utime(marker, (old, old))
            self.assertFalse(certificate.installing())

    def test_packet_and_mission_check_read_an_unverified_status_without_failing(self):
        import mission_check
        self.status(INCOME, env=self.lean_missing())
        report = mission_check.TopicReport(INCOME)
        mission_check.status_file(report, model.Topic(self.home, INCOME))
        self.assertEqual(report.errors, [])
        self.assertEqual([w for w in report.warnings if "certif" in w], [])


class Shadow(Home):
    def tree(self, name: str) -> Path:
        out = Path(self.tmp.name) / name
        keep = shutil.ignore_patterns("testdata", "__pycache__", "test_*.py", "*.tmp*")
        for part in ("scripts", "verification", "references"):
            shutil.copytree(ROOT / part, out / part, ignore=keep)
        return out

    def candidate_with_one_rule_change(self) -> Path:
        tree = self.tree("candidate")
        path = tree / "scripts" / "research_model" / "next_move.py"
        text = path.read_text()
        self.assertIn("is above its limit.", text)
        path.write_text(text.replace("is above its limit.", "is over its limit."))
        return tree

    def shadow(self, tree: Path, *extra, env=None):
        code, out, err = self.run_main("certify", "--shadow", str(tree), "--json", "--jobs", "4", *extra,
                                       env={model_verify.runner.ENV: str(Path(self.tmp.name) / "no-lean"), **(env or {})})
        return code, json.loads(out), err

    def test_a_rule_change_reports_exactly_that_topics_changed_claims(self):
        tree = self.candidate_with_one_rule_change()
        keep = Path(self.tmp.name) / "kept"
        topics_before = self.tree_digest(self.home / "topics")
        code, result, err = self.shadow(tree, "--keep", str(keep))
        self.assertEqual(self.tree_digest(self.home / "topics"), topics_before, "the topics are never written")
        by = {r["topic"]: r for r in result["topics"]}
        self.assertEqual({t for t, r in by.items() if r["changes"]}, {DEVICES})
        self.assertEqual([(c["path"], c["old"], c["new"]) for c in by[DEVICES]["changes"]],
                         [("workstreams[DC7].next.why", "The quota_pct reading is above its limit.",
                           "The quota_pct reading is over its limit.")])
        self.assertEqual(code, 1)
        text = (keep / "SHADOW.md").read_text()
        self.assertIn("`workstreams[DC7].next.why` changed", text)
        self.assertEqual(json.loads((keep / "SHADOW.json").read_text())["counts"], result["counts"])
        self.assertTrue((keep / DEVICES / "STATUS.json").is_file())

    def test_the_installed_tree_against_itself_changes_nothing(self):
        code, result, err = self.shadow(ROOT)
        self.assertEqual([r["topic"] for r in result["topics"]], sorted([BOOKS, VIDEO, DEVICES, INCOME]))
        self.assertEqual([r["changes"] for r in result["topics"]], [[]] * 4)
        self.assertEqual({r["state"] for r in result["topics"]}, {"unverified"})  # Lean is missing here, by design

    def test_a_candidate_that_cannot_certify_blocks_the_install_and_names_who_was_verified(self):
        self.put_certificate(DEVICES)  # verified today
        keep = Path(self.tmp.name) / "kept"
        code, result, _ = self.shadow(ROOT, "--keep", str(keep))  # Lean is missing: the candidate certifies nothing
        self.assertEqual(code, 1)
        self.assertEqual(result["blocking"], sorted([BOOKS, VIDEO, DEVICES, INCOME]))
        self.assertEqual(result["regressed"], [DEVICES])
        text = (keep / "SHADOW.md").read_text()
        self.assertIn("**DO NOT INSTALL.** The candidate cannot certify 4 topic(s); 1 had a verified certificate: " + DEVICES, text)
        self.assertEqual(json.loads((keep / "SHADOW.json").read_text())["candidate"], str(ROOT.resolve()))

    def test_a_directory_that_is_not_a_tree_is_refused(self):
        code, _, err = self.run_main("certify", "--shadow", str(self.home), "--topic", INCOME)
        self.assertEqual(code, 2)
        self.assertIn("no scripts/model.py", err)

    def tree_digest(self, root: Path) -> str:
        h = hashlib.sha256()
        for p in sorted(root.rglob("*")):
            if p.is_file():
                h.update(f"{p.relative_to(root)}\0{p.stat().st_mtime_ns}\0".encode() + p.read_bytes())
        return h.hexdigest()


class Verdicts(unittest.TestCase):
    """`one` names each topic's state; the candidate's STATUS is stood in for, the rest is the installed evaluator."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.home = Path(self.tmp.name)
        shutil.copytree(DATA, self.home / "topics")
        topic, self.installed, _ = shadow.compute(self.home, INCOME, certify=False)

    def verdict(self, mutate=lambda s: None, **cert) -> dict:
        status = json.loads(json.dumps(self.installed))
        status["certificate"] = receipt(**cert)
        mutate(status)
        with mock.patch.object(shadow, "candidate_status", return_value=(status, "")):
            return shadow.one(self.home, Path("model.py"), INCOME, self.home)

    def test_states(self):
        self.assertEqual(self.verdict()["state"], "same")
        changed = self.verdict(lambda s: s["workstreams"][0]["next"].update(move="watch"))
        self.assertEqual((changed["state"], changed["changes"][0]["path"]), ("changed", f"workstreams[{self.installed['workstreams'][0]['id']}].next.move"))
        self.assertEqual(self.verdict(theorems=model_verify.THEOREMS[:-1])["state"], "weaker")
        self.assertEqual(self.verdict(theorems=[*model_verify.THEOREMS, "newOne"])["state"], "same")
        refused = self.verdict(status="refused", reason="no")
        self.assertEqual((refused["state"], refused["certificate"]["reason"]), ("refused", "no"))
        self.assertEqual(self.verdict(status="unverified")["state"], "unverified")

    def test_a_candidate_that_writes_nothing_is_an_error_row_not_a_crash(self):
        with mock.patch.object(shadow, "candidate_status", return_value=(None, "boom")):
            row = shadow.one(self.home, Path("model.py"), INCOME, self.home)
        self.assertEqual((row["state"], row["why"]), ("error", "the candidate wrote no STATUS: boom"))

    def test_diff(self):
        d = shadow.diff
        self.assertEqual(d({"a": 1}, {"a": 1}), [])
        self.assertEqual(d({"a": 1, "b": 2}, {"a": 2, "c": 3}),
                         [{"path": "a", "kind": "changed", "old": 1, "new": 2}, {"path": "b", "kind": "removed", "old": 2, "new": None},
                          {"path": "c", "kind": "added", "old": None, "new": 3}])
        rows = lambda *xs: [{"id": i, "v": v} for i, v in xs]  # rows with unique ids compare by id, order aside
        self.assertEqual(d({"w": rows(("x", 1), ("y", 2))}, {"w": rows(("y", 3), ("x", 1))}),
                         [{"path": "w[y].v", "kind": "changed", "old": 2, "new": 3}])
        self.assertEqual(d({"w": rows(("x", 1))}, {"w": rows(("x", 1), ("z", 9))})[0]["kind"], "added")
        self.assertEqual(d({"g": [{"what": "a"}, {"what": "b"}]}, {"g": [{"what": "b"}, {"what": "c"}]}),
                         [{"path": "g", "kind": "changed", "old": [{"what": "a"}], "new": [{"what": "c"}]}])
        self.assertEqual(d({"g": [1, 2]}, {"g": [2, 1]}), [{"path": "g", "kind": "reordered", "old": None, "new": None}])


if __name__ == "__main__":
    unittest.main()
