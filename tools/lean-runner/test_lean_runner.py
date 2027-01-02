"""Tests for lean_runner.py. Fake toolchains stand in for Lean; one real run uses the pinned toolchain when installed.

Run: python3 -m unittest discover -s tools/lean-runner
"""
import os
from pathlib import Path
import stat
import tempfile
import textwrap
import unittest
from unittest import mock

import lean_runner as lr

# A fake `lean`: `--version` names the version in $FAKE_VERSION; a run behaves as the proof's first word says and
# appends one line to $FAKE_LOG per run (so tests count attempts and see the file name Lean was given).
FAKE = textwrap.dedent('''\
    #!/usr/bin/env python3
    import os, sys, time
    if sys.argv[1] == "--version":
        print(f"Lean (version {os.environ.get('FAKE_VERSION', '4.33.1')}, x86_64-unknown-linux-gnu, Release)")
        sys.exit(0)
    path = sys.argv[1]
    mode = open(path).read().split()[0]
    runs = open(os.environ["FAKE_LOG"], "a")
    runs.write(os.path.basename(path) + " " + os.getcwd() + "\\n"); runs.close()
    attempts = sum(1 for _ in open(os.environ["FAKE_LOG"]))
    if mode == "slow" or (mode == "flaky" and attempts == 1):
        time.sleep(5)
    if mode == "exit":
        print("'t' does not depend on any axioms"); print("boom", file=sys.stderr); sys.exit(1)
    if mode == "count":
        print("'t' does not depend on any axioms")
    elif mode == "stray":
        print("'t' does not depend on any axioms"); print("'u' depends on axioms: [propext, sorryAx]")
    elif mode == "classical":
        print("'t' depends on axioms: [propext, Classical.choice, Quot.sound]")
    elif mode == "failrows":
        print("FAIL row-one"); print("FAIL row-two"); print("'t' does not depend on any axioms"); sys.exit(1)
    elif mode == "long":
        print("x" * 4000); print("'t' does not depend on any axioms"); print("'u' depends on axioms: [sorryAx]")
    else:
        print("'t' does not depend on any axioms"); print("'u' depends on axioms: [propext]")
''')


