"""Record a reviewer's exact-claim comparisons and the observed search limits."""

from datetime import datetime, timezone
import hashlib
import json
import re
from urllib.parse import urlsplit


SOURCE_KINDS = {
    "palomar": "PUBLISHED_RESULTS", "github": "ACTIVE_WORK", "web": "ACTIVE_WORK",
    "arxiv": "PUBLISHED_RESULTS", "openalex": "PUBLISHED_RESULTS", "delphi": "PUBLISHED_RESULTS",
}
PIN_FIELDS = {
    "catalogSnapshotId", "catalogReferenceUrl", "sourceLocator", "sourceVersion", "sourceDocumentSha256",
    "subproblem", "statement", "scope", "outOfScope",
}
ATTRIBUTIONS = {"external", "own_submission", "unknown"}
CANDIDATE_OUTCOMES = {
    "direct_match": "DIRECT_MATCH", "related": "RELATED", "unrelated": "NO_MATCH_IN_SEARCH",
    "own_submission": "RELATED", "unresolved": "INCOMPLETE",
}
MAX_OBSERVATIONS = 20


def digest(value):
    encoded = json.dumps(value, sort_keys=True, ensure_ascii=False, allow_nan=False, separators=(",", ":"))
    return hashlib.sha256(encoded.encode("utf-8")).hexdigest()


def is_digest(value):
    return isinstance(value, str) and bool(re.fullmatch(r"[a-f0-9]{64}", value))


def public_url(value):
    if (not isinstance(value, str) or len(value.encode("utf-8")) > 1024
            or re.search(r"[\s\\\x00-\x1f\x7f]", value)):
        return False
    parsed = urlsplit(value)
    return parsed.scheme in ("https", "http") and bool(parsed.hostname) and parsed.username is None


def stamp(value):
    parsed = datetime.fromisoformat(value.replace("Z", "+00:00"))
    if parsed.utcoffset() is None:
        raise ValueError("Provide explicit time zones for search and review timestamps.")
    return parsed.astimezone(timezone.utc)


def iso(value):
    return value.isoformat().replace("+00:00", "Z")


def valid_text(value, size):
    return (isinstance(value, str) and bool(value.strip()) and "\x00" not in value
            and len(value.encode("utf-8")) <= size)


def observation(source, kind, outcome, url, checked_at, notes, packet_sha, **evidence):
    return {
        "source": source, "kind": "PRIOR_WORK_KIND_" + kind, "outcome": "PRIOR_WORK_OUTCOME_" + outcome,
        "referenceUrl": url, "checkedAt": iso(checked_at), "notes": notes,
        "searchPacketSha256": packet_sha, **evidence,
    }


def validate_review(inputs):
    packet = inputs["packet"]
    packet_sha = inputs["packet_sha256"]
    if not isinstance(packet, dict) or packet.get("version") != 1 or not is_digest(packet_sha) or digest(packet) != packet_sha:
        raise ValueError("The supplied priority packet must match its discovery SHA-256 and schema version.")
    claim = packet["claim"]
    if (not isinstance(claim, dict) or set(claim) != PIN_FIELDS
            or not all(valid_text(value, 4096) for value in claim.values())
            or not is_digest(claim["sourceDocumentSha256"])
            or not public_url(claim["sourceLocator"]) or not public_url(claim["catalogReferenceUrl"])
            or packet["claim_pin_sha256"] != digest(claim)):
        raise ValueError("The packet does not pin an exact source, subproblem, and scope.")
    if packet["catalog"]["snapshot_id"] != claim["catalogSnapshotId"]:
        raise ValueError("The packet catalogs a different source.")
    collected = stamp(packet["collected_at"])
    reviewed = stamp(inputs["reviewed_at"])
    if not collected <= reviewed <= datetime.now(timezone.utc):
        raise ValueError("Review timestamp must follow the search and must not be in the future.")
    reviewer, primary = inputs["reviewer"], inputs["primary_reference_notes"]
    if not valid_text(reviewer, 256) or not valid_text(primary, 2000):
        raise ValueError("Supply a reviewer identity and a comparison against the pinned primary document.")
    return packet, packet_sha, claim, reviewer, primary, reviewed, collected


