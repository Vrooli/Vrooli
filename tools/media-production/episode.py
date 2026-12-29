#!/usr/bin/env python3
"""Lock and verify an episode's files and print a pinned continuation handoff."""

import argparse
import hashlib
import json
from pathlib import Path
import re


SCHEMA = "vrooli.media.episode/v1"
SLUG = re.compile(r"[a-z0-9]+(?:-[a-z0-9]+)*")
DIGEST = re.compile(r"[0-9a-f]{64}")


def file_hash(path):
    with path.open("rb") as source:
        return hashlib.file_digest(source, "sha256").hexdigest()


def asset_path(root, base, relative):
    path = Path(relative)
    if path.is_absolute():
        raise ValueError(f"Use a relative episode path: {relative}")
    resolved = (base / path).resolve(strict=True)
    if not resolved.is_relative_to(root) or not resolved.is_file():
        raise ValueError(f"Episode path must be a file in the research topic: {relative}")
    return resolved


def inspect(root, manifest, *, lock=False, visited=frozenset()):
    if manifest in visited:
        raise ValueError(f"Episode ancestry is cyclic at {manifest}")
    record = json.loads(manifest.read_text())
    for field in ("series", "episode", "format"):
        if not SLUG.fullmatch(record[field]):
            raise ValueError(f"Invalid episode identifier: {field}")
    if record["schema"] != SCHEMA:
        raise ValueError("Unsupported episode manifest version")
    assets = record["files"]
    ids = {entry["id"] for entry in assets}
    if len(ids) != len(assets) or not all(SLUG.fullmatch(name) for name in ids):
        raise ValueError("Each asset needs a unique ID")
    if not {"master", "source"} <= {entry["role"] for entry in assets}:
        raise ValueError("Retain an export and its editable production source")
    for entry in assets:
        path = asset_path(root, manifest.parent, entry["path"])
        digest = file_hash(path)
        if lock:
            entry["sha256"] = digest
        elif entry["sha256"] != digest:
            raise ValueError(f"Asset changed: {entry['id']} ({path})")
        if not entry["provenance"].strip():
            raise ValueError(f"Missing source or usage note: {entry['id']}")

    parent = record.get("continues")
    inherited = [item for item in assets if "reuses" in item]
    if inherited and not parent:
        raise ValueError("Inherited files require a pinned parent episode")
    if parent:
        path = asset_path(root, root, parent["path"])
        if not DIGEST.fullmatch(parent["sha256"]) or file_hash(path) != parent["sha256"]:
            raise ValueError(f"Parent manifest hash differs: {path}")
        previous = inspect(root, path, visited=visited | {manifest})
        if previous["series"] != record["series"] or previous["episode"] == record["episode"]:
            raise ValueError("A continuation needs another episode from the same series")
        promised = {item["id"]: item for item in previous["files"] if item.get("carry_forward")}
        if not set(parent["reuse"]) <= promised.keys() or len(parent["reuse"]) != len(set(parent["reuse"])):
            raise ValueError("Referenced assets must be unique and released for this handoff")
        if inherited:
            reused = [item["reuses"] for item in inherited]
            if sorted(reused) != sorted(parent["reuse"]):
                raise ValueError("Inherited files must cover each declared parent asset once")
            for item in inherited:
                if item["sha256"] != promised[item["reuses"]]["sha256"]:
                    raise ValueError(f"Reused asset differs from parent: {item['id']}")
    return record


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=("lock", "verify", "handoff"))
    parser.add_argument("root", type=Path, help="Research topic root")
    parser.add_argument("manifest", type=Path, help="Manifest path relative to the topic root")
    args = parser.parse_args()
    root = args.root.resolve(strict=True)
    manifest = asset_path(root, root, args.manifest)
    record = inspect(root, manifest, lock=args.command == "lock")
    if args.command == "lock":
        print(json.dumps(record, indent=2, ensure_ascii=False))
    elif args.command == "handoff":
        print(json.dumps({
            "series": record["series"],
            "previous_episode": record["episode"],
            "continuity": record["continuity"],
            "continues": {"path": str(manifest.relative_to(root)), "sha256": file_hash(manifest),
                          "reuse": [item["id"] for item in record["files"] if item.get("carry_forward")]},
            "files": [item | {"path": str(asset_path(root, manifest.parent, item["path"]).relative_to(root))}
                      for item in record["files"] if item.get("carry_forward")],
        }, indent=2, ensure_ascii=False))
    else:
        print(f"Verified {record['series']}/{record['episode']} ({len(record['files'])} files)")


if __name__ == "__main__":
    main()
