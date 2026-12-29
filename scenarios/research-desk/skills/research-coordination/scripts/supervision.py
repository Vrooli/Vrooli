#!/usr/bin/env python3
"""Record and query management decisions in the acting manager's home (R4, R5)."""

from __future__ import annotations

import argparse
from collections import defaultdict
from contextlib import contextmanager
from datetime import datetime, timedelta, timezone
import fcntl
import hashlib
import json
import math
import os
from pathlib import Path
import re
import shutil
import shlex
import stat
import subprocess
import sys
import tempfile
import uuid
from uuid import UUID, uuid4

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).resolve().parent))
from managed_run_tree import verified_run_tree
from supervision_policy import MODES, assess, authorize_dwell
import model_checks
import model_verify
import result_contract as result_contracts

model = model_checks.model


HISTORY = "supervision.jsonl"
IDENTIFIER = re.compile(r"[A-Za-z0-9][A-Za-z0-9_.:/-]{0,254}")
INCIDENT_OWNER = re.compile(r"scenario:[a-z0-9][a-z0-9-]*")


def now() -> datetime:
    return datetime.now(timezone.utc)


def parse_time(value: str) -> datetime:
    if not isinstance(value, str):
        raise ValueError(f"invalid timestamp: {value!r}")
    try:
        parsed = datetime.fromisoformat(value)
    except ValueError as exc:
        raise ValueError(f"invalid timestamp: {value}") from exc
    if parsed.tzinfo is None:
        raise ValueError(f"timestamp needs an explicit offset: {value}")
    return parsed.astimezone(timezone.utc)


def identifier(value: str) -> str:
    if not IDENTIFIER.fullmatch(value):
        raise ValueError(f"invalid identifier: {value!r}")
    return value


def canonical_uuid(value: str) -> str:
    """Accept only Agent Manager's canonical lowercase UUID spelling."""
    try:
        parsed = UUID(value)
    except (AttributeError, TypeError, ValueError) as exc:
        raise argparse.ArgumentTypeError("must be a canonical Agent Manager UUID") from exc
    if str(parsed) != value:
        raise argparse.ArgumentTypeError("must be a canonical Agent Manager UUID")
    return value


def nonempty(value: str) -> str:
    if not value.strip():
        raise ValueError("required text is empty")
    return value.strip()


def measurements(values: dict) -> dict:
    for key, value in values.items():
        if value is not None and (not math.isfinite(value) or value < 0):
            raise ValueError(f"{key} must be finite and nonnegative")
    return values


def home_path(value: Path) -> Path:
    home = value.expanduser().resolve()
    if not home.is_dir():
        raise ValueError(f"manager home does not exist: {home}")
    return home


def commission_context_path(value: Path, configured_research_home: Path) -> Path:
    """Bind --home to one canonical commission directly beneath configured ResearchDir."""
    research_root = configured_research_home.expanduser().resolve()
    candidate = value.expanduser().absolute()
    if candidate.parent.name != "cohorts":
        # Historical uncommissioned ledgers keep their established caller-selected home.
        # They cannot be used to attribute an authenticated managed actor.
        if os.environ.get("VROOLI_AGENT_IDENTITY_TOKEN", "").strip():
            raise ValueError("authenticated managed actors require an exact commission context")
        return home_path(candidate)
    if candidate.parent.name != "cohorts" or candidate.parent.parent.resolve() != research_root:
        raise ValueError("--home must be a commission directly beneath the configured Research Desk root")
    if candidate.parent.is_symlink() or candidate.is_symlink() or candidate.resolve() != candidate:
        raise ValueError("commission context cannot use symlink paths")
    if not candidate.is_dir():
        raise ValueError(f"commission context does not exist: {candidate}")
    return candidate


def actor_history_home(research_home: Path, verified_run_id: str, *, create: bool = True) -> Path:
    """Resolve the one Research Desk history directory for a verified Agent Manager UUID."""
    run_id = canonical_uuid(verified_run_id)
    root = research_home.expanduser().resolve()
    actors = root / "actors"
    target = actors / run_id
    # Do not let a pre-created symlink redirect either the actor namespace or a run ledger.
    if actors.is_symlink() or target.is_symlink():
        raise ValueError("actor history home cannot be a symlink")
    if actors.exists() and (not actors.is_dir() or actors.resolve() != actors):
        raise ValueError("actor history namespace is not canonical")
    if target.exists() and (not target.is_dir() or target.resolve() != target):
        raise ValueError("actor history home is not canonical")
    if create:
        actors.mkdir(parents=True, exist_ok=True)
        target.mkdir(exist_ok=True)
    if actors.resolve() != actors or target.resolve() != target:
        raise ValueError("actor history home escaped the configured Research Desk root")
    validate_history_files(target)
    return target


def validate_history_files(home: Path) -> None:
    """Do not follow symlinks or accept directories in either ledger file slot."""
    for path in (home / HISTORY, home / f".{HISTORY}.lock"):
        try:
            mode = path.lstat().st_mode
        except FileNotFoundError:
            continue
        if not stat.S_ISREG(mode):
            raise ValueError(f"supervision history path is not a regular file: {path}")


def verify_nested_actor_membership(root_run_id: str, actor_run_id: str) -> None:
    """Require one exact descendant, excluding the commission manager itself."""
    nodes = verified_run_tree(root_run_id)
    if actor_run_id == root_run_id or actor_run_id not in nodes:
        raise ValueError("Agent Manager run tree does not prove unique nested actor membership")


def history_home_for_actor(
    commission_home: Path, configured_research_home: Path, actor_run_id: str | None,
) -> tuple[Path, str]:
    """Route managed root and nested runs to their canonical per-run actor ledger."""
    binding = runtime_binding(commission_home)
    if actor_run_id is None:
        return commission_home, "commission_root" if binding.get("state") in (
            "exact_managed_run", "exact_native_thread",
        ) else "unknown"
    if binding.get("state") != "exact_managed_run":
        raise ValueError("managed actor history requires an exact managed commission launch root")
    root_run_id = binding.get("managed_run_id")
    try:
        root_run_id = canonical_uuid(root_run_id)
    except (argparse.ArgumentTypeError, TypeError):
        raise ValueError("commission LAUNCH.json has no canonical managed root UUID") from None
    if actor_run_id == root_run_id:
        return actor_history_home(configured_research_home, actor_run_id), "managed_run"
    verify_nested_actor_membership(root_run_id, actor_run_id)
    return actor_history_home(configured_research_home, actor_run_id), "managed_run"


def ledger_actor(home: Path, requested: str | None) -> str | None:
    """An attached console identity proves the native root, not a managed child."""
    actor = verified_actor_run_id(requested)
    binding = runtime_binding(home)
    if actor is None or binding["state"] != "exact_native_thread":
        return actor
    session = binding["web_console_session_id"]
    thread = binding["thread_id"]
    if os.environ.get("CODEX_THREAD_ID") != thread:
        raise ValueError("active thread differs from the native commission launch")
    try:
        result = subprocess.run(["agent-manager", "run", "get", actor, "--json"],
                                text=True, capture_output=True, check=True, timeout=15)
        run = json.loads(result.stdout)["run"]
        if (run["id"] != actor or run["execution_mode"] != "EXECUTION_MODE_ATTACHED"
                or run["web_console_session_id"] != session):
            raise ValueError("attached actor differs from the native commission session")
        result = subprocess.run(["web-console", "session", "native-thread-state", session,
                                 "--threads", thread, "--json"],
                                text=True, capture_output=True, check=True, timeout=15)
        threads = json.loads(result.stdout)["threads"]
        if len(threads) != 1 or threads[0]["thread_id"] != thread:
            raise ValueError("Web Console did not confirm the native launch thread")
    except (OSError, subprocess.SubprocessError, json.JSONDecodeError, KeyError, TypeError, IndexError) as exc:
        raise ValueError("cannot verify attached native commission identity") from exc
    # Native episodes are keyed by session and thread across attached run changes.
    return None


def operation_history_home(
    commission_home: Path, args: argparse.Namespace, *, require_managed_identity: bool = True,
) -> Path:
    """Select the same ledger for authenticated record, query, review, and close operations."""
    actor_run_id = ledger_actor(commission_home, None)
    if runtime_binding(commission_home).get("state") == "exact_managed_run" and actor_run_id is None:
        if require_managed_identity:
            raise ValueError("managed commission supervision operation requires a verified Agent Manager actor identity")
        return commission_home
    configured_root = model.research_home(getattr(args, "goal_home", None))
    return history_home_for_actor(commission_home, configured_root, actor_run_id)[0]


def runtime_binding(home: Path) -> dict:
    """Bind a supervision receipt to retained commission and launch identity."""
    if home.parent.name != "cohorts":
        return {"state": "unknown", "reason": "manager_home_not_commission"}
    commission_id = home.name
    packet_path, launch_path = home / "PACKET.json", home / "LAUNCH.json"
    if packet_path.is_symlink() or launch_path.is_symlink():
        raise ValueError("commission packet and launch must not be symlinks")
    if not packet_path.is_file():
        return {"state": "unknown", "commission_id": commission_id, "reason": "packet_missing"}
    try:
        packet = json.loads(packet_path.read_text(encoding="utf-8"))
    except (OSError, UnicodeError, json.JSONDecodeError) as exc:
        raise ValueError(f"cannot read commission PACKET.json: {exc}") from exc
    if not isinstance(packet, dict) or (packet.get("schema"), packet.get("commission_id")) != (
        "research-desk.packet/v1", commission_id,
    ):
        raise ValueError("commission PACKET.json identity does not match its home")
    binding = {"commission_id": commission_id, "packet": str(packet_path)}
    if not launch_path.is_file():
        binding.update(state="unknown", reason="launch_missing")
        return binding
    try:
        launch = json.loads(launch_path.read_text(encoding="utf-8"))
    except (OSError, UnicodeError, json.JSONDecodeError) as exc:
        raise ValueError(f"cannot read commission LAUNCH.json: {exc}") from exc
    if not isinstance(launch, dict) or (launch.get("schema"), launch.get("commission_id")) != (
        "research-desk.launch/v1", commission_id,
    ):
        raise ValueError("commission LAUNCH.json identity does not match its home")
    managed_run_id = launch.get("managed_run_id")
    session_id, thread_id = launch.get("web_console_session_id"), launch.get("thread_id")
    binding["launch"] = str(launch_path)
    if managed_run_id not in (None, "") and (not isinstance(managed_run_id, str) or not managed_run_id.strip()):
        raise ValueError("commission has an invalid managed root UUID")
    if managed_run_id:
        binding.update(state="exact_managed_run", managed_run_id=managed_run_id)
    elif isinstance(session_id, str) and session_id.strip() and isinstance(thread_id, str) and thread_id.strip():
        binding.update(state="exact_native_thread", web_console_session_id=session_id, thread_id=thread_id)
    else:
        binding.update(state="unknown", reason="launch_selector_missing")
    return binding


def supervisor_actor_scope(actor_kind: str | None, actor_run_id: str | None, binding: dict | None) -> str | None:
    """Return a stable exact actor key for cumulative dwell; labels never identify an actor."""
    if actor_kind == "managed_run" and actor_run_id:
        try:
            parsed = uuid.UUID(actor_run_id)
        except (ValueError, AttributeError):
            return None
        if str(parsed) == actor_run_id:
            return f"managed_run:{actor_run_id}"
        return None
    if actor_kind != "commission_root" or not isinstance(binding, dict):
        return None
    if binding.get("state") == "exact_managed_run":
        run_id = binding.get("managed_run_id")
        try:
            parsed = uuid.UUID(run_id)
        except (ValueError, TypeError, AttributeError):
            return None
        return f"commission_root:managed_run:{run_id}" if str(parsed) == run_id else None
    if binding.get("state") == "exact_native_thread":
        session_id, thread_id = binding.get("web_console_session_id"), binding.get("thread_id")
        if isinstance(session_id, str) and session_id.strip() and isinstance(thread_id, str) and thread_id.strip():
            identity = json.dumps([session_id, thread_id], separators=(",", ":"), ensure_ascii=False)
            return "commission_root:native_thread:" + hashlib.sha256(identity.encode()).hexdigest()
    return None


def verified_actor_run_id(requested: str | None) -> str | None:
    """Resolve the ambient managed actor through Agent Manager when its token exists."""
    if not os.environ.get("VROOLI_AGENT_IDENTITY_TOKEN", "").strip():
        if requested is not None:
            raise ValueError("cannot attribute actor run ID without an ambient Agent Manager identity token")
        return None
    executable = shutil.which("agent-manager")
    if executable is None:
        raise ValueError("cannot authenticate actor run ID: agent-manager CLI is unavailable")
    try:
        result = subprocess.run(
            [executable, "run", "identity", "--json"],
            text=True, capture_output=True, check=False, timeout=15,
        )
    except (OSError, subprocess.TimeoutExpired) as exc:
        raise ValueError("cannot authenticate actor run ID through Agent Manager") from exc
    if result.returncode != 0:
        detail = (result.stderr or "").lower()
        if any(marker in detail for marker in (
                "connection refused", "connection reset", "no running runtime ports",
                "service unavailable", "deadline exceeded", "api error (503)")):
            raise ValueError("Agent Manager unavailable during identity verification. "
                             "Keep the recorded review deadline and retry after recovery.")
        raise ValueError("Agent Manager could not verify the active actor identity. "
                         "Check agent-manager run identity before recording a decision.")
    try:
        payload = json.loads(result.stdout)
        run_id = payload["claims"]["run_id"]
        if payload.get("valid") is not True or not isinstance(run_id, str) or str(UUID(run_id)) != run_id:
            raise ValueError
    except (KeyError, TypeError, ValueError):
        raise ValueError("Agent Manager returned no canonical verified actor run ID") from None
    if requested is not None and requested != run_id:
        raise ValueError("supplied actor run ID conflicts with the verified active Agent Manager run")
    return run_id


