#!/usr/bin/env python3
"""Write or inspect how a research commission ends: its midpoint, closeout, resolution or settlement, and its disposition."""

from __future__ import annotations

import argparse
import datetime as dt
import functools
import hashlib
import importlib.util
import json
import os
import re
import subprocess
import sys
import tempfile
from pathlib import Path

CLOSEOUT = "research-desk.closeout/v1"
MIDPOINT = "research-desk.midpoint/v1"
RESOLUTION = "research-desk.closeout-resolution/v1"
MIDPOINT_GRACE = dt.timedelta(minutes=15)
NAME = re.compile(r"[A-Za-z0-9][A-Za-z0-9._-]{0,127}")
DIGEST = re.compile(r"[a-f0-9]{64}")
TARGET_FIELDS = ("topic", "id", "destination", "next_task", "owner", "evidence_path", "landing_test", "midpoint")
PLACEHOLDERS = {"tbd", "todo", "unknown", "to be named", "see return", "not selected"}
OUTCOMES = {"positive", "negative", "partial", "unknown"}
TEST_RESULTS = {"passed", "failed", "missing", "unknown"}
DISPOSITIONS = {"accept", "continue", "rescope", "hold", "stop"}
TERMINAL = {"ended", "completed", "failed", "discarded", "settled", "stopped", "superseded"}


def stamp(value):
    if not isinstance(value, str) or "T" not in value:
        return None
    try:
        parsed = dt.datetime.fromisoformat(value.replace("Z", "+00:00"))
        return parsed.astimezone(dt.timezone.utc) if parsed.tzinfo is not None else None
    except (ValueError, OverflowError):
        return None


def date_value(value):
    if not isinstance(value, str) or not re.fullmatch(r"\d{4}-\d{2}-\d{2}", value):
        return None
    try:
        return dt.date.fromisoformat(value)
    except ValueError:
        return None


def text(value):
    return isinstance(value, str) and bool(value.strip())


def canonical_target_path(target):
    topic, stream, value = (target.get(k) for k in ("topic", "id", "evidence_path"))
    if not all(isinstance(x, str) and NAME.fullmatch(x) for x in (topic, stream)) or not text(value):
        return None
    parts = value.split("/")
    if (len(parts) < 5 or parts[:4] != ["topics", topic, "work", stream]
            or any(p in ("", ".", "..") for p in parts) or "\\" in value or "\x00" in value):
        return None
    return Path(*parts)


def validate_targets(targets, topics, *, contracted, require_all=True):
    """Validate the immutable packet binding before building or evaluating it."""
    if not isinstance(topics, list) or not topics or not all(isinstance(t, str) and NAME.fullmatch(t) for t in topics):
        raise ValueError("packet topics must be a list of topic ids")
    if not isinstance(targets, list) or not targets:
        raise ValueError("landing_targets must contain at least one target")
    fields = (*TARGET_FIELDS, "portfolio_gate") if contracted else TARGET_FIELDS
    seen = set()
    seen_topics = set()
    for row in targets:
        # A managed dimension owner needs the same pinned verifier binding even when
        # the commission has no broader closeout contract.
        optional = {"verification"}
        if not isinstance(row, dict) or not set(fields) <= set(row) <= set(fields) | optional:
            raise ValueError(f"each landing target must have {', '.join(fields)}")
        if not all(text(row[k]) and row[k].strip().lower() not in PLACEHOLDERS for k in fields):
            raise ValueError("landing target fields must contain concrete values")
        topic = row["topic"]
        midpoint = row["midpoint"]
        scope = (topic, row["id"])
        if (topic not in topics or scope in seen or (contracted and topic in seen_topics)
                or not canonical_target_path(row)
                or (date_value(midpoint) is None and not
                    ((contracted or row.get("verification") is not None) and midpoint == "half-allowance"))):
            raise ValueError(f"invalid landing target for {topic!r}: use a unique scoped path and valid midpoint per target")
        if "verification" in row:
            verifier_declaration(row)
        seen.add(scope)
        seen_topics.add(topic)
    if require_all and seen_topics != set(topics):
        raise ValueError("landing_targets must cover every commissioned topic")
    if contracted:
        return {row["topic"]: row for row in targets}
    return {(row["topic"], row["id"]): row for row in targets}


def verifier_declaration(target):
    verification = target.get("verification")
    if not isinstance(verification, dict) or set(verification) != {"path", "sha256"}:
        raise ValueError(f"{target['topic']}: verification needs a scoped Python path and SHA-256")
    relative = canonical_target_path(dict(target, evidence_path=verification["path"]))
    digest = verification["sha256"]
    if (not relative or relative.suffix != ".py" or str(relative) == target["evidence_path"]
            or not isinstance(digest, str) or not DIGEST.fullmatch(digest)):
        raise ValueError(f"{target['topic']}: verification needs a scoped Python path and SHA-256")
    return relative, digest


def regular_path(home, relative):
    path = home
    for part in relative.parts:
        path /= part
        if path.is_symlink():
            return None
    return path if path.is_file() else None


def verifier_file(home, target):
    """Validate a prospective target and return its pinned verifier path and digest."""
    evidence = canonical_target_path(target)
    if evidence is not None and ".deliverables" in evidence.parts:
        # The workstream owns its manifest directly. An evidence subfolder is not a discovered owner.
        if (len(evidence.parts) != 8 or evidence.parts[4] != ".deliverables"
                or evidence.name != "manifest.json"):
            raise ValueError(f"{target['topic']}: use the workstream's .deliverables/<id>/<version>/manifest.json")
    relative, digest = verifier_declaration(target)
    path = regular_path(home, relative)
    if path is None or hashlib.sha256(path.read_bytes()).hexdigest() != digest:
        raise ValueError(f"{target['topic']}: the packet's pinned verifier is missing or changed: {relative}")
    return path, digest


def receipt_matches_commission(path, commission_id):
    """A reusable workstream path can already hold the next window's receipt."""
    if path.suffix != ".json":
        return True
    record, _ = read_record(path)
    if not record or not str(record.get("schema", "")).startswith("research-landing-receipt/"):
        return True
    return record.get("commission_id") == commission_id


def observe_target(home, target, launched, checked, *, commission_id=None):
    """Run the packet's pinned verifier against the exact artifact and return what it reported."""
    path, digest = verifier_file(home, target)
    fact = evidence_fact(home, target, launched, checked)
    if fact is None:
        raise ValueError(f"{target['topic']}: the exact nonempty post-launch evidence file is required for a tested result")
    artifact = home / target["evidence_path"]
    if commission_id and not receipt_matches_commission(artifact, commission_id):
        raise ValueError(f"{target['topic']}: landing receipt does not belong to commission {commission_id}")
    try:
        completed = subprocess.run([sys.executable, "-I", str(path), str(artifact)], cwd=path.parent,
                                   env={"PATH": os.defpath, "LANG": "C.UTF-8"}, stdin=subprocess.DEVNULL,
                                   stdout=subprocess.PIPE, timeout=30, check=False)
    except (OSError, subprocess.TimeoutExpired) as exc:
        raise ValueError(f"{target['topic']}: verifier could not complete: {exc}") from exc
    code = completed.returncode
    observed = {0: "passed", 1: "failed"}.get(code)
    if observed is None or completed.stdout.strip() != observed.encode():
        raise ValueError(f"{target['topic']}: verifier did not return an explicit verdict (exit {code})")
    verifier_file(home, target)
    if evidence_fact(home, target, launched, checked) != fact:
        raise ValueError(f"{target['topic']}: evidence changed while the verifier ran")
    return observed, fact, {"sha256": digest, "exit_code": code}


def verify_target(home, target, launched, checked, result, *, commission_id=None):
    """Run the pinned verifier and require it to agree with the receipt's claimed result."""
    observed, fact, receipt = observe_target(home, target, launched, checked, commission_id=commission_id)
    if result != observed:
        raise ValueError(f"{target['topic']}: verifier reported {observed}, receipt claims {result}")
    return fact, receipt


def observe_or_untested(home, target, launched, checked, *, commission_id=None):
    """What the pinned test says now: (result, evidence, receipt); missing or unknown when it cannot run."""
    try:
        return observe_target(home, target, launched, checked, commission_id=commission_id)
    except ValueError:
        return ("missing" if evidence_fact(home, target, launched, checked) is None else "unknown"), None, None


