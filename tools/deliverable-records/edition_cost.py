"""Private, exact-edition snapshots of Agent Manager's own run accounting."""

import base64
import binascii
import hashlib
import json
import os
from pathlib import Path
import subprocess
import stat
from uuid import UUID


SCHEMA_FILE = Path(__file__).with_name("edition-cost-result.schema.json")
RESULT_SCHEMA = "sha256:" + hashlib.sha256(json.dumps(
    json.loads(SCHEMA_FILE.read_text()), separators=(",", ":"), sort_keys=True
).encode()).hexdigest()


def _get(field, record):
    aliases = field.split("_")
    camel = aliases[0] + "".join(word.capitalize() for word in aliases[1:])
    if field != camel and field in record and camel in record:
        raise ValueError("duplicate Agent Manager field")
    return record.get(field, record.get(camel))


def _owner_read(action, run_id):
    try:
        result = subprocess.run(
            ["agent-manager", "run", action, run_id, "--json"],
            capture_output=True, check=True, timeout=12,
        )
    except (OSError, subprocess.SubprocessError):
        raise ValueError(f"Agent Manager {action} unavailable or refused") from None
    if len(result.stdout) > 4 << 20:
        raise ValueError(f"Agent Manager {action} response exceeds the read limit")
    try:
        record = json.loads(result.stdout, object_pairs_hook=_unique)
    except (ValueError, UnicodeError):
        raise ValueError(f"Agent Manager {action} returned invalid JSON") from None
    if not isinstance(record, dict):
        raise ValueError(f"Agent Manager {action} returned an invalid object")
    return record


def _unique(pairs):
    output = dict(pairs)
    if len(output) != len(pairs):
        raise ValueError("duplicate JSON field")
    return output


def _run_id(value):
    try:
        if str(UUID(value)) == value:
            return value
    except (ValueError, TypeError, AttributeError):
        pass
    raise ValueError("each contributor must be an exact Agent Manager run UUID")


def _join(run_id, expected):
    run = _owner_read("get", run_id).get("run")
    if not isinstance(run, dict) or run.get("id") != run_id:
        raise ValueError("Agent Manager returned a different contributor")
    result = run.get("result")
    if not isinstance(result, dict):
        raise ValueError("contributor lacks a final owner result")
    selection, evidence = result.get("selection"), result.get("structured")
    if not isinstance(selection, dict) or not isinstance(evidence, dict):
        raise ValueError("contributor lacks selected structured evidence")
    candidate = _get("selected_candidate_id", selection)
    if (run.get("status") != "RUN_STATUS_COMPLETE" or not _get("ended_at", run)
            or _get("execution_mode", run) not in {"EXECUTION_MODE_CODEC_PIPE", "EXECUTION_MODE_INTERACTIVE"}
            or result.get("success") is not True
            or selection.get("status") != "FINAL_OUTPUT_SELECTION_STATUS_SELECTED"
            or not candidate or candidate != _get("source_candidate_id", evidence)
            or evidence.get("status") != "STRUCTURED_RESULT_STATUS_SUCCESS"
            or evidence.get("method") not in {"whole_document", "json_fence"}
            or _get("schema_digest", evidence) != RESULT_SCHEMA):
        raise ValueError("contributor lacks a completed selected result on the edition-cost schema")
    try:
        body = base64.b64decode(evidence.get("value"), validate=True)
        value = json.loads(body, object_pairs_hook=_unique)
    except (TypeError, ValueError, UnicodeError, binascii.Error):
        raise ValueError("contributor result bytes are invalid") from None
    if value != expected:
        raise ValueError("contributor result does not match the exact edition, route and role")
    return {
        "result_sha256": hashlib.sha256(body).hexdigest(),
        "run_ended_at": _get("ended_at", run),
        "selected_candidate": candidate,
    }


def _number(record, field, *, default):
    value = _get(field, record)
    # Native protobuf JSON omits scalar zero values. Only interpret a missing
    # usage number as zero behind the corresponding completeness bit.
    if value is None:
        return default
    if type(value) is int and 0 <= value < 2**63:
        return value
    if isinstance(value, str) and value.isascii() and value.isdecimal() and len(value) <= 19 and int(value) < 2**63:
        return int(value)
    raise ValueError(f"Agent Manager accounting omitted valid {field}")


