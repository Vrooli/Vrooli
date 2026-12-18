"""Focused adversarial tests for the offline Sherpa release-stage gate."""

import importlib.util
import io
import json
import os
import shutil
import subprocess
import sys
import tarfile
import tempfile
import unittest
from pathlib import Path


MODULE_PATH = Path(__file__).with_name("validate-sherpa-native-stage.py")
SPEC = importlib.util.spec_from_file_location("sherpa_stage_validator", MODULE_PATH)
validator = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(validator)


class ArchiveValidationTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.root = Path(self.temp.name)
        self.bundle = self.root / "sherpa-server_linux-amd64"
        (self.bundle / "server").mkdir(parents=True)
        entry = self.bundle / "server" / "sherpa-onnx-server"
        entry.write_bytes(b"native executable")
        entry.chmod(0o755)
        (self.bundle / "lib.so").write_bytes(b"runtime library")
        self.archive = self.root / "fixture.tar.gz"

    def tearDown(self):
        self.temp.cleanup()

    def write_archive(self, members):
        with tarfile.open(self.archive, "w:gz") as stream:
            for name, kind, content in members:
                info = tarfile.TarInfo(name)
                if kind == "file":
                    info.size = len(content)
                    if name.endswith("/server/sherpa-onnx-server"):
                        info.mode = 0o755
                    stream.addfile(info, io.BytesIO(content))
                else:
                    info.type = kind
                    if kind == tarfile.SYMTYPE:
                        info.linkname = content.decode()
                    elif kind == tarfile.LNKTYPE:
                        info.linkname = content.decode()
                    stream.addfile(info)

    def valid_members(self):
        return [
            ("sherpa-server_linux-amd64/server/sherpa-onnx-server", "file", b"native executable"),
            ("sherpa-server_linux-amd64/lib.so", "file", b"runtime library"),
        ]

    def test_valid_archive_matches_staged_tree_digest(self):
        self.write_archive(self.valid_members())
        expected = validator.tree_digest(self.bundle)
        self.assertEqual(validator.archive_tree_digest(self.archive, self.bundle.name, "server/sherpa-onnx-server", require_executable=True), expected)

    def test_non_executable_archive_entrypoint_is_rejected(self):
        # Rebuild with an explicit non-executable entrypoint mode.
        with tarfile.open(self.archive, "w:gz") as stream:
            for name, kind, content in self.valid_members():
                info = tarfile.TarInfo(name)
                info.size = len(content)
                info.mode = 0o644
                stream.addfile(info, io.BytesIO(content))
        with self.assertRaisesRegex(SystemExit, "entrypoint is not executable"):
            validator.archive_tree_digest(self.archive, self.bundle.name, "server/sherpa-onnx-server", require_executable=True)

    def test_archive_content_mismatch_changes_tree_digest(self):
        members = self.valid_members()
        members[1] = (members[1][0], "file", b"modified library")
        self.write_archive(members)
        self.assertNotEqual(validator.archive_tree_digest(self.archive, self.bundle.name, "server/sherpa-onnx-server", require_executable=True), validator.tree_digest(self.bundle))

    def test_parent_traversal_is_rejected(self):
        self.write_archive([("sherpa-server_linux-amd64/../../outside", "file", b"bad")])
        with self.assertRaisesRegex(SystemExit, "non-canonical path"):
            validator.archive_tree_digest(self.archive, self.bundle.name, "server/sherpa-onnx-server", require_executable=True)

    def test_symlink_is_rejected(self):
        self.write_archive([("sherpa-server_linux-amd64/link", tarfile.SYMTYPE, b"server/sherpa-onnx-server")])
        with self.assertRaisesRegex(SystemExit, "unsupported entry type"):
            validator.archive_tree_digest(self.archive, self.bundle.name, "server/sherpa-onnx-server", require_executable=True)

    def test_hardlink_is_rejected(self):
        self.write_archive([("sherpa-server_linux-amd64/link", tarfile.LNKTYPE, b"server/sherpa-onnx-server")])
        with self.assertRaisesRegex(SystemExit, "unsupported entry type"):
            validator.archive_tree_digest(self.archive, self.bundle.name, "server/sherpa-onnx-server", require_executable=True)

    def test_publication_base_url_requires_valid_absolute_https_authority(self):
        self.assertTrue(validator.valid_publication_base_url("https://artifacts.example.test/releases"))
        self.assertFalse(validator.valid_publication_base_url("https:///releases"))
        self.assertFalse(validator.valid_publication_base_url("https://user@artifacts.example.test/releases"))
        self.assertFalse(validator.valid_publication_base_url("https://artifacts.example.test/releases?token=x"))


