import json

inputs = program.inputs()
request_id = str(inputs.get("request_id") or "").strip()
image = str(inputs.get("qemu_image") or "").strip()
image_sha256 = str(inputs.get("qemu_image_sha256") or "").strip().lower()
profile = str(inputs.get("qemu_profile") or "").strip()
authorization_ref = str(inputs.get("authorization_ref") or "").strip()
capacity_review_id = str(inputs.get("capacity_review_id") or "").strip()
capacity_review_sha256 = str(inputs.get("capacity_review_sha256") or "").strip().lower()
image_pins = {
    "/var/lib/vm/ubuntu-24.04-server-cloudimg-amd64.img": "04e8f2461a16a44e78a370284471f29616cdd9baf1893df25807b71f985b6c94",
    "/var/lib/vm/ubuntu-24.04-server-cloudimg-arm64.img": "50e24e1fb79e89116e939d90aa7738f7af48c442fa1bc2510131e0b39c50348e",
}
envelope = program.envelope("scenario-to-cloud.cd5-qemu-instance-lifecycle", "1")
envelope["signals"] = {
    "request_id": request_id,
    "provider": "local-qemu",
    "instance": {},
    "release": {},
    "capacity_review": {"id": capacity_review_id, "sha256": capacity_review_sha256},
    "next_action": "",
}

def fail(code, detail, phase):
    envelope["phase"] = {"acquire": "act", "verify": "collect", "release": "act"}.get(phase, phase)
    envelope["status"] = "failed"
    envelope["errors"].append({"class": code, "detail": str(detail)[:400]})
    envelope["signals"]["next_action"] = str(detail)[:400]
    return "report"

def first_row(handle):
    rows = handle.head(1)
    return rows[0] if rows and isinstance(rows[0], dict) else {}

def field(row, snake, camel):
    return row.get(camel, row.get(snake))

def step_validate():
    envelope["phase"] = "validate"
    if not request_id or len(request_id) > 100:
        return fail("invalid_input", "request_id must contain 1-100 characters and remain stable across retries", "validate")
    if profile not in ("headless-linux", "desktop-linux"):
        return fail("invalid_input", "qemu_profile is not a supported local-qemu profile", "validate")
    if not authorization_ref:
        return fail("invalid_input", "an existing operator authorization reference is required before QEMU acquisition", "validate")
    if image not in image_pins or image_sha256 != image_pins.get(image):
        return fail("image_mismatch", "qemu image path and digest must match the pinned certification manifest", "validate")
    if not capacity_review_id or len(capacity_review_sha256) != 64 or any(c not in "0123456789abcdef" for c in capacity_review_sha256):
        envelope["status"] = "refused"
        envelope["errors"].append({"class": "capacity_review_missing", "detail": "a valid current capacity-owner review receipt is required before acquisition"})
        envelope["signals"]["next_action"] = "obtain a current capacity-owner admission for this exact profile and image; do not retry with a different request ID"
        return "report"
    return "acquire"

def acquire_once():
    return first_row(scenario_to_cloud.qemu.acquire(
        idempotency_key="cd5-qemu:" + request_id,
        region="local",
        size=profile,
        profile=profile,
        image=image,
        lifetime_seconds=1800,
        memory="2048" if profile == "headless-linux" else "4096",
        cpus=2 if profile == "headless-linux" else 4,
        ssh_user="vrooli",
        ssh_port=0,
        _confirm=True,
    ))

