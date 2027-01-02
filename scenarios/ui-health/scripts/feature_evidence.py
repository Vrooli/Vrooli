"""Common evidence checks for UI Health feature decisions and dispositions."""
import hashlib
import json
import re
from pathlib import Path

BUILD_ID = re.compile(r"^sha256:[0-9a-f]{64}$")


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


def required_text(value: object, label: str) -> str:
    if not isinstance(value, str) or not value.strip():
        raise InvalidInput(f"{label} must be a non-empty string")
    return value.strip()


def measured_viewport(identity: dict) -> str:
    viewport = identity.get("viewport")
    if not isinstance(viewport, str) or not re.fullmatch(r"[1-9][0-9]*x[1-9][0-9]*", viewport):
        raise InvalidInput("viewport must name the measured width and height, e.g. 390x844")
    return viewport


def validate_build_pair(before: str, after: str) -> None:
    if not all(isinstance(b, str) and BUILD_ID.fullmatch(b) for b in (before, after)) or before == after:
        raise InvalidInput("finding requires distinct measured before and after builds")


def bind_finding(scenario: str, feature_id: str, before: str, after: str, viewport: str, feature: dict) -> str:
    validate_build_pair(before, after)
    context = json.dumps([feature_identity(feature), interaction_state(feature)], sort_keys=True)
    payload = "\0".join((scenario, feature_id, before, after, viewport, context))
    return "sha256:" + hashlib.sha256(payload.encode()).hexdigest()


def _rows(inventory: dict, label: str = "inventory") -> dict[str, dict]:
    if inventory.get("schema") != "bas-feature-inventory/v1":
        raise InvalidInput(f"{label}.schema must be bas-feature-inventory/v1")
    rows = inventory.get("features")
    if not isinstance(rows, list):
        raise InvalidInput(f"{label}.features must be an array")
    features = {}
    for index, row in enumerate(rows):
        if not isinstance(row, dict):
            raise InvalidInput(f"{label}.features[{index}] must be an object")
        key = required_text(row.get("id"), f"{label}.features[{index}].id")
        if key in features:
            raise InvalidInput(f"{label} repeats feature id {key}")
        features[key] = row
    return features


def subject_key(card_id: str, feature_id: str, version: str) -> str:
    binding = "\0".join((card_id, feature_id, version))
    return "feature-loss:" + hashlib.sha256(binding.encode()).hexdigest()

def feature_identity(row: dict) -> tuple[str, ...]:
    return tuple(required_text(row.get(field), f"feature.{field}") for field in ("kind", "route", "identity"))


def interaction_state(row: dict) -> dict:
    """Keep the interaction path, never captured panel text or content."""
    if "state" not in row:
        return {}
    state = row["state"]
    if not isinstance(state, dict):
        raise InvalidInput("feature state must identify its interaction")
    if "openedBy" in state:
        steps = state["openedBy"]
        if not isinstance(steps, list) or not steps:
            raise InvalidInput("state.openedBy must identify the action path")
        return {"openedBy": [required_text(step, "state.openedBy step") for step in steps]}
    result = {"control": required_text(state.get("control"), "state.control")}
    if "name" in state:
        result["name"] = required_text(state["name"], "state.name")
    return result


class Observations:
    """Index observed route and interaction evidence once per inventory."""

    def __init__(self, inventory: dict, label: str = "inventory"):
        self.rows = _rows(inventory, label)
        self.identities = set()
        self.routes = set()
        self.states = set()
        for row in self.rows.values():
            kind, route, identity = feature_identity(row)
            if (kind, route, identity) in self.identities:
                raise InvalidInput(f"{label} repeats feature identity {identity} at {route}")
            self.identities.add((kind, route, identity))
            if not isinstance(row.get("screenshot"), str) or not row["screenshot"].strip():
                continue
            if kind == "route" and identity == route:
                self.routes.add(route)
            state = interaction_state(row)
            if state:
                self.states.add((route, json.dumps(state, sort_keys=True)))
        self.gaps = set()
        coverage = inventory.get("coverage", {})
        gaps = coverage.get("unobserved", []) if isinstance(coverage, dict) else None
        if not isinstance(gaps, list):
            raise InvalidInput("coverage.unobserved must be a list")
        for gap in gaps:
            if not isinstance(gap, dict):
                raise InvalidInput("invalid unobserved interaction")
            self.gaps.add(required_text(gap.get("route"), "unobserved route"))

    def require_absence_evidence(self, feature: dict):
        identity = feature_identity(feature)
        if identity in self.identities:
            raise InvalidInput("feature identity still observed under another id")
        route = identity[1]
        if route not in self.routes:
            raise InvalidInput(f"missing observed route screenshot for {route}")
        state = interaction_state(feature)
        if state and (route, json.dumps(state, sort_keys=True)) not in self.states:
            raise InvalidInput(f"missing observed interaction state for {route}")
        if route in self.gaps:
            raise InvalidInput(f"unobserved interactions on {route} prevent inferring a loss")
