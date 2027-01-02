import builtins
import hashlib
import json
import sys
from pathlib import Path

import pytest

sys.path.insert(0, str(Path(__file__).parents[1]))
from host import engine
from host.engine import Handle, SessionKernel
from tasks import Tasks, library_result_metadata


REPO_ROOT = Path(__file__).resolve().parents[4]
PROGRAM_DIR = REPO_ROOT / "scenarios/program-runtime/.vrooli/program-runtime"


def portfolio_audit_spec(*, include_runtime_schema=True, source_override=None):
    declaration_bytes = (PROGRAM_DIR / "portfolio-audit.json").read_bytes()
    source_bytes = (PROGRAM_DIR / "portfolio-audit.py").read_bytes()
    schema_bytes = (PROGRAM_DIR / "portfolio-audit.output.schema.json").read_bytes()
    declaration = json.loads(declaration_bytes)
    digest = hashlib.sha256(declaration_bytes + b"\0" + source_bytes + b"\0" + schema_bytes).hexdigest()
    if include_runtime_schema:
        declaration["_runtime_output_schema"] = json.loads(schema_bytes)
    source = source_override if source_override is not None else source_bytes.decode()
    return {
        "name": "portfolio-audit",
        "scenario": "program-runtime",
        "contract": True,
        "current": True,
        "digest": digest,
        "declaration": declaration,
        "source": source,
    }


def install_read_only_binding_replies(monkeypatch, calls):
    def reply(binding, *args, **kwargs):
        calls.append(binding.binding_id)
        return Handle([], binding.binding_id)

    monkeypatch.setattr(engine.BridgeBinding, "__call__", reply)


def kernel_for(spec):
    bindings = []
    for binding in spec["declaration"].get("bindings", []):
        scenario, group, command = binding["id"].split("/", 2)
        bindings.append({**binding, "scenario": scenario, "group": group, "command": command})
    return SessionKernel(bindings=bindings, libraries=[spec])


def test_real_portfolio_audit_schema_is_checkable_through_nested_call(monkeypatch):
    calls = []
    install_read_only_binding_replies(monkeypatch, calls)
    spec = portfolio_audit_spec()
    kernel = kernel_for(spec)

    result = kernel.execute("handle = lib.program_runtime.portfolio_audit(min_rung='S3', window_days=0)\nprint(str(handle.head(1)[0]) + ' ' + str(handle.meta()['output_schema_validation']))")

    assert result["ok"], result.get("error", result)
    assert "program-runtime.portfolio-audit" in result["stdout"]
    assert "'state': 'validated'" in result["stdout"]
    assert calls == ["program-runtime/library/list", "program-runtime/programs/portfolio"], result["stdout"]


def test_real_schema_metadata_is_checkable_instead_of_unavailable():
    metadata = library_result_metadata(portfolio_audit_spec())

    assert metadata["output_schema_validation"] == {"state": "checkable"}


def test_real_declared_schema_missing_refuses_before_child_or_binding_invocation(monkeypatch):
    calls = []
    install_read_only_binding_replies(monkeypatch, calls)
    child_execs = []
    original_exec = builtins.exec

    def tracked_exec(code, *args, **kwargs):
        if getattr(code, "co_filename", "").startswith("<library:portfolio-audit>"):
            child_execs.append(code.co_filename)
        return original_exec(code, *args, **kwargs)

    monkeypatch.setattr(engine, "exec", tracked_exec, raising=False)
    spec = portfolio_audit_spec(include_runtime_schema=False)
    kernel = kernel_for(spec)

    parent = """envelope = program.envelope('program-runtime.setpoint-read', '1', phase='collect')
try:
    lib.program_runtime.portfolio_audit(min_rung='S3', window_days=0)
except program.BindingError as exc:
    status, klass = program.classify(exc)
    envelope['status'] = status
    envelope['errors'].append({'class': klass, 'detail': str(exc), 'where': 'portfolio-audit'})
else:
    program_runtime.library.list(limit=1)
envelope['phase'] = 'report'
program.report()"""
    result = kernel.execute(parent)

    assert result["ok"], result.get("error", result)
    envelope = json.loads(result["stdout"])
    assert envelope["errors"][0]["class"] == "invalid_response"
    assert "declared output schema is unavailable for program-runtime.portfolio-audit" in envelope["errors"][0]["detail"]
    assert calls == [], f"child binding invocations preceded the schema refusal: {calls}; source executions={child_execs}"
    assert child_execs == []


def test_real_task_schema_missing_refuses_before_task_or_child_effect(monkeypatch):
    binding_calls = []
    install_read_only_binding_replies(monkeypatch, binding_calls)
    task_actions = []

    def record_task_action(self, action, **kwargs):
        task_actions.append(action)
        raise AssertionError(f"task action {action} ran before schema refusal")

    monkeypatch.setattr(Tasks, "_bridge", record_task_action)
    child_execs = []
    original_exec = builtins.exec

    def tracked_exec(code, *args, **kwargs):
        if getattr(code, "co_filename", "").startswith("<library:portfolio-audit>"):
            child_execs.append(code.co_filename)
        return original_exec(code, *args, **kwargs)

    monkeypatch.setattr(engine, "exec", tracked_exec, raising=False)
    spec = portfolio_audit_spec(include_runtime_schema=False)
    spec["declaration"]["learning_task"] = {"scope": "fixture", "operation": "portfolio-audit"}
    kernel = kernel_for(spec)
    parent = """envelope = program.envelope('fixture.parent', '1', phase='collect')
try:
    tasks.run(operation='program-runtime.portfolio-audit', inputs={'min_rung':'S3','window_days':0})
except program.BindingError as exc:
    status, klass = program.classify(exc)
    envelope['status'] = status
    envelope['errors'].append({'class': klass, 'detail': str(exc), 'where': 'portfolio-audit'})
else:
    envelope['status'] = 'failed'
envelope['phase'] = 'report'
program.report()"""

    result = kernel.execute(parent)

    assert result["ok"], result.get("error", result)
    envelope = json.loads(result["stdout"])
    assert envelope["errors"][0]["class"] == "invalid_response"
    assert "declared output schema is unavailable for program-runtime.portfolio-audit" in envelope["errors"][0]["detail"]
    assert task_actions == [], f"task effects preceded schema refusal: {task_actions}"
    assert binding_calls == [], f"child binding effects preceded schema refusal: {binding_calls}"
    assert child_execs == [], f"child execution preceded schema refusal: {child_execs}"
