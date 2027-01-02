"""Project selected Math Research receipts into the existing Desk file viewer."""

from datetime import datetime, timedelta, timezone
from hashlib import sha256
import json
import os
from pathlib import Path
import re
import stat
from urllib.parse import quote, urlsplit


PREFLIGHT = "math-research.priority-preflight"
DISCOVERY = "math-research.priority-discovery"
WATCH = "math-research.active-claim-watch"
HEX = r"[a-f0-9]{64}"
PROGRAM_ID = r"prog_[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}"
REVIEW_STATES = {"reviewed_search", "prior_work_found", "refresh_required"}
WATCH_DISPOSITIONS = {"baseline", "changed", "unchanged", "inconclusive"}
GOOD_COVERAGE = {"ok", "empty"}
MAX_RECEIPT_BYTES = 131072
PREVIEW = 4


def require(condition):
    if not condition:
        raise ValueError("Unexpected owner report shape or identity.")


def matches(pattern, value):
    return isinstance(value, str) and re.fullmatch(pattern, value) is not None


def canonical_sha(value):
    return sha256(json.dumps(value, sort_keys=True, ensure_ascii=False, allow_nan=False,
                             separators=(",", ":")).encode("utf-8")).hexdigest()


def stamp(value):
    require(isinstance(value, str) and len(value) <= 40)
    result = datetime.fromisoformat(value.replace("Z", "+00:00"))
    require(result.utcoffset() is not None)
    return result


def date_text(value):
    return value.astimezone(timezone.utc).isoformat(timespec="seconds").replace("+00:00", "Z")


def short(value, limit=160):
    return " ".join(value.split()).encode("utf-8")[:limit].decode("utf-8", errors="ignore") if isinstance(value, str) else ""


def link(value):
    if not isinstance(value, str) or len(value.encode("utf-8")) > 1024 or re.search(r"[\s\x00-\x1f\x7f\\<>]", value):
        return ""
    try:
        target = urlsplit(value)
        if target.scheme in {"http", "https"} and target.hostname and target.username is None:
            return value
    except ValueError:
        pass
    return ""


def rows(value, limit):
    require(isinstance(value, list) and len(value) <= limit and all(isinstance(row, dict) for row in value))
    return value


def count(value, displayed):
    require(type(value) is int and displayed <= value <= 10000)
    return value


def read_review(claim_id, hours):
    handle = lib.math_research.priority_preflight(claim_id=claim_id, max_age_hours=hours)
    child = program.child_envelope(handle)
    require(child.get("program") == PREFLIGHT and child.get("version") == "1")
    if child["status"] not in {"ok", "partial"}:
        if any(error.get("class") == "invalid_response" for error in child["errors"]):
            raise ValueError("Math Research preflight did not return a valid report.")
        return {"state": "unavailable", "owner_status": child["status"]}
    data = child["signals"]
    require(data.get("claim_id") == claim_id and data.get("disposition") in REVIEW_STATES)
    require(matches(HEX, data.get("source_document_sha256")))
    require(matches(HEX, data.get("claim_pin_sha256")))
    source = link(data.get("source_locator"))
    require(source and isinstance(data.get("subproblem"), str) and data["subproblem"])
    observations = rows(data.get("reviewed_observations"), 20)
    gaps = rows(data.get("coverage_gaps"), 20)
    direct_matches = rows(data.get("direct_matches"), 20)
    observed_count = count(data.get("reviewed_observation_count"), len(observations))
    gap_count = count(data.get("coverage_gap_count"), len(gaps))
    direct_match_count = count(data.get("direct_match_count"), len(direct_matches))
    digest = handle.meta().get("digest")
    reasons = set(data.get("coverage_gap_reasons", [gap.get("reason") for gap in gaps]))
    if observed_count == 0 or (gap_count == 2 and reasons == {"missing_search"}):
        state = "empty"
    elif "stale_search" in reasons:
        state = "stale"
    elif gap_count:
        state = "incomplete"
    else:
        state = "fresh"
    return {
        "state": state,
        "owner_status": child["status"],
        "program_digest": digest if matches(HEX, digest) else "",
        "disposition": data["disposition"],
        "source_locator": source,
        "source_version": short(data.get("source_version")),
        "source_document_sha256": data["source_document_sha256"],
        "claim_pin_sha256": data["claim_pin_sha256"],
        "subproblem": short(data["subproblem"]),
        "observations": [observation(row) for row in observations[:PREVIEW]],
        "observation_count": observed_count,
        "coverage_gaps": [{
            "reason": short(gap.get("reason")), "kind": short(gap.get("kind")), "source": short(gap.get("source")),
            "reference_url": link(gap.get("reference_url")),
        } for gap in gaps[:PREVIEW]],
        "coverage_gap_count": gap_count,
        "direct_matches": [observation(row) for row in direct_matches[:PREVIEW]],
        "direct_match_count": direct_match_count,
    }


