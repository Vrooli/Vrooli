#!/usr/bin/env python3
"""Pinned landing verifier for one workstream, written by `landing.py write` from the research-coordination template.

closeout.py runs it as `python3 -I <this file> EVIDENCE_PATH` from this folder and reads exactly `passed` (exit 0) or
`failed` (exit 1) on stdout; reasons go to stderr. It is self-contained because the run is isolated and the file is
pinned by SHA-256: a later template change never alters a contract already bound to a commission.

The evidence is the owner's landing receipt, JSON written after the work:
  {"schema": "research-landing-receipt/v2", "workstream": ID, "commission_id": the window that did the work,
   "claim": what landed, "limits": what it does not prove, "queue": the work-queue row it updates,
   "checks": [{"id", "command", "exit_code", "log", "sha256"}],   one per required check, log retained here
   "artifacts": [{"role", "path", "sha256"}]}                       one per required role, at its pinned path
What it proves, all from the contract below, none from the receipt's own say-so:
- the commission's packet binds this workstream to this exact verifier, and every retained file postdates its launch;
- each check ran the pinned command (its exact shape), ended as expected, and its log shows every required marker
  (named tests, counts, report lines) and, for a passing check, no failure line;
- each artifact sits at its pinned path, matches its digest, has the required content and size.
"""
import hashlib
import json
import re
import sys
import datetime as dt
from pathlib import Path

CONTRACT = {}  # filled by `landing.py write`: {"topic", "workstream", "checks": {...}, "artifacts": {...}}

RECEIPT = "research-landing-receipt/v2"
PENDING = re.compile(r"\b(tbd|todo|pending|placeholder|lorem ipsum)\b", re.IGNORECASE)
DIGEST = re.compile(r"[0-9a-f]{64}")
FAILURE = re.compile(r"^(?:FAIL\b|--- FAIL|panic:|not ok\b)|Traceback \(most recent call last\)"
                     r"|\b[1-9]\d* (?:failed|errors?)\b|\bFAILED\b", re.MULTILINE)


def stamp(value):
    try:
        parsed = dt.datetime.fromisoformat(str(value).replace("Z", "+00:00"))
    except ValueError:
        return None
    return parsed if parsed.tzinfo else None


def read_json(path):
    try:
        return json.loads(path.read_text(encoding="utf-8")) if path.is_file() and not path.is_symlink() else None
    except (OSError, ValueError, RecursionError):
        return None


def launch_of(home, commission, own_digest):
    """The commission's launch time, if its packet binds this workstream to this exact verifier."""
    if not isinstance(commission, str) or not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]{0,127}", commission):
        raise ValueError("receipt must name the commission_id that did the work")
    folder = home / "cohorts" / commission
    packet = read_json(folder / "PACKET.json") or {}
    spec = packet.get("spec") if packet.get("commission_id") in (None, commission) else None
    targets = spec.get("landing_targets") if isinstance(spec, dict) else None
    bound = [t for t in targets or [] if isinstance(t, dict) and t.get("topic") == CONTRACT["topic"]
             and t.get("id") == CONTRACT["workstream"]
             and (t.get("verification") or {}).get("sha256") == own_digest]
    if not bound:
        raise ValueError(f"commission {commission} does not bind {CONTRACT['topic']}/{CONTRACT['workstream']} to this verifier")
    launch = read_json(folder / "LAUNCH.json") or {}
    times = {s.get("step"): stamp(s.get("at")) for s in launch.get("steps") or [] if isinstance(s, dict)}
    sent, verified = times.get("goal_sent"), times.get("goal_verified")
    if launch.get("commission_id") != commission or not (sent and verified and sent <= verified):
        raise ValueError(f"commission {commission} has no verified launch (goal_sent and goal_verified in LAUNCH.json)")
    return sent


def retained(folder, rel, digest, launched, label):
    """The retained file at rel, after checking it stays here, matches its digest and was written after launch."""
    if not isinstance(rel, str) or not rel or rel.startswith("/") or "\\" in rel or ".." in rel.split("/"):
        raise ValueError(f"{label}: needs a relative path inside the workstream folder")
    path = folder / rel
    if path.is_symlink() or not path.is_file() or path.stat().st_size == 0:
        raise ValueError(f"{label}: {rel} is missing, empty or a link")
    if not isinstance(digest, str) or not DIGEST.fullmatch(digest) or hashlib.sha256(path.read_bytes()).hexdigest() != digest:
        raise ValueError(f"{label}: {rel} does not match its recorded sha256")
    if path.stat().st_mtime <= launched.timestamp():
        raise ValueError(f"{label}: {rel} predates the commission's launch")
    return path


