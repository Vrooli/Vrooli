"""Run a browser assertion before the selected Device Control device operation."""

import json
import time
from urllib.parse import urlsplit

inputs = program.inputs()
work = {}
envelope = program.envelope("program-runtime.cross-surface-task", "1", inputs={})
envelope["signals"] = {
    "outcome": "unknown",
    "browser_assertion_passed": False,
    "browser_state": "unknown",
    "browser_instruction_count": 0,
    "browser_navigation_id": None,
    "browser_final_path_verified": None,
    "browser_source_policy_verified": None,
    "browser_inference_call_count": None,
    "browser_model_calls": None,
    "browser_input_tokens": None,
    "browser_output_tokens": None,
    "browser_cost_micros": None,
    "browser_cost_provenance": "unknown",
    "browser_credits_charged": None,
    "browser_accounting_status": "unknown",
    "browser_observation_stages": None,
    "browser_modalities": None,
    "device_run_id": None,
    "device_state": None,
    "device_preflight": None,
    "device_assertion_passed": False,
    "device_local_source_verified": None,
    "device_source_policy_verified": None,
    "browser_stage_ms": None,
    "device_validate_stage_ms": None,
    "device_stage_ms": None,
    "device_inference_call_count": None,
    "device_model_calls": None,
    "device_input_tokens": None,
    "device_output_tokens": None,
    "device_cost_micros": None,
    "device_cost_provenance": "unknown",
    "device_credits_charged": None,
    "device_accounting_status": "unknown",
    "device_modalities": None,
    "device_inference_roles": None,
    "device_inference_sources": None,
    "device_privacy_classes": None,
    "device_stage_metrics": None,
}


def field(value, name, default=None):
    if isinstance(value, dict):
        return value.get(name, default)
    return getattr(value, name, default)


def utf8_size(value):
    try:
        return len(value.encode("utf-8"))
    except UnicodeError:
        return None


def stage_metrics_summary(value):
    """Retain bounded Device Control policy and timing evidence only."""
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