def review_candidates(candidates, comparisons, packet_sha, reviewed, collected):
    if not isinstance(candidates, list) or len(candidates) > 12 or not isinstance(comparisons, dict):
        raise ValueError("Supply one explicit comparison for each of at most twelve candidates.")
    raw_ids = [row["id"] for row in candidates]
    if set(comparisons) != set(raw_ids) or len(set(raw_ids)) != len(raw_ids):
        raise ValueError("The comparison IDs must match every unique candidate in the packet.")
    observations = []
    assessments = {}
    attributions_by_url = {}
    for candidate in candidates:
        source, candidate_id, url = candidate["source"], candidate["id"], candidate["url"]
        if (source not in SOURCE_KINDS or not public_url(url) or candidate_id != digest([source, url])
                or stamp(candidate["retrieved_at"]) > collected):
            raise ValueError("Invalid source, locator, identity or retrieval time on a candidate.")
        comparison = comparisons[candidate_id]
        outcome, notes = comparison["outcome"], comparison["notes"]
        attribution = comparison["attribution"]
        if outcome not in CANDIDATE_OUTCOMES or attribution not in ATTRIBUTIONS or not valid_text(notes, 1600):
            raise ValueError("Every candidate needs an explicit comparison, rationale and attribution.")
        if ((outcome == "direct_match" and attribution != "external")
                or (outcome == "own_submission" and attribution != "own_submission")
                or (attribution == "own_submission" and outcome not in ("own_submission", "unresolved"))):
            raise ValueError("An own submission cannot be recorded as an independent prior result.")
        if attribution != "unknown":
            prior = attributions_by_url.setdefault(url, attribution)
            if prior != attribution:
                raise ValueError("Provider records for the same source URL have conflicting attribution.")
        evidence_url = comparison.get("evidence_url", url)
        evidence_sha = comparison.get("evidence_sha256", "")
        if not public_url(evidence_url) or (evidence_sha and not is_digest(evidence_sha)):
            raise ValueError("Supply an absolute evidence URL and its lowercase SHA-256 when pinned.")
        if outcome == "direct_match" and not (is_digest(evidence_sha) and comparison.get("evidence_url")):
            raise ValueError("A direct match requires a pinned evidence locator and SHA-256 of the reviewed bytes.")
        if "method_comparison" in comparison:
            methods = comparison["method_comparison"]
            if (outcome not in ("direct_match", "related") or attribution != "external"
                    or not comparison.get("evidence_url") or not is_digest(evidence_sha) or not valid_text(methods, 1200)):
                raise ValueError("A method comparison requires related or directly matching external work and a pinned proof locator and SHA-256.")
            notes += "\n\nProof method comparison\n" + methods
        evidence = {"candidateId": candidate_id, "attribution": attribution}
        if evidence_sha:
            evidence["evidenceSha256"] = evidence_sha
        kind = SOURCE_KINDS[source]
        if candidate.get("kind") in ("pull_request", "issue", "commit", "repository_file", "submission"):
            kind = "ACTIVE_WORK"
        observations.append(observation(
            source, kind, CANDIDATE_OUTCOMES[outcome], evidence_url, reviewed, notes, packet_sha, **evidence,
        ))
        if candidate.get("kind") != "public_citation":
            assessments.setdefault(source, []).append(outcome)
    return observations, assessments


def review_coverage(coverage, assessments, packet_sha, collected):
    if not isinstance(coverage, list) or len(coverage) != len(SOURCE_KINDS):
        raise ValueError("The packet must retain every planned provider, including unavailable sources.")
    if {row["source"] for row in coverage} != set(SOURCE_KINDS):
        raise ValueError("The packet must identify each planned provider exactly once.")
    observations = []
    for row in coverage:
        source, ref, status = row["source"], row["reference_url"], row["status"]
        checked = stamp(row["checked_at"])
        if not public_url(ref) or checked > collected or status not in ("ok", "empty", "partial", "unavailable"):
            raise ValueError("Invalid search coverage locator, status or timestamp.")
        outcomes = assessments.get(source, [])
        if status == "empty" and outcomes:
            raise ValueError("An empty source cannot contain candidates.")
        incomplete = status in ("partial", "unavailable")
        notes = json.dumps({
            "status": status, "queries": row["queries"], "detail": row["detail"],
            "candidate_review_outcomes": outcomes,
        }, ensure_ascii=False, separators=(",", ":"))
        # The packet retains every query and detail. Store a bounded readable
        # coverage summary on the claim when the provider report is large.
        if len(notes.encode("utf-8")) > 3000:
            notes = f"Search status {status}. Full query results are in packet {packet_sha}. Reviewed candidates: {outcomes}."
        outcome = "INCOMPLETE" if incomplete else "NO_MATCH_IN_SEARCH"
        if not incomplete and ("related" in outcomes or "direct_match" in outcomes):
            outcome = "RELATED"
        observations.append(observation(source, SOURCE_KINDS[source], outcome, ref, checked, notes, packet_sha))
    return observations


