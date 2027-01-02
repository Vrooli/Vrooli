#!/usr/bin/env python3
"""Bind a Hub keep/drop answer to the exact feature finding and later proof.

This command writes one local disposition record. An answer alone remains open:
keep needs a later served observation of the same feature; drop needs
reviewable source-removal evidence and complete route coverage with the feature
absent. The script never treats an uncovered route as proof of deletion.
"""
from __future__ import annotations

import argparse
import json
import re
import sys
from datetime import datetime, timezone
from pathlib import Path

from feature_evidence import (
    BUILD_ID, InvalidInput, Observations, feature_identity, interaction_state, bind_finding, measured_viewport,
    read_json, required_text, subject_key as bind_subject,
)

COMMIT_ID = re.compile(r"^[0-9a-f]{40,64}$")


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
    card_id = required_text(card.get("id"), "card.id")
    feature_id = required_text(card.get("feature_id"), "card.feature_id")
    finding_version = required_text(finding.get("version"), "card.finding.version")
    if not BUILD_ID.fullmatch(finding_version):
        raise InvalidInput("card finding version must be a full sha256 identity")
    subject_key = required_text(card.get("subject_key"), "card.subject_key")
    expected_subject = bind_subject(card_id, feature_id, finding_version)
    if subject_key != expected_subject:
        raise InvalidInput("card subject_key does not bind this card, feature, and finding version")

    payload = resolution.get("payload") if isinstance(resolution.get("payload"), dict) else resolution
    if payload.get("subject_key") != subject_key:
        raise InvalidInput("Hub resolution subject_key does not match this exact finding")
    answer = required_text(payload.get("answer") or payload.get("outcome"), "resolution.answer")
    if answer not in ("keep", "drop"):
        raise InvalidInput("resolution.answer must be keep or drop")

    identity = inventory.get("identity")
    if not isinstance(identity, dict):
        raise InvalidInput("inventory must be a bas-feature-inventory/v1 bundle with identity")
    scenario = required_text(identity.get("scenario"), "inventory.identity.scenario")
    build = required_text(identity.get("build"), "inventory.identity.build")
    if scenario != required_text(card.get("scenario"), "card.scenario"):
        raise InvalidInput("later inventory must belong to the same scenario as the card")
    viewport = measured_viewport(finding)
    if measured_viewport(identity) != viewport:
        raise InvalidInput("proof inventory must match the finding viewport")
    if not BUILD_ID.fullmatch(build) or build in (finding.get("before_build"), finding.get("after_build")):
        raise InvalidInput("proof inventory must use a later, distinct measured build")
    route = required_text(location.get("screen"), "card.location.screen")
    observations = Observations(inventory)
    observed = observations.rows.get(feature_id)
    feature_present = observed is not None
    expected = finding.get("served_feature")
    if not isinstance(expected, dict) or expected.get("route") != route:
        raise InvalidInput("finding route does not match card location")

    if finding_version != bind_finding(scenario, feature_id, finding.get("before_build"),
                                       finding.get("after_build"), viewport, expected):
        raise InvalidInput("finding version does not bind the measured build pair, viewport and feature state")

    # A positive observation stands on its own. A completeness assertion
    # cannot substitute for matching the actual restored feature.
    if feature_present:
        if feature_identity(observed) != feature_identity(expected):
            raise InvalidInput("observed feature does not match the original served identity")
        if interaction_state(observed) != interaction_state(expected):
            raise InvalidInput("observed feature does not match the original interaction state")
        required_text(observed.get("screenshot"), "observed feature screenshot")
    else:
        if not _covered_route(inventory, route):
            raise InvalidInput("proof inventory does not declare complete coverage of the finding route")
        observations.require_absence_evidence(expected)

    closed = feature_present
    if answer == "drop":
        if not isinstance(source_proof, dict) or source_proof.get("schema") != "ui-health.feature-deletion-proof/v1":
            closed = False
        else:
            source = required_text(location.get("source") or finding.get("source"), "card source location")
            valid_proof = (
                source_proof.get("card_id") == card_id
                and source_proof.get("feature_id") == feature_id
                and source_proof.get("finding_version") == finding_version
                and source_proof.get("source") == source
                and source_proof.get("status") == "deleted"
                and COMMIT_ID.fullmatch(str(source_proof.get("commit", "")))
                and isinstance(source_proof.get("removed_symbols"), list)
                and bool(source_proof["removed_symbols"])
                and all(isinstance(symbol, str) and symbol.strip() for symbol in source_proof["removed_symbols"])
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
            "viewport": viewport,
            "proof_route": route,
            "feature_present": feature_present,
            "proof_basis": "served-observation" if feature_present else "complete-route",
            "proof_screenshot": observed["screenshot"] if feature_present else None,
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
