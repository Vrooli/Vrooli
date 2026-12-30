#!/usr/bin/env python3
"""Inert fixture tests for release packaging output safety."""

from __future__ import annotations

import json
import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
PACKAGER = ROOT / "scripts" / "package-vrooli-release.sh"
PLATFORM = ROOT / "packages" / "cli-core" / "install" / "platform.sh"
REVISION = "a" * 40

FAKE_GIT = r"""#!/usr/bin/env bash
set -euo pipefail
if [[ -n "${FAKE_GIT_LOG:-}" ]]; then
  printf '%s\n' "$*" >> "${FAKE_GIT_LOG}"
fi
all="$*"
if [[ "${1:-}" == "-C" ]]; then shift 2; fi
case "${1:-}" in
  status)
    [[ "${FAKE_GIT_FAIL_STATUS:-}" == "1" ]] && exit 128
    printf '%s' "${FAKE_GIT_STATUS:-}"
    ;;
  rev-parse)
    [[ "${FAKE_GIT_FAIL_REVISION:-}" == "1" ]] && exit 128
    printf '%s\n' "${FAKE_GIT_REVISION:-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa}"
    ;;
  ls-files)
    printf 'go.mod\0scripts/package-vrooli-release.sh\0'
    if [[ "${all}" == *" -o "* ]]; then
      printf 'untracked.txt\0'
    fi
    ;;
  *)
    exit 64
    ;;
esac
"""

FAKE_OPENSSL = r"""#!/usr/bin/env bash
set -euo pipefail
command="${1:-}"
case "${command}" in
  pkey)
    out=""
    args=("$@")
    for ((i = 0; i < ${#args[@]}; i++)); do
      if [[ "${args[$i]}" == "-out" ]]; then out="${args[$((i + 1))]:-}"; fi
    done
    if [[ -n "${out}" ]]; then printf 'fixture vrooli-release.pub\n' > "${out}"; fi
    ;;
  dgst)
    if [[ "$*" == *" -sign "* ]]; then printf 'fake-signature'; fi
    ;;
  base64)
    in_file=""
    out_file=""
    args=("$@")
    for ((i = 0; i < ${#args[@]}; i++)); do
      if [[ "${args[$i]}" == "-in" ]]; then in_file="${args[$((i + 1))]:-}"; fi
      if [[ "${args[$i]}" == "-out" ]]; then out_file="${args[$((i + 1))]:-}"; fi
    done
    if [[ -n "${in_file}" && -n "${out_file}" ]]; then
      cp "${in_file}" "${out_file}"
    else
      printf 'fake-base64'
    fi
    ;;
  *)
    exit 64
    ;;
esac
"""