def observation(row):
    return {
        "kind": short(row.get("kind")), "outcome": short(row.get("outcome")),
        "checked_at": date_text(stamp(row["checked_at"])), "reference_url": link(row.get("reference_url")),
        "source": short(row.get("source"), 40), "attribution": short(row.get("attribution")),
        "search_packet_sha256": row.get("search_packet_sha256", "") if matches(HEX, row.get("search_packet_sha256")) else "",
        "evidence_sha256": row.get("evidence_sha256", "") if matches(HEX, row.get("evidence_sha256")) else "",
        "candidate_id": short(row.get("candidate_id")),
    }


def read_runtime(program_id, name):
    result = program_runtime.programs.get(id=program_id).raw()
    row = result.get("program") if isinstance(result, dict) else None
    require(isinstance(row, dict) and row.get("id") == program_id)
    return project_runtime(row, name, {"provenance": "runtime"})


def project_runtime(row, name, identity):
    require(isinstance(row, dict) and matches(PROGRAM_ID, row.get("id")))
    require(program.select_field(row, "programName", "program_name") == name)
    digest = program.select_field(row, "programDigest", "program_digest")
    require(matches(HEX, digest))
    identity.update(program_id=row["id"], program_digest=digest)
    status = row.get("status")
    require(isinstance(status, str))
    status = status.removeprefix("PROGRAM_STATUS_").lower()
    if status in {"accepted", "running"}:
        return {**identity, "state": "pending"}, None
    if status in {"failed", "cancelled"}:
        return {**identity, "state": "unavailable"}, None
    require(status == "succeeded" and isinstance(row.get("stdout"), str))
    require(len(row["stdout"].encode("utf-8")) <= MAX_RECEIPT_BYTES)
    return project_envelope(identity, json.loads(row["stdout"]), name)


def project_envelope(identity, data, name):
    require(isinstance(data, dict) and data.get("program") == name and data.get("version") == "1")
    state = data.get("status")
    if state in {"unavailable", "failed", "refused"}:
        return {**identity, "state": "unavailable", "owner_status": state}, None
    require(state in {"ok", "partial"} and isinstance(data.get("signals"), dict))
    return {**identity, "owner_status": state}, data["signals"]


def read_artifact(root, relative):
    home = Path(root).resolve(strict=True)
    path = (home / relative).resolve(strict=True)
    require(path.is_relative_to(home))
    fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    with os.fdopen(fd, "rb") as source:
        require(stat.S_ISREG(os.fstat(source.fileno()).st_mode))
        raw = source.read(MAX_RECEIPT_BYTES + 1)
    require(len(raw) <= MAX_RECEIPT_BYTES)
    data = json.loads(raw)
    return {"provenance": "research_home_artifact", "artifact_path": str(Path(root) / relative),
            "artifact_sha256": sha256(raw).hexdigest()}, data


def read_collection_file(root, relative):
    identity, data = read_artifact(root, relative)
    require(isinstance(data, dict) and type(data.get("terminal")) is bool)
    return project_runtime(data.get("program"), DISCOVERY, identity)


