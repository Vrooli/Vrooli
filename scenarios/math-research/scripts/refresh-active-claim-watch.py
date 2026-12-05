#!/usr/bin/env python3
"""Run one governed watch check and retain its receipt in the claim's research home."""

import argparse
from datetime import datetime, timedelta, timezone
import fcntl
from functools import partial
import json
import os
from pathlib import Path
import re
import stat
import subprocess
import tempfile


PROGRAM = "math-research.active-claim-watch"
MAX_ARTIFACT_BYTES = 100_000
RUNTIME_FIELDS = (
    "id", "program_name", "program_digest", "provenance", "completed_at",
    "caller_run_id", "caller_identity_verified",
)


def stamp(now):
    return now.isoformat().replace("+00:00", "Z")


def load_artifact(path):
    try:
        fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    except FileNotFoundError:
        return None
    with os.fdopen(fd, "rb") as stream:
        if not stat.S_ISREG(os.fstat(stream.fileno()).st_mode):
            raise ValueError(f"watch artifact {path.name} must be a regular file")
        data = stream.read(MAX_ARTIFACT_BYTES + 1)
    if len(data) > MAX_ARTIFACT_BYTES:
        raise ValueError(f"watch artifact {path.name} exceeds the read bound")
    artifact = json.loads(data)
    if not isinstance(artifact, dict) or artifact.get("schema_version") != 1:
        raise ValueError(f"watch artifact {path.name} has an unsupported schema")
    return artifact


def write_artifact(path, artifact):
    data = (json.dumps(artifact, ensure_ascii=False, separators=(",", ":")) + "\n").encode("utf-8")
    if len(data) > MAX_ARTIFACT_BYTES:
        raise ValueError("watch artifact exceeds the write bound")
    fd, temporary = tempfile.mkstemp(prefix="." + path.name + ".", dir=path.parent)
    try:
        with os.fdopen(fd, "wb") as stream:
            stream.write(data)
            stream.flush()
            os.fsync(stream.fileno())
        os.replace(temporary, path)
        directory = os.open(path.parent, os.O_RDONLY | os.O_DIRECTORY)
        try:
            os.fsync(directory)
        finally:
            os.close(directory)
    finally:
        Path(temporary).unlink(missing_ok=True)


def receipt_of(artifact):
    return artifact["envelope"].get("signals", {}).get("receipt")


def receipt_filename(receipt_id):
    if not isinstance(receipt_id, str) or not re.fullmatch(r"watch_receipt_[0-9a-f]{64}", receipt_id):
        raise ValueError("retained watch receipt has an invalid locator")
    return receipt_id + ".json"


def prior_artifact(directory, latest):
    prior_id = latest.get("baseline_receipt_id", "")
    if not prior_id:
        return None
    artifact = load_artifact(directory / receipt_filename(prior_id))
    if (artifact is None or artifact.get("scope") != latest["scope"]
            or (receipt_of(artifact) or {}).get("receipt_id") != prior_id):
        raise ValueError("the prior watch receipt is missing or does not match this watch")
    return artifact


def unavailable(reason, status="unavailable"):
    return {}, {
        "program": PROGRAM, "version": "1", "phase": "collect", "status": status,
        "inputs": {}, "signals": {},
        "errors": [{"class": "runtime_unavailable", "detail": reason}],
        "evidence": [],
    }


def run_watch(scope, prior, runtime_instance=""):
    inputs = dict(scope)
    if prior is not None:
        inputs["previous_receipt"] = receipt_of(prior)
        inputs["previous_program_id"] = prior["runtime"]["id"]
    command = ["program-runtime"]
    if runtime_instance:
        command.extend(("--instance", runtime_instance))
    command.extend(("library", "run", PROGRAM, "--json"))
    for key, value in inputs.items():
        command.extend(("--input", key + "=" + json.dumps(value, ensure_ascii=False, separators=(",", ":"))))
    try:
        result = subprocess.run(command, capture_output=True, text=True, timeout=150)
    except subprocess.TimeoutExpired:
        return unavailable("The bounded wait expired before the Runtime response arrived.")
    except OSError:
        return unavailable("The Program Runtime CLI could not be started.")
    try:
        response = json.loads(result.stdout)
        if response.get("terminal") is not True:
            return unavailable("Runtime did not return a terminal execution.")
        execution = response["program"]
        runtime = {key: execution[key] for key in RUNTIME_FIELDS if key in execution}
        if runtime.get("program_name") != PROGRAM or not runtime.get("id") or not runtime.get("program_digest"):
            raise ValueError("runtime execution identity is missing")
        if execution.get("status") != "PROGRAM_STATUS_SUCCEEDED":
            _, envelope = unavailable("The watch program did not complete successfully.")
            return runtime, envelope
        envelope = json.loads(execution["stdout"])
        if envelope.get("program") != PROGRAM or envelope.get("status") not in {
            "ok", "partial", "failed", "unavailable", "refused",
        }:
            raise ValueError("runtime watch envelope identity or status differs")
        receipt = envelope.get("signals", {}).get("receipt")
        if envelope["status"] in {"ok", "partial"} and (
            not isinstance(receipt, dict) or receipt.get("claim_id") != scope["claim_id"]
        ):
            raise ValueError("runtime omitted a receipt for the watched claim")
        return runtime, envelope
    except (KeyError, ValueError, TypeError, AttributeError):
        return unavailable("Program Runtime returned an unavailable or invalid watch response.")


