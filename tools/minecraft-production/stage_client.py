#!/usr/bin/env python3
"""Stage the pinned Linux x86-64 capture client without a launcher or account."""

import argparse
from concurrent.futures import ThreadPoolExecutor
import fcntl
import hashlib
import json
import os
from pathlib import Path
import platform
import shutil
import subprocess
import tempfile
from urllib.request import urlopen
from disk_job import disk_job


VERSION = "26.3"
VERSION_HASH = "8696584e8d2da5726487597e6c5777480387ec22"
JRE = {
    "url": "https://github.com/adoptium/temurin25-binaries/releases/download/"
           "jdk-25.0.5.1%2B2/OpenJDK25U-jre_x64_linux_hotspot_25.0.5.1_2.tar.gz",
    "sha256": "2edef9e4f81ec5ee426d023336d4cfbd7b4644e99884e7a73a6a867b70b17acf",
    "size": 61751939,
}


def matches(path, descriptor, algorithm):
    if not path.is_file():
        return False
    size = descriptor.get("size")
    if size is not None and path.stat().st_size != size:
        return False
    with path.open("rb") as source:
        return hashlib.file_digest(source, algorithm).hexdigest() == descriptor[algorithm]


def stage_file(descriptor, target, cache=None, algorithm="sha1"):
    if matches(target, descriptor, algorithm):
        return
    target.parent.mkdir(parents=True, exist_ok=True)
    partial = target.with_suffix(target.suffix + ".part")
    try:
        if cache is not None and matches(cache, descriptor, algorithm):
            shutil.copyfile(cache, partial)
        else:
            for attempt in range(3):
                try:
                    with urlopen(descriptor["url"], timeout=25) as response, partial.open("wb") as out:
                        shutil.copyfileobj(response, out)
                    break
                except OSError:
                    if attempt == 2:
                        raise
        if not matches(partial, descriptor, algorithm):
            raise ValueError(f"Checksum or size mismatch for {target}")
        partial.replace(target)
    finally:
        partial.unlink(missing_ok=True)


def linux_library(library):
    rules = library.get("rules", [])
    allowed = not rules
    for rule in rules:
        os_rule = rule.get("os", {})
        if os_rule.get("name", "linux") == "linux" and os_rule.get("arch", "amd64") in {"amd64", "x86_64"}:
            allowed = rule["action"] == "allow"
    return allowed


def stage(root, cache, with_server=False):
    meta = root / "version.json"
    stage_file({
        "url": f"https://piston-meta.mojang.com/v1/packages/{VERSION_HASH}/{VERSION}.json",
        "sha1": VERSION_HASH,
    }, meta)
    manifest = json.loads(meta.read_text())
    index = Path("assets/indexes") / (manifest["assetIndex"]["id"] + ".json")
    stage_file(manifest["assetIndex"], root / index, cache / index)
    objects = {asset["hash"]: asset["size"] for asset in
               json.loads((root / index).read_text())["objects"].values()}
    libraries = [lib["downloads"]["artifact"] for lib in manifest["libraries"] if linux_library(lib)]
    with ThreadPoolExecutor(max_workers=16) as pool:
        tasks = [pool.submit(stage_file, manifest["downloads"]["client"], root / "client.jar"),
                 pool.submit(stage_file, JRE, root / "jre.tar.gz", algorithm="sha256")]
        if with_server:
            tasks.append(pool.submit(stage_file, manifest["downloads"]["server"], root / "server.jar"))
        for lib in libraries:
            path = Path("libraries") / lib["path"]
            tasks.append(pool.submit(stage_file, lib, root / path, cache / path))
        for digest, size in objects.items():
            suffix = f"{digest[:2]}/{digest}"
            path = Path("assets/objects") / suffix
            descriptor = {"url": f"https://resources.download.minecraft.net/{suffix}",
                          "sha1": digest, "size": size}
            tasks.append(pool.submit(stage_file, descriptor, root / path, cache / path))
        for task in tasks:
            task.result()
    if not (root / "jre").exists():
        with tempfile.TemporaryDirectory(dir=root, prefix=".jre-") as temporary:
            extracted = Path(temporary) / "jre"
            extracted.mkdir()
            subprocess.run(["tar", "-xzf", str(root / "jre.tar.gz"), "--strip-components=1",
                            "-C", str(extracted)], check=True)
            extracted.rename(root / "jre")
    subprocess.run([str(root / "jre/bin/java"), "-version"], check=True)
    classpath = [root / "client.jar", *(root / "libraries" / lib["path"] for lib in libraries)]
    ready = root / "classpath.part"
    ready.write_text(os.pathsep.join(map(str, classpath)))
    ready.replace(root / "classpath")
    print(f"Minecraft {VERSION} ready at {root} ({len(libraries)} libraries, {len(objects)} assets)")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path)
    parser.add_argument("--cache", type=Path, default=Path.home() / ".minecraft")
    parser.add_argument("--with-server", action="store_true",
                        help="Also acquire the matching official Java server for village scouting")
    args = parser.parse_args()
    if platform.system() != "Linux" or platform.machine() != "x86_64":
        parser.error("the pinned capture runtime supports Linux x86-64")
    root = args.directory.resolve()
    root.mkdir(parents=True, exist_ok=True)
    with (root / ".stage.lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        with disk_job(root, "client-stage", 2 * 1024**3):
            stage(root, args.cache.resolve(), args.with_server)


if __name__ == "__main__":
    main()
