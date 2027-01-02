"""EX12 correction validator and correction-to-rule receipt transitions.

The event uses the same ``ux-region-feedback/v1`` identity vocabulary as Hub
capture bundles. This module validates metadata only; callers retain text and
evidence locally and implement durable storage/routing in their owner service.
"""
from __future__ import annotations

import re
from typing import Any

SCHEMA = "ux-region-feedback/v1"
RECEIPT_SCHEMA = "ui-health.ex1-correction-receipt.v1"
_ID = re.compile(r"^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$")
_ROUTE = re.compile(r"^/[A-Za-z0-9._~!$&'()*+,;=:@%/-]{0,1023}$")
_SHA256 = re.compile(r"^[0-9a-f]{64}$")
_BUNDLE_PATH = re.compile(r"^[A-Za-z0-9._~!$&'()*+,;=@%/-]+$")
_FIDELITY = frozenset({"captured", "composited", "rendered", "sketch"})


def _evidence_path(value: str, field: str) -> str:
    parts = value.split("/")
    if not _BUNDLE_PATH.fullmatch(value) or any(part in {"", ".", ".."} for part in parts):
        raise ContractError(f"{field} must stay inside its evidence bundle")
    return value


class ContractError(ValueError):
    """A region feedback object is incomplete or internally contradictory."""


def _text(obj: dict[str, Any], key: str) -> str:
    value = obj.get(key)
    if not isinstance(value, str) or not value.strip():
        raise ContractError(f"{key} is required")
    return value.strip()


def _id(obj: dict[str, Any], key: str) -> str:
    value = _text(obj, key)
    if not _ID.fullmatch(value):
        raise ContractError(f"{key} must be a bounded stable identifier")
    return value


def validate_feedback(event: Any) -> dict[str, Any]:
    """Validate a local correction event matching the shared v1 vocabulary."""
    if not isinstance(event, dict) or event.get("schema") != SCHEMA or event.get("kind") != "correction":
        raise ContractError(f"schema/kind must identify a {SCHEMA} correction")
    if event.get("storage") != "local" or event.get("private") is not True:
        raise ContractError("corrections must route to a private local corpus")
    capture, region = event.get("capture"), event.get("region")
    if not isinstance(capture, dict) or not isinstance(region, dict):
        raise ContractError("capture and region evidence are required")
    capture_id = _id(capture, "id")
    origin = event.get("origin")
    if not isinstance(origin, dict):
        raise ContractError("origin must identify the served page or Hub packet")
    origin_kind, origin_id = _text(origin, "kind"), _id(origin, "id")
    if origin_kind == "served-page":
        if set(origin) != {"kind", "id"} or origin_id != capture_id:
            raise ContractError("served-page origin must match the exact capture")
        normalized_origin = {"kind": origin_kind, "id": origin_id}
    elif origin_kind == "hub-packet":
        if set(origin) != {"kind", "id", "attachment"}:
            raise ContractError("Hub origin must bind the packet and attachment name")
        normalized_origin = {"kind": origin_kind, "id": origin_id, "attachment": _id(origin, "attachment")}
    else:
        raise ContractError("origin kind must be served-page or hub-packet")
    build_id = _text(capture, "build_id")
    if not re.fullmatch(r"sha256:[0-9a-f]{64}", build_id):
        raise ContractError("capture build_id must be a measured sha256 identity")
    route = _text(capture, "route")
    if not _ROUTE.fullmatch(route):
        raise ContractError("capture route must be a query-free route path")
    state_id, data_id = _id(capture, "state_id"), _id(capture, "data_id")
    fidelity = _text(capture, "fidelity")
    if fidelity not in _FIDELITY:
        raise ContractError("capture fidelity must be captured, composited, rendered, or sketch")
    image = capture.get("image")
    if not isinstance(image, dict):
        raise ContractError("capture image evidence is required")
    image_path = _evidence_path(_text(image, "path"), "capture image path")
    image_digest = _text(image, "sha256")
    if not _SHA256.fullmatch(image_digest):
        raise ContractError("capture image sha256 is invalid")
    viewport = capture.get("viewport")
    if not isinstance(viewport, dict):
        raise ContractError("capture viewport is required")
    width, height = viewport.get("width"), viewport.get("height")
    if any(not isinstance(n, int) or isinstance(n, bool) or n < 1 or n > 10000 for n in (width, height)):
        raise ContractError("capture viewport dimensions must be positive integers")

    crop = region.get("crop")
    bounds = region.get("bounds")
    if not isinstance(crop, dict) or not isinstance(bounds, dict):
        raise ContractError("region crop and bounds are required")
    crop_path, crop_digest = _text(crop, "path"), _text(crop, "sha256")
    crop_path = _evidence_path(crop_path, "region crop path")
    if not _SHA256.fullmatch(crop_digest):
        raise ContractError("region crop sha256 is invalid")
    normalized_bounds: dict[str, float] = {}
    for key in ("x", "y", "width", "height"):
        value = bounds.get(key)
        if not isinstance(value, (int, float)) or isinstance(value, bool):
            raise ContractError(f"region bounds {key} must be numeric")
        normalized_bounds[key] = float(value)
    x, y, region_width, region_height = (normalized_bounds[k] for k in ("x", "y", "width", "height"))
    if x < 0 or y < 0 or region_width <= 0 or region_height <= 0 or x + region_width > 1 or y + region_height > 1:
        raise ContractError("region bounds must fit inside the normalized capture")

    text = _text(event, "text")
    if "\n" in text or "\r" in text or len(text) > 500:
        raise ContractError("text must be one sentence no longer than 500 characters")
    return {
        "schema": SCHEMA, "kind": "correction", "correction_id": _id(event, "correction_id"), "origin": normalized_origin,
        "owner_scenario": _id(event, "owner_scenario"), "corpus": _id(event, "corpus"),
        "storage": "local", "private": True, "text": text,
        "capture": {"id": capture_id, "build_id": build_id, "route": route,
                    "state_id": state_id, "data_id": data_id, "fidelity": fidelity,
                    "viewport": {"width": width, "height": height},
                    "image": {"path": image_path, "sha256": image_digest}},
        "region": {"id": _id(region, "id"), "node_id": _id(region, "node_id"),
                   "label": _text(region, "label"), "component": _id(region, "component"),
                   "evidence_id": _id(region, "evidence_id"),
                   "crop": {"path": crop_path, "sha256": crop_digest},
                   "bounds": normalized_bounds},
    }