def read_watch_file(root, relative, claim_id):
    identity, data = read_artifact(root, relative)
    require(isinstance(data, dict) and type(data.get("schema_version")) is int and data["schema_version"] == 1)
    require(isinstance(data.get("scope"), dict) and data["scope"].get("claim_id") == claim_id)
    baseline = data.get("baseline_receipt_id", "")
    require(not baseline or matches("watch_receipt_" + HEX, baseline))
    identity["attempted_at"] = date_text(stamp(data["attempted_at"]))
    runtime = data.get("runtime")
    require(isinstance(runtime, dict))
    if runtime:
        require(runtime.get("program_name") == WATCH and matches(PROGRAM_ID, runtime.get("id"))
                and matches(HEX, runtime.get("program_digest")))
        identity.update(program_id=runtime["id"], program_digest=runtime["program_digest"])
    result, signals = project_envelope(identity, data.get("envelope"), WATCH)
    if signals is not None:
        require(runtime and isinstance(signals.get("receipt"), dict) and signals["receipt"].get("receipt_id") == baseline)
        if Path(relative).name == "latest.json":
            result["retained_receipt_path"] = str(Path(root) / Path(relative).with_name(baseline + ".json"))
    elif baseline:
        result["baseline_receipt_id"] = baseline
        result["baseline_artifact_path"] = str(Path(root) / Path(relative).with_name(baseline + ".json"))
    return result, signals


def coverage_rows(value):
    result = []
    for row in rows(value, 12):
        source = row.get("source")
        checked = row.get("checked_at")
        require(matches(r"[a-z][a-z0-9_-]{0,39}", source) and isinstance(row.get("status"), str))
        result.append({
            "source": source, "status": short(row["status"], 40),
            "checked_at": date_text(stamp(checked)) if checked else "",
            "reference_url": link(row.get("reference_url")), "detail": short(row.get("detail")),
        })
    return result


def discovery_matches(packet, claim_id, reviewed):
    previous = packet.get("prior_claim_id")
    if previous and previous != claim_id:
        return False
    if not reviewed.get("claim_pin_sha256"):
        return previous == claim_id
    pin = packet.get("claim")
    return isinstance(pin, dict) and canonical_sha(pin) == reviewed["claim_pin_sha256"]


def read_collection(value, claim_id, reviewed, now, max_age):
    result, signals = value
    if signals is None:
        return result
    packet = signals.get("packet")
    digest = signals.get("packet_sha256")
    require(isinstance(packet, dict) and packet.get("version") == 1 and matches(HEX, digest)
            and canonical_sha(packet) == digest and discovery_matches(packet, claim_id, reviewed))
    checked = stamp(packet.get("collected_at"))
    coverage = coverage_rows(packet.get("coverage"))
    candidates = rows(packet.get("candidates"), 12)
    return {
        **result,
        "state": receipt_state(checked, now, max_age, coverage, result["owner_status"], not candidates),
        "packet_sha256": digest, "checked_at": date_text(checked), "coverage": coverage,
        "candidate_count": len(candidates), "candidates": [{
            "id": short(row.get("id")), "source": short(row.get("source"), 40),
            "title": short(row.get("title")), "reference_url": link(row.get("url")), "kind": short(row.get("kind"), 40),
            "version": short(row.get("version"), 80), "publication_status": short(row.get("publication_status"), 40),
        } for row in candidates[:PREVIEW]],
    }


def receipt_state(checked, now, max_age, coverage, owner_status, empty):
    require(checked <= now)
    observed = [stamp(row["checked_at"]) for row in coverage if row["checked_at"]]
    require(all(when <= now for when in observed))
    if now - min([checked, *observed]) > max_age:
        return "stale"
    if owner_status == "partial" or not coverage or any(row["status"] not in GOOD_COVERAGE for row in coverage):
        return "incomplete"
    return "empty" if empty else "fresh"


