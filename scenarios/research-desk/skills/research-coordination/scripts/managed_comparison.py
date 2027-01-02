#!/usr/bin/env python3
"""Internal LaunchService helper for managed comparison registration.

This records the cases and a fresh independent bit before launch. It does not
launch work or attest that the source evidence is truthful; that remains with
the Research Desk owner and blind reviewers. It has no standalone CLI entrypoint:
the supported caller is LaunchService after exact research.launch admission.
"""
from __future__ import annotations

from datetime import datetime, timezone
from hashlib import sha256
import fcntl
import json
import os
from pathlib import Path
import re
import secrets
import tempfile
from contextlib import contextmanager

PROTOCOL = Path.home() / ".vrooli/research/topics/research-supervision/work/RS3/PILOT/MANAGED-PROTOCOL.md"
MATCH_FIELDS = ("gate_ids", "gate_commands", "difficulty", "parent", "tool_access",
                "expected_evidence", "model", "runner", "turn_budget", "isolated_workspace")
PLAN_NAME = "MANAGED-PLAN.json"


class Refused(ValueError):
    pass


def canonical_hash(value: object) -> str:
    return sha256(json.dumps(value, sort_keys=True, separators=(",", ":")).encode()).hexdigest()


def pinned_protocol_digest(path: Path | None = None) -> str:
    """Read the repository-retained digest and confirm the protocol bytes."""
    path = path or PROTOCOL
    pin_path = path.with_suffix(path.suffix + ".sha256")
    try:
        pinned = pin_path.read_text(encoding="utf-8").split()[0]
        actual = sha256(path.read_bytes()).hexdigest()
    except (OSError, IndexError) as exc:
        raise Refused(f"cannot read the pinned managed protocol digest: {exc}") from exc
    if not re.fullmatch(r"[0-9a-f]{64}", pinned) or pinned != actual:
        raise Refused("managed protocol does not match its pinned SHA-256 digest")
    return pinned


def load_json(path: Path) -> dict:
    try:
        value = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as exc:
        raise Refused(f"cannot read JSON input {path}: {exc}") from exc
    if not isinstance(value, dict):
        raise Refused(f"{path} must contain a JSON object")
    return value


@contextmanager
def desk_write_lock(path: Path):
    """Share the live Desk's home-write fence; tests pass a private lock path."""
    path.parent.mkdir(parents=True, exist_ok=True)
    with path.open("a") as stream:
        fcntl.flock(stream.fileno(), fcntl.LOCK_EX)
        try:
            yield
        finally:
            fcntl.flock(stream.fileno(), fcntl.LOCK_UN)


def research_file(home: Path, raw: object, label: str) -> tuple[str, bytes]:
    if not isinstance(raw, str) or not raw.strip():
        raise Refused(f"{label} must name an existing research-home file")
    path = Path(raw)
    if path.is_absolute():
        resolved = path.resolve()
    else:
        resolved = (home / path).resolve()
    try:
        rel = resolved.relative_to(home.resolve()).as_posix()
    except ValueError as exc:
        raise Refused(f"{label} must be inside the research home") from exc
    if rel.startswith("cohorts/") and rel.count("/") < 2:
        raise Refused(f"{label} cannot point at a cohort directory")
    try:
        data = resolved.read_bytes()
    except OSError as exc:
        raise Refused(f"{label} does not exist or cannot be read: {rel}") from exc
    if not data.strip():
        raise Refused(f"{label} is empty: {rel}")
    return rel, data


