"""Do one goal on its cheapest deterministic route, never spending inference."""

inputs = program.inputs()
learn.task(operation="device-control.run-goal", key={"device": inputs.get("device", "")})

envelope = {"program": "device-control.run-goal", "version": "1", "status": "failed", "phase": "validate", "signals": {"outcome": "unknown"}, "errors": [], "evidence": []}


def as_bool(value, default=False):
    return value if isinstance(value, bool) else default


def as_dict(response):
    """Return the message a binding produced as a plain dict, tolerating the raw/meta/row shapes."""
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


def bounded_plan(plan):
    """Keep a plan small enough to travel inside an envelope, naming both JSON spellings."""
    if not isinstance(plan, dict):
        return {}
    compact = {}
    if "deterministic" in plan:
        compact["deterministic"] = plan["deterministic"]
    route = plan.get("route")
    if isinstance(route, dict):
        compact["route"] = {"step_kind": pick(route, "step_kind", "stepKind"), "action": route.get("action"), "source": route.get("source")}
    needs = pick(plan, "needs_observation", "needsObservation")
    if needs:
        compact["needs_observation"] = needs
    cost = plan.get("cost")
    if isinstance(cost, dict):
        compact["cost"] = {"class": cost.get("class"), "inference_calls": pick(cost, "inference_calls", "inferenceCalls")}
    return compact


try:
    if not isinstance(inputs, dict):
        raise ValueError("object inputs required")
    for name in ("device", "actor", "goal"):
        if not isinstance(inputs.get(name), str) or not inputs[name].strip():
            raise ValueError("required string: " + name)
    probe = as_bool(inputs.get("probe"))
    dry_run = as_bool(inputs.get("dry_run"))
    expect_foreground = inputs.get("expect_foreground") if isinstance(inputs.get("expect_foreground"), str) else ""

    envelope["phase"] = "act"
    # Plan is a read: the route decision costs no inference and no lease.
    plan = as_dict(device_control.device.plan(device=inputs["device"], goal=inputs["goal"], expect_foreground=expect_foreground, probe=probe))
    envelope["signals"]["plan"] = bounded_plan(plan)
    needs = pick(plan, "needs_observation", "needsObservation") or []

    if plan.get("deterministic") is not True:
        # No free route exists. Report the observation the goal needs instead of
        # guessing or silently spending inference here.
        envelope["status"] = "unavailable"
        envelope["signals"]["executed"] = False
        envelope["signals"]["needs_observation"] = needs
        envelope["signals"]["reason"] = "no deterministic route matched; bounded inference over the observed world model is required"
        learn.note("parameter", {"name": "needs_observation", "value": needs})
    else:
        result = as_dict(device_control.device.run(device=inputs["device"], actor=inputs["actor"], goal=inputs["goal"], expect_foreground=expect_foreground, probe=probe, dry_run=dry_run))
        executed = result.get("executed") is True
        run = result.get("run") if isinstance(result.get("run"), dict) else {}
        disposition = run.get("disposition")
        envelope["signals"]["executed"] = executed
        if isinstance(result.get("plan"), dict):
            envelope["signals"]["plan"] = bounded_plan(result["plan"])
        if result.get("reason"):
            envelope["signals"]["reason"] = result["reason"]
        if not executed:
            envelope["status"] = "unavailable"
            envelope["signals"]["outcome"] = "unknown"
        elif dry_run:
            # The route was resolved; nothing actuated, so nothing is verified.
            envelope["status"] = "ok"
            envelope["signals"]["outcome"] = "unknown"
        elif disposition == "passed":
            envelope["status"] = "ok"
            envelope["signals"]["outcome"] = "verified_success"
            if isinstance(run.get("evidence"), list):
                envelope["evidence"] = run["evidence"][:10]
        else:
            envelope["status"] = "failed"
            envelope["signals"]["outcome"] = "failed"
except ValueError as exc:
    envelope["errors"].append({"class": "invalid_input", "where": envelope["phase"], "detail": str(exc)[:180]})
except Exception as exc:
    envelope["status"] = "unavailable"
    envelope["errors"].append({"class": "binding_error", "where": envelope["phase"], "detail": str(exc)[:180]})

envelope["phase"] = "report"
status = envelope["signals"].get("outcome", "unknown")
envelope["signals"]["learning"] = {"feedback_ref": learn.result("run-goal")}
learn.outcome(status if status in ("verified_success", "failed", "unavailable", "unknown") else "unknown",
              envelope["evidence"] if status == "verified_success" else [])
program.report(envelope)
