"""Focused positive and negative tests for the novel-acceptance script guards."""
from __future__ import annotations

import hashlib
import json
import os
from pathlib import Path
import sqlite3
import stat
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

SCRIPTS = Path(__file__).resolve().parent
SCRIPT_DIR = SCRIPTS / "novel-acceptance"
sys.path.insert(0, str(SCRIPT_DIR))
import orchestrate  # noqa: E402
import sandbox  # noqa: E402


def tree_snapshot(root: Path) -> dict:
    snapshot = {}
    for path in sorted(root.rglob("*")):
        rel = str(path.relative_to(root))
        info = path.lstat()
        record = {
            "mode": stat.S_IMODE(info.st_mode),
            "size": info.st_size,
            "mtime_ns": info.st_mtime_ns,
        }
        if path.is_file() and not path.is_symlink():
            record["sha256"] = hashlib.sha256(path.read_bytes()).hexdigest()
        snapshot[rel] = record
    return snapshot


class SandboxGuardTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory(prefix="novel-sandbox-test-")
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.root.chmod(0o700)

    def make_sandbox(self, name="sandbox") -> Path:
        path = self.root / name
        created = sandbox.ensure_sandbox(path, create=True)
        self.assertEqual(created, path)
        return created

    def test_initializes_new_and_empty_private_sandboxes(self):
        created = self.make_sandbox("new")
        marker = created / sandbox.MARKER_NAME
        self.assertEqual(stat.S_IMODE(created.stat().st_mode), 0o700)
        self.assertEqual(stat.S_IMODE(marker.stat().st_mode), 0o600)
        data = json.loads(marker.read_text(encoding="utf-8"))
        self.assertEqual(data["kind"], sandbox.MARKER_KIND)
        self.assertEqual(data["schema"], sandbox.MARKER_SCHEMA)
        self.assertEqual(data["ownerUid"], os.geteuid())
        self.assertEqual(sandbox.ensure_sandbox(created, create=False), created)

        empty = self.root / "empty"
        empty.mkdir(mode=0o700)
        self.assertEqual(sandbox.ensure_sandbox(empty, create=True), empty)
        self.assertTrue((empty / sandbox.MARKER_NAME).is_file())

    def test_refuses_missing_explicit_path(self):
        with self.assertRaises(sandbox.SandboxError):
            sandbox.ensure_sandbox("", create=True)

    def test_refuses_non_empty_unmarked_prior_state_without_changes(self):
        path = self.root / "old-sandbox"
        path.mkdir(mode=0o700)
        legacy = path / "studio.db"
        legacy.write_text("old database", encoding="utf-8")
        before = tree_snapshot(path)
        with self.assertRaises(sandbox.SandboxError):
            sandbox.ensure_sandbox(path, create=True)
        with self.assertRaises(sandbox.SandboxError):
            sandbox.ensure_sandbox(path, create=False)
        self.assertEqual(tree_snapshot(path), before)
        self.assertFalse((path / sandbox.MARKER_NAME).exists())

    def test_refuses_verify_do_not_create_missing_sandbox(self):
        path = self.root / "missing"
        with self.assertRaises(sandbox.SandboxError):
            sandbox.ensure_sandbox(path, create=False)
        self.assertFalse(path.exists())

    def test_refuses_broad_permissions(self):
        path = self.make_sandbox("broad")
        path.chmod(0o750)
        with self.assertRaises(sandbox.SandboxError):
            sandbox.ensure_sandbox(path, create=False)
        path.chmod(0o700)

    def test_refuses_foreign_owner(self):
        path = self.make_sandbox("owned")
        with mock.patch.object(sandbox.os, "geteuid", return_value=os.geteuid() + 1):
            with self.assertRaises(sandbox.SandboxError):
                sandbox.ensure_sandbox(path, create=False)

    def test_refuses_wrong_or_corrupt_guard_marker(self):
        path = self.make_sandbox("marker")
        marker = path / sandbox.MARKER_NAME
        original = json.loads(marker.read_text(encoding="utf-8"))
        for bad in (
            {**original, "kind": "something-else"},
            {**original, "schema": 2},
            {**original, "ownerUid": original["ownerUid"] + 1},
        ):
            marker.write_text(json.dumps(bad), encoding="utf-8")
            with self.assertRaises(sandbox.SandboxError):
                sandbox.ensure_sandbox(path, create=True)
        marker.write_text("not json", encoding="utf-8")
        with self.assertRaises(sandbox.SandboxError):
            sandbox.ensure_sandbox(path, create=False)

    def test_refuses_symlinks_in_path_inside_and_marker(self):
        target = self.make_sandbox("target")
        link = self.root / "link"
        link.symlink_to(target, target_is_directory=True)
        with self.assertRaises(sandbox.SandboxError):
            sandbox.ensure_sandbox(link, create=True)
        nested = link / "child"
        with self.assertRaises(sandbox.SandboxError):
            sandbox.ensure_sandbox(nested, create=True)

        path = self.make_sandbox("inside")
        (path / "studio.db").symlink_to(target / "studio.db")
        with self.assertRaises(sandbox.SandboxError):
            sandbox.ensure_sandbox(path, create=False)

        marker_path = self.make_sandbox("marker-link")
        marker = marker_path / sandbox.MARKER_NAME
        marker.unlink()
        marker.symlink_to(target / sandbox.MARKER_NAME)
        with self.assertRaises(sandbox.SandboxError):
            sandbox.ensure_sandbox(marker_path, create=False)

    def test_refuses_protected_locations_before_creation(self):
        protected = [
            sandbox.SCENARIO_ROOT / "novel-sandbox-should-not-exist",
            sandbox.REPO_ROOT / "novel-sandbox-should-not-exist",
            Path.home() / "novel-sandbox-should-not-exist",
        ]
        for path in protected:
            with self.subTest(path=path):
                with self.assertRaises(sandbox.SandboxError):
                    sandbox.ensure_sandbox(path, create=True)
                self.assertFalse(path.exists())


class OrchestrateGuardTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory(prefix="novel-orchestrate-test-")
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.root.chmod(0o700)
        self.env = {
            "PATH": os.environ.get("PATH", "/usr/bin:/bin"),
            "PROSE_NOVEL_ORCHESTRATE": "1",
            "AI_GATEWAY_URL": "http://127.0.0.1:1",
        }

    def run_orchestrate(self, env: dict):
        return subprocess.run(
            [sys.executable, str(SCRIPT_DIR / "orchestrate.py")],
            env=env,
            capture_output=True,
            text=True,
            timeout=30,
        )

    def base_info(self, **changes):
        info = {
            "id": "req-1",
            "pieceId": "piece-1",
            "requestStatus": "pending",
            "runStatus": "failed",
            "error": "received 1200 words, too short",
            "requestPayload": json.dumps({"brief": "chapter"}),
            "runPayload": "{}",
            "runId": "run-1",
        }
        info.update(changes)
        return info

    def test_retry_eligibility_preserves_failure_guards(self):
        self.assertTrue(orchestrate.eligible(self.base_info())[0])
        for changes in (
            {"requestStatus": "applied"},
            {"requestStatus": "available"},
            {"requestStatus": "discarded"},
            {"runStatus": "done", "error": ""},
            {"runStatus": "failed", "error": ""},
            {"runStatus": "failed", "error": "already applied to the desk"},
            {"runStatus": "failed", "error": "unexpected model drift"},
            {"requestPayload": json.dumps({"candidates": [{"text": "draft"}]})},
        ):
            with self.subTest(changes=changes):
                self.assertFalse(orchestrate.eligible(self.base_info(**changes))[0])
        self.assertFalse(orchestrate.eligible(None)[0])
        explicit_done = self.base_info(runStatus="done", error="")
        self.assertTrue(orchestrate.eligible(explicit_done, explicit=True)[0])
        self.assertFalse(orchestrate.eligible(explicit_done, explicit=False)[0])

    def test_refuses_missing_opt_in(self):
        env = {**self.env, "PROSE_NOVEL_SANDBOX": str(self.root / "sandbox")}
        env.pop("PROSE_NOVEL_ORCHESTRATE")
        result = self.run_orchestrate(env)
        self.assertEqual(result.returncode, 2)
        self.assertFalse((self.root / "sandbox").exists())

    def test_refuses_limit_without_touching_sandbox(self):
        path = self.root / "sandbox"
        result = self.run_orchestrate(
            {**self.env, "PROSE_NOVEL_SANDBOX": str(path), "PROSE_NOVEL_LIMIT": "2"}
        )
        self.assertEqual(result.returncode, 2)
        self.assertIn("PROSE_NOVEL_LIMIT", result.stderr)
        self.assertFalse(path.exists())

    def test_refuses_unmarked_prior_state_and_symlink(self):
        path = self.root / "old"
        path.mkdir(mode=0o700)
        (path / "studio.db").write_text("legacy", encoding="utf-8")
        before = tree_snapshot(path)
        result = self.run_orchestrate({**self.env, "PROSE_NOVEL_SANDBOX": str(path)})
        self.assertEqual(result.returncode, 2)
        self.assertIn("sandbox refused", result.stderr)
        self.assertEqual(tree_snapshot(path), before)

        target = self.root / "target"
        sandbox.ensure_sandbox(target, create=True)
        link = self.root / "link"
        link.symlink_to(target, target_is_directory=True)
        result = self.run_orchestrate({**self.env, "PROSE_NOVEL_SANDBOX": str(link)})
        self.assertEqual(result.returncode, 2)
        self.assertIn("symlink", result.stderr)

    def test_refuses_missing_sandbox(self):
        result = self.run_orchestrate(self.env)
        self.assertEqual(result.returncode, 2)
        self.assertIn("PROSE_NOVEL_SANDBOX", result.stderr)


class RunnerAndMonitorTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory(prefix="novel-runner-test-")
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.root.chmod(0o700)
        self.env = {
            "PATH": os.environ.get("PATH", "/usr/bin:/bin"),
            "AI_GATEWAY_URL": "http://127.0.0.1:1",
        }

    def run_script(self, name: str, env: dict):
        return subprocess.run(
            ["bash", str(SCRIPT_DIR / name)],
            env=env,
            capture_output=True,
            text=True,
            timeout=30,
        )

    def test_run_requires_explicit_sandbox_and_refuses_unmarked_state(self):
        result = self.run_script("run.sh", self.env)
        self.assertEqual(result.returncode, 2)
        self.assertIn("PROSE_NOVEL_SANDBOX", result.stderr)

        path = self.root / "old"
        path.mkdir(mode=0o700)
        legacy = path / "studio.db"
        legacy.write_text("legacy", encoding="utf-8")
        before = tree_snapshot(path)
        result = self.run_script(
            "run.sh", {**self.env, "PROSE_NOVEL_SANDBOX": str(path)}
        )
        self.assertEqual(result.returncode, 2)
        self.assertIn("sandbox refused", result.stderr)
        self.assertEqual(tree_snapshot(path), before)
        self.assertFalse((path / "bin").exists())
        self.assertFalse((path / "logs").exists())

    def test_monitor_requires_guard_and_is_read_only(self):
        result = self.run_script("monitor.sh", self.env)
        self.assertEqual(result.returncode, 2)
        self.assertIn("PROSE_NOVEL_SANDBOX", result.stderr)

        unmarked = self.root / "unmarked"
        unmarked.mkdir(mode=0o700)
        (unmarked / "studio.db").write_text("legacy", encoding="utf-8")
        before = tree_snapshot(unmarked)
        result = self.run_script(
            "monitor.sh", {**self.env, "PROSE_NOVEL_SANDBOX": str(unmarked)}
        )
        self.assertEqual(result.returncode, 2)
        self.assertEqual(tree_snapshot(unmarked), before)

        path = self.root / "sandbox"
        sandbox.ensure_sandbox(path, create=True)
        db = path / "studio.db"
        with sqlite3.connect(db) as connection:
            connection.execute("CREATE TABLE desk_projects (id TEXT)")
            connection.execute("CREATE TABLE desk_pieces (id TEXT, text TEXT)")
            connection.execute(
                "CREATE TABLE desk_requests (id TEXT, status TEXT, run_id TEXT)"
            )
            connection.execute("INSERT INTO desk_projects VALUES ('project-1')")
            connection.execute("INSERT INTO desk_pieces VALUES ('piece-1', 'text')")
            connection.execute(
                "INSERT INTO desk_requests VALUES ('req-1', 'pending', 'run-1')"
            )
        (path / "orchestration-status.json").write_text(
            '{"state":"running"}\n', encoding="utf-8"
        )
        os.chmod(db, 0o600)
        before = tree_snapshot(path)
        result = self.run_script(
            "monitor.sh", {**self.env, "PROSE_NOVEL_SANDBOX": str(path)}
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("running", result.stdout)
        self.assertEqual(tree_snapshot(path), before)
        self.assertEqual(json.loads((path / sandbox.MARKER_NAME).read_text())["schema"], 1)


if __name__ == "__main__":
    unittest.main()