def accept_receipt(event: Any) -> dict[str, Any]:
    """Create a receipt that retains the exact correction contract."""
    feedback = validate_feedback(event)
    return {"schema": RECEIPT_SCHEMA, "correction_id": feedback["correction_id"],
            "owner_scenario": feedback["owner_scenario"], "corpus": feedback["corpus"],
            "status": "pending", "correction": feedback, "fix_evidence": None, "rule": None}


def complete_fix(receipt: Any, *, correction_id: str, owner_scenario: str,
                 source_revision: str, evidence_id: str) -> dict[str, Any]:
    """Advance a pending receipt only with exact correction/owner source evidence."""
    if not isinstance(receipt, dict) or receipt.get("schema") != RECEIPT_SCHEMA:
        raise ContractError("unsupported receipt schema")
    if receipt.get("status") != "pending":
        raise ContractError("fix can only complete a pending receipt")
    if receipt.get("correction_id") != correction_id or receipt.get("owner_scenario") != owner_scenario:
        raise ContractError("fix evidence must match the exact correction and owner")
    result = dict(receipt)
    result["status"] = "fix_completed"
    result["fix_evidence"] = {"source_revision": _id({"v": source_revision}, "v"),
                              "evidence_id": _id({"v": evidence_id}, "v")}
    return result


def link_tested_rule(receipt: Any, *, correction_id: str, owner_scenario: str,
                     rule_id: str, regression_assertion_id: str,
                     source_revision: str) -> dict[str, Any]:
    """Close only when a rule links to the completed fix and exact assertion."""
    if not isinstance(receipt, dict) or receipt.get("schema") != RECEIPT_SCHEMA:
        raise ContractError("unsupported receipt schema")
    if receipt.get("status") != "fix_completed" or not isinstance(receipt.get("fix_evidence"), dict):
        raise ContractError("a completed source fix is required before rule linkage")
    if receipt.get("correction_id") != correction_id or receipt.get("owner_scenario") != owner_scenario:
        raise ContractError("rule must link the exact correction and owner")
    if receipt["fix_evidence"].get("source_revision") != source_revision:
        raise ContractError("rule source revision must match the completed fix")
    result = dict(receipt)
    result["status"] = "closed"
    result["rule"] = {"rule_id": _id({"v": rule_id}, "v"),
                      "regression_assertion_id": _id({"v": regression_assertion_id}, "v"),
                      "correction_id": correction_id, "source_revision": source_revision}
    return result
