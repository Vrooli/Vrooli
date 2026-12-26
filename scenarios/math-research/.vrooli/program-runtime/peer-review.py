"""Bounded author, independent review, and revision through the research owners."""

import hashlib
import json
import re

inputs = program.inputs()
claim_id = inputs["claim_id"]
cycle_id = inputs["cycle_id"]
kind = inputs.get("evidence_kind", "manuscript")
replay_id = inputs.get("replay_id", "")
draft = inputs.get("draft", "")
package_sources = inputs.get("package_sources", {})
target = inputs.get("target", "")
author = inputs.get("author", "")
after_replay = inputs.get("after_replay_id", "")
revise = inputs.get("revise", False)
wait_seconds = inputs.get("wait_seconds", 180)

signals = {"target_sha256": "", "replay_id": "", "drafts": [], "executions": []}
envelope = {
    "program": "math-research.peer-review",
    "version": "1",
    "status": "failed",
    "phase": "validate",
    "inputs": {"claim_id": claim_id, "cycle_id": cycle_id, "evidence_kind": kind, "revise": revise},
    "signals": signals,
    "errors": [],
    "evidence": [],
}

KINDS = ("manuscript", "formal_proof", "exact_computation", "simulation")
FINDING_KINDS = ("prior_work", "coverage", "correctness", "reproducibility", "exposition")
VERDICTS = ("accepted", "changes_required", "inconclusive")
PUBLICATION_CHECKS = {
    "methodAttribution": ("Method attribution", "prior_work"),
    "noveltyScope": ("Novelty scope", "prior_work"),
    "centralReplay": ("Central replay coverage", "coverage"),
    "replayPortability": ("Replay portability", "reproducibility"),
}
CHECK_STATUSES = ("supported", "defect", "insufficient")
PENDING = ("pending", "running", "waiting", "cancelling")
TERMINAL_FAILURE = ("blocked", "abstained", "budget_exhausted", "failed", "cancelled")
WORKFLOW_INPUT_LIMIT = 64 * 1024
GO_JSON_ESCAPES = str.maketrans({char: "\\u%04x" % ord(char) for char in "<>&\u2028\u2029"})


def fail(error, detail, status="failed"):
    envelope["status"] = status
    envelope["errors"].append({"class": error, "detail": detail, "where": envelope["phase"]})


def valid_text(value, limit):
    return isinstance(value, str) and bool(value.strip()) and "\x00" not in value and len(value.encode("utf-8")) <= limit


def owner_id(value, prefix):
    return isinstance(value, str) and re.fullmatch(prefix + r"-[a-f0-9]{64}", value) is not None


def digest(value):
    return hashlib.sha256(value.encode("utf-8")).hexdigest()


def canonical(value):
    return json.dumps(value, sort_keys=True, ensure_ascii=False, allow_nan=False, separators=(",", ":"))


def canonical_manifest(source):
    try:
        decoded = json.loads(source)
        if isinstance(decoded, dict) and json.dumps(decoded, indent=2, sort_keys=True, ensure_ascii=False, allow_nan=False) + "\n" == source:
            return decoded
    except (ValueError, RecursionError):
        return None
    return None


def digest_map(fields):
    return isinstance(fields, dict) and all(
        isinstance(value, str) and re.fullmatch(r"[a-f0-9]{64}", value) for value in fields.values()
    )


def publication_inventory(document):
    inventory = canonical_manifest(document)
    if inventory is not None and set(inventory) == {"entry_point", "manuscript", "publication", "claim_artifacts"}:
        return inventory
    return None


def check_package_sources(inventory):
    if (not inventory or not digest_map(inventory["manuscript"]) or not inventory["manuscript"]
            or not isinstance(inventory["entry_point"], str) or inventory["entry_point"] not in inventory["manuscript"]
            or not isinstance(inventory["publication"], dict) or not digest_map(inventory["claim_artifacts"])):
        return False
    manuscript = {"manuscript/" + key: value for key, value in inventory["manuscript"].items()}
    target_inventory = canonical_manifest(target)
    optional = dict(inventory["claim_artifacts"])
    if target_inventory is not None:
        if not digest_map(target_inventory):
            return False
        for path, sha in target_inventory.items():
            if path in optional and optional[path] != sha:
                return False
            optional[path] = sha
    if any(path in optional and optional[path] != sha for path, sha in manuscript.items()):
        return False
    acceptable = {**optional, **manuscript}
    if not manuscript.keys() <= package_sources.keys() or not package_sources.keys() <= acceptable.keys():
        return False
    size = 0
    for name, source in package_sources.items():
        if not isinstance(source, str) or "\x00" in source or digest(source) != acceptable[name]:
            return False
        size += len(source.encode("utf-8"))
        if size > 64000:
            return False
    return True