def verification_matches(row, target):
    try:
        _, digest = verifier_declaration(target)
    except ValueError:
        return False
    evidence, receipt = row.get("evidence"), row.get("verification_receipt")
    result = row.get("landing_test_result")
    code = {"passed": 0, "failed": 1}.get(result) if isinstance(result, str) else None
    return (isinstance(evidence, dict) and isinstance(evidence.get("sha256"), str)
            and DIGEST.fullmatch(evidence["sha256"]) and type(evidence.get("bytes")) is int and evidence["bytes"] > 0
            and code is not None and receipt == {"sha256": digest, "exit_code": code})


def workstream_landing(home, topic, stream):
    """Read the workstream owner's prospective input without scavenging prose."""
    relative = canonical_target_path({"topic": topic, "id": stream,
                                      "evidence_path": f"topics/{topic}/work/{stream}/LANDING.json"})
    if relative is None:
        return None
    path = regular_path(home, relative)
    if path is None:
        return None
    record, _ = read_record(path)
    if (not record or record.get("schema") != "research-desk.landing-target/v1"
            or record.get("topic") != topic or record.get("workstream_id") != stream):
        return None
    return record


def read_record(path):
    """Keep missing and unreadable records distinct for the caller."""
    try:
        if path.is_symlink():
            return None, "invalid"
        data = json.loads(path.read_text(encoding="utf-8"))
        return (data, None) if isinstance(data, dict) else (None, "invalid")
    except FileNotFoundError:
        return None, "missing"
    except (OSError, ValueError, RecursionError):
        return None, "invalid"


def cohort_path(home, commission_id):
    if not isinstance(commission_id, str) or not NAME.fullmatch(commission_id):
        return None
    folder = home / "cohorts" / commission_id
    return folder if not folder.is_symlink() and not folder.parent.is_symlink() else None


def packet_spec(home, commission_id):
    folder = cohort_path(home, commission_id)
    packet, _ = read_record(folder / "PACKET.json") if folder else (None, "invalid")
    if not packet or (packet.get("commission_id") is not None and packet.get("commission_id") != commission_id):
        return {}
    spec = packet.get("spec")
    return spec if isinstance(spec, dict) else {}


def launch_times(record, cid):
    steps = (record or {}).get("steps")
    if isinstance(steps, list) and record.get("commission_id") == cid:
        times = {row.get("step"): stamp(row.get("at")) for row in steps
                 if isinstance(row, dict) and isinstance(row.get("step"), str)}
        sent, verified = times.get("goal_sent"), times.get("goal_verified")
        if sent and verified and sent <= verified:
            return sent, verified
    return None, None


def launch_boundary(home, commission, spec):
    """Use the same verified Desk launch on the host, with or without the API."""
    cid = commission.get("id")
    folder = cohort_path(home, cid)
    record, _ = read_record(folder / "LAUNCH.json") if folder else (None, "invalid")
    launched, _ = launch_times(record, cid)
    launched = launched or stamp(commission.get("launched_at"))
    if not launched:
        return None, None
    hours = spec.get("allowance_hours")
    if isinstance(hours, int) and not isinstance(hours, bool) and 0 < hours <= 168:
        try:
            return launched, launched + dt.timedelta(hours=hours)
        except OverflowError:
            pass
    return launched, None


@functools.cache
def deliverable_records():
    relative = Path("tools/deliverable-records/deliverable_records.py")
    for root in (Path(__file__).resolve().parents[5], Path.home() / "Vrooli"):
        path = root / relative
        if path.is_file():
            spec = importlib.util.spec_from_file_location("research_closeout_deliverable_records", path)
            module = importlib.util.module_from_spec(spec)
            spec.loader.exec_module(module)
            return module
    return None


def manifest_verified(path, digest):
    if ".deliverables" not in path.parts or path.name != "manifest.json":
        return True
    if path.parts[-4] != ".deliverables":
        return False
    records = deliverable_records()
    if records is None:
        return False
    result = records.scan(path.parents[3], recursive=False)
    return any(Path(entry["manifest_path"]) == path.absolute() and entry["status"] == "verified"
               and entry["manifest_sha256"] == digest for entry in result["entries"])


def evidence_fact(home, target, launched, checked):
    """Fingerprint the exact nonempty regular file visible at the recorded check."""
    relative = canonical_target_path(target)
    if relative is None:
        return None
    try:
        path = regular_path(home, relative)
        if path is None:
            return None
        digest = hashlib.sha256()
        with path.open("rb") as source:
            before = os.fstat(source.fileno())
            for chunk in iter(lambda: source.read(1 << 20), b""):
                digest.update(chunk)
            after = os.fstat(source.fileno())
        if (before.st_mtime_ns != after.st_mtime_ns or before.st_size != after.st_size or after.st_size == 0
                or not launched.timestamp() < after.st_mtime <= checked.timestamp()):
            return None
        digest = digest.hexdigest()
        if not manifest_verified(path, digest):
            return None
        return {"sha256": digest, "bytes": after.st_size}
    except OSError:
        return None


def binding(target):
    result = {"topic": target["topic"], "workstream_id": target["id"], "portfolio_gate": target["portfolio_gate"],
              "evidence_path": target["evidence_path"], "landing_test": target["landing_test"]}
    if "verification" in target:
        result["verification"] = target["verification"]
    return result


def midpoint_boundary(launched, deadline):
    due = launched + (deadline - launched) / 2
    return due, min(deadline, due + MIDPOINT_GRACE)


def validate_decision(row, recorded):
    outcome, result, disposition = (row.get(k) for k in ("outcome", "landing_test_result", "disposition"))
    if (not all(isinstance(v, str) for v in (outcome, result, disposition))
            or outcome not in OUTCOMES or result not in TEST_RESULTS or disposition not in DISPOSITIONS):
        raise ValueError("use an allowed outcome, landing_test_result and disposition")
    owner, next_date = row.get("owner"), date_value(row.get("next_date"))
    if not text(owner) or owner.strip().lower() in PLACEHOLDERS or not next_date or not text(row.get("reason")):
        raise ValueError("closeout needs a named owner, next_date (YYYY-MM-DD) and reason")
    if next_date < recorded.date():
        raise ValueError("next_date must be on or after the recorded date")
    if (outcome == "unknown") != (result in {"missing", "unknown"}):
        raise ValueError("missing or unknown evidence must carry an unknown outcome")
    if outcome == "positive" and result != "passed":
        raise ValueError("a positive outcome requires a passing landing test")
    if disposition == "accept" and outcome != "positive":
        raise ValueError("accept requires a positive verified result")


