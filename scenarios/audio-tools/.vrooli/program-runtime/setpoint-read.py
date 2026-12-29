"""Read the host selector and exercise owner checks without invoking inference."""
inputs = program.inputs()

envelope = {"status": "ok", "phase": "validate", "signals": {}, "errors": [], "evidence": []}

TARGET_REVISION = "portable-voice-v2"
EXCLUDED_ROWS = {"shared-voice-capabilities", "device-qualification"}
DEFAULT_CAPABILITIES = ("stt", "tts", "summarize", "speaker")
MODEL_LIMIT = 128


def row(name, target=None, reading=None, reason="pending_telemetry"):
    return {"row": name, "reading": reading, "target": target, "in_band": None,
            "unavailable": reading is None, "reason": reason}


def read_binding(name, call):
    try:
        value = call()
        envelope["evidence"].append(name)
        return value
    except Exception as exc:
        status, kind = program.classify(exc)
        # Raw provider errors can contain private material; keep only typed metadata.
        envelope["errors"].append({"class": kind, "binding": name, "detail": status})
        return None


def collect_phase():
    jobs = [
        ("audio-tools/stt/engines", lambda: audio_tools.stt.engines().head(17)),
        ("audio-tools/health/show", lambda: audio_tools.health.show().head(9)),
        ("audio-tools/stt/route-evidence", lambda: audio_tools.stt.route_evidence().raw()),
        ("vrooli/scenario/freshness", lambda: vrooli.scenario.freshness(name="audio-tools").raw()),
        ("vrooli/scenario/status", lambda: vrooli.scenario.status(name="audio-tools").raw()),
        ("audio-tools/model/list", lambda: audio_tools.model.list().head(MODEL_LIMIT + 1)),
        ("audio-tools/model/list", lambda: audio_tools.model.list(
            language="en-US", commercial_only=True, only_ready=True).head(MODEL_LIMIT + 1)),
    ]
    for capability in DEFAULT_CAPABILITIES:
        jobs.append(("audio-tools/model/resolve", lambda capability=capability: audio_tools.model.resolve(
            capability=capability, language="en-US", commercial=True).raw()))
    return gather(*[lambda name=name, call=call: read_binding(name, call) for name, call in jobs])


def identifier(value):
    return (isinstance(value, str) and 0 < len(value) <= 128 and value.isascii()
            and all(c.isalnum() or c in "-._:" for c in value))


def sha256(value):
    return isinstance(value, str) and len(value) == 64 and all(c in "0123456789abcdef" for c in value)


def invalid(binding, detail):
    if not any(error["binding"] == binding for error in envelope["errors"]):
        envelope["errors"].append({"class": "ambiguous_response", "binding": binding, "detail": detail})
    return None


def artifact_checks(report):
    checks = report.get("checks") if isinstance(report, dict) else None
    if (not isinstance(checks, list) or not 0 < len(checks) <= 16 or report.get("success") is not True
            or report.get("scenario") != "audio-tools"):
        return invalid("vrooli/scenario/freshness", "invalid artifact inventory")
    artifacts = {}
    stale_inputs = {}
    for check in checks:
        target = check.get("target") if isinstance(check, dict) else None
        if (not isinstance(target, str) or not 0 < len(target) <= 128
                or not all(identifier(part) and part not in (".", "..") for part in target.split("/"))
                or target in artifacts or not isinstance(check.get("stale", False), bool)):
            return invalid("vrooli/scenario/freshness", "invalid artifact check")
        # Protobuf omits false. A false aggregate must agree with every item.
        artifacts[target] = "stale" if check.get("stale") else "fresh"
        if check.get("stale"):
            # Lifecycle also uses "file" for private paths. Only return known build keys.
            key = check.get("file")
            known = ("go_compiler_authority", "go_compiler_closure", "go_invocation", "embedded_source_identity")
            stale_inputs[target] = key if check.get("cause") == "build input changed" and key in known else "other"
    if report.get("stale", False) is not ("stale" in artifacts.values()):
        return invalid("vrooli/scenario/freshness", "inconsistent artifact freshness")
    return artifacts, stale_inputs


def running_build(report):
    scenario = report.get("scenario") if isinstance(report, dict) else None
    runtime = report.get("runtime") if isinstance(report, dict) else None
    build = scenario.get("buildIdentity") if isinstance(scenario, dict) else None
    if (not isinstance(build, str) or not build.startswith("sha256:") or not sha256(build[7:])
            or report.get("success") is not True or scenario.get("name") != "audio-tools"
            or scenario.get("status") != "running" or not isinstance(runtime, dict)
            or runtime.get("status") != "running" or runtime.get("buildIdentity") != build):
        return invalid("vrooli/scenario/status", "missing or inconsistent running build")
    return build