def browser_vision_evidence(steps, requested_source):
    """Return bounded modality, source and billing evidence; never copy page content."""
    if not isinstance(steps, list) or len(steps) > 25:
        return None, None, None
    calls = []
    receipts = []
    stages = []
    modalities = []
    markers_complete = True
    modality_evidence_complete = True
    for index, step in enumerate(steps):
        if not isinstance(step, dict) or type(step.get("inferenceAttempted")) is not bool:
            markers_complete = False
            continue
        stage = {"step_index": index}
        for source, target, limit in (("observationMode", "mode", 80),
                                      ("observationSelection", "selection", 80),
                                      ("observationReason", "reason", 160)):
            value = step.get(source)
            if value is not None:
                if not isinstance(value, str):
                    return None, None, None
                stage[target] = value[:limit]
        for source, target in (("observationMs", "observation_ms"), ("inferenceMs", "inference_ms")):
            value = step.get(source)
            if value is not None:
                if type(value) is not int or value < 0:
                    return None, None, None
                stage[target] = value
        stages.append(stage)
        if step["inferenceAttempted"]:
            receipt = step.get("inferenceReceipt")
            if not isinstance(receipt, dict) or not isinstance(receipt.get("source"), str):
                markers_complete = False
                continue
            source = receipt["source"].strip().lower()
            calls.append(source)
            receipts.append(receipt)
            selection = step.get("observationSelection")
            if not isinstance(selection, str):
                modality_evidence_complete = False
            call_modalities = ["task_goal", "conversation_history"]
            if isinstance(selection, str):
                if "accessibility" in selection:
                    call_modalities.append("dom_interactive_elements")
                if "image" in selection:
                    call_modalities.append("page_screenshot")
                for modality in call_modalities:
                    if modality not in modalities:
                        modalities.append(modality)
        elif step.get("inferenceReceipt") is not None:
            markers_complete = False
    provider_calls = [receipt.get("providerCallsMade") for receipt in receipts]
    provider_calls_complete = all(type(value) is int and value >= 0 for value in provider_calls)
    provider_call_count = sum(provider_calls) if provider_calls_complete else None
    if requested_source == "local" and markers_complete and not calls:
        verified = True
    elif markers_complete and calls and all(source == requested_source for source in calls):
        if requested_source == "local":
            verified = True
        elif provider_call_count is None:
            verified = None
        else:
            verified = provider_call_count > 0
    else:
        verified = None

    input_tokens = [receipt.get("inputTokens") for receipt in receipts]
    output_tokens = [receipt.get("outputTokens") for receipt in receipts]
    costs = [receipt.get("costMicros") for receipt in receipts]
    provider_reported = all(
        receipt.get("costProvenance") == "USAGE_PROVENANCE_PROVIDER_REPORTED"
        and isinstance(cost, (int, str))
        and str(cost).isdigit()
        for receipt, cost in zip(receipts, costs)
    )
    if provider_call_count == 0 and provider_calls_complete:
        cost_micros, cost_provenance = 0, "no_provider_calls"
    elif receipts and provider_reported and len(costs) == len(receipts):
        cost_micros, cost_provenance = sum(int(cost) for cost in costs), "provider_reported"
    elif any(receipt.get("costProvenance") not in (None, "", "USAGE_PROVENANCE_UNKNOWN") for receipt in receipts):
        cost_micros, cost_provenance = None, "mixed"
    else:
        cost_micros, cost_provenance = None, "unknown"

    charged = [receipt.get("creditsCharged") for receipt in receipts]
    settled = all(
        receipt.get("accountingStatus") == "settled"
        and isinstance(value, (int, str))
        and str(value).isdigit()
        for receipt, value in zip(receipts, charged)
    )
    if provider_call_count == 0 and provider_calls_complete:
        credits_charged, accounting_status = 0, "no_provider_calls"
    elif requested_source == "vrooli-credits" and receipts and settled and len(charged) == len(receipts):
        credits_charged, accounting_status = sum(int(value) for value in charged), "settled"
    elif any(receipt.get("accountingStatus") not in (None, "", "unknown") for receipt in receipts):
        credits_charged, accounting_status = None, "pending_or_mixed"
    else:
        credits_charged, accounting_status = None, "unknown"

    def token_total(values):
        if not values or not all(isinstance(value, (int, str)) and str(value).isdigit() for value in values):
            return None
        return sum(int(value) for value in values)

    proven_modalities = (modalities or None) if markers_complete and modality_evidence_complete else None
    proven_stages = stages if markers_complete and len(stages) == len(steps) else None
    return {
        "stages": proven_stages,
        "modalities": proven_modalities,
        "call_count": len(calls) if markers_complete else None,
        "model_calls": provider_call_count if provider_calls_complete else None,
        "input_tokens": token_total(input_tokens),
        "output_tokens": token_total(output_tokens),
        "cost_micros": cost_micros,
        "cost_provenance": cost_provenance,
        "credits_charged": credits_charged,
        "accounting_status": accounting_status,
    }, verified, any(source != requested_source for source in calls)


def valid_browser_postconditions(conditions):
    modes = {"exists", "text_equals", "text_contains", "count_equals", "ASSERTION_MODE_EXISTS"}
    if not isinstance(conditions, list) or not 1 <= len(conditions) <= 16:
        return False
    for item in conditions:
        if not isinstance(item, dict):
            return False
        if any(key not in ("selector", "mode", "expected") for key in item):
            return False
        selector, mode = item.get("selector"), item.get("mode")
        if not isinstance(selector, str) or not selector.strip() or utf8_size(selector) is None or utf8_size(selector) > 1024:
            return False
        if not isinstance(mode, str) or mode not in modes:
            return False
        expected = item.get("expected", "")
        if not isinstance(expected, str) or utf8_size(expected) is None or utf8_size(expected) > 4096:
            return False
        if mode in ("text_equals", "text_contains"):
            if "expected" not in item:
                return False
        if mode == "count_equals":
            if not 1 <= len(expected) <= 15 or any(char < "0" or char > "9" for char in expected):
                return False
    return True