def read_closeout(home, commission, now=None, *, resolve=True):
    """Return publication rows for one commission with a versioned closeout contract."""
    now = now or dt.datetime.now(dt.timezone.utc)
    cid = commission.get("id")
    folder = cohort_path(home, cid)
    spec = packet_spec(home, cid)
    contract = spec.get("closeout")
    if not contract or not folder:
        return []
    if settlement_record(home, cid)[0]:
        return []
    launched, deadline = launch_boundary(home, commission, spec)
    record, problem = read_record(folder / "CLOSEOUT.json")
    ended = stamp(commission.get("ended_at"))
    terminal = commission.get("state") in TERMINAL or bool(ended and launched and launched <= ended <= now)
    overdue = bool(deadline and now >= deadline)
    midpoint_due = bool(launched and deadline and now >= midpoint_boundary(launched, deadline)[1])
    missing_clock = not launched and commission.get("state") in {"active", "live", "running", "limited", "halted"}
    if not record and not terminal and not midpoint_due and not missing_clock and problem == "missing":
        return []
    if not launched and commission.get("state") in {"prepared", "discarded", "failed"} and problem == "missing":
        return []

    base = {"commission_id": cid, "portfolio_gate": None, "topic": None, "workstream_id": None,
            "evidence_path": None, "deadline": deadline.isoformat() if deadline else None,
            "receipt_path": f"cohorts/{cid}/CLOSEOUT.json", "recorded_at": None, "disposition": None,
            "outcome": "unknown", "landing_test_result": "unknown", "owner": None, "next_date": None,
            "verified": False, "evidence_verified": False, "evidence": None, "late": None, "blocking": True}
    topics = spec.get("topics")
    try:
        if contract != CLOSEOUT:
            raise ValueError("unsupported closeout contract")
        targets = validate_targets(spec.get("landing_targets"), topics, contracted=True)
    except (ValueError, TypeError) as exc:
        known = topics if isinstance(topics, list) and all(isinstance(t, str) for t in topics) else commission.get("topics")
        return [dict(base, state="invalid", reason=str(exc), topic=topic) for topic in known or [None]]

    def pending(target, state, reason):
        return dict(base, **binding(target), owner=target["owner"], state=state, reason=reason)

    if not launched or not deadline:
        return [pending(t, "unknown", "Verified launch or allowance deadline is unavailable.") for t in targets.values()]
    def with_resolution(rows):
        if resolve:
            for row in rows:
                if row["blocking"]:
                    apply_resolution(home, folder, cid, targets[row["topic"]], row, launched, now)
        return rows

    if problem == "missing":
        if terminal or overdue:
            return with_resolution([pending(t, "overdue" if overdue else "missing", "The commission has no structured closeout.")
                                    for t in targets.values()])
        return [pending(t, "midpoint-missing", "The exact target lacks a passing midpoint within the review window.")
                for t in targets.values() if not midpoint_passed(home, commission, spec, t, now)]
    recorded = stamp((record or {}).get("recorded_at"))
    returns = (record or {}).get("returns")
    try:
        if (problem or record.get("schema") != CLOSEOUT or record.get("commission_id") != cid
                or stamp(record.get("launched_at")) != launched or stamp(record.get("deadline")) != deadline
                or not recorded or not launched < recorded <= now or not isinstance(returns, list)):
            raise ValueError("Closeout identity, dates or rows cannot be verified.")
        rows = {row["topic"]: row for row in returns}
        if len(rows) != len(returns) or set(rows) != set(targets):
            raise ValueError("Closeout must contain exactly one return for each packet target.")
    except (ValueError, KeyError, TypeError) as exc:
        return with_resolution([pending(t, "invalid", str(exc)) for t in targets.values()])

    results = []
    for topic, target in targets.items():
        row = rows[topic]
        try:
            if any(row.get(k) != v for k, v in binding(target).items()):
                raise ValueError("Closeout row does not match the packet target.")
            validate_decision(row, recorded)
            evidence_verified = row["landing_test_result"] in {"passed", "failed"}
            if evidence_verified:
                if not verification_matches(row, target):
                    raise ValueError("The exact target has no valid verifier receipt for the reported result.")
                fact = evidence_fact(home, target, launched, recorded)
                if (fact is None or row.get("evidence") != fact
                        or not receipt_matches_commission(home / target["evidence_path"], cid)):
                    missing = pending(target, "invalid", "Evidence file is absent, empty, outside the target or differs from the reviewed artifact.")
                    if resolve and (row["outcome"], row["disposition"], row["landing_test_result"]) == ("negative", "stop", "failed"):
                        stop = retained_stop(folder, cid, target, row, launched, recorded, now)
                        if stop:
                            missing["recorded_stop"] = stop
                    results.append(missing)
                    continue
            elif row.get("evidence") is not None or row.get("verification_receipt") is not None:
                raise ValueError("An untested outcome cannot carry reviewed evidence.")
            if row["outcome"] == "positive" and not midpoint_passed(home, commission, spec, target, recorded):
                raise ValueError("A positive closeout requires a passing exact midpoint receipt.")
            state = "verified" if row["outcome"] == "positive" else row["outcome"]
            details = {k: row[k] for k in ("outcome", "landing_test_result", "disposition", "owner", "next_date", "reason")}
            results.append(dict({**base, **binding(target), **details}, state=state, recorded_at=recorded.isoformat(),
                                verified=True, evidence_verified=evidence_verified, evidence=row.get("evidence"),
                                late=recorded > min(ended, deadline) if ended and launched <= ended <= now else recorded > deadline,
                                blocking=not ((row["outcome"], row["disposition"]) in {("positive", "accept"), ("negative", "stop")}
                                              and row["landing_test_result"] == "passed")))
        except (ValueError, TypeError) as exc:
            results.append(pending(target, "invalid", str(exc)))
    return with_resolution(results)


def midpoint_passed(home, commission, spec, target, now=None):
    """Check one exact, unambiguous midpoint result while its allowance is open."""
    now = now or dt.datetime.now(dt.timezone.utc)
    cid = commission.get("id")
    folder = cohort_path(home, cid)
    launched, deadline = launch_boundary(home, commission, spec)
    if not folder or not launched or not deadline:
        return False
    try:
        targets = validate_targets(spec.get("landing_targets"), spec.get("topics"), contracted=True)
        if targets.get(target.get("topic")) != target:
            return False
    except ValueError:
        return False
    record, _ = read_record(folder / "MIDPOINT.json")
    if (not record or record.get("schema") != MIDPOINT or record.get("commission_id") != cid
            or stamp(record.get("launched_at")) != launched or stamp(record.get("deadline")) != deadline):
        return False
    reviewed = stamp(record.get("reviewed_at"))
    due, review_end = midpoint_boundary(launched, deadline)
    if not reviewed or not due <= reviewed <= min(now, review_end):
        return False
    reviews = record.get("reviews")
    if (not isinstance(reviews, list) or len(reviews) != len(targets)
            or not all(isinstance(r, dict) and isinstance(r.get("topic"), str) for r in reviews)
            or {r["topic"] for r in reviews} != set(targets)):
        return False
    matches = [row for row in reviews if isinstance(row, dict) and row.get("topic") == target["topic"]]
    if len(matches) != 1:
        return False
    row = matches[0]
    if row.get("landing_test_result") != "passed" or any(row.get(k) != v for k, v in binding(target).items()):
        return False
    return verification_matches(row, target)


def prior_fingerprint(folder):
    path = folder / "CLOSEOUT.json"
    if path.is_symlink() or (path.exists() and not path.is_file()):
        return "invalid-path"
    try:
        return hashlib.sha256(path.read_bytes()).hexdigest()
    except FileNotFoundError:
        return "missing"


def resolution_fields(record):
    return {k: record.get(k) for k in ("disposition", "owner", "next_date", "reason")}


def check_resolution_fields(fields, at, result="passed"):
    """Continue needs the exact test passing; stop ends the scope with whatever the test observed."""
    if fields.get("disposition") not in ("continue", "stop"):
        raise ValueError("resolution disposition must be continue or stop")
    if fields["disposition"] == "continue" and result != "passed":
        raise ValueError("continue needs a passing landing test; record stop to end the scope without one")
    outcome = "unknown" if result in {"missing", "unknown"} else "negative"
    validate_decision(dict(fields, outcome=outcome, landing_test_result=result), at)


def retained_stop(folder, cid, target, prior, launched, recorded, now):
    """Two matching negative records can prove a decision, never a missing measurement.

    Only called after the original closeout identity, target, times, decision and
    failed verifier receipt were validated. Keep the evidence hold intact.
    """
    path = folder / f"RESOLUTION.{target['topic']}.json"
    record, _ = read_record(path)
    if not record:
        return None
    at = stamp(record.get("resolved_at"))
    if (record.get("schema") != RESOLUTION or record.get("commission_id") != cid
            or not at or not recorded <= at <= now or stamp(record.get("launched_at")) != launched
            or record.get("prior_sha256") != prior_fingerprint(folder)
            or record.get("disposition") != "stop" or record.get("landing_test_result") != "failed"
            or any(record.get(k) != v for k, v in binding(target).items())
            or not verification_matches(record, target) or record.get("evidence") != prior["evidence"]):
        return None
    fields = resolution_fields(record)
    try:
        check_resolution_fields(fields, at, "failed")
    except ValueError:
        return None
    return dict(fields, resolved_at=at.isoformat(), receipt_path=f"cohorts/{cid}/{path.name}",
                reason="Recorded stop. Historical evidence cannot be verified. " + fields["reason"])


def apply_resolution(home, folder, cid, target, row, launched, now):
    path = folder / f"RESOLUTION.{target['topic']}.json"
    record, _ = read_record(path)
    if not record:
        return
    at = stamp(record.get("resolved_at"))
    try:
        if (record.get("schema") != RESOLUTION or record.get("commission_id") != cid
                or not at or not launched < at <= now or stamp(record.get("launched_at")) != launched
                or record.get("prior_sha256") != prior_fingerprint(folder)
                or record.get("landing_test_result") not in TEST_RESULTS
                or any(record.get(k) != v for k, v in binding(target).items())):
            return
        result = record["landing_test_result"]
        if result in {"passed", "failed"}:
            if (not verification_matches(record, target)
                    or evidence_fact(home, target, launched, at) != record["evidence"]
                    or not receipt_matches_commission(home / target["evidence_path"], cid)):
                return
        elif record.get("evidence") is not None or record.get("verification_receipt") is not None:
            return
        fields = resolution_fields(record)
        check_resolution_fields(fields, at, result)
    except (OSError, ValueError):
        return
    row.update(blocking=False, resolution=dict(fields, resolved_at=at.isoformat(), landing_test_result=result,
                                               receipt_path=f"cohorts/{cid}/{path.name}"))


