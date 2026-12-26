"""Compose identity resolution and one owner-verified device operation."""
import json

is_agent = False
identity = {}
report_inputs = {}
envelope = {"program": "device-control.do-task", "version": "2", "status": "failed",
            "phase": "validate", "signals": {"outcome": "unknown"}, "errors": [], "evidence": []}


def inference_summary(value):
    """Keep bounded route and usage evidence while excluding request/frame identifiers."""
    if not isinstance(value, list):
        return None
    if len(value) > 32:
        return None
    result = []
    fields = (
        "role", "ai_source", "outcome", "gateway_call_attempted", "latency_ms",
        "gateway_run_ms", "gateway_decide_ms", "provider", "model",
        "provider_calls_made", "input_tokens", "output_tokens", "cost_micros",
        "input_tokens_provenance", "output_tokens_provenance", "cost_provenance",
        "privacy_class", "input_modalities",
    )
    for call in value[:32]:
        if not isinstance(call, dict):
            return None
        summary = {}
        for name in fields:
            if name not in call:
                continue
            item = call[name]
            if isinstance(item, str):
                summary[name] = item[:160]
            elif isinstance(item, list):
                summary[name] = [entry[:80] for entry in item[:8] if isinstance(entry, str)]
            elif item is None or type(item) in (int, float, bool):
                summary[name] = item
        result.append(summary)
    return result


def nonnegative_int_measurement(record, name):
    value = record.get(name)
    return value if type(value) is int and value >= 0 else None


def stage_metrics_summary(value):
    """Retain bounded policy and timing evidence without device state."""
    if not isinstance(value, dict):
        return None
    result = {}
    string_fields = ("observation_preference", "observation_policy", "observation_policy_revision", "semantic_source", "semantic_decision_bypass_reason")
    list_fields = (("selected_observation_modalities", 8, 80), ("observation_fallback_reasons", 8, 160))
    int_fields = (
        "visual_observation_calls", "visual_observation_us", "visual_observation_timing_unavailable_calls",
        "visual_preparation_calls", "visual_preparation_us", "semantic_observation_calls",
        "semantic_event_channel_observe_us", "semantic_uiautomator_standard_observe_us",
        "semantic_uiautomator_compressed_observe_us", "semantic_other_source_observe_us",
        "observation_ms", "state_observation_ms", "decision_ms", "semantic_decision_ms",
        "action_ms", "verification_ms",
    )
    for name in string_fields:
        if name in value:
            if not isinstance(value[name], str):
                return None
            result[name] = value[name][:160]
    for name, limit, width in list_fields:
        if name in value:
            items = value[name]
            if not isinstance(items, list) or len(items) > limit or not all(isinstance(item, str) for item in items):
                return None
            result[name] = [item[:width] for item in items]
    for name in int_fields:
        if name in value:
            if type(value[name]) is not int or value[name] < 0:
                return None
            result[name] = value[name]
    return result or None


