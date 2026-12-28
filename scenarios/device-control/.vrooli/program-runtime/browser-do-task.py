"""General browser task entry point: bounded authorized reuse or navigation.

Task identity includes site, normalized goal, profile, environment, and postconditions.
Navigation verifies/extracts on the final page without replay. A recorded flow stays an
unqualified candidate unless the caller authorizes qualification with `qualify=true`, which
persists it and then independently verifies the persisted revision against the task's own
postconditions. Only that second execution earns a preference, so the expensive AI navigation
path converges into a cheap deterministic workflow instead of being rediscovered every run.
"""
import hashlib
import json

inputs = program.inputs()
task = str(inputs.get("task", "") or "").strip()
site = str(inputs.get("site", "") or inputs.get("url", "") or "").split("//")[-1].split("/")[0]
site_key = site or str(inputs.get("scenario", "") or "unknown")
task_digest = hashlib.sha256(" ".join(task.lower().split()).encode("utf-8")).hexdigest()[:16]
identity = learn.task(scope="device-control-usage", operation="device-control.browser-do-task",
                      key={"site": site_key, "task": task_digest, "profile": inputs.get("profile_id", ""), "environment": inputs.get("environment_revision", ""), "contract": hashlib.sha256(json.dumps({"postconditions": inputs.get("postconditions", []), "extraction": inputs.get("extraction", [])}, sort_keys=True).encode()).hexdigest()[:16]})

envelope = {"program": "device-control.browser-do-task", "version": "7", "status": "failed",
            "phase": "validate", "inputs": {}, "signals": {"result": None, "candidates": [],
            "search_degradations": [], "reused_workflow": False, "outcome": "unknown",
            "inference_calls": None, "inference_call_count": None, "learning": {"attempt_id": identity.get("attempt_id"),
            "task_id": identity.get("task_id"), "key": identity.get("key")}}, "errors": [], "evidence": []}




def option_id(workflow_id, version):
    return str(workflow_id) + "@" + str(version)


def grade_advice(status):
    """Close the loop for a search-then-execute split: the run that executed the recommended
    revision grades the earlier run that recommended it."""
    earlier = inputs.get("advice_feedback_ref") or str(inputs.get("advice_attempt_id", "") or "").strip()
    if not earlier or status not in ("verified_success", "failed"):
        return
    disposition = "supported" if status == "verified_success" else "contradicted"
    evidence = envelope["evidence"][:20] or ["outcome:" + status]
    try:
        envelope["signals"]["learning"]["graded"] = learn.feedback(earlier, disposition, evidence)
    except Exception as exc:
        envelope["errors"].append({"class": "memory_unavailable", "detail": "feedback: " + str(exc)[:120], "where": "act"})


def finish(status, evidence=None, reused=None, grade=True):
    envelope["signals"]["outcome"] = status
    if grade:
        grade_advice(status)
    measurements = {"reused_workflow": bool(reused)} if reused is not None else None
    count = envelope["signals"].get("inference_call_count")
    if type(count) is int and 0 <= count <= 100000:
        measurements = measurements or {}
        measurements["visual_reasoning_calls"] = count
    if "sequence" in envelope["signals"]:
        measurements["tool_round_trips"] = 1
        measurements["assertions_required"] = len(inputs["postconditions"])
        if status == "verified_success":
            measurements["assertions_completed"] = len(inputs["postconditions"])
    learn.outcome(status, list(dict.fromkeys((evidence or [])[:20])), measurements=measurements)
    return "report"