def device_preflight_summary(value):
    if not isinstance(value, dict):
        return None
    result = {}
    for name in ("device_id", "health", "transport"):
        item = value.get(name)
        if item is not None:
            if not isinstance(item, str):
                return None
            result[name] = item[:128]
    capabilities = value.get("capabilities")
    if capabilities is not None:
        if not isinstance(capabilities, list) or len(capabilities) > 20:
            return None
        result["capability_count"] = len(capabilities)
    flow_count = value.get("flow_count")
    if flow_count is not None:
        if type(flow_count) is not int or flow_count < 0:
            return None
        result["flow_count"] = flow_count
    return result or None


def step_validate():
    if not isinstance(inputs, dict):
        envelope["errors"].append({"class": "invalid_input", "where": "validate", "detail": "Object inputs required"})
        return "report"
    string_limits = {"device_id": 512, "actor": 256, "device_goal": 4096}
    for name, limit in string_limits.items():
        value = inputs.get(name)
        size = utf8_size(value) if isinstance(value, str) else None
        if not isinstance(value, str) or not value.strip() or size is None or size > limit:
            envelope["errors"].append({"class": "invalid_input", "where": "validate", "detail": name + " must be a non-empty string within its byte limit"})
            return "report"
    browser_mode = inputs.get("browser_mode", "typed-actions")
    if browser_mode not in ("typed-actions", "vision-navigation"):
        envelope["errors"].append({"class": "invalid_input", "where": "validate", "detail": "browser_mode must be typed-actions or vision-navigation"})
        return "report"
    if browser_mode == "typed-actions":
        if inputs.get("browser_expected_path", "") not in ("", None):
            envelope["errors"].append({"class": "invalid_input", "where": "validate", "detail": "browser_expected_path applies only to vision-navigation"})
            return "report"
        if inputs.get("browser_effect_policy", "explicit") != "explicit":
            envelope["errors"].append({"class": "invalid_input", "where": "validate", "detail": "browser_effect_policy applies only to vision-navigation"})
            return "report"
        session_id = inputs.get("browser_session_id")
        if not isinstance(session_id, str) or not session_id.strip() or utf8_size(session_id) is None or utf8_size(session_id) > 256:
            envelope["errors"].append({"class": "invalid_input", "where": "validate", "detail": "typed-actions requires browser_session_id within 256 bytes"})
            return "report"
        instructions = inputs.get("browser_instructions")
        if not isinstance(instructions, list) or not 1 <= len(instructions) <= 25:
            envelope["errors"].append({"class": "invalid_input", "where": "validate", "detail": "browser_instructions must contain 1..25 typed instructions"})
            return "report"
        for index, instruction in enumerate(instructions):
            if not isinstance(instruction, dict) or type(instruction.get("instruction_index")) is not int or instruction["instruction_index"] != index or not isinstance(instruction.get("action"), dict):
                envelope["errors"].append({"class": "invalid_input", "where": "validate", "detail": "Each instruction needs its zero-based index and a typed action"})
                return "report"
        try:
            encoded_instructions = json.dumps(instructions, ensure_ascii=False, separators=(",", ":")).encode("utf-8")
        except (TypeError, ValueError, UnicodeError):
            envelope["errors"].append({"class": "invalid_input", "where": "validate", "detail": "browser_instructions must be JSON-compatible"})
            return "report"
        if len(encoded_instructions) > 32768:
            envelope["errors"].append({"class": "invalid_input", "where": "validate", "detail": "browser_instructions exceed the 32768-byte plan limit"})
            return "report"
        if instructions[-1]["action"].get("type") != "ACTION_TYPE_ASSERT":
            envelope["errors"].append({"class": "invalid_input", "where": "validate", "detail": "The final browser instruction must be an assertion"})
            return "report"
    else:
        session_id = inputs.get("browser_session_id")
        prompt = inputs.get("browser_prompt")
        if not isinstance(session_id, str) or not session_id.strip() or utf8_size(session_id) is None or utf8_size(session_id) > 256 or not isinstance(prompt, str) or not prompt.strip():
            envelope["errors"].append({"class": "invalid_input", "where": "validate", "detail": "vision-navigation requires browser_session_id within 256 bytes and a browser_prompt"})
            return "report"
        browser_model = inputs.get("browser_model", "local_first")
        ai_source = inputs.get("ai_source", "local")
        if browser_model not in ("local_first", "remote_only") or (ai_source == "local" and browser_model != "local_first") or (ai_source in ("own-key", "vrooli-credits") and browser_model != "remote_only"):
            envelope["errors"].append({"class": "invalid_input", "where": "validate", "detail": "browser_model must be local_first for local inference or remote_only for a remote source"})
            return "report"
        conditions = inputs.get("browser_postconditions")
        if not valid_browser_postconditions(conditions):
            envelope["errors"].append({"class": "invalid_input", "where": "validate", "detail": "vision-navigation requires 1..16 typed browser_postconditions"})
            return "report"
        expected_path = inputs.get("browser_expected_path", "")
        if not isinstance(expected_path, str) or utf8_size(expected_path) is None or utf8_size(expected_path) > 2048:
            envelope["errors"].append({"class": "invalid_input", "where": "validate", "detail": "browser_expected_path must be a path within 2048 UTF-8 bytes"})
            return "report"
        if expected_path:
            if (not expected_path.startswith("/") or expected_path.startswith("//") or
                    any(char in expected_path for char in "?#\\") or
                    any(ord(char) < 0x20 for char in expected_path)):
                envelope["errors"].append({"class": "invalid_input", "where": "validate", "detail": "browser_expected_path must be an absolute URL path without query or fragment"})
                return "report"
        if utf8_size(prompt) is None or utf8_size(prompt) > 4096:
            envelope["errors"].append({"class": "invalid_input", "where": "validate", "detail": "browser_prompt exceeds its size limit"})
            return "report"
        if inputs.get("browser_effect_policy", "explicit") not in ("explicit", "read_only"):
            envelope["errors"].append({"class": "invalid_input", "where": "validate", "detail": "Unsupported browser_effect_policy"})
            return "report"
        browser_steps = inputs.get("browser_max_steps", 10)
        browser_wait = inputs.get("browser_wait_millis", 90000)
        if type(browser_steps) is not int or not 1 <= browser_steps <= 25 or type(browser_wait) is not int or not 0 <= browser_wait <= 120000:
            envelope["errors"].append({"class": "invalid_input", "where": "validate", "detail": "browser_max_steps must be 1..25 and browser_wait_millis 0..120000"})
            return "report"
        if inputs.get("browser_observation_mode", "available") not in ("available", "hybrid", "accessibility-first", "accessibility-only", "image-only", "text-only"):
            envelope["errors"].append({"class": "invalid_input", "where": "validate", "detail": "Unsupported browser_observation_mode"})
            return "report"
    for name in ("expect_selected", "expect_foreground_package", "expect_screen_state"):
        value = inputs.get(name, "")
        if not isinstance(value, str) or utf8_size(value) is None or utf8_size(value) > 1024:
            envelope["errors"].append({"class": "invalid_input", "where": "validate", "detail": name + " must be a string within 1024 bytes"})
            return "report"
    assertions = [name for name in ("expect_selected", "expect_foreground_package", "expect_screen_state") if inputs.get(name, "").strip()]
    if len(assertions) != 1:
        envelope["errors"].append({"class": "invalid_input", "where": "validate", "detail": "Device goal requires exactly one independent terminal assertion"})
        return "report"
    if type(inputs.get("device_dry_run")) is not bool:
        envelope["errors"].append({"class": "invalid_input", "where": "validate", "detail": "device_dry_run must be explicitly true or false; it applies only to Device Control"})
        return "report"
    if inputs.get("planning_mode", "automatic") not in ("automatic", "decide_accurate_controller"):
        envelope["errors"].append({"class": "invalid_input", "where": "validate", "detail": "Unsupported device planning mode"})
        return "report"
    if inputs.get("observation_preference", "semantic-first") not in ("semantic-first", "image-first", "semantic-only", "image-only"):
        envelope["errors"].append({"class": "invalid_input", "where": "validate", "detail": "Unsupported device observation preference"})
        return "report"
    ai_source = inputs.get("ai_source", "local")
    max_spend = inputs.get("ai_max_spend_micros")
    if ai_source not in ("local", "own-key", "vrooli-credits") or (ai_source != "local" and (type(max_spend) is not int or max_spend <= 0 or max_spend > 9223372036854775807)):
        envelope["errors"].append({"class": "invalid_input", "where": "validate", "detail": "ai_source must be local, own-key, or vrooli-credits; remote sources require a positive int64 run spend ceiling"})
        return "report"
    iterations = inputs.get("max_iterations", 8)
    duration = inputs.get("max_duration_ms", 90000)
    if type(iterations) is not int or not 1 <= iterations <= 8 or type(duration) is not int or not 1 <= duration <= 90000:
        envelope["errors"].append({"class": "invalid_input", "where": "validate", "detail": "Device agent bounds exceed 8 iterations or 90 seconds"})
        return "report"
    return "browser"