try:
    raw_inputs = program.inputs()
    if not isinstance(raw_inputs, dict):
        raise ValueError("Object inputs required")
    inputs = raw_inputs
    report_inputs = inputs
    is_agent = bool(str(inputs.get("goal", "")).strip())
    task_key = {"device": inputs.get("device", ""), "context_key": inputs.get("context_key", "")}
    if str(inputs.get("goal", "")).strip():
        task_key["goal"] = inputs.get("goal", "").strip()
        task_key["inference_source"] = inputs.get("ai_source", "local")
        for assertion_name in ("expect_selected", "expect_foreground_package", "expect_screen_state"):
            if isinstance(inputs.get(assertion_name), str) and inputs[assertion_name].strip():
                task_key["assertion"] = {"kind": assertion_name, "value": inputs[assertion_name].strip()}
                break
    for name in ("device", "actor"):
        if not isinstance(inputs.get(name), str) or not inputs[name].strip():
            raise ValueError("Required string: " + name)
    if not is_agent and (not isinstance(inputs.get("context_key"), str) or not inputs["context_key"].strip()):
        raise ValueError("Required string: context_key")
    if is_agent:
        assertions = [inputs.get(key) for key in ("expect_selected", "expect_foreground_package", "expect_screen_state") if isinstance(inputs.get(key), str) and inputs[key].strip()]
        if len(assertions) != 1:
            raise ValueError("Agent goal requires exactly one independent terminal assertion")
        iterations = inputs.get("max_iterations", 8)
        duration = inputs.get("max_duration_ms", 90000)
        if type(iterations) is not int or not 1 <= iterations <= 8 or type(duration) is not int or not 1 <= duration <= 90000:
            raise ValueError("Agent run bounds exceed the 8-iteration/90-second ceiling")
        preference = inputs.get("observation_preference") or "semantic-first"
        if preference not in ("semantic-first", "image-first", "semantic-only", "image-only"):
            raise ValueError("Unsupported observation_preference")
        requested_source = inputs.get("ai_source", "local")
        spend_limit = inputs.get("ai_max_spend_micros")
        if requested_source not in ("local", "own-key", "vrooli-credits"):
            raise ValueError("ai_source must be local, own-key, or vrooli-credits")
        if requested_source == "vrooli-credits" and (type(spend_limit) is not int or spend_limit <= 0):
            raise ValueError("vrooli-credits requires a positive total ai_max_spend_micros ceiling")
        if spend_limit is not None and (type(spend_limit) is not int or spend_limit <= 0):
            raise ValueError("ai_max_spend_micros must be a positive integer when supplied")
    if inputs.get("flow") and inputs.get("flow_id"):
        raise ValueError("Select a candidate or a saved flow, not both")
    if is_agent and (inputs.get("flow") or inputs.get("flow_id")):
        raise ValueError("Choose either a bounded agent goal or a flow")
    if inputs.get("flow_id") and (type(inputs.get("version")) is not int or inputs["version"] < 1):
        raise ValueError("Saved flow requires an exact positive revision")
    identity = learn.task(operation="device-control.do-task", key=task_key)
    envelope["phase"] = "collect"
    with learn.step("find") as find_step:
        prepare_inputs = {"device": inputs["device"], "include_flows": not is_agent}
        if not is_agent:
            prepare_inputs["context_key"] = inputs["context_key"]
        prepared = program.child_envelope(lib.device_control.prepare_task(**prepare_inputs))
        find_step.outcome((prepared.get("signals") or {}).get("outcome", "unknown"), prepared.get("evidence", []))
    if prepared.get("status") != "ok":
        prepared_signals = dict(prepared.get("signals") or {})
        prepared_signals.setdefault("outcome", "unknown")
        envelope.update(status=prepared.get("status", "failed"), signals=prepared_signals,
                        errors=prepared.get("errors", []), evidence=prepared.get("evidence", []))
    elif is_agent:
        device_id = prepared["signals"]["device_id"]
        envelope["phase"] = "act"
        with learn.step("agent") as agent_step:
            result_handle = device_control.agent.start(
                goal=inputs["goal"], device_id=device_id, actor=inputs["actor"], skill_available=True,
                dry_run=bool(inputs.get("dry_run", False)),
                expect_selected=inputs.get("expect_selected", ""),
                expect_foreground_package=inputs.get("expect_foreground_package", ""),
                expect_screen_state=inputs.get("expect_screen_state", ""),
                planning_mode=inputs.get("planning_mode", "automatic"),
                observation_preference=preference,
                ai_source=inputs.get("ai_source", "local"),
                ai_max_spend_micros=inputs.get("ai_max_spend_micros", 0),
                max_iterations=inputs.get("max_iterations", 8), max_duration_ms=inputs.get("max_duration_ms", 90000))
            rows = result_handle.head(1)
            if not rows or not isinstance(rows[0], dict):
                raise RuntimeError("Agent binding returned no structured run")
            record = rows[0].get("agent", rows[0])
            if not isinstance(record, dict):
                raise RuntimeError("Agent binding returned an invalid run")
            run_id = str(record.get("id", ""))
            state = str(record.get("state", ""))
            duration_ms = nonnegative_int_measurement(record, "duration_ms")
            planner_calls = nonnegative_int_measurement(record, "planner_calls")
            action_attempts = nonnegative_int_measurement(record, "action_attempts")
            action_completions = nonnegative_int_measurement(record, "action_completions")
            inference_source = str(record.get("inference_source", "")).strip() or "unknown"
            inference_calls = inference_summary(record.get("inference_calls"))
            stage_metrics = stage_metrics_summary(record.get("stage_metrics"))
            inference_call_count = len(inference_calls) if inference_calls is not None else None
            requested_source = inputs.get("ai_source", "local")
            source_policy_verified = None
            source_violation = False
            if inference_calls is not None and inference_source != "unknown":
                reported_sources = [call.get("ai_source") for call in inference_calls]
                if inference_calls:
                    source_violation = inference_source.strip().lower() != requested_source or any(
                        isinstance(source, str) and source.strip().lower() != requested_source for source in reported_sources
                    )
                    if all(isinstance(source, str) for source in reported_sources):
                        source_policy_verified = not source_violation
                elif requested_source == "local":
                    source_policy_verified = inference_source.strip().lower() == "local"
                    source_violation = not source_policy_verified
            run_result = record.get("result") if isinstance(record.get("result"), dict) else {}
            owner_assertion_passed = state == "completed" and run_result.get("disposition") == "passed" and record.get("goal_verified") is True
            passed = owner_assertion_passed
            if source_violation:
                passed = False
            run_evidence = []
            for reference in (run_result.get("evidence") or [])[:9]:
                if isinstance(reference, dict) and reference.get("id"):
                    run_evidence.append("evidence:" + str(reference["id"])[:180])
            if run_id:
                run_evidence.insert(0, "agent-run:" + run_id)
            outcome = "verified_success" if passed else ("failed" if state in ("failed", "cancelled") else "unknown")
            if source_violation:
                outcome = "failed"
                status = "failed"
                run_errors = [{"class": "source_policy_violation", "where": "act", "detail": "Device Control reported an inference source different from the requested source"}]
            elif passed and source_policy_verified is not True:
                outcome = "unknown"
                status = "partial"
                run_errors = [{"class": "source_evidence_unknown", "where": "act", "detail": "Device Control did not provide evidence for the requested inference source"}]
            else:
                status = "ok" if passed else ("failed" if outcome == "failed" else "partial")
                run_errors = [] if passed else [{"class": "agent_not_verified", "where": "act", "detail": "Owner agent did not pass the independent terminal assertion"}]
            agent_step.outcome(outcome, run_evidence)
        envelope.update(status=status, signals={"outcome": outcome, "device_id": device_id, "agent_run_id": run_id,
            "agent_state": state, "goal_verified": owner_assertion_passed, "duration_ms": duration_ms,
            "planner_calls": planner_calls, "action_attempts": action_attempts, "inference_source": inference_source,
            "inference_source_policy_verified": source_policy_verified,
            "action_completions": action_completions, "inference_calls": inference_calls,
            "inference_call_count": inference_call_count, "stage_metrics": stage_metrics},
            evidence=run_evidence[:10], errors=run_errors)
    elif not inputs.get("flow_id") and not inputs.get("flow"):
        envelope.update(status="partial", signals={**prepared.get("signals", {}), "outcome": "unknown"},
                        errors=[{"class": "selection_required", "where": "collect",
                                 "detail": "Select a saved flow and revision or supply an assertion-bearing candidate"}])
        flows = envelope["signals"].get("flows", [])
        options = [str(f["id"]) + "@" + str(f["version"]) for f in flows if f.get("id") and f.get("version")]
        if options:
            choice = learn.choose(options, options[0])
            envelope["signals"]["recommended_flow"] = choice["selected_id"]
            envelope["signals"]["learning"] = choice["learning"]
    else:
        device_id = prepared["signals"]["device_id"]
        envelope["phase"] = "act"
        step_name = "replay" if inputs.get("flow_id") else "author"
        with learn.step(step_name) as flow_step:
            if inputs.get("flow_id"):
                child = program.child_envelope(lib.device_control.replay_flow(
                    device_id=device_id, context_key=inputs["context_key"], actor=inputs["actor"],
                    flow_id=inputs["flow_id"], version=inputs["version"]))
            else:
                child = program.child_envelope(lib.device_control.author_flow(
                    device_id=device_id, context_key=inputs["context_key"], actor=inputs["actor"],
                    flow=inputs["flow"]))
            flow_step.outcome((child.get("signals") or {}).get("outcome", "unknown"), child.get("evidence", []))
        envelope.update(status=child.get("status", "failed"),
                        signals={**child.get("signals", {}), "device_id": device_id},
                        evidence=child.get("evidence", [])[:10], errors=child.get("errors", [])[:5])
        # Child programs establish completed assertions, not command acknowledgement.
        envelope["signals"]["outcome"] = child.get("signals", {}).get("outcome", "unknown")
        if envelope["status"] != "ok" and envelope["signals"]["outcome"] == "verified_success":
            # An incomplete or malformed child cannot authorize a positive learning outcome.
            envelope["signals"]["outcome"] = "unknown"
        envelope["signals"].setdefault("learning", {}).setdefault("measurements", {})["reused_workflow"] = bool(inputs.get("flow_id"))
        if envelope["status"] == "ok" and envelope["signals"]["outcome"] == "verified_success":
            flow_id = child.get("signals", {}).get("flow_id", inputs.get("flow_id", ""))
            version = child.get("signals", {}).get("version", inputs.get("version", 0))
            if flow_id and version:
                learn.note("preference", {"option_id": str(flow_id) + "@" + str(version)})