def step_validate():
    if not task:
        return program.fail("failed", "invalid_input", "task must be a nonempty string", "validate", detail_limit=160)
    if "parameters" in inputs and not isinstance(inputs["parameters"], dict):
        return program.fail("failed", "invalid_input", "parameters must be an ExecutionParameters object", "validate", detail_limit=160)
    for field in ("workflow_id", "project_id", "session", "model", "scenario", "site", "url", "navigation_id", "advice_attempt_id"):
        if field in inputs and (not isinstance(inputs[field], str) or len(inputs[field]) > 512):
            return program.fail("failed", "invalid_input", "Invalid " + field, "validate", detail_limit=160)
    selected = sum(bool(inputs.get(k)) for k in ("workflow_id", "flow", "session", "navigation_id"))
    if selected > 1:
        return program.fail("failed", "invalid_input", "Select one workflow, candidate flow, navigation session, or navigation to resume", "validate", detail_limit=160)
    if inputs.get("workflow_id") and (type(inputs.get("version")) is not int or inputs["version"] < 1):
        return program.fail("failed", "invalid_input", "Execution requires the exact selected version", "validate", detail_limit=160)
    wait = inputs.get("wait_millis", 0)
    if type(wait) is not int or not 0 <= wait <= 300000:
        return program.fail("failed", "invalid_input", "wait_millis must be an integer in 0..300000", "validate", detail_limit=160)
    conditions = inputs.get("postconditions", [])
    if not isinstance(conditions, list) or len(conditions) > 16 or any(not isinstance(a, dict) or not a.get("selector") or not a.get("mode") for a in conditions):
        return program.fail("failed", "invalid_input", "postconditions must be bounded typed assertions", "validate", detail_limit=160)
    extraction = inputs.get("extraction", [])
    if not isinstance(extraction, list) or len(extraction) > 16 or any(not isinstance(e, dict) or not e.get("name") or not e.get("selector") or type(e.get("limit", 10)) is not int or not 0 <= e.get("limit", 10) <= 100 for e in extraction):
        return program.fail("failed", "invalid_input", "extraction must contain bounded named selector specifications", "validate", detail_limit=160)
    authorized = inputs.get("authorized_workflows", [])
    if not isinstance(authorized, list) or len(authorized) > 100 or any(not isinstance(a, str) for a in authorized):
        return program.fail("failed", "invalid_input", "authorized_workflows must be a bounded list of revision identities", "validate", detail_limit=160)
    if inputs.get("effect_policy", "explicit") not in ("explicit", "read_only"):
        return program.fail("failed", "invalid_input", "effect_policy must be explicit or read_only", "validate", detail_limit=160)
    if inputs.get("auto_select") and (not inputs.get("authorized_workflows") or not inputs.get("postconditions")):
        return program.fail("failed", "invalid_input", "auto_select requires authorized_workflows and task postconditions", "validate", detail_limit=160)
    if "qualify" in inputs and type(inputs["qualify"]) is not bool:
        return program.fail("failed", "invalid_input", "qualify must be a boolean", "validate", detail_limit=160)
    if inputs.get("qualify") and not inputs.get("postconditions"):
        # Qualification re-executes the task. Without an assertion it would buy nothing.
        return program.fail("failed", "invalid_input", "qualify requires postconditions; an unasserted replay cannot verify anything", "validate", detail_limit=160)
    if "actions" in inputs:
        actions = inputs["actions"]
        if not inputs.get("session", "").strip() or not conditions or not isinstance(actions, list) or len(actions) + len(conditions) > 25:
            return program.fail("failed", "invalid_input", "actions requires session and postconditions within 25 total instructions", "validate")
        if any(inputs.get(k) for k in ("model", "qualify", "extraction", "auto_select", "parameters")):
            return program.fail("failed", "invalid_input", "Typed actions cannot navigate by model, qualify, extract, select or parameterize a workflow", "validate")
        if any(not isinstance(a, dict) or not a.get("type") for a in actions):
            return program.fail("failed", "invalid_input", "Expected typed browser actions", "validate")
        if actions and inputs.get("effect_policy") == "read_only":
            return program.fail("failed", "invalid_input", "Use actions=[] to check a read-only session", "validate")
    envelope["inputs"] = {"task": task[:160], "workflow_id": inputs.get("workflow_id"), "site": site[:160],
                          "navigation_id": inputs.get("navigation_id"), "advice_attempt_id": inputs.get("advice_attempt_id")}
    return "act"