def step_browser():
    envelope["phase"] = "collect"
    started = time.perf_counter()
    browser_source_violation = False
    try:
        if inputs.get("browser_mode", "typed-actions") == "vision-navigation":
            started_handle = device_control.browser.vision_navigation.start(
                session=inputs["browser_session_id"], prompt=inputs["browser_prompt"],
                max_steps=inputs.get("browser_max_steps", 10), model=inputs.get("browser_model", "local_first"), navigator="playwright",
                observation_mode=inputs.get("browser_observation_mode", "available"),
                ai_source=inputs.get("ai_source", "local"),
                max_spend_micros=inputs.get("ai_max_spend_micros", 0),
                postconditions=inputs["browser_postconditions"], effect_policy=inputs.get("browser_effect_policy", "explicit"),
            )
            started_meta = started_handle.meta()
            navigation_id = started_meta.get("navigationId") if isinstance(started_meta, dict) else None
            if not isinstance(navigation_id, str) or not navigation_id.strip() or utf8_size(navigation_id) is None or utf8_size(navigation_id) > 128:
                raise RuntimeError("Device Control returned no navigation identifier")
            navigation_id = navigation_id.strip()
            envelope["signals"]["browser_navigation_id"] = str(navigation_id)[:128]
            envelope["evidence"].append("browser-navigation:" + str(navigation_id)[:128])
            status_handle = device_control.browser.vision_navigation.status(
                navigation_id=navigation_id, wait_millis=inputs.get("browser_wait_millis", 90000),
            )
            status_meta = status_handle.meta()
            status_steps = status_handle.head(25)
            if not isinstance(status_meta, dict) or not isinstance(status_meta.get("status"), str) or not isinstance(status_steps, list) or len(status_steps) > 25 or not all(isinstance(step, dict) for step in status_steps):
                raise RuntimeError("Device Control returned no structured navigation status")
            response = {"status": status_meta["status"], "verifiedSuccess": status_meta.get("verifiedSuccess") is True, "steps": status_steps}
            expected_path = inputs.get("browser_expected_path", "")
            if expected_path:
                final_url = status_meta.get("finalUrl")
                final_path_verified = False
                if isinstance(final_url, str):
                    try:
                        parsed_final_url = urlsplit(final_url)
                        final_path_verified = (
                            parsed_final_url.scheme in ("http", "https") and
                            bool(parsed_final_url.netloc) and
                            parsed_final_url.path == expected_path
                        )
                    except ValueError:
                        final_path_verified = False
                response["finalPathVerified"] = final_path_verified
            evidence, source_verified, source_violation = browser_vision_evidence(response.get("steps"), inputs.get("ai_source", "local"))
            if evidence is not None:
                envelope["signals"]["browser_observation_stages"] = evidence["stages"]
                envelope["signals"]["browser_modalities"] = evidence["modalities"]
                envelope["signals"]["browser_inference_call_count"] = evidence["call_count"]
                for source_key, signal_key in (
                    ("model_calls", "browser_model_calls"),
                    ("input_tokens", "browser_input_tokens"),
                    ("output_tokens", "browser_output_tokens"),
                    ("cost_micros", "browser_cost_micros"),
                    ("cost_provenance", "browser_cost_provenance"),
                    ("credits_charged", "browser_credits_charged"),
                    ("accounting_status", "browser_accounting_status"),
                ):
                    envelope["signals"][signal_key] = evidence[source_key]
            envelope["signals"]["browser_source_policy_verified"] = source_verified
            browser_source_violation = source_violation
            if source_violation:
                envelope["errors"].append({"class": "source_policy_violation", "where": "browser", "detail": "The browser reported an inference source different from the requested source"})
        else:
            handle = browser.run_task(
                session_id=inputs["browser_session_id"],
                instructions=inputs["browser_instructions"],
            )
            response = handle.raw()
            if not isinstance(response, dict):
                raise RuntimeError("Device Control returned no structured task response")
    except Exception as exc:
        envelope["signals"]["browser_stage_ms"] = max(0, int((time.perf_counter() - started) * 1000))
        status, klass = program.classify(exc)
        return program.fail(status, klass, "Owner operation failed; raw error text is withheld", "browser")
    envelope["signals"]["browser_stage_ms"] = max(0, int((time.perf_counter() - started) * 1000))
    browser_source_unverified = False
    if inputs.get("browser_mode", "typed-actions") == "vision-navigation":
        results = field(response, "steps", [])
        if not isinstance(results, list):
            results = []
        expected_path = inputs.get("browser_expected_path", "")
        path_verified = response.get("finalPathVerified") if expected_path else None
        envelope["signals"]["browser_final_path_verified"] = path_verified
        assertion_passed = (
            field(response, "status", "") == "completed" and
            field(response, "verifiedSuccess", False) is True and
            (not expected_path or path_verified is True)
        )
        passed = assertion_passed
        if assertion_passed and browser_source_violation:
            envelope["status"] = "failed"
            passed = False
        elif assertion_passed and envelope["signals"].get("browser_source_policy_verified") is not True:
            envelope["status"] = "partial"
            browser_source_unverified = True
            envelope["errors"].append({"class": "source_evidence_unknown", "where": "browser", "detail": "The browser completed its assertion, but the requested inference source was not proven"})
            passed = False
        envelope["signals"]["browser_state"] = str(field(response, "status", "unknown"))[:64]
        if browser_source_violation or (field(response, "status", "") == "completed" and not assertion_passed) or field(response, "status", "") in ("failed", "aborted", "max_steps_reached", "loop_detected"):
            envelope["signals"]["outcome"] = "failed"
    else:
        results = field(response, "results", [])
        if not isinstance(results, list):
            results = []
        assertion_passed = field(response, "completed", False) is True and len(results) == len(inputs["browser_instructions"])
        for index, result in enumerate(results):
            if field(result, "success", False) is not True or field(result, "instruction_index", index) != index:
                assertion_passed = False
        passed = assertion_passed
        envelope["signals"]["browser_state"] = "completed" if assertion_passed else "partial" if results else "unknown"
        if not assertion_passed and results:
            envelope["signals"]["outcome"] = "failed"
    envelope["signals"]["browser_instruction_count"] = len(results)
    envelope["signals"]["browser_assertion_passed"] = assertion_passed
    evidence_kind = "browser-navigation-steps" if inputs.get("browser_mode", "typed-actions") == "vision-navigation" else "browser-instructions"
    envelope["evidence"].append(evidence_kind + ":" + str(len(results)))
    if not passed:
        if browser_source_violation:
            envelope["status"] = "failed"
        elif not browser_source_unverified:
            envelope["status"] = "partial" if results else "failed"
            envelope["errors"].append({"class": "agent_not_verified", "where": "browser", "detail": "The browser did not complete every instruction and the terminal assertion"})
        return "report"
    return "prepare_device"