def read_watch(value, claim_id, reviewed, now, max_age):
    result, signals = value
    if signals is None:
        return result
    receipt = signals.get("receipt")
    require(isinstance(receipt, dict) and receipt.get("schema_version") == 1 and receipt.get("claim_id") == claim_id)
    disposition = receipt.get("disposition")
    require(disposition in WATCH_DISPOSITIONS and matches("watch_" + HEX, receipt.get("watch_id"))
            and matches("watch_receipt_" + HEX, receipt.get("receipt_id"))
            and matches(HEX, receipt.get("collection_sha256")) and matches(HEX, receipt.get("source_document_sha256")))
    source_digest = reviewed.get("source_document_sha256")
    require(not source_digest or receipt["source_document_sha256"] == source_digest)
    require(receipt["receipt_id"] == "watch_receipt_" + canonical_sha({key: value for key, value in receipt.items() if key != "receipt_id"}))
    checked = stamp(receipt.get("checked_at"))
    coverage = coverage_rows(receipt.get("coverage"))
    changes = rows(receipt.get("changes"), 12)
    change_count = count(receipt.get("change_count"), len(changes))
    previous = receipt.get("previous_program_id", "")
    previous_receipt = receipt.get("previous_receipt_id", "")
    require((not previous or matches(PROGRAM_ID, previous))
            and (not previous_receipt or matches("watch_receipt_" + HEX, previous_receipt)))
    return {
        **result,
        "state": receipt_state(checked, now, max_age, coverage, result["owner_status"], False),
        "watch_id": receipt["watch_id"], "receipt_id": receipt["receipt_id"],
        "previous_program_id": previous, "previous_receipt_id": previous_receipt,
        "collection_sha256": receipt["collection_sha256"], "checked_at": date_text(checked),
        "disposition": disposition, "coverage": coverage, "change_count": change_count,
        "changes": [{
            "kind": short(row.get("kind")), "id": short(row.get("id")),
            "source": short(row.get("source"), 40), "candidate_id": short(row.get("candidate_id")),
            "reference_url": link(row.get("reference_url")),
        } for row in changes[:PREVIEW]],
    }


def label(value):
    return value.removeprefix("PRIOR_WORK_KIND_").removeprefix("PRIOR_WORK_OUTCOME_").replace("_", " ").lower()


def literal(value):
    return "`" + value.replace("`", "’") + "`" if value else ""


def anchor(title, url):
    return f"[{title}]({url.replace(')', '%29').replace(' ', '%20')})" if url else ""


def line(*parts):
    return " · ".join(part for part in parts if part)


STATE_TEXT = {
    "fresh": "Fresh at report time", "stale": "Stale at report time",
    "incomplete": "Coverage incomplete", "empty": "No evidence rows returned",
    "unavailable": "Owner evidence unavailable", "invalid": "Owner evidence could not be verified",
    "pending": "Selected execution is still running", "not_selected": "No execution selected",
}
DISPOSITION_TEXT = {
    "reviewed_search": "Reviewed search", "prior_work_found": "Direct prior-work match recorded",
    "refresh_required": "Search refresh required", "baseline": "Baseline established",
    "changed": "Changes recorded", "unchanged": "No changes observed", "inconclusive": "Inconclusive watch",
}


def append_rows(out, title, total, values):
    out.extend(["", f"{title} ({total})", ""])
    out.extend(f"- {value}" for value in values)
    if total > len(values):
        out.append(f"- {total - len(values)} more in the owner record.")


