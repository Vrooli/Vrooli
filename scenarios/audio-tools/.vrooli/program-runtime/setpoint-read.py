"""Observe the host selector without triggering inference or recording fallbacks."""
inputs = program.inputs()

envelope = {"status": "ok", "phase": "validate", "signals": {}, "errors": [], "evidence": []}

TARGET_REVISION = "portable-voice-v2"
EXCLUDED_ROWS = {"shared-voice-capabilities", "device-qualification"}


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
    ]
    return gather(*[lambda name=name, call=call: read_binding(name, call) for name, call in jobs])


def route_inventory(raw):
    if not isinstance(raw, dict):
        return None
    ids = raw.get("eligibleRouteIds", [])
    selected = raw.get("routeId")
    fallback = raw.get("fallback", False)
    degraded = raw.get("degraded", False)
    digest = raw.get("ruleSha256")
    if (raw.get("job") != "dictate" or not isinstance(digest, str) or len(digest) != 64
            or any(c not in "0123456789abcdef" for c in digest)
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


def classify_phase(engines, health, raw):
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
    if route is None and not any(e["binding"] == "audio-tools/stt/route-evidence" for e in envelope["errors"]):
        envelope["errors"].append({"class": "ambiguous_response", "binding": "audio-tools/stt/route-evidence",
                                   "detail": "invalid route evidence"})
    for outcome in outcomes:
        if outcome["row"] in EXCLUDED_ROWS:
            outcome.update(unavailable=False, reason="excluded:mandate_scope")
        else:
            outcome["reason"] = "pending:required_owner_receipts"
    readable = sum(not d["unavailable"] for d in diagnostics)
    envelope["signals"] = {"method": "audio-tools-evidence-board-v4", "target_revision": TARGET_REVISION,
                           "acceptance": "unknown", "rows": outcomes, "route_evidence": route,
                           "diagnostics": diagnostics, "readable": readable,
                           "unavailable": sum(r["unavailable"] for r in outcomes + diagnostics)}
    if envelope["errors"]:
        envelope["status"] = "partial" if readable or route else "unavailable"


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
