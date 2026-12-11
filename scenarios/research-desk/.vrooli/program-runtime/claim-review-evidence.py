"""Read only the exact peer-review identities and dispositions a Desk reader needs."""

import json
import re

inputs = program.inputs()
claim_id = inputs["claim_id"]
target_sha = inputs["target_sha256"]
draft_sha = inputs["draft_sha256"]
after = inputs.get("after_review_id", "")
signals = {"reviews": [], "dispositions": [], "next_after_review_id": ""}
envelope = {
    "program": "research-desk.claim-review-evidence",
    "version": "1",
    "status": "failed",
    "phase": "validate",
    "inputs": {"claim_id": claim_id, "target_sha256": target_sha, "draft_sha256": draft_sha, "after_review_id": after},
    "signals": signals,
    "errors": [],
    "evidence": [],
}

KINDS = ("MANUSCRIPT", "FORMAL_PROOF", "EXACT_COMPUTATION", "SIMULATION")
VERDICTS = ("ACCEPTED", "CHANGES_REQUIRED", "INCONCLUSIVE")


def fail(error, detail, status="failed"):
    envelope["status"] = status
    envelope["errors"].append({"class": error, "detail": detail, "where": envelope["phase"]})


def owner_id(value, prefix=""):
    return isinstance(value, str) and re.fullmatch(prefix + r"[a-f0-9]{64}", value) is not None


def disposition(value):
    if not isinstance(value, dict):
        return None
    kind = value.get("evidenceKind", "").removeprefix("PEER_REVIEW_EVIDENCE_KIND_")
    verdict = value.get("verdict", "").removeprefix("PEER_REVIEW_VERDICT_")
    if kind not in KINDS or verdict not in VERDICTS:
        return None
    return {"evidence_kind": kind.lower(), "verdict": verdict.lower()}


def summarize(review):
    review_id = review.get("reviewId")
    detail = review.get("input")
    summary = disposition(detail)
    if (summary is None or not owner_id(review_id, "peer-review-")
            or detail.get("claimId") != claim_id or detail.get("targetSha256") != target_sha
            or detail.get("draftSha256") != draft_sha):
        return None
    findings = detail.get("findings", [])
    if not isinstance(findings, list) or len(findings) > 20:
        return None
    open_count = 0
    for finding in findings:
        resolution = finding.get("resolution") if isinstance(finding, dict) else None
        if resolution == "PEER_REVIEW_FINDING_RESOLUTION_OPEN":
            open_count += 1
        elif resolution != "PEER_REVIEW_FINDING_RESOLUTION_RESOLVED":
            return None
    replay_id = detail.get("replayId", "")
    current = review.get("current", False)
    if (replay_id and not owner_id(replay_id, "replay-")) or type(current) is not bool:
        return None
    summary.update({
        "review_id": review_id, "current": current, "open_findings": open_count,
        "resolved_findings": len(findings) - open_count, "replay_id": replay_id,
    })
    return summary


def run():
    if (not owner_id(claim_id, "claim-") or not owner_id(target_sha) or not owner_id(draft_sha)
            or (after and not owner_id(after, "peer-review-"))):
        return fail("invalid_input", "Use an immutable claim ID, both exact digests, and an owner cursor if needed.")
    envelope["phase"] = "collect"
    args = {"claim_id": claim_id, "target_sha256": target_sha, "draft_sha256": draft_sha, "rows": "reviews"}
    if after:
        args["after"] = after
    response = math_research.claim.peer_reviews(**args).raw()
    claim = response.get("claim") if isinstance(response, dict) else None
    if not isinstance(claim, dict) or claim.get("claimId") != claim_id:
        return fail("invalid_response", "Math Research did not confirm the exact claim.")
    rows = response.get("reviews", [])
    dispositions = response.get("dispositions", [])
    next_after = response.get("nextAfterReviewId", "")
    if (not isinstance(rows, list) or len(rows) > 20 or not isinstance(dispositions, list)
            or len(dispositions) > len(KINDS) or (next_after and not owner_id(next_after, "peer-review-"))):
        return fail("invalid_response", "Math Research did not return one bounded owner page.")
    summaries = [summarize(row) if isinstance(row, dict) else None for row in rows]
    statuses = [disposition(value) for value in dispositions]
    if any(value is None for value in summaries + statuses):
        return fail("invalid_response", "An owner receipt did not match the exact evidence selection.")
    signals.update({"reviews": summaries, "dispositions": statuses, "next_after_review_id": next_after})
    refs = [claim_id]
    for review in summaries:
        refs.append(review["review_id"])
        if review["replay_id"]:
            refs.append(review["replay_id"])
    envelope["evidence"] = list(dict.fromkeys(refs))
    envelope["status"] = "partial" if next_after else "ok"
    envelope["phase"] = "report"
    return None


try:
    run()
except Exception as exc:
    status, error = program.classify(exc)
    fail(error, "Math Research could not provide the exact peer-review evidence.", status)
print(json.dumps(envelope, sort_keys=True, separators=(",", ":")))
