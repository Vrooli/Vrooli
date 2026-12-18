#!/usr/bin/env python3
"""Bind a Hub keep/drop answer to the exact feature finding and later proof.

This command writes one local disposition record. An answer alone remains open:
keep needs a later complete served inventory with the feature present; drop needs
reviewable source-removal evidence and complete route coverage with the feature
absent. The script never treats an uncovered route as proof of deletion.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import re
import sys
from datetime import datetime, timezone
from pathlib import Path

BUILD_ID = re.compile(r"^sha256:[0-9a-f]{64}$")
COMMIT_ID = re.compile(r"^[0-9a-f]{40,64}$")


class InvalidInput(ValueError):
    pass


def read_json(path: Path, label: str) -> dict:
    try:
        value = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as exc:
        raise InvalidInput(f"{label} is not readable JSON") from exc
    if not isinstance(value, dict):
        raise InvalidInput(f"{label} must be a JSON object")
    return value


def _text(value: object, label: str) -> str:
    if not isinstance(value, str) or not value.strip():
        raise InvalidInput(f"{label} must be a non-empty string")
    return value.strip()


def _feature_ids(inventory: dict) -> set[str]:
    rows = inventory.get("features")
    if not isinstance(rows, list):
        raise InvalidInput("inventory.features must be an array")
    ids: set[str] = set()
    for index, row in enumerate(rows):
        if not isinstance(row, dict):
            raise InvalidInput(f"inventory.features[{index}] must be an object")
        feature_id = _text(row.get("id"), f"inventory.features[{index}].id")
        if feature_id in ids:
            raise InvalidInput(f"inventory repeats feature id {feature_id}")
        ids.add(feature_id)
    return ids


def _covered_route(inventory: dict, route: str) -> bool:
    coverage = inventory.get("coverage")
    if not isinstance(coverage, dict) or coverage.get("complete") is not True:
        return False
    routes = coverage.get("routes")
    return isinstance(routes, list) and route in routes


def record_disposition(card: dict, resolution: dict, inventory: dict,
                       source_proof: dict | None = None) -> dict:
    if card.get("schema") != "research-feature-decision/v2":
        raise InvalidInput("card.schema must be research-feature-decision/v2")
    finding = card.get("finding")
    location = card.get("location")
    if not isinstance(finding, dict) or not isinstance(location, dict):
        raise InvalidInput("card must include finding and location objects")
    card_id = _text(card.get("id"), "card.id")
    feature_id = _text(card.get("feature_id"), "card.feature_id")
    finding_version = _text(finding.get("version"), "card.finding.version")
    if not BUILD_ID.fullmatch(finding_version):
        raise InvalidInput("card finding version must be a full sha256 identity")
    subject_key = _text(card.get("subject_key"), "card.subject_key")
    expected_subject = "feature-loss:" + hashlib.sha256(
        f"{card_id}\0{feature_id}\0{finding_version}".encode()).hexdigest()
    if subject_key != expected_subject:
        raise InvalidInput("card subject_key does not bind this card, feature, and finding version")

    payload = resolution.get("payload") if isinstance(resolution.get("payload"), dict) else resolution
    if payload.get("subject_key") != subject_key:
        raise InvalidInput("Hub resolution subject_key does not match this exact finding")
    answer = _text(payload.get("answer") or payload.get("outcome"), "resolution.answer")
    if answer not in ("keep", "drop"):
        raise InvalidInput("resolution.answer must be keep or drop")

    identity = inventory.get("identity")
    if inventory.get("schema") != "bas-feature-inventory/v1" or not isinstance(identity, dict):
        raise InvalidInput("inventory must be a bas-feature-inventory/v1 bundle with identity")
    scenario = _text(identity.get("scenario"), "inventory.identity.scenario")
    build = _text(identity.get("build"), "inventory.identity.build")
    if scenario != _text(card.get("scenario"), "card.scenario"):
        raise InvalidInput("later inventory must belong to the same scenario as the card")
    if not BUILD_ID.fullmatch(build) or build in (finding.get("before_build"), finding.get("after_build")):
        raise InvalidInput("proof inventory must use a later, distinct measured build")
    route = _text(location.get("screen"), "card.location.screen")
    feature_present = feature_id in _feature_ids(inventory)
    if not _covered_route(inventory, route):
        raise InvalidInput("proof inventory does not declare complete coverage of the finding route")

    closed = feature_present if answer == "keep" else not feature_present and isinstance(source_proof, dict)
    if answer == "drop":
        if not isinstance(source_proof, dict) or source_proof.get("schema") != "ui-health.feature-deletion-proof/v1":
            closed = False
        else:
            source = _text(location.get("source") or finding.get("source"), "card source location")
            valid_proof = (
                source_proof.get("card_id") == card_id
                and source_proof.get("feature_id") == feature_id
                and source_proof.get("finding_version") == finding_version
                and source_proof.get("source") == source
                and source_proof.get("status") == "deleted"
                and COMMIT_ID.fullmatch(str(source_proof.get("commit", "")))
                and isinstance(source_proof.get("removed_symbols"), list)
                and len(source_proof["removed_symbols"]) > 0
            )
            closed = not feature_present and valid_proof

    state = "closed" if closed else "open"
    return {
        "schema": "ui-health.feature-disposition/v1",
        "card_id": card_id,
        "feature_id": feature_id,
        "finding_version": finding_version,
        "subject_key": subject_key,
        "answer": answer,
        "evidence": {
            "before_build": finding.get("before_build"),
            "changed_build": finding.get("after_build"),
            "proof_build": build,
            "proof_route": route,
            "feature_present": feature_present,
            "source_deletion": source_proof if answer == "drop" else None,
        },
        "state": state,
        "reason": "later served inventory confirms the chosen disposition" if closed else "decision remains open until required source and served proof is complete",
        "recorded_at": datetime.now(timezone.utc).isoformat(),
    }


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--card", required=True, type=Path)
    parser.add_argument("--resolution", required=True, type=Path, help="Hub ask-resolved event JSON")
    parser.add_argument("--inventory", required=True, type=Path, help="later served feature inventory")
    parser.add_argument("--source-proof", type=Path, help="required for drop; deletion proof JSON")
    parser.add_argument("--output", required=True, type=Path)
    args = parser.parse_args()
    try:
        result = record_disposition(
            read_json(args.card, "card"), read_json(args.resolution, "resolution"),
            read_json(args.inventory, "inventory"),
            read_json(args.source_proof, "source proof") if args.source_proof else None,
        )
        args.output.write_text(json.dumps(result, indent=2) + "\n", encoding="utf-8")
    except InvalidInput as exc:
        print(f"invalid feature disposition: {exc}", file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