except Exception as exc:
    envelope["errors"].append({"class": "invalid_input" if isinstance(exc, ValueError) else "operation_unavailable",
                               "where": envelope["phase"], "detail": str(exc)[:160]})
    envelope["status"] = "failed" if isinstance(exc, ValueError) else "unavailable"
envelope["phase"] = "report"
envelope["signals"].setdefault("learning", {}).update({"attempt_id": identity.get("attempt_id"), "task_id": identity.get("task_id"),
    "feedback_ref": learn.result("task")})
status = envelope["signals"].get("outcome", "unknown")
earlier = report_inputs.get("advice_attempt_id", "")
if earlier and status in ("verified_success", "failed") and envelope["evidence"]:
    envelope["signals"]["learning"]["feedback"] = learn.feedback(earlier, "supported" if status == "verified_success" else "contradicted", envelope["evidence"][:20])
measurements = {"reused_workflow": bool(report_inputs.get("flow_id"))}
if is_agent and envelope.get("signals", {}).get("agent_run_id"):
    measurements.update({"agent_run_id": envelope["signals"]["agent_run_id"],
        "duration_ms": envelope["signals"].get("duration_ms"),
        "planner_calls": envelope["signals"].get("planner_calls"),
        "inference_source": envelope["signals"].get("inference_source", "unknown"),
        "inference_source_policy_verified": envelope["signals"].get("inference_source_policy_verified"),
        "inference_calls": envelope["signals"].get("inference_calls", []),
        "inference_call_count": envelope["signals"].get("inference_call_count"),
        "stage_metrics": envelope["signals"].get("stage_metrics"),
        "action_attempts": envelope["signals"].get("action_attempts"),
        "action_completions": envelope["signals"].get("action_completions")})
learn.outcome(status if status in ("verified_success", "failed", "unavailable", "unknown") else "unknown",
              envelope["evidence"] if status == "verified_success" else [], measurements=measurements)
print(json.dumps(envelope))