def verified_child(child):
    signals = child.get("signals") or {}
    return child.get("status") == "ok" and signals.get("outcome") == "verified_success" and bool(child.get("evidence"))


def child_outcome(child):
    value = (child.get("signals") or {}).get("outcome", "unknown")
    if value == "verified_success" and not verified_child(child):
        return "unknown"
    return value if value in ("verified_success", "failed", "unavailable", "unknown") else "unknown"


def bounded_inference_calls(value):
    """Copy only bounded, identifier-free call evidence from navigate-intent."""
    if not isinstance(value, list) or len(value) > 25:
        return None
    fields = ("source", "provider", "model", "providerCallsMade", "inputTokens", "outputTokens",
              "inputTokensProvenance", "outputTokensProvenance", "costMicros", "costProvenance",
              "creditsCharged", "accountingStatus", "gateway_call_attempted", "outcome", "input_modalities")
    summaries = []
    for call in value:
        if not isinstance(call, dict):
            return None
        summary = {}
        for name in fields:
            if name not in call:
                continue
            item = call[name]
            if isinstance(item, str):
                summary[name] = item[:100]
            elif isinstance(item, list):
                if len(item) > 8 or any(not isinstance(entry, str) for entry in item):
                    return None
                summary[name] = [entry[:80] for entry in item]
            elif item is None or type(item) in (int, float, bool):
                summary[name] = item
        summaries.append(summary)
    return summaries


def adopt_child(child):
    signals = child.get("signals") or {}
    envelope["signals"]["result"] = signals
    envelope["signals"]["output"] = signals.get("output", {})
    envelope["signals"]["learning"]["children"] = [(signals.get("learning") or {})]
    envelope["signals"]["inference_calls"] = bounded_inference_calls(signals.get("inference_calls"))
    count = signals.get("inference_call_count")
    envelope["signals"]["inference_call_count"] = count if type(count) is int and count >= 0 else None
    envelope["evidence"] = child.get("evidence", [])[:10]
    envelope["errors"] = child.get("errors", [])[:5]
    envelope["status"] = child.get("status", "failed")


def workflow_eligible(workflow_id, version):
    status = learn.result_status(artifact={"kind": "workflow", "owner": "device-control", "id": str(workflow_id), "revision": str(version)})
    return status.get("available") is True and status.get("eligible") is True


def route_workflow():
    workflow_id, version = inputs["workflow_id"], inputs["version"]
    if not workflow_eligible(workflow_id, version):
        return program.fail("refused", "learning_ineligible", "Workflow revision is contradicted or its eligibility cannot be checked", "act", detail_limit=160)
    with learn.step("verify") as step:
        child = program.child_envelope(lib.device_control.browser_smoke_flow(
            workflow_id=workflow_id, version=version, parameters=inputs.get("parameters", {}), postconditions=inputs.get("postconditions", []),
            effect_policy=inputs.get("effect_policy", "explicit"), extraction=inputs.get("extraction", [])))
        step.outcome(child_outcome(child), child.get("evidence", []))
    adopt_child(child)
    envelope["signals"]["reused_workflow"] = verified_child(child)
    if verified_child(child):
        learn.note("preference", {"option_id": option_id(workflow_id, version)}, evidence=envelope["evidence"][:5])
        return finish("verified_success", envelope["evidence"], reused=True)
    status = child_outcome(child)
    if status == "failed":
        fingerprint = str(((child.get("errors") or [{}])[0] or {}).get("class") or "step_failed")
        learn.note("avoid", {"option_id": option_id(workflow_id, version), "fingerprint": fingerprint}, evidence=envelope["evidence"][:5])
    return finish(status, envelope["evidence"], reused=True)