def replay_pins_target(artifacts, target_sha):
    hashes = {artifact.get("sha256") for artifact in artifacts if artifact.get("role") == "REPLAY_ARTIFACT_ROLE_INPUT"}
    if target_sha in hashes:
        return True
    if package_sources:
        inventory = canonical_manifest(target)
        return bool(inventory and digest_map(inventory) and set(inventory.values()) <= hashes)
    return False


def collect_execution(stage, workflow, payload):
    envelope["phase"] = "delegate"
    key = digest(claim_id + "/" + cycle_id)
    # Agent Manager validates the Go-encoded input with its structured-result
    # byte limit. Go additionally escapes HTML characters and line separators.
    if len(canonical(payload).translate(GO_JSON_ESCAPES).encode("utf-8")) > WORKFLOW_INPUT_LIMIT:
        fail("invalid_input", "The exact research inputs exceed the workflow input budget.")
        return None
    handle = agent.start(
        owner="math-research", workflow_key="math-research/" + workflow, input=payload,
        idempotency_key="math-research/peer-review/" + key + "/" + stage, recoverable=True,
    )
    started = handle.head(1)
    execution_id = started[0].get("execution_id") if started else None
    if not isinstance(execution_id, str) or not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]{0,127}", execution_id):
        fail("invalid_response", "Agent Manager did not return an execution identity.")
        return None
    if execution_id in envelope["evidence"]:
        fail("invalid_response", "Agent Manager reused an execution identity across research stages.")
        return None
    signal = {"stage": stage, "id": execution_id, "status": "unknown"}
    signals["executions"].append(signal)
    envelope["evidence"].append(execution_id)

    envelope["phase"] = "collect"
    rows = agent.collect(handle, wait_seconds=wait_seconds).head(1)
    if not rows or rows[0].get("execution_id") != execution_id:
        fail("invalid_response", "Agent Manager did not return the requested execution.")
        return None
    row = rows[0]
    status = str(row.get("status", "")).lower().removeprefix("workflow_execution_status_")
    if status in PENDING:
        signal["status"] = status
        envelope["status"] = "partial"
        return None
    if status in TERMINAL_FAILURE:
        signal["status"] = status
        fail("workflow_failed", "Agent Manager execution ended with status " + status + ".")
        return None
    if status != "succeeded":
        fail("invalid_response", "Agent Manager returned an unknown execution status.")
        return None
    signal["status"] = status
    evidence = row.get("evidence")
    result = evidence.get("result") if isinstance(evidence, dict) else None
    if not isinstance(result, dict):
        fail("invalid_response", "The execution did not return a structured result.")
        return None
    return execution_id, result


def write_draft(stage, basis, prior_draft="", changes=None):
    execution = collect_execution(stage, "research-author", {
        "basis": basis, "draft": prior_draft, "findings": changes or [],
    })
    if execution is None:
        return None
    execution_id, result = execution
    document = result.get("draft")
    if not valid_text(document, 16000) or publication_inventory(document) is not None:
        fail("invalid_response", "The author did not return a usable bounded draft.")
        return None
    if document == prior_draft:
        fail("unchanged_draft", "The author returned the same exact draft.", "partial")
        return None
    return document, "agent-manager/" + execution_id


def read_findings(result, challenges):
    findings = result.get("findings")
    resolutions = result.get("priorResolutions")
    if not isinstance(findings, list) or len(findings) > 6 or not isinstance(resolutions, list) or len(resolutions) != len(challenges):
        return None
    recorded = []
    for finding in findings:
        if not isinstance(finding, dict) or finding.get("kind") not in FINDING_KINDS or not valid_text(finding.get("description"), 1024):
            return None
        recorded.append({
            "kind": "PEER_REVIEW_FINDING_KIND_" + finding["kind"].upper(),
            "description": finding["description"],
            "resolution": "PEER_REVIEW_FINDING_RESOLUTION_OPEN",
        })
    seen = set()
    for item in resolutions:
        if not isinstance(item, dict):
            return None
        index = item.get("index")
        resolved = item.get("resolved")
        detail = item.get("detail")
        if type(index) is not int or not 0 <= index < len(challenges) or index in seen or type(resolved) is not bool or not valid_text(detail, 1024):
            return None
        seen.add(index)
        carried = dict(challenges[index])
        carried["resolution"] = "PEER_REVIEW_FINDING_RESOLUTION_RESOLVED" if resolved else "PEER_REVIEW_FINDING_RESOLUTION_OPEN"
        carried["resolutionNotes"] = detail
        recorded.append(carried)
    return recorded


