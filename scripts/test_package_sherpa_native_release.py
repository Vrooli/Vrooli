#!/usr/bin/env python3
"""Guard the release helper's manifest-derived version default."""

import os
import subprocess
import tempfile
import unittest
from pathlib import Path


REPO_ROOT = Path(__file__).resolve().parents[1]
SCRIPT = REPO_ROOT / "scripts" / "package-sherpa-native-release.sh"


class PackageSherpaNativeReleaseTests(unittest.TestCase):
    def invoke(self, version: str | None, publication_url: str = "") -> subprocess.CompletedProcess[str]:
        with tempfile.TemporaryDirectory(prefix="sherpa-release-version-test-") as temp:
            temp_path = Path(temp)
            runtime_root = temp_path / "runtime"
            (runtime_root / "include").mkdir(parents=True)
            (runtime_root / "lib").mkdir()
            stage = temp_path / "stage"
            stage.mkdir()
            (stage / "retained-marker").write_text("not empty", encoding="utf-8")

            env = os.environ.copy()
            env.pop("VERSION", None)
            env.update(
                {
                    "TARGET": "linux-amd64",
                    "ROOT": str(runtime_root),
                    "OUT": str(stage),
                    "SIGN": "0",
                    "PUBLICATION_URL": publication_url,
                }
            )
            if version is not None:
                env["VERSION"] = version
            return subprocess.run(
                ["bash", str(SCRIPT)],
                cwd=REPO_ROOT,
                env=env,
                text=True,
                stdout=subprocess.PIPE,
                stderr=subprocess.STDOUT,
                check=False,
            )

    def test_default_version_comes_from_resource_manifest(self) -> None:
        result = self.invoke(None)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("release stage must be empty", result.stdout)
        self.assertNotIn("does not match resource.json", result.stdout)

    def test_explicit_wrong_version_still_fails_closed(self) -> None:
        result = self.invoke("not-the-declared-version")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("does not match resource.json artifact version", result.stdout)

    def test_malformed_https_publication_url_fails_before_build(self) -> None:
        result = self.invoke(None, "https://:443/releases")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("PUBLICATION_URL must have a valid host", result.stdout)
        self.assertNotIn("release stage must be empty", result.stdout)


if __name__ == "__main__":
    unittest.main()