def prepare_case(home: Path, raw: object, pair_id: str) -> dict:
    if not isinstance(raw, dict):
        raise Refused(f"pair {pair_id}: each case must be an object")
    required = ("id", "source", "need_evidence", "gate_ids", "gate_commands", "expected_evidence",
                "difficulty", "parent", "tool_access", "model", "runner", "turn_budget", "isolated_workspace")
    missing = [field for field in required if field not in raw]
    if missing:
        raise Refused(f"pair {pair_id}: case is missing {', '.join(missing)}")
    if raw.get("needed") is not True:
        raise Refused(f"pair {pair_id}: case {raw.get('id')!r} needs explicit needed=true")
    ident = raw["id"]
    if not isinstance(ident, str) or not ident.strip() or ident.lower() in {"todo", "example", "placeholder"}:
        raise Refused(f"pair {pair_id}: case id must be explicit")
    if (not isinstance(raw["gate_ids"], list) or not raw["gate_ids"]
            or not all(isinstance(x, str) and x.strip() for x in raw["gate_ids"])
            or len(set(raw["gate_ids"])) != len(raw["gate_ids"])):
        raise Refused(f"pair {pair_id}: case {ident} must name distinct gates")
    if not isinstance(raw["gate_commands"], list) or len(raw["gate_commands"]) != len(raw["gate_ids"]) or not all(isinstance(x, str) and x.strip() for x in raw["gate_commands"]):
        raise Refused(f"pair {pair_id}: case {ident} needs one explicit command per gate")
    if not isinstance(raw["expected_evidence"], list) or len(raw["expected_evidence"]) != len(raw["gate_ids"]) or not all(isinstance(x, str) and x.strip() for x in raw["expected_evidence"]):
        raise Refused(f"pair {pair_id}: case {ident} needs expected evidence for each gate")
    if not isinstance(raw["turn_budget"], int) or isinstance(raw["turn_budget"], bool) or raw["turn_budget"] < 1:
        raise Refused(f"pair {pair_id}: case {ident} needs a positive turn budget")
    for key in ("difficulty", "parent", "model", "runner", "isolated_workspace"):
        if not isinstance(raw[key], str) or not raw[key].strip():
            raise Refused(f"pair {pair_id}: case {ident} needs explicit {key}")
    if not isinstance(raw["tool_access"], list) or not raw["tool_access"]:
        raise Refused(f"pair {pair_id}: case {ident} needs explicit tool access")
    source, data = research_file(home, raw["source"], f"pair {pair_id} case {ident} input")
    need, need_data = research_file(home, raw["need_evidence"], f"pair {pair_id} case {ident} need evidence")
    return {
        "id": ident,
        "source_path": source,
        "fingerprint": sha256(data).hexdigest(),
        "need_evidence": need,
        "need_evidence_sha256": sha256(need_data).hexdigest(),
        "gate_ids": raw["gate_ids"],
        "gate_commands": raw["gate_commands"],
        "expected_evidence": raw["expected_evidence"],
        "difficulty": raw["difficulty"],
        "parent": raw["parent"],
        "tool_access": raw["tool_access"],
        "model": raw["model"],
        "runner": raw["runner"],
        "turn_budget": raw["turn_budget"],
        "isolated_workspace": raw["isolated_workspace"],
    }


def register(home: Path, commission_id: str, raw: dict, authority: dict, *, now=None,
             bit_source=secrets.randbits, lock_path: Path | None = None,
             instance_lock_held: bool = False) -> dict:
    """Validate and atomically retain a plan after LaunchService admits it."""
    home = home.resolve()
    if instance_lock_held:
        return _register_locked(home, commission_id, raw, authority, now=now, bit_source=bit_source)
    lock_path = lock_path or Path.home() / ".vrooli/state/vrooli/research-desk/instance.lock"
    with desk_write_lock(lock_path):
        return _register_locked(home, commission_id, raw, authority, now=now, bit_source=bit_source)


