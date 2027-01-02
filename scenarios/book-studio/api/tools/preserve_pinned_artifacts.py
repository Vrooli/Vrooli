#!/usr/bin/env python3
"""Preserve BK-24 pinned research artifacts in Book Studio's edition store."""

from __future__ import annotations

import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import sys
import tempfile
from urllib.parse import unquote, urlparse


MANIFEST_NAME = "bk-24-pinned-artifacts.json"
ARCHIVE_NAME = "bk-24-pinned-artifacts"


def sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def add_file(files: dict[str, set[str]], topic: Path, path: Path, reason: str) -> None:
    resolved = path.resolve(strict=True)
    if not resolved.is_file() or not resolved.is_relative_to(topic):
        raise ValueError(f"pinned path is not a regular file under the topic: {path}")
    relative = resolved.relative_to(topic).as_posix()
    files.setdefault(relative, set()).add(reason)


def inventory(topic: Path) -> dict[str, set[str]]:
    files: dict[str, set[str]] = {}
    deliverables = topic / ".deliverables"
    for path in sorted(deliverables.rglob("*")):
        if path.is_file():
            add_file(files, topic, path, ".deliverables record or verdict")

    for directory in (
        topic / "runs/direct-maturation/portfolio-review",
        topic / "runs/direct-maturation/release-packet",
    ):
        if not directory.is_dir():
            raise FileNotFoundError(directory)
        reason = directory.relative_to(topic).as_posix()
        for path in sorted(directory.rglob("*")):
            if path.is_file():
                add_file(files, topic, path, reason)

    portfolio_readme = topic / "runs/direct-maturation/portfolio-review/README.md"
    for raw in re.findall(r"\[[^\]]*\]\(([^)]+)\)", portfolio_readme.read_text(encoding="utf-8")):
        url = urlparse(raw)
        if not url.scheme and not url.netloc and url.path:
            target = (portfolio_readme.parent / unquote(url.path)).resolve(strict=True)
            if target.is_file():
                add_file(files, topic, target, "linked by portfolio-review README")

    # Deliverable records pin the exact output and supporting source/receipt
    # files. Preserve every named member, not only the reviewable PDF or EPUB.
    for manifest in sorted(deliverables.rglob("manifest.json")):
        data = json.loads(manifest.read_text(encoding="utf-8"))
        record = f"{data['deliverable_id']}@{data['version']}"
        pinned = [data.get("path"), data.get("evidence", {}).get("path"),
                  data.get("preview", {}).get("path")]
        pinned.extend(part.get("path") for part in data.get("parts", []))
        for relative in filter(None, pinned):
            add_file(files, topic, topic / relative, f"pinned by {record}")

    # Later delivery runs keep their reviewed versions in run-local
    # .deliverables directories. Pin each exact verdict and the record/output
    # files it identifies, without copying every unrelated run artifact.
    for verdict in sorted(topic.rglob("verdicts/*.json")):
        if verdict.is_relative_to(deliverables):
            continue
        manifest = verdict.parent.parent / "manifest.json"
        data = json.loads(manifest.read_text(encoding="utf-8"))
        record = f"{data['deliverable_id']}@{data['version']}"
        add_file(files, topic, verdict, f"exact version rating for {record}")
        add_file(files, topic, manifest, f"exact version manifest for {record}")
        pinned = [data.get("path"), data.get("evidence", {}).get("path"),
                  data.get("preview", {}).get("path")]
        pinned.extend(part.get("path") for part in data.get("parts", []))
        run_root = manifest.parent.parent.parent.parent
        for relative in filter(None, pinned):
            add_file(files, topic, run_root / relative,
                     f"exact rated output for {record}")
    return files


def copy_verified(source: Path, destination: Path, expected: str) -> None:
    destination.parent.mkdir(parents=True, exist_ok=True)
    if destination.exists():
        if destination.is_symlink() or not destination.is_file() or sha256(destination) != expected:
            raise ValueError(f"existing archive path differs from source: {destination}")
        return
    fd, temporary_name = tempfile.mkstemp(prefix=".copy-", dir=destination.parent)
    os.close(fd)
    temporary = Path(temporary_name)
    try:
        shutil.copyfile(source, temporary)
        if sha256(temporary) != expected:
            raise ValueError(f"copy hash mismatch: {source}")
        temporary.replace(destination)
    finally:
        temporary.unlink(missing_ok=True)