def check_problems(folder, launched, receipt):
    found = []
    rows = {row.get("id"): row for row in receipt.get("checks") or [] if isinstance(row, dict)}
    for ident, rule in CONTRACT["checks"].items():
        row = rows.get(ident)
        if row is None:
            found.append(f"check {ident} is not recorded")
            continue
        command = row.get("command")
        if not isinstance(command, str) or not re.fullmatch(rule["command"], command.strip()):
            found.append(f"check {ident}: command {command!r} is not the pinned command {rule['command']!r}")
            continue
        code = row.get("exit_code")
        if not isinstance(code, int) or (code == 0) != (rule["expect"] == "pass"):
            found.append(f"check {ident}: exit code {code!r} is not the expected {rule['expect']}")
            continue
        try:
            text = retained(folder, row.get("log"), row.get("sha256"), launched, f"check {ident}").read_text(
                encoding="utf-8", errors="replace")
        except ValueError as exc:
            found.append(str(exc))
            continue
        if rule["expect"] == "pass" and FAILURE.search(text):
            found.append(f"check {ident}: its log shows a failure: {FAILURE.search(text).group(0)!r}")
        found += [f"check {ident}: its log does not show {pattern!r}" for pattern in rule["require"]
                  if not re.search(pattern, text, re.MULTILINE)]
    return found


def artifact_problems(folder, launched, receipt):
    found = []
    rows = {}
    for row in receipt.get("artifacts") or []:
        if isinstance(row, dict):
            rows.setdefault(row.get("role"), row)
    for role, rule in CONTRACT["artifacts"].items():
        row = rows.get(role)
        if row is None:
            found.append(f"artifact {role} is not recorded")
            continue
        if row.get("path") != rule["path"]:
            found.append(f"artifact {role}: must be at {rule['path']}, not {row.get('path')!r}")
            continue
        try:
            path = retained(folder, rule["path"], row.get("sha256"), launched, f"artifact {role}")
        except ValueError as exc:
            found.append(str(exc))
            continue
        if path.stat().st_size < rule["min_bytes"]:
            found.append(f"artifact {role}: {path.stat().st_size} bytes is under the {rule['min_bytes']} required")
        text = path.read_text(encoding="utf-8", errors="replace")
        found += [f"artifact {role}: does not show {pattern!r}" for pattern in rule["require"]
                  if not re.search(pattern, text, re.MULTILINE)]
    return found


def problems(evidence):
    here = Path(__file__).resolve()
    folder, home = here.parent, here.parents[4]
    if evidence.is_symlink() or not evidence.is_file():
        return ["evidence receipt is missing"]
    receipt = read_json(evidence)
    if not isinstance(receipt, dict) or receipt.get("schema") != RECEIPT:
        return [f"evidence receipt needs schema {RECEIPT}"]
    found = []
    if receipt.get("workstream") != CONTRACT["workstream"]:
        found.append(f"receipt is for {receipt.get('workstream')!r}, not {CONTRACT['workstream']}")
    for field in ("claim", "limits", "queue"):
        value = receipt.get(field)
        if not isinstance(value, str) or not value.strip() or PENDING.search(value):
            found.append(f"{field} must be concrete text")
    try:
        launched = launch_of(home, receipt.get("commission_id"), hashlib.sha256(here.read_bytes()).hexdigest())
    except (OSError, ValueError) as exc:
        return found + [str(exc)]
    if evidence.stat().st_mtime <= launched.timestamp():
        found.append("evidence receipt predates the commission's launch")
    return found + check_problems(folder, launched, receipt) + artifact_problems(folder, launched, receipt)


def main(argv):
    if len(argv) != 2 or not CONTRACT:
        print("usage: verify_landing.py EVIDENCE_PATH (contract filled)", file=sys.stderr)
        print("failed")
        return 1
    found = problems(Path(argv[1]))
    for line in found:
        print(line, file=sys.stderr)
    print("failed" if found else "passed")
    return 1 if found else 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv))
