inputs = program.inputs()

envelope = {
    "program": "knowledge-observatory.candidate-proposals",
    "version": "1",
    "status": "failed",
    "phase": "validate",
    "inputs": {},
    "signals": {"proposals": [], "count": 0},
    "errors": [],
    "evidence": [],
}




def validate_inputs():
    if not isinstance(inputs, dict) or set(inputs) - {"candidates", "reader_task"}:
        return program.fail("failed", 'invalid_input', 'candidates and reader_task are the only inputs', envelope["phase"])
    candidates = inputs.get("candidates")
    if not isinstance(candidates, list) or not 1 <= len(candidates) <= 100:
        return program.fail("failed", 'invalid_input', 'candidates must contain 1..100 records', envelope["phase"])
    if not all(isinstance(candidate, dict) for candidate in candidates):
        return program.fail("failed", 'invalid_input', 'each candidate must be an object', envelope["phase"])
    envelope["inputs"] = dict(inputs)
    envelope["phase"] = "collect"
    return "collect"


def collect():
    for candidate in inputs["candidates"]:
        source_sha256 = candidate.get("source_sha256", candidate.get("sha256", ""))
        citations = candidate.get("citations", [])
        preservation = candidate.get("preservation", candidate.get("preservation_obligations", []))
        uncertainty = candidate.get("uncertainty", [])
        if not isinstance(citations, list):
            citations = []
        if not isinstance(preservation, list):
            preservation = []
        if not isinstance(uncertainty, list):
            uncertainty = []
        proposal = {
            "path": str(candidate.get("path", "")),
            "owner_hint": str(candidate.get("owner_hint", "")),
            "source_sha256": str(source_sha256),
            "citations": citations,
            "preservation": preservation,
            "action": "review",
            "status": "proposed",
            "evidence_standing": str(candidate.get("evidence_standing", "unknown")),
            "uncertainty": uncertainty,
            "prompt_injection_signal": bool(candidate.get("prompt_injection_signal", False)),
            "requires_owner_authorization": True,
        }
        envelope["signals"]["proposals"].append(proposal)
        if proposal["path"]:
            envelope["evidence"].append("candidate:" + proposal["path"])
    envelope["signals"]["count"] = len(envelope["signals"]["proposals"])
    envelope["status"] = "ok"
    envelope["phase"] = "report"
    return "report"


def report():
    program.report(envelope)


state = "validate"
while state:
    if state == "validate":
        state = validate_inputs()
    elif state == "collect":
        state = collect()
    elif state == "report":
        report()
        state = None