def route_candidate():
    author_inputs = {
        "flow": inputs["flow"], "project_id": inputs.get("project_id", ""),
        "name": inputs.get("name", "candidate"), "workflow_id": inputs.get("repair_workflow_id", ""),
        "expected_version": inputs.get("expected_version", 0),
    }
    if "parameters" in inputs:
        author_inputs["parameters"] = inputs["parameters"]
    with learn.step("author") as step:
        child = program.child_envelope(lib.device_control.browser_author_flow(**author_inputs))
        step.outcome(child_outcome(child), child.get("evidence", []))
    adopt_child(child)
    signals = child.get("signals") or {}
    if verified_child(child) and signals.get("workflow_id") and signals.get("version"):
        learn.note("preference", {"option_id": option_id(signals["workflow_id"], signals["version"])}, evidence=envelope["evidence"][:5])
        return finish("verified_success", envelope["evidence"], reused=False)
    return finish(child_outcome(child), envelope["evidence"], reused=False)


def qualify_candidate(candidate):
    """Turn a reached navigation into a durable, independently verified workflow revision.

    Navigation already executed the task's effects, and its own trace can never verify the
    flow rebuilt from it. Qualification therefore costs one authored ad hoc run plus one
    execution of the persisted revision, so the caller must authorize repeating the task
    (`qualify=true`) and must declare postconditions, or the run proves nothing.

    The persisted revision is graded by the same child and the same postconditions the reuse
    path uses in route_workflow, so a preference note earned here is comparable to one earned
    by reuse. Returns the qualified option id, or None with the reason recorded on the envelope.
    """
    author_inputs = {
        "flow": candidate, "project_id": inputs.get("project_id", ""),
        "name": inputs.get("name", "") or ("task-" + task_digest),
        "folder": inputs.get("folder", "candidates"),
    }
    if "parameters" in inputs:
        author_inputs["parameters"] = inputs["parameters"]
    with learn.step("qualify-author") as step:
        authored = program.child_envelope(lib.device_control.browser_author_flow(**author_inputs))
        step.outcome(child_outcome(authored), authored.get("evidence", []))
    signals = authored.get("signals") or {}
    workflow_id, version = signals.get("workflow_id"), signals.get("version")
    if not verified_child(authored) or not workflow_id or not version:
        envelope["errors"].append({"class": "qualification_failed", "detail": "Candidate did not persist as a verified revision", "where": "act"})
        return None
    envelope["signals"]["qualified_workflow"] = {"workflow_id": workflow_id, "version": version}
    with learn.step("qualify-verify") as step:
        verified = program.child_envelope(lib.device_control.browser_smoke_flow(
            workflow_id=workflow_id, version=version, parameters=inputs.get("parameters", {}),
            postconditions=inputs.get("postconditions", []), effect_policy=inputs.get("effect_policy", "explicit"),
            extraction=inputs.get("extraction", [])))
        step.outcome(child_outcome(verified), verified.get("evidence", []))
    option = option_id(workflow_id, version)
    if not verified_child(verified):
        # The persisted revision is not reusable. Record why so the next run does not re-select it.
        fingerprint = str(((verified.get("errors") or [{}])[0] or {}).get("class") or "qualification_failed")
        learn.note("avoid", {"option_id": option, "fingerprint": fingerprint}, evidence=verified.get("evidence", [])[:5])
        envelope["errors"].append({"class": "qualification_failed", "detail": "Persisted revision failed independent verification: " + fingerprint, "where": "act"})
        return None
    envelope["evidence"] = list(dict.fromkeys(envelope["evidence"] + verified.get("evidence", [])))[:10]
    learn.note("preference", {"option_id": option}, evidence=verified.get("evidence", [])[:5])
    learn.result("qualified-workflow", artifact={"kind": "workflow", "owner": "device-control",
                                                 "id": str(workflow_id), "revision": str(version)})
    envelope["signals"]["qualification"] = "qualified"
    return option


