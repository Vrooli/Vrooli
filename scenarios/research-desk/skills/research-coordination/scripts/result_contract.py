"""Freeze the Research Model result contract carried by one delegated workstream."""

from __future__ import annotations

import hashlib
import json
import re
from pathlib import Path

import model
import landing


SCHEMA = "research-desk.result-contract/v1"
CHILD_RESULT_SCHEMA = "research-desk.child-result-schema/v1"
CHILD_REPORT_SCHEMA = "research-desk.child-result/v2"


def unsupported_dimensions(contract: dict) -> list[str]:
    """Dimensions whose outcome cannot be inferred from automated gate receipts."""
    return [d["id"] for d in contract["required_result"]["dimensions"] if not d.get("evidence_rule")]


def _digest(value: dict) -> str:
    data = json.dumps(value, sort_keys=True, separators=(",", ":"), ensure_ascii=False).encode()
    return hashlib.sha256(data).hexdigest()


def structured_schema_bytes(schema: dict) -> bytes:
    """Match Go encoding/json bytes used by Agent Manager NormalizeSpec."""
    value = json.dumps(schema, sort_keys=True, separators=(",", ":"), ensure_ascii=False)
    for char, escaped in (("&", r"\u0026"), ("<", r"\u003c"), (">", r"\u003e"),
                          ("\u2028", r"\u2028"), ("\u2029", r"\u2029")):
        value = value.replace(char, escaped)
    return value.encode("utf-8")


def validate(snapshot: object) -> list[str]:
    """Check the retained contract's content hashes and required unknown markers."""
    if not isinstance(snapshot, dict) or snapshot.get("schema") != SCHEMA:
        return ["result contract schema is missing or unsupported"]
    errors = []
    source_model = snapshot.get("source_model")
    if (not isinstance(source_model, dict) or not isinstance(source_model.get("path"), str)
            or not source_model["path"] or not isinstance(source_model.get("sha256"), str)
            or not re.fullmatch(r"[0-9a-f]{64}", source_model["sha256"])):
        errors.append("result contract does not bind its source model")
    if not isinstance(snapshot.get("required_result"), dict) or snapshot["required_result"].get("state") not in ("known", "unknown"):
        errors.append("result contract required_result must be known or unknown")
    if not isinstance(snapshot.get("quality_gates"), dict) or snapshot["quality_gates"].get("state") not in ("known", "unknown"):
        errors.append("result contract quality_gates must be known or unknown")
    if not isinstance(snapshot.get("needed_by"), dict) or snapshot["needed_by"].get("state") not in ("known", "unknown"):
        errors.append("result contract needed_by must be known or unknown")
    required = snapshot.get("required_result")
    if isinstance(required, dict):
        dimensions = required.get("dimensions")
        if not isinstance(dimensions, list):
            errors.append("result contract required_result dimensions must be a list")
            dimensions = []
        seen_dimensions = set()
        for row in dimensions:
            if not isinstance(row, dict):
                errors.append("result contract required_result dimension rows must be objects")
                continue
            ident = row.get("id")
            if not isinstance(ident, str) or not ident or not isinstance(row.get("target"), str) or not row["target"].strip():
                errors.append("result contract required_result dimension needs an id and target")
                continue
            if ident in seen_dimensions:
                errors.append(f"result contract repeats required-result dimension {ident}")
            seen_dimensions.add(ident)
            if "evidence_rule" not in row:
                continue
            rule = row["evidence_rule"]
            if not isinstance(rule, dict) or set(rule) != {"schema", "owner", "version", "topic", "workstream", "role",
                                                           "path", "verifier_path", "verifier_sha256", "rule_sha256"}:
                errors.append(f"dimension {ident}: evidence owner rule must use the exact supported fields")
                continue
            if (not isinstance(rule, dict) or rule.get("schema") != landing.DIMENSION_OWNER_SCHEMA
                    or rule.get("owner") != landing.DIMENSION_OWNER or rule.get("version") != "v1"
                    or rule.get("topic") != snapshot.get("topic") or rule.get("workstream") != snapshot.get("workstream")
                    or not isinstance(rule.get("role"), str) or not rule["role"]
                    or not isinstance(rule.get("path"), str) or not rule["path"]
                    or not isinstance(rule.get("verifier_path"), str) or not rule["verifier_path"]
                    or any(not isinstance(rule.get(key), str) or not re.fullmatch(r"[0-9a-f]{64}", rule[key])
                           for key in ("verifier_sha256", "rule_sha256"))):
                errors.append(f"dimension {ident}: evidence owner rule is malformed or out of scope")
                continue
            safe_segment = re.compile(r"[A-Za-z0-9][A-Za-z0-9._-]{0,127}")
            relative = rule["path"]
            if (not all(safe_segment.fullmatch(rule[key]) for key in ("topic", "workstream", "role"))
                    or rule["verifier_path"] != f"topics/{rule['topic']}/work/{rule['workstream']}/verify_landing.py"
                    or relative.startswith("/") or "\\" in relative or "\x00" in relative
                    or any(part in ("", ".", "..") for part in relative.split("/"))):
                errors.append(f"dimension {ident}: evidence owner paths are not canonical")
    refs = snapshot.get("evidence_refs")
    if not isinstance(refs, list):
        errors.append("result contract evidence_refs must be a list")
    elif any(not isinstance(ref, dict) or not all(isinstance(ref.get(k), str) and ref[k]
                                                   for k in ("kind", "ref", "sha256")) for ref in refs):
        errors.append("result contract evidence refs need exact kind, ref and SHA-256")
    revision = snapshot.get("revision_sha256")
    content_hash = snapshot.get("snapshot_sha256")
    if isinstance(revision, str) and revision != _digest(_revision_content(snapshot)):
        errors.append("result contract revision SHA-256 does not match its content")
    if isinstance(content_hash, str) and content_hash != _digest(_snapshot_content(snapshot)):
        errors.append("result contract snapshot SHA-256 does not match its content")
    if (not isinstance(revision, str) or not re.fullmatch(r"[0-9a-f]{64}", revision)
            or not isinstance(content_hash, str) or not re.fullmatch(r"[0-9a-f]{64}", content_hash)):
        errors.append("result contract hashes are missing")
    child_schema = snapshot.get("child_result_schema")
    # Previously retained packets stay readable, but their reports have no
    # schema binding and therefore cannot be accepted as managed child results.
    if "child_result_schema" in snapshot and child_schema is None:
        errors.append("child result schema declaration must not be null")
    elif child_schema is not None:
        expected_path = f"result-schemas/{snapshot.get('topic')}--{snapshot.get('workstream')}.schema.json"
        if (not isinstance(child_schema, dict) or child_schema.get("schema") != CHILD_RESULT_SCHEMA
                or child_schema.get("path") != expected_path
                or not isinstance(child_schema.get("json_schema"), dict)):
            errors.append("child result schema declaration is missing, unsupported or has an unsafe path")
        else:
            try:
                expected_schema = child_result_schema(snapshot, expected_path)
            except (KeyError, TypeError, ValueError):
                errors.append("child result schema cannot be derived from the frozen contract")
            else:
                if child_schema != expected_schema:
                    errors.append("child result schema does not match its frozen contract or canonical digest")
    return errors