FAKE_GO = r"""#!/usr/bin/env bash
set -euo pipefail
if [[ -n "${FAKE_GO_LOG:-}" ]]; then
  printf '%s\n' "$*" >> "${FAKE_GO_LOG}"
fi
field() {
  local i
  for ((i = 0; i < ${#args[@]}; i++)); do
    if [[ "${args[$i]}" == "$1" ]]; then
      printf '%s' "${args[$((i + 1))]:-}"
      return 0
    fi
  done
}
args=("$@")
all="${args[*]}"
if [[ "${all}" == *"--publish-directory"* ]]; then
  source=""
  destination=""
  for ((i = 0; i < ${#args[@]}; i++)); do
    if [[ "${args[$i]}" == "--publish-directory" ]]; then
      source="${args[$((i + 1))]:-}"
      destination="${args[$((i + 2))]:-}"
      break
    fi
  done
  mode="${FAKE_ATOMIC_MODE:-real}"
  if [[ "${mode}" == "fail" ]]; then
    exit 1
  fi
  if [[ "${mode}" == "noop-plant" ]]; then
    mkdir -p -- "${destination}"
    printf 'planted concurrent output\n' > "${destination}/keep.txt"
    exit 0
  fi
  if [[ -e "${destination}" || -L "${destination}" ]]; then
    exit 17
  fi
  python3 -c 'import os, sys; os.rename(sys.argv[1], sys.argv[2])' "${source}" "${destination}"
  if [[ "${mode}" == "extra" ]]; then
    printf 'concurrent extra\n' > "${destination}/extra.txt"
  fi
  exit 0
fi
if [[ "${all}" == *"--node-bundle"* ]]; then
  out="$(field --out-dir)"
  mkdir -p "${out}"
  printf 'node fixture\n' > "${out}/vrooli_linux_amd64"
  printf '%064d\n' 0 > "${out}/vrooli_linux_amd64.fp"
  printf '{"version":1}\n' > "${out}/vrooli-autoheal-loop_linux_amd64.freshness.json"
  printf 'windows cli\n' > "${out}/vrooli_windows_amd64.exe"
  printf 'companion\n' > "${out}/device-control-companion_windows_amd64.exe"
  printf 'runtime metadata\n' > "${out}/vrooli-runtime-windows-amd64-v1.json"
  : > "${out}/.vrooli-bundle-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.lock"
  printf '{"build":true}\n' > "${out}/vrooli_linux_amd64.build.json"
  exit 0
fi
if [[ "${all}" == *"--stage-release-node-bundle"* ]]; then
  [[ "${FAKE_GO_FAIL_STAGE:-}" == "1" ]] && exit 1
  source="$(field --source)"
  out="$(field --out-dir)"
  test -d "${source}"
  test -d "${out}"
  for name in \
    vrooli_linux_amd64 vrooli_linux_amd64.fp \
    vrooli-autoheal-loop_linux_amd64.freshness.json \
    vrooli_windows_amd64.exe device-control-companion_windows_amd64.exe \
    vrooli-runtime-windows-amd64-v1.json; do
    cp -- "${source}/${name}" "${out}/${name}"
  done
  exit 0
fi
if [[ "${all}" == *"--resource-artifacts"* ]]; then
  out="$(field --out-dir)"
  mkdir -p "${out}"
  printf 'resource fixture\n' > "${out}/resource-vault_linux_amd64"
  exit 0
fi
if [[ "${all}" == *"--source-archive"* ]]; then
  if [[ -n "${FAKE_GO_SOURCE_STDIN_LOG:-}" ]]; then
    cat > "${FAKE_GO_SOURCE_STDIN_LOG}"
  else
    cat >/dev/null
  fi
  [[ "${FAKE_GO_FAIL_SOURCE:-}" == "1" ]] && exit 1
  output="$(field --output)"
  printf 'source archive fixture\n' > "${output}"
  exit 0
fi
if [[ "${all}" == *"--print-node-targets"* ]]; then
  printf '["linux/amd64","windows/amd64"]\n'
  exit 0
fi
if [[ "${all}" == *"--verify-release-distribution"* ]]; then
  [[ "${FAKE_GO_FAIL_VERIFY:-}" == "1" ]] && exit 1
  out="$(field --out-dir)"
  test -s "${out}/SHA256SUMS"
  test -s "${out}/release-info.json"
  if [[ -n "${FAKE_GO_CONCURRENT_OUT:-}" ]]; then
    mkdir -- "${FAKE_GO_CONCURRENT_OUT}"
    printf 'concurrent work\n' > "${FAKE_GO_CONCURRENT_OUT}/keep.txt"
  fi
  exit 0
fi
printf 'unexpected fake go invocation: %s\n' "$*" >&2
exit 64
"""


