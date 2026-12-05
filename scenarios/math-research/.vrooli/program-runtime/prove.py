"""Compose one durable proof attempt, one delegated prover, and the Lean checker."""

import hashlib
import json
import re

inputs = program.inputs()
problem_id = inputs["problem_id"]
attempt_id = inputs["attempt_id"]
resume_from = inputs.get("resume_from", "")
wait_seconds = inputs.get("wait_seconds", 270)

envelope = {
    "program": "math-research.prove",
    "version": "1",
    "status": "failed",
    "phase": "validate",
    "inputs": {"problem_id": problem_id, "attempt_id": attempt_id, "resume_from": resume_from},
    "signals": {"attempt_status": "", "execution_id": "", "execution_status": "", "proof_receipt_id": "", "verdict": "",
                "run_id": "", "sandbox_id": "", "definition_digest": "", "proof_source": "", "proof_sha256": "",
                "checkpoint_source": "", "checkpoint_sha256": "", "accounting": {}},
    "errors": [],
    "evidence": [],
}


def fail(klass, detail, status="failed"):
    envelope["status"] = status
    envelope["errors"].append({"class": klass, "detail": str(detail)[:240], "where": envelope["phase"]})


def read_attempt(response):
    attempt = response.get("attempt") if isinstance(response, dict) else None
    if not isinstance(attempt, dict) or attempt.get("problemId") != problem_id or attempt.get("attemptId") != attempt_id:
        return None
    return attempt


def report_finished(attempt):
    verdict = attempt.get("verdict", "")
    execution_id = attempt.get("executionId", "")
    receipt_id = attempt.get("proofReceiptId", "")
    if attempt.get("status") != "finished" or not execution_id or verdict not in ("verified", "rejected", "unsubmitted"):
        return fail("invalid_response", "Math Research did not return a finished attempt with a verdict")
    if verdict in ("verified", "rejected") and not receipt_id:
        return fail("invalid_response", "The checked attempt did not have an independent Lean receipt")
    envelope["signals"].update({"attempt_status": "finished", "execution_id": execution_id, "proof_receipt_id": receipt_id, "verdict": verdict})
    for ref in (execution_id, receipt_id):
        if ref and ref not in envelope["evidence"]:
            envelope["evidence"].append(ref)
    envelope["status"] = "ok" if verdict == "verified" else "partial"
    envelope["phase"] = "report"


def save_result(execution_id, proof, checkpoint):
    envelope["phase"] = "act"
    response = math_research.attempt.finish(problem_id=problem_id, attempt_id=attempt_id, execution_id=execution_id, proof=proof, checkpoint=checkpoint).raw()
    finished = read_attempt(response)
    if not finished or finished.get("executionId") != execution_id:
        fail("invalid_response", "Math Research did not return the outcome of the collected execution")
        return False
    report_finished(finished)
    return envelope["signals"]["attempt_status"] == "finished"


def terminal_detail(row, detail):
    reason = row.get("terminal_reason")
    if isinstance(reason, dict):
        diagnostic = ": ".join(str(reason[key])[:512] for key in ("code", "budgetName", "budget_name", "message") if reason.get(key))
        if diagnostic:
            detail += ". " + diagnostic
    return detail


def bounded_checkpoint(checkpoint):
    return checkpoint.encode("utf-8")[:16384].decode("utf-8", errors="ignore")


def collect_handoff(row, execution_status, previous_checkpoint):
    execution_id = row["execution_id"]
    handoff = math_research.attempt.prover_handoff(problem_id=problem_id, attempt_id=attempt_id, execution_id=execution_id).raw()
    if not isinstance(handoff, dict) or handoff.get("executionId") != execution_id:
        return fail("invalid_response", "Math Research did not retain the requested execution's handoff")
    proof, checkpoint = handoff.get("proof", ""), handoff.get("checkpoint", "")
    for field, value in (("proof", proof), ("checkpoint", checkpoint)):
        if not isinstance(value, str) or (value and hashlib.sha256(value.encode("utf-8")).hexdigest() != handoff.get(field + "Sha256")):
            return fail("invalid_response", "Retained " + field + " does not match Math Research's digest")
    for signal, key in (("run_id", "runId"), ("sandbox_id", "sandboxId"), ("definition_digest", "definitionDigest"),
                        ("proof_source", "proofSource"), ("proof_sha256", "proofSha256"),
                        ("checkpoint_source", "checkpointSource"), ("checkpoint_sha256", "checkpointSha256")):
        envelope["signals"][signal] = handoff.get(key, "")
    envelope["signals"]["accounting"] = handoff.get("accounting", {})
    envelope["evidence"].extend(handoff[key] for key in ("runId", "sandboxId") if handoff.get(key))

    detail = terminal_detail(row, "Proof workflow status was " + execution_status)
    if proof or checkpoint:
        if not checkpoint:
            checkpoint = "The retained prover candidate is awaiting independent checking."
            if previous_checkpoint:
                checkpoint += "\n\nPrior checkpoint from " + resume_from + ":\n" + previous_checkpoint
        if execution_status != "succeeded":
            checkpoint = detail + "\n\n" + checkpoint
        if save_result(execution_id, proof, bounded_checkpoint(checkpoint)) and execution_status != "succeeded":
            envelope["phase"] = "collect"
            fail("workflow_failed", detail, envelope["status"])
        return None

    klass = "workflow_failed"
    if execution_status == "succeeded":
        klass = "invalid_response"
        detail = "Proof workflow did not return a usable candidate or checkpoint"
    checkpoint = "Agent Manager execution " + execution_id + " ended without usable proof progress. " + detail
    checkpoint += "\nNext step: review the execution result, address its terminal cause, then use a new attempt ID."
    if previous_checkpoint:
        checkpoint += "\n\nPrior checkpoint from " + resume_from + ":\n" + previous_checkpoint
    if save_result(execution_id, "", bounded_checkpoint(checkpoint)):
        envelope["phase"] = "collect"
        fail(klass, detail)