def step_prepare_device():
    envelope["phase"] = "collect"
    started = time.perf_counter()
    try:
        prepared_handle = lib.device_control.prepare_task(
            device=inputs["device_id"], include_flows=False,
        )
        prepared = program.child_envelope(prepared_handle, where="device_validate")
    except Exception as exc:
        envelope["signals"]["device_validate_stage_ms"] = max(0, int((time.perf_counter() - started) * 1000))
        status, klass = program.classify(exc)
        return program.fail(status, klass, "Owner operation failed; raw error text is withheld", "device_validate")
    envelope["signals"]["device_validate_stage_ms"] = max(0, int((time.perf_counter() - started) * 1000))
    if isinstance(prepared, dict):
        envelope["signals"]["device_preflight"] = device_preflight_summary(prepared.get("signals"))
        if isinstance(prepared.get("evidence"), list):
            envelope["evidence"].extend(prepared["evidence"])
        envelope["evidence"].append({"artifact": prepared_handle.meta()})
    if not isinstance(prepared, dict) or prepared.get("status") != "ok":
        if isinstance(prepared, dict):
            envelope["status"] = prepared.get("status") if prepared.get("status") in ("refused", "unavailable", "partial", "failed") else "failed"
            if isinstance(prepared.get("errors"), list):
                envelope["errors"].extend(prepared["errors"])
        if not envelope["errors"]:
            envelope["errors"].append({"class": "device_target_unavailable", "where": "device_validate", "detail": "Device Control could not resolve the requested target"})
        return "report"
    signals = prepared.get("signals")
    resolved = signals.get("device_id") if isinstance(signals, dict) else None
    if not isinstance(resolved, str) or resolved != inputs["device_id"]:
        envelope["errors"].append({"class": "device_target_unavailable", "where": "device_validate", "detail": "Device Control did not confirm the exact requested target ID"})
        return "report"
    work["device_id"] = resolved
    envelope["evidence"].append("device-target-resolved")
    return "device"


