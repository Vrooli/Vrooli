#!/usr/bin/env python3
"""Static and shell-level contracts for the Vrooli release workflow."""

from __future__ import annotations

import json
import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

import yaml

ROOT = Path(__file__).resolve().parents[2]
WORKFLOW = ROOT / ".github" / "workflows" / "vrooli-release.yml"
PACKAGER = ROOT / "scripts" / "package-vrooli-release.sh"
SHA = "a" * 40

FAKE_GO = r"""#!/usr/bin/env bash
set -euo pipefail
if [[ "${1:-}" == "env" && "${2:-}" == "GOARCH" ]]; then
  printf 'arm64\n'
  exit 0
fi
if [[ -n "${FAKE_GO_LOG:-}" ]]; then
  printf 'CGO_ENABLED=%s %s\n' "${CGO_ENABLED:-}" "$*" >> "${FAKE_GO_LOG}"
fi
exit 0
"""

FAKE_GH = r"""#!/usr/bin/env bash
set -euo pipefail
if [[ -n "${FAKE_GH_LOG:-}" ]]; then
  printf '%s\n' "$*" >> "${FAKE_GH_LOG}"
fi
if [[ "${1:-}" == "release" && "${2:-}" == "view" ]]; then
  [[ "${FAKE_GH_VIEW_EXISTS:-0}" == "1" ]] && exit 0
  exit 1
fi
exit 0
"""

FAKE_PACKAGER = r"""#!/usr/bin/env bash
set -euo pipefail
if [[ -n "${FAKE_PACKAGER_LOG:-}" ]]; then
  printf 'ARGS=%s\n' "$*" >> "${FAKE_PACKAGER_LOG}"
  printf 'CHANNEL=%s REVISION=%s\n' "${VROOLI_RELEASE_CHANNEL:-}" "${VROOLI_RELEASE_REVISION:-}" >> "${FAKE_PACKAGER_LOG}"
fi
exit 0
"""


def load_workflow() -> dict:
    return yaml.safe_load(WORKFLOW.read_text())


def triggers(workflow: dict) -> dict:
    return workflow.get("on", workflow.get(True))


def steps(workflow: dict, job: str) -> list[dict]:
    return workflow["jobs"][job]["steps"]


def named_step(workflow: dict, job: str, name: str) -> dict:
    return next(step for step in steps(workflow, job) if step.get("name") == name)