def render_report(inputs, signals):
    out = [
        "# Claim search evidence", "",
        f"Claim {literal(inputs['claim_id'])}", "",
        f"Observed {signals['observed_at']} · Freshness window {inputs['max_age_hours']} hours", "",
        "This dated report covers the sources and executions shown. Search coverage alone cannot establish novelty.",
    ]
    reviewed = signals["reviewed"]
    out.extend(["", "## Reviewed search", "", f"**{STATE_TEXT[reviewed['state']]}**"])
    if reviewed.get("disposition"):
        out.extend(["", line(DISPOSITION_TEXT[reviewed["disposition"]], literal(reviewed["subproblem"]),
                             literal(reviewed["source_version"]),
                             anchor("Exact claim source", reviewed["source_locator"])),
                    "", f"Source SHA-256 {literal(reviewed['source_document_sha256'])}"])
        append_rows(out, "Direct matches", reviewed["direct_match_count"], [
            line(literal(label(row["kind"])), literal(row["source"]), row["checked_at"],
                 anchor("Open matched work", row["reference_url"]))
            for row in reviewed["direct_matches"]
        ])
        append_rows(out, "Coverage gaps", reviewed["coverage_gap_count"], [
            line(literal(label(row["reason"])), literal(label(row["kind"])), literal(row["source"]),
                 anchor("Open checked source", row["reference_url"]))
            for row in reviewed["coverage_gaps"]
        ])
        append_rows(out, "Reviewed observations", reviewed["observation_count"], [
            line(literal(label(row["kind"])), literal(label(row["outcome"])), row["checked_at"], literal(row["source"]),
                 anchor("Open observation source", row["reference_url"]), literal(row["attribution"]),
                 f"packet {literal(row['search_packet_sha256'])}" if row["search_packet_sha256"] else "",
                 f"candidate {literal(row['candidate_id'])}" if row["candidate_id"] else "",
                 f"evidence {literal(row['evidence_sha256'])}" if row["evidence_sha256"] else "")
            for row in reviewed["observations"]
        ])

    for key, title, input_key in (("collection", "Discovery collection", "collection_program_id"), ("watch", "Active claim watch", "watch_program_id")):
        data = signals[key]
        out.extend(["", f"## {title}", "", f"**{STATE_TEXT[data['state']]}**"])
        execution = data.get("program_id", inputs[input_key])
        if execution:
            out.extend(["", line(f"Execution {literal(execution)}",
                                 f"program SHA-256 {literal(data['program_digest'])}" if "program_digest" in data else "")])
        if data.get("provenance") == "runtime":
            out.extend(["", "Source read from Program Runtime."])
        relative = inputs.get(key + "_artifact_path")
        if relative:
            artifact = quote(str(Path(inputs["research_home"]) / relative))
            out.extend(["", line(anchor(f"Open research-home {key} artifact", artifact),
                                 f"artifact SHA-256 {literal(data['artifact_sha256'])}" if "artifact_sha256" in data else "")])
        if data.get("attempted_at"):
            out.extend(["", f"Watch attempted {data['attempted_at']}"])
        if data.get("retained_receipt_path"):
            out.extend(["", anchor("Open immutable watch receipt", quote(data["retained_receipt_path"]))])
        if data.get("baseline_artifact_path"):
            out.extend(["", line(anchor("Open previous retained receipt", quote(data["baseline_artifact_path"])),
                                 literal(data["baseline_receipt_id"]))])
        if "checked_at" not in data:
            continue
        out.extend(["", line(f"Checked {data['checked_at']}", DISPOSITION_TEXT.get(data.get("disposition"), ""))])
        for field, name in (("packet_sha256", "Packet SHA-256"), ("watch_id", "Watch"),
                            ("receipt_id", "Receipt"), ("collection_sha256", "Collection SHA-256"),
                            ("previous_program_id", "Previous execution"), ("previous_receipt_id", "Previous receipt")):
            if data.get(field):
                out.extend(["", f"{name} {literal(data[field])}"])
        append_rows(out, "Source coverage", len(data["coverage"]), [
            line(literal(row["source"]), literal(label(row["status"])), row["checked_at"],
                 anchor("Open source", row["reference_url"]), literal(row["detail"])) for row in data["coverage"]
        ])
        if key == "collection":
            append_rows(out, "Candidate leads", data["candidate_count"], [
                line(literal(row["title"] or row["id"]), literal(row["source"]), literal(label(row["publication_status"])),
                     anchor("Open candidate", row["reference_url"]), literal(row["version"])) for row in data["candidates"]
            ])
        else:
            append_rows(out, "Observed changes", data["change_count"], [
                line(literal(label(row["kind"])), literal(row["source"]), literal(row["candidate_id"]),
                     anchor("Open changed source", row["reference_url"])) for row in data["changes"]
            ])
    return "\n".join(out) + "\n"