def replay_sources(inventory, target):
    local = canonical_manifest(target)
    if local is None:
        return {"proof/Proof.lean"}
    supporting = inventory["publication"].get("replay_inputs")
    if not isinstance(supporting, list) or not all(isinstance(path, str) for path in supporting):
        return set()
    entry_points = local.keys() - set(supporting)
    return entry_points if len(entry_points) == 1 else set()


def assessed_limits(result, basis, inventory, verdict, open_findings, limits):
    checks = result.get("publicationChecks", {})
    if inventory is None:
        return limits if checks == {} else None
    expected = list(PUBLICATION_CHECKS) if kind != "manuscript" else list(PUBLICATION_CHECKS)[:2]
    if not isinstance(checks, dict) or set(checks) != set(expected):
        return None

    sources = basis["packageSources"]
    manuscript = {path for path in sources if path.startswith("manuscript/")}
    checker_sources = replay_sources(inventory, basis["target"]) if kind != "manuscript" else set()
    finding_kinds = {item["kind"] for item in open_findings}
    has_insufficient = False
    rows = [limits, "", "Publication assessment"]
    for key in expected:
        check = checks[key]
        if not isinstance(check, dict) or set(check) != {"status", "detail", "paths"}:
            return None
        status, detail, paths = check["status"], check["detail"], check["paths"]
        if (status not in CHECK_STATUSES or not valid_text(detail, 400) or not isinstance(paths, list)
                or len(paths) > 4 or not all(isinstance(path, str) and path in sources for path in paths)
                or len(set(paths)) != len(paths)):
            return None
        label, finding_kind = PUBLICATION_CHECKS[key]
        if status == "defect" and (verdict != "changes_required" or
                                    "PEER_REVIEW_FINDING_KIND_" + finding_kind.upper() not in finding_kinds):
            return None
        has_insufficient = has_insufficient or status == "insufficient"
        if status == "supported":
            if key != "replayPortability" and not manuscript.intersection(paths):
                return None
            if key in ("centralReplay", "replayPortability") and not checker_sources.intersection(paths):
                return None
        evidence = json.dumps(paths)
        rows.append(f"- {label} ({status}) {evidence} — {' '.join(detail.split())}")

    if (verdict == "accepted" and has_insufficient) or (verdict == "inconclusive" and not has_insufficient):
        return None
    recorded = "\n".join(rows)
    return recorded if valid_text(recorded, 4096) else None


def review_draft(stage, basis, document, attribution, challenges=None):
    prior = challenges or []
    draft_sha = digest(document)
    summary = {"sha256": draft_sha, "author": attribution, "review_id": "", "verdict": ""}
    signals["drafts"].append(summary)
    # The fresh reviewer sees only the exact draft and the issues to verify.
    # It receives no previous verdict or author's revision explanation.
    execution = collect_execution(stage, "research-reviewer", {
        "basis": basis, "draft": document,
        "findings": [{"kind": item["kind"], "description": item["description"]} for item in prior],
    })
    if execution is None:
        return None
    execution_id, result = execution
    reviewer = "agent-manager/" + execution_id
    if reviewer.casefold() == attribution.casefold():
        fail("invalid_response", "Author and reviewer attribution coincide.")
        return None
    verdict = result.get("verdict")
    scope = result.get("reviewedScope")
    limits = result.get("coverageLimits")
    findings = read_findings(result, prior)
    if verdict not in VERDICTS or findings is None or not valid_text(scope, 2048) or not valid_text(limits, 2048):
        fail("invalid_response", "The review is missing a valid verdict, scope, coverage limit, or finding disposition.")
        return None
    open_findings = [item for item in findings if item["resolution"] == "PEER_REVIEW_FINDING_RESOLUTION_OPEN"]
    if (verdict == "accepted" and open_findings) or (verdict == "changes_required" and not open_findings):
        fail("invalid_response", "The verdict disagrees with the recorded open findings.")
        return None
    limits = assessed_limits(result, basis, publication_inventory(document), verdict, open_findings, limits)
    if limits is None:
        fail("invalid_response", "The review lacks consistent publication assessments anchored to the supplied sources.")
        return None
    if verdict == "accepted" and kind != "manuscript" and basis["replay"]["outcome"] != "RESEARCH_REPLAY_OUTCOME_PASSED":
        fail("replay_precondition", "An accepted review for this evidence kind requires a passed replay.")
        return None

    envelope["phase"] = "act"
    observation = {
        "claimId": claim_id, "targetSha256": signals["target_sha256"], "draftSha256": draft_sha,
        "author": attribution, "reviewer": reviewer,
        "evidenceKind": "PEER_REVIEW_EVIDENCE_KIND_" + kind.upper(),
        "reviewedScope": scope, "coverageLimits": limits,
        "verdict": "PEER_REVIEW_VERDICT_" + verdict.upper(), "findings": findings,
    }
    if replay_id:
        observation["replayId"] = replay_id
    response = math_research.claim.record_peer_review(input=observation).raw()
    review = response.get("review") if isinstance(response, dict) else None
    recorded = review.get("input") if isinstance(review, dict) else None
    if (not isinstance(recorded, dict) or not owner_id(review.get("reviewId"), "peer-review")
            or any(recorded.get(field) != observation[field] for field in (
                "claimId", "targetSha256", "draftSha256", "author", "reviewer", "verdict", "evidenceKind",
                "reviewedScope", "coverageLimits"))
            or recorded.get("replayId", "") != replay_id):
        fail("invalid_response", "Math Research did not confirm the requested peer review.")
        return None
    summary.update({"review_id": review["reviewId"], "verdict": verdict})
    envelope["evidence"].append(review["reviewId"])
    envelope["status"] = "ok" if verdict == "accepted" else "partial"
    envelope["phase"] = "report"
    return verdict, open_findings