def _register_locked(home: Path, commission_id: str, raw: dict, authority: dict, *, now, bit_source) -> dict:
    if not isinstance(commission_id, str) or not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]{0,127}", commission_id):
        raise Refused("commission id is invalid")
    cohort = home / "cohorts" / commission_id
    packet_path = cohort / "PACKET.json"
    cohorts_dir = home / "cohorts"
    if (cohorts_dir.is_symlink() or cohort.is_symlink() or packet_path.is_symlink()
            or not cohort.is_dir() or not cohort.resolve().is_relative_to(home)):
        raise Refused("the exact commission folder must be a real directory under the research home")
    packet = load_json(packet_path)
    if packet.get("schema") != "research-desk.packet/v1" or packet.get("commission_id") != commission_id:
        raise Refused("the exact prepared commission packet is missing or incompatible")
    if (cohort / "LAUNCH.json").exists():
        raise Refused("comparison plans can only be registered before launch")
    target = cohort / PLAN_NAME
    if target.exists():
        raise Refused("a managed comparison plan is already locked for this commission")
    if (not isinstance(authority, dict) or authority.get("operation") != "research.launch"
            or authority.get("target") != f"research-desk:commission/{commission_id}"):
        raise Refused("LaunchService must admit research.launch for this exact commission before registration")
    protocol_digest = pinned_protocol_digest()
    if not isinstance(raw, dict):
        raise Refused("comparison registration input must be a JSON object")
    windows = raw.get("windows")
    if not isinstance(windows, list) or len(windows) != 1:
        raise Refused("name exactly one real window; its identity must match this commission id")
    window_id = windows[0]
    if not isinstance(window_id, str) or window_id != commission_id:
        raise Refused("the window identity must be the exact prepared commission id")
    matching, matching_data = research_file(home, raw.get("matching_receipt"), "matching receipt")
    matching_sha256 = sha256(matching_data).hexdigest()
    pairs = raw.get("pairs")
    if not isinstance(pairs, list) or not pairs:
        raise Refused("at least one explicit matched pair is required")
    seen_ids: set[str] = set()
    seen_cases: set[str] = set()
    seen_inputs: set[str] = set()
    seen_fingerprints: set[str] = set()
    prepared_pairs = []
    for row in pairs:
        if not isinstance(row, dict) or not isinstance(row.get("id"), str) or not row["id"].strip():
            raise Refused("each pair needs an explicit id")
        if row["id"] in seen_ids:
            raise Refused(f"duplicate pair id {row['id']}")
        seen_ids.add(row["id"])
        cases_raw = row.get("cases")
        if not isinstance(cases_raw, list) or len(cases_raw) != 2:
            raise Refused(f"pair {row['id']} must contain exactly two cases")
        cases = [prepare_case(home, case, row["id"]) for case in cases_raw]
        if cases[0]["id"] == cases[1]["id"]:
            raise Refused(f"pair {row['id']} case ids must differ")
        if cases[0]["source_path"] == cases[1]["source_path"] or cases[0]["need_evidence"] == cases[1]["need_evidence"]:
            raise Refused(f"pair {row['id']} cases need independent inputs and need evidence")
        for case in cases:
            if (case["id"] in seen_cases or case["source_path"] in seen_inputs
                    or case["fingerprint"] in seen_fingerprints):
                raise Refused(f"case {case['id']} has a reused id, input path, or content fingerprint")
            seen_cases.add(case["id"])
            seen_inputs.add(case["source_path"])
            seen_fingerprints.add(case["fingerprint"])
        for field in MATCH_FIELDS:
            if cases[0][field] != cases[1][field]:
                raise Refused(f"pair {row['id']} has incompatible {field}")
        bit = bit_source(1)
        if bit not in (0, 1):
            raise Refused("random source returned an invalid bit")
        prepared_pairs.append({"id": row["id"], "cases": cases, "random_bit": bit})
    at = (now or (lambda: datetime.now(timezone.utc)))().astimezone(timezone.utc).isoformat()
    pairs_out = []
    for pair in prepared_pairs:
        input_sha = canonical_hash(pair["cases"])
        assignment = {"pair_id": pair["id"], "input_sha256": input_sha,
                      "random_bit": pair["random_bit"], "assigned_at": at}
        pairs_out.append({
            "id": pair["id"], "locked_at": at, "assigned_at": at,
            "random_bit": pair["random_bit"], "matching_receipt": matching,
            "matching_receipt_sha256": matching_sha256,
            "randomization_receipt": f"cohorts/{commission_id}/{PLAN_NAME}",
            "input_sha256": input_sha, "assignment_sha256": canonical_hash(assignment),
            "cases": pair["cases"],
        })
    plan = {"schema": "research-desk.managed-comparison-plan/v1",
            "commission_id": commission_id,
            "packet_sha256": sha256(packet_path.read_bytes()).hexdigest(),
            "protocol_sha256": protocol_digest,
            "registration_authority": authority,
            "registered_at": at, "phases": ["horizon"],
            "windows": [{"id": window_id, "pairs": pairs_out}]}
    plan["registration_sha256"] = canonical_hash(plan)
    data = (json.dumps(plan, sort_keys=True, indent=2) + "\n").encode()
    # Publish only a complete durable file; link is an atomic no-overwrite.
    fd, temp_name = tempfile.mkstemp(prefix=f".{PLAN_NAME}.", dir=cohort)
    try:
        os.fchmod(fd, 0o600)
        with os.fdopen(fd, "wb") as stream:
            stream.write(data)
            stream.flush()
            os.fsync(stream.fileno())
        try:
            os.link(temp_name, target)
        except FileExistsError as exc:
            raise Refused("a managed comparison plan is already locked for this commission") from exc
        dir_fd = os.open(cohort, os.O_RDONLY)
        try:
            os.fsync(dir_fd)
        finally:
            os.close(dir_fd)
    except BaseException:
        raise
    finally:
        Path(temp_name).unlink(missing_ok=True)
    return plan


