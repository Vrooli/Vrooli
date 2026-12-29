"""Exercise the exact Web Console AppImage staged by Test Genie."""
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

from qualify_cloud import record_journeys


def check_image(path):
    with path.open("rb") as image:
        header = image.read(20)
    if (header[:7] != b"\x7fELF\x02\x01\x01" or header[8:11] != b"AI\x02"
            or header[18:20] != b"\x3e\x00"):
        raise ValueError("Expected a Linux x64 type 2 AppImage")


def check_bundle(root):
    manifest = root / "resources" / "bundle" / "bundle.json"
    if not manifest.resolve().is_relative_to(root) or manifest.stat().st_size > 4 * 1024 * 1024:
        raise ValueError("Invalid desktop bundle manifest")
    bundle = json.loads(manifest.read_bytes())
    app = bundle.get("app", {})
    if app.get("scenario") != "web-console" or not app.get("version"):
        raise ValueError("Missing Web Console application identity")
    check_renderer(manifest.parent, bundle.get("services", []))
    return app["version"]


def check_renderer(root, services):
    """Require the exact UI recorded by the desktop asset exporter."""
    ui = [service for service in services if service.get("id") == "ui"]
    if len(ui) != 1 or ui[0].get("type") != "ui-bundle" or ui[0].get("dist_root") != "ui/dist":
        raise ValueError("Missing Web Console renderer")
    dist = root / "ui/dist"
    if dist.resolve() != dist:
        raise ValueError("Unexpected renderer directory")
    files = {}
    for file in dist.rglob("*"):
        if file.is_symlink():
            raise ValueError("Unexpected renderer link")
        if file.is_file():
            files[file.relative_to(root).as_posix()] = file
    if "ui/dist/index.html" not in files:
        raise ValueError("Missing renderer entry point")
    for asset in ui[0].get("assets", []):
        file = files.pop(asset.get("path"), None)
        if file is None or file.stat().st_size != asset.get("size_bytes"):
            raise ValueError("Renderer file differs from the export")
        digest = hashlib.sha256()
        with file.open("rb") as stream:
            for block in iter(lambda: stream.read(1024 * 1024), b""):
                digest.update(block)
        if digest.hexdigest() != asset.get("sha256"):
            raise ValueError("Renderer digest differs from the export")
    if files:
        raise ValueError("Unrecorded renderer file")


def check_launch(log):
    markers = set(log.splitlines())
    if not {"SMOKE_TEST_READY=true", "SMOKE_TEST_RESULT=passed", "SMOKE_TEST_EXIT=clean"} <= markers:
        raise ValueError("Packaged Web Console did not complete its startup checks")
    if any(line.startswith(("SMOKE_TEST_ERROR", "SMOKE_TEST_RESULT=failed")) for line in markers):
        raise ValueError("Packaged Web Console reported a startup failure")


def launch(artifact):
    check_image(artifact)
    # Custody mounts the artifact read-only. Extract an exact private copy so
    # the smoke run needs neither FUSE nor access to the operator's desktop.
    with tempfile.TemporaryDirectory(prefix="web-console-launch-") as directory:
        work = Path(directory)
        copy = work / "WebConsole.AppImage"
        shutil.copyfile(artifact, copy)
        copy.chmod(0o700)
        subprocess.run([str(copy), "--appimage-extract"], cwd=work,
                       stdout=subprocess.DEVNULL, timeout=120, check=True)
        root = work / "squashfs-root"
        version = check_bundle(root)
        result = subprocess.run(
            ["xvfb-run", "-a", "-s", "-screen 0 1280x800x24 -extension GLX", str(root / "AppRun"), "--smoke-test"],
            cwd=work, env={**os.environ, "APPIMAGE": str(copy), "APPDIR": str(root),
                           "APPIMAGE_SILENT_INSTALL": "1", "SMOKE_TEST_TIMEOUT_MS": "120000"},
            stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=180,
            text=True, errors="replace", check=False,
        )
        if result.returncode:
            raise RuntimeError(f"Packaged startup exited with status {result.returncode}")
        check_launch(result.stdout)
        return version


if __name__ == "__main__":
    image = Path(os.environ["J10_NEXT_APPIMAGE"])
    version = launch(image)
    record_journeys(Path(sys.argv[1]), image, "journey-qualification",
                    packaged_launch="passed", version=version)