def _revision_content(snapshot: dict) -> dict:
    return {key: snapshot[key] for key in ("schema", "topic", "workstream", "source_model",
                                           "required_result", "quality_gates", "needed_by")}


def matches_source(data: bytes, digest: str) -> bool:
    """A commission may register new reference corpora as part of its work.

    For v1 contracts prove the old bytes by replaying append-only registration
    backwards. Never drop existing entries or normalize an arbitrary edit.
    """
    if hashlib.sha256(data).hexdigest() == digest:
        return True
    try:
        source = json.loads(data)
    except (ValueError, UnicodeError):
        return False
    refs = source.get("references") if isinstance(source, dict) else None
    corpora = refs.get("corpora") if isinstance(refs, dict) else None
    if not isinstance(corpora, list) or not corpora:
        return False
    ids = [row.get("id") for row in corpora if isinstance(row, dict)]
    if (len(ids) != len(corpora) or not all(isinstance(i, str) and i for i in ids)
            or len(set(ids)) != len(ids)):
        return False

    def encoded():
        return (json.dumps(source, indent=2, ensure_ascii=False) + "\n").encode()

    if encoded() != data:
        return False
    while corpora:
        corpora.pop()
        if hashlib.sha256(encoded()).hexdigest() == digest:
            return True
    return False


