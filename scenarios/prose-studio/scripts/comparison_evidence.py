"""Evidence, retained-job and privacy validation for comparison diagnostics.

The supplied redacted evaluation and the retained Forge job are read-only.
This module validates their shape and aggregate counts and never prints
held-out writing text or private evaluation content.
"""

import json
import re
from pathlib import Path

ISSUE_CODES = ("facts", "consent", "vocabulary", "format", "other")
RESOURCE_ID = re.compile(r"^[a-z0-9][a-z0-9._-]{0,127}$")
PLAN_DIGEST = re.compile(r"^[a-f0-9]{64}$")


def issue_code(note: str) -> str:
    note = note.lower()
    if "privacy" in note or "consent" in note:
        return "consent"
    if "number, qualification, date" in note or "fact" in note:
        return "facts"
    if "shared vocabulary" in note or "vocabulary" in note:
        return "vocabulary"
    if (
        "menu path" in note
        or "emphasized label" in note
        or "link changed" in note
        or "format" in note
    ):
        return "format"
    return "other"


def failing_notes(notes: str, candidate_passed: bool, base_passed: bool) -> list[str]:
    notes = notes.strip()
    if not notes:
        return [""]
    segments = []
    for part in notes.split(";"):
        part = part.strip()
        if not part:
            continue
        lower = part.lower()
        if lower.startswith("base:"):
            segments.append(("base", part[len("base:") :].strip()))
        elif lower.startswith("candidate:"):
            segments.append(("candidate", part[len("candidate:") :].strip()))
        else:
            segments.append(("", part))
    if not segments:
        return [notes]
    selected = []
    for arm, text in segments:
        if (
            (arm == "base" and not base_passed)
            or (arm == "candidate" and not candidate_passed)
            or arm == ""
        ):
            if text:
                selected.append(text)
    return selected or [""]


def read_evidence(path: Path) -> tuple[dict, dict]:
    """Read the redacted evaluation and derive its aggregate diagnostics."""
    evaluation = json.loads(path.read_text(encoding="utf-8"))
    cases = evaluation.get("cases")
    if not isinstance(cases, list) or not cases:
        raise ValueError("evaluation file has no cases")
    issue_cases = {code: set() for code in ISSUE_CODES}
    diagnostics = {
        "evaluated": 0,
        "bothPassed": 0,
        "neitherPassed": 0,
        "split": 0,
        "issues": [],
    }
    for case in cases:
        case_id = str(case.get("case_id") or "")
        if not case_id:
            raise ValueError("evaluation case has no case_id")
        passed = case.get("passed")
        base_passed = case.get("base_passed")
        if base_passed is None:
            metrics = case.get("metrics") or {}
            if "base_passed" in metrics:
                value = metrics["base_passed"]
                if value not in (0, 1, 0.0, 1.0, False, True):
                    raise ValueError("unexpected base_passed value")
                base_passed = bool(value)
        if not isinstance(passed, bool) or not isinstance(base_passed, bool):
            raise ValueError("evaluation case is missing pass outcomes")
        diagnostics["evaluated"] += 1
        if passed and base_passed:
            diagnostics["bothPassed"] += 1
        elif not passed and not base_passed:
            diagnostics["neitherPassed"] += 1
        else:
            diagnostics["split"] += 1
        if passed and base_passed:
            continue
        codes = {
            issue_code(note)
            for note in failing_notes(case.get("notes") or "", passed, base_passed)
        }
        for code in codes:
            issue_cases[code].add(case_id)
    diagnostics["issues"] = [
        {"code": code, "count": len(issue_cases[code])}
        for code in ISSUE_CODES
        if issue_cases[code]
    ]
    if diagnostics["evaluated"] != len(cases):
        raise ValueError("evaluation aggregates did not cover every case")
    if (
        diagnostics["bothPassed"]
        + diagnostics["neitherPassed"]
        + diagnostics["split"]
        != diagnostics["evaluated"]
    ):
        raise ValueError("evaluation aggregates do not sum")
    if not diagnostics["issues"]:
        raise ValueError("the rejected pilot evidence must carry at least one issue")
    return evaluation, diagnostics


def read_retained_job(
    evaluation: dict, root: Path, job_id: str
) -> tuple[Path, Path]:
    """Read only the retained plan and dataset manifest reference."""
    if not RESOURCE_ID.fullmatch(job_id):
        raise ValueError(f"invalid retained Forge job ID: {job_id!r}")
    if evaluation.get("job_id") != job_id:
        raise ValueError(
            "the redacted evaluation job_id does not match PROSE_STUDIO_COMPARISON_REPLAY"
        )
    if not root.is_absolute():
        raise ValueError("MODEL_FORGE_ROOT must be an absolute path")
    job_dir = root / "work" / "prose-studio" / job_id
    plan_path = job_dir / "pinned.json"
    try:
        pin = json.loads(plan_path.read_text(encoding="utf-8"))
    except FileNotFoundError as error:
        raise RuntimeError(f"retained Forge plan not found: {plan_path}") from error
    if not isinstance(pin, dict):
        raise RuntimeError("retained Forge plan is not a JSON object")
    digest = str(pin.get("plan_sha256") or "")
    if not PLAN_DIGEST.fullmatch(digest):
        raise RuntimeError("retained Forge plan has no valid plan_sha256")
    files = (pin.get("dataset") or {}).get("files") or []
    if (
        not isinstance(files, list)
        or not files
        or not isinstance(files[0], dict)
        or not isinstance(files[0].get("path"), str)
    ):
        raise RuntimeError("retained Forge plan has no dataset manifest reference")
    dataset_file = Path(files[0]["path"])
    if not dataset_file.is_absolute():
        raise RuntimeError("retained dataset reference must be absolute")
    manifest = dataset_file.parent / "dataset.json"
    if not manifest.is_file():
        raise RuntimeError(f"retained dataset manifest not found: {manifest}")
    return plan_path, manifest


def assert_no_identity_fields(payload: dict, evaluation: dict) -> None:
    """Reject identity/model metadata in the blinded comparison response."""
    if not isinstance(payload, dict):
        raise AssertionError("comparison response is not a JSON object")
    extra_top = set(payload) - {"cases", "eligible", "reason", "diagnostics"}
    if extra_top:
        raise AssertionError(
            f"comparison response exposed extra fields: {sorted(extra_top)}"
        )
    allowed = {"id", "a", "b", "original", "goal"}
    cases = payload.get("cases")
    if not isinstance(cases, list) or not cases:
        raise AssertionError("comparison response has no cases")
    for case in cases:
        if not isinstance(case, dict):
            raise AssertionError("comparison reading is not an object")
        if "vote" in case:
            raise AssertionError("unvoted comparison reading exposed a vote field")
        extra = set(case) - allowed
        if extra:
            raise AssertionError(
                f"comparison reading exposed identity fields: {sorted(extra)}"
            )
        for field in allowed:
            if not isinstance(case.get(field), str) or not case[field]:
                raise AssertionError(f"comparison reading is missing {field}")
    serialized = json.dumps(payload, ensure_ascii=False)
    for key in ("base_digest", "candidate_digest"):
        value = evaluation.get(key)
        if value and str(value) in serialized:
            raise AssertionError(f"comparison response leaked {key}")
    for key in (
        "case_id",
        "base_output",
        "candidate_output",
        "base_digest",
        "candidate_digest",
        "job_id",
    ):
        if f'"{key}"' in serialized:
            raise AssertionError(f"comparison response exposed {key}")
