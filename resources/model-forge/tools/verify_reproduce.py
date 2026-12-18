#!/usr/bin/env python3
"""Verify a model-forge reproduction manifest ("Grimoire").

The manifest is the durable answer to "what exactly produced this artifact?".
This verifier recomputes the manifest digest, re-hashes every pinned base file,
and prints the engine command the manifest implies. It fails closed on drift so
a promotion cannot cite a manifest that no longer describes the inputs.

Usage:
    verify_reproduce.py --manifest OUT/reproduce.json [--json]
"""

from __future__ import annotations

import argparse
import hashlib
import json
import sys
from pathlib import Path
from typing import Any

SCHEMA = "model-variant-reproduction/v1"


class VerifyError(RuntimeError):
    """A user-facing reproduction failure."""


def canonical_digest(manifest: dict[str, Any]) -> str:
    body = {key: value for key, value in manifest.items() if key != "digest"}
    encoded = json.dumps(body, sort_keys=True, separators=(",", ":")).encode("utf-8")
    return hashlib.sha256(encoded).hexdigest()


def file_sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with open(path, "rb") as handle:
        for chunk in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def verify(manifest_path: Path) -> dict[str, Any]:
    manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
    if manifest.get("schema") != SCHEMA:
        raise VerifyError(f"unsupported manifest schema {manifest.get('schema')!r}")
    expected = manifest.get("digest")
    if not expected:
        raise VerifyError("manifest has no digest")
    actual = canonical_digest(manifest)
    if actual != expected:
        raise VerifyError(f"manifest digest mismatch (got {actual}, expected {expected})")

    checked = 0
    for pin in manifest.get("base", {}).get("files", []):
        path = Path(pin["path"])
        if not path.is_file():
            raise VerifyError(f"pinned base file is missing: {path}")
        if path.stat().st_size != pin.get("bytes"):
            raise VerifyError(f"pinned base file size changed: {path}")
        if file_sha256(path) != pin.get("sha256"):
            raise VerifyError(f"pinned base file digest changed: {path}")
        checked += 1
    if checked == 0:
        raise VerifyError("manifest pins no base files")

    environment = manifest.get("environment") or {}
    for key in ("python", "torch", "transformers"):
        if not environment.get(key):
            raise VerifyError(f"manifest is missing the {key} environment pin")

    argv = [
        "abliterate.py",
        manifest.get("base", {}).get("source", "<base>"),
        "--config", str(manifest.get("config", "")),
        "--modifier", str(manifest.get("modifier", "")),
        "--output", str(manifest.get("output", "")),
        "--score-targets", ",".join(manifest.get("score_targets") or []),
        "--kl-weight", str(manifest.get("kl_weight", 0)),
        "--seed", str(manifest.get("seed", 0)),
        "--strength", str((manifest.get("modifier_settings") or {}).get("strength", 0)),
        "--modules", ",".join((manifest.get("modifier_settings") or {}).get("modules") or []),
        "--scorers", ",".join(scorer.get("name", "") for scorer in manifest.get("scorers") or []),
    ]
    return {
        "ok": True,
        "schema": SCHEMA,
        "digest": expected,
        "base_files_checked": checked,
        "modifier": manifest.get("modifier"),
        "scorers": [scorer.get("name") for scorer in manifest.get("scorers") or []],
        "scores": manifest.get("scores"),
        "argv": argv,
    }


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser(description="Verify a model-forge reproduction manifest")
    parser.add_argument("--manifest", required=True)
    parser.add_argument("--json", action="store_true")
    args = parser.parse_args(argv)
    try:
        result = verify(Path(args.manifest))
    except (VerifyError, OSError, json.JSONDecodeError) as exc:
        print(f"verify_reproduce: {exc}", file=sys.stderr)
        return 2
    if args.json:
        print(json.dumps(result, sort_keys=True))
    else:
        print(f"reproduction manifest ok: {result['digest']}")
        print(f"base files checked: {result['base_files_checked']}")
        print(f"modifier: {result['modifier']}  scorers: {', '.join(result['scorers'])}")
        print(f"scores: {json.dumps(result['scores'], sort_keys=True)}")
        print("argv: " + " ".join(result["argv"]))
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