def same_assignment(frozen: dict, current: dict, *, home: Path | None = None) -> bool:
    """Compare validated v1 contracts without rebinding the original snapshot.

    v1 includes observation payloads in its revision. A new gate reading
    changes that hash, even though the parent set exactly the same task.
    Keep the original revision on the wire and compare every defining field.
    """
    def assignment(contract):
        content = _revision_content(contract)
        gates = content["quality_gates"]
        checks = []
        for check in gates["checks"]:
            observations = [{k: v for k, v in row.items() if k not in ("state", "at", "evidence")}
                            for row in check["observations"]]
            checks.append({**check, "observations": observations})
        return _digest({**content, "quality_gates": {**gates, "checks": checks}})

    if frozen["revision_sha256"] == current["revision_sha256"]:
        return True
    try:
        original, observed = frozen["source_model"], current["source_model"]
        if original != observed:
            if home is None or original["path"] != observed["path"]:
                return False
            path = home / "topics" / current["topic"] / "model" / "MODEL.json"
            if path.resolve() != path or str(path.relative_to(home)) != observed["path"]:
                return False
            data = path.read_bytes()
            if hashlib.sha256(data).hexdigest() != observed["sha256"] or not matches_source(data, original["sha256"]):
                return False
            current = {**current, "source_model": original}
        return assignment(frozen) == assignment(current)
    except (AttributeError, KeyError, TypeError):
        return False


def _snapshot_content(snapshot: dict) -> dict:
    return {key: value for key, value in snapshot.items() if key != "snapshot_sha256"}


def child_result_schema(contract: dict, schema_path: str) -> dict:
    """Build the deterministic structured-result schema for a frozen workstream."""
    dimensions = contract["required_result"]["dimensions"]
    dimension_ids = sorted({row["id"] for row in dimensions})
    if contract["required_result"]["state"] == "known" and len(dimension_ids) > 32:
        raise ValueError("known required-result contract exceeds the child-result dimension limit of 32")
    artifact_ref = {"type": "string", "pattern": r"^agent-manager-artifact:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$"}
    digest = {"type": "string", "pattern": r"^[0-9a-f]{64}$"}
    pair = {"type": "object", "properties": {
        "check_id": {"type": "string", "minLength": 1, "maxLength": 1024},
        "target": {"type": "string", "minLength": 1, "maxLength": 1024},
    }, "required": ["check_id", "target"], "additionalProperties": False}
    artifact = {"type": "object", "properties": {"ref": artifact_ref, "sha256": digest},
                "required": ["ref", "sha256"], "additionalProperties": False}
    dimension_artifact = {"type": "object", "properties": {
        "dimension_id": {"type": "string", "minLength": 1, "maxLength": 1024}, "ref": artifact_ref, "sha256": digest,
    }, "required": ["dimension_id", "ref", "sha256"], "additionalProperties": False}
    gate_receipt = {"type": "object", "properties": {
        "check_id": {"type": "string", "minLength": 1, "maxLength": 1024},
        "target": {"type": "string", "minLength": 1, "maxLength": 1024},
        "ref": {"type": "string", "minLength": 1, "maxLength": 1024}, "sha256": digest,
    }, "required": ["check_id", "target", "ref", "sha256"], "additionalProperties": False}
    schema = {
        "type": "object",
        "properties": {
            "schema": {"const": CHILD_REPORT_SCHEMA},
            "contract_revision_sha256": {"const": contract["revision_sha256"]},
            "workstream": {"const": contract["workstream"]},
            "partition": {"type": "array", "items": pair,
                          "minItems": 1 if contract["quality_gates"]["state"] == "known" else 0, "maxItems": 32},
            "dimension_artifacts": {"type": "array", "items": dimension_artifact,
                                    "minItems": len(dimension_ids) if contract["required_result"]["state"] == "known" else 0,
                                    "maxItems": 32},
            "artifacts": {"type": "array", "items": artifact, "minItems": 1, "maxItems": 64},
            "gate_receipts": {"type": "array", "items": gate_receipt, "maxItems": 32},
        },
        "required": ["schema", "contract_revision_sha256", "workstream", "partition",
                     "dimension_artifacts", "artifacts", "gate_receipts"],
        "additionalProperties": False,
    }
    canonical = structured_schema_bytes(schema)
    return {"schema": CHILD_RESULT_SCHEMA, "path": schema_path,
            "sha256": hashlib.sha256(canonical).hexdigest(), "json_schema": schema}


def dimension_role(topic: str, workstream: dict, definition: dict) -> str | None:
    """Resolve only this assignment's role. A shared target never lends a sibling its evidence."""
    ident = definition["id"]
    role = workstream.get("dimension_roles", {}).get(ident)
    selector = definition.get("evidence_owner")
    if selector is None:
        return role
    if role is not None:
        raise ValueError(f"dimension {ident} has two evidence bindings")
    if (selector.get("owner") != landing.DIMENSION_OWNER or selector.get("version") != "v1"
            or selector.get("topic") != topic or selector.get("workstream") != workstream["id"]):
        raise ValueError(f"dimension {ident}: evidence owner selector does not match this workstream")
    return selector["role"]


