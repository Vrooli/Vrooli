"""Read a bounded metadata projection of System Monitor capacity claims."""
import json

inputs = program.inputs()
owner_id = inputs.get("owner_id", "")
active_only = inputs.get("active_only", False)
envelope = program.envelope("system-monitor.capacity-claims-read", "1", phase="validate", inputs={})
fail = program.fail
work = {}


def step_validate():
    if not isinstance(owner_id, str) or len(owner_id) > 128 or not isinstance(active_only, bool):
        return fail("failed", "invalid_input", "owner_id must be at most 128 characters and active_only boolean", "validate")
    envelope["inputs"] = {"owner_id": owner_id, "active_only": active_only}
    return "collect"


def step_collect():
    envelope["phase"] = "collect"
    try:
        work["claims"] = system_monitor.capacity.claims(owner_id=owner_id, active_only=active_only)
        return "report"
    except Exception as exc:
        status, klass = program.classify(exc)
        return fail(status, klass, str(exc)[:160], "collect")


def step_report():
    envelope["phase"] = "report"
    handle = work["claims"]
    rows = handle.head(40)
    claims = []
    for row in rows:
        claims.append({key: row.get(key) for key in ("claimId", "ownerKind", "ownerId", "resourceKind", "gpuIndex", "amountBytes", "priorityTier", "protected", "status", "activityState") if key in row})
    total = handle.count()
    envelope["signals"] = {"claims": claims, "count": total, "truncated": total > len(claims)}
    envelope["status"] = "partial" if total > len(claims) else "ok"
    if total > len(claims):
        envelope["errors"].append({"class": "output_limit", "detail": "claim inventory exceeds the 40-row projection", "where": "report"})
    envelope["evidence"] = ["system-monitor/capacity/claims"]
    print(json.dumps(envelope, separators=(",", ":")))
    return None


program.run({"validate": step_validate, "collect": step_collect, "report": step_report}, "validate")
