"""Opt-in offline check of a private Web Console Linux build.

Run python3 qualify_private_linux.py BUILD.json PACKAGE.AppImage OUTPUT_DIR
on a Linux workstation with Bubblewrap, Xvfb and Web Console UI dependencies.
The package startup check uses the captured binary. Journey tests exercise the
current checkout. Neither result is a signed release or device receipt.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[3]
CONSOLE = ROOT / "scenarios/web-console"
sys.path.insert(0, str(ROOT / "scenarios/deployment-manager/api/handlers/builds"))


def identify(build):
    tracks = [t for t in build["tracks"] if t["id"] == "linux"]
    if (build["scenario"] != "web-console" or not build["id"] or not build["version"]
            or "linux" not in build["platforms"] or len(tracks) != 1):
        raise ValueError("Expected a Web Console Linux build")
    track = tracks[0]
    if (track["state"] != "completed" or track["target"] != "linux-amd64"
            or not track["job_id"]):
        raise ValueError("Expected a completed Linux amd64 job")
    images = [a for a in track["artifacts"] if a["path"].endswith(".AppImage")]
    if len(images) != 1 or not re.fullmatch("[a-f0-9]{64}", images[0]["sha256"]):
        raise ValueError("Expected one AppImage with a SHA-256 digest")
    return track["job_id"], images[0]


def verify(image, artifact):
    digest = hashlib.sha256()
    with image.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(chunk)
    if digest.hexdigest() != artifact["sha256"]:
        raise ValueError("AppImage SHA-256 differs from the build record")
    if artifact.get("bytes") and artifact["bytes"] != image.stat().st_size:
        raise ValueError("AppImage size differs from the build record")


def sandbox(image, journeys):
    from private_launch import sandbox as isolated
    return isolated(image, journeys, ROOT)


def qualify(build, package, output):
    job, artifact = identify(build)
    with tempfile.TemporaryDirectory(prefix="private-linux-") as directory:
        image = Path(directory) / "private.AppImage"
        shutil.copyfile(package, image)
        verify(image, artifact)
        version = sandbox(image, journeys=False)
        if version != build["version"]:
            raise ValueError("Packaged version differs from the build record")
        report = sandbox(image, journeys=True)
        if report["artifact_sha256"] != artifact["sha256"] or not report["passed"]:
            raise ValueError("Journey report does not match the private package")
        report.update(build_id=build["id"], job_id=job, version=version,
                      bytes=image.stat().st_size, packaged_launch="passed",
                      isolation="bubblewrap-offline", journey_source="current checkout")
        output.mkdir(parents=True, exist_ok=True)
        target = output / "live-qualification.json"
        with tempfile.NamedTemporaryFile(mode="w", dir=output, delete=False) as out:
            json.dump(report, out, indent=2)
            out.write("\n")
        os.replace(out.name, target)
        return target


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("build", type=Path)
    parser.add_argument("package", type=Path)
    parser.add_argument("output", type=Path)
    args = parser.parse_args()
    print(qualify(json.loads(args.build.read_bytes()), args.package, args.output))
