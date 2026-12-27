"""One bounded read of a selected program and its owning usage skill."""
MAX_OWNER_SKILL_BYTES = 40_000
inputs = program.inputs()
envelope = {"program": "program-runtime.prepare-operation", "version": "1", "status": "failed",
            "phase": "report", "signals": {}, "errors": [], "evidence": []}
try:
    name = inputs["name"]
    if not isinstance(name, str) or len(name) > 256 or name.count(".") != 1 or not all(
            part and all(c in "abcdefghijklmnopqrstuvwxyz0123456789" for c in part)
            for segment in name.split(".") for part in segment.split("-")):
        raise ValueError("Supply an exact program name")
    handle = program_runtime.library.get(name=name)
    rows = handle.head(1)
    entry = rows[0] if rows else handle.meta().get("program", {})
    if "program" in entry:
        entry = entry["program"]
    if entry.get("name") != name:
        raise ValueError("No matching program returned")
    envelope["signals"]["program"] = {k: entry.get(k) for k in (
        "name", "description", "contentDigest", "ownerSkill", "declaredInputs", "validationError", "calledBindingIds")}
    digest = entry.get("contentDigest")
    if not isinstance(digest, str) or len(digest) != 64 or any(c not in "0123456789abcdef" for c in digest):
        envelope["errors"].append({"class": "invalid_contract", "where": "program", "detail": "Missing or invalid content digest"})
    else:
        envelope["evidence"] = ["program:" + name + "@" + digest]
    if entry.get("validationError"):
        envelope["errors"].append({"class": "invalid_contract", "where": "program", "detail": entry["validationError"]})
    owner = entry.get("ownerSkill")
    if isinstance(owner, str) and owner and owner[0].isalnum() and all(c.isalnum() or c in "._-" for c in owner):
        skill = prompt_manager.skill.read(identifiers=[owner], allow_missing=True, output="combined", rows="missing").meta()
        content = skill.get("combined", "")
        raw = content.encode("utf-8")
        envelope["signals"]["skill"] = {"id": owner, "content": raw[:MAX_OWNER_SKILL_BYTES].decode("utf-8", errors="ignore"),
            "hash": skill.get("combinedHash"), "truncated": len(raw) > MAX_OWNER_SKILL_BYTES}
        if skill.get("missing") or not content.strip() or len(raw) > MAX_OWNER_SKILL_BYTES:
            envelope["errors"].append({"class": "skill_incomplete", "where": "skill",
                "detail": "Read the complete owner skill before execution", "command": "prompt-manager skill read " + owner})
    else:
        envelope["errors"].append({"class": "skill_incomplete", "where": "skill", "detail": "Missing or invalid owning skill identifier"})
    envelope["status"] = "partial" if envelope["errors"] else "ok"
    if envelope["status"] == "ok":
        command = "program-runtime library run " + name + " --expected-digest " + digest
        if entry.get("declaredInputs"):
            command += " --input '<key=value,...>'"
        envelope["signals"]["run_command"] = command
except Exception as exc:
    envelope["status"] = "partial" if envelope["signals"] else "unavailable"
    envelope["errors"].append({"class": "read_unavailable", "where": "collect", "detail": str(exc)[:240]})
program.report(envelope)