def qualification_refusal(candidate):
    """Explain why an available candidate was not qualified, without failing the task."""
    if not inputs.get("qualify"):
        return "verification_required", "Navigation completed; pass qualify=true with postconditions to persist and independently verify this candidate"
    if not inputs.get("postconditions"):
        return "qualification_unavailable", "qualify requires postconditions; an unasserted replay cannot verify anything"
    return "", ""


def route_navigation():
    resume = str(inputs.get("navigation_id", "") or "")
    if not resume and not inputs.get("model"):
        return program.fail("failed", "model_required", "Select a navigator model before starting navigation", "act", detail_limit=160)
    kwargs = {"prompt": task, "max_steps": inputs.get("max_steps", 10), "wait_millis": inputs.get("wait_millis", 0)}
    if resume:
        kwargs["navigation_id"] = resume
        kwargs["session"] = inputs.get("session", "") or "resume"
        kwargs["model"] = inputs.get("model", "") or "resume"
    else:
        kwargs["session"] = inputs["session"]
        kwargs["model"] = inputs["model"]
    kwargs["postconditions"] = inputs.get("postconditions", [])
    kwargs["extraction"] = inputs.get("extraction", [])
    kwargs["effect_policy"] = inputs.get("effect_policy", "explicit")
    recalled = learn.recall(kinds=["target-note"], limit=5)
    kwargs["knowledge"] = json.dumps(recalled.get("notes", {}), sort_keys=True)[:4000]
    with learn.step("navigate") as navigate:
        child = program.child_envelope(lib.device_control.browser_navigate_intent(**kwargs))
        navigate_status = child_outcome(child)
        navigate.outcome(navigate_status, child.get("evidence", []))
    adopt_child(child)
    signals = child.get("signals") or {}
    envelope["signals"]["navigation_id"] = signals.get("navigation_id")
    if signals.get("outcome") == "failed":
        learn.note("avoid", {"fingerprint": "navigation:" + str(signals.get("status") or "failed")}, evidence=envelope["evidence"][:5])
        return finish("failed", envelope["evidence"], reused=False)
    candidate = signals.get("candidate_flow")
    has_candidate = isinstance(candidate, dict) and bool(candidate.get("nodes"))
    can_qualify = bool(inputs.get("qualify")) and bool(inputs.get("postconditions"))
    if signals.get("outcome") == "verified_success":
        envelope["signals"]["output"] = signals.get("output", {})
        envelope["signals"]["candidate_flow"] = candidate
        envelope["signals"]["qualification"] = "candidate"
        # The task already succeeded on the live page. Qualification only decides whether a
        # durable revision is earned; a failure here must never downgrade a verified task.
        if has_candidate and can_qualify:
            qualify_candidate(candidate)
        elif has_candidate:
            klass, detail = qualification_refusal(candidate)
            if klass:
                envelope["errors"].append({"class": klass, "detail": detail, "where": "act"})
        return finish("verified_success", envelope["evidence"], reused=False)
    if signals.get("outcome") != "reached":
        # in_progress, human_pause or budget: the caller resumes with navigation_id.
        return finish(navigate_status, envelope["evidence"], reused=False)
    if not has_candidate:
        envelope["status"] = "partial"
        envelope["errors"].append({"class": "no_candidates", "detail": "navigation reached its goal but recorded no replayable steps", "where": "act"})
        return finish("unknown", envelope["evidence"], reused=False)
    envelope["signals"]["candidate_flow"] = candidate
    envelope["signals"]["qualification"] = "candidate"
    # Navigation reached its goal but proved nothing: its own trace can never verify the flow
    # rebuilt from it. Only an authorized re-execution of the persisted revision verifies.
    if can_qualify and qualify_candidate(candidate):
        envelope["status"] = "ok"
        envelope["signals"]["replay_eligible"] = True
        return finish("verified_success", envelope["evidence"], reused=False)
    envelope["signals"]["replay_eligible"] = False
    envelope["status"] = "partial"
    klass, detail = qualification_refusal(candidate)
    if klass:
        envelope["errors"].append({"class": klass, "detail": detail, "where": "act"})
    return finish("unknown", envelope["evidence"], reused=False)


