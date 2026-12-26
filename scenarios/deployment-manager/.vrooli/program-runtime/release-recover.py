"""Observe one review, or execute a confirmed recovery against its exact preview."""
inputs = program.inputs()
review_key = inputs["review_key"].strip()
execute = inputs.get("execute", False)
action = inputs.get("action", "halt").strip()
confirmation = inputs.get("confirmation", "").strip()
reference = inputs.get("dry_run_reference", "").strip()
outcomes = {
    "halt": "halted",
    "withdraw": "withdrawn",
    "rollback": "rolled_back",
    "forward_repair": "forward_repaired",
}
identity = {
    "releaseId": inputs.get("release_id", "").strip(),
    "candidateId": inputs.get("candidate_id", "").strip(),
    "destinationRevisionId": inputs.get("destination_revision_id", "").strip(),
    "action": action,
}
request = {
    "release_id": identity["releaseId"],
    "review_key": review_key,
    "candidate_id": identity["candidateId"],
    "destination_revision_id": identity["destinationRevisionId"],
    "action": action,
    "expected_predecessor_revision": inputs.get("expected_predecessor_revision", 0),
    "data_compatibility": inputs.get("data_compatibility", "").strip(),
    "repair_artifact_ids": inputs.get("repair_artifact_ids", {}),
    "repair_bundle_sha256": inputs.get("repair_bundle_sha256", "").strip(),
    "idempotency_key": inputs.get("idempotency_key", "").strip(),
}
envelope = {
    "program": "deployment-manager.release-recover", "version": "1",
    "status": "failed", "phase": "validate",
    "inputs": dict(request, execute=execute, confirmation=bool(confirmation), dry_run_reference=reference),
    "signals": {}, "errors": [], "evidence": [],
}
fail = program.fail
handle = None


def step_validate():
    if not review_key or action not in outcomes:
        return fail("failed", "invalid_input", "A review key and supported recovery action are required.", "validate")
    if not execute:
        return "collect"
    if not all(identity.values()):
        return fail("failed", "invalid_input", "Execution requires release, candidate and destination identity.", "validate")
    if not confirmation or not reference:
        return fail("refused", "no_grant", "Execution requires confirmation and dry-run evidence.", "validate")
    if action in ("rollback", "forward_repair") and request["data_compatibility"] != "compatible":
        return fail("refused", "not_run_eligible", "Recovery requires compatible data.", "validate")
    if action == "forward_repair" and not (request["repair_artifact_ids"] or request["repair_bundle_sha256"]):
        return fail("failed", "invalid_input", "Supply the repair artifacts or cloud bundle digest.", "validate")
    return "collect"


def step_collect():
    global handle
    envelope["phase"] = "collect"
    try:
        handle = deployment_manager.readiness_reviews.get(review_key=review_key, rows="findings")
        return "decide"
    except Exception as exc:
        return program.fail_exception(exc, "collect")


def step_decide():
    envelope["phase"] = "decide"
    meta = handle.meta() or {}
    if meta.get("reviewKey") != review_key:
        return fail("failed", "ambiguous_response", "The owner returned a different review.", "decide")
    status = meta.get("status")
    eligible = status in ("approved", "promoted")
    envelope["signals"] = {
        "decision": "observe" if eligible else "repair_blockers",
        "review_status": status, "target_identity": review_key,
        "required_controls": ["exact owner binding", "explicit grant", "confirmation", "dry-run evidence"],
    }
    envelope["evidence"] = [review_key] + ([reference] if reference else [])
    if execute and not eligible:
        return fail("refused", "not_run_eligible", "Recovery requires an approved or promoted review.", "decide")
    if execute:
        return "act"
    envelope["status"] = "ok"
    return "report"


def matching_receipt(response, preview):
    if not isinstance(response, dict) or response.get("releaseId") != identity["releaseId"]:
        return None
    receipt = response.get("receipt")
    if not isinstance(receipt, dict) or not receipt.get("deploymentId"):
        return None
    if response.get("dryRun", False) is not preview or receipt.get("dryRun", False) is not preview:
        return None
    if any(receipt.get(key) != value for key, value in identity.items()):
        return None
    return receipt


def step_act():
    envelope["phase"] = "act"
    try:
        preview = deployment_manager.releases.recover(**request, confirmation=confirmation, _confirm=True, dry_run=True)
        plan = matching_receipt(preview.meta(), True)
        if not plan or plan.get("outcome") != "preview":
            return fail("failed", "ambiguous_response", "The preview does not match the requested operation.", "act")
        # Website recovery uses a revision fence. Only a cloud repair returns
        # a reference binding the current deployment to the proposed effect.
        owner_ref = plan.get("previewRef", "")
        if owner_ref and owner_ref != reference:
            return fail("refused", "not_run_eligible", "The preview changed. Review the current recovery plan.", "act")
        result = deployment_manager.releases.recover(**request, confirmation=confirmation, _confirm=True, dry_run=False, preview_ref=owner_ref)
        receipt = matching_receipt(result.meta(), False)
        if (not receipt or receipt["deploymentId"] != plan["deploymentId"] or
                receipt.get("previewRef", "") != owner_ref or
                receipt.get("outcome") != outcomes[action] or
                not receipt.get("externalReceipt") or not receipt.get("observedAt")):
            return fail("failed", "ambiguous_response", "The owner did not confirm the previewed effect.", "act")
        envelope["signals"].update({"owner_receipt": receipt, "outcome": receipt["outcome"]})
        envelope["evidence"].append("receipt:" + receipt["externalReceipt"])
        envelope["status"] = "ok"
        return "report"
    except Exception as exc:
        return program.fail_exception(exc, "act")


def step_report():
    envelope["phase"] = "report"
    program.report(envelope)
    return None


STATES = {"validate": step_validate, "collect": step_collect, "decide": step_decide, "act": step_act, "report": step_report}
program.run(STATES, "validate")
