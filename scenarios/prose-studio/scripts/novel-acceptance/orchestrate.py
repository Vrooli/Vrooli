#!/usr/bin/env python3
"""Bounded, resumable retry orchestration for the isolated novel acceptance sandbox.

Opt-in only (PROSE_NOVEL_ORCHESTRATE=1) and restricted to an explicit private
disposable sandbox named by PROSE_NOVEL_SANDBOX. The sandbox must carry the
shared guard marker, be owned by the current user, and contain no symlinks; an
unrecognized prior state is refused. It runs the existing run.sh, never uses
--limit, and retries at most two technically failed drafts per chapter piece.
Before every retry it preserves the failed request and run payload privately.
It never touches applied/available/discarded proposals, never bypasses a check
and never retries an unrecognized failure reason.
"""
import fcntl
import json
import os
import re
import shutil
import sqlite3
import subprocess
import sys
import time
from datetime import datetime, timezone
from pathlib import Path
from urllib.parse import urlparse

from sandbox import SandboxError, ensure_sandbox

ROOT = Path(__file__).resolve().parents[2]
RUN = ROOT / "scripts" / "novel-acceptance" / "run.sh"
SANDBOX: Path | None = None
MAX_RETRIES_PER_PIECE = 2
TECHNICAL_REASON = re.compile(
    r"redaction|placeholder|output_integrity|unsupplied_number|control token|"
    r"received \d+ words|word count|too short|too long|closing line|delimiter|"
    r"contract|anchor|required term|truncat|incomplete|timed? ?out|deadline|"
    r"empty|repeated|invalid|missing required|failed to",
    re.I,
)
DISALLOWED_REASON = re.compile(r"already applied|not eligible|conflict", re.I)


def now():
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def fail(message):
    write_status(state="stopped", reason=message)
    print(f"{now()} STOP {message}", flush=True)
    sys.exit(1)


def write_status(**fields):
    status = {
        "updatedAt": now(),
        "sandbox": str(SANDBOX),
        "state": fields.get("state", "unknown"),
        "retryRequestId": fields.get("retryRequestId", ""),
        "reason": fields.get("reason", ""),
        "maxRetriesPerPiece": MAX_RETRIES_PER_PIECE,
    }
    db = SANDBOX / "studio.db"
    if db.exists():
        try:
            con = sqlite3.connect(f"file:{db}?mode=ro", uri=True, timeout=2)
            status["acceptedChapters"] = con.execute(
                "SELECT COUNT(*) FROM desk_pieces WHERE trim(text) <> ''"
            ).fetchone()[0]
            status["plannedChapters"] = con.execute(
                "SELECT COUNT(*) FROM desk_pieces"
            ).fetchone()[0]
            status["projects"] = con.execute(
                "SELECT COUNT(*) FROM desk_projects"
            ).fetchone()[0]
            con.close()
        except sqlite3.Error:
            pass
    path = SANDBOX / "orchestration-status.json"
    tmp = SANDBOX / "orchestration-status.json.tmp"
    tmp.write_text(json.dumps(status, indent=2, sort_keys=True) + "\n")
    os.chmod(tmp, 0o600)
    os.replace(tmp, path)


def read_index():
    path = SANDBOX / "private-retries" / "index.jsonl"
    if not path.exists():
        return []
    records = []
    for line in path.read_text().splitlines():
        if line.strip():
            records.append(json.loads(line))
    return records


def retry_count(piece_id, records):
    return sum(1 for r in records if r.get("pieceId") == piece_id)


def inspect_request(request_id):
    db = SANDBOX / "studio.db"
    if not db.exists():
        return None
    con = sqlite3.connect(f"file:{db}?mode=ro", uri=True, timeout=5)
    try:
        row = con.execute(
            """
            SELECT q.id, q.piece_id, q.status, r.status,
                   json_extract(r.payload, '$.error'), q.payload, r.payload, q.run_id
            FROM desk_requests q LEFT JOIN studio_runs r ON r.id = q.run_id
            WHERE q.id = ?
            """,
            (request_id,),
        ).fetchone()
    finally:
        con.close()
    if not row:
        return None
    qid, piece_id, qstatus, rstatus, error, qpayload, rpayload, run_id = row
    return {
        "id": qid,
        "pieceId": piece_id,
        "requestStatus": qstatus or "",
        "runStatus": rstatus or "",
        "error": error or "",
        "requestPayload": qpayload or "",
        "runPayload": rpayload or "",
        "runId": run_id or "",
    }