def step_acquire():
    envelope["phase"] = "act"
    try:
        acquired = acquire_once()
    except program.BindingError as first_error:
        # Retry only the identical idempotent request to recover a committed
        # acquisition whose response was lost. Never mint a second request ID.
        try:
            acquired = acquire_once()
            envelope["signals"]["acquire_reconciled"] = True
        except program.BindingError as second_error:
            return fail("binding_error", "acquire outcome unresolved for stable request_id " + request_id + "; reconcile this exact request in Compute Manager before another attempt: " + str(second_error), "acquire")
    instance_id = str(field(acquired, "manager_instance_id", "managerInstanceId") or "").strip()
    provider = str(acquired.get("provider") or "")
    region = str(acquired.get("region") or "")
    target = acquired.get("target") if isinstance(acquired.get("target"), dict) else {}
    target_manager_id = str(field(target, "compute_manager_instance_id", "computeManagerInstanceId") or "")
    envelope["signals"]["instance"] = {
        "manager_instance_id": instance_id,
        "provider": provider,
        "region": region,
        "image": str(acquired.get("image") or ""),
        "profile": profile,
    }
    envelope["evidence"].append("compute-manager-instance:" + instance_id if instance_id else "compute-manager-instance:missing")
    if not instance_id or provider != "local-qemu" or region != "local" or target_manager_id != instance_id:
        if instance_id and provider == "local-qemu":
            envelope["signals"]["cleanup_required_instance_id"] = instance_id
            envelope["signals"]["identity_error"] = "Compute Manager did not return the exact local-qemu identity and typed target"
            envelope["errors"].append({"class": "instance_identity_mismatch", "detail": envelope["signals"]["identity_error"]})
            envelope["signals"]["next_action"] = "release the exact local-qemu manager instance and retain the identity-mismatch evidence"
            return "release"
        return fail("instance_identity_mismatch", "Compute Manager did not return a releasable local-qemu identity; outcome requires owner reconciliation", "acquire")
    return "verify"

def step_verify():
    envelope["phase"] = "collect"
    instance_id = envelope["signals"]["instance"]["manager_instance_id"]
    try:
        current = first_row(scenario_to_cloud.qemu.get(instance_id=instance_id))
        current_id = str(field(current, "manager_instance_id", "managerInstanceId") or "")
        current_target = current.get("target") if isinstance(current.get("target"), dict) else {}
        target_id = str(field(current_target, "compute_manager_instance_id", "computeManagerInstanceId") or "")
        if current_id != instance_id or target_id != instance_id or current.get("provider") != "local-qemu" or current.get("region") != "local":
            envelope["signals"]["verify_error"] = "Get returned a different provider, region or manager identity"
        else:
            envelope["signals"]["get_verified"] = True
    except program.BindingError as exc:
        envelope["signals"]["verify_error"] = str(exc)[:300]
    return "release"

def step_release():
    envelope["phase"] = "act"
    instance_id = envelope["signals"]["instance"]["manager_instance_id"]
    try:
        result = first_row(scenario_to_cloud.qemu.release(instance_id=instance_id, _confirm=True))
    except program.BindingError as exc:
        envelope["signals"]["release"] = {"instance_id": instance_id, "status": "unknown", "error": str(exc)[:300]}
        return fail("release_unverified", "release outcome is unknown for exact Compute Manager instance " + instance_id + "; inspect that manager-owned instance before any retry", "release")
    released_id = str(field(result, "instance_id", "instanceId") or "")
    status = str(result.get("status") or "")
    envelope["signals"]["release"] = {"instance_id": released_id, "status": status}
    if released_id != instance_id or status != "destroyed":
        return fail("release_unverified", "Compute Manager did not confirm destruction of the exact acquired instance " + instance_id, "release")
    envelope["evidence"].append("compute-manager-release:" + instance_id + ":destroyed")
    if envelope["signals"].get("identity_error"):
        return fail("instance_identity_mismatch", envelope["signals"]["identity_error"], "release")
    envelope["signals"]["standing"] = "acquired_and_released"
    envelope["signals"]["next_action"] = "none"
    envelope["status"] = "ok"
    return "report"

def step_report():
    envelope["phase"] = "report"
    print(json.dumps(envelope, allow_nan=False, separators=(",", ":")))
    return None

program.run({"validate": step_validate, "acquire": step_acquire, "verify": step_verify, "release": step_release, "report": step_report}, "validate")
