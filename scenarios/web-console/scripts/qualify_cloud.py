"""Run Web Console's offline customer paths for an admitted candidate."""
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import sys
import tarfile

JOURNEYS = [
    "src/api/__tests__/machineConnect.test.ts",
    "src/components/launcher/LaunchDrawer.test.tsx",
    "src/components/continuation/__tests__/PlanLimitContinuation.test.tsx",
    "src/components/__tests__/SessionRecoveryBanner.test.tsx",
]


def validate_bundle(artifact):
    # Test Genie mounts the S2D custody object at its historical artifact path.
    # A Web Console cloud qualification consumes a tarball without extracting it.
    found = False
    with tarfile.open(artifact, "r|gz") as archive:
        for item in archive:
            if item.name != ".vrooli/cloud/manifest.json":
                continue
            if found or not item.isfile() or not 0 < item.size <= 1024 * 1024:
                raise ValueError("duplicate or invalid release manifest")
            manifest = json.loads(archive.extractfile(item).read())
            if manifest["scenario"]["id"] != "web-console":
                raise ValueError("bundle belongs to a different app")
            found = True
    if not found:
        raise ValueError("no cloud manifest in candidate")


def qualify(output):
    artifact = Path(os.environ.get("J10_NEXT_APPIMAGE", ""))
    if not artifact.is_file() or not artifact.stat().st_size:
        raise ValueError("Test Genie must supply the signed cloud bundle")
    validate_bundle(artifact)
    record_journeys(output, artifact, "cloud-journey-qualification")


def record_journeys(output, artifact, producer, **details):
    sha = hashlib.sha256()
    with artifact.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            sha.update(chunk)

    ui = Path(__file__).resolve().parents[1] / "ui"
    for test in JOURNEYS:
        if not (ui / test).is_file():
            raise ValueError(f"missing customer journey {test}")
    output.mkdir(parents=True, exist_ok=True)
    # Test Genie mounts verified source read-only. Vite 5 writes a transient
    # module next to its config, so load an exact config copy in private scratch.
    with tempfile.TemporaryDirectory(prefix="web-console-vite-") as folder:
        root = Path(folder)
        config = root / "scenarios/web-console/ui"
        config.mkdir(parents=True)
        (root / "packages").symlink_to(ui.parents[2] / "packages", target_is_directory=True)
        for name in ("src", "scripts", "node_modules"):
            (config / name).symlink_to(ui / name, target_is_directory=True)
        for name in ("package.json", "vite.config.ts"):
            shutil.copyfile(ui / name, config / name)
        counts = run_tests(ui, config / "vite.config.ts")
    evidence = {"suite": "web-console/" + producer, **details,
                "artifact_sha256": sha.hexdigest(), "passed": counts}
    (output / "journeys.json").write_text(json.dumps(evidence, indent=2) + "\n")


def run_tests(ui, config):
    result = subprocess.run(
        [str(ui / "node_modules/.bin/vitest"), "run", "--config", str(config), "--no-cache", "--reporter=json", *JOURNEYS],
        cwd=ui, stdout=subprocess.PIPE, timeout=480, check=True,
    )
    report = json.loads(result.stdout)
    files = {Path(item["name"]).resolve(): item for item in report["testResults"]}
    counts = {}
    for test in JOURNEYS:
        assertions = files[(ui / test).resolve()]["assertionResults"]
        if not assertions or any(item["status"] != "passed" for item in assertions):
            raise ValueError(f"incomplete customer journey {test}")
        counts[test] = len(assertions)
    return counts


if __name__ == "__main__":
    qualify(Path(sys.argv[1]))