def route_search():
    with learn.step("find") as find_step:
        result = program.child_envelope(lib.device_control.browser_find_flows(task=task, project_id=inputs.get("project_id", ""), scenario=inputs.get("scenario", ""), k=5))
        child_status = result.get("status")
        find_status = (result.get("signals") or {}).get("outcome", "unknown")
        if child_status == "failed":
            find_status = "failed"
        elif child_status == "unavailable":
            find_status = "unavailable"
        find_step.outcome(find_status if find_status in ("verified_success", "failed", "unavailable", "unknown") else "unknown", result.get("evidence", []))
    candidates = ((result.get("signals") or {}).get("candidates") or [])[:5]
    envelope["signals"]["candidates"] = candidates
    envelope["signals"]["search_status"] = child_status
    raw_degradations = (result.get("signals") or {}).get("degradations") or []
    if isinstance(raw_degradations, list):
        for item in raw_degradations[:8]:
            if not isinstance(item, dict):
                continue
            reason = str(item.get("reason") or "").strip()[:200]
            leg = str(item.get("leg") or "").strip()[:80]
            if reason and leg:
                envelope["signals"]["search_degradations"].append({
                    "reason": reason, "leg": leg, "retryable": bool(item.get("retryable")),
                })
    child_errors = result.get("errors") or []
    if not isinstance(child_errors, list):
        child_errors = [{"class": "ambiguous_response", "detail": "Search child returned malformed errors", "where": "find"}]
    if child_status not in ("ok", "partial", "unavailable", "refused", "failed"):
        child_errors = [{"class": "ambiguous_response", "detail": "Search child returned no recognized status", "where": "find"}]
        child_status = "failed"
        envelope["signals"]["search_status"] = child_status
    elif child_status in ("failed", "unavailable", "refused") and not child_errors:
        child_errors = [{"class": "ambiguous_response", "detail": "Search child returned a non-success status without error details", "where": "find"}]
    if child_errors:
        envelope["errors"].extend(child_errors[:5])
    if child_status not in ("ok",) or child_errors:
        # A partial or failed search can still carry candidates for caller review, but it
        # cannot select a workflow or fall through to navigation with incomplete evidence.
        envelope["status"] = "partial" if child_status == "ok" else child_status
        envelope["evidence"] = (result.get("evidence") or [])[:10]
        outcome = "failed" if child_status == "failed" else "unavailable" if child_status == "unavailable" else "unknown"
        return finish(outcome, result.get("evidence", []), reused=False, grade=False)
    runnable = [c for c in candidates if c.get("runnable_by_id") and c.get("id") and c.get("version")]
    if inputs.get("auto_select"):
        authorized = inputs.get("authorized_workflows", [])
        runnable = [c for c in runnable if option_id(c["id"], c["version"]) in authorized]
    runnable = [c for c in runnable if workflow_eligible(c["id"], c["version"])]
    options = list(dict.fromkeys(option_id(c["id"], c["version"]) for c in runnable))
    if options:
        choice = learn.choose(options, options[0])
        if choice["selected_id"] is None:
            envelope["signals"]["learning"]["advice"] = choice["learning"]["advice"][:10]
            return program.fail("partial", "selection_required", "All matching workflows are excluded by learning evidence", "act", detail_limit=160)
        selected_id, _, selected_version = choice["selected_id"].partition("@")
        envelope["signals"]["recommended_workflow"] = {"workflow_id": selected_id, "version": int(selected_version) if selected_version.isdigit() else selected_version,
                                                       "option_id": choice["selected_id"], "source": choice["source"], "why": choice.get("why", [])[:3]}
        envelope["signals"]["learning"]["advice"] = choice["learning"]["advice"][:10]
        if inputs.get("auto_select"):
            inputs["workflow_id"], inputs["version"] = selected_id, int(selected_version)
            return route_workflow()
    if inputs.get("session") and inputs.get("model"):
        return route_navigation()
    envelope["status"] = "partial"
    envelope["errors"].append({"class": "selection_required", "detail": "Select a matching workflow UUID and version (pass advice_attempt_id to grade this recommendation), or supply a candidate/session", "where": "act"})
    return finish("unknown")


