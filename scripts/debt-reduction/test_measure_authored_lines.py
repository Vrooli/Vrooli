import importlib.util
import hashlib
import json
import pathlib
import subprocess
import sys
import tempfile
import unittest


SCRIPT = pathlib.Path(__file__).with_name("measure-authored-lines.py")
SPEC = importlib.util.spec_from_file_location("measure_authored_lines", SCRIPT)
MODULE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(MODULE)


class ClassificationTests(unittest.TestCase):
    def test_manual_validation_outputs_are_evidence(self):
        for value in (
            "scenarios/web-search/coverage/manual-validations/artifacts/run.json",
            "scenarios/web-search/coverage/manual-validations/log.jsonl",
            "scenarios/web-search/scripts/scholarly-eval/evidence/2026-11-30-scholarly-rpc.json",
        ):
            with self.subTest(path=value):
                self.assertEqual(MODULE.classify(pathlib.Path(value), b"{}"), "evidence")

    def test_snapshot_digest_is_order_independent_and_binds_paths_and_bytes(self):
        files = [
            (pathlib.Path("packages/a.go"), b"package a\n"),
            (pathlib.Path("packages/b.go"), b"package b\n"),
        ]
        original = MODULE.snapshot_digest(files)
        self.assertEqual(original, MODULE.snapshot_digest(list(reversed(files))))
        self.assertNotEqual(original, MODULE.snapshot_digest([(files[0][0], b"changed\n"), files[1]]))
        self.assertNotEqual(original, MODULE.snapshot_digest([(pathlib.Path("other/a.go"), files[0][1]), files[1]]))

    def test_authored_tests_and_docs_keep_their_categories(self):
        self.assertEqual(MODULE.classify(pathlib.Path("scenarios/web-search/api/foo_test.go"), b"test"), "tests")
        self.assertEqual(MODULE.classify(pathlib.Path("scenarios/web-search/README.md"), b"docs"), "docs")

    def test_python_test_names_respect_file_categories(self):
        for name, expected in (
            ("scripts/test_audio.py", "tests"),
            ("scripts/contest_audio.py", "implementation"),
            ("scripts/test_audio.js", "implementation"),
            ("scripts/test_audio.py.in", "implementation"),
            ("scripts/test_audio.md", "docs"),
            ("scripts/generated/test_audio.py", "generated"),
            ("coverage/manual-validations/test_audio.py", "evidence"),
            ("scenarios/app/platforms/electron/bundle/test_audio.py", "bundle payload"),
        ):
            with self.subTest(name=name):
                self.assertEqual(MODULE.classify(pathlib.Path(name), b"pass"), expected)
        self.assertEqual(MODULE.classify(pathlib.Path("test_audio.py"), b"\0"), "binary")

    def test_verified_materialized_copies_are_reported_beside_authored_total(self):
        result = MODULE.measurement(
            {"implementation": 100, "materialized copy": 6},
            {"implementation": 80, "materialized copy": 11},
        )
        self.assertEqual(result["authored_before"], 100)
        self.assertEqual(result["authored_after"], 80)
        self.assertEqual(result["authored_plus_verified_materialized_before"], 106)
        self.assertEqual(result["authored_plus_verified_materialized_after"], 91)
        self.assertEqual(result["authored_plus_verified_materialized_delta"], -15)
        self.assertEqual(result["authored_plus_verified_materialized_reduction_percent"], 14.15)

    def test_evidence_is_reported_outside_authored_total(self):
        result = MODULE.measurement(
            {"implementation": 100, "evidence": 40},
            {"implementation": 80, "evidence": 50},
        )
        self.assertEqual(result["authored_before"], 100)
        self.assertEqual(result["authored_after"], 80)
        self.assertEqual(result["evidence_lines_before"], 40)
        self.assertEqual(result["evidence_lines_after"], 50)
        self.assertEqual(result["all_text_before"], 140)
        self.assertEqual(result["all_text_after"], 130)
        self.assertEqual(result["all_text_delta"], -10)

    def test_all_text_total_includes_support_categories_but_not_binary_payloads(self):
        result = MODULE.measurement(
            {"implementation": 100, "generated": 20, "locks": 10, "binary": 3, "non-UTF-8": 4},
            {"implementation": 80, "generated": 30, "locks": 10, "binary": 7, "non-UTF-8": 2},
        )
        self.assertEqual(result["authored_before"], 100)
        self.assertEqual(result["all_text_before"], 130)
        self.assertEqual(result["all_text_after"], 120)
        self.assertEqual(result["all_text_delta"], -10)


class CommandTests(unittest.TestCase):
    def test_repo_option_measures_from_outside_checkout(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = pathlib.Path(temporary)
            repo = root / "checkout"
            owner = repo / "src"
            owner.mkdir(parents=True)
            source = owner / "main.go"
            source.write_text("package sample\n")
            test = owner / "test_sample.py"
            test.write_text("pass\n")
            subprocess.run(["git", "init", "-q"], cwd=repo, check=True)
            subprocess.run(["git", "config", "user.email", "test@example.invalid"], cwd=repo, check=True)
            subprocess.run(["git", "config", "user.name", "Counter Test"], cwd=repo, check=True)
            subprocess.run(["git", "add", "src"], cwd=repo, check=True)
            subprocess.run(["git", "commit", "-qm", "baseline"], cwd=repo, check=True)
            source.write_text("package sample\n\nvar value = 1\n")
            test.write_text("def test_sample():\n    pass\n")
            (owner / "test_new.py").write_text("pass\n")

            result = subprocess.run(
                [sys.executable, str(SCRIPT), "--repo", str(repo), "--json", "HEAD", "src"],
                cwd=root,
                check=True,
                capture_output=True,
                text=True,
            )

        evidence = json.loads(result.stdout)
        self.assertEqual(evidence["repository"], str(repo))
        self.assertEqual(evidence["measurement_tool_sha256"], hashlib.sha256(SCRIPT.read_bytes()).hexdigest())
        self.assertEqual(evidence["boundary"]["base"], {"implementation": 1, "tests": 1})
        self.assertEqual(evidence["boundary"]["worktree"], {"implementation": 3, "tests": 3})
        self.assertEqual(evidence["boundary"]["authored_before"], 2)
        self.assertEqual(evidence["boundary"]["authored_after"], 6)


if __name__ == "__main__":
    unittest.main()