def eligible(info, explicit=False):
    if info is None:
        return False, "request not found"
    if info["requestStatus"] in ("applied", "available", "discarded"):
        return False, f"request status {info['requestStatus']} is not a failed draft"
    if info["requestStatus"] != "pending":
        return False, f"unexpected request status {info['requestStatus']}"
    error = info["error"].strip()
    if info["runStatus"] == "failed":
        if not error:
            return False, "failed run has no recorded reason"
        if DISALLOWED_REASON.search(error):
            return False, "reason is not a retryable failure: " + error
    elif explicit and info["runStatus"] == "done" and not error:
        # An explicit operator-authorized retry may discard a paused pending
        # request whose generation completed but was refused by CLI validation
        # (for example a repeated passage). The CLI still validates the fresh
        # candidate through every gate; automatic retries stay restricted to
        # technically failed runs.
        pass
    else:
        return False, f"run status {info['runStatus']} is not a technical failure"
    try:
        payload = json.loads(info["requestPayload"])
        if payload.get("candidates"):
            return False, "request already contains a proposal"
    except (ValueError, TypeError):
        pass
    if info["runStatus"] == "failed" and not TECHNICAL_REASON.search(error):
        return False, "reason is outside the technical failure allowlist: " + error
    if not error:
        return True, "explicit retry of paused pending request with completed run"
    return True, error


def preserve(info, reason, explicit=False):
    priv = SANDBOX / "private-retries"
    priv.mkdir(parents=True, exist_ok=True)
    os.chmod(priv, 0o700)
    stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%S%fZ")
    dest = priv / f"{stamp}-{info['id']}"
    dest.mkdir(mode=0o700, exist_ok=False)
    os.chmod(dest, 0o700)
    files = {
        "request-payload.json": info["requestPayload"],
        "run-payload.json": info["runPayload"],
        "reason.txt": (
            f"requestId: {info['id']}\n"
            f"pieceId: {info['pieceId']}\n"
            f"runId: {info['runId']}\n"
            f"requestStatus: {info['requestStatus']}\n"
            f"runStatus: {info['runStatus']}\n"
            f"explicitInitialRetry: {str(explicit).lower()}\n"
            f"reason: {reason}\n"
            f"preservedAt: {now()}\n"
        ),
        "metadata.json": json.dumps(
            {
                "requestId": info["id"],
                "pieceId": info["pieceId"],
                "runId": info["runId"],
                "requestStatus": info["requestStatus"],
                "runStatus": info["runStatus"],
                "reason": reason,
                "explicitInitialRetry": explicit,
                "preservedAt": now(),
            },
            indent=2,
        )
        + "\n",
    }
    for name, content in files.items():
        p = dest / name
        p.write_text(content)
        os.chmod(p, 0o600)
    with open(priv / "index.jsonl", "a") as f:
        f.write(
            json.dumps(
                {
                    "requestId": info["id"],
                    "pieceId": info["pieceId"],
                    "runId": info["runId"],
                    "reason": reason,
                    "explicit": explicit,
                    "preservedDir": str(dest),
                    "time": now(),
                },
                sort_keys=True,
            )
            + "\n"
        )
    os.chmod(priv / "index.jsonl", 0o600)
    return dest


def latest_failed_request():
    db = SANDBOX / "studio.db"
    if not db.exists():
        return ""
    con = sqlite3.connect(f"file:{db}?mode=ro", uri=True, timeout=5)
    try:
        row = con.execute(
            """
            SELECT q.id FROM desk_requests q
            JOIN studio_runs r ON r.id = q.run_id
            WHERE q.status = 'pending' AND r.status = 'failed'
            ORDER BY q.rowid DESC LIMIT 1
            """
        ).fetchone()
    finally:
        con.close()
    return row[0] if row else ""


def prepare_retry(request_id, explicit=False):
    info = inspect_request(request_id)
    ok, reason = eligible(info, explicit=explicit)
    if not ok:
        fail(f"retry {request_id} refused: {reason}")
    records = read_index()
    count = retry_count(info["pieceId"], records)
    if count >= MAX_RETRIES_PER_PIECE:
        fail(
            f"retry {request_id} refused: piece {info['pieceId']} already used "
            f"{count}/{MAX_RETRIES_PER_PIECE} retries"
        )
    dest = preserve(info, reason, explicit=explicit)
    print(
        f"{now()} PRESERVED {request_id} piece={info['pieceId']} reason={reason!r} dir={dest}",
        flush=True,
    )
    return info["pieceId"], reason


