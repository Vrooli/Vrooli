"""Focused checks for the opt-in private Linux verifier."""
import hashlib
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import qualify_private_linux as verifier


class PrivateLinuxTest(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.output = Path(folder.name)
        self.package = self.output / "fixture.AppImage"
        self.package.write_bytes(b"test bytes")
        self.sha = hashlib.sha256(self.package.read_bytes()).hexdigest()
        self.artifact = {"path": "fixture.AppImage", "sha256": self.sha, "bytes": 0}
        self.track = {"id": "linux", "job_id": "job", "state": "completed",
                      "target": "linux-amd64", "artifacts": [self.artifact]}
        self.build = {"scenario": "web-console", "id": "build", "platforms": ["linux"],
                      "version": "0.0.1", "tracks": [self.track]}

    def check(self):
        return verifier.qualify(self.build, self.package, self.output)

    def test_incomplete_or_ambiguous_build_cannot_launch(self):
        with patch.object(verifier, "sandbox") as run:
            self.track["state"] = "running"
            with self.assertRaisesRegex(ValueError, "completed"):
                self.check()
            self.track["state"] = "completed"
            self.track["artifacts"].append(self.artifact)
            with self.assertRaisesRegex(ValueError, "one AppImage"):
                self.check()
            run.assert_not_called()

    def test_wrong_size_or_digest_cannot_launch(self):
        with patch.object(verifier, "sandbox") as run:
            self.artifact["bytes"] = 1
            with self.assertRaisesRegex(ValueError, "size"):
                self.check()
            self.package.write_bytes(b"bad")
            with self.assertRaisesRegex(ValueError, "SHA-256"):
                self.check()
            run.assert_not_called()

    def test_wrong_version_cannot_produce_report(self):
        with patch.object(verifier, "sandbox", return_value="0.0.2") as run:
            with self.assertRaisesRegex(ValueError, "version"):
                self.check()
            self.assertEqual(run.call_count, 1)
        self.assertFalse((self.output / "live-qualification.json").exists())

    def test_launch_cannot_access_checkout_or_host_network(self):
        with patch.object(verifier.subprocess, "run") as run:
            run.return_value.stdout = '"0.0.1"'
            verifier.sandbox(self.package, journeys=False)
            args = run.call_args.args[0]
            self.assertIn("--unshare-all", args)
            self.assertNotIn("--share-net", args)
            self.assertIn("--clearenv", args)
            self.assertNotIn("--bind", args)
            self.assertNotIn(str(verifier.ROOT), args)
            self.assertNotIn(str(verifier.CONSOLE / "ui/src"), args)
            self.assertNotIn(str(Path.home()), args)

    def test_mismatched_journey_evidence_cannot_produce_report(self):
        report = {"artifact_sha256": "0" * 64, "passed": {"test": 4}}
        with patch.object(verifier, "sandbox", side_effect=["0.0.1", report]):
            with self.assertRaisesRegex(ValueError, "Journey report"):
                self.check()
        self.assertFalse((self.output / "live-qualification.json").exists())

    def test_records_measured_size_and_source_scope(self):
        report = {"artifact_sha256": self.sha, "passed": {"test": 4}}
        with patch.object(verifier, "sandbox", side_effect=["0.0.1", report]):
            saved = json.loads(self.check().read_bytes())
        self.assertEqual(saved["job_id"], "job")
        self.assertEqual(saved["bytes"], self.package.stat().st_size)
        self.assertEqual(saved["journey_source"], "current checkout")
        self.assertEqual(saved["artifact_sha256"], self.sha)


if __name__ == "__main__":
    unittest.main()
