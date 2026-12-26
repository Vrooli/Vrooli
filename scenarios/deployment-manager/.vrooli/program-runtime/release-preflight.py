"""Compare the approved review with the current policy without authorizing a release."""
inputs = program.inputs()
review_key = str(inputs.get("review_key", "")).strip()
envelope = {
    "program": "deployment-manager.release-preflight", "version": "1",
    "status": "failed", "phase": "validate", "inputs": {"review_key": review_key},
    "signals": {"ready": False}, "errors": [], "evidence": [],
}
handles = {}


def step_validate():
    if not review_key:
        return program.fail("failed", "invalid_input", "review_key is required", "validate")
    return "collect"


def step_collect():
    envelope["phase"] = "collect"
    try:
        handles["review"], handles["policy"] = gather(
            lambda: deployment_manager.readiness_reviews.get(review_key=review_key, rows="findings"),
            lambda: deployment_manager.readiness_reviews.policy_check(),
        )
        return "classify"
    except Exception as exc:
        return program.fail_exception(exc, "collect")


def step_classify():
    envelope["phase"] = "classify"
    review = handles["review"]
    meta = review.meta() or {}
    if meta.get("reviewKey") != review_key:
        return program.fail("failed", "ambiguous_response", "The owner returned a different review.", "classify")
    rows = handles["policy"].head(1)
    policy = rows[0] if rows else {}
    version = policy.get("policyVersion")
    reviewed = (meta.get("identity") or {}).get("policyVersion")
    matches = (policy.get("matches") is True and type(version) is int and version > 0
               and type(reviewed) is int and reviewed == version)
    ready = meta.get("status") == "approved" and matches
    envelope["signals"] = {
        "ready": ready, "review_status": meta.get("status"), "unresolved": review.count(),
        "policy_matches": matches, "findings": review.head(20),
    }
    if not ready:
        return program.fail("refused", "not_run_eligible", "The selected review needs approval under the current policy.", "classify")
    envelope["evidence"] = [review_key, f"policy:{version}"]
    envelope["status"] = "ok"
    return "report"


def step_report():
    envelope["phase"] = "report"
    program.report(envelope)
    return None


STATES = {"validate": step_validate, "collect": step_collect, "classify": step_classify, "report": step_report}
program.run(STATES, "validate")