def model_index(records):
    if not isinstance(records, list) or not records or len(records) > MODEL_LIMIT:
        return None
    models = {}
    for item in records:
        key = item.get("id") if isinstance(item, dict) else None
        if (not identifier(key) or key in models or not identifier(item.get("capability"))
                or item.get("commercialUse") not in ("COMMERCIAL_USE_ALLOWED", "COMMERCIAL_USE_DISALLOWED", "COMMERCIAL_USE_UNKNOWN")
                or item.get("readiness") not in ("READINESS_AVAILABLE", "READINESS_CANDIDATE", "READINESS_EXPERIMENTAL", "READINESS_WATCH")
                or not isinstance(item.get("languages"), list) or not item["languages"]
                or not all(identifier(tag) for tag in item["languages"])):
            return None
        models[key] = item
    return models


def commercial_english(model):
    return (model["commercialUse"] == "COMMERCIAL_USE_ALLOWED" and model["readiness"] == "READINESS_AVAILABLE"
            and any(tag.lower().split("-")[0] in ("en", "mul", "und") for tag in model["languages"]))


def registry_checks(records, filtered, resolutions):
    # Exercise the live commercial filter against both eligible records and
    # exclusions from the same registry. No model ranking is implemented here.
    catalog, ready = model_index(records), model_index(filtered)
    if not catalog or not ready:
        return invalid("audio-tools/model/list", "invalid or oversized model inventory")
    expected = {key for key, model in catalog.items() if commercial_english(model)}
    excluded = len(catalog) - len(expected)
    if not expected or not excluded:
        return invalid("audio-tools/model/list", "missing positive or negative catalog controls")
    facts = ("id", "capability", "commercialUse", "readiness", "languages", "defaultEligible", "qualificationStatus")
    matches = set(ready) == expected and all(
        model.get(field) == catalog[key].get(field) for key, model in ready.items() for field in facts)
    if not matches:
        envelope["errors"].append({"class": "model_policy_mismatch", "binding": "audio-tools/model/list",
                                   "detail": "commercial English inventory differs from declarations"})
    defaults = {}
    for capability, response in zip(DEFAULT_CAPABILITIES, resolutions):
        model = response.get("model") if isinstance(response, dict) else None
        key = model.get("id") if isinstance(model, dict) else None
        if not identifier(key):
            defaults[capability] = invalid("audio-tools/model/resolve", "missing resolved model")
            continue
        listed = [entry for entry in ready.values() if entry.get("capability") == capability and entry.get("isDefault") is True]
        consistent = (len(listed) == 1 and key in expected and model.get("defaultEligible") is True
                      and model.get("isDefault") is True and model.get("capability") == capability
                      and all(model.get(field) == listed[0].get(field) == catalog[key].get(field) for field in facts))
        defaults[capability] = {"model_id": key, "matches": consistent}
        if not consistent:
            envelope["errors"].append({"class": "model_policy_mismatch", "binding": "audio-tools/model/resolve",
                                       "detail": capability + " default differs from commercial English declarations"})
    return {"row": "efficient-model-selection", "language": "en-US", "commercial_only": True,
            "catalog_count": len(catalog), "expected_ready": len(expected), "expected_excluded": excluded,
            "filter_matches": matches, "defaults": defaults}


def route_inventory(raw):
    if not isinstance(raw, dict):
        return None
    ids = raw.get("eligibleRouteIds", [])
    selected = raw.get("routeId")
    fallback = raw.get("fallback", False)
    degraded = raw.get("degraded", False)
    digest = raw.get("ruleSha256")
    if (raw.get("job") != "dictate" or not sha256(digest)
            or not isinstance(ids, list) or len(ids) > 128
            or not all(isinstance(s, str) and 0 < len(s) <= 256 for s in
                       ids + [selected, raw.get("platform"), raw.get("condition")])
            or len(set(ids)) != len(ids) or not isinstance(fallback, bool)
            or degraded is not fallback or fallback != (not ids)
            or (not fallback and selected not in ids)):
        return None
    return {"job": "dictate", "platform": raw["platform"], "condition": raw["condition"],
            "rule_sha256": digest, "route_id": selected, "fallback": fallback,
            "degraded": degraded, "eligible_route_ids": ids}