class PackageReleaseStageTests(unittest.TestCase):
    def test_release_archive_is_reproducible_across_different_source_mtimes(self):
        with tempfile.TemporaryDirectory() as temp_dir:
            root = Path(temp_dir)
            repo = root / "repo"
            resource = repo / "resources" / "sherpa-onnx"
            scripts = repo / "scripts"
            resource.mkdir(parents=True)
            scripts.mkdir()
            declaration = json.loads((MODULE_PATH.parents[1] / "resources/sherpa-onnx/resource.json").read_text())
            declaration["managed_service"]["artifact"].pop("sha256_by_platform", None)
            (resource / "resource.json").write_text(json.dumps(declaration))
            shutil.copy2(MODULE_PATH.parents[1] / "scripts/package-sherpa-native-release.sh", scripts)
            shutil.copy2(MODULE_PATH, scripts)

            fake_bin = root / "bin"
            fake_bin.mkdir()
            counter = root / "build-count"
            fake_make = fake_bin / "make"
            fake_make.write_text(
                "#!/usr/bin/env python3\n"
                "import os, pathlib, sys\n"
                "out = pathlib.Path(next(a.split('=', 1)[1] for a in sys.argv if a.startswith('OUT=')))\n"
                "(out / 'server').mkdir(parents=True)\n"
                "(out / 'lib').mkdir()\n"
                "entry = out / 'server' / 'sherpa-onnx-server'\n"
                "entry.write_bytes(b'stable executable')\n"
                "entry.chmod(0o755)\n"
                "(out / 'lib' / 'runtime.so').write_bytes(b'stable runtime')\n"
                f"counter = pathlib.Path({str(counter)!r})\n"
                "count = int(counter.read_text()) + 1 if counter.exists() else 1\n"
                "counter.write_text(str(count))\n"
                "os.utime(entry, (count * 1000, count * 1000))\n"
                "os.utime(out / 'lib' / 'runtime.so', (count * 1000, count * 1000))\n"
                "os.chmod(out, 0o700 if count == 1 else 0o777)\n"
                "os.chmod(out / 'server', 0o711 if count == 1 else 0o777)\n"
                "os.chmod(out / 'lib', 0o700 if count == 1 else 0o777)\n"
                "os.chmod(entry, 0o700 if count == 1 else 0o751)\n"
                "os.chmod(out / 'lib' / 'runtime.so', 0o600 if count == 1 else 0o640)\n"
            )
            fake_make.chmod(0o755)
            runtime = root / "runtime"
            (runtime / "include").mkdir(parents=True)
            (runtime / "lib").mkdir()
            env = os.environ | {
                "PATH": f"{fake_bin}:{os.environ['PATH']}",
                "TARGET": "linux-amd64",
                "ROOT": str(runtime),
                "VERSION": declaration["managed_service"]["artifact"]["version"],
                "SIGN": "0",
                "PUBLICATION_URL": "",
                "UPSTREAM_PROVENANCE": "test-fixture",
            }

            stages = [root / "stage-a", root / "stage-b"]
            for stage in stages:
                env["OUT"] = str(stage)
                result = subprocess.run(
                    ["bash", str(scripts / "package-sherpa-native-release.sh")],
                    env=env,
                    capture_output=True,
                    text=True,
                    check=False,
                )
                self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

            artifact_name = declaration["managed_service"]["artifact"]["bundle_artifact"].replace("${os}", "linux").replace("${arch}", "amd64")
            archive_name = f"{artifact_name}.tar.gz"
            self.assertEqual((stages[0] / archive_name).read_bytes(), (stages[1] / archive_name).read_bytes())
            self.assertEqual((stages[0] / "release-manifest.json").read_bytes(), (stages[1] / "release-manifest.json").read_bytes())
            self.assertEqual((stages[0] / "publication-target.json").read_bytes(), (stages[1] / "publication-target.json").read_bytes())

            publication_path = stages[0] / "publication-target.json"
            publication = json.loads(publication_path.read_text())
            self.assertEqual(publication["download_bytes"], (stages[0] / archive_name).stat().st_size)
            self.assertEqual(publication["max_expanded_bytes"], len(b"stable executable") + len(b"stable runtime"))
            self.assertEqual(publication["max_entries"], 5)

            publication["max_entries"] -= 1
            publication_path.write_text(json.dumps(publication))
            result = subprocess.run(
                [sys.executable, str(MODULE_PATH), str(stages[0]), str(resource / "resource.json")],
                capture_output=True,
                text=True,
                check=False,
            )
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("publication max_entries must match the measured archive bound", result.stderr)

    def test_unsigned_release_stage_preserves_authoritative_platform_claims(self):
        with tempfile.TemporaryDirectory() as temp_dir:
            root = Path(temp_dir)
            authoritative_resource = MODULE_PATH.parents[1] / "resources/sherpa-onnx/resource.json"
            authoritative_docs = MODULE_PATH.parents[1] / "docs/reference/platform-support.md"
            resource_before = authoritative_resource.read_bytes()
            docs_before = authoritative_docs.read_bytes()
            repo = root / "repo"
            resource = repo / "resources" / "sherpa-onnx"
            scripts = repo / "scripts"
            resource.mkdir(parents=True)
            scripts.mkdir()
            declaration = json.loads((MODULE_PATH.parents[1] / "resources/sherpa-onnx/resource.json").read_text())
            # A local stage must not depend on an existing released digest.
            declaration["managed_service"]["artifact"].pop("sha256_by_platform", None)
            (resource / "resource.json").write_text(json.dumps(declaration))
            shutil.copy2(MODULE_PATH.parents[1] / "scripts/package-sherpa-native-release.sh", scripts)
            shutil.copy2(MODULE_PATH, scripts)

            fake_bin = root / "bin"
            fake_bin.mkdir()
            fake_make = fake_bin / "make"
            fake_make.write_text(
                "#!/usr/bin/env python3\n"
                "import pathlib, sys\n"
                "out = pathlib.Path(next(a.split('=', 1)[1] for a in sys.argv if a.startswith('OUT=')))\n"
                "(out / 'server').mkdir(parents=True)\n"
                "(out / 'lib').mkdir()\n"
                "entry = out / 'server' / 'sherpa-onnx-server'\n"
                "entry.write_bytes(b'local native server')\n"
                "entry.chmod(0o755)\n"
                "(out / 'lib' / 'runtime.so').write_bytes(b'local runtime')\n"
            )
            fake_make.chmod(0o755)
            runtime = root / "runtime"
            (runtime / "include").mkdir(parents=True)
            (runtime / "lib").mkdir()
            stage = root / "stage"
            env = os.environ | {
                "PATH": f"{fake_bin}:{os.environ['PATH']}",
                "TARGET": "linux-amd64",
                "ROOT": str(runtime),
                "OUT": str(stage),
                "VERSION": declaration["managed_service"]["artifact"]["version"],
                "SIGN": "0",
                "PUBLICATION_URL": "",
                "UPSTREAM_PROVENANCE": "",
            }
            result = subprocess.run(
                ["bash", str(scripts / "package-sherpa-native-release.sh")],
                env=env,
                capture_output=True,
                text=True,
                check=False,
            )
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            expected = declaration["managed_service"]["artifact"]["bundle_artifact"].replace("${os}", "linux").replace("${arch}", "amd64")
            self.assertTrue((stage / expected / "server/sherpa-onnx-server").is_file())
            self.assertTrue((stage / f"{expected}.tar.gz").is_file())

            validation = subprocess.run(
                ["python3", str(scripts / "validate-sherpa-native-stage.py"), str(stage), str(resource / "resource.json")],
                capture_output=True,
                text=True,
                check=False,
            )
            self.assertEqual(validation.returncode, 0, validation.stdout + validation.stderr)
            self.assertIn("linux-amd64 bundle and metadata match", validation.stdout)

            # The release authority signs the stage directory as a whole;
            # reject files that no manifest or archive digest covers.
            (stage / "untracked-sidecar.txt").write_text("not covered by release metadata")
            validation = subprocess.run(
                ["python3", str(scripts / "validate-sherpa-native-stage.py"), str(stage), str(resource / "resource.json")],
                capture_output=True,
                text=True,
                check=False,
            )
            self.assertNotEqual(validation.returncode, 0)
            self.assertIn("stage root must contain only", validation.stderr)

            # Stage creation and validation are offline operations. Neither may
            # rewrite the authoritative support/acquisition declarations or
            # the rendered platform-support claims in the checkout.
            self.assertEqual(authoritative_resource.read_bytes(), resource_before)
            self.assertEqual(authoritative_docs.read_bytes(), docs_before)

    def test_signed_stage_requires_owner_provenance_before_build(self):
        with tempfile.TemporaryDirectory() as temp_dir:
            root = Path(temp_dir)
            repo = root / "repo"
            resource = repo / "resources" / "sherpa-onnx"
            scripts = repo / "scripts"
            resource.mkdir(parents=True)
            scripts.mkdir()
            declaration = json.loads((MODULE_PATH.parents[1] / "resources/sherpa-onnx/resource.json").read_text())
            (resource / "resource.json").write_text(json.dumps(declaration))
            script = scripts / "package-sherpa-native-release.sh"
            shutil.copy2(MODULE_PATH.parents[1] / "scripts/package-sherpa-native-release.sh", script)

            fake_bin = root / "bin"
            fake_bin.mkdir()
            marker = root / "build-invoked"
            fake_make = fake_bin / "make"
            fake_make.write_text(f"#!/bin/sh\ntouch '{marker}'\n")
            fake_make.chmod(0o755)
            runtime = root / "runtime"
            (runtime / "include").mkdir(parents=True)
            (runtime / "lib").mkdir()
            env = os.environ | {
                "PATH": f"{fake_bin}:{os.environ['PATH']}",
                "TARGET": "linux-amd64",
                "ROOT": str(runtime),
                "OUT": str(root / "stage"),
                "VERSION": declaration["managed_service"]["artifact"]["version"],
                "SIGN": "1",
                "PUBLICATION_URL": "https://releases.example.invalid/sherpa",
                "UPSTREAM_PROVENANCE": "",
            }
            result = subprocess.run(
                ["bash", str(script)], env=env, capture_output=True, text=True, check=False
            )
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("SIGN=1 requires UPSTREAM_PROVENANCE", result.stderr)
            self.assertFalse(marker.exists(), "release build must not run before owner provenance is supplied")

if __name__ == "__main__":
    unittest.main()