def write_resolution(home, commission, draft, now=None):
    now = now or dt.datetime.now(dt.timezone.utc)
    cid = commission["id"]
    folder = cohort_path(home, cid)
    spec = packet_spec(home, cid)
    launched, deadline = launch_boundary(home, commission, spec)
    if not folder or spec.get("closeout") != CLOSEOUT or not launched or not deadline or now <= launched:
        raise ValueError("a contracted commission and verified launch are required")
    topic = draft.get("topic")
    targets = validate_targets(spec.get("landing_targets"), spec.get("topics"), contracted=True)
    if not isinstance(topic, str) or topic not in targets:
        raise ValueError("resolution requires the exact packet topic")
    target = targets[topic]
    current = next((r for r in read_closeout(home, commission, now) if r["topic"] == topic), None)
    fields = resolution_fields(draft)
    path = folder / f"RESOLUTION.{topic}.json"
    if current and current.get("resolution"):
        existing, _ = read_record(path)
        if existing and fields == resolution_fields(existing):
            return existing
    if not current or not current["blocking"] or current["state"] == "midpoint-missing":
        raise ValueError("resolution requires an unresolved exact closeout hold")
    prior = prior_fingerprint(folder)
    if fields.get("disposition") == "continue":
        result = "passed"
        check_resolution_fields(fields, now, result)
        evidence, receipt = verify_target(home, target, launched, now, result, commission_id=cid)
    else:
        result, evidence, receipt = observe_or_untested(home, target, launched, now, commission_id=cid)
        check_resolution_fields(fields, now, result)
    if prior_fingerprint(folder) != prior:
        raise ValueError("the prior closeout changed during resolution")
    record = {"schema": RESOLUTION, "commission_id": cid, "launched_at": launched.isoformat(),
              "resolved_at": now.isoformat(), "prior_sha256": prior, **binding(target), **fields,
              "landing_test_result": result, "evidence": evidence, "verification_receipt": receipt}
    return publish_record(path, record, ("resolved_at",))


# How a commission ended. Contracted packets say it in CLOSEOUT.json (and RESOLUTION.<topic>.json);
# every other commission says it in SETTLEMENT.json. Older settlement statuses keep their recorded
# meaning and read as the same words. `undisposed` is an ended commission with neither record.
SETTLEMENT = "research-desk.settlement/v1"
SETTLED_AS = {"landed": "landed", "incomplete": "incomplete", "superseded": "superseded",
              "closed": "landed", "closed_partial": "incomplete", "continued_elsewhere": "superseded",
              "prepared": "not-started"}
SETTLE_STATUSES = ("landed", "incomplete", "superseded")
LIVE = {"live", "live?", "paused", "limited", "halted", "active", "running"}
SWEEP_GRACE = MIDPOINT_GRACE


def evidence_file(home, relative):
    """A clean research-home-relative citation that resolves to a regular file inside the home."""
    if not isinstance(relative, str) or not relative or relative.startswith("/") or "\\" in relative \
            or os.path.normpath(relative) != relative or relative.split("/")[0] == "..":
        return False
    try:
        resolved = (home / relative).resolve(strict=True)
        resolved.relative_to(home.resolve())
        return resolved.is_file()
    except (OSError, ValueError):
        return False


def historical_citation(home, relative):
    """Read existing settlement citations through the research home's recorded topic moves."""
    if evidence_file(home, relative):
        return relative
    if not isinstance(relative, str) or not re.fullmatch(r"topics/[a-z0-9-]+/work/README[.]md", relative):
        return None
    index = regular_path(home, Path("history/MOVED.json"))
    if index is None:
        return None
    record, _ = read_record(index)
    moves = (record or {}).get("moves")
    dest = moves.get(relative) if isinstance(moves, dict) else None
    history = Path(relative).parents[1] / "history"
    if isinstance(dest, str) and Path(dest).parent == history and regular_path(home, Path(dest)):
        return dest
    return None


def settlement_record(home, cid):
    """The commission's valid SETTLEMENT.json and None, or None and why it does not count."""
    folder = cohort_path(home, cid)
    if not folder:
        return None, "invalid"
    record, problem = read_record(folder / "SETTLEMENT.json")
    if problem:
        return None, problem
    status, evidence = record.get("status"), record.get("evidence")
    start, end = stamp(record.get("activity_start")), stamp(record.get("activity_end"))
    if (record.get("schema") != SETTLEMENT or record.get("commission_id") != cid or not isinstance(status, str) or status not in SETTLED_AS
            or not stamp(record.get("as_of")) or not stamp(record.get("recorded_at"))
            or not text(record.get("recorded_by")) or not text(record.get("reason"))
            or not isinstance(evidence, list) or not evidence or not all(historical_citation(home, e) for e in evidence)
            or (start is None) != (end is None) or (start and end < start)
            or (start is None and not (status == "prepared" or (status == "superseded" and text(record.get("superseded_by")))))
            or (status == "incomplete" and not (text(record.get("next")) and text(record.get("owner"))))
            or (status == "landed" and not any(e.startswith("topics/") for e in evidence))):
        return None, "invalid"
    return record, None


def ended(home, commission, spec, now):
    """Whether the commission has stopped running: observed terminal, or its allowance is past and no window is live."""
    state = commission.get("state")
    if state in LIVE:
        return False
    stopped_at = stamp(commission.get("ended_at"))
    if state in TERMINAL or (stopped_at and stopped_at <= now):
        return True
    # Engine managers can keep running past the Desk allowance. Only the
    # Desk snapshot can attest a stop against the original run and session.
    if spec.get("manager_runner") == "opencode":
        return False
    _, deadline = launch_boundary(home, commission, spec)
    return bool(deadline and now >= deadline + SWEEP_GRACE)


def _row_landed(row):
    resolution = row.get("resolution")
    if resolution:
        return resolution.get("landing_test_result") == "passed"
    return row["verified"] and not row["blocking"]