class ReleasePackagingOutputTest(unittest.TestCase):
    def setUp(self) -> None:
        self.temp = Path(tempfile.mkdtemp(prefix="vrooli-packaging-test."))
        self.addCleanup(shutil.rmtree, self.temp, ignore_errors=True)
        self.root = self.temp / "root"
        self.fixture = self.temp / "fixture"
        self.fakebin = self.temp / "fakebin"
        self.tmpdir = self.temp / "tmp"
        for path in (self.fixture, self.fakebin, self.tmpdir):
            path.mkdir(parents=True)
        self._write_fixture_root()
        self._write_tool(self.fakebin / "git", FAKE_GIT)
        self._write_tool(self.fakebin / "go", FAKE_GO)
        self._write_tool(self.fakebin / "openssl", FAKE_OPENSSL)

    def _write_fixture_root(self) -> None:
        (self.root / "scripts").mkdir(parents=True)
        shutil.copy2(PACKAGER, self.root / "scripts" / "package-vrooli-release.sh")
        platform = self.root / "packages" / "cli-core" / "install" / "platform.sh"
        platform.parent.mkdir(parents=True)
        shutil.copy2(PLATFORM, platform)
        (platform.parent / "Platform.ps1").write_text("fixture Platform.ps1\n")
        install = self.root / "install"
        install.mkdir()
        for name in ("install.sh", "install.ps1", "bridge-node.sh", "bridge-node.ps1", "vrooli-release.pub"):
            (install / name).write_text(f"fixture {name}\n")
        (install / "install.sh").chmod(0o755)
        (install / "install.ps1").chmod(0o755)
        self.signing_key = self.root / "signing-key.pem"
        self.signing_key.write_text("fixture private key\n")

    @staticmethod
    def _write_tool(path: Path, content: str) -> None:
        path.write_text(content)
        path.chmod(0o755)

    def run_packager(self, out: Path, *extra: str, env: dict[str, str] | None = None, dry_run: bool = True):
        full_env = {
            "PATH": f"{self.fakebin}:{os.environ['PATH']}",
            "TMPDIR": str(self.tmpdir),
            "VROOLI_RELEASE_REVISION": REVISION,
            "VROOLI_RELEASE_BUILT_AT": "2026-01-01T00:00:00Z",
        }
        if env:
            full_env.update(env)
        command = [
            "bash",
            str(self.root / "scripts" / "package-vrooli-release.sh"),
            "--version",
            "v1.2.3",
        ]
        if dry_run:
            command.append("--dry-run")
        else:
            command.extend(["--signing-key", str(self.signing_key)])
        command.extend(["--out", str(out), *extra])
        return subprocess.run(
            command,
            cwd=self.temp,
            env=full_env,
            text=True,
            capture_output=True,
            check=False,
        )

    def assert_temp_clean(self) -> None:
        self.assertEqual(list(self.tmpdir.iterdir()), [])

    def assert_no_publish_leftovers(self, parent: Path) -> None:
        leftovers = [path.name for path in parent.iterdir() if path.name.startswith(".vrooli-release-")]
        self.assertEqual(leftovers, [])

    def test_dry_run_publishes_only_after_staging_and_preserves_siblings(self) -> None:
        parent = self.temp / "out-parent"
        parent.mkdir()
        out = parent / "release-out"
        sibling_dir = parent / "existing-work"
        sibling_dir.mkdir()
        sentinel = sibling_dir / "keep.txt"
        sentinel.write_text("existing work\n")

        result = self.run_packager(out)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertTrue(out.is_dir())
        self.assertFalse(out.is_symlink())
        for name in (
            "DRY-RUN-NOT-RELEASABLE", "SHA256SUMS", "release-info.json",
            "vrooli-source.tar.gz", "vrooli_linux_amd64",
            "vrooli_linux_amd64.fp",
            "vrooli-autoheal-loop_linux_amd64.freshness.json",
            "install.sh", "vrooli-release.pub",
        ):
            self.assertTrue((out / name).is_file(), name)
        self.assertFalse((out / "SHA256SUMS.sig").exists())
        self.assertFalse((out / "vrooli_linux_amd64.build.json").exists())
        self.assertEqual(
            [path.name for path in out.iterdir() if path.name.startswith(".vrooli-bundle-")],
            [],
        )
        info = json.loads((out / "release-info.json").read_text())
        self.assertFalse(info["dirty"])
        self.assertEqual(sentinel.read_text(), "existing work\n")
        self.assert_no_publish_leftovers(parent)
        self.assert_temp_clean()

    def test_occupied_nonempty_output_is_rejected_and_preserved(self) -> None:
        parent = self.temp / "occupied-parent"
        parent.mkdir()
        out = parent / "release-out"
        out.mkdir()
        sentinel = out / "keep.txt"
        sentinel.write_text("do not overwrite\n")
        go_log = self.temp / "go.log"

        result = self.run_packager(out, env={"FAKE_GO_LOG": str(go_log)})
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("already exists", result.stderr)
        self.assertEqual(sentinel.read_text(), "do not overwrite\n")
        self.assertEqual(sorted(path.name for path in out.iterdir()), ["keep.txt"])
        self.assertFalse(go_log.exists())
        self.assert_temp_clean()

    def test_linked_output_is_rejected_and_target_preserved(self) -> None:
        parent = self.temp / "linked-parent"
        parent.mkdir()
        target = parent / "real-target"
        target.mkdir()
        sentinel = target / "keep.txt"
        sentinel.write_text("linked target\n")
        out = parent / "release-out"
        out.symlink_to(target, target_is_directory=True)

        result = self.run_packager(out)
        self.assertNotEqual(result.returncode, 0)
        self.assertTrue(out.is_symlink())
        self.assertEqual(out.resolve(), target.resolve())
        self.assertEqual(sentinel.read_text(), "linked target\n")
        self.assertEqual(sorted(path.name for path in target.iterdir()), ["keep.txt"])
        self.assert_temp_clean()

    def test_linked_output_parent_is_rejected_without_following(self) -> None:
        parent = self.temp / "parent-link"
        parent.mkdir()
        real = parent / "real"
        real.mkdir()
        sentinel = real / "keep.txt"
        sentinel.write_text("parent target\n")
        linked_parent = parent / "linked"
        linked_parent.symlink_to(real, target_is_directory=True)

        result = self.run_packager(linked_parent / "release-out")
        self.assertNotEqual(result.returncode, 0)
        self.assertTrue(linked_parent.is_symlink())
        self.assertEqual(sentinel.read_text(), "parent target\n")
        self.assertFalse((real / "release-out").exists())
        self.assert_temp_clean()

    def test_linked_or_unsafe_prebuilt_is_rejected(self) -> None:
        parent = self.temp / "prebuilt-parent"
        parent.mkdir()
        real_prebuilt = parent / "real-prebuilt"
        real_prebuilt.mkdir()
        (real_prebuilt / "vrooli_linux_amd64").write_text("prebuilt\n")
        linked_prebuilt = parent / "linked-prebuilt"
        linked_prebuilt.symlink_to(real_prebuilt, target_is_directory=True)
        out = parent / "release-out"
        go_log = self.temp / "go.log"

        result = self.run_packager(out, "--prebuilt", str(linked_prebuilt), env={"FAKE_GO_LOG": str(go_log)})
        self.assertNotEqual(result.returncode, 0)
        self.assertTrue(linked_prebuilt.is_symlink())
        self.assertFalse(out.exists())
        self.assertFalse(go_log.exists())
        self.assert_temp_clean()

        inner_prebuilt = parent / "inner-prebuilt"
        inner_prebuilt.mkdir()
        target = parent / "prebuilt-target"
        target.write_text("must not be read through link\n")
        (inner_prebuilt / "vrooli_linux_amd64").symlink_to(target)

        result = self.run_packager(out, "--prebuilt", str(inner_prebuilt), env={"FAKE_GO_LOG": str(go_log)})
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("non-linked", result.stderr)
        self.assertFalse(out.exists())
        self.assertEqual(target.read_text(), "must not be read through link\n")
        self.assertFalse(go_log.exists())
        self.assert_temp_clean()

    def test_overlapping_prebuilt_and_output_is_rejected(self) -> None:
        parent = self.temp / "overlap-parent"
        parent.mkdir()
        prebuilt = parent / "prebuilt"
        prebuilt.mkdir()
        (prebuilt / "vrooli_linux_amd64").write_text("prebuilt\n")
        out = prebuilt / "release-out"

        result = self.run_packager(out, "--prebuilt", str(prebuilt))
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("must not overlap", result.stderr)
        self.assertFalse(out.exists())
        self.assertEqual((prebuilt / "vrooli_linux_amd64").read_text(), "prebuilt\n")
        self.assert_temp_clean()

    def test_failed_staging_cleans_owned_material_and_preserves_existing_work(self) -> None:
        parent = self.temp / "failure-parent"
        parent.mkdir()
        sibling = parent / "keep"
        sibling.write_text("keep\n")
        out = parent / "release-out"

        for env in ({"FAKE_GO_FAIL_SOURCE": "1"}, {"FAKE_GO_FAIL_STAGE": "1"}, {"FAKE_GO_FAIL_VERIFY": "1"}):
            with self.subTest(env=env):
                result = self.run_packager(out, env=env)
                self.assertNotEqual(result.returncode, 0)
                self.assertFalse(out.exists())
                self.assertEqual(sibling.read_text(), "keep\n")
                self.assert_no_publish_leftovers(parent)
                self.assert_temp_clean()

    def test_concurrently_appearing_output_is_protected(self) -> None:
        parent = self.temp / "concurrent-parent"
        parent.mkdir()
        out = parent / "release-out"

        result = self.run_packager(out, env={"FAKE_GO_CONCURRENT_OUT": str(out)})
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("appeared while staging", result.stderr)
        self.assertEqual((out / "keep.txt").read_text(), "concurrent work\n")
        self.assertEqual(sorted(path.name for path in out.iterdir()), ["keep.txt"])
        self.assert_no_publish_leftovers(parent)
        self.assert_temp_clean()

    def test_atomic_publish_noop_with_planted_output_fails_closed(self) -> None:
        parent = self.temp / "noop-parent"
        parent.mkdir()
        out = parent / "release-out"

        result = self.run_packager(out, env={"FAKE_ATOMIC_MODE": "noop-plant"})
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("did not move", result.stderr)
        self.assertEqual((out / "keep.txt").read_text(), "planted concurrent output\n")
        self.assertEqual(sorted(path.name for path in out.iterdir()), ["keep.txt"])
        self.assert_no_publish_leftovers(parent)
        self.assert_temp_clean()

    def test_failed_atomic_move_preserves_existing_work_and_cleans_owned_material(self) -> None:
        parent = self.temp / "failed-move-parent"
        parent.mkdir()
        sibling = parent / "keep"
        sibling.write_text("keep\n")
        out = parent / "release-out"

        result = self.run_packager(out, env={"FAKE_ATOMIC_MODE": "fail"})
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("atomically", result.stderr)
        self.assertFalse(out.exists())
        self.assertEqual(sibling.read_text(), "keep\n")
        self.assert_no_publish_leftovers(parent)
        self.assert_temp_clean()

    def test_atomic_publish_refuses_foreign_inventory_without_deleting_it(self) -> None:
        parent = self.temp / "extra-parent"
        parent.mkdir()
        out = parent / "release-out"

        result = self.run_packager(out, env={"FAKE_ATOMIC_MODE": "extra"})
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("inventory differs", result.stderr)
        self.assertEqual((out / "extra.txt").read_text(), "concurrent extra\n")
        self.assertTrue((out / "SHA256SUMS").is_file())
        self.assert_no_publish_leftovers(parent)
        self.assert_temp_clean()

    def test_production_refuses_dirty_source_before_signing(self) -> None:
        parent = self.temp / "production-dirty-parent"
        parent.mkdir()
        out = parent / "release-out"
        go_log = self.temp / "go.log"

        result = self.run_packager(
            out,
            env={"FAKE_GIT_STATUS": " M source.txt\n", "FAKE_GO_LOG": str(go_log)},
            dry_run=False,
        )
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("dirty source tree", result.stderr)
        self.assertFalse(out.exists())
        self.assertFalse(go_log.exists())
        self.assert_temp_clean()

    def test_production_refuses_revision_mismatch_before_signing(self) -> None:
        parent = self.temp / "production-revision-parent"
        parent.mkdir()
        out = parent / "release-out"
        go_log = self.temp / "go.log"

        result = self.run_packager(
            out,
            env={"VROOLI_RELEASE_REVISION": "b" * 40, "FAKE_GO_LOG": str(go_log)},
            dry_run=False,
        )
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("does not match checkout HEAD", result.stderr)
        self.assertFalse(out.exists())
        self.assertFalse(go_log.exists())
        self.assert_temp_clean()

    def test_production_archive_is_tracked_only(self) -> None:
        parent = self.temp / "production-archive-parent"
        parent.mkdir()
        out = parent / "release-out"
        git_log = self.temp / "git.log"
        stdin_log = self.temp / "source-stdin.log"

        result = self.run_packager(
            out,
            env={"FAKE_GIT_LOG": str(git_log), "FAKE_GO_SOURCE_STDIN_LOG": str(stdin_log)},
            dry_run=False,
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertTrue((out / "SHA256SUMS.sig").is_file())
        info = json.loads((out / "release-info.json").read_text())
        self.assertFalse(info["dirty"])
        ls_lines = [line for line in git_log.read_text().splitlines() if "ls-files" in line]
        self.assertEqual(len(ls_lines), 1)
        self.assertNotIn(" -o ", ls_lines[0])
        self.assertNotIn("untracked.txt", stdin_log.read_text())

    def test_failed_atomic_move_cleans_owned_material_and_preserves_existing_work(self) -> None:
        parent = self.temp / "failed-move-parent"
        parent.mkdir()
        sibling = parent / "keep"
        sibling.write_text("keep\n")
        out = parent / "release-out"

        result = self.run_packager(out, env={"FAKE_ATOMIC_MODE": "fail"})
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("atomically", result.stderr)
        self.assertFalse(out.exists())
        self.assertEqual(sibling.read_text(), "keep\n")
        self.assert_no_publish_leftovers(parent)
        self.assert_temp_clean()

    def test_node_bundle_scratch_is_separate_from_payload(self) -> None:
        parent = self.temp / "scratch-parent"
        parent.mkdir()
        out = parent / "release-out"
        go_log = self.temp / "go.log"
        result = self.run_packager(out, env={"FAKE_GO_LOG": str(go_log)})
        self.assertEqual(result.returncode, 0, result.stderr)
        lines = go_log.read_text().splitlines()
        node_line = next(line for line in lines if "--node-bundle" in line and "--stage-release-node-bundle" not in line)
        stage_line = next(line for line in lines if "--stage-release-node-bundle" in line)
        node_args = node_line.split()
        stage_args = stage_line.split()
        node_out = node_args[node_args.index("--out-dir") + 1]
        stage_out = stage_args[stage_args.index("--out-dir") + 1]
        self.assertNotEqual(node_out, stage_out)
        self.assertNotEqual(node_out, str(out))
        self.assertNotEqual(stage_out, str(out))
        self.assertTrue(stage_out.startswith(str(self.tmpdir)))
        self.assertTrue(node_out.startswith(str(self.tmpdir)))
        self.assertTrue((out / "vrooli_linux_amd64.fp").is_file())
        self.assertTrue((out / "device-control-companion_windows_amd64.exe").is_file())
        self.assertTrue((out / "vrooli-runtime-windows-amd64-v1.json").is_file())
        self.assertFalse((out / "vrooli_linux_amd64.build.json").exists())
        self.assert_no_publish_leftovers(parent)
        self.assert_temp_clean()

    def test_dirty_metadata_and_git_failure_checks(self) -> None:
        parent = self.temp / "dirty-parent"
        parent.mkdir()
        out = parent / "release-out"
        result = self.run_packager(out, env={"FAKE_GIT_STATUS": " M source.txt\n"})
        self.assertEqual(result.returncode, 0, result.stderr)
        info = json.loads((out / "release-info.json").read_text())
        self.assertTrue(info["dirty"])

        failed_out = parent / "failed-out"
        result = self.run_packager(failed_out, env={"FAKE_GIT_FAIL_STATUS": "1"})
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("dirty state", result.stderr)
        self.assertFalse(failed_out.exists())
        self.assert_temp_clean()


if __name__ == "__main__":
    unittest.main()