@contextmanager
def writer(home: Path):
    validate_history_files(home)
    lock_path = home / f".{HISTORY}.lock"
    flags = os.O_CREAT | os.O_RDWR | getattr(os, "O_NOFOLLOW", 0)
    try:
        descriptor = os.open(lock_path, flags, 0o600)
    except OSError as exc:
        raise ValueError(f"cannot open supervision lock without following links: {lock_path}: {exc}") from exc
    try:
        if not stat.S_ISREG(os.fstat(descriptor).st_mode):
            raise ValueError(f"supervision lock path is not a regular file: {lock_path}")
        with os.fdopen(descriptor, "r+", encoding="utf-8") as lock:
            descriptor = -1
            fcntl.flock(lock, fcntl.LOCK_EX)
            yield
    finally:
        if descriptor >= 0:
            os.close(descriptor)


def used_progress_decisions(episodes: dict) -> set[str]:
    """Only measured renewals consume a progress receipt."""
    return {
        progress["decision"]
        for episode in episodes.values()
        for renewal in episode.get("renewals", [])
        if (progress := (renewal.get("dwell") or {}).get("progress"))
    }


def load(home: Path) -> tuple[str, dict, dict]:
    path = home / HISTORY
    validate_history_files(home)
    try:
        descriptor = os.open(path, os.O_RDONLY | getattr(os, "O_NOFOLLOW", 0))
    except FileNotFoundError:
        return "", {}, {}
    except OSError as exc:
        raise ValueError(f"cannot open supervision history without following links: {path}: {exc}") from exc
    try:
        if not stat.S_ISREG(os.fstat(descriptor).st_mode):
            raise ValueError(f"supervision history path is not a regular file: {path}")
        with os.fdopen(descriptor, "r", encoding="utf-8") as source:
            descriptor = -1
            text = source.read()
    finally:
        if descriptor >= 0:
            os.close(descriptor)
    decisions = {}
    episodes = {}
    for number, line in enumerate(text.splitlines(), 1):
        try:
            event = json.loads(line)
            key = event["id"]
            match event["event"]:
                case "decision" if key not in decisions:
                    validate_dwell_event(event)
                    episode_key = (event.get("commission_id"), event["episode"])
                    episode_new = episode_key not in episodes
                    episode = episodes.setdefault(episode_key, {
                        "episode": event["episode"],
                        "role": event["role"],
                        "subject": event["subject"],
                        "cause": event["cause"],
                        "mode": event["mode"],
                        "started_at": event["recorded_at"],
                        "review_by": event["review_by"],
                        "next_observation": event["next_observation"],
                        "exit_condition": event["exit_condition"],
                        "policy_bound": "policy" in event,
                        "dwell": event.get("dwell"),
                        "runtime_binding": event.get("runtime_binding"),
                        "subject_run_id": event.get("subject_run_id"),
                        "actor_run_id": event.get("actor_run_id"),
                        "actor_kind": event.get("actor_kind"),
                        "commission_id": event.get("commission_id"),
                        "renewals": [],
                        "exit": None,
                    })
                    if episode["exit"] is not None:
                        raise ValueError("decision refers to an exited episode")
                    if not episode_new:
                        if any(episode[field] != event[field] for field in ("role", "subject", "mode")):
                            raise ValueError("decision changes an episode's role, subject, or mode")
                        if episode.get("dwell") and event.get("dwell"):
                            if any(episode["dwell"].get(field) != event["dwell"].get(field)
                                   for field in ("goal", "mode", "result_contract_revision_sha256", "packet_contract_sha256")):
                                raise ValueError("decision changes its retained goal/mode/result contract")
                        if episode.get("runtime_binding") != event.get("runtime_binding"):
                            raise ValueError("decision changes an episode's retained runtime binding")
                        if episode.get("subject_run_id") != event.get("subject_run_id"):
                            raise ValueError("decision changes an episode's retained subject run ID")
                        if episode.get("actor_run_id") != event.get("actor_run_id"):
                            raise ValueError("decision changes an episode's retained actor run ID")
                        if episode.get("actor_kind") != event.get("actor_kind"):
                            raise ValueError("decision changes an episode's retained actor binding kind")
                    if not episode_new and episode.get("commission_id") != event.get("commission_id"):
                        raise ValueError("decision changes its retained commission ID")
                    # Follow-ups may advance the wake even after the individual
                    # decision closes. Only a renewal can extend the window.
                    if not episode_new and event.get("dwell") and (
                        parse_time(event["review_by"]) < parse_time(episode["review_by"])
                    ):
                        episode["review_by"] = event["review_by"]
                        episode["dwell"] = event["dwell"]
                        episode["next_observation"] = event["next_observation"]
                    episode["policy_bound"] |= "policy" in event
                    decisions[key] = {**event, "receipt": None}
                case "outcome" if key in decisions and decisions[key]["receipt"] is None:
                    if event.get("commission_id") != decisions[key].get("commission_id"):
                        raise ValueError("outcome changes or infers its retained commission ID")
                    decisions[key]["receipt"] = event
                case "episode-renewal" | "episode-exit":
                    if event["event"] == "episode-renewal":
                        validate_dwell_event(event)
                    episode_key = (event.get("commission_id"), key)
                    episode = episodes[episode_key]
                    if event.get("commission_id") != episode.get("commission_id"):
                        raise ValueError("episode event changes or infers its retained commission ID")
                    if episode["exit"] is not None or episode["review_by"] != event["reviewed_deadline"]:
                        raise ValueError("episode event does not match the active review")
                    if event["event"] == "episode-renewal":
                        dwell = event.get("dwell") or {}
                        progress = dwell.get("progress")
                        if dwell.get("mode") == "optimize" and progress:
                            previous_at = (episode["renewals"][-1]["recorded_at"]
                                           if episode["renewals"] else episode["started_at"])
                            if parse_time(progress["verified_at"]) <= parse_time(previous_at):
                                raise ValueError("Optimize renewal progress receipt is stale")
                            if progress["decision"] in used_progress_decisions(episodes):
                                raise ValueError("Optimize renewal progress receipt was already used")
                        if "dwell" in event and episode.get("dwell"):
                            for field in ("goal", "mode", "result_contract_revision_sha256", "packet_contract_sha256"):
                                if event["dwell"].get(field) != episode["dwell"].get(field):
                                    raise ValueError("renewal changes its retained goal/mode/result contract")
                        if parse_time(event["recorded_at"]) <= parse_time(episode["started_at"]):
                            raise ValueError("episode renewal must follow its start")
                        episode["renewals"].append(event)
                        episode["review_by"] = event["review_by"]
                        episode["next_observation"] = event["next_observation"]
                        episode["policy_bound"] |= "policy" in event
                        if "dwell" in event:
                            episode["dwell"] = event["dwell"]
                    else:
                        episode["exit"] = event
                case _:
                    raise ValueError("duplicate, missing, or unrecognized event")
        except (KeyError, TypeError, ValueError) as exc:
            raise ValueError(f"{path}:{number}: {exc}") from exc
    checked_at = now()
    for episode in episodes.values():
        started = parse_time(episode["started_at"])
        ended = parse_time(episode["exit"]["recorded_at"]) if episode["exit"] else checked_at
        if ended <= started:
            raise ValueError(f"{path}: episode {episode['episode']} has nonpositive elapsed time")
        if parse_time(episode["review_by"]) <= started:
            raise ValueError(f"{path}: episode {episode['episode']} has no future review window")
        prior_event = started
        for renewal in episode["renewals"]:
            recorded = parse_time(renewal["recorded_at"])
            if recorded <= prior_event:
                raise ValueError(f"{path}: episode {episode['episode']} renewal time is not increasing")
            prior_event = recorded
    return text, decisions, episodes


def validate_dwell_event(event: dict) -> None:
    """Refuse malformed imported dwell receipts before they can lower a cumulative total."""
    dwell = event.get("dwell")
    if dwell is None:
        return  # legacy rows remain visible as unbound/unknown; authorizers fail closed on them.
    if not isinstance(dwell, dict) or not isinstance(dwell.get("goal"), str) or not dwell["goal"]:
        raise ValueError("dwell receipt lacks its goal identity")
    if dwell.get("mode") != event.get("mode") and event.get("event") == "decision":
        raise ValueError("dwell receipt mode does not match its decision")
    allocation = dwell.get("allocation_seconds")
    if allocation is not None and (type(allocation) is not int or allocation <= 0):
        raise ValueError("dwell allocation must be a positive integer or unknown")
    if type(dwell.get("cumulative_seconds")) is not int or dwell["cumulative_seconds"] < 0:
        raise ValueError("dwell cumulative seconds must be a nonnegative integer")
    if type(dwell.get("fallback_used")) is not bool or type(dwell.get("fallback_window")) is not bool:
        raise ValueError("dwell fallback state must be boolean")
    for field in ("allocation_hash", "parent_state_sha256"):
        value = dwell.get(field)
        if not isinstance(value, str) or not re.fullmatch(r"[0-9a-f]{64}", value):
            raise ValueError(f"dwell receipt needs {field}")
    actor_scope = dwell.get("actor_scope")
    if actor_scope is not None and (not isinstance(actor_scope, str) or not actor_scope):
        raise ValueError("dwell actor scope must be a non-empty exact identity or unknown")
    revision = dwell.get("result_contract_revision_sha256")
    if revision is not None and not re.fullmatch(r"[0-9a-f]{64}", revision):
        raise ValueError("dwell receipt result contract revision must be a SHA-256")
    packet_contract = dwell.get("packet_contract_sha256")
    if packet_contract is not None and not re.fullmatch(r"[0-9a-f]{64}", packet_contract):
        raise ValueError("dwell receipt packet contract must be a SHA-256")
    contract = dwell.get("result_contract")
    if contract is not None:
        if result_contracts.validate(contract):
            raise ValueError("dwell receipt contains an invalid result contract")
        if contract.get("revision_sha256") != revision:
            raise ValueError("dwell receipt result contract revision does not match its snapshot")
    if dwell.get("allocation_revision") is not None and not isinstance(dwell["allocation_revision"], str):
        raise ValueError("dwell allocation revision must be a string")
    next_step = dwell.get("next_step")
    if next_step is not None:
        if (not isinstance(next_step, dict) or set(next_step) != {
                "check", "target", "outcomes", "result_contract_revision_sha256",
        } or not contract_names_gate(dwell.get("result_contract"), next_step.get("check"), next_step.get("target"))
                or next_step.get("result_contract_revision_sha256") != revision
                or not isinstance(next_step.get("outcomes"), dict)
                or set(next_step["outcomes"]) != {"pass", "fail", "unknown"}
                or set(next_step["outcomes"].values()) != {"continue", "route", "stop"}):
            raise ValueError("dwell continuation discriminator is malformed or outside its frozen result contract")
    if event.get("event") == "episode-renewal" and dwell.get("mode") == "optimize":
        progress = dwell.get("progress")
        has_progress = isinstance(progress, dict) and progress.get("progress") is True
        if progress is not None and not has_progress:
            raise ValueError("Optimize renewal progress receipt is malformed")
        if has_progress and (
            set(progress) != {"decision", "receipt_sha256", "check", "target", "verified_at", "progress"}
            or not isinstance(progress.get("decision"), str) or not progress["decision"]
            or not isinstance(progress.get("check"), str) or not isinstance(progress.get("target"), str)
            or not re.fullmatch(r"[0-9a-f]{64}", progress.get("receipt_sha256", ""))
        ):
            raise ValueError("Optimize renewal progress receipt is malformed")
        if has_progress:
            parse_time(progress["verified_at"])
        if has_progress == bool(next_step):
            raise ValueError("Optimize renewal needs exactly one progress receipt or retained discriminator")
        if not isinstance(dwell.get("pace"), dict) or dwell["pace"].get("on_target") is not True:
            raise ValueError("Optimize renewal needs current measured on-pace status")
        if event.get("next_step") != next_step:
            raise ValueError("renewal next step does not match its retained dwell contract")
    review_by = parse_time(event["review_by"])
    if parse_time(dwell["review_by"]) != review_by:
        raise ValueError("dwell receipt review deadline does not match its event")


def append(home: Path, previous: str, event: dict) -> None:
    # The writer lock covers read, validation and replacement. Readers see either complete snapshot.
    with tempfile.NamedTemporaryFile(mode="w", encoding="utf-8", dir=home, delete=False) as output:
        temporary = Path(output.name)
        try:
            if previous:
                output.write(previous.rstrip("\n") + "\n")
            output.write(json.dumps(event, ensure_ascii=False, allow_nan=False) + "\n")
            output.flush()
            os.fsync(output.fileno())
            output.close()
            os.replace(temporary, home / HISTORY)
        finally:
            temporary.unlink(missing_ok=True)