def previous_matches(packet, claim, observations):
    prior_id = packet.get("prior_claim_id", "")
    if not prior_id:
        return []
    if not re.fullmatch(r"claim-[a-f0-9]{64}", prior_id):
        raise ValueError("The packet's previous claim identity is invalid.")
    prior = math_research.claim.get(claim_id=prior_id).raw()["claim"]
    original = prior["input"]
    if prior["claimId"] != prior_id or any(original[key] != value for key, value in claim.items()):
        raise ValueError("The previous immutable claim has different exact pins.")
    current = {(item["referenceUrl"], item.get("evidenceSha256")) for item in observations
               if item["outcome"] == "PRIOR_WORK_OUTCOME_DIRECT_MATCH"}
    return [item for item in original["priorWork"]
            if item["outcome"] == "PRIOR_WORK_OUTCOME_DIRECT_MATCH"
            and (item["referenceUrl"], item.get("evidenceSha256")) not in current]


def main():
    inputs = program.inputs()
    envelope = {
        "program": "math-research.priority-review", "version": "1", "phase": "validate", "status": "failed",
        "signals": {"claim_id": "", "packet_sha256": "", "observation_count": 0},
        "errors": [], "evidence": [],
    }
    try:
        packet, packet_sha, claim, reviewer, primary, reviewed, collected = validate_review(inputs)
        comparisons, outcomes = review_candidates(
            packet["candidates"], inputs["comparisons"], packet_sha, reviewed, collected,
        )
        coverage = review_coverage(packet["coverage"], outcomes, packet_sha, collected)
        observations = coverage + comparisons + [observation(
            "primary_reference", "PRIMARY_REFERENCE", "RELATED", claim["sourceLocator"], reviewed,
            primary, packet_sha, evidenceSha256=claim["sourceDocumentSha256"],
        )]
        envelope["phase"] = "collect"
        observations.extend(previous_matches(packet, claim, observations))
        if len(observations) > MAX_OBSERVATIONS:
            raise ValueError("Review exceeds the 20-observation claim bound while preserving earlier direct matches.")
    except (AttributeError, KeyError, TypeError, ValueError) as exc:
        envelope["errors"].append({"class": "invalid_input", "detail": str(exc)[:220]})
        return envelope
    except Exception as exc:
        envelope["status"], error = program.classify(exc)
        envelope["errors"].append({"class": error, "detail": str(exc)[:220]})
        return envelope

    envelope["phase"] = "act"
    record = {**claim, "reviewer": reviewer, "priorWork": observations}
    try:
        response = math_research.claim.record(input=record).raw()
    except Exception as exc:
        envelope["status"], error = program.classify(exc)
        envelope["errors"].append({"class": error, "detail": str(exc)[:220]})
        return envelope
    try:
        saved = response["claim"]
        saved_id, data = saved["claimId"], saved["input"]
        if (not re.fullmatch(r"claim-[a-f0-9]{64}", saved_id)
                or any(data[key] != value for key, value in claim.items())
                or data["reviewer"] != reviewer or len(data["priorWork"]) != len(observations)
                or any(saved_row != {**row, "checkedAt": saved_row["checkedAt"]}
                       or stamp(saved_row["checkedAt"]) != stamp(row["checkedAt"])
                       for saved_row, row in zip(data["priorWork"], observations))):
            raise ValueError("Math Research returned different pins or reviewed prior-work observations.")
    except (KeyError, TypeError, ValueError, AttributeError) as exc:
        envelope["errors"].append({"class": "invalid_response", "detail": str(exc)[:220]})
        return envelope
    envelope.update(phase="report", status="ok")
    envelope["signals"] = {"claim_id": saved_id, "packet_sha256": packet_sha, "observation_count": len(observations)}
    envelope["evidence"] = [saved_id, packet_sha]
    return envelope


print(json.dumps(main(), ensure_ascii=False))