def main():
    inputs = program.inputs()
    claim_id = inputs["claim_id"]
    collection = inputs.get("collection_program_id", "")
    watch = inputs.get("watch_program_id", "")
    root = inputs.get("research_home", "")
    watch_file = inputs.get("watch_artifact_path", "")
    collection_file = inputs.get("collection_artifact_path", "")
    hours = inputs.get("max_age_hours", 48)
    signal = {"reviewed": {"state": "unavailable"}, "collection": {"state": "not_selected"}, "watch": {"state": "not_selected"}}
    envelope = {"program": "research-desk.claim-search-evidence", "version": "1", "status": "failed",
                "phase": "validate", "inputs": inputs, "signals": signal, "errors": [], "evidence": []}
    if (not matches("claim-" + HEX, claim_id) or not 1 <= hours <= 8760
            or any(value and not matches(PROGRAM_ID, value) for value in (collection, watch))
            or not valid_artifact(root, watch_file, watch) or not valid_artifact(root, collection_file, collection)):
        envelope["errors"].append({"class": "invalid_input", "detail": "Use exact owner IDs, one source per receipt, scoped artifact paths and a freshness window of 1 to 8760 hours.", "where": "validate"})
        return envelope

    envelope["phase"] = "collect"
    now = datetime.now(timezone.utc)
    max_age = timedelta(hours=hours)
    signal["observed_at"] = date_text(now)

    def collect(key, getter):
        try:
            result = getter()
        except (ValueError, KeyError, TypeError):
            signal[key] = {"state": "invalid"}
            error = "invalid_response"
        except OSError:
            signal[key] = {"state": "unavailable"}
            error = "owner_unavailable"
        except Exception as exc:
            signal[key] = {"state": "unavailable"}
            _, error = program.classify(exc)
        else:
            signal[key] = result
            if result["state"] != "unavailable":
                return
            error = "owner_unavailable"
        envelope["errors"].append({"class": error, "detail": "The selected owner evidence could not be read or verified.", "where": "collect:" + key})

    collect("reviewed", lambda: read_review(claim_id, hours))
    if collection:
        collect("collection", lambda: read_collection(read_runtime(collection, DISCOVERY), claim_id, signal["reviewed"], now, max_age))
    if collection_file:
        collect("collection", lambda: read_collection(read_collection_file(root, collection_file), claim_id, signal["reviewed"], now, max_age))
    if watch:
        collect("watch", lambda: read_watch(read_runtime(watch, WATCH), claim_id, signal["reviewed"], now, max_age))
    if watch_file:
        collect("watch", lambda: read_watch(read_watch_file(root, watch_file, claim_id), claim_id, signal["reviewed"], now, max_age))

    if signal["reviewed"].get("source_document_sha256") or any("checked_at" in signal[key] for key in ("collection", "watch")):
        envelope["evidence"].append(claim_id)
    for key, identifiers in (("collection", ("program_id", "packet_sha256")), ("watch", ("program_id", "receipt_id"))):
        if "checked_at" in signal[key]:
            envelope["evidence"].extend(signal[key][name] for name in identifiers)
        if "artifact_sha256" in signal[key]:
            envelope["evidence"].append(signal[key]["artifact_sha256"])
    states = {signal[key]["state"] for key in ("reviewed", "collection", "watch")}
    if states <= {"fresh", "empty", "not_selected"}:
        envelope["status"] = "ok"
    elif envelope["evidence"] or "pending" in states:
        envelope["status"] = "partial"
    elif "invalid" not in states:
        envelope["status"] = "unavailable"
    envelope["phase"] = "report"
    signal["markdown"] = render_report({"claim_id": claim_id, "max_age_hours": hours, "collection_program_id": collection,
                                        "watch_program_id": watch, "research_home": root, "watch_artifact_path": watch_file,
                                        "collection_artifact_path": collection_file}, signal)
    return envelope


def valid_artifact(root, relative, program_id):
    return not relative or (not program_id and Path(root).is_absolute() and len(root) <= 1024 and "\x00" not in root
                            and len(relative) <= 1024
                            and matches(r"(?:[A-Za-z0-9_-][A-Za-z0-9._-]*/)*[A-Za-z0-9_-][A-Za-z0-9._-]*\.json", relative))


print(json.dumps(main(), ensure_ascii=False, allow_nan=False, separators=(",", ":")))