def bind_policy(
    path: Path, subject: str, recorded_at: datetime, *,
    prior_probe: str | None = None, retained_policy: dict | None = None,
) -> tuple[str, dict]:
    path = path.resolve()
    content = path.read_bytes()
    packet = json.loads(content)
    if not isinstance(packet, dict) or packet.get("subject") != subject:
        raise ValueError("observation packet must name the decision's exact subject")
    digest = hashlib.sha256(content).hexdigest()
    if retained_policy is not None and digest == retained_policy.get("packet_sha256"):
        return str(path), dict(retained_policy)
    try:
        policy = assess(packet, recorded_at, prior_bounded_probe=prior_probe)
    except (KeyError, TypeError) as exc:
        raise ValueError(f"invalid observation packet: {exc}") from exc
    policy["packet_sha256"] = digest
    return str(path), policy


def deadline_for(policy: dict, requested: datetime | None) -> datetime:
    assessed_deadline = parse_time(policy["review_by"])
    return min(requested, assessed_deadline) if requested else assessed_deadline


def goal_assignment(research_home: Path, topic_name: str, workstream_id: str, mode: str, now_at: datetime) -> dict:
    """Read the authoritative goal allocation and measured pace from the topic model."""
    topic = model.Topic(research_home.resolve(), topic_name)
    if topic.problems:
        raise ValueError("goal model is invalid or has unknown required inputs: " + "; ".join(topic.problems[:3]))
    workstream = next((row for row in topic.model.get("workstreams", []) if row["id"] == workstream_id), None)
    if workstream is None:
        raise ValueError(f"unknown goal workstream: {topic_name}/{workstream_id}")
    allocation = workstream.get("mode_dwell")
    seconds = allocation.get("seconds", {}).get(mode) if allocation else None
    status, summary = model.evaluate(topic, now_at)
    try:
        pace_receipt = model_verify.attest(summary)
    except (model_verify.VerificationUnavailable, model_verify.VerificationError) as exc:
        raise ValueError(f"goal pace verification unavailable; continuation is unknown: {exc}") from exc
    if pace_receipt.get("status") != "verified":
        raise ValueError("goal pace model did not receive a verified Research Lean receipt")
    measured = next((row for row in status["workstreams"] if row["id"] == workstream_id), None)
    if measured is None:
        raise ValueError(f"goal workstream missing from current Research Model status: {topic_name}/{workstream_id}")
    result_contract = result_contracts.snapshot(topic, measured, workstream)
    if result_contracts.validate(result_contract):
        raise ValueError("goal result contract could not be frozen from the current Research Model")
    pace = {
        "basis": measured["pace"]["basis"] if measured else "unknown",
        "on_target": (measured["pace"]["basis"] == "measured" and measured["pace"]["behind"] is False
                      and measured["pace"]["needed_by"] is not None) if measured else None,
        "needed_by": measured["pace"]["needed_by"] if measured else None,
        "computed_at": status["computed_at"],
        "model_sha256": hashlib.sha256(topic.model_bytes).hexdigest(),
        "proof_sha256": pace_receipt["proof_sha256"],
        "summary_sha256": pace_receipt["summary_sha256"],
    }
    references = {item["ref"] for item in workstream.get("serves", [])}
    goal_deadline = None
    if topic.budget is not None and model.budget_stale(topic.budget, now_at) is False:
        dates = [item["date"] for item in topic.budget.get("needed_by", []) if item["ref"] in references]
        if dates:
            # A plan date is inclusive for that UTC day.
            goal_deadline = datetime.fromisoformat(min(dates) + "T23:59:59+00:00")
    allocation_hash = hashlib.sha256(json.dumps(
        {"goal": f"topic:{topic_name}/{workstream_id}", "mode_dwell": allocation},
        sort_keys=True, separators=(",", ":"),
    ).encode()).hexdigest()
    return {
        "goal": f"topic:{topic_name}/{workstream_id}", "topic": topic_name,
        "research_home": str(research_home.resolve()),
        "workstream": workstream_id, "allocation": allocation,
        "allocation_seconds": seconds, "allocation_hash": allocation_hash,
        "allocation_revision": allocation.get("revision") if allocation else None,
        "goal_deadline": goal_deadline, "pace": pace, "result_contract": result_contract,
    }


def bind_packet_result_contract(home: Path, goal: dict) -> None:
    """For commissioned work, require the exact result snapshot carried by its immutable packet."""
    if home.parent.name != "cohorts":
        return
    packet_path = home / "PACKET.json"
    try:
        packet = json.loads(packet_path.read_text(encoding="utf-8"))
    except (OSError, UnicodeError, json.JSONDecodeError) as exc:
        raise ValueError(f"cannot read commissioned result contract from PACKET.json: {exc}") from exc
    if not isinstance(packet, dict) or (packet.get("schema"), packet.get("commission_id")) != (
        "research-desk.packet/v1", home.name,
    ):
        raise ValueError("commission PACKET.json identity does not match its home")
    plan = packet.get("plan") if isinstance(packet.get("plan"), dict) else {}
    rows = plan.get("rows", [])
    carried = plan.get("carried", [])
    matches = [row.get("result_contract") for row in [*(rows or []), *(carried or [])]
               if isinstance(row, dict) and (row.get("topic"), row.get("ws")) == (goal["topic"], goal["workstream"])]
    if len(matches) != 1 or result_contracts.validate(matches[0]):
        raise ValueError("commission PACKET.json has no valid exact result contract for this workstream")
    contract = matches[0]
    if not result_contracts.same_assignment(contract, goal["result_contract"], home=Path(goal["research_home"])):
        raise ValueError("commission packet result contract differs from the current Research Model; do not substitute it")
    goal["result_contract"] = contract
    goal["packet_contract_sha256"] = contract["snapshot_sha256"]


def validate_goal_contract_history(decisions: dict, goal: dict) -> None:
    """A source revision change has no relation schema yet; fail closed instead of rebinding old work."""
    frozen = goal.get("packet_contract_sha256") is not None
    for row in decisions.values():
        dwell = row.get("dwell") or {}
        if dwell.get("goal") != goal["goal"]:
            continue
        prior = dwell.get("result_contract")
        if not prior or dwell.get("result_contract_revision_sha256") != prior.get("revision_sha256"):
            raise ValueError("prior goal decision has no result-contract revision; contract continuity is unknown")
        if not result_contracts.same_assignment(prior, goal["result_contract"], home=Path(goal["research_home"])):
            raise ValueError("parent result-contract revision changed; route for an explicit relation or stop")
        if not frozen:
            # Without a packet the first decision owns the frozen baseline.
            goal["result_contract"] = prior
            frozen = True


def parent_state_bounds(home: Path) -> dict:
    """Read this manager's retained wake and allowance; callers cannot choose a longer window."""
    path = home / "STATE.md"
    if not path.is_file():
        raise ValueError(f"missing finite parent/observation bound: {path} is absent")
    content = path.read_bytes()
    text = content.decode("utf-8").split("\n## ", 1)[0]

    def field(label):
        return re.search(rf"(?im)(?:^[ \t]*(?:[-*][ \t]*)?|;[ \t]*){label}:[ \t]*(\d{{4}}-\d\d-\d\dT[^\s;()]+)", text)

    allowance = field(r"allowance[ _]ends?")
    next_review = field("next review")
    last_sweep = field("last sweep")
    if not allowance or not next_review or not last_sweep:
        raise ValueError("missing finite allowance, last sweep, or next review in the manager STATE.md header")
    try:
        allowance_end = parse_time(allowance.group(1).removesuffix("."))
        next_observation = parse_time(next_review.group(1).removesuffix("."))
        last_sweep_at = parse_time(last_sweep.group(1).removesuffix("."))
    except ValueError as exc:
        raise ValueError(f"invalid parent STATE.md dwell deadline: {exc}") from exc
    if next_observation > last_sweep_at + timedelta(hours=1):
        raise ValueError("STATE.md next review is not backed by the existing one-hour sweep schedule")
    if last_sweep_at > now():
        raise ValueError("STATE.md last sweep is in the future")
    return {"path": str(path), "sha256": hashlib.sha256(content).hexdigest(),
            "allowance_end": allowance_end, "next_observation": next_observation,
            "last_sweep": last_sweep_at}
def goal_mode_history(
    decisions: dict, episodes: dict, *, goal: str, mode: str, actor_scope: str | None, now_at: datetime,
    current_episode: str | None = None,
) -> dict:
    """Derive dwell for one exact supervisor actor, never pooling sibling agents."""
    relevant = [episode for episode in episodes.values()
                if episode["mode"] == mode and (episode.get("dwell") or {}).get("goal") == goal]
    unbound = [episode["episode"] for episode in relevant
               if episode.get("dwell") is None or "actor_scope" not in episode["dwell"]]
    if unbound:
        raise ValueError("cumulative mode dwell is unknown because prior same-mode episodes lack actor/goal bindings: "
                         + ", ".join(unbound))
    prior = [episode for episode in relevant if episode["episode"] != current_episode]
    unknown_scope = [episode["episode"] for episode in prior
                     if episode["dwell"].get("actor_scope") is None]
    if actor_scope is None and ((current_episode is None and relevant) or prior):
        raise ValueError("cumulative mode dwell is unknown because this supervisor has no exact actor identity")
    if unknown_scope:
        raise ValueError("cumulative mode dwell is unknown because prior same-mode episodes lack exact actor identity: "
                         + ", ".join(unknown_scope))
    selected = [episode for episode in relevant
                if episode["dwell"].get("actor_scope") == actor_scope]
    elapsed = 0
    active = []
    fallback_used = False
    for episode in selected:
        dwell = episode.get("dwell") or {}
        fallback_used |= dwell.get("fallback_used", False) or dwell.get("fallback_window", False)
        end = parse_time(episode["exit"]["recorded_at"]) if episode["exit"] else now_at
        start = parse_time(episode["started_at"])
        elapsed += max(0, int((end - start).total_seconds()))
        if episode["exit"] is None:
            active.append(episode["episode"])
    return {"elapsed_seconds": elapsed, "fallback_used": fallback_used,
            "active_episodes": active, "episodes": len(selected)}


def rechecked_gate(row: dict, *, goal: dict, after: datetime, checked_at: datetime) -> dict:
    """Recheck the original source before relying on a retained pass or failure."""
    gate, verification = row.get("gate"), row["receipt"].get("verification", {})
    if (not gate or (gate.get("topic"), gate.get("workstream")) != (goal["topic"], goal["workstream"])
            or Path(gate.get("research_home", "")).resolve() != Path(goal["research_home"]).resolve()):
        raise ValueError("progress receipt is not bound to this goal workstream")
    if not contract_names_gate(goal["result_contract"], gate.get("check"), gate.get("target")):
        raise ValueError("progress receipt does not name a gate and target in the frozen result contract")
    if (row.get("dwell") or {}).get("result_contract_revision_sha256") != \
            goal["result_contract"]["revision_sha256"]:
        raise ValueError("progress receipt is bound to a different or unknown result-contract revision")
    receipt_paths = row["receipt"].get("proof")
    if not isinstance(receipt_paths, list) or len(receipt_paths) != 1:
        raise ValueError("continuation requires one independently verified Reach receipt")
    try:
        independently_checked = check_gate_receipt(row, Path(receipt_paths[0]), checked_at)
    except (OSError, ValueError, KeyError, TypeError, json.JSONDecodeError) as exc:
        raise ValueError(f"continuation receipt is no longer independently verifiable: {exc}") from exc
    if verification != independently_checked:
        raise ValueError("continuation receipt verification changed or is stale")
    if (verification.get("kind") != "research-desk-reach" or verification.get("state") not in ("pass", "fail")
            or not after < parse_time(verification["measured_at"]) <= checked_at
            or not after < parse_time(row["receipt"]["recorded_at"]) <= checked_at):
        raise ValueError("continuation requires a new, verified relevant gate receipt")
    return verification


def progress_receipt(decisions: dict, decision_id: str, *, goal: dict, after: datetime) -> dict:
    row = decisions.get(decision_id)
    if row is None or row.get("receipt") is None:
        raise ValueError("progress continuation needs a closed decision with a verified receipt")
    verification = rechecked_gate(row, goal=goal, after=after, checked_at=now())
    if verification["state"] != "pass" or verification.get("progress") is not True:
        raise ValueError("continuation requires a new, verified relevant progress receipt")
    gate = row["gate"]
    return {"decision": decision_id, "receipt_sha256": verification["receipt_sha256"],
            "check": gate["check"], "target": gate["target"],
            "verified_at": row["receipt"]["recorded_at"], "progress": True}