def disposition(home, commission, now=None):
    """One answer for how a commission ended, from the record that says so, with its evidence and next step.

    landed: verified evidence (a passing contracted test, or a settlement citing topic evidence);
    incomplete: it ran and nothing verifiable landed, with the reason, owner and next step;
    superseded: replaced or withdrawn; not-started: a settled packet that never ran;
    undisposed: ended with no record; open, prepared or unknown while it has not ended.
    `alert` names a running commission past its midpoint with no contracted evidence.
    """
    now = now or dt.datetime.now(dt.timezone.utc)
    cid = commission.get("id")
    folder = cohort_path(home, cid)
    spec = packet_spec(home, cid) if folder else {}
    topics = spec.get("topics") or commission.get("topics") or []
    out = {"commission_id": cid, "disposition": "unknown", "source": None, "reason": None, "next": None,
           "owner": None, "next_date": None, "evidence": [], "recorded_at": None, "alert": None,
           "topics": [t for t in topics if isinstance(t, str)], "contracted": spec.get("closeout") == CLOSEOUT}
    if not folder or not folder.is_dir():
        return dict(out, reason="no readable cohort folder")
    launch, _ = read_record(folder / "LAUNCH.json")
    launch = launch if isinstance(launch, dict) and launch.get("commission_id") in (None, cid) else {}
    discarded = launch.get("discarded") if isinstance(launch.get("discarded"), dict) else None
    state = commission.get("state")
    engine = spec.get("manager_runner") == "opencode" or launch.get("manager_runner") == "opencode"
    if (engine and state in (None, "unknown", "quiet") and not discarded and not launch.get("superseded_by")
            and ((folder / "LAUNCH.json").exists() or stamp(commission.get("launched_at")))):
        # A disposition settles the work. Even a valid settlement cannot prove process exit.
        run_id = launch.get("managed_run_id")
        run = f" {run_id}" if text(run_id) else ""
        out["runtime_hold"] = out["alert"] = (
            f"awaiting confirmation of the OpenCode run{run} and session. "
            "Refresh the original run in Research Desk before closing or retrying")
    rows = read_closeout(home, commission, now) if spec.get("closeout") else []
    def decision(row):
        return row.get("resolution") or row.get("recorded_stop") or row

    if rows and all(row["verified"] or row.get("resolution") or row.get("recorded_stop") for row in rows):
        pending = [row for row in rows if not _row_landed(row)]
        first = (pending or rows)[0]
        decided = decision(first)
        return dict(out, disposition="incomplete" if pending else "landed", source=decided["receipt_path"],
                    recorded_at=decided.get("resolved_at", first["recorded_at"]), owner=decided.get("owner"), next_date=decided.get("next_date"),
                    reason=" ".join(f"{row['topic']}: {decision(row)['reason']}" for row in pending or rows),
                    next=("; ".join(f"{row['topic']}/{row['workstream_id']}: {decision(row)['disposition']} "
                                    f"by {decision(row)['owner']} from {decision(row)['next_date']}"
                                    for row in pending) or None),
                    evidence=[row["evidence_path"] for row in rows if row["evidence_verified"] or
                              (row.get("resolution") or {}).get("landing_test_result") in {"passed", "failed"}])
    record, settlement_problem = settlement_record(home, cid)
    if record:
        return dict(out, disposition=SETTLED_AS[record["status"]], source=f"cohorts/{cid}/SETTLEMENT.json",
                    reason=record["reason"], next=record.get("next"), owner=record.get("owner"),
                    evidence=[historical_citation(home, e) for e in record["evidence"]], recorded_at=record["recorded_at"])
    if launch.get("superseded_by") or discarded:
        why = (f"superseded by {launch['superseded_by']}" if launch.get("superseded_by")
               else f"discarded: {discarded.get('reason') or 'no reason recorded'}")
        return dict(out, disposition="superseded", source=f"cohorts/{cid}/LAUNCH.json", reason=why,
                    recorded_at=(discarded or {}).get("at"))
    if out.get("runtime_hold"):
        return dict(out, reason=out["runtime_hold"])
    if ended(home, commission, spec, now):
        if settlement_problem == "invalid":
            return dict(out, disposition="undisposed", settlement_invalid=True,
                        reason="invalid SETTLEMENT.json or missing cited evidence",
                        next=f"Reconcile the original records and cited evidence for {cid} before settlement. Preserve the existing receipt.")
        unresolved = [r for r in rows if not r["verified"] and not r.get("resolution")]
        missing = [f"{r['topic']}/{r['workstream_id']} ({r['state']})" for r in unresolved]
        command = f"python3 -I {Path(__file__).resolve()} --home {home}"
        if unresolved and any((folder / name).exists() for name in
                              ["CLOSEOUT.json", *(f"RESOLUTION.{r['topic']}.json" for r in unresolved)]):
            return dict(out, disposition="undisposed",
                        reason="Unverified record for " + ", ".join(missing) + ". " + unresolved[0]["reason"],
                        next=f"{command} check {cid} then reconcile the pinned evidence with its owner before resolving")
        settlement = f"{command} settle {cid} --receipt DRAFT.json"
        if not spec.get("closeout") and spec.get("manager_runtime") == "agent-manager":
            settlement = (f"Recheck with `{command} check {cid} --summary`. Confirm the original stop and "
                          f"review independent evidence before recording one disposition with `{settlement}`.")
        return dict(out, disposition="undisposed",
                    reason=("ended without a structured closeout for " + ", ".join(missing)) if missing
                    else "ended with no CLOSEOUT.json, SETTLEMENT.json or supersession",
                    next=("Check the Research Desk closeout sweep against the confirmed OpenCode stop"
                          if spec.get("manager_runner") == "opencode" and spec.get("closeout")
                          else f"{command} sweep {cid}" if spec.get("closeout") and launch_boundary(home, commission, spec)[0]
                          else settlement))
    alert = None
    late = [row for row in rows if row["state"] == "midpoint-missing"]
    if spec.get("manager_runner") == "opencode":
        launched, deadline = launch_boundary(home, commission, spec)
        if deadline and now >= deadline:
            alert = ("past its allowance without a confirmed OpenCode stop. "
                     "Check the original Agent Manager run and wind down before retrying")
    if alert and late:
        alert += ". Missing midpoint evidence for " + ", ".join(f"{r['topic']}/{r['workstream_id']}" for r in late)
    elif late:
        alert = "past its midpoint with no passing receipt for " + ", ".join(f"{r['topic']}/{r['workstream_id']}" for r in late)
    elif not alert and state in LIVE and not spec.get("closeout"):
        launched, deadline = launch_boundary(home, commission, spec)
        end = deadline or stamp(commission.get("allowance_end"))
        if launched and end and now >= launched + (end - launched) / 2:
            alert = "past its midpoint with no landing contract"
    return dict(out, disposition="prepared" if state == "prepared" else "open" if state in LIVE else "unknown",
                alert=alert, reason=alert)


def gap_label(cell):
    return f"{cell['check']}/{cell['target']} ({cell.get('reason') or cell['state']})"


def managed_packet(folder, cid, expected_revision=None):
    """Read the exact planned scope bound by api/internal/launch/revision.go."""
    launch, problem = read_record(folder / "LAUNCH.json")
    revision = (launch or {}).get("input_revision")
    if problem == "invalid" or (expected_revision and revision != expected_revision):
        raise ValueError("restore the original launch receipt before verification")
    if not revision and (launch or {}).get("idempotency_key") != cid + "#2":
        return read_record(folder / "PACKET.json")[0]  # legacy, before revision binding
    digest = hashlib.sha256(f"research-desk.launch-inputs/v1\0{cid}\0".encode())
    for name in ("PACKET.json", "README.md", "STANCE-MESSAGE.txt", "KERNEL.txt"):
        path = regular_path(folder, Path(name))
        if not path or path.stat().st_size > 4 << 20:
            raise ValueError(f"restore the original {name} before verification")
        data = path.read_bytes()
        digest.update(f"{name}\0true\0{len(data)}\0".encode())
        digest.update(data)
        if name == "PACKET.json":
            packet = json.loads(data)
    if digest.hexdigest() != revision:
        raise ValueError("launch inputs changed. Restore the frozen packet and manager instructions before verification")
    return packet


def managed_finish_rows(home, cid, *, end=None, expected_revision=None):
    """Evaluate the exact scheduled rows of an uncontracted managed packet."""
    # Import the same evaluator used to render the portfolio, including under -I.
    scripts = str(Path(__file__).resolve().parent)
    if scripts not in sys.path:
        sys.path.insert(0, scripts)
    import mission_check as mc

    folder = cohort_path(home, cid)
    packet = managed_packet(folder, cid, expected_revision) if folder else None
    if not isinstance(packet, dict) or packet.get("commission_id") != cid:
        raise ValueError("cannot verify the planned workstreams without the matching packet")
    plan, spec = packet.get("plan"), packet.get("spec")
    rows = plan.get("rows") if isinstance(plan, dict) else None
    topics = spec.get("topics") if isinstance(spec, dict) else None
    if not isinstance(rows, list) or not rows or not isinstance(topics, list):
        raise ValueError("managed settlement needs explicit planned workstreams")
    pairs = mc.planned(packet)
    if len(pairs) != len(rows) or len(set(pairs)) != len(rows) or any(topic not in topics or not NAME.fullmatch(topic) or not text(ws)
                                      for topic, ws in pairs):
        raise ValueError("invalid workstream in the managed packet plan")
    import model_checks
    import result_contract

    reports, result = {}, []
    for (topic, ws), assignment in zip(pairs, rows):
        row = {"topic": topic, "workstream_id": ws, "finish": "unknown", "blocking": True, "checks": []}
        result.append(row)
        if text(assignment.get("owner")):
            row["owner"] = assignment["owner"]
        try:
            row["unsupported_dimensions"] = result_contract.unsupported_dimensions(assignment["result_contract"])
            if topic not in reports:
                reports[topic] = mc.model.compute(home, topic, certify=False)
            source, status, _ = reports[topic]
            if status is None:
                raise ValueError("; ".join(mc.model.blocking(source)))
            definition = next((w for w in source.model["workstreams"] if w["id"] == ws), None)
            stream = next((w for w in status["workstreams"] if w["id"] == ws), None)
            if not definition or not stream:
                raise ValueError("workstream missing from model")
            if definition["state"] == "landed":
                raise ValueError("historical landing cannot verify this window")
            row["finish"] = stream["finish"]["state"]
            row["reason"] = stream["next"]["why"] or stream["finish"]["why"]
            row["checks"] = model_checks.verify_finish_cells(home, packet, definition, stream, topic, end=end)
            row["currently_verified"] = sum(c["state"] == "verified" for c in row["checks"])
            for cell in row["checks"]:
                if cell["state"] == "verified" and end:
                    measured = stamp(cell["measured_at"])
                    if not measured or measured > end:
                        cell.update(state="unknown", reason="measurement time missing" if not measured
                                    else "measured after the claimed activity end")
            gaps = [cell for cell in row["checks"] if cell["state"] != "verified"]
            if gaps:
                row["reason"] = (f"{len(gaps)} of {len(row['checks'])} automated targets unresolved. "
                                 f"Check {gap_label(gaps[0])}.")
            row["blocking"] = bool(gaps) or row["finish"] not in mc.FINISHED
        except (mc.model.UsageError, OSError, ValueError, KeyError, TypeError) as exc:
            row["reason"] = f"finish verification unavailable: {exc}"
    return result


