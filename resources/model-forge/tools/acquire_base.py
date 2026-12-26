#!/usr/bin/env python3
"""Governed acquisition of a pinned model snapshot.

This is the acquisition adapter the transformation plane was missing. It
resolves a floating ref to an exact commit, downloads only the declared files,
verifies every byte, writes a rights receipt and an acquisition receipt, and
never treats a mutable tag as a pin.

It is deliberately separate from the control plane: the plan still pins the
resulting files by digest, and a trainer still refuses to download anything.

Usage:
    acquire_base.py --repo Qwen/Qwen2.5-Coder-3B-Instruct \
        --out "$RESOURCE_DATA_DIR/models/qwen2.5-coder-3b-instruct" \
        --license Apache-2.0 --classification unrestricted \
        --evidence-url https://huggingface.co/Qwen/Qwen2.5-Coder-3B-Instruct
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import platform
import sys
import time
from pathlib import Path

os.environ.setdefault("HF_HUB_OFFLINE", "1")


def parse_args(argv: list[str]) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Acquire a pinned model snapshot")
    parser.add_argument("--repo", default="", help="Hugging Face repo id")
    parser.add_argument("--revision", default="main", help="Ref or 40-hex commit; a ref is resolved to a commit")
    parser.add_argument("--out", required=True, help="Managed destination directory")
    parser.add_argument("--license", default="")
    parser.add_argument("--classification", default="conditional")
    parser.add_argument("--evidence-url", default="")
    parser.add_argument("--include", action="append", default=[], help="Allow pattern (repeatable)")
    parser.add_argument("--exclude", action="append", default=[], help="Ignore pattern (repeatable)")
    parser.add_argument("--max-bytes", type=int, default=0, help="Refuse a snapshot larger than this")
    parser.add_argument("--allow-network", action="store_true", help="Permit the download (otherwise offline cache only)")
    parser.add_argument("--verify", action="store_true", help="Re-hash an existing snapshot against its receipt; no network")
    parser.add_argument("--json", action="store_true")
    return parser.parse_args(argv)


def sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def verify_snapshot(out: Path, as_json: bool) -> int:
    receipt_path = out / "acquisition-receipt.json"
    if not receipt_path.is_file():
        raise SystemExit(f"acquisition receipt not found: {receipt_path}")
    receipt = json.loads(receipt_path.read_text(encoding="utf-8"))
    if receipt.get("schema") != "model-variant-acquisition-receipt/v1":
        raise SystemExit("acquisition receipt schema is not model-variant-acquisition-receipt/v1")
    problems = []
    total = 0
    for entry in receipt.get("files", []):
        path = Path(entry["path"])
        try:
            path.resolve().relative_to(out)
        except ValueError:
            problems.append(f"{path}: outside the snapshot root")
            continue
        if path.is_symlink() or not path.is_file():
            problems.append(f"{path}: not a regular non-symlink file")
            continue
        size = path.stat().st_size
        total += size
        if size != entry["bytes"]:
            problems.append(f"{path}: {size} bytes, expected {entry['bytes']}")
            continue
        if sha256_file(path) != entry["sha256"]:
            problems.append(f"{path}: digest mismatch")
    if total != receipt.get("total_bytes"):
        problems.append(f"total is {total} bytes, receipt says {receipt.get('total_bytes')}")
    summary = {
        "status": "verified" if not problems else "failed",
        "out": str(out),
        "repo": receipt.get("repo"),
        "resolved_revision": receipt.get("resolved_revision"),
        "files": len(receipt.get("files", [])),
        "total_bytes": total,
        "problems": problems,
    }
    print(json.dumps(summary, indent=2) if as_json else json.dumps(summary))
    return 0 if not problems else 1


def main(argv: list[str]) -> int:
    args = parse_args(argv)
    out = Path(args.out).resolve()
    if args.verify:
        return verify_snapshot(out, args.json)
    if not args.repo or not args.license:
        raise SystemExit("--repo and --license are required for acquisition; use --verify for an existing snapshot")
    if args.allow_network:
        os.environ["HF_HUB_OFFLINE"] = "0"
    from huggingface_hub import HfApi, snapshot_download, __version__ as hub_version

    if out.exists() and any(out.iterdir()):
        raise SystemExit(f"destination is not empty: {out}")
    out.mkdir(parents=True, exist_ok=True)

    api = HfApi()
    info = api.model_info(args.repo, revision=args.revision)
    resolved = info.sha
    if not resolved or len(resolved) != 40:
        raise SystemExit(f"could not resolve {args.repo}@{args.revision} to a commit")

    snapshot_download(
        repo_id=args.repo,
        revision=resolved,
        local_dir=str(out),
        allow_patterns=args.include or None,
        ignore_patterns=args.exclude or None,
        local_dir_use_symlinks=False,
        max_workers=4,
    )

    files = []
    total = 0
    for path in sorted(out.rglob("*")):
        if not path.is_file():
            continue
        relative = path.relative_to(out)
        if any(part.startswith(".") for part in relative.parts):
            continue
        if path.is_symlink():
            raise SystemExit(f"acquired file is a symlink: {path}")
        size = path.stat().st_size
        total += size
        files.append({"path": str(path), "relative_path": str(relative), "sha256": sha256_file(path), "bytes": size})
    if not files:
        raise SystemExit("acquisition produced no files")
    if args.max_bytes and total > args.max_bytes:
        raise SystemExit(f"snapshot is {total} bytes, above the declared budget {args.max_bytes}")

    now = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())
    rights = {
        "license": args.license,
        "classification": args.classification,
        "source": f"https://huggingface.co/{args.repo}",
        "evidence_url": args.evidence_url,
        "reviewed": time.strftime("%Y-%m-%d", time.gmtime()),
        "notes": ["Acquired through the governed snapshot adapter; mutable refs are resolved to a commit."],
    }
    (out / "rights.json").write_text(json.dumps(rights, indent=2) + "\n", encoding="utf-8")
    receipt = {
        "schema": "model-variant-acquisition-receipt/v1",
        "repo": args.repo,
        "requested_revision": args.revision,
        "resolved_revision": resolved,
        "downloaded_at": now,
        "license": args.license,
        "classification": args.classification,
        "evidence_url": args.evidence_url,
        "include": args.include,
        "exclude": args.exclude,
        "total_bytes": total,
        "files": files,
        "tool": {"huggingface_hub": hub_version, "python": platform.python_version()},
        "notes": [
            "The caller must pin these files by digest in a plan before training.",
            "The acquisition receipt is evidence of provenance, not a readiness claim.",
        ],
    }
    receipt_path = out / "acquisition-receipt.json"
    receipt_path.write_text(json.dumps(receipt, indent=2) + "\n", encoding="utf-8")
    summary = {
        "status": "acquired",
        "repo": args.repo,
        "resolved_revision": resolved,
        "out": str(out),
        "files": len(files),
        "total_bytes": total,
        "receipt": str(receipt_path),
    }
    print(json.dumps(summary, indent=2) if args.json else json.dumps(summary))
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