def run():
    ids = (problem_id, attempt_id) + ((resume_from,) if resume_from else ())
    if any(not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]{0,127}", value) for value in ids):
        return fail("invalid_input", "Use valid problem, attempt and predecessor IDs")
    if attempt_id == resume_from or not 1 <= wait_seconds <= 270:
        return fail("invalid_input", "Choose a different predecessor and a wait between 1 and 270 seconds")

    envelope["phase"] = "collect"
    prepared = math_research.attempt.prepare(problem_id=problem_id, attempt_id=attempt_id, resume_from=resume_from).raw()
    attempt = read_attempt(prepared)
    if not attempt or attempt.get("resumeFrom", "") != resume_from:
        return fail("invalid_response", "Math Research did not return the requested attempt and predecessor")
    envelope["evidence"].append(problem_id + "/" + attempt_id)
    if attempt.get("status") == "finished":
        return report_finished(attempt)
    if attempt.get("status") != "pending":
        return fail("invalid_response", "Math Research did not return a pending or finished attempt")
    envelope["signals"]["attempt_status"] = "pending"
    problem = prepared.get("problem")
    if not isinstance(problem, dict) or problem.get("id") != problem_id or any(not problem.get(key) for key in ("sourceUrl", "statement", "target")):
        return fail("invalid_response", "Math Research did not return the exact registered problem")

    envelope["phase"] = "delegate"
    proof_input = {
        "problemId": problem_id,
        "attemptId": attempt_id,
        "sourceUrl": problem["sourceUrl"],
        "statement": problem["statement"],
        "target": problem["target"],
        "checkpoint": prepared.get("resumeCheckpoint", ""),
    }
    if resume_from and not proof_input["checkpoint"].strip():
        return fail("invalid_response", "Math Research did not return the selected predecessor checkpoint")
    if len(json.dumps(proof_input, ensure_ascii=False).encode("utf-8")) > 290 * 1024:
        return fail("invalid_input", "The registered problem and checkpoint exceed Agent Manager's workflow input limit")
    key = hashlib.sha256((problem_id + "/" + attempt_id).encode("utf-8")).hexdigest()
    handle = agent.start(
        owner="math-research",
        workflow_key="math-research/prove",
        input=proof_input,
        idempotency_key="math-research/prove/" + key,
        recoverable=True,
    )
    started = handle.head(1)
    if not started or not started[0].get("execution_id"):
        return fail("invalid_response", "Agent Manager did not return an execution ID")
    execution_id = started[0]["execution_id"]
    envelope["signals"]["execution_id"] = execution_id
    envelope["evidence"].append(execution_id)

    envelope["phase"] = "collect"
    collected = agent.collect(handle, wait_seconds=wait_seconds).head(1)
    if not collected or collected[0].get("execution_id") != execution_id:
        return fail("invalid_response", "Agent Manager did not return the requested execution")
    row = collected[0]
    execution_status = str(row.get("status", "")).lower().removeprefix("workflow_execution_status_")
    envelope["signals"]["execution_status"] = execution_status
    if execution_status in ("pending", "running", "waiting", "cancelling"):
        envelope["status"] = "partial"
        envelope["phase"] = "report"
        return None
    if execution_status not in ("succeeded", "blocked", "abstained", "budget_exhausted", "failed", "cancelled"):
        return fail("invalid_response", "Unrecognized proof workflow status " + execution_status)
    return collect_handoff(row, execution_status, proof_input["checkpoint"])


try:
    run()
except Exception as exc:
    try:
        status, klass = program.classify(exc)
    except (NameError, AttributeError):
        status, klass = "failed", "kernel_runtime"
    fail(klass, exc, status)
print(json.dumps(envelope, sort_keys=True, separators=(",", ":")))