def desk_instant(value):
    """Keep the final three digits of Desk's RFC3339Nano timestamps across Python's microsecond cut."""
    match = re.fullmatch(r"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.(\d{1,9}))?(?:Z|[+-]\d{2}:\d{2})",
                         value) if isinstance(value, str) else None
    instant = stamp(value) if match else None
    return (instant, (match.group(1) or "").ljust(9, "0")[6:]) if instant else None


def managed_goal_step(launch, cid, runner, *, now=None):
    """Bind a managed goal receipt to the original dispatch, including after a lost reply."""
    if not isinstance(launch, dict) or not text(cid) or runner not in ("", "opencode"):
        return None
    authority, checks, steps = launch.get("authority"), launch.get("managed_checks"), launch.get("steps")
    if (launch.get("schema") != "research-desk.launch/v1" or launch.get("commission_id") != cid
            or launch.get("launched_by") != "desk" or launch.get("manager_runtime") != "agent-manager"
            or launch.get("manager_runner", "") != runner or not text(launch.get("managed_run_id"))
            or launch.get("failed") is not None or launch.get("discarded") is not None
            or not isinstance(authority, dict) or not isinstance(checks, list) or authority not in checks
            or not text(authority.get("source")) or authority.get("operation") != "research.launch"
            or authority.get("target") != f"research-desk:commission/{cid}" or not isinstance(steps, list)):
        return None
    web, thread = launch.get("web_console_session_id"), launch.get("thread_id")
    session, delivery = launch.get("managed_session_id"), launch.get("goal_delivery")
    if runner == "opencode":
        if web or thread or not text(session) or delivery != "prompt_carried":
            return None
    elif session or delivery or not text(web) or not text(thread):
        return None
    sent = [s for s in steps if isinstance(s, dict) and s.get("step") == "goal_sent"]
    verified = [s for s in steps if isinstance(s, dict) and s.get("step") == "goal_verified"]
    if len(sent) != 1 or len(verified) != 1:
        return None
    accepted, confirmed = desk_instant(sent[0].get("at")), desk_instant(verified[0].get("at"))
    if (not accepted or not confirmed or accepted != desk_instant(authority.get("checked_at"))
            or confirmed < accepted or confirmed[0] > (now or dt.datetime.now(dt.timezone.utc))):
        return None
    return verified[0]


def desk_commission(cid):
    """Obtain the current runtime observation directly, never from a settlement draft."""
    try:
        result = subprocess.run(["research-desk", "commission", cid, "--json"], capture_output=True,
                                timeout=45, check=True)
        response = json.loads(result.stdout)
    except (OSError, subprocess.SubprocessError, ValueError) as exc:
        raise ValueError(f"Cannot confirm the OpenCode stop. Recheck research-desk commission {cid} --json") from exc
    return response.get("commission") if isinstance(response, dict) else None


def observed_stop(folder, cid, launch, end, now):
    if not managed_goal_step(launch, cid, "opencode", now=end):
        raise ValueError("Restore the original verified OpenCode launch before settlement")
    current = desk_commission(cid)
    if (not isinstance(current, dict) or current.get("id") != cid or current.get("folder") != str(folder)
            or current.get("state") not in ("COMMISSION_STATE_STOPPED", "COMMISSION_STATE_ENDED")):
        raise ValueError("Research Desk has not confirmed the OpenCode stop for this commission folder")
    observed = current.get("observed_manager")
    run, session = launch["managed_run_id"], launch["managed_session_id"]
    if not isinstance(observed, dict) or observed.get("run_id") != run or observed.get("session_id") != session:
        raise ValueError("Research Desk must confirm the original OpenCode run and session before settlement")
    ended = current.get("ended")
    evidence = ended.get("evidence") if isinstance(ended, dict) else None
    if (not isinstance(evidence, dict) or evidence.get("known") is not True or ended.get("at_least")
            or evidence.get("source") != f"agent-manager:run/{run}"
            or not (stopped := stamp(ended.get("value"))) or not end <= stopped <= now):
        raise ValueError("The activity interval must end by the confirmed OpenCode run end")
    return {"run_id": run, "session_id": session, "ended_at": ended["value"]}


def verify_managed_landing(home, cid, evidence, end, spec):
    launch, _ = read_record(cohort_path(home, cid) / "LAUNCH.json")
    if not managed_goal_step(launch, cid, spec.get("manager_runner", ""), now=end):
        raise ValueError("landed needs a verified Desk launch before the activity ends")
    rows = managed_finish_rows(home, cid, end=end, expected_revision=launch.get("input_revision"))
    gaps = [f"{row['topic']}/{row['workstream_id']} ({row['finish']}): {row['reason']}"
            for row in rows if row["blocking"]]
    if gaps:
        raise ValueError("planned workstreams unfinished. Record incomplete with owner and next: " + "; ".join(gaps))
    for topic in sorted({row["topic"] for row in rows}):
        if not any(path.startswith(f"topics/{topic}/") and regular_path(home, Path(path)) for path in evidence):
            raise ValueError(f"landed needs topic evidence for {topic}")
    return [dict(cell, topic=row["topic"], workstream_id=row["workstream_id"])
            for row in rows for cell in row["checks"]]


def write_settlement(home, commission, draft, now=None):
    """Record how an ended commission without a structured closeout ended; immutable, identical retry returns it."""
    now = now or dt.datetime.now(dt.timezone.utc)
    cid = commission.get("id")
    folder = cohort_path(home, cid)
    if not folder or not folder.is_dir():
        raise ValueError("settle needs an existing commission folder")
    spec = packet_spec(home, cid)
    closeout_file = folder / "CLOSEOUT.json"
    if spec.get("closeout") and closeout_file.exists():
        raise ValueError("CLOSEOUT.json already records this contracted commission; use resolve to change its scope")
    status = draft.get("status")
    if status not in SETTLE_STATUSES:
        raise ValueError("status must be landed, incomplete or superseded")
    start, end = stamp(draft.get("activity_start")), stamp(draft.get("activity_end"))
    evidence = draft.get("evidence")
    unrun = not (draft.get("activity_start") or draft.get("activity_end"))
    if unrun:  # a packet that never ran: only a later packet replacing it settles it
        if status != "superseded" or not text(draft.get("superseded_by")) or (folder / "LAUNCH.json").exists():
            raise ValueError("a commission with no activity interval must be an unlaunched packet superseded_by a named one")
        replacement = cohort_path(home, draft["superseded_by"].strip())
        if not replacement or not replacement.is_dir():
            raise ValueError("superseded_by must name a commission folder")
    elif not start or not end or end < start or end > now:
        raise ValueError("activity_start and activity_end must be RFC 3339 times, in order, not in the future")
    if not text(draft.get("reason")) or not text(draft.get("recorded_by")):
        raise ValueError("settle needs a reason and recorded_by")
    if not isinstance(evidence, list) or not evidence or not all(evidence_file(home, e) for e in evidence):
        raise ValueError("evidence must list research-home-relative regular files")
    if status == "landed" and not any(e.startswith("topics/") for e in evidence):
        raise ValueError("landed must cite the topic evidence that verifies it")
    if status == "incomplete" and not (text(draft.get("next")) and text(draft.get("owner"))):
        raise ValueError("incomplete needs owner and next: what the topic should do next")
    record = {"schema": SETTLEMENT, "commission_id": cid, "status": status,
              "as_of": (stamp(draft.get("as_of")) or end or now).isoformat()}
    if not unrun:
        record |= {"activity_start": start.isoformat(), "activity_end": end.isoformat()}
    record |= {"recorded_at": now.isoformat(), "recorded_by": draft["recorded_by"].strip(),
               "reason": draft["reason"].strip(), "evidence": evidence}
    for key in ("owner", "next", "superseded_by"):
        if text(draft.get(key)):
            record[key] = draft[key].strip()
    path = folder / "SETTLEMENT.json"
    if path.exists():
        return existing_record(path, record, ("recorded_at",))
    # The sweep skips settled commissions. Never let a generic disposition
    # replace the pinned test or release a verified run's scope.
    if not spec and ((folder / "PACKET.json").exists() or (folder / "LAUNCH.json").exists()):
        raise ValueError("restore the commission packet before settling this run")
    if spec.get("closeout") and (status == "landed" or launch_boundary(home, commission, spec)[0]):
        raise ValueError("this commission requires structured closeout. Use write or the Research Desk sweep")
    launch, problem = read_record(folder / "LAUNCH.json")
    if not unrun and (spec.get("manager_runner") == "opencode" or
                      launch and (launch.get("manager_runner") == "opencode" or launch.get("managed_session_id"))):
        if spec.get("manager_runtime") != "agent-manager" or spec.get("manager_runner") != "opencode":
            raise ValueError("reconcile the original packet and launch before OpenCode settlement")
        record["observed_manager"] = observed_stop(folder, cid, launch, end, now)
    if status == "landed" and spec.get("manager_runtime") != "agent-manager":
        if (problem == "invalid" or launch and (launch.get("commission_id") != cid or launch.get("managed_run_id")
                                                or launch.get("manager_runtime") == "agent-manager")):
            raise ValueError("reconcile the original packet and launch before claiming a landing")
    if status == "landed" and spec.get("manager_runtime") == "agent-manager":
        verified = verify_managed_landing(home, cid, evidence, end, spec)
        if verified:
            record["verified_gates"] = verified
    return publish_record(path, record, ("recorded_at",))