def resolve_step(episode: dict, decisions: dict, research_home: Path, checked_at: datetime) -> dict | None:
    """Apply the last promised decision using only this episode's fresh, bound receipts."""
    if not episode["renewals"]:
        return None
    renewal = episode["renewals"][-1]
    dwell = renewal.get("dwell") or {}
    step = dwell.get("next_step")
    if not step:
        return None
    after = parse_time(renewal["recorded_at"])
    key = (step["check"], step["target"])
    result = {"check": key[0], "target": key[1], "state": "unknown", "action": step["outcomes"]["unknown"]}
    candidates = []
    for row in decisions.values():
        if row["episode"] != episode["episode"] or row.get("commission_id") != episode.get("commission_id"):
            continue
        gate = row.get("gate") or {}
        if (gate.get("check"), gate.get("target")) != key or not row.get("receipt"):
            continue
        closed = parse_time(row["receipt"]["recorded_at"])
        if after < closed <= checked_at:
            candidates.append((closed, row))
    if not candidates:
        if checked_at < parse_time(episode["review_by"]):
            return {**result, "state": "pending", "action": "wait", "on_unknown": step["outcomes"]["unknown"]}
        return result
    # Never fall back to an older pass if the latest proof has disappeared.
    closed, row = max(candidates, key=lambda candidate: candidate[0])
    result["closed_at"] = closed.isoformat()
    goal = {**dwell, "research_home": str(research_home.resolve())}
    try:
        proof = rechecked_gate(row, goal=goal, after=after, checked_at=checked_at)
    except (KeyError, ValueError, TypeError, OSError):
        return result
    state = proof["state"]
    return {**result, "state": state, "action": step["outcomes"][state], "decision": row["id"],
            "receipt_sha256": proof["receipt_sha256"], "measured_at": proof["measured_at"]}


def contract_names_gate(contract: dict, check_id: object, target: object) -> bool:
    """Require an exact gate and target already named by the frozen parent contract."""
    if not isinstance(check_id, str) or not isinstance(target, str):
        return False
    quality = contract.get("quality_gates") if isinstance(contract, dict) else None
    checks = quality.get("checks") if isinstance(quality, dict) else None
    return isinstance(checks, list) and any(
        isinstance(row, dict) and row.get("id") == check_id
        and isinstance(row.get("targets"), list) and target in row["targets"]
        for row in checks
    )


def continuation_step(goal: dict, check_id: str | None, target: str | None,
                      on_pass: str | None, on_fail: str | None, on_unknown: str | None) -> dict | None:
    """Bind a decision-discriminating next observation to a gate in the frozen result contract."""
    supplied = (check_id, target, on_pass, on_fail, on_unknown)
    if not any(supplied):
        return None
    if not all(supplied):
        raise ValueError("a continuation discriminator needs a named check, target, and pass/fail/unknown outcomes")
    outcomes = {"pass": on_pass, "fail": on_fail, "unknown": on_unknown}
    actions = {"continue", "route", "stop"}
    if any(value not in actions for value in outcomes.values()) or set(outcomes.values()) != actions:
        raise ValueError("continuation outcomes must distinguish continue, route, and stop")
    if not contract_names_gate(goal["result_contract"], check_id, target):
        raise ValueError("continuation discriminator must name a gate and target in the frozen result contract")
    current, _, _ = reach_binding(Path(goal["research_home"]), goal["topic"], check_id, target)
    if current["workstream"] != goal["workstream"]:
        raise ValueError("continuation discriminator gate belongs to a different goal workstream")
    return {"check": check_id, "target": target, "outcomes": outcomes,
            "result_contract_revision_sha256": goal["result_contract"]["revision_sha256"]}


def review_sources(parent_state: dict, goal: dict) -> dict:
    return {
        "parent_state": parent_state["path"], "parent_state_sha256": parent_state["sha256"],
        "parent_allowance": parent_state["allowance_end"].isoformat(),
        "next_observation": parent_state["next_observation"].isoformat(),
        "goal_deadline": goal["goal_deadline"].isoformat() if goal["goal_deadline"] else None,
    }


def authorize_goal_dwell(
    home: Path, decisions: dict, episodes: dict, *, goal: dict, mode: str, now_at: datetime,
    requested_deadline: datetime | None, parent_state: dict,
    renewing: bool, progress: dict | None, discriminator: dict | None = None,
    actor_scope: str | None,
    current_episode: str | None = None,
) -> dict:
    history = goal_mode_history(decisions, episodes, goal=goal["goal"], mode=mode,
                                actor_scope=actor_scope, now_at=now_at, current_episode=current_episode)
    if any(episode != current_episode for episode in history["active_episodes"]):
        raise ValueError("a goal already has an active episode in this mode")
    # An observation/evidence deadline or the parent allowance must bound the
    # window. A free-form requested review_by is only an additional upper bound.
    evidence_deadline = None
    if requested_deadline is not None:
        evidence_deadline = requested_deadline
    result = authorize_dwell(
        now=now_at, mode=mode, allocation_seconds=goal["allocation_seconds"],
        elapsed_seconds=history["elapsed_seconds"], fallback_used=history["fallback_used"],
        progress=True if progress else None, pace_on_target=goal["pace"]["on_target"],
        discriminator=bool(discriminator),
        evidence_deadline=evidence_deadline, next_observation=parent_state["next_observation"],
        goal_deadline=goal["goal_deadline"], parent_allowance=parent_state["allowance_end"], renewing=renewing,
    )
    if not result["authorized"]:
        raise ValueError(result["reason"])
    if result.get("fallback_window") and parent_state["next_observation"] >= parent_state["allowance_end"]:
        raise ValueError("fallback review must precede the full parent allowance end")
    result.update({
        "goal": goal["goal"], "allocation_hash": goal["allocation_hash"],
        "actor_scope": actor_scope,
        "mode": mode,
        "topic": goal["topic"], "workstream": goal["workstream"],
        "result_contract": goal["result_contract"],
        "result_contract_revision_sha256": goal["result_contract"]["revision_sha256"],
        "packet_contract_sha256": goal.get("packet_contract_sha256"),
        "allocation_revision": goal["allocation_revision"],
        "allocation_seconds": goal["allocation_seconds"],
        "cumulative_seconds": history["elapsed_seconds"],
        "pace": goal["pace"], "progress": progress, "next_step": discriminator,
        **review_sources(parent_state, goal),
    })
    result["review_by"] = result["review_by"].isoformat()
    result["fallback_used"] = history["fallback_used"] or result.get("fallback_used", False)
    return result


def prior_probe(decisions: dict, *, subject: str, cause: str, before: datetime) -> str | None:
    for row in reversed(decisions.values()):
        if (row["subject"] == subject and row["cause"] == cause and row["mode"] == "optimize"
                and (row.get("policy") or {}).get("trigger") == "bounded_ambition_probe"
                and parse_time(row["recorded_at"]) < before):
            return row["id"]
    return None


def reach_binding(research_home: Path, topic_name: str, check_id: str, target: str) -> tuple[dict, model.Topic, dict]:
    if not re.fullmatch(r"[a-z0-9][a-z0-9-]*", topic_name):
        raise ValueError("invalid Reach gate topic")
    try:
        topic = model.Topic(research_home, topic_name)
        if any(problem.startswith("MODEL.json") for problem in topic.problems):
            raise ValueError("cannot bind a gate in an invalid MODEL.json")
        [(check, _)] = model_checks.selected(topic, check_id, target)
    except model.UsageError as exc:
        raise ValueError(str(exc)) from exc
    workstream = next((ws for ws in topic.model["workstreams"] if ws["id"] == check["workstream"]), None)
    if workstream is None or workstream["shape"] != "reach":
        raise ValueError("gate check must belong to a Reach workstream")
    rule = check.get("results")
    method = "results" if isinstance(rule, dict) else "command"
    route = rule if method == "results" else check.get("command")
    if not route or method == "results" and model_checks.check_rule(route):
        raise ValueError("gate check needs a valid model_checks route")
    route_bytes = json.dumps(route, sort_keys=True, separators=(",", ":")).encode()
    binding = {"research_home": str(research_home), "topic": topic_name, "check": check_id,
               "target": target, "workstream": workstream["id"], "method": method,
               "route_sha256": hashlib.sha256(route_bytes).hexdigest()}
    return binding, topic, check


def gate_readings(topic: model.Topic, binding: dict) -> list[dict]:
    return [row for row in topic.readings if row["metric"] == "check" and row["value"] is not None
            and row["check"] == binding["check"] and row["target"] == binding["target"]
            and row["ws"] == binding["workstream"]]


def managed_assignment(home: Path, subject: str, binding: dict) -> dict | None:
    if home.parent.name != "cohorts":
        return None
    if home.parent.parent != Path(binding["research_home"]):
        raise ValueError("managed commission and Reach gate must share a research home")
    packet_path = home / "PACKET.json"
    if packet_path.resolve() != packet_path:
        raise ValueError("managed assignment must use the commission's own PACKET.json")
    content = packet_path.read_bytes()
    packet = json.loads(content)
    if not isinstance(packet, dict) or (packet.get("schema"), packet.get("commission_id")) != (
        "research-desk.packet/v1", home.name,
    ):
        raise ValueError("invalid managed commission packet")
    plan = packet.get("plan")
    rows = plan.get("rows") if isinstance(plan, dict) else None
    if not isinstance(rows, list):
        raise ValueError("managed commission has no retained assignment plan")
    matching = [row for row in rows if isinstance(row, dict) and row.get("owner") == subject]
    if len(matching) != 1 or matching[0].get("topic") != binding["topic"]:
        raise ValueError("the direct owner has no matching Reach assignment in this commission")
    route = "planned"
    if matching[0].get("ws") != binding["workstream"]:
        carried = plan.get("carried") or []
        if not isinstance(carried, list) or not any(
            isinstance(row, dict) and (row.get("topic"), row.get("ws")) == (binding["topic"], binding["workstream"])
            for row in carried
        ):
            raise ValueError("the direct owner has no matching Reach assignment in this commission")
        route = "carried"
    return {"commission_id": home.name, "owner": subject, "route": route,
            "packet_sha256": hashlib.sha256(content).hexdigest()}