def classify_phase(engines, health, raw, freshness, status, records, filtered, *resolutions):
    outcomes = [
        row("dictation-trust", "OT-P0-001: processed, retained, or explicitly recoverable intervals"),
        row("provider-parity", "OT-P0-002: common provider trust floor"),
        row("speaker-policy", "OT-P0-003: applied/degraded and required-policy fail-closed"),
        row("explicit-routing", "OT-P0-004: explicit local/BYOK/owned route and prior fallback consent"),
        row("interactive-latency", "OT-P0-005: warm click-to-ready p95 ≤ 500 ms; speech-to-visible-partial p95 ≤ 1,000 ms; stop-to-final-tail p95 ≤ 1,000 ms; report cold readiness separately; batch-only is labeled"),
        row("corpus-quality", "OT-P0-006: held-out voice-pilot-en-v1 WER ≤ 10% clean and ≤ 20% at 20 dB and 10 dB SNR; report every accent/noise subgroup and retain failed attempts"),
        row("owned-settlement", "OT-P0-007: adopted voice-stt-delivery-v1 required proof cells pass through shared owners; local/BYOK debit is zero; fixture evidence remains simulated"),
        row("host-portability", "OT-P0-008: qualify the required D1–D6 simulation matrix; D1 CPU/accelerator and constrained D2 select a compatible path or expose explicit unavailability; native claims need matching device evidence"),
        row("private-lifecycle", "OT-P0-009: authorized bounded retention, recovery and metadata-only diagnostics"),
        row("acceptance-integrity", "OT-P0-010: complete current owner receipts; simulation and duration integrity"),
        row("desktop-dictation-parity", "OT-P0-011: supported desktop dictation task completion, insertion, onboarding, permissions, offline use, and recovery parity"),
        row("provider-evidence", "OT-P1-001: provider-neutral persisted evidence"),
        row("mobile-recovery", "OT-P1-002: accessible recovery and diagnostics"),
        row("adapter-maintainability", "OT-P1-003: replaceable shared adapters without consumer duplication"),
        row("shared-voice-capabilities", "OT-P1-004: operation-specific TTS and summarization qualification"),
        row("efficient-model-selection", "OT-P1-005: declared models selected by language, rights, quality, capacity, cost, and fallback"),
        row("advanced-voice-workflows", "OT-P1-006: reusable synthesis, customization, cloning, conversion, separation, wake-word, and duplex workflows"),
        row("standalone-offer-upgrade", "OT-P1-007: standalone $10/month offer, entitlement, payment recovery, cancellation, and bundle upgrade"),
        row("offline-install-lifecycle", "OT-P1-008: supported desktop install/update with offline model provisioning and clean recovery"),
        row("device-qualification", "OT-P2-001: native device qualification evidence"),
    ]
    diagnostics = []
    if engines is None:
        diagnostics.append(row("available-engines", reason="scenario_unreachable" if any(e["class"] == "scenario_unreachable" and e["binding"].endswith("engines") for e in envelope["errors"]) else "unreliable:binding_read_failed"))
    elif len(engines) > 16 or any(not isinstance(e, dict) or not e.get("id") for e in engines):
        diagnostics.append(row("available-engines", reason="unreliable:engine_inventory_shape_or_bound"))
    else:
        diagnostics.append(row("available-engines", reading=sum(e.get("available") is True for e in engines), reason=None))
        diagnostics.append(row("native-streaming-engines", reading=sum(e.get("available") is True and e.get("nativeStreaming") is True for e in engines), reason=None))
    if health is None or len(health) > 8 or any(not isinstance(h, dict) or not h.get("capability") for h in health):
        diagnostics.append(row("available-capabilities", reason="unreliable:health_read_or_bound"))
    else:
        diagnostics.append(row("available-capabilities", reading=sum(h.get("effectiveState") == "PROVIDER_STATE_AVAILABLE" for h in health), reason=None))

    route = route_inventory(raw)
    if route is None:
        invalid("audio-tools/stt/route-evidence", "invalid route evidence")
    registry = registry_checks(records, filtered, resolutions)
    artifacts, stale_inputs = artifact_checks(freshness) or (None, None)
    build = running_build(status)
    for outcome in outcomes:
        if outcome["row"] in EXCLUDED_ROWS:
            outcome.update(unavailable=False, reason="excluded:mandate_scope")
        else:
            outcome["reason"] = "pending:required_owner_receipts"
    readable = sum(not d["unavailable"] for d in diagnostics)
    envelope["signals"] = {"method": "audio-tools-evidence-board-v5", "target_revision": TARGET_REVISION,
                           "acceptance": "unknown", "rows": outcomes, "route_evidence": route,
                           "software_checks": {"model_registry": registry, "artifacts": artifacts,
                                               "artifact_stale_inputs": stale_inputs, "running_build": build},
                           "diagnostics": diagnostics, "readable": readable,
                           "unavailable": sum(r["unavailable"] for r in outcomes + diagnostics)}
    if envelope["errors"]:
        envelope["status"] = "partial" if readable or route or registry or artifacts or build else "unavailable"
    if any(error["class"] == "model_policy_mismatch" for error in envelope["errors"]):
        envelope["status"] = "failed"
    envelope["evidence"] = sorted(set(envelope["evidence"]))


def main():
    if inputs != {}:
        envelope.update(status="failed", errors=[{"class": "invalid_input", "detail": "no inputs supported"}])
        return
    try:
        envelope["phase"] = "collect"
        results = collect_phase()
        envelope["phase"] = "classify"
        classify_phase(*results)
        envelope["phase"] = "report"
    except Exception:
        envelope.update(status="failed", errors=envelope["errors"] + [{"class": "kernel_runtime", "detail": "board computation failed; inspect runtime diagnostics"}])


main()
program.report(envelope)
