"""Assess the recorded prior-work search before funding or sharing an exact claim."""

from datetime import datetime, timedelta, timezone
import hashlib
import json


SEARCH_KINDS = {"PRIOR_WORK_KIND_ACTIVE_WORK", "PRIOR_WORK_KIND_PUBLISHED_RESULTS"}
SEARCH_SOURCES = {"palomar", "github", "web", "arxiv", "openalex", "delphi"}
PRIMARY_REFERENCE = "PRIOR_WORK_KIND_PRIMARY_REFERENCE"
CLAIM_FIELDS = (
    "catalogSnapshotId", "catalogReferenceUrl", "sourceLocator", "sourceVersion",
    "sourceDocumentSha256", "subproblem", "statement", "scope", "outOfScope",
)
DIRECT_MATCH = "PRIOR_WORK_OUTCOME_DIRECT_MATCH"
COMPLETED_OUTCOMES = {
    "PRIOR_WORK_OUTCOME_NO_MATCH_IN_SEARCH",
    "PRIOR_WORK_OUTCOME_RELATED",
}
PREVIEW_LIMIT = 3


def reference_preview(observation):
    reference = observation["referenceUrl"]
    return reference if len(reference.encode("utf-8")) <= 1024 else ""


def checked_time(observation):
    stamp = datetime.fromisoformat(observation["checkedAt"].replace("Z", "+00:00"))
    if stamp.utcoffset() is None:
        raise ValueError("a prior-work observation has no time zone")
    return stamp


def assess(observations, max_age, now):
    direct_matches = []
    gaps = []
    recorded_kinds = set()
    recorded_sources = set()
    provider_review = any(row.get("searchPacketSha256") for row in observations)
    for observation in observations:
        kind = observation["kind"]
        if kind not in SEARCH_KINDS and not (provider_review and kind == PRIMARY_REFERENCE):
            continue
        source = observation.get("source", "")
        candidate = observation.get("candidateId", "")
        recorded_kinds.add(kind)
        if source and not candidate:
            recorded_sources.add(source)
        reference = reference_preview(observation)
        facts = {"kind": kind, "reference_url": reference}
        if source:
            facts["source"] = source
        outcome = observation["outcome"]
        checked_at = checked_time(observation)
        if checked_at > now:
            gaps.append({"reason": "future_timestamp", **facts})
            continue
        if outcome == DIRECT_MATCH:
            direct_matches.append({
                **facts, "checked_at": observation["checkedAt"],
            })
            continue
        # Provider rows carry search age and completeness for a packet.
        # Candidate reviews remain visible separately below.
        if provider_review and candidate:
            if outcome not in COMPLETED_OUTCOMES:
                gaps.append({"reason": "incomplete_search", **facts})
            continue
        if outcome not in COMPLETED_OUTCOMES:
            gaps.append({"reason": "incomplete_search", **facts})
        if kind != PRIMARY_REFERENCE and now - checked_at > max_age:
            gaps.append({"reason": "stale_search", **facts})
    for kind in sorted(SEARCH_KINDS - recorded_kinds):
        gaps.append({"reason": "missing_search", "kind": kind})
    if provider_review:
        for source in sorted((SEARCH_SOURCES | {"primary_reference"}) - recorded_sources):
            gaps.append({"reason": "missing_search", "source": source})

    if direct_matches:
        return "prior_work_found", direct_matches, gaps
    if gaps:
        return "refresh_required", direct_matches, gaps
    return "reviewed_search", direct_matches, gaps


def reviewed_observations(observations):
    return [{
        "kind": row["kind"], "outcome": row["outcome"], "reference_url": reference_preview(row),
        "checked_at": row["checkedAt"], "source": row.get("source", ""),
        "search_packet_sha256": row.get("searchPacketSha256", ""),
        "candidate_id": row.get("candidateId", ""), "evidence_sha256": row.get("evidenceSha256", ""),
        "attribution": row.get("attribution", ""),
    } for row in observations[:20]]


def claim_pin_hash(data):
    pin = {key: data[key] for key in CLAIM_FIELDS}
    encoded = json.dumps(pin, sort_keys=True, ensure_ascii=False, allow_nan=False, separators=(",", ":"))
    return hashlib.sha256(encoded.encode("utf-8")).hexdigest()


def main():
    inputs = program.inputs()
    claim_id = inputs["claim_id"].strip()
    hours = inputs["max_age_hours"]
    envelope = {
        "program": "math-research.priority-preflight",
        "version": "1",
        "status": "failed",
        "phase": "validate",
        "inputs": inputs,
        "signals": {
            "claim_id": claim_id,
            "subproblem": "",
            "source_locator": "",
            "source_version": "",
            "claim_pin_sha256": "",
            "source_document_sha256": "",
            "disposition": "",
            "direct_matches": [],
            "direct_match_count": 0,
            "coverage_gaps": [],
            "coverage_gap_count": 0,
            "coverage_gap_reasons": [],
            "reviewed_observations": [],
            "reviewed_observation_count": 0,
        },
        "errors": [],
        "evidence": [],
    }
    if not claim_id or not 1 <= hours <= 8760:
        envelope["errors"] = [{"class": "invalid_input", "detail": "Provide a claim ID and max_age_hours from 1 to 8760."}]
        return envelope
    envelope["phase"] = "collect"
    try:
        response = math_research.claim.get(claim_id=claim_id).raw()
    except Exception as exc:
        envelope["status"], error_class = program.classify(exc)
        envelope["errors"] = [{"class": error_class, "detail": str(exc)}]
        return envelope

    try:
        claim = response["claim"]
        if claim["claimId"] != claim_id:
            raise ValueError("the read returned a different claim")
        data = claim["input"]
        digest = data["sourceDocumentSha256"]
        subproblem = data["subproblem"]
        pin_sha = claim_pin_hash(data)
        observations = data["priorWork"]
        projection = reviewed_observations(observations)
        disposition, matches, gaps = assess(
            observations, timedelta(hours=hours), datetime.now(timezone.utc),
        )
    except (KeyError, TypeError, ValueError, AttributeError) as exc:
        envelope["errors"] = [{"class": "invalid_response", "detail": f"Invalid reviewed claim: {exc}"}]
        return envelope
    envelope["status"] = "partial" if disposition == "refresh_required" else "ok"
    envelope["phase"] = "report"
    envelope["signals"].update(
        subproblem=subproblem,
        source_locator=data.get("sourceLocator", ""),
        source_version=data.get("sourceVersion", ""),
        claim_pin_sha256=pin_sha,
        source_document_sha256=digest,
        disposition=disposition,
        direct_matches=matches[:PREVIEW_LIMIT],
        direct_match_count=len(matches),
        coverage_gaps=gaps[:PREVIEW_LIMIT],
        coverage_gap_count=len(gaps),
        coverage_gap_reasons=sorted({gap["reason"] for gap in gaps}),
        reviewed_observations=projection,
        reviewed_observation_count=len(observations),
    )
    envelope["evidence"] = [claim_id]
    return envelope


print(json.dumps(main(), ensure_ascii=False))