def sweep(home, commissions, now=None):
    """Close every ended contracted commission that has no CLOSEOUT.json, from what its pinned test observes now.

    The manager's own closeout is the rule; this is the safety net when it never came. Nothing is claimed
    beyond the observed test: missing evidence is `unknown`/`missing` on hold for the target owner, a
    passing test without a passing midpoint is `partial`, and only a passing midpoint and final test is
    `positive`. Ended commissions without the contract need a judged settlement and are only reported.
    """
    wall_clock = now is None
    now = now or dt.datetime.now(dt.timezone.utc)
    out = []
    for commission in commissions:
        cid = commission.get("id")
        folder = cohort_path(home, cid)
        if not folder or not folder.is_dir():
            continue
        spec = packet_spec(home, cid)
        if not ended(home, commission, spec, now):
            continue
        settlement, problem = settlement_record(home, cid)
        if settlement:
            continue
        if problem != "missing":
            out.append({"commission_id": cid, "message": "invalid SETTLEMENT.json. Reconcile the record and its evidence before closeout"})
            continue
        if not spec.get("closeout"):
            launch, _ = read_record(folder / "LAUNCH.json")
            if (not (launch or {}).get("superseded_by") and not (launch or {}).get("discarded")
                    and launch_boundary(home, commission, spec)[0]):
                out.append({"commission_id": cid, "message": "ended without the closeout contract; record its settlement"})
            continue
        if (folder / "CLOSEOUT.json").exists():
            continue
        launched, _ = launch_boundary(home, commission, spec)
        try:
            targets = validate_targets(spec.get("landing_targets"), spec.get("topics"), contracted=True)
        except (TypeError, ValueError) as exc:
            out.append({"commission_id": cid, "message": f"ended with an unreadable landing contract: {exc}"})
            continue
        if not launched:
            out.append({"commission_id": cid, "message": "ended with no verified launch time; record its settlement"})
            continue
        returns = []
        for topic, target in targets.items():
            result, _, _ = observe_or_untested(home, target, launched, now, commission_id=cid)
            midpoint = result == "passed" and midpoint_passed(home, commission, spec, target, now)
            outcome, decision = (("positive", "accept") if midpoint else ("partial", "continue")
                                 if result in {"passed", "failed"} else ("unknown", "hold"))
            seen = {"passed": "the pinned test passes on the evidence" + ("" if midpoint else " but no passing midpoint receipt exists"),
                    "failed": "the pinned test fails on the evidence",
                    "missing": f"no post-launch evidence at {target['evidence_path']}",
                    "unknown": "the pinned test could not return a verdict"}[result]
            returns.append({"topic": topic, "outcome": outcome, "landing_test_result": result, "disposition": decision,
                            "owner": target["owner"], "next_date": now.date().isoformat(),
                            "reason": f"Closeout sweep: the commission ended without a closeout; {seen}. "
                                      f"Next: {target['owner']} resolves (continue with a passing test, or stop) or rescopes {target['id']}."})
        try:
            write_record(home, commission, {"returns": returns}, now=None if wall_clock else now)
        except (OSError, ValueError) as exc:
            out.append({"commission_id": cid, "message": f"closeout sweep failed: {exc}"})
            continue
        out.append({"commission_id": cid, "message": "closed as " + ", ".join(
            f"{r['topic']} {r['outcome']} (test {r['landing_test_result']})" for r in returns)})
    return out


def files_commissions(home):
    """Commission rows from the cohort folders alone, for use without the desk: no session state is guessed."""
    rows = []
    for folder in sorted((home / "cohorts").iterdir()) if (home / "cohorts").is_dir() else []:
        if folder.is_dir() and not folder.is_symlink() and NAME.fullmatch(folder.name):
            rows.append({"id": folder.name, "state": None})
    return rows


def overlaps(row, target):
    return ((row["topic"], row["workstream_id"]) == (target["topic"], target["id"])
            or row["evidence_path"] == target["evidence_path"] or row["portfolio_gate"] == target["portfolio_gate"])


def admission_topics(row, targets, topics):
    """Match exact workstream, evidence path or portfolio gate. An unscoped packet needs a topic decision."""
    by_topic = {target["topic"]: target for target in targets if isinstance(target, dict)
                and all(target.get(k) for k in ("topic", "id", "evidence_path", "portfolio_gate"))}
    exact = all(row.get(k) for k in ("topic", "workstream_id", "evidence_path", "portfolio_gate"))
    return [topic for topic in topics if (overlaps(row, by_topic[topic]) if exact and topic in by_topic else row["topic"] == topic)]


def dimension_review(rows):
    gaps = [f"{r['topic']}/{r['workstream_id']} ({', '.join(r['unsupported_dimensions'])})"
            for r in rows if r.get("unsupported_dimensions")]
    if gaps:
        return ["Check these outcomes independently because they lack frozen evidence rules. " + ", ".join(gaps)]
    return []


def check_summary(rows):
    blocked = sum(r["blocking"] for r in rows)
    lines = [f"{blocked} of {len(rows)} workstreams blocked"]
    for row in rows:
        scope = f"{row['topic'] or '?'}/{row['workstream_id'] or '?'}"
        state = row.get("finish") or row.get("state") or "unknown"
        checks = row.get("checks")
        if checks:
            verified = sum(c["state"] == "verified" for c in checks)
            state += f" · {verified}/{len(checks)} automated targets verified"
        reason = row.get("reason") if row["blocking"] else None
        if checks and verified < len(checks):
            reason = gap_label(next(c for c in checks if c["state"] != "verified"))
        lines.append(f"{scope} · {state}" + (f" · {reason}" if reason else ""))
    return "\n".join(lines + dimension_review(rows))


def managed_review(home, commission):
    """Describe remaining work on a stopped run without changing its disposition."""
    cid = commission["id"]
    spec = packet_spec(home, cid)
    if (commission.get("state") not in ("ended", "stopped") or spec.get("closeout")
            or spec.get("manager_runtime") != "agent-manager"):
        raise ValueError("review requires a stopped managed commission without structured closeout")
    record, problem = settlement_record(home, cid)
    if record:
        return []
    if problem != "missing":
        return ["Invalid SETTLEMENT.json. Reconcile the original record and its evidence."]
    end = stamp(commission.get("ended_at"))
    try:
        rows = managed_finish_rows(home, cid, end=end, expected_revision=commission.get("input_revision"))
    except (OSError, ValueError) as exc:
        return [f"Finish evidence unavailable. {exc}"]
    messages = [f"{row['topic']}/{row['workstream_id']} needs review. {row['reason']}"
                for row in rows if row["blocking"]]
    if messages:
        messages.append("Record incomplete work with its owner and next measurement before recommissioning.")
    else:
        messages.append("Model checks passed. Independently review topic evidence and the original run before settlement.")
    for row in rows:
        if not row["checks"]:
            continue
        verified = sum(c["state"] == "verified" for c in row["checks"])
        total = len(row["checks"])
        owner = f" · {row['owner']}" if row.get("owner") else ""
        timing = f", {verified}/{total} measured by the run end" if end else ""
        reconfirmed = sum("current_pass" in c for c in row["checks"])
        if reconfirmed:
            timing += f" ({reconfirmed} original receipts independently matched to later passes)"
        messages.append(f"{row['topic']}/{row['workstream_id']}{owner} · "
                        f"{row['currently_verified']}/{total} automated targets verified now{timing}")
    messages.extend(dimension_review(rows))
    if not end:
        messages.append("Confirm the original run end before accepting measurement times.")
    return messages