def step_device():
    envelope["phase"] = "act"
    started = time.perf_counter()
    try:
        handle = device_control.agent.start(
            goal=inputs["device_goal"],
            device_id=work["device_id"],
            actor=inputs["actor"],
            skill_available=True,
            dry_run=inputs["device_dry_run"],
            expect_selected=inputs.get("expect_selected", ""),
            expect_foreground_package=inputs.get("expect_foreground_package", ""),
            expect_screen_state=inputs.get("expect_screen_state", ""),
            planning_mode=inputs.get("planning_mode", "automatic"),
            observation_preference=inputs.get("observation_preference", "semantic-first"),
            ai_source=inputs.get("ai_source", "local"),
            ai_max_spend_micros=inputs.get("ai_max_spend_micros", 0),
            max_iterations=inputs.get("max_iterations", 8),
            max_duration_ms=inputs.get("max_duration_ms", 90000),
        )
        rows = handle.head(1)
        if not rows or not isinstance(rows[0], dict):
            raise RuntimeError("Device Control returned no structured run")
        record = field(rows[0], "agent", rows[0])
        if not isinstance(record, dict):
            raise RuntimeError("Device Control returned an invalid run")
    except Exception as exc:
        envelope["signals"]["device_stage_ms"] = max(0, int((time.perf_counter() - started) * 1000))
        status, klass = program.classify(exc)
        return program.fail(status, klass, "Owner operation failed; raw error text is withheld", "device")
    envelope["signals"]["device_stage_ms"] = max(0, int((time.perf_counter() - started) * 1000))
    run_id = str(record.get("id", ""))[:128]
    state = str(record.get("state", ""))[:64]
    result = record.get("result") if isinstance(record.get("result"), dict) else {}
    assertion_passed = state == "completed" and result.get("disposition") == "passed" and record.get("goal_verified") is True
    passed = assertion_passed
    envelope["signals"]["device_stage_metrics"] = stage_metrics_summary(record.get("stage_metrics"))
    calls = record.get("inference_calls")
    source_violation = False
    if isinstance(calls, list) and len(calls) <= 32 and all(isinstance(call, dict) for call in calls):
        envelope["signals"]["device_inference_call_count"] = len(calls)
        for source_field, output_field in (("provider_calls_made", "device_model_calls"), ("input_tokens", "device_input_tokens"), ("output_tokens", "device_output_tokens")):
            values = [call.get(source_field) for call in calls]
            if all(type(value) is int and value >= 0 for value in values):
                envelope["signals"][output_field] = sum(values)
        proven_costs = [call.get("cost_micros") for call in calls]
        proven = all(call.get("cost_provenance") == "USAGE_PROVENANCE_PROVIDER_REPORTED" and type(cost) is int and cost >= 0 for call, cost in zip(calls, proven_costs))
        any_cost = any(call.get("cost_provenance") not in (None, "", "USAGE_PROVENANCE_UNKNOWN") for call in calls)
        requested_source = inputs.get("ai_source", "local")
        if not calls:
            envelope["signals"].update({"device_model_calls": 0, "device_input_tokens": 0, "device_output_tokens": 0, "device_cost_micros": 0, "device_cost_provenance": "no_provider_calls", "device_credits_charged": 0, "device_accounting_status": "no_provider_calls", "device_modalities": [], "device_inference_roles": [], "device_inference_sources": [], "device_privacy_classes": [], "device_local_source_verified": requested_source == "local", "device_source_policy_verified": requested_source == "local"})
        else:
            envelope["signals"]["device_cost_provenance"] = "provider_reported" if proven else "mixed" if any_cost else "unknown"
            if proven:
                envelope["signals"]["device_cost_micros"] = sum(proven_costs)
            charged = [call.get("credits_charged") for call in calls]
            settled = all(call.get("accounting_status") == "settled" and type(value) is int and value >= 0 for call, value in zip(calls, charged))
            if requested_source == "vrooli-credits" and settled and len(charged) == len(calls):
                envelope["signals"]["device_credits_charged"] = sum(charged)
                envelope["signals"]["device_accounting_status"] = "settled"
            elif any(call.get("accounting_status") not in (None, "", "unknown") for call in calls):
                envelope["signals"]["device_accounting_status"] = "pending_or_mixed"
        modalities = []
        modality_evidence_known = True
        for call in calls:
            items = call.get("input_modalities")
            if not isinstance(items, list) or not all(isinstance(item, str) for item in items):
                modality_evidence_known = False
                break
            for item in items:
                if item not in modalities:
                    modalities.append(item[:80])
        if modality_evidence_known:
            envelope["signals"]["device_modalities"] = modalities
        for field_name, output_name in (("role", "device_inference_roles"), ("ai_source", "device_inference_sources"), ("privacy_class", "device_privacy_classes")):
            values = [call.get(field_name) for call in calls]
            if all(isinstance(value, str) for value in values):
                envelope["signals"][output_name] = sorted(set(value[:80] for value in values))
        sources = [call.get("ai_source") for call in calls]
        if all(isinstance(value, str) for value in sources):
            envelope["signals"]["device_local_source_verified"] = all(value.strip().lower() == "local" for value in sources)
            source_matches = all(value.strip().lower() == requested_source for value in sources)
            model_calls = envelope["signals"].get("device_model_calls")
            envelope["signals"]["device_source_policy_verified"] = source_matches and (requested_source == "local" or type(model_calls) is int and model_calls > 0)
            source_violation = not source_matches
    envelope["signals"].update({
        "device_run_id": run_id or None,
        "device_state": state or None,
        "device_assertion_passed": assertion_passed,
    })
    if run_id:
        envelope["evidence"].append("device-agent-run:" + run_id)
    if source_violation:
        passed = False
        envelope["errors"].append({"class": "source_policy_violation", "where": "device", "detail": "Device Control reported a source different from the requested source"})
    elif passed and envelope["signals"]["device_source_policy_verified"] is not True:
        passed = False
        envelope["errors"].append({"class": "source_evidence_unknown", "where": "device", "detail": "Device Control outcome passed, but requested-source evidence was unavailable"})
    envelope["signals"]["outcome"] = "verified_success" if passed else "failed" if state in ("failed", "cancelled") or source_violation else "unknown"
    envelope["status"] = "ok" if passed and envelope["signals"]["device_source_policy_verified"] is True else "failed" if not passed and envelope["signals"]["outcome"] == "failed" else "partial"
    if not assertion_passed and not source_violation:
        envelope["errors"].append({"class": "agent_not_verified", "where": "device", "detail": "Device Control did not pass its independent terminal assertion"})
    return "report"


def step_report():
    envelope["phase"] = "report"
    program.report()
    return None


STATES = {"validate": step_validate, "browser": step_browser, "prepare_device": step_prepare_device, "device": step_device, "report": step_report}
program.run(STATES, "validate")