def populate(topic: Path, store: Path) -> Path:
    topic = topic.resolve(strict=True)
    store.mkdir(parents=True, exist_ok=True)
    archive = store / ARCHIVE_NAME
    files = inventory(topic)
    entries = []
    for relative, reasons in sorted(files.items()):
        source = topic / relative
        expected = sha256(source)
        target_rel = f"{ARCHIVE_NAME}/topic/{relative}"
        copy_verified(source, store / target_rel, expected)
        entries.append({
            "source_path": str(source),
            "sha256": expected,
            "store_path": target_rel,
            "reasons": sorted(reasons),
            "bytes": source.stat().st_size,
        })
    manifest = {
        "schema": "book-studio.pinned-artifacts.v1",
        "scope": [
            ".deliverables and all referenced exact-version files",
            "run-local .deliverables exact ratings, manifests, and referenced outputs",
            "runs/direct-maturation/portfolio-review",
            "runs/direct-maturation/release-packet",
        ],
        "entries": entries,
    }
    manifest_path = store / MANIFEST_NAME
    fd, temporary_name = tempfile.mkstemp(prefix=".manifest-", dir=store)
    try:
        with os.fdopen(fd, "w", encoding="utf-8") as stream:
            json.dump(manifest, stream, indent=2, sort_keys=True)
            stream.write("\n")
        Path(temporary_name).replace(manifest_path)
    finally:
        Path(temporary_name).unlink(missing_ok=True)
    return manifest_path


def verify(store: Path, manifest_path: Path | None = None) -> tuple[int, int]:
    store = store.resolve(strict=True)
    path = manifest_path or (store / MANIFEST_NAME)
    document = json.loads(path.read_text(encoding="utf-8"))
    if document.get("schema") != "book-studio.pinned-artifacts.v1":
        raise ValueError(f"unsupported preservation manifest: {path}")
    entries = document.get("entries")
    if not isinstance(entries, list) or not entries:
        raise ValueError("manifest has no artifact entries")
    total_bytes = 0
    seen = set()
    for entry in entries:
        target_rel = Path(entry["store_path"])
        if target_rel.is_absolute() or ".." in target_rel.parts or entry["store_path"] in seen:
            raise ValueError(f"invalid or duplicate store path: {target_rel}")
        seen.add(entry["store_path"])
        target = (store / target_rel).resolve(strict=True)
        if not target.is_relative_to(store) or not target.is_file():
            raise ValueError(f"missing or unsafe retained artifact: {target_rel}")
        actual = sha256(target)
        if actual != entry.get("sha256"):
            raise ValueError(f"SHA-256 mismatch for {target_rel}: {actual}")
        total_bytes += target.stat().st_size
    return len(entries), total_bytes


def check_portfolio_links(topic: Path, store: Path) -> int:
    readmes = [
        topic / "runs/direct-maturation/portfolio-review/README.md",
        store / ARCHIVE_NAME / "topic/runs/direct-maturation/portfolio-review/README.md",
    ]
    checked = 0
    for readme in readmes:
        text = readme.read_text(encoding="utf-8")
        missing = []
        for raw in re.findall(r"\[[^\]]*\]\(([^)]+)\)", text):
            url = urlparse(raw)
            if url.scheme or url.netloc or not url.path:
                continue
            checked += 1
            target = (readme.parent / unquote(url.path)).resolve()
            if not target.exists():
                missing.append(raw)
        if missing:
            raise ValueError(f"portfolio-review README has unresolved links at {readme}: {missing}")
    return checked


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("mode", choices=("populate", "verify"))
    parser.add_argument("--topic-root", type=Path, default=Path.home() / ".vrooli/research/topics/niche-book-production")
    parser.add_argument("--store-dir", type=Path, default=Path.home() / ".vrooli/data/vrooli/book-studio/editions")
    args = parser.parse_args()
    try:
        manifest = populate(args.topic_root, args.store_dir) if args.mode == "populate" else None
        count, total = verify(args.store_dir, manifest)
        links = check_portfolio_links(args.topic_root, args.store_dir)
    except (OSError, ValueError, KeyError, TypeError, json.JSONDecodeError) as error:
        print(f"BK-24 verification failed: {error}", file=sys.stderr)
        return 1
    print(f"BK-24 verified: {count} files, {total} bytes; {links} source/archive portfolio README links resolve")
    print(f"manifest: {args.store_dir / MANIFEST_NAME}")
    if manifest:
        print(f"copied into: {args.store_dir / ARCHIVE_NAME}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
