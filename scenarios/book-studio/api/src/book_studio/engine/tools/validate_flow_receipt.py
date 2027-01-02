#!/usr/bin/env python3
"""Validate a local-first book flow receipt and its retained file hashes."""
from __future__ import annotations

import argparse
import hashlib
import json
from pathlib import Path
import sys

from jsonschema import Draft202012Validator

ROOT = Path(__file__).resolve().parents[1]
SCHEMA = ROOT / "contracts" / "flow-receipt.schema.json"


def sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(block)
    return digest.hexdigest()


def resolve_file(root: Path, relative: str) -> Path:
    candidate = (root / relative).resolve(strict=True)
    if not candidate.is_relative_to(root.resolve()):
        raise ValueError(f"path escapes evidence root: {relative}")
    if not candidate.is_file():
        raise ValueError(f"not a regular file: {relative}")
    return candidate


def check_hash(root: Path, relative: str, expected: str, label: str) -> None:
    actual = sha256(resolve_file(root, relative))
    if actual != expected:
        raise ValueError(f"{label} SHA-256 mismatch: expected {expected}, got {actual} ({relative})")


def validate(flow_path: Path, evidence_root: Path) -> list[str]:
    try:
        flow = json.loads(flow_path.read_text(encoding="utf-8"))
        schema = json.loads(SCHEMA.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as error:
        return [str(error)]
    errors = sorted(Draft202012Validator(schema).iter_errors(flow), key=lambda err: list(err.absolute_path))
    if errors:
        return [f"schema at {'/'.join(map(str, error.absolute_path)) or '<root>'}: {error.message}" for error in errors]

    evidence_root = evidence_root.resolve(strict=True)
    try:
        job = flow["job"]
        check_hash(evidence_root, job["request_path"], job["request_sha256"], "job request")
        check_hash(evidence_root, flow["source"]["path"], flow["source"]["original_sha256"], "retained original source")
        revisions = flow["revisions"]
        previous = None
        for index, revision in enumerate(revisions, 1):
            if revision["revision"] != index:
                raise ValueError(f"revision sequence must be contiguous from 1; found {revision['revision']} at position {index}")
            if revision["parent_source_sha256"] != previous:
                raise ValueError(f"revision {index} parent does not match preceding immutable revision")
            check_hash(evidence_root, revision["path"], revision["source_sha256"], f"revision {index}")
            previous = revision["source_sha256"]

        known_revisions = {revision["source_sha256"] for revision in revisions}
        for output in flow["outputs"]:
            check_hash(evidence_root, output["path"], output["sha256"], f"{output['kind']} output")
            if output["source_sha256"] not in known_revisions:
                raise ValueError(f"{output['kind']} output points to an unrecorded source revision")
            if not output["complete"]:
                raise ValueError(f"incomplete {output['kind']} artifact cannot be recorded as an output")

        page_map = flow.get("page_map")
        if flow["feedback"] and not page_map:
            raise ValueError("page-anchored feedback requires a retained page map")
        if page_map:
            check_hash(evidence_root, page_map["artifact_path"], page_map["artifact_sha256"], "page map artifact")
            page_map_document = json.loads(resolve_file(evidence_root, page_map["artifact_path"]).read_text(encoding="utf-8"))
            if page_map_document.get("page_map_hash") != page_map["page_map_hash"]:
                raise ValueError("page-map receipt identity differs from the retained page-map document")
            pages = {page["index"]: {block["id"] for block in page.get("blocks", [])} for page in page_map_document.get("pages", [])}
            output_versions = {output["version"] for output in flow["outputs"]}
            for packet in flow["feedback"]:
                if packet["page_map_hash"] != page_map["page_map_hash"]:
                    raise ValueError("feedback page-map hash differs from the retained page map")
                if packet["version"] not in output_versions:
                    raise ValueError(f"feedback packet version {packet['version']} is not a retained output version")
                for item in packet["items"]:
                    if item["page"] not in pages:
                        raise ValueError(f"feedback page {item['page']} is absent from the retained page map")
                    if item["anchor"] not in pages[item["page"]]:
                        raise ValueError(f"feedback anchor {item['anchor']} is absent from page {item['page']}")

        for run in flow["runs"]:
            if not run["source_retained"]:
                raise ValueError(f"failure case {run['case']} does not confirm source retention")
            if run.get("evidence_path"):
                check_hash(evidence_root, run["evidence_path"], run["evidence_sha256"], f"{run['case']} evidence")
    except (OSError, ValueError, KeyError, json.JSONDecodeError) as error:
        return [str(error)]
    return []


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("flow", type=Path, help="flow receipt JSON")
    parser.add_argument("--root", type=Path, required=True, help="root for paths recorded in the receipt")
    args = parser.parse_args()
    problems = validate(args.flow, args.root)
    if problems:
        for problem in problems:
            print(f"FAIL: {problem}", file=sys.stderr)
        return 1
    print("PASS: schema, retained source, revision lineage, outputs, and recovery receipts")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