class ReleaseWorkflowContractTest(unittest.TestCase):
    def setUp(self) -> None:
        self.workflow = load_workflow()
        self.temp = Path(tempfile.mkdtemp(prefix="vrooli-workflow-test."))
        self.addCleanup(shutil.rmtree, self.temp, ignore_errors=True)
        self.fakebin = self.temp / "fakebin"
        self.fakebin.mkdir()
        self._write_tool(self.fakebin / "go", FAKE_GO)
        self._write_tool(self.fakebin / "gh", FAKE_GH)
        self.runner_temp = self.temp / "runner-temp"
        self.runner_temp.mkdir()

    @staticmethod
    def _write_tool(path: Path, content: str) -> None:
        path.write_text(content)
        path.chmod(0o755)

    def run_script(self, script: str, env: dict[str, str], cwd: Path | None = None):
        full_env = {"PATH": f"{self.fakebin}:{os.environ['PATH']}"}
        full_env.update(env)
        return subprocess.run(
            ["bash", "-c", script], cwd=cwd or self.temp, env=full_env,
            text=True, capture_output=True, check=False,
        )

    def test_only_explicit_push_and_manual_dispatch_trigger_release(self) -> None:
        on = triggers(self.workflow)
        self.assertEqual(set(on), {"push", "workflow_dispatch"})
        self.assertEqual(on["push"]["branches"], ["main", "master"])
        self.assertEqual(on["push"]["tags"], ["v[0-9]+.[0-9]+.[0-9]+*"])

    def test_rolling_branches_share_one_edge_concurrency_key(self) -> None:
        group = self.workflow["concurrency"]["group"]
        self.assertIn("github.event_name == 'push'", group)
        self.assertIn("refs/heads/main", group)
        self.assertIn("refs/heads/master", group)
        self.assertIn("&& 'edge' || github.ref", group)
        self.assertNotEqual(group, "vrooli-release-${{ github.ref }}")

    def test_default_permissions_read_and_only_publish_job_writes(self) -> None:
        self.assertEqual(self.workflow["permissions"], {"contents": "read"})
        for job_name, job in self.workflow["jobs"].items():
            if job_name == "publish":
                self.assertEqual(job.get("permissions"), {"contents": "write"})
            else:
                self.assertNotIn("permissions", job)
                self.assertNotEqual(job.get("permissions"), {"contents": "write"})

    def test_all_checkouts_disable_persistent_credentials(self) -> None:
        checkouts = []
        for job_name, job in self.workflow["jobs"].items():
            for step in job.get("steps", []):
                if str(step.get("uses", "")).startswith("actions/checkout@"):
                    checkouts.append((job_name, step))
                    self.assertEqual(step.get("with", {}).get("persist-credentials"), False, job_name)
        self.assertEqual({job for job, _ in checkouts}, {"darwin", "package", "publish"})

    def test_no_direct_expression_expansion_inside_shell_scripts(self) -> None:
        for job_name, job in self.workflow["jobs"].items():
            for step in job.get("steps", []):
                run = step.get("run")
                if isinstance(run, str):
                    self.assertNotIn("${{", run, f"{job_name}:{step.get('name')}")

    def test_signing_and_publication_are_gated_on_eligible_push(self) -> None:
        package_steps = steps(self.workflow, "package")
        signing = named_step(self.workflow, "package", "Materialize release signing key")
        self.assertEqual(signing.get("if"), "needs.prepare.outputs.publish == 'true'")
        self.assertFalse(any(step.get("name") == "Publish GitHub Release" for step in package_steps))
        publish_job = self.workflow["jobs"]["publish"]
        self.assertIn("github.event_name == 'push'", publish_job["if"])
        self.assertIn("needs.prepare.outputs.publish == 'true'", publish_job["if"])
        publish_step = named_step(self.workflow, "publish", "Publish GitHub Release")
        self.assertIn("PUBLISH", publish_step["run"])
        self.assertNotIn("package-vrooli-release", publish_step["run"])
        self.assertNotIn("--signing-key", publish_step["run"])
        publish_job_text = json.dumps(self.workflow["jobs"]["publish"])
        self.assertNotIn("VROOLI_RELEASE_SIGNING_KEY", publish_job_text)
        self.assertNotIn("package-vrooli-release", publish_job_text)
        self.assertNotIn("--signing-key", publish_job_text)

    def test_macos_and_ubuntu_steps_preserve_linking_and_prebuilt_paths(self) -> None:
        darwin_build = named_step(self.workflow, "darwin", "Build darwin targets with the Keychain adapter linked")
        self.assertEqual(str(darwin_build["env"]["CGO_ENABLED"]), "1")
        self.assertIn("--targets darwin/amd64,darwin/arm64", darwin_build["run"])
        self.assertNotIn("--allow-missing-darwin-keychain", darwin_build["run"])
        doctor = named_step(self.workflow, "darwin", "Exercise the Keychain adapter on the macOS runner")
        self.assertIn("credentials doctor --format json", doctor["run"])
        package_build = named_step(self.workflow, "package", "Build, checksum, and sign every supported target")
        self.assertIn('--prebuilt "${RUNNER_TEMP}/vrooli-darwin"', package_build["run"])
        self.assertNotIn("--allow-missing-darwin-keychain", package_build["run"])
        package_verify = named_step(self.workflow, "package", "Verify complete release distribution")
        self.assertIn("--verify-release-distribution", package_verify["run"])
        self.assertIn("--trust-mode", package_verify["run"])
        publish_verify = named_step(self.workflow, "publish", "Verify exact signed release artifact again")
        self.assertIn("--verify-release-distribution", publish_verify["run"])
        self.assertIn("--trust-mode production", publish_verify["run"])

    def test_artifact_names_are_run_attempt_scoped_and_identically_selected(self) -> None:
        darwin_upload = next(
            step for step in steps(self.workflow, "darwin")
            if str(step.get("uses", "")).startswith("actions/upload-artifact@")
        )
        darwin_download = next(
            step for step in steps(self.workflow, "package")
            if str(step.get("uses", "")).startswith("actions/download-artifact@")
        )
        upload = next(
            step for step in steps(self.workflow, "package")
            if str(step.get("uses", "")).startswith("actions/upload-artifact@")
        )
        download = next(
            step for step in steps(self.workflow, "publish")
            if str(step.get("uses", "")).startswith("actions/download-artifact@")
        )
        darwin_name = "vrooli-darwin-${{ github.run_id }}-${{ github.run_attempt }}-${{ needs.prepare.outputs.version }}"
        self.assertEqual(darwin_upload["with"]["name"], darwin_name)
        self.assertEqual(darwin_download["with"]["name"], darwin_name)
        self.assertEqual(darwin_download["with"]["path"], "${{ runner.temp }}/vrooli-darwin")
        name = "vrooli-${{ github.run_id }}-${{ github.run_attempt }}-${{ needs.prepare.outputs.version }}"
        self.assertEqual(upload["with"]["name"], name)
        self.assertEqual(download["with"]["name"], name)
        for artifact in (darwin_upload, darwin_download, upload, download):
            self.assertIn("${{ github.run_attempt }}", artifact["with"]["name"])

    def test_prepare_script_resolves_edges_tags_and_nonpublishing_dispatch(self) -> None:
        prepare = next(step for step in steps(self.workflow, "prepare") if step.get("id") == "meta")
        self.assertIn("INPUT_VERSION", prepare["env"])
        script = prepare["run"]

        def run_prepare(**env: str) -> tuple[int, dict[str, str]]:
            base = {
                "PATH": os.environ["PATH"],
                "EVENT_NAME": "",
                "REF": "",
                "REF_NAME": "",
                "REF_TYPE": "",
                "SHA": SHA,
                "INPUT_VERSION": "",
            }
            base.update(env)
            with tempfile.NamedTemporaryFile("w+", delete=False) as output:
                output_path = output.name
            base["GITHUB_OUTPUT"] = output_path
            try:
                result = subprocess.run(
                    ["bash", "-c", script], env=base, text=True,
                    capture_output=True, check=False,
                )
                values: dict[str, str] = {}
                for line in Path(output_path).read_text().splitlines():
                    key, _, value = line.partition("=")
                    values[key] = value
                return result.returncode, values
            finally:
                Path(output_path).unlink(missing_ok=True)

        for branch in ("main", "master"):
            code, values = run_prepare(
                EVENT_NAME="push", REF=f"refs/heads/{branch}", REF_NAME=branch,
                REF_TYPE="branch", SHA=SHA,
            )
            self.assertEqual(code, 0)
            self.assertEqual(values["publish"], "true")
            self.assertEqual(values["release_tag"], "edge")
            self.assertEqual(values["edge"], "true")
            self.assertEqual(values["branch"], branch)
            self.assertEqual(values["channel"], "edge")
            self.assertEqual(values["version"], f"v0.0.0-edge.{SHA[:12]}")

        code, values = run_prepare(
            EVENT_NAME="push", REF="refs/tags/v3.2.0", REF_NAME="v3.2.0",
            REF_TYPE="tag", SHA=SHA,
        )
        self.assertEqual(code, 0)
        self.assertEqual(
            values,
            {
                "version": "v3.2.0", "release_tag": "v3.2.0", "edge": "false",
                "branch": "", "channel": "release", "publish": "true",
            },
        )

        # A manual run dispatched from a tag remains a non-publishing dry-run.
        code, values = run_prepare(
            EVENT_NAME="workflow_dispatch", REF="refs/tags/v3.2.0", REF_NAME="v3.2.0",
            REF_TYPE="tag", SHA=SHA, INPUT_VERSION="v0.0.0-snapshot",
        )
        self.assertEqual(code, 0)
        self.assertEqual(
            values,
            {
                "version": "v0.0.0-snapshot", "release_tag": "", "edge": "false",
                "branch": "", "channel": "release", "publish": "false",
            },
        )

        code, _ = run_prepare(
            EVENT_NAME="workflow_dispatch", REF="refs/heads/main", REF_NAME="main",
            REF_TYPE="branch", SHA=SHA, INPUT_VERSION="v1.2.3\npublish=true",
        )
        self.assertNotEqual(code, 0)

        code, _ = run_prepare(
            EVENT_NAME="push", REF="refs/tags/nightly", REF_NAME="nightly",
            REF_TYPE="tag", SHA=SHA,
        )
        self.assertNotEqual(code, 0)

    def test_dry_run_requires_no_key_and_refuses_a_signing_key(self) -> None:
        dry_run = subprocess.run(
            ["bash", str(PACKAGER), "--version", "v1.2.3", "--dry-run", "--signing-key", "/nonexistent"],
            text=True, capture_output=True, check=False,
        )
        self.assertEqual(dry_run.returncode, 2)
        self.assertIn("--dry-run does not accept a signing key", dry_run.stderr)

        missing = subprocess.run(
            ["bash", str(PACKAGER), "--version", "v1.2.3"],
            text=True, capture_output=True, check=False,
        )
        self.assertEqual(missing.returncode, 2)

    def test_exact_darwin_build_and_linking_commands_run_with_fake_tools(self) -> None:
        go_log = self.temp / "go.log"
        env = {
            "CGO_ENABLED": "1",
            "RELEASE_VERSION": "v3.2.0",
            "RUNNER_TEMP": str(self.runner_temp),
            "FAKE_GO_LOG": str(go_log),
        }
        result = self.run_script(
            named_step(self.workflow, "darwin", "Build darwin targets with the Keychain adapter linked")["run"],
            env,
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        recorded = go_log.read_text()
        self.assertIn("CGO_ENABLED=1", recorded)
        self.assertIn("--targets darwin/amd64,darwin/arm64", recorded)
        self.assertIn(f"--out-dir {self.runner_temp}/vrooli-darwin", recorded)

        doctor_dir = self.runner_temp / "vrooli-darwin"
        doctor_dir.mkdir(parents=True, exist_ok=True)
        doctor_log = self.temp / "doctor.log"
        doctor = doctor_dir / "vrooli_darwin_arm64"
        doctor.write_text(f"#!/usr/bin/env bash\nprintf '%s\\n' \"$*\" > '{doctor_log}'\n")
        doctor.chmod(0o755)
        result = self.run_script(
            named_step(self.workflow, "darwin", "Exercise the Keychain adapter on the macOS runner")["run"],
            {"RUNNER_TEMP": str(self.runner_temp)},
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(doctor_log.read_text().strip(), "credentials doctor --format json")

    def test_exact_package_build_command_passes_darwin_prebuilt_and_dry_run_modes(self) -> None:
        scripts = self.temp / "scripts"
        scripts.mkdir()
        packager = scripts / "package-vrooli-release.sh"
        self._write_tool(packager, FAKE_PACKAGER)
        prebuilt = self.runner_temp / "vrooli-darwin"
        prebuilt.mkdir()
        (prebuilt / "vrooli_darwin_arm64").write_text("fixture darwin binary\n")
        log = self.temp / "packager.log"
        step = named_step(self.workflow, "package", "Build, checksum, and sign every supported target")

        result = self.run_script(
            step["run"],
            {
                "RELEASE_VERSION": "v0.0.0-snapshot",
                "RELEASE_CHANNEL": "release",
                "PUBLISH": "false",
                "RUNNER_TEMP": str(self.runner_temp),
                "VROOLI_RELEASE_CHANNEL": "release",
                "VROOLI_RELEASE_REVISION": SHA,
                "FAKE_PACKAGER_LOG": str(log),
            },
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        dry_run = log.read_text()
        self.assertIn(f"--prebuilt {prebuilt}", dry_run)
        self.assertIn("--dry-run", dry_run)
        self.assertNotIn("--signing-key", dry_run)
        self.assertIn(f"CHANNEL=release REVISION={SHA}", dry_run)

        log.unlink()
        result = self.run_script(
            step["run"],
            {
                "RELEASE_VERSION": "v3.2.0",
                "RELEASE_CHANNEL": "release",
                "PUBLISH": "true",
                "RUNNER_TEMP": str(self.runner_temp),
                "VROOLI_RELEASE_CHANNEL": "release",
                "VROOLI_RELEASE_REVISION": SHA,
                "FAKE_PACKAGER_LOG": str(log),
            },
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        published = log.read_text()
        self.assertIn(f"--prebuilt {prebuilt}", published)
        self.assertIn(f"--signing-key {self.runner_temp}/vrooli-release-private.pem", published)
        self.assertNotIn("--dry-run", published)
        self.assertIn(f"CHANNEL=release REVISION={SHA}", published)

    def test_exact_publish_verify_command_runs_production_verifier(self) -> None:
        release_dir = self.runner_temp / "vrooli-release"
        release_dir.mkdir()
        binary = release_dir / "vrooli_linux_amd64"
        binary.write_text("#!/usr/bin/env bash\nprintf 'v3.2.0\\n'\n")
        binary.chmod(0o755)
        for name in ("SHA256SUMS", "SHA256SUMS.sig"):
            (release_dir / name).write_text(f"fixture {name}\n")
        go_log = self.temp / "verify-go.log"
        result = self.run_script(
            named_step(self.workflow, "publish", "Verify exact signed release artifact again")["run"],
            {
                "RELEASE_VERSION": "v3.2.0",
                "RELEASE_CHANNEL": "release",
                "RELEASE_TAG": "v3.2.0",
                "PUBLISH": "true",
                "RELEASE_REVISION": SHA,
                "RUNNER_TEMP": str(self.runner_temp),
                "FAKE_GO_LOG": str(go_log),
            },
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        recorded = go_log.read_text()
        self.assertIn("--verify-release-distribution", recorded)
        self.assertIn("--trust-mode production", recorded)
        self.assertIn("--revision " + SHA, recorded)
        self.assertIn("--channel release", recorded)

        go_log.unlink()
        result = self.run_script(
            named_step(self.workflow, "publish", "Verify exact signed release artifact again")["run"],
            {
                "RELEASE_VERSION": "v3.2.0",
                "RELEASE_CHANNEL": "release",
                "RELEASE_TAG": "",
                "PUBLISH": "false",
                "RELEASE_REVISION": SHA,
                "RUNNER_TEMP": str(self.runner_temp),
                "FAKE_GO_LOG": str(go_log),
            },
        )
        self.assertNotEqual(result.returncode, 0)
        self.assertFalse(go_log.exists())

        for negate in ("dry-run", "missing-manifest"):
            for path in release_dir.iterdir():
                path.unlink()
            if negate == "dry-run":
                (release_dir / "DRY-RUN-NOT-RELEASABLE").write_text("dry run\n")
                for name in ("SHA256SUMS", "SHA256SUMS.sig"):
                    (release_dir / name).write_text(f"fixture {name}\n")
            else:
                (release_dir / "SHA256SUMS").write_text("fixture\n")
            result = self.run_script(
                named_step(self.workflow, "publish", "Verify exact signed release artifact again")["run"],
                {
                    "RELEASE_VERSION": "v3.2.0",
                    "RELEASE_CHANNEL": "release",
                    "RELEASE_TAG": "v3.2.0",
                    "PUBLISH": "true",
                    "RELEASE_REVISION": SHA,
                    "RUNNER_TEMP": str(self.runner_temp),
                    "FAKE_GO_LOG": str(go_log),
                },
            )
            self.assertNotEqual(result.returncode, 0, negate)
            self.assertFalse(go_log.exists(), negate)

    def _prepare_publish_assets(self) -> None:
        release_dir = self.runner_temp / "vrooli-release"
        release_dir.mkdir(exist_ok=True)
        for name in ("SHA256SUMS", "SHA256SUMS.sig", "asset.bin"):
            (release_dir / name).write_text(f"fixture {name}\n")

    def _run_publish_step(self, **env: str):
        return self.run_script(
            named_step(self.workflow, "publish", "Publish GitHub Release")["run"],
            {
                "PUBLISH": "true",
                "RELEASE_TAG": "v3.2.0",
                "RELEASE_VERSION": "v3.2.0",
                "RELEASE_BRANCH": "",
                "EDGE_RELEASE": "false",
                "GITHUB_SHA": SHA,
                "RUNNER_TEMP": str(self.runner_temp),
                "FAKE_GH_LOG": str(self.temp / "gh.log"),
                **env,
            },
        )

    def test_publish_step_refuses_existing_regular_tag_without_clobber(self) -> None:
        self._prepare_publish_assets()
        gh_log = self.temp / "gh.log"
        result = self._run_publish_step(FAKE_GH_VIEW_EXISTS="1")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("immutable release", result.stderr)
        calls = gh_log.read_text().splitlines()
        self.assertEqual(calls, ["release view v3.2.0"])

    def test_publish_step_creates_new_regular_tag_without_clobber(self) -> None:
        self._prepare_publish_assets()
        gh_log = self.temp / "gh.log"
        result = self._run_publish_step(FAKE_GH_VIEW_EXISTS="0")
        self.assertEqual(result.returncode, 0, result.stderr)
        calls = gh_log.read_text().splitlines()
        self.assertEqual(len(calls), 2)
        self.assertEqual(calls[0], "release view v3.2.0")
        self.assertTrue(calls[1].startswith("release create v3.2.0 "))
        self.assertIn("--verify-tag", calls[1])
        self.assertNotIn("--clobber", calls[1])
        self.assertNotIn("release upload", "\n".join(calls))

    def test_publish_step_refreshes_only_rolling_edge(self) -> None:
        self._prepare_publish_assets()
        gh_log = self.temp / "gh.log"
        result = self._run_publish_step(
            RELEASE_TAG="edge", RELEASE_VERSION="v0.0.0-edge.aaaaaaaaaaaa",
            RELEASE_BRANCH="master", EDGE_RELEASE="true", FAKE_GH_VIEW_EXISTS="1",
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        calls = gh_log.read_text().splitlines()
        self.assertEqual(calls[0], "release view edge")
        self.assertTrue(calls[1].startswith("release upload edge "))
        self.assertIn("--clobber", calls[1])
        self.assertTrue(calls[2].startswith("release edit edge --prerelease --title Vrooli edge (master)"))

        gh_log.unlink()
        results = [
            self._run_publish_step(RELEASE_TAG="v3.2.0", EDGE_RELEASE="true", RELEASE_BRANCH="main"),
            self._run_publish_step(RELEASE_TAG="edge", RELEASE_VERSION="v3.2.0", EDGE_RELEASE="false"),
        ]
        for result in results:
            self.assertNotEqual(result.returncode, 0)
        self.assertFalse(gh_log.exists())

    def test_publish_step_negative_paths_block_dry_run_missing_assets_and_manual_dispatch(self) -> None:
        self._prepare_publish_assets()
        gh_log = self.temp / "gh.log"
        results = []
        results.append(self._run_publish_step(PUBLISH="false"))
        results.append(self._run_publish_step(RELEASE_TAG=""))
        (self.runner_temp / "vrooli-release" / "DRY-RUN-NOT-RELEASABLE").write_text("dry run\n")
        results.append(self._run_publish_step())
        (self.runner_temp / "vrooli-release" / "DRY-RUN-NOT-RELEASABLE").unlink()
        (self.runner_temp / "vrooli-release" / "SHA256SUMS.sig").unlink()
        results.append(self._run_publish_step())
        for result in results:
            self.assertNotEqual(result.returncode, 0)
        self.assertFalse(gh_log.exists())


if __name__ == "__main__":
    unittest.main()
