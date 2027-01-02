#!/usr/bin/env python3
"""Stage checksum-pinned Fabric render features beside a vanilla 26.3 capture client."""

import argparse
from concurrent.futures import ThreadPoolExecutor
import json
import os
from pathlib import Path
import tempfile

from disk_job import disk_job
from stage_client import stage_file

LOCK = Path(__file__).with_name("render-profile-26.3.json")


def stage(client, destination, features, shader=None):
    profile = json.loads(LOCK.read_text())
    installed = json.loads((client / "version.json").read_text())
    if installed["id"] != profile["minecraft"]:
        raise ValueError(f"Profile is for Minecraft {profile['minecraft']}, found {installed['id']}")
    classpath = (client / "classpath").read_text().strip()
    if not classpath or any(not Path(element).is_file() for element in classpath.split(os.pathsep)):
        raise ValueError("Vanilla classpath is missing or contains absent files")
    if shader and "shader" not in features:
        raise ValueError("Selecting a shader pack requires the shader feature")
    shader = shader or profile["default_shader"]
    descriptors = [
        entry for entry in profile["files"]
        if (not entry.get("feature") or entry["feature"] in features)
        and ("shader" not in entry or entry["shader"] == shader)
    ]
    pack = next((Path(entry["path"]).name for entry in descriptors if "shader" in entry), None)
    if "shader" in features and not pack:
        raise ValueError(f"Unknown shader pack: {shader}")
    if destination.exists():
        raise FileExistsError(f"Choose a new profile destination: {destination}")
    destination.parent.mkdir(parents=True, exist_ok=True)
    with disk_job(destination, "render-profile-stage", 256 * 1024**2):
        with tempfile.TemporaryDirectory(prefix=".render-profile-", dir=destination.parent) as temp:
            staging = Path(temp)
            with ThreadPoolExecutor(max_workers=6) as pool:
                jobs = [
                    pool.submit(stage_file, entry, staging / entry["path"],
                                algorithm="sha512" if "sha512" in entry else "sha256")
                    for entry in descriptors
                ]
                for job in jobs:
                    job.result()

            libraries = [str(destination / entry["path"])
                         for entry in descriptors if entry["path"].startswith("libraries/")]
            (staging / "launcher.json").write_text(json.dumps({
                "classpath": os.pathsep.join([*libraries, classpath]),
                "main_class": profile["main_class"],
            }, indent=2) + "\n")
            (staging / "profile-receipt.json").write_text(json.dumps({
                "minecraft": profile["minecraft"], "fabric": profile["fabric"],
                "features": sorted(features), "shader": pack,
                "files": descriptors,
            }, indent=2) + "\n")
            staging.rename(destination)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--client", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--feature", action="append", choices=("shader", "horizons"),
                        required=True)
    parser.add_argument("--shader-pack", choices=("complementary", "bliss"))
    args = parser.parse_args()
    stage(args.client.resolve(strict=True), args.output.resolve(), set(args.feature), args.shader_pack)