class FakeLean(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.dir = Path(temp.name)
        self.lean = self.dir / "lean"
        self.lean.write_text(FAKE)
        self.lean.chmod(self.lean.stat().st_mode | stat.S_IXUSR)
        self.log = self.dir / "runs.log"
        env = mock.patch.dict(os.environ, {lr.ENV: str(self.lean), "FAKE_LOG": str(self.log)})
        env.start()
        self.addCleanup(env.stop)
        os.environ.pop("FAKE_VERSION", None)

    def attempts(self):
        return len(self.log.read_text().splitlines()) if self.log.exists() else 0

    def test_a_passing_proof_returns_the_version_and_audit_and_runs_in_a_temp_folder(self):
        version, audit = lr.run(b"ok\n", 2, refused="refused")
        self.assertEqual(version, "Lean (version 4.33.1, x86_64-unknown-linux-gnu, Release)")
        self.assertEqual(audit, ["'t' does not depend on any axioms", "'u' depends on axioms: [propext]"])
        name, cwd = self.log.read_text().split()
        self.assertEqual(name, "Snapshot.lean")
        self.assertFalse(Path(cwd).exists(), "the temporary folder is removed")

    def test_the_proof_is_saved_only_once_it_passes(self):
        saved = self.dir / "saved.lean"
        lr.run(b"ok proof\n", 2, refused="refused", proof_output=saved)
        self.assertEqual(saved.read_bytes(), b"ok proof\n")
        saved.unlink()
        with self.assertRaises(lr.VerificationError):
            lr.run(b"stray\n", 2, refused="refused", proof_output=saved)
        self.assertFalse(saved.exists())

    def test_the_override_names_the_binary_and_a_missing_binary_is_unavailable(self):
        self.assertEqual(lr.toolchain(), str(self.lean))
        os.environ[lr.ENV] = str(self.dir / "absent")
        with self.assertRaisesRegex(lr.VerificationUnavailable, "Lean execution failed"):
            lr.run(b"ok\n", 2, refused="refused")

    def test_no_toolchain_anywhere_is_unavailable(self):
        os.environ.pop(lr.ENV)
        with mock.patch.dict(os.environ, {"HOME": str(self.dir), "PATH": str(self.dir / "empty")}):
            with self.assertRaisesRegex(lr.VerificationUnavailable, "unavailable"):
                lr.toolchain()

    def test_a_wrong_version_is_unavailable_never_run(self):
        os.environ["FAKE_VERSION"] = "4.36.0"
        with self.assertRaisesRegex(lr.VerificationUnavailable, "Expected Lean 4.33.1, got Lean .version 4.36.0"):
            lr.run(b"ok\n", 2, refused="refused")
        self.assertEqual(self.attempts(), 0)

    def test_a_timeout_is_retried_as_many_times_as_asked_then_unavailable(self):
        for retries in (0, 2):
            self.log.unlink(missing_ok=True)
            with self.assertRaises(lr.VerificationUnavailable):
                lr.run(b"slow\n", 2, refused="refused", timeout=0.4, retries=retries)
            self.assertEqual(self.attempts(), retries + 1)

    def test_a_slow_first_run_passes_on_the_retry_and_fails_without_one(self):
        with self.assertRaises(lr.VerificationUnavailable):
            lr.run(b"flaky\n", 2, refused="refused", timeout=0.4, retries=0)
        self.log.unlink()
        self.assertEqual(lr.run(b"flaky\n", 2, refused="refused", timeout=0.4, retries=1)[1][0],
                         "'t' does not depend on any axioms")

    def test_a_wrong_audit_count_is_refused_not_unavailable(self):
        with self.assertRaises(lr.VerificationError) as caught:
            lr.run(b"count\n", 2, refused="Lean refused the witness")
        self.assertNotIsInstance(caught.exception, lr.VerificationUnavailable)
        self.assertEqual(caught.exception.reason, "Lean refused the witness")

    def test_a_stray_axiom_is_refused_and_named(self):
        with self.assertRaises(lr.VerificationError) as caught:
            lr.run(b"stray\n", 2, refused="refused")
        self.assertIn("axioms outside the allowed set: ['sorryAx']", caught.exception.reason)

    def test_the_allowed_set_is_the_callers(self):
        self.assertEqual(lr.run(b"classical\n", 1, refused="refused")[1][0].count("Classical.choice"), 1)
        with self.assertRaisesRegex(lr.VerificationError, r"outside the allowed set: \['Classical.choice', 'Quot.sound'\]"):
            lr.run(b"classical\n", 1, {"propext"}, refused="refused")

    def test_a_failing_exit_is_refused_even_with_a_clean_audit(self):
        with self.assertRaises(lr.VerificationError) as caught:
            lr.run(b"exit\n", 1, refused="refused")
        self.assertIn("boom", caught.exception.diagnostics)

    def test_failing_rows_explain_a_refusal_and_are_kept_on_the_error(self):
        def rows(stdout):
            return [line[5:] for line in stdout.splitlines() if line.startswith("FAIL ")]
        with self.assertRaises(lr.VerificationError) as caught:
            lr.run(b"failrows\n", 1, refused="Lean refused it", failing=rows)
        self.assertEqual(caught.exception.reason, "Lean refused it; failing rows: row-one; row-two")
        self.assertEqual(caught.exception.failing, ["row-one", "row-two"])
        self.assertTrue(str(caught.exception).startswith(caught.exception.reason + "\n"))

    def test_failing_rows_never_refuse_a_run_that_passes(self):
        self.assertEqual(lr.run(b"ok\n", 2, refused="refused", failing=lambda out: ["noise"])[0][:4], "Lean")

    def test_diagnostics_keep_only_the_end_of_lean_output(self):
        with self.assertRaises(lr.VerificationError) as caught:
            lr.run(b"long\n", 1, refused="refused")
        self.assertEqual(len(caught.exception.diagnostics), lr.TAIL)
        self.assertTrue(caught.exception.diagnostics.endswith("[sorryAx]"))

    def test_an_error_built_from_a_message_alone_reads_as_that_message(self):
        error = lr.VerificationError("Expected a boolean")
        self.assertEqual((str(error), error.reason, error.failing, error.diagnostics), ("Expected a boolean",) * 2 + ([], ""))


PINNED = Path.home() / ".elan" / "toolchains" / lr.TOOLCHAIN / "bin" / "lean"


@unittest.skipUnless(PINNED.is_file(), f"pinned toolchain absent: {PINNED}")
class RealLean(unittest.TestCase):
    def setUp(self):
        env = mock.patch.dict(os.environ, {lr.ENV: str(PINNED)})
        env.start()
        self.addCleanup(env.stop)

    def test_compiled_checker_rechecks_witness_and_binds_ordered_imports(self):
        with tempfile.TemporaryDirectory() as temp, mock.patch.dict(os.environ, {"HOME": temp}):
            root = Path(temp)
            source = root / "Facts.lean"
            source.write_text("def base : Nat := 2\n")
            checker = b"import Facts\ndef answer := base + 2\n"
            def check(value, prefix=checker, **options):
                proof = prefix + f"theorem t : answer = {value} := by decide +kernel\n#print axioms t\n".encode()
                return lr.run(proof, 1, refused="false claim", imports=[source], checker=prefix, **options)

            original = check(4)
            cache = lr._checker_cache()
            first = cache.stat()
            with self.assertRaisesRegex(lr.VerificationError, "false claim"):
                check(5)
            self.assertEqual(cache.stat().st_ino, first.st_ino)
            self.assertEqual(cache.stat().st_mtime_ns, first.st_mtime_ns)
            data = cache.read_bytes()
            cache.write_bytes(data[:-1] + bytes([data[-1] ^ 1]))
            self.assertEqual(check(4), original)
            self.assertNotEqual(cache.read_bytes(), data[:-1] + bytes([data[-1] ^ 1]))
            source.write_text("def base : Nat := 3\n")
            with self.assertRaisesRegex(lr.VerificationError, "false claim"):
                check(4)
            check(6, checker.replace(b"+ 2", b"+ 3"))
            saved = root / "Replay.lean"
            self.assertEqual(check(5, proof_output=saved), original)
            self.assertTrue(saved.read_bytes().startswith(checker))
            cache.parent.chmod(0o777)
            self.assertIsNone(lr._checker_cache())
            check(5)

    def test_a_decided_theorem_depends_on_no_axioms(self):
        version, audit = lr.run(b"theorem t : 2 + 2 = 4 := by decide\n#print axioms t\n", 1, refused="refused")
        self.assertIn(f"(version {lr.VERSION},", version)
        self.assertEqual(audit, ["'t' does not depend on any axioms"])

    def test_a_false_theorem_is_refused_with_leans_diagnostics(self):
        with self.assertRaises(lr.VerificationError) as caught:
            lr.run(b"theorem t : 2 + 2 = 5 := by decide\n#print axioms t\n", 1, refused="refused")
        self.assertIn("Snapshot.lean", caught.exception.diagnostics)

    def test_a_classical_proof_passes_by_default_and_not_when_narrowed(self):
        proof = "theorem t (p : Prop) : p ∨ ¬p := Classical.em p\n#print axioms t\n".encode()
        self.assertIn("Classical.choice", lr.run(proof, 1, refused="refused")[1][0])
        with self.assertRaisesRegex(lr.VerificationError, "outside the allowed set"):
            lr.run(proof, 1, {"propext"}, refused="refused")

    def test_sorry_is_never_accepted(self):
        with self.assertRaisesRegex(lr.VerificationError, "sorryAx"):
            lr.run(b"theorem t : 2 + 2 = 5 := sorry\n#print axioms t\n", 1, refused="refused")


if __name__ == "__main__":
    unittest.main()