def main():
    if os.environ.get("PROSE_NOVEL_ORCHESTRATE") != "1":
        print("set PROSE_NOVEL_ORCHESTRATE=1 to opt in", file=sys.stderr)
        sys.exit(2)
    gateway = os.environ.get("AI_GATEWAY_URL", "").strip()
    parsed = urlparse(gateway)
    if parsed.scheme != "http" or parsed.hostname not in (
        "127.0.0.1",
        "localhost",
        "::1",
    ):
        print("AI_GATEWAY_URL must be a loopback local gateway", file=sys.stderr)
        sys.exit(2)
    limit = os.environ.get("PROSE_NOVEL_LIMIT", "").strip()
    if limit and limit != "0":
        print("orchestration refuses PROSE_NOVEL_LIMIT; it finishes all chapters", file=sys.stderr)
        sys.exit(2)
    os.environ.pop("PROSE_NOVEL_LIMIT", None)
    raw_sandbox = os.environ.get("PROSE_NOVEL_SANDBOX", "")
    try:
        sandbox = ensure_sandbox(raw_sandbox, create=True)
    except SandboxError as error:
        print(f"sandbox refused: {error}", file=sys.stderr)
        sys.exit(2)
    global SANDBOX
    SANDBOX = sandbox

    (SANDBOX / "logs").mkdir(parents=True, exist_ok=True)
    os.chmod(SANDBOX / "logs", 0o700)
    (SANDBOX / "private-retries").mkdir(parents=True, exist_ok=True)
    os.chmod(SANDBOX / "private-retries", 0o700)
    lock_fd = os.open(SANDBOX / "private-retries" / ".lock", os.O_CREAT | os.O_RDWR, 0o600)
    try:
        fcntl.flock(lock_fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
    except BlockingIOError:
        print("another orchestration instance holds the sandbox lock", file=sys.stderr)
        sys.exit(1)
    os.dup2(lock_fd, 9)

    log_path = SANDBOX / "logs" / (
        "orchestrate-" + datetime.now(timezone.utc).strftime("%Y%m%d-%H%M%S") + ".log"
    )
    log_fd = os.open(log_path, os.O_CREAT | os.O_WRONLY | os.O_APPEND, 0o600)
    os.dup2(log_fd, 1)
    os.dup2(log_fd, 2)

    os.environ["PROSE_NOVEL_ACCEPTANCE"] = "1"
    os.environ["PROSE_NOVEL_SANDBOX"] = str(SANDBOX)
    os.environ["AI_GATEWAY_URL"] = gateway

    pending = os.environ.get("PROSE_NOVEL_RETRY", "").strip()
    if pending:
        prepare_retry(pending, explicit=True)
    while True:
        if pending:
            os.environ["PROSE_NOVEL_RETRY"] = pending
        else:
            os.environ.pop("PROSE_NOVEL_RETRY", None)
        write_status(state="running", retryRequestId=pending)
        print(f"{now()} RUN start retry={pending or '-'}", flush=True)
        rc = subprocess.call(["bash", str(RUN)], cwd=ROOT, env=os.environ)
        print(f"{now()} RUN exit={rc} retry={pending or '-'}", flush=True)
        if rc == 0:
            write_status(state="complete", retryRequestId=pending)
            print(f"{now()} COMPLETE", flush=True)
            return 0
        candidate = latest_failed_request()
        if not candidate:
            fail(f"run failed without a retryable failed request (exit {rc})")
        info = inspect_request(candidate)
        ok, reason = eligible(info)
        if not ok:
            fail(f"run failed; latest request {candidate} not retryable: {reason}")
        count = retry_count(info["pieceId"], read_index())
        if count >= MAX_RETRIES_PER_PIECE:
            fail(
                f"run failed; piece {info['pieceId']} reached "
                f"{count}/{MAX_RETRIES_PER_PIECE} retries: {reason}"
            )
        prepare_retry(candidate)
        pending = candidate
        time.sleep(1)


if __name__ == "__main__":
    sys.exit(main())