def verify(home: Path, commission_id: str, *, protocol_path: Path | None = None) -> dict | None:
    """Verify an explicitly registered pilot plan without changing any state.

    None means the commission did not opt into the managed pilot. A returned
    plan has valid pinned protocol, packet, retained case/evidence inputs,
    assignment and registration digests. This proves byte integrity only.
    """
    if not isinstance(commission_id, str) or not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]{0,127}", commission_id):
        raise Refused("commission id is invalid")
    home = home.resolve()
    cohorts = home / "cohorts"
    cohort = cohorts / commission_id
    plan_path = cohort / PLAN_NAME
    if not plan_path.exists() and not plan_path.is_symlink():
        return None
    if cohorts.is_symlink() or cohort.is_symlink() or plan_path.is_symlink():
        raise Refused("managed plan path must not cross a symlink")
    if not cohort.is_dir() or not cohort.resolve().is_relative_to(home):
        raise Refused("the exact commission folder must be a real directory under the research home")
    try:
        if not plan_path.is_file():
            raise Refused("managed plan must be a regular file")
        plan = load_json(plan_path)
    except OSError as exc:
        raise Refused(f"cannot read managed plan: {exc}") from exc
    if plan.get("schema") != "research-desk.managed-comparison-plan/v1" or plan.get("commission_id") != commission_id:
        raise Refused("managed plan is incompatible with the exact commission")

    protocol_path = protocol_path or PROTOCOL
    pinned = pinned_protocol_digest(protocol_path)
    if plan.get("protocol_sha256") != pinned:
        raise Refused("managed plan protocol digest does not match the pinned protocol")

    packet_path = cohort / "PACKET.json"
    if packet_path.is_symlink():
        raise Refused("prepared packet must not be a symlink")
    packet = load_json(packet_path)
    if packet.get("schema") != "research-desk.packet/v1" or packet.get("commission_id") != commission_id:
        raise Refused("the exact prepared commission packet is missing or incompatible")
    if plan.get("packet_sha256") != sha256(packet_path.read_bytes()).hexdigest():
        raise Refused("prepared packet does not match the retained packet SHA-256 digest")

    windows = plan.get("windows")
    if (not isinstance(windows, list) or len(windows) != 1 or not isinstance(windows[0], dict)
            or windows[0].get("id") != commission_id):
        raise Refused("managed plan must retain exactly the registered commission window")
    pairs = windows[0].get("pairs")
    if not isinstance(pairs, list) or not pairs:
        raise Refused("managed plan has no retained pairs")
    for pair in pairs:
        if not isinstance(pair, dict) or not isinstance(pair.get("cases"), list) or len(pair["cases"]) != 2:
            raise Refused("managed plan contains an invalid pair")
        cases = pair["cases"]
        if pair.get("input_sha256") != canonical_hash(cases):
            raise Refused(f"pair {pair.get('id')!r} does not match its retained input SHA-256 digest")
        assignment = {"pair_id": pair.get("id"), "input_sha256": pair["input_sha256"],
                      "random_bit": pair.get("random_bit"), "assigned_at": pair.get("assigned_at")}
        if pair.get("assignment_sha256") != canonical_hash(assignment):
            raise Refused(f"pair {pair.get('id')!r} does not match its retained assignment digest")
        matching, matching_bytes = research_file(home, pair.get("matching_receipt"), "matching receipt")
        if matching != pair.get("matching_receipt") or pair.get("matching_receipt_sha256") != sha256(matching_bytes).hexdigest():
            raise Refused(f"pair {pair.get('id')!r} matching receipt changed after registration")
        if pair.get("random_bit") not in (0, 1):
            raise Refused(f"pair {pair.get('id')!r} has an invalid registered random bit")
        for case in cases:
            if not isinstance(case, dict):
                raise Refused(f"pair {pair.get('id')!r} contains an invalid case")
            source, source_bytes = research_file(home, case.get("source_path"), "case input")
            need, need_bytes = research_file(home, case.get("need_evidence"), "case need evidence")
            if source != case.get("source_path") or case.get("fingerprint") != sha256(source_bytes).hexdigest():
                raise Refused(f"case {case.get('id')!r} input changed after registration")
            if need != case.get("need_evidence") or case.get("need_evidence_sha256") != sha256(need_bytes).hexdigest():
                raise Refused(f"case {case.get('id')!r} need evidence changed after registration")

    unsigned = {key: value for key, value in plan.items() if key != "registration_sha256"}
    if plan.get("registration_sha256") != canonical_hash(unsigned):
        raise Refused("managed plan does not match its retained registration SHA-256 digest")
    return plan