def route_sequence():
    actions = inputs["actions"] + [{"type": "ACTION_TYPE_ASSERT", "assert": check} for check in inputs["postconditions"]]
    instructions = [{"instruction_index": index, "action": action} for index, action in enumerate(actions)]
    signals = envelope["signals"]
    summary = {"requested": len(actions), "next_action": "reconcile"}
    signals.update(sequence=summary, inference_calls=[], inference_call_count=0)
    session = inputs["session"].strip()
    try:
        response = browser.run_task(session_id=session, instructions=instructions).raw()
    except Exception as exc:
        status, klass = program.classify(exc)
        envelope["status"] = status
        envelope["errors"].append({"class": klass, "detail": "Inspect the session before retrying any actions", "where": "act"})
        return finish("unknown", grade=False)
    rows = response.get("results") if isinstance(response, dict) else None
    if (not isinstance(rows, list) or len(rows) > len(actions)
            or response.get("sessionId", response.get("session_id")) != session):
        return program.fail("failed", "ambiguous_response", "Missing or mismatched sequence result", "act")
    summary["reported"] = len(rows)
    for index, row in enumerate(rows):
        if not isinstance(row, dict) or row.get("instructionIndex", row.get("instruction_index", 0)) != index:
            return program.fail("failed", "ambiguous_response", "Unexpected instruction order", "act")
        if row.get("success") is not True:
            summary["stopped_index"] = index
            if row.get("failureClass", row.get("failure_class")) == "action_denied":
                summary["next_action"] = "check_access"
            envelope["errors"].append({"class": "step_failed", "detail": "Sequence stopped at instruction " + str(index), "where": "act"})
            return finish("failed", grade=False)
    if response.get("completed") is not True or len(rows) != len(actions):
        return program.fail("failed", "ambiguous_response", "Incomplete sequence result", "act")
    summary["next_action"] = "done"
    envelope["status"] = "ok"
    envelope["evidence"] = ["browser-instructions:" + str(len(rows)), "browser-assertions:" + str(len(inputs["postconditions"]))]
    return finish("verified_success", envelope["evidence"], reused=False, grade=False)


def step_act():
    envelope["phase"] = "act"
    try:
        if "actions" in inputs:
            return route_sequence()
        if inputs.get("workflow_id"):
            return route_workflow()
        if inputs.get("flow"):
            return route_candidate()
        if inputs.get("navigation_id") or (inputs.get("session") and not inputs.get("auto_select")):
            return route_navigation()
        return route_search()
    except Exception as exc:
        status, klass = program.classify(exc)
        envelope["errors"].append({"class": klass, "detail": str(exc)[:160], "where": "act"})
        envelope["status"] = status
        return finish("failed" if status == "failed" else "unavailable")


def step_report():
    envelope["phase"] = "report"
    selected = inputs.get("workflow_id")
    version = inputs.get("version")
    artifact = {"kind": "workflow", "owner": "device-control", "id": selected, "revision": str(version)} if selected and type(version) is int and version > 0 else None
    if not artifact and envelope["signals"].get("navigation_id"):
        artifact = {"kind": "navigation", "owner": "device-control", "id": envelope["signals"]["navigation_id"], "revision": "1"}
    envelope["signals"]["learning"]["feedback_ref"] = learn.result("task", artifact=artifact)
    program.report(envelope)
    return None


STATES = {"validate": step_validate, "act": step_act, "report": step_report}
state = "validate"
program.run(STATES, state)
