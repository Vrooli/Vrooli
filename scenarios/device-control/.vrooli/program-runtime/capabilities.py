"""Read one device's whole operational surface in a single call."""

inputs = program.inputs()
learn.task(operation="device-control.capabilities", key={"device": inputs.get("device", "")})

envelope = {"program": "device-control.capabilities", "version": "1", "status": "failed", "phase": "validate", "signals": {"outcome": "unknown"}, "errors": [], "evidence": []}


def as_bool(value, default=False):
    return value if isinstance(value, bool) else default


def as_dict(response):
    if isinstance(response, dict):
        return response
    for name in ("raw", "meta"):
        method = getattr(response, name, None)
        if callable(method):
            try:
                value = method()
            except Exception:
                value = None
            if isinstance(value, dict):
                return value
    head = getattr(response, "head", None)
    if callable(head):
        rows = head(1)
        if rows and isinstance(rows[0], dict):
            return rows[0]
    return {}


def pick(source, *names):
    for name in names:
        if name in source:
            return source[name]
    return None


def compact_transport(transport):
    """Keep one bounded row per transport: status, steps, available observations, gaps."""
    if not isinstance(transport, dict):
        return {}
    row = {"transport": pick(transport, "transport", "name"), "status": transport.get("status")}
    steps = pick(transport, "executable_steps", "executableSteps")
    if isinstance(steps, list):
        row["executable_steps"] = steps[:40]
    observations = transport.get("observations")
    if isinstance(observations, list):
        available = [o.get("modality") for o in observations if isinstance(o, dict) and o.get("available") is True]
        row["observations_available"] = available
        row["observations_total"] = len(observations)
    gaps = pick(transport, "step_gaps", "stepGaps")
    if isinstance(gaps, dict):
        row["gap_count"] = len(gaps)
    return row


try:
    if not isinstance(inputs, dict):
        raise ValueError("object inputs required")
    if not isinstance(inputs.get("device"), str) or not inputs["device"].strip():
        raise ValueError("required string: device")
    state = as_bool(inputs.get("state"))

    envelope["phase"] = "act"
    response = as_dict(device_control.device.surface(device=inputs["device"], state=state))
    # The typed RPC wraps the projection in a `surface` struct; older fixtures
    # return the projection directly. Accept both without guessing fields.
    surface = response.get("surface") if isinstance(response.get("surface"), dict) else response
    if not surface:
        raise ValueError("surface binding returned no projection")

    device = surface.get("device") if isinstance(surface.get("device"), dict) else {}
    transports = surface.get("transports") if isinstance(surface.get("transports"), list) else []
    envelope["status"] = "ok"
    envelope["signals"]["device_id"] = device.get("id", inputs["device"])
    envelope["signals"]["device_name"] = device.get("name", "")
    envelope["signals"]["transports"] = [compact_transport(t) for t in transports][:8]
    cdp = pick(surface, "live_cdp_endpoint", "liveCdpEndpoint")
    if cdp:
        envelope["signals"]["live_cdp_endpoint"] = cdp
    actions = pick(surface, "next_actions", "nextActions")
    if isinstance(actions, list) and actions:
        envelope["signals"]["next_actions"] = actions[:12]
    state_error = pick(surface, "state_error", "stateError")
    if state and state_error:
        envelope["signals"]["state_error"] = state_error
        learn.note("parameter", {"name": "state_error", "value": state_error})
except ValueError as exc:
    envelope["errors"].append({"class": "invalid_input", "where": envelope["phase"], "detail": str(exc)[:180]})
except Exception as exc:
    envelope["status"] = "unavailable"
    envelope["errors"].append({"class": "binding_error", "where": envelope["phase"], "detail": str(exc)[:180]})

envelope["phase"] = "report"
status = envelope["signals"].get("outcome", "unknown")
envelope["signals"]["learning"] = {"feedback_ref": learn.result("capabilities")}
learn.outcome(status if status in ("verified_success", "failed", "unavailable", "unknown") else "unknown", [])
program.report(envelope)
