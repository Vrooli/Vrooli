"""Do one goal on its cheapest deterministic route, never spending inference."""

inputs = program.inputs()
learn.task(operation="device-control.run-goal", key={"device": inputs.get("device", "")})

envelope = {"program": "device-control.run-goal", "version": "2", "status": "failed", "phase": "validate", "signals": {"outcome": "unknown"}, "errors": [], "evidence": []}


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
    # The owner returns the exact plan it dispatched. A separate plan call
    # would duplicate a semantic probe and could observe a different page.
    result = as_dict(device_control.device.run(device=inputs["device"], actor=inputs["actor"], goal=inputs["goal"], expect_foreground=expect_foreground, probe=probe, dry_run=dry_run))
    signals = envelope["signals"]
    plan = bounded_plan(result.get("plan"))
    signals["plan"] = plan
    signals["executed"] = result.get("executed") is True
    signals["needs_observation"] = plan.get("needs_observation", [])
    if result.get("reason"):
        signals["reason"] = str(result["reason"])[:512]
    run = result.get("run") if isinstance(result.get("run"), dict) else {}
    suggestions = pick(run, "next_actions", "nextActions")
    if isinstance(suggestions, list):
        signals["next_actions"] = [s[:512] for s in suggestions[:5] if isinstance(s, str)]
    if not signals["executed"]:
        envelope["status"] = "unavailable"
        signals["next_action"] = "inspect_capabilities" if plan else "reconcile"
        if signals["needs_observation"]:
            signals["next_action"] = "observe"
            learn.note("parameter", {"name": "needs_observation", "value": signals["needs_observation"]})
    elif dry_run:
        envelope["status"] = "ok"
        signals["next_action"] = "preview"
    elif run.get("disposition") == "passed" and not run.get("incomplete"):
        run_id = pick(run, "run_id", "runId")
        if isinstance(run_id, str) and run_id.strip():
            envelope["evidence"].append("run:" + run_id[:180])
        if isinstance(run.get("evidence"), list):
            for ref in run["evidence"][:9]:
                if isinstance(ref, dict) and isinstance(ref.get("id"), str) and ref["id"].strip():
                    envelope["evidence"].append("evidence:" + ref["id"][:180])
                elif isinstance(ref, str) and ref.strip():
                    envelope["evidence"].append(ref[:180])
        if envelope["evidence"]:
            envelope["status"] = "ok"
            signals["outcome"] = "verified_success"
            signals["next_action"] = "done"
        else:
            signals["reason"] = "Missing run and evidence references"
            signals["next_action"] = "reconcile"
    else:
        signals["outcome"] = "failed"
        signals["next_action"] = "reconcile"
except ValueError as exc:
    envelope["errors"].append({"class": "invalid_input", "where": envelope["phase"], "detail": str(exc)[:180]})
except Exception as exc:
    envelope["status"] = "unavailable"
    envelope["signals"]["next_action"] = "reconcile"
    envelope["errors"].append({"class": "binding_error", "where": envelope["phase"], "detail": str(exc)[:180]})

envelope["phase"] = "report"
status = envelope["signals"].get("outcome", "unknown")
envelope["signals"]["learning"] = {"feedback_ref": learn.result("run-goal")}
learn.outcome(status if status in ("verified_success", "failed", "unavailable", "unknown") else "unknown",
              envelope["evidence"] if status == "verified_success" else [])
program.report(envelope)