def snapshot(topic, status_row: dict, workstream: dict) -> dict:
    """Capture exact model result, gates, needed-by and current receipt refs; absent facts stay unknown."""
    definitions = {item["id"]: item for item in topic.model.get("dimensions", [])}
    dimension_ids = workstream.get("dimensions", [])
    dimensions = []
    for ident in dimension_ids:
        definition = definitions.get(ident)
        if definition is None:
            continue
        dimension = {"id": ident, "target": definition["target"]}
        role = dimension_role(topic.name, workstream, definition)
        if role is not None:
            dimension["evidence_rule"] = landing.resolve_dimension_binding(topic.home, topic.name, workstream["id"], role)
        dimensions.append(dimension)
    result_known = bool(dimension_ids) and len(dimensions) == len(dimension_ids) \
        and all(isinstance(row["target"], str) and row["target"].strip() for row in dimensions)

    checks = {row["id"]: row for row in topic.model.get("checks", [])
              if row.get("workstream") == workstream["id"]}
    cells = {(row["check"], row["target"]): row
             for row in (status_row.get("progress") or {}).get("cells", [])}
    gates, refs = [], []
    check_ids = (workstream.get("finish") or {}).get("checks", [])
    gates_known = bool(check_ids)
    for ident in check_ids:
        check = checks.get(ident)
        if check is None:
            gates_known = False
            gates.append({"id": ident, "state": "unknown", "targets": [], "method": {"kind": "unknown"},
                          "observations": []})
            continue
        targets = list(check.get("targets", []))
        if check.get("command"):
            method = {"kind": "command", "command": check["command"]}
        elif check.get("results"):
            method = {"kind": "results", "rule": check["results"]}
        else:
            method = {"kind": "manual"}
        observations = []
        if not targets or method["kind"] == "manual":
            gates_known = False
        for target in targets:
            cell = cells.get((ident, target))
            observation = {"target": target, "state": cell.get("state", "unknown") if cell else "unknown",
                           "at": cell.get("at") if cell else None,
                           "evidence": cell.get("source") if cell else None}
            observations.append(observation)
            source = observation["evidence"]
            if source and isinstance(source.get("ref"), str) and source.get("sha256"):
                refs.append({"kind": source.get("kind", "unknown"), "ref": source["ref"],
                             "sha256": source["sha256"]})
        gates.append({"id": ident, "name": check["name"], "state": "known" if method["kind"] != "manual" else "unknown",
                      "targets": targets, "method": method, "observations": observations})

    needed_value = status_row.get("pace", {}).get("needed_by")
    budget_path = topic.dir / "BUDGET.json"
    budget_source = None
    budget_state = "unknown"
    budget_refs = []
    stale = model.budget_stale(topic.budget, model.dt.datetime.now(model.dt.timezone.utc))
    if budget_path.is_file():
        budget_source = {"path": str(budget_path.relative_to(topic.home)),
                         "sha256": hashlib.sha256(budget_path.read_bytes()).hexdigest()}
    serves = {row["ref"] for row in workstream.get("serves", [])}
    if needed_value is not None and topic.budget is not None and stale is False and budget_source:
        budget_refs = [{"ref": row["ref"], "date": row["date"], "from": row["from"]}
                       for row in topic.budget.get("needed_by", [])
                       if row["ref"] in serves and row["date"] == needed_value]
        budget_state = "known" if budget_refs else "unknown"
    refs = sorted({(ref["kind"], ref["ref"], ref["sha256"]): ref for ref in refs}.values(),
                  key=lambda ref: (ref["kind"], ref["ref"], ref["sha256"]))
    base = {
        "schema": SCHEMA,
        "topic": topic.name,
        "workstream": workstream["id"],
        "source_model": {"path": str((topic.dir / "MODEL.json").relative_to(topic.home)),
                         "sha256": hashlib.sha256(topic.model_bytes).hexdigest()},
        "required_result": {"state": "known" if result_known else "unknown", "dimensions": dimensions},
        "quality_gates": {"state": "known" if gates_known else "unknown", "checks": gates},
        "needed_by": {"state": budget_state, "value": needed_value if budget_state == "known" else None,
                      "source": budget_source, "references": budget_refs},
        "evidence_refs": refs,
    }
    contract = {**base, "revision_sha256": _digest(_revision_content(base))}
    contract["child_result_schema"] = child_result_schema(
        contract, f"result-schemas/{topic.name}--{workstream['id']}.schema.json")
    contract["snapshot_sha256"] = _digest(contract)
    return contract