def check_gate_receipt(decision: dict, path: Path, checked_at: datetime) -> dict:
    binding = decision["gate"]
    research_home = Path(binding["research_home"])
    current, topic, check = reach_binding(research_home, binding["topic"], binding["check"], binding["target"])
    if current != {key: binding[key] for key in current}:
        raise ValueError("Reach gate binding changed since the decision")
    assignment = binding.get("assignment")
    if assignment and managed_assignment(
        research_home / "cohorts" / assignment["commission_id"], decision["subject"], binding,
    ) != assignment:
        raise ValueError("managed assignment changed since the decision")
    folder = topic.dir / "receipts"
    if path.parent != folder or path.resolve() != path:
        raise ValueError(f"check receipt must be in the bound topic's canonical folder: {folder}")
    prefix = f"check-{model_checks.slug(binding['check'])}-{model_checks.slug(binding['target'])}-"
    suffix = path.name.removeprefix(prefix)
    try:
        recorded_at = datetime.strptime(suffix, "%Y%m%dT%H%M%S%fZ.json").replace(tzinfo=timezone.utc)
    except ValueError as exc:
        raise ValueError("check receipt needs its canonical filename") from exc
    if path.name != model_checks.receipt_name(binding["check"], binding["target"], recorded_at):
        raise ValueError("check receipt needs its canonical filename")
    content = path.read_bytes()
    receipt = json.loads(content)
    if not isinstance(receipt, dict) or any(
        receipt.get(key) != binding[key] for key in ("topic", "check", "target", "workstream", "method")
    ):
        raise ValueError("check receipt identity does not match the bound Reach gate")
    value = receipt.get("value")
    if type(value) is not int or value not in (0, 1) or receipt.get("state") != ("pass" if value else "fail"):
        raise ValueError("check receipt needs a known pass or fail")
    reading = model_checks.receipt_reading(receipt, path)
    if reading is None or not model_checks.receipt_clock_matches(receipt, recorded_at):
        raise ValueError("invalid check receipt schema or clock")
    decided_at = parse_time(decision["recorded_at"])
    deadline = parse_time(decision["review_by"])
    measured_at = parse_time(reading["at"])
    # Legacy receipts use whole seconds. The filename independently pins the recording time.
    lower = decided_at if "." in reading["at"] else decided_at.replace(microsecond=0)
    if not (decided_at <= recorded_at <= min(deadline, checked_at)
            and lower <= measured_at <= recorded_at):
        raise ValueError("check receipt fell outside the decision review window")
    readings = gate_readings(topic, binding)
    reading["source"]["sha256"] = hashlib.sha256(content).hexdigest()
    if reading not in readings:
        raise ValueError("check receipt hash or reading does not match the persisted model_checks reading")
    latest = readings[-1]
    equivalent = latest == reading
    if binding["method"] == "command":
        code = receipt.get("exit_code")
        started = receipt.get("started_at")
        if "verified_inputs_sha256" in receipt and not model_checks.verified_inputs_current(
                topic.dir.parent, receipt["verified_inputs_sha256"]):
            raise ValueError("command receipt inputs changed or are unavailable")
        if (receipt.get("command") != model_checks.command_line(check["command"], binding["target"])
                or model_checks.command_result_value(code) != value or not isinstance(started, str)
                or not lower <= parse_time(started) <= measured_at or receipt.get("finished_at") != reading["at"]):
            raise ValueError("check receipt does not prove an observation from the bound command")
    else:
        result = model_checks.evaluate(topic.dir.parent, check["results"], binding["target"])
        decision_ns = ((decided_at - datetime.fromtimestamp(0, timezone.utc)) // timedelta(microseconds=1)) * 1000
        if (receipt.get("results") != check["results"] or result["value"] != value
                or receipt.get("files") != result["files"]
                or any(Path(file["path"]).stat().st_mtime_ns < decision_ns for file in result["files"])):
            raise ValueError("results proof has changed or predates the decision")
        # Collection can record the identical measurement directly from the hashed results file.
        source = result["files"][0]
        collected = {**reading, "source": {"kind": "checks", "ref": f"{source['path']}#sha256={source['sha256']}"}}
        equivalent |= latest == collected
    if model_checks.receipt_superseded(research_home, topic.name, path, binding["check"], binding["target"]):
        raise ValueError("check receipt was superseded by a later check")
    if not equivalent:
        raise ValueError("check receipt was superseded by a later gate reading")
    return {"kind": "research-desk-reach", "state": receipt["state"], "measured_at": reading["at"],
            "receipt_sha256": reading["source"]["sha256"], "progress": value == 1 and binding["prior_value"] != 1}


def record(home: Path, args: argparse.Namespace) -> dict:
    requested_actor_run_id = ledger_actor(home, args.actor_run_id)
    commission_home = home
    configured_root = model.research_home(args.goal_home)
    history_home, resolved_actor_kind = history_home_for_actor(
        commission_home, configured_root, requested_actor_run_id,
    )
    binding = runtime_binding(commission_home)
    if binding.get("state") == "exact_managed_run" and requested_actor_run_id is None:
        raise ValueError("managed commission record requires a verified Agent Manager actor identity")
    with writer(history_home):
        text, decisions, episodes = load(history_home)
        key = args.id or uuid4().hex
        previous = decisions.get(key)
        commission_id = binding.get("commission_id")
        episode_key = (commission_id, args.episode)
        existing_episode = episodes.get(episode_key)
        if existing_episode is None and history_home == commission_home:
            existing_episode = episodes.get((None, args.episode))
        retained_subject_run_id = (
            previous.get("subject_run_id") if previous is not None else
            existing_episode.get("subject_run_id") if existing_episode is not None else None
        )
        if args.subject_run_id is not None and args.subject_run_id != retained_subject_run_id:
            if previous is not None or existing_episode is not None:
                raise ValueError("episode's retained subject run ID changed")
        subject_run_id = args.subject_run_id if args.subject_run_id is not None else retained_subject_run_id
        retained_actor_run_id = (
            previous.get("actor_run_id") if previous is not None else
            existing_episode.get("actor_run_id") if existing_episode is not None else None
        )
        if retained_actor_run_id is not None and requested_actor_run_id is None:
            raise ValueError("continuing a managed actor episode requires verified Agent Manager identity")
        if requested_actor_run_id is not None and requested_actor_run_id != retained_actor_run_id:
            if previous is not None or existing_episode is not None:
                raise ValueError("episode's retained actor run ID changed")
        actor_run_id = requested_actor_run_id if requested_actor_run_id is not None else retained_actor_run_id
        retained_actor_kind = (
            previous.get("actor_kind") if previous is not None else
            existing_episode.get("actor_kind") if existing_episode is not None else None
        )
        actor_kind = retained_actor_kind if retained_actor_kind is not None else resolved_actor_kind
        if previous is not None:
            binding = previous.get("runtime_binding")
        elif existing_episode is not None:
            retained_binding = existing_episode.get("runtime_binding")
            if retained_binding is None:
                # Historical episodes remain explicitly unbound; do not infer a binding later.
                binding = None
            elif binding != retained_binding:
                raise ValueError("episode's retained runtime binding changed")
            else:
                binding = retained_binding
        recorded_at = parse_time(previous["recorded_at"]) if previous else now()
        mode, deadline = args.mode, args.review_by
        evidence = list(args.evidence or [])
        policy = None
        if args.observations:
            probe = prior_probe(decisions, subject=args.subject, cause=args.cause, before=recorded_at)
            path, policy = bind_policy(
                args.observations, args.subject, recorded_at, prior_probe=probe,
                retained_policy=(previous or {}).get("policy"),
            )
            if mode and mode != policy["mode"] and not args.override_reason:
                raise ValueError("a mode override requires --override-reason")
            mode = mode or policy["mode"]
            deadline = deadline_for(policy, deadline)
            evidence.append(path)
            policy["override_reason"] = args.override_reason
        elif args.override_reason or not (mode and deadline and evidence):
            raise ValueError("supply --observations, or explicit mode, review deadline and evidence")
        if deadline is not None and deadline <= recorded_at:
            raise ValueError("review deadline must be in the future")
        if not (args.goal_topic and args.goal_workstream):
            raise ValueError("actionable supervision requires --goal-topic and --goal-workstream")
        if bool(args.goal_topic) != bool(args.goal_workstream):
            raise ValueError("goal topic and workstream must be supplied together")
        if args.incident_owner and (mode != "recover" or not INCIDENT_OWNER.fullmatch(args.incident_owner)):
            raise ValueError("--incident-owner requires Recover and a scenario:<slug> owner")
        goal = goal_assignment(model.research_home(args.goal_home), args.goal_topic, args.goal_workstream,
                               mode, recorded_at)
        bind_packet_result_contract(commission_home, goal)
        validate_goal_contract_history(decisions, goal)
        parent_state = parent_state_bounds(commission_home)
        event = {
            "event": "decision",
            "id": key,
            "recorded_at": recorded_at.isoformat(),
            "role": args.role,
            "subject": args.subject,
            "cause": args.cause,
            "reason": args.reason,
            "evidence": evidence,
            "mode": mode,
            "episode": args.episode,
            "next_observation": args.next_observation,
            "review_by": deadline.isoformat(),
            "exit_condition": args.exit_condition,
            "action": args.action,
        }
        if subject_run_id is not None:
            event["subject_run_id"] = subject_run_id
        if actor_run_id is not None:
            event["actor_run_id"] = actor_run_id
        if actor_kind is not None:
            event["actor_kind"] = actor_kind
        if binding.get("commission_id") is not None:
            event["commission_id"] = binding["commission_id"]
        if binding is not None:
            event["runtime_binding"] = binding
        if policy is not None:
            event["policy"] = policy
        if args.incident_owner:
            event["incident_owner"] = args.incident_owner
        gate_args = (args.gate_topic, args.gate_check, args.gate_target)
        if any(gate_args) or args.research_home:
            if not all(gate_args):
                raise ValueError("binding a Reach gate requires --gate-topic, --gate-check and --gate-target")
            research_home = home_path(model.research_home(args.research_home))
            gate, topic, _ = reach_binding(research_home, *gate_args)
            readings = [row for row in gate_readings(topic, gate) if parse_time(row["at"]) <= recorded_at]
            prior = (previous or {}).get("gate")
            gate["prior_value"] = prior["prior_value"] if prior else readings[-1]["value"] if readings else None
            if prior and prior.get("assignment"):
                gate["assignment"] = prior["assignment"]
            elif prior is None and (assignment := managed_assignment(commission_home, args.subject, gate)):
                gate["assignment"] = assignment
            if (gate["topic"], gate["workstream"]) != (goal["topic"], goal["workstream"]):
                raise ValueError("a bound progress gate must belong to the decision's goal workstream")
            event["gate"] = gate
        if args.progress_decision:
            raise ValueError("progress receipts are used when renewing an episode, not when starting one")
        if any(getattr(args, field, None) for field in (
            "next_step_check", "next_step_target", "next_step_on_pass", "next_step_on_fail", "next_step_on_unknown",
        )):
            raise ValueError("continuation discriminators are supplied only when renewing an Optimize episode")
        if previous is not None:
            replay_fields = ("role", "subject", "cause", "reason", "evidence", "mode", "episode",
                             "next_observation", "exit_condition", "action", "policy", "incident_owner", "gate",
                             "runtime_binding", "subject_run_id", "actor_run_id", "actor_kind", "commission_id")
            same_request = all(previous.get(field) == event.get(field) for field in replay_fields)
            previous_dwell = previous.get("dwell") or {}
            same_goal = (previous_dwell.get("goal"), previous_dwell.get("allocation_hash")) == (
                goal.get("goal"), goal.get("allocation_hash"))
            same_contract = previous_dwell.get("result_contract_revision_sha256") == \
                goal["result_contract"]["revision_sha256"] and previous_dwell.get("packet_contract_sha256") == \
                goal.get("packet_contract_sha256")
            if same_request and same_goal and same_contract:
                return {key: value for key, value in previous.items() if key != "receipt"}
            raise ValueError(f"decision ID already used for another decision: {event['id']}")
        if existing_episode is not None:
            if existing_episode["exit"] is not None:
                raise ValueError("episode has exited; record a new episode")
            if existing_episode["mode"] != mode:
                raise ValueError("exit the current episode before selecting another mode")
            if (existing_episode.get("dwell") or {}).get("goal") != goal["goal"]:
                raise ValueError("episode goal binding changed")
            retained = existing_episode.get("dwell") or {}
            if retained.get("result_contract_revision_sha256") != goal["result_contract"]["revision_sha256"]:
                raise ValueError("episode result-contract revision changed or is unknown")
            if retained.get("packet_contract_sha256") != goal.get("packet_contract_sha256"):
                raise ValueError("episode packet result-contract snapshot changed")
            actor_scope = supervisor_actor_scope(actor_kind, actor_run_id, binding)
            if retained.get("actor_scope") != actor_scope:
                raise ValueError("episode supervisor actor identity changed or is unknown")
            active_deadline = parse_time(existing_episode["review_by"])
            if active_deadline <= recorded_at:
                raise ValueError("episode review deadline passed; review and renew or exit before another decision")
            # Keep the original allocation and fallback receipt. This action
            # spends the existing window and cannot authorize another one.
            deadline = min(active_deadline, deadline, parent_state["next_observation"],
                           parent_state["allowance_end"], goal["goal_deadline"] or active_deadline)
            if deadline <= recorded_at:
                raise ValueError("follow-up observation, parent allowance or goal deadline expired")
            dwell = {**retained, **review_sources(parent_state, goal), "review_by": deadline.isoformat()}
        else:
            dwell = authorize_goal_dwell(
                history_home, decisions, episodes, goal=goal, mode=mode, now_at=recorded_at,
                requested_deadline=deadline, parent_state=parent_state, renewing=False, progress=None,
                actor_scope=supervisor_actor_scope(actor_kind, actor_run_id, binding),
            )
            deadline = parse_time(dwell["review_by"])
        event["dwell"] = dwell
        event["review_by"] = deadline.isoformat()
        episode = existing_episode
        if episode is not None:
            if any(episode[key] != event[key] for key in ("role", "subject", "mode")):
                raise ValueError("episode is already associated with another role, subject or mode")
            if episode["exit"] is not None:
                raise ValueError("episode has exited; record a new episode")
        elif policy is not None:
            for item in episodes.values():
                if item["exit"] is None and all(item[key] == event[key] for key in ("role", "subject", "cause")):
                    raise ValueError(f"episode {item['episode']} is still active for this decision scope")
        if deadline <= recorded_at:
            raise ValueError("review deadline must be in the future")
        append(history_home, text, event)
        return event


def close(home: Path, args: argparse.Namespace) -> dict:
    commission_home = home
    home = operation_history_home(commission_home, args)
    with writer(home):
        text, decisions, _ = load(home)
        if args.id not in decisions:
            raise ValueError(f"unknown decision: {args.id}")
        decision = decisions[args.id]
        if decision.get("commission_id") is not None and decision["commission_id"] != commission_home.name:
            raise ValueError("decision belongs to a different commission")
        check_path = Path(os.path.abspath(args.check_receipt.expanduser())) if args.check_receipt else None
        outcome = {
            "outcome": args.outcome,
            "proof": [str(check_path)] if check_path else args.proof,
            **measurements({"active_seconds": args.active_seconds, "cost_usd": args.cost_usd}),
        }
        kind = "research-desk-reach" if check_path else "manager-attestation"
        previous = decision["receipt"]
        if previous is not None:
            previous_kind = previous.get("verification", {}).get("kind", "manager-attestation")
            if previous_kind == kind and all(previous[key] == value for key, value in outcome.items()):
                return previous
            raise ValueError(f"decision already has a different outcome: {args.id}")
        checked_at = now()
        if check_path is not None:
            if "gate" not in decision:
                raise ValueError("decision had no bound Reach gate")
            verification = check_gate_receipt(decision, check_path, checked_at)
        else:
            verification = {"kind": kind, "progress": False}
        event = {"event": "outcome", "id": args.id, "recorded_at": checked_at.isoformat(),
                 "verification": verification, **outcome}
        if decision.get("commission_id") is not None:
            event["commission_id"] = decision["commission_id"]
        append(home, text, event)
        return event


def review_episode(home: Path, args: argparse.Namespace) -> dict:
    commission_home = home
    home = operation_history_home(commission_home, args)
    with writer(home):
        text, decisions, episodes = load(home)
        episode = episodes.get((commission_home.name, args.episode))
        if episode is None and home == commission_home:
            episode = episodes.get((None, args.episode))
        if episode is None:
            raise ValueError(f"unknown episode: {args.episode}")
        if episode.get("commission_id") is not None and episode["commission_id"] != commission_home.name:
            raise ValueError("episode belongs to a different commission")
        if args.reviewed_deadline != parse_time(episode["review_by"]):
            raise ValueError(f"review deadline changed; current deadline is {episode['review_by']}")
        recorded_at = now()
        event = {"id": args.episode, "reviewed_deadline": args.reviewed_deadline.isoformat()}
        if args.command == "renew":
            prior_events = episode["renewals"]
            previous = next((row for row in prior_events
                             if row["reviewed_deadline"] == event["reviewed_deadline"]), None)
            assessed_at = parse_time(previous["recorded_at"]) if previous else recorded_at
            deadline, evidence = args.review_by, list(args.evidence or [])
            if args.observations:
                entry = next(row for row in decisions.values()
                             if row["episode"] == args.episode
                             and row.get("commission_id") == episode.get("commission_id"))
                probe = prior_probe(decisions, subject=episode["subject"], cause=entry["cause"], before=assessed_at)
                path, policy = bind_policy(
                    args.observations, episode["subject"], assessed_at, prior_probe=probe,
                    retained_policy=(previous or {}).get("policy"),
                )
                if policy["mode"] != episode["mode"]:
                    raise ValueError("assessment changed mode; exit the episode before starting another")
                deadline = deadline_for(policy, deadline)
                evidence.append(path)
                event["policy"] = policy
            elif episode["policy_bound"] and not (previous and "policy" not in previous):
                raise ValueError("renewing a policy-bound episode requires --observations")
            elif not (deadline and evidence):
                raise ValueError("supply --observations, or explicit review deadline and evidence")
            event.update(event="episode-renewal", review_by=deadline.isoformat(),
                         next_observation=args.next_observation, reason=args.reason, evidence=evidence)
            if not (args.goal_topic and args.goal_workstream):
                raise ValueError("renewal requires --goal-topic and --goal-workstream")
            goal = goal_assignment(model.research_home(args.goal_home), args.goal_topic,
                                   args.goal_workstream, episode["mode"], assessed_at)
            bind_packet_result_contract(commission_home, goal)
            validate_goal_contract_history(decisions, goal)
            previous_dwell = episode.get("dwell")
            if not previous_dwell or previous_dwell.get("goal") != goal["goal"]:
                raise ValueError("episode has no matching retained goal binding")
            if previous_dwell.get("result_contract_revision_sha256") != goal["result_contract"]["revision_sha256"]:
                raise ValueError("episode result-contract revision changed or is unknown")
            if previous_dwell.get("packet_contract_sha256") != goal.get("packet_contract_sha256"):
                raise ValueError("episode packet result-contract snapshot changed")
            actor_scope = supervisor_actor_scope(
                episode.get("actor_kind"), episode.get("actor_run_id"), episode.get("runtime_binding"),
            )
            if previous_dwell.get("actor_scope") != actor_scope:
                raise ValueError("episode supervisor actor identity changed or is unknown")
            step_result = resolve_step(episode, decisions, Path(goal["research_home"]), assessed_at)
            if step_result:
                action = step_result["action"]
                if action != "continue":
                    raise ValueError(f"previous gate {step_result['check']}/{step_result['target']} "
                                     f"is {step_result['state']}; {action} before further optimization")
                event["step_result"] = step_result
            if args.progress_decision:
                source = decisions.get(args.progress_decision)
                if source and (source["episode"], source.get("commission_id")) != (args.episode, episode.get("commission_id")):
                    raise ValueError("progress receipt belongs to another episode or commission")
                previous_check = max(
                    [parse_time(episode["started_at"]), *[
                        parse_time(row["recorded_at"]) for row in episode["renewals"]
                    ]]
                )
                progress = progress_receipt(decisions, args.progress_decision, goal=goal, after=previous_check)
            else:
                progress = None
            discriminator = continuation_step(
                goal, args.next_step_check, args.next_step_target, args.next_step_on_pass,
                args.next_step_on_fail, args.next_step_on_unknown,
            )
            if episode["mode"] == "optimize":
                if bool(progress) == bool(discriminator):
                    raise ValueError("Optimize continuation requires exactly one fresh progress receipt or a decision-discriminating next step")
                if discriminator:
                    for previous in reversed(episode["renewals"]):
                        prior = previous.get("dwell") or {}
                        if prior.get("progress"):
                            break
                        step = prior.get("next_step")
                        if step and (step["check"], step["target"]) == (discriminator["check"], discriminator["target"]):
                            raise ValueError("gate already tested; supply verified progress or a different gate or target")
                if progress and args.progress_decision in used_progress_decisions(episodes):
                    raise ValueError("progress receipt was already used for a continuation")
            elif progress or discriminator:
                raise ValueError("progress continuation and discriminators are only valid for Optimize episodes")
            event["next_step"] = discriminator
            parent_state = parent_state_bounds(commission_home)
            dwell = authorize_goal_dwell(
                home, decisions, episodes, goal=goal, mode=episode["mode"], now_at=recorded_at,
                requested_deadline=deadline, parent_state=parent_state, renewing=True, progress=progress,
                discriminator=discriminator,
                actor_scope=actor_scope,
                current_episode=args.episode,
            )
            deadline = parse_time(dwell["review_by"])
            event["review_by"] = deadline.isoformat()
            event["dwell"] = dwell
        else:
            event.update(event="episode-exit", outcome=args.outcome, proof=args.proof)
            prior_events = [episode["exit"]] if episode["exit"] is not None else []
        for previous in prior_events:
            if previous == {**event, "recorded_at": previous["recorded_at"]}:
                return previous
        if episode["exit"] is not None:
            raise ValueError("episode has already exited")
        if event["reviewed_deadline"] != episode["review_by"]:
            raise ValueError(f"review deadline changed; current deadline is {episode['review_by']}")
        if args.command == "renew" and deadline <= max(recorded_at, args.reviewed_deadline):
            raise ValueError("new review deadline must be in the future and extend the current deadline")
        event["recorded_at"] = recorded_at.isoformat()
        if episode.get("commission_id") is not None:
            event["commission_id"] = episode["commission_id"]
        append(home, text, event)
        return event


def missing_assignment_decisions(home: Path, decisions: dict) -> list[dict]:
    """Compare planned owners with decisions on this exact commission and contract.

    An assignment alone proves neither launch nor progress. Give the manager the
    fixed arguments and leave the judgment and evidence to the actual actor.
    """
    packet = json.loads((home / "PACKET.json").read_text(encoding="utf-8"))
    if packet.get("commission_id") != home.name or packet.get("schema") != "research-desk.packet/v1":
        raise ValueError("commission PACKET.json identity does not match its home")
    covered = {(row.get("subject"), (row.get("dwell") or {}).get("goal"),
                (row.get("dwell") or {}).get("packet_contract_sha256"))
               for row in decisions.values() if row.get("commission_id") == home.name}
    missing = []
    for row in packet.get("plan", {}).get("rows", []):
        owner, topic, ws = row.get("owner"), row.get("topic"), row.get("ws")
        if not all(isinstance(item, str) and IDENTIFIER.fullmatch(item) for item in (owner, topic, ws)):
            continue
        contract = row.get("result_contract") or {}
        key = (owner, f"topic:{topic}/{ws}", contract.get("snapshot_sha256"))
        if key in covered and key[2]:
            continue
        missing.append({"subject": owner, "goal": key[1],
                        "record_args": ["--subject", owner, "--goal-topic", topic, "--goal-workstream", ws]})
    return missing


def query(home: Path, args: argparse.Namespace) -> dict:
    commission_home = home
    root_read = getattr(args, "commission_history", False)
    if root_read:
        if args.last_sweep or args.history_actor_run_id or home.parent.name != "cohorts":
            raise ValueError("commission history requires a cohort without a live sweep or actor override")
        root = home.parent.parent.resolve()
        if args.goal_home and model.research_home(args.goal_home).resolve() != root:
            raise ValueError("commission history belongs to a different research home")
        binding = runtime_binding(home)
        if binding["state"] == "exact_managed_run":
            try:
                home = actor_history_home(root, binding["managed_run_id"], create=False)
            except argparse.ArgumentTypeError as exc:
                raise ValueError("commission has an invalid managed root UUID") from exc
        elif binding["state"] != "exact_native_thread":
            raise ValueError("commission history requires an exact launch binding")
    elif args.history_actor_run_id is not None:
        home = actor_history_home(model.research_home(args.goal_home), args.history_actor_run_id, create=False)
    else:
        home = operation_history_home(home, args, require_managed_identity=False)
    commission_id = args.commission_id or (commission_home.name if root_read else None)
    if commission_id is not None and commission_id != commission_home.name:
        raise ValueError("query commission ID does not match its commission context")
    # The charter's wake query belongs to its commission. Keep actor-wide
    # accounting for dwell, including work in other commissions.
    if (commission_id is None and commission_home.parent.name == "cohorts"
            and (args.episode is not None or args.last_sweep is not None)):
        commission_id = commission_home.name
    _, decisions, episodes = load(home)
    checked_at = now()
    rows = []
    cause_episodes = defaultdict(set)
    all_views = {}
    views = {}
    selected_keys = []
    observed = False
    filters = {"subject": args.subject, "mode": args.mode, "role": args.role}
    for key, episode in episodes.items():
        selected = not any(value and value != episode[key] for key, value in filters.items())
        selected &= not args.episode or episode["episode"] == args.episode
        # Actor ledgers span commissions. Only evidence in the requested
        # commission establishes coverage, before display filters apply.
        in_scope = (commission_id is None or episode.get("commission_id") == commission_id
                    or (home == commission_home and episode.get("commission_id") is None))
        observed |= in_scope
        selected &= in_scope
        exit_event = episode["exit"]
        exited_at = exit_event["recorded_at"] if exit_event else None
        started_at = episode["started_at"]
        end = parse_time(exited_at) if exited_at else checked_at
        last_review = exit_event or (episode["renewals"][-1] if episode["renewals"] else None)
        renewal_lags = [
            max(0.0, (parse_time(row["recorded_at"]) - parse_time(row["reviewed_deadline"])).total_seconds())
            for row in episode["renewals"]
        ]
        review_extension_seconds = sum(
            (parse_time(row["review_by"]) - parse_time(row["reviewed_deadline"])).total_seconds()
            for row in episode["renewals"]
        )
        final_lag = max(0.0, (end - parse_time(episode["review_by"])).total_seconds())
        all_views[key] = {
            **episode,
            "first_decision_at": started_at,
            "last_event_at": last_review["recorded_at"] if last_review else started_at,
            "open_decisions": 0,
            "status": "exited" if exit_event else "active",
            "exited_at": exited_at,
            "elapsed_seconds": (end - parse_time(started_at)).total_seconds(),
            "review_lag_seconds": sum(renewal_lags) + final_lag,
            "renewal_count": len(episode["renewals"]),
            "review_extension_seconds": review_extension_seconds,
            "overdue": exit_event is None and parse_time(episode["review_by"]) <= checked_at,
        }
        if selected:
            if not exit_event and episode["renewals"]:
                result = resolve_step(episode, decisions, model.research_home(args.goal_home), checked_at)
                if result:
                    all_views[key]["step_result"] = result
            selected_keys.append(key)
    views = {key: all_views[key] for key in selected_keys if key in all_views}
    for row in decisions.values():
        key = (row.get("commission_id"), row["episode"])
        episode = all_views.get(key)
        if episode is None or key not in views:
            continue
        receipt = row["receipt"]
        started_at = parse_time(row["recorded_at"])
        ended_at = parse_time(receipt["recorded_at"]) if receipt else checked_at
        last_event = ended_at if receipt else started_at
        if last_event > parse_time(episode["last_event_at"]):
            episode["last_event_at"] = last_event.isoformat()
        episode["open_decisions"] += receipt is None
        if args.open_only and receipt is not None:
            continue
        cause_episodes[row["cause"]].add(key)
        rows.append({
            **row,
            "elapsed_seconds": (ended_at - started_at).total_seconds(),
            "overdue": receipt is None and parse_time(row["review_by"]) <= checked_at,
        })
    pending = [(parse_time(row["review_by"]), row["subject"]) for row in rows if row["receipt"] is None]
    for episode in views.values():
        if episode["status"] != "active":
            continue
        deadline = parse_time(episode["review_by"])
        step = episode.get("step_result")
        # Wake the manager on a closed branch, without moving the retained
        # deadline used for renewal and lag accounting. Pending is not a stop.
        if step and step.get("closed_at") and step["action"] in ("route", "stop"):
            deadline = min(deadline, parse_time(step["closed_at"]))
        pending.append((deadline, episode["subject"]))
    next_review = min((deadline for deadline, _ in pending), default=None)
    due_subjects = sorted({subject for deadline, subject in pending if deadline <= checked_at})
    visible_episodes = [episode for episode in views.values()
                        if not args.open_only or episode["exit"] is None or episode["open_decisions"]]
    result = {
        "home": str(home),
        "checked_at": checked_at.isoformat(),
        "history_state": "observed" if observed else "unobserved",
        "next_review_by": next_review.isoformat() if next_review else None,
        "next_review_subjects": sorted({subject for deadline, subject in pending if deadline == next_review}),
        "due_subjects": due_subjects,
        "decisions": rows,
        "episodes": visible_episodes,
        "mode_metrics": mode_metrics(visible_episodes, rows),
        "mode_dwell": mode_dwell_metrics(list(all_views.values()), checked_at, model.research_home(args.goal_home)),
        "repeated_mode_dwell": repeated_mode_dwell(list(all_views.values()), decisions, visible_episodes),
        "repeated_causes": {
            cause: len(ids) for cause, ids in sorted(cause_episodes.items()) if len(ids) > 1
        },
    }
    if root_read and not any(filters.values()) and not args.episode:
        result["without_decision"] = [{"subject": r["subject"], "goal": r["goal"]}
                                      for r in missing_assignment_decisions(commission_home, decisions)]
    if args.last_sweep:
        if args.last_sweep > checked_at:
            raise ValueError("last sweep is in the future")
        sweep_at = args.last_sweep + timedelta(hours=1)
        result["review_schedule"] = {
            "sweep_due": sweep_at <= checked_at,
            "next_sweep_by": sweep_at.isoformat(),
            "wake_by": min(sweep_at, next_review or sweep_at).isoformat(),
            "due_subjects": due_subjects,
        }
        if (commission_home.parent.name == "cohorts" and not args.history_actor_run_id
                and not any(filters.values()) and not args.episode):
            binding = runtime_binding(commission_home)
            if ((home == commission_home and binding["state"] == "exact_native_thread")
                    or home.name == binding.get("managed_run_id")):
                missing = missing_assignment_decisions(commission_home, decisions)
                if missing:
                    result["review_schedule"]["without_decision"] = missing
                    prefix = shlex.join(["python3", "-I", str(Path(__file__).resolve()), "record",
                                         "--home", str(commission_home), "--goal-home", str(commission_home.parent.parent)])
                    result["review_schedule"]["record_template"] = (
                        prefix + ' --role research-manager <record_args> [--subject-run-id UUID]'
                        ' --episode <stable-id> --id <decision-id> --cause <cause-id> --mode <mode>'
                        ' --reason "<gap>" --evidence "<source>" --action "<direction given>"'
                        ' --next-observation "<test of effect>" --exit-condition "<observable result>" --review-by <UTC>'
                    )
        # Historical reads cannot offer a live manager action. The arm
        # operation rechecks the full, unfiltered schedule before parking.
        if (not args.history_actor_run_id and home != commission_home and next_review
                and min(next_review, sweep_at) > checked_at and not any(filters.values()) and not args.episode):
            import closeout

            launch, _ = closeout.read_record(commission_home / "LAUNCH.json")
            if (closeout.managed_goal_step(launch, commission_id, "opencode")
                    and launch["managed_run_id"] == home.name):
                command = shlex.join(["python3", "-I", str(Path(__file__).resolve()), "arm-review",
                                      "--home", str(commission_home), "--goal-home", str(commission_home.parent.parent)])
                result["review_schedule"]["when_idle"] = {
                    "command": command, "confirmation": "park_confirmed",
                }
    return result


def wake_brief(view: dict) -> dict:
    """Keep actionable open work and its exact drill-down keys without copying proof histories."""
    def select(row, fields):
        return {key: row[key] for key in fields if row.get(key) is not None}

    shared = ("commission_id", "episode", "subject", "subject_run_id", "mode", "review_by", "overdue")
    episodes = []
    for episode in view["episodes"]:
        row = select(episode, shared + ("actor_run_id", "role", "status", "open_decisions", "renewal_count",
                                        "step_result", "next_observation", "exit_condition"))
        row.update(select(episode.get("dwell") or {}, ("goal", "result_contract_revision_sha256")))
        episodes.append(row)
    decisions = []
    for decision in view["decisions"]:
        row = select(decision, shared + ("id", "cause", "action", "next_observation", "exit_condition"))
        if decision.get("gate"):
            row["gate"] = select(decision["gate"], ("topic", "workstream", "check", "target"))
        decisions.append(row)
    summary = select(view, ("history_state", "checked_at", "home", "review_schedule", "next_review_by",
                            "next_review_subjects", "due_subjects", "mode_dwell", "repeated_mode_dwell",
                            "repeated_causes"))
    return {**summary, "episodes": episodes, "decisions": decisions}


def mode_dwell_metrics(episodes: list, checked_at: datetime, research_home: Path) -> list:
    """Cumulative wall dwell by exact actor, goal and mode; effort/cost stay separate."""
    groups = defaultdict(list)
    for episode in episodes:
        dwell = episode.get("dwell")
        if dwell and dwell.get("goal"):
            groups[dwell["goal"], episode["mode"], dwell.get("actor_scope")].append(episode)
    result = []
    legacy_groups = defaultdict(list)
    for episode in episodes:
        if not episode.get("dwell"):
            legacy_groups[episode["role"], episode["mode"]].append(episode)
    for (role, mode), group in sorted(legacy_groups.items()):
        elapsed = sum(max(0, int((
            (parse_time(row["exited_at"]) if row["exited_at"] else checked_at)
            - parse_time(row["started_at"])
        ).total_seconds())) for row in group)
        result.append({
            "goal": "unknown", "role": role, "mode": mode, "episodes": len(group),
            "elapsed_seconds": elapsed, "allocation_seconds": None, "remaining_seconds": None,
            "fallback_used": None, "overdue": any(row["overdue"] for row in group),
            "overrun_seconds": None, "allocation_state": "unknown",
            "allocation_hashes": [], "reason": "legacy_goal_binding_missing",
        })
    for (goal, mode, actor_scope), group in sorted(groups.items(), key=lambda item: (item[0][0], item[0][1], item[0][2] or "")):
        elapsed = sum(max(0, int((
            (parse_time(row["exited_at"]) if row["exited_at"] else checked_at)
            - parse_time(row["started_at"])
        ).total_seconds())) for row in group)
        if actor_scope is None:
            result.append({
                "goal": goal, "role": None, "mode": mode, "actor_scope": None, "episodes": len(group),
                "elapsed_seconds": elapsed, "allocation_seconds": None, "remaining_seconds": None,
                "fallback_used": None, "overdue": any(row["overdue"] for row in group),
                "overrun_seconds": None, "allocation_state": "unknown", "allocation_hashes": [],
                "reason": "actor_identity_unknown",
            })
            continue
        source = group[-1]["dwell"]
        allocation, allocation_hash, allocation_state = current_mode_allocation(
            research_home, source["topic"], source["workstream"], mode,
        )
        active = [row for row in group if row["status"] == "active"]
        fallback = any(row["dwell"].get("fallback_used", False) for row in group)
        overrun = max(0, elapsed - allocation) if allocation is not None else None
        result.append({
            "goal": goal, "role": None, "mode": mode, "actor_scope": actor_scope,
            "episodes": len(group), "elapsed_seconds": elapsed,
            "allocation_seconds": allocation,
            "remaining_seconds": max(0, allocation - elapsed) if allocation is not None else None,
            "fallback_used": fallback,
            "overdue": any(row["overdue"] for row in active) or (overrun is not None and overrun > 0),
            "overrun_seconds": overrun,
            "allocation_state": allocation_state,
            "allocation_hash": allocation_hash,
        })
    return result


def current_mode_allocation(research_home: Path, topic_name: str, workstream_id: str, mode: str):
    """Re-read the authoritative allocation for query; never rely on a stale caller cap."""
    try:
        topic = model.Topic(research_home.resolve(), topic_name)
        if topic.problems:
            return None, None, "unknown"
        workstream = next((row for row in topic.model["workstreams"] if row["id"] == workstream_id), None)
        if workstream is None:
            return None, None, "unknown"
        allocation = workstream.get("mode_dwell")
        seconds = allocation.get("seconds", {}).get(mode) if allocation else None
        digest = hashlib.sha256(json.dumps(
            {"goal": f"topic:{topic_name}/{workstream_id}", "mode_dwell": allocation},
            sort_keys=True, separators=(",", ":"),
        ).encode()).hexdigest()
        return seconds, digest, "known" if seconds is not None else "unallocated"
    except (OSError, KeyError, TypeError, ValueError):
        return None, None, "unknown"


def mode_metrics(episodes: list, rows: list) -> list:
    mode_episodes, outcomes = defaultdict(list), defaultdict(list)
    for episode in episodes:
        mode_episodes[episode["role"], episode["mode"]].append(episode)
    for row in rows:
        if row["receipt"] is not None:
            outcomes[row["role"], row["mode"]].append(row["receipt"])
    result = []
    for (role, mode), group in sorted(mode_episodes.items()):
        closed = outcomes[role, mode]
        gates = [outcome["verification"] for outcome in closed
                 if (outcome.get("verification") or {}).get("kind") == "research-desk-reach"]
        totals = {}
        for metric in ("active_seconds", "cost_usd"):
            values = [outcome[metric] for outcome in closed if outcome.get(metric) is not None]
            totals[metric] = {"observed_total": sum(values) if values else None,
                              "with_measurement": len(values), "closed_decisions": len(closed)}
        result.append({
            "role": role, "mode": mode, "episodes": len(group),
            "active_episodes": sum(row["status"] == "active" for row in group),
            "overdue_episodes": sum(row["overdue"] for row in group),
            "episode_seconds_sum": sum(row["elapsed_seconds"] for row in group),
            "review_lag_seconds_sum": sum(row["review_lag_seconds"] for row in group),
            "renewal_count": sum(row["renewal_count"] for row in group),
            "review_extension_seconds_sum": sum(row["review_extension_seconds"] for row in group),
            "outcomes": {
                "closed": len(closed),
                "verified_pass": sum(gate.get("state") == "pass" for gate in gates),
                "verified_fail": sum(gate.get("state") == "fail" for gate in gates),
                "verified_progress": sum(gate.get("state") == "pass" and gate.get("progress") is True for gate in gates),
                "without_verified_gate": len(closed) - len(gates),
            },
            **totals,
        })
    return result


def repeated_mode_dwell(episodes: list, decisions: dict, visible_episodes: list | None = None) -> list:
    """Summarize elapsed episode dwell for causes recurring across episodes.

    Cause attribution is the episode's primary cause: the cause on its first
    decision. Follow-up decisions do not create extra episodes or recurrence.
    """
    # In open-only views, visibility chooses which groups are relevant, while
    # totals still include prior episodes matching those groups.
    visible_episodes = episodes if visible_episodes is None else visible_episodes
    visible_keys = {
        ((episode.get("dwell") or {}).get("actor_scope"), episode["role"], episode["subject"],
         episode["cause"], episode["mode"])
        for episode in visible_episodes
    }
    groups = defaultdict(list)
    episode_keys = {(episode.get("commission_id"), episode["episode"]) for episode in episodes}
    for episode in episodes:
        key = ((episode.get("dwell") or {}).get("actor_scope"), episode["role"], episode["subject"],
               episode["cause"], episode["mode"])
        if key in visible_keys:
            groups[key].append(episode)

    decisions_by_episode = defaultdict(list)
    for decision in decisions.values():
        key = (decision.get("commission_id"), decision["episode"])
        if key in episode_keys:
            decisions_by_episode[key].append(decision)

    result = []
    for (actor_scope, role, subject, cause, mode), group in sorted(
        groups.items(), key=lambda item: tuple(value or "" for value in item[0]),
    ):
        if len(group) < 2:
            continue
        closed = [decision["receipt"]
                  for episode in group
                  for decision in decisions_by_episode[(episode.get("commission_id"), episode["episode"])]
                  if decision["receipt"] is not None]
        measured_active = [receipt["active_seconds"] for receipt in closed
                           if receipt.get("active_seconds") is not None]
        result.append({
            "role": role,
            "subject": subject,
            "actor_scope": actor_scope,
            "primary_cause": cause,
            "mode": mode,
            "episodes": len(group),
            "active_episodes": sum(episode["status"] == "active" for episode in group),
            "exited_episodes": sum(episode["status"] == "exited" for episode in group),
            "overdue_episodes": sum(episode["overdue"] for episode in group),
            "episode_seconds_sum": sum(episode["elapsed_seconds"] for episode in group),
            "review_lag_seconds_sum": sum(episode["review_lag_seconds"] for episode in group),
            "renewal_count": sum(episode["renewal_count"] for episode in group),
            "review_extension_seconds_sum": sum(episode["review_extension_seconds"] for episode in group),
            "active_seconds": {
                "observed_total": sum(measured_active) if measured_active else None,
                "with_measurement": len(measured_active),
                "closed_decisions": len(closed),
            },
        })
    return result


def render_query(view: dict) -> str:
    lines = [f"Supervision · {view['home']}", f"Observed at {view['checked_at']}"]
    if view["history_state"] == "unobserved":
        return "\n".join([*lines, "No retained supervision history."])
    if not view["mode_metrics"]:
        return "\n".join([*lines, "No decisions or episodes match this view."])

    def measured(metric: dict, render) -> str:
        value = metric["observed_total"]
        coverage = f"{metric['with_measurement']}/{metric['closed_decisions']}"
        return f"{render(value) if value is not None else 'unknown'} ({coverage})"

    table = [("Role", "Mode", "Episodes", "Active", "Overdue", "Dwell/late min", "Renewals",
              "Granted h", "Gate pass/fail", "New progress", "Active min", "Cost USD")]
    for row in view["mode_metrics"]:
        outcomes = row["outcomes"]
        table.append((
            row["role"], row["mode"], str(row["episodes"]), str(row["active_episodes"]),
            str(row["overdue_episodes"]),
            f"{row['episode_seconds_sum'] / 60:.1f}/{row['review_lag_seconds_sum'] / 60:.1f}",
            str(row["renewal_count"]), f"{row['review_extension_seconds_sum'] / 3600:.2f}",
            f"{outcomes['verified_pass']}/{outcomes['verified_fail']}", str(outcomes["verified_progress"]),
            measured(row["active_seconds"], lambda seconds: f"{seconds / 60:.1f}"),
            measured(row["cost_usd"], lambda dollars: f"{dollars:.2f}"),
        ))
    widths = [max(map(len, column)) for column in zip(*table)]
    lines.extend("  ".join(cell.ljust(width) for cell, width in zip(row, widths)).rstrip() for row in table)
    lines.append("Renewals and granted review time show extensions across episodes. Dwell and late time are elapsed; effort and cost are measured/closed decisions.")
    if view.get("mode_dwell"):
        lines.append("Goal mode allowance · actor / goal / mode / elapsed s / allocated s / remaining s / fallback / overdue / overrun s")
        for row in view["mode_dwell"]:
            lines.append(
                f"{row.get('actor_scope') or 'unknown'} / {row['goal']} / {row['mode']} / {row['elapsed_seconds']} / "
                f"{row['allocation_seconds'] if row['allocation_seconds'] is not None else 'unknown'} / "
                f"{row['remaining_seconds'] if row['remaining_seconds'] is not None else 'unknown'} / "
                f"{row['fallback_used']} / {row['overdue']} / "
                f"{row['overrun_seconds'] if row['overrun_seconds'] is not None else 'unknown'}"
            )
    if view["repeated_mode_dwell"]:
        lines.append("Repeated primary-cause dwell · actor / role / subject / cause / mode / episodes / active / dwell min / late min / active-agent seconds")
        for row in view["repeated_mode_dwell"]:
            active = row["active_seconds"]
            coverage = f"{active['with_measurement']}/{active['closed_decisions']}"
            seconds = active["observed_total"]
            rendered = f"{seconds:.1f} ({coverage})" if seconds is not None else f"unknown ({coverage})"
            actor = row["actor_scope"] or "unknown"
            if len(actor) > 32:
                actor = actor[:29] + "..."
            lines.append(
                f"{actor} / {row['role']} / {row['subject']} / {row['primary_cause']} / {row['mode']} / "
                f"{row['episodes']} / {row['active_episodes']} / "
                f"{row['episode_seconds_sum'] / 60:.1f} / "
                f"{row['review_lag_seconds_sum'] / 60:.1f} / {rendered}"
            )
        lines.append("Repeated groups use the episode's primary cause (its first decision); active time is measured closed-decision effort.")
    for episode in view["episodes"]:
        if result := episode.get("step_result"):
            outcome = f"{result['state']} → {result['action']}"
            if result["state"] == "pending":
                outcome = f"pending (unknown → {result['on_unknown']} at review)"
            lines.append(f"{episode['episode']} · {result['check']}/{result['target']} {outcome}")
    lines.append(f"Next review   {view['next_review_by'] or 'none pending'}")
    overdue = sorted({row["subject"] for section in ("decisions", "episodes") for row in view[section]
                      if row["overdue"]})
    if overdue:
        lines.append("Overdue   " + ", ".join(overdue))
    return "\n".join(lines)


def arm_review(home: Path, args: argparse.Namespace) -> dict:
    """Park the authenticated OpenCode manager on its next retained review."""
    import closeout

    root = model.research_home(args.goal_home).resolve()
    actor = verified_actor_run_id(None)
    binding = runtime_binding(home)
    if not actor or binding.get("managed_run_id") != actor:
        raise ValueError("only the authenticated commission manager can arm its review")
    spec = closeout.packet_spec(root, home.name)
    launch, _ = closeout.read_record(home / "LAUNCH.json")
    if (spec.get("manager_runner") != "opencode" or spec.get("manager_runtime") != "agent-manager"
            or not closeout.managed_goal_step(launch, home.name, "opencode")
            or launch.get("managed_run_id") != actor or launch.get("superseded_by")
            or any((home / name).exists() for name in ("CLOSEOUT.json", "SETTLEMENT.json"))):
        raise ValueError("expected an open, verified managed OpenCode launch")
    commission = {"id": home.name}
    started, end = closeout.launch_boundary(root, commission, spec)
    if not started or not end:
        raise ValueError("launch has no verified allowance")
    bounds = parent_state_bounds(home)
    view = query(home, argparse.Namespace(
        history_actor_run_id=actor, commission_id=home.name, goal_home=root,
        subject=None, mode=None, role=None, episode=None, open_only=True, last_sweep=bounds["last_sweep"],
    ))
    if view["history_state"] != "observed" or not view["next_review_by"]:
        return {"state": "no_pending"}
    lead = timedelta(minutes=30)
    if spec.get("closeout"):
        lead = min(lead, (end - started) / 4)
    wake = min(parse_time(view["review_schedule"]["wake_by"]), bounds["next_observation"],
               min(end, bounds["allowance_end"]) - lead)
    if spec.get("closeout"):
        midpoint, _ = closeout.midpoint_boundary(started, end)
        targets = spec.get("landing_targets")
        if (now() < midpoint or not isinstance(targets, list) or not targets
                or not all(isinstance(t, dict) and closeout.midpoint_passed(root, commission, spec, t)
                           for t in targets)):
            wake = min(wake, midpoint)
    if wake <= now():
        return {"state": "review_due", "wake_by": wake.isoformat(), "subjects": view["due_subjects"]}

    # The key is the review instant. The expiry only bounds the waiter's
    # failure path. Agent Manager owns turn shutdown and restart recovery.
    key = wake.astimezone(timezone.utc).isoformat().replace("+00:00", "Z")
    command = ["agent-manager", "run", "park", actor, "--producer", "review-timer", "--key", key,
               "--deadline-unix", str(math.ceil((wake + lead).timestamp())), "--json"]
    try:
        result = subprocess.run(command, text=True, capture_output=True, check=True, timeout=30)
        reply = json.loads(result.stdout)
        run = reply["run"]
        handle = run["await_handle"]
        if (reply.get("success") is True and not reply.get("refused") and run["id"] == actor
                and run["status"] == "RUN_STATUS_PARKED" and run["session_id"] == launch["managed_session_id"]
                and handle["producer"] == "review-timer"
                and handle["key"] == key):
            return {"state": "park_confirmed", "run_id": actor, "producer": "review-timer", "key": key}
    except (OSError, subprocess.SubprocessError, ValueError, KeyError, TypeError):
        pass
    raise ValueError(f"park unconfirmed; check agent-manager run get {actor} --json before any retry")


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    for name, handler in (("record", record), ("close", close), ("query", query),
                          ("renew", review_episode), ("exit", review_episode), ("arm-review", arm_review)):
        command = commands.add_parser(name)
        command.add_argument("--home", type=Path, required=True, help="acting manager's home")
        command.set_defaults(handler=handler)
    commands.choices["arm-review"].add_argument("--goal-home", type=Path, help="Research Desk root")
    decision = commands.choices["record"]
    decision.add_argument("--id", type=identifier, help="stable retry key, generated when omitted")
    decision.add_argument("--subject-run-id", type=canonical_uuid,
                          help="exact Agent Manager run ID for this direct report")
    decision.add_argument("--actor-run-id", type=canonical_uuid,
                          help="optional assertion of the acting supervisor's Agent Manager run ID; verified from the ambient identity token when present")
    for name in ("role", "subject", "episode", "cause"):
        decision.add_argument(f"--{name}", type=identifier, required=True)
    decision.add_argument("--mode", choices=MODES)
    for name in ("reason", "next-observation", "exit-condition", "action"):
        decision.add_argument(f"--{name}", type=nonempty, required=True)
    decision.add_argument("--evidence", action="append", type=nonempty)
    decision.add_argument("--review-by", type=parse_time)
    decision.add_argument("--observations", type=Path, help="assess and bind a sourced observation packet")
    decision.add_argument("--override-reason", type=nonempty)
    decision.add_argument("--incident-owner", type=identifier, help="owner of a confirmed scenario incident")
    decision.add_argument("--gate-topic", type=nonempty, help="topic of an optional bound Reach gate")
    decision.add_argument("--gate-check", type=identifier)
    decision.add_argument("--gate-target", type=nonempty)
    decision.add_argument("--research-home", type=Path, help="owning research home for the bound Reach gate")
    decision.add_argument("--goal-home", type=Path, help="research home containing the goal's MODEL.json")
    decision.add_argument("--goal-topic", type=identifier, help="topic that owns the supervised goal")
    decision.add_argument("--goal-workstream", type=identifier, help="workstream that owns the supervised goal")
    decision.add_argument("--progress-decision", type=identifier,
                          help="verified goal-relevant decision receipt authorizing continuation")
    outcome = commands.choices["close"]
    outcome.add_argument("--goal-home", type=Path, help="configured Research Desk root for commission and actor history")
    outcome.add_argument("--id", type=identifier, required=True)
    outcome.add_argument("--outcome", type=nonempty, required=True)
    proof = outcome.add_mutually_exclusive_group(required=True)
    proof.add_argument("--proof", action="append", type=nonempty,
                       help="manager-attested evidence reference")
    proof.add_argument("--check-receipt", type=Path, help="standard receipt produced by model_checks.py run")
    outcome.add_argument("--active-seconds", type=float)
    outcome.add_argument("--cost-usd", type=float)
    for name in ("renew", "exit"):
        command = commands.choices[name]
        command.add_argument("--episode", type=identifier, required=True)
        command.add_argument("--reviewed-deadline", type=parse_time, required=True,
                             help="review_by from the active episode")
        if name == "exit":
            command.add_argument("--goal-home", type=Path, help="configured Research Desk root for commission and actor history")
    renew = commands.choices["renew"]
    renew.add_argument("--review-by", type=parse_time)
    renew.add_argument("--next-observation", type=nonempty, required=True)
    renew.add_argument("--reason", type=nonempty, required=True)
    renew.add_argument("--evidence", action="append", type=nonempty)
    renew.add_argument("--observations", type=Path)
    renew.add_argument("--goal-home", type=Path, help="research home containing the goal's MODEL.json")
    renew.add_argument("--goal-topic", type=identifier, help="topic that owns the supervised goal")
    renew.add_argument("--goal-workstream", type=identifier, help="workstream that owns the supervised goal")
    renew.add_argument("--progress-decision", type=identifier,
                       help="verified goal-relevant decision receipt authorizing continuation")
    renew.add_argument("--next-step-check", type=identifier,
                       help="parent-contract gate to observe as the next Optimize discriminator")
    renew.add_argument("--next-step-target", type=nonempty,
                       help="exact parent-contract gate target for the next Optimize discriminator")
    for flag, help_text in (
        ("on-pass", "action if the named gate passes"),
        ("on-fail", "action if the named gate fails"),
        ("on-unknown", "action if the named gate is unknown"),
    ):
        renew.add_argument(f"--next-step-{flag}", choices=("continue", "route", "stop"), help=help_text)
    exit_command = commands.choices["exit"]
    exit_command.add_argument("--outcome", type=nonempty, required=True)
    exit_command.add_argument("--proof", action="append", type=nonempty, required=True,
                              help="reference to evidence verified by the manager")
    view = commands.choices["query"]
    view.add_argument("--commission-history", action="store_true",
                      help="read the exact launch root history without selecting or acting as the ambient writer")
    view.add_argument("--history-actor-run-id", type=canonical_uuid,
                      help="read the canonical per-run actor ledger selected by UUID")
    view.add_argument("--commission-id", type=identifier,
                      help="filter episode and decision rows to this exact commission")
    view.add_argument("--subject", type=identifier)
    view.add_argument("--role", type=identifier)
    view.add_argument("--episode", type=identifier, help="exact retained episode ID")
    view.add_argument("--goal-home", type=Path, help="research home for current goal allocations")
    view.add_argument("--mode", choices=MODES)
    view.add_argument("--open-only", action="store_true")
    view.add_argument("--last-sweep", type=parse_time, help="last full commission sweep from STATE.md")
    view.add_argument("--brief", action="store_true", help="compact JSON for the open manager review schedule")
    view.add_argument("--human", action="store_true", help="render the operator summary instead of JSON")
    args = parser.parse_args()
    if getattr(args, "brief", False) and (not args.open_only or not args.last_sweep or args.human):
        parser.error("--brief requires --open-only and --last-sweep in JSON mode")
    try:
        configured_root = model.research_home(getattr(args, "goal_home", None))
        output = args.handler(commission_context_path(args.home, configured_root), args)
    except (OSError, ValueError) as exc:
        print(f"supervision: {exc}", file=sys.stderr)
        return 1
    if getattr(args, "brief", False):
        output = wake_brief(output)
    print(render_query(output) if getattr(args, "human", False)
          else json.dumps(output, ensure_ascii=False, indent=2))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