def _cost(run_id):
    # Unavailable reads refuse an observation, since they may be permission
    # failures. A successful owner response can explicitly report unknowns.
    account = _owner_read("accounting", run_id)
    if _get("run_id", account) != run_id or account.get("terminal") is not True:
        raise ValueError("accounting is not for the terminal contributor")
    tokens = _get("tokens_known", account) is True
    charge = _get("charge_measured", account) is True
    return {
        "source": "agent-manager.run.accounting",
        "wall_seconds": _number(account, "wall_seconds", default=None),
        "tokens": _number(account, "tokens", default=0) if tokens else None,
        "non_cache_tokens": _number(account, "non_cache_tokens", default=0) if tokens else None,
        "charge_micro_usd": _number(account, "charge_micro_usd", default=0) if charge else None,
        "premium_calls": None,
        "premium_quota": None,
        "operator_minutes": None,
    }


def _verified_manifest(records, owner, target):
    raw, digest = records._read_with_digest(target / "manifest.json")
    manifest = records._manifest(raw, owner, verify=False)
    records._check_location(target / "manifest.json", manifest)
    records._manifest(records._located(raw, records._relocations(target, manifest, [])), owner)
    return manifest, digest


def observe(records, owner, request):
    records._fields(request, (
        "deliverable_id", "version", "manifest_sha256", "artifact_sha256",
        "review_sha256", "experiment", "route", "observation_id", "maker_run_id", "reviewer_run_id",
    ))
    fields = {key: records._token(request[key], key)
              for key in ("deliverable_id", "version", "experiment", "route", "observation_id")}
    owner = records._directory(owner)
    target = records._version_dir(owner, fields)
    manifest, digest = _verified_manifest(records, owner, target)
    if (request["manifest_sha256"] != digest or request["artifact_sha256"] != manifest["sha256"]
            or request["review_sha256"] not in {part["sha256"] for part in manifest.get("parts", [])
                                                if part["role"] == "independent-critic"}):
        raise ValueError("edition or independent critic evidence differs from the registered bytes")
    run_ids = {role: _run_id(request[role + "_run_id"]) for role in ("maker", "reviewer")}
    if run_ids["maker"] == run_ids["reviewer"]:
        raise ValueError("maker and reviewer must be different runs")
    expected = {key: value for key, value in fields.items() if key != "observation_id"}
    expected.update(artifact_sha256=manifest["sha256"], scope="edition-increment")
    bindings = {}
    accepted = {}
    for role, run_id in run_ids.items():
        binding = dict(expected, role=role)
        if role == "reviewer":
            binding["review_sha256"] = request["review_sha256"]
        bindings[role] = binding
        accepted[role] = _join(run_id, binding)
    contributors = {}
    for role, run_id in run_ids.items():
        cost = _cost(run_id)
        after = _join(run_id, bindings[role])
        if after != accepted[role]:
            raise ValueError("contributor changed during the accounting read")
        contributors[role] = {"run_id": run_id, "accounting": cost, **after}
    _, verified_digest = _verified_manifest(records, owner, target)
    if verified_digest != digest:
        raise ValueError("edition changed during the accounting read")
    status = "observed" if all(
        row["accounting"]["tokens"] is not None and row["accounting"]["charge_micro_usd"] is not None
        for row in contributors.values()
    ) else "partial"
    private = target / "private-cost"
    output = private / (fields["observation_id"] + ".json")
    receipt = {
        **fields, "schema_version": 1, "state": status, "manifest_sha256": digest,
        "artifact_sha256": manifest["sha256"], "review_sha256": request["review_sha256"],
        "contributors": contributors, "result_schema": RESULT_SCHEMA,
        "observed_at": records._now(),
    }
    records._mkdirs(target, "private-cost", mode=0o700)
    directory = private.lstat()
    if not stat.S_ISDIR(directory.st_mode) or directory.st_uid != os.geteuid() or directory.st_mode & 0o077:
        raise ValueError("cost observations require an owner-only directory")
    if not records._append(output, receipt):
        prior = records._read(output)
        receipt["observed_at"] = prior.get("observed_at")
        if receipt != prior:
            raise ValueError("cost observation already exists with different evidence; use a new observation ID")
    return {key: receipt[key] for key in (*fields, "state", "artifact_sha256")}