def load_basis():
    envelope["phase"] = "collect"
    args = {"claim_id": claim_id}
    if after_replay:
        args["after"] = after_replay
    response = math_research.claim.get(**args).raw()
    claim = response.get("claim") if isinstance(response, dict) else None
    pinned = claim.get("input") if isinstance(claim, dict) else None
    if not isinstance(pinned, dict) or claim.get("claimId") != claim_id or not valid_text(pinned.get("statement"), 4096):
        fail("invalid_response", "Math Research did not confirm the exact reviewed claim.")
        return None
    envelope["evidence"].append(claim_id)
    exact_target = target or pinned["statement"]
    target_sha = digest(exact_target)
    signals["target_sha256"] = target_sha
    replay_input = None
    if replay_id:
        matches = [row for row in response.get("replays", []) if row.get("replayId") == replay_id]
        replay_input = matches[0].get("input") if len(matches) == 1 else None
        if not isinstance(replay_input, dict) or replay_input.get("claimId") != claim_id:
            fail("replay_precondition", "The exact same-claim replay is absent from this owner page.")
            return None
        if kind != "manuscript" and (
            replay_input.get("kind") != "RESEARCH_REPLAY_KIND_" + kind.upper()
            or not replay_pins_target(replay_input.get("artifacts", []), target_sha)
        ):
            fail("replay_precondition", "The selected replay must have the requested kind and pin the exact target as input.")
            return None
        signals["replay_id"] = replay_id
        envelope["evidence"].append(replay_id)

    basis = {
        "cyclePin": digest(canonical([claim_id, cycle_id, draft, author, target_sha, kind, replay_id, revise])),
        "claimId": claim_id, "claim": pinned,
        "target": exact_target, "targetSha256": target_sha,
        "evidenceKind": kind, "replayId": replay_id, "replay": replay_input,
    }
    if package_sources:
        basis["packageSources"] = package_sources
    return basis


def run():
    if not owner_id(claim_id, "claim") or not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]{0,127}", cycle_id):
        return fail("invalid_input", "Use an immutable claim ID and a stable review cycle ID.")
    if (kind not in KINDS or not 1 <= wait_seconds <= 210
            or (draft and not valid_text(draft, 16000)) or (target and not valid_text(target, 32768))
            or (bool(draft) != bool(author)) or (author and not valid_text(author, 128))
            or (replay_id and not owner_id(replay_id, "replay"))
            or (after_replay and (not replay_id or not owner_id(after_replay, "replay")))):
        return fail("invalid_input", "Supply exact bounded text, an author for a supplied draft, a valid replay reference and a wait of 1 to 210 seconds.")
    if kind != "manuscript" and not (target and replay_id):
        return fail("invalid_input", "This evidence kind requires exact target text and a pinned replay ID.")
    inventory = publication_inventory(draft) if draft else None
    if (package_sources or inventory is not None) and (not target or revise or not check_package_sources(inventory)):
        return fail("invalid_input", "A frozen publication requires its exact draft and target inputs, all pinned manuscript source text and no in-place revision.")

    basis = load_basis()
    if basis is None:
        return None
    authored = (draft, author) if draft else write_draft("author", basis)
    if authored is None:
        return None
    reviewed = review_draft("review", basis, *authored)
    if reviewed is None or not revise or reviewed[0] != "changes_required":
        return None
    revised = write_draft("revision", basis, authored[0], reviewed[1])
    if revised is not None:
        review_draft("re-review", basis, *revised, challenges=reviewed[1])
    return None


try:
    run()
except Exception as exc:
    status, error = program.classify(exc)
    fail(error, "The owner call failed during " + envelope["phase"] + ". Inspect the execution or binding at the reported stage.", status)
print(json.dumps(envelope, sort_keys=True, separators=(",", ":")))