def lifecycle(home, request):
    """Serve batched read-only admission and midpoint decisions to Research Desk."""
    now = stamp(request.get("now"))
    if now is None:
        raise ValueError("lifecycle request needs an exact observation time")
    if request.get("managed_review"):
        return [{"commission_id": c["id"], "message": message} for c in request["commissions"]
                for message in managed_review(home, c)]
    if request.get("sweep"):
        return sweep(home, request["commissions"])
    if request.get("midpoint"):
        due = []
        for c in request["commissions"]:
            spec = packet_spec(home, c["id"])
            if spec.get("closeout") != CLOSEOUT:
                continue
            launched, deadline = launch_boundary(home, c, spec)
            if not launched or not deadline or now < midpoint_boundary(launched, deadline)[1]:
                continue
            try:
                targets = validate_targets(spec.get("landing_targets"), spec.get("topics"), contracted=True)
                missing = [topic for topic, target in targets.items() if not midpoint_passed(home, c, spec, target, now)]
            except (TypeError, ValueError):
                missing = c.get("topics") or ["unreadable target"]
            if missing:
                due.append({"commission_id": c["id"], "message": "exact midpoint did not pass for " + ", ".join(missing)})
        return due

    candidate = request["candidate"]
    return [{"commission_id": row["commission_id"],
             "message": f"{topic}: {row['state']} at {row['workstream_id'] or row['topic']}; {row['reason']}"}
            for c in request["commissions"] if c["id"] != candidate.get("id")
            for row in read_closeout(home, c, now) if row["blocking"]
            for topic in admission_topics(row, candidate.get("targets") or [], candidate["topics"])]


def write_record(home, commission, draft, *, midpoint=False, now=None):
    """Validate before publication and use an exclusive atomic create for closeout."""
    wall_clock = now is None
    now = now or dt.datetime.now(dt.timezone.utc)
    cid = commission.get("id")
    folder = cohort_path(home, cid)
    spec = packet_spec(home, cid)
    if not folder or spec.get("closeout") != CLOSEOUT:
        raise ValueError("commission does not declare the structured closeout contract")
    targets = validate_targets(spec.get("landing_targets"), spec.get("topics") or [], contracted=True)
    launched, deadline = launch_boundary(home, commission, spec)
    if not launched or not deadline or now <= launched:
        raise ValueError("the verified launch and allowance deadline are required")
    due, review_end = midpoint_boundary(launched, deadline)
    if midpoint and not due <= now <= review_end:
        raise ValueError("midpoint review must be recorded within 15 minutes of the hard midpoint")
    key = "reviews" if midpoint else "returns"
    name = "MIDPOINT.json" if midpoint else "CLOSEOUT.json"
    source = draft.get(key)
    if not isinstance(source, list) or not all(isinstance(row, dict) and isinstance(row.get("topic"), str) for row in source):
        raise ValueError(f"draft must contain a {key} list with a topic in each row")
    by_topic = {row["topic"]: row for row in source}
    if len(by_topic) != len(source) or set(by_topic) != set(targets):
        raise ValueError("draft must contain exactly one row for every packet target")
    rows = []
    decision_fields = ("outcome", "landing_test_result", "disposition", "owner", "next_date", "reason")
    path = folder / name
    if not midpoint:
        existing, problem = read_record(path)
        if problem != "missing":
            checked = read_closeout(home, commission, now, resolve=False)
            if checked and all(row["verified"] and all(by_topic[row["topic"]].get(k) == row[k] for k in decision_fields)
                               and all(k not in by_topic[row["topic"]] or by_topic[row["topic"]][k] == v
                                       for k, v in binding(targets[row["topic"]]).items()) for row in checked):
                return existing
            raise ValueError("an authoritative closeout already exists for this commission")
    for topic, target in targets.items():
        row = binding(target)
        supplied = by_topic[topic]
        if any(k in supplied and supplied[k] != v for k, v in row.items()):
            raise ValueError(f"{topic}: draft does not match the packet target")
        row.update({k: supplied.get(k) for k in (("landing_test_result",) if midpoint else decision_fields)})
        result = row["landing_test_result"]
        if not isinstance(result, str) or result not in TEST_RESULTS:
            raise ValueError(f"{topic}: landing_test_result must be passed, failed, missing or unknown")
        if not midpoint:
            validate_decision(row, now)
            if row["outcome"] == "positive" and not midpoint_passed(home, commission, spec, target, now):
                raise ValueError(f"{topic}: a positive closeout requires a passing exact midpoint receipt")
        if result in {"passed", "failed"}:
            row["evidence"], row["verification_receipt"] = verify_target(home, target, launched, now, result, commission_id=cid)
        rows.append(row)
    recorded = dt.datetime.now(dt.timezone.utc) if wall_clock else now
    if midpoint and recorded > review_end:
        raise ValueError("midpoint verification finished after the review window")
    record = {"schema": MIDPOINT if midpoint else CLOSEOUT, "commission_id": cid,
              "launched_at": launched.isoformat(), "deadline": deadline.isoformat(),
              "reviewed_at" if midpoint else "recorded_at": recorded.isoformat(), key: rows}
    return publish_record(path, record, ("reviewed_at" if midpoint else "recorded_at",))


def existing_record(path, record, time_fields):
    existing, _ = read_record(path)
    if existing and all(existing.get(k) == v for k, v in record.items() if k not in time_fields):
        return existing
    raise ValueError(f"an authoritative {path.name} already exists for this commission") from None


def publish_record(path, record, time_fields):
    folder = path.parent
    with tempfile.NamedTemporaryFile(mode="w", encoding="utf-8", dir=folder, delete=False) as tmp:
        temp_path = Path(tmp.name)
        try:
            json.dump(record, tmp, indent=2, ensure_ascii=False)
            tmp.write("\n")
            tmp.flush()
            os.fsync(tmp.fileno())
            tmp.close()
            try:
                os.link(temp_path, path)
            except FileExistsError:
                return existing_record(path, record, time_fields)
        finally:
            temp_path.unlink(missing_ok=True)
    directory = os.open(folder, os.O_RDONLY | os.O_DIRECTORY)
    try:
        os.fsync(directory)
    finally:
        os.close(directory)
    return record


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--home", type=Path, default=Path.home() / ".vrooli/research")
    parser.add_argument("--launched-at", help="exact session start for a manually launched commission")
    parser.add_argument("action", choices=("midpoint", "write", "check", "resolve", "settle", "disposition", "sweep", "lifecycle"))
    parser.add_argument("commission_id", nargs="?")
    parser.add_argument("--receipt", type=Path, help="JSON draft for midpoint, closeout, resolution or settlement")
    parser.add_argument("--summary", action="store_true", help="show a concise check report instead of JSON")
    args = parser.parse_args()
    if args.summary and args.action != "check":
        parser.error("--summary only applies to check")
    args.home = args.home.expanduser().absolute()
    commission = {"id": args.commission_id, "launched_at": args.launched_at}
    try:
        if args.action == "lifecycle":
            print(json.dumps(lifecycle(args.home, json.load(sys.stdin))))
        elif args.action in ("disposition", "sweep") and not args.commission_id:
            rows = files_commissions(args.home)
            result = sweep(args.home, rows) if args.action == "sweep" else [disposition(args.home, row) for row in rows]
            print(json.dumps(result, indent=2, ensure_ascii=False))
        elif not args.commission_id:
            raise ValueError("commission id is required")
        elif args.action == "check":
            spec = packet_spec(args.home, args.commission_id)
            if spec.get("manager_runtime") == "agent-manager" and not spec.get("closeout"):
                rows = managed_finish_rows(args.home, args.commission_id)
            else:
                rows = read_closeout(args.home, dict(commission, state="ended"))
            if not rows:
                raise ValueError("No checkable closeout rows. Verify the packet and inspect disposition before proceeding.")
            print(check_summary(rows) if args.summary else json.dumps(rows, indent=2))
            if any(row["blocking"] for row in rows):
                parser.exit(1)
        elif args.action == "disposition":
            print(json.dumps(disposition(args.home, commission), indent=2, ensure_ascii=False))
        elif args.action == "sweep":
            if packet_spec(args.home, args.commission_id).get("manager_runner") == "opencode":
                raise ValueError("Use the Research Desk closeout sweep with a confirmed OpenCode stop")
            print(json.dumps(sweep(args.home, [dict(commission, state="ended")]), indent=2, ensure_ascii=False))
        else:
            draft, _ = read_record(args.receipt) if args.receipt else (None, "missing")
            if draft is None:
                raise ValueError("--receipt must name a readable JSON draft")
            if args.action == "resolve":
                result = write_resolution(args.home, commission, draft)
            elif args.action == "settle":
                result = write_settlement(args.home, commission, draft)
            else:
                result = write_record(args.home, commission, draft, midpoint=args.action == "midpoint")
            print(json.dumps(result, indent=2, ensure_ascii=False))
    except (OSError, ValueError) as exc:
        parser.exit(1, f"{exc}\n")


if __name__ == "__main__":
    main()