def refresh(directory, scope, minimum_interval, collect=run_watch, now=lambda: datetime.now(timezone.utc)):
    directory = directory.resolve(strict=True)
    latest_path = directory / "latest.json"
    lock_fd = os.open(directory / ".refresh.lock", os.O_CREAT | os.O_RDWR | os.O_NOFOLLOW, 0o600)
    with os.fdopen(lock_fd, "wb") as lease:
        try:
            fcntl.flock(lease, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            return {"status": "already_running", "latest": str(latest_path)}, 0

        previous = load_artifact(latest_path)
        prior = None
        started = now()
        if previous is not None:
            if previous.get("scope") != scope:
                raise ValueError("the state directory already belongs to a different watch scope")
            attempted = datetime.fromisoformat(previous["attempted_at"].replace("Z", "+00:00"))
            if started < attempted + minimum_interval:
                return {"status": "not_due", "latest": str(latest_path), "attempted_at": previous["attempted_at"]}, 0
            prior = prior_artifact(directory, previous)

        runtime, envelope = collect(scope, prior)
        artifact = {
            "schema_version": 1, "scope": scope, "attempted_at": stamp(started),
            "baseline_receipt_id": previous.get("baseline_receipt_id", "") if previous else "",
            "runtime": runtime, "envelope": envelope,
        }
        receipt = receipt_of(artifact)
        if receipt is not None:
            receipt_path = directory / receipt_filename(receipt["receipt_id"])
            artifact["baseline_receipt_id"] = receipt["receipt_id"]
            retained = load_artifact(receipt_path)
            if retained is None:
                write_artifact(receipt_path, artifact)
            elif receipt_of(retained) != receipt or retained.get("scope") != scope:
                raise ValueError("retained receipt content differs from its locator")
        write_artifact(latest_path, artifact)
        summary = {"latest": str(latest_path), "status": envelope["status"], "runtime_id": runtime.get("id", "")}
        if receipt is not None:
            summary.update({key: receipt[key] for key in ("receipt_id", "checked_at", "disposition", "change_count")})
        else:
            summary["baseline_receipt_id"] = artifact["baseline_receipt_id"]
        return summary, 0 if envelope["status"] == "ok" else 2


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--state-dir", required=True, type=Path, help="Existing claim-owned research directory")
    parser.add_argument("--claim-id", required=True)
    parser.add_argument("--public-query", required=True, action="append", help="Public term; repeat up to four times")
    parser.add_argument("--arxiv-category", default="", help="Exact public arXiv category for the claim")
    parser.add_argument("--runtime-instance", default="", help="Program Runtime instance for this check")
    parser.add_argument("--minimum-interval-hours", default=0, type=int, metavar="HOURS")
    args = parser.parse_args()
    if not 0 <= args.minimum_interval_hours <= 8760:
        parser.error("minimum interval must be 0 to 8760 hours")
    if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]{0,127}", args.claim_id):
        parser.error("claim-id must identify the exact reviewed claim")
    if not 1 <= len(args.public_query) <= 4 or any(
        not query.strip() or len(query.encode("utf-8")) > 1024
        or any(ord(char) < 32 or ord(char) == 127 for char in query) for query in args.public_query
    ):
        parser.error("provide one to four nonempty public queries, each at most 1,024 UTF-8 bytes")
    scope = {"claim_id": args.claim_id, "public_queries": list(dict.fromkeys(query.strip() for query in args.public_query))}
    if args.arxiv_category:
        scope["arxiv_category"] = args.arxiv_category
    try:
        summary, code = refresh(
            args.state_dir, scope, timedelta(hours=args.minimum_interval_hours),
            partial(run_watch, runtime_instance=args.runtime_instance),
        )
    except (OSError, ValueError, KeyError, TypeError) as exc:
        summary, code = {"status": "failed", "detail": str(exc)[:240]}, 2
    print(json.dumps(summary, ensure_ascii=False))
    return code


if __name__ == "__main__":
    raise SystemExit(main())
