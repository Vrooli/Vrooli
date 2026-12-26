from pathlib import Path
from types import SimpleNamespace


SOURCE = Path(__file__).resolve().parents[2] / ".vrooli/program-runtime/scenario-wait.py"


class Handle:
    def __init__(self, result):
        self.result = result

    def meta(self):
        return self.result


class Program:
    def __init__(self, inputs):
        self._inputs = inputs
        self.envelope = None

    def inputs(self):
        return self._inputs

    def report(self, envelope):
        self.envelope = envelope


class ScenarioBindings:
    def __init__(self, status_result, wait_result=None, status_error=None):
        self.status_result = status_result
        self.wait_result = wait_result or {}
        self.status_error = status_error
        self.status_calls = 0
        self.wait_calls = 0

    def status(self, *, name):
        self.status_calls += 1
        if self.status_error:
            raise self.status_error
        return Handle(self.status_result)

    def wait(self, *, name, timeout):
        self.wait_calls += 1
        return Handle(self.wait_result)


def execute(inputs, bindings):
    program = Program(inputs)
    exec(compile(SOURCE.read_text(), str(SOURCE), "exec"), {
        "program": program,
        "vrooli": SimpleNamespace(scenario=bindings),
    })
    return program.envelope


def test_healthy_registry_wait_with_proto3_omitted_zero_exit_code_is_ok():
    bindings = ScenarioBindings(
        {"status": "running", "health_status": "healthy"},
        # ProtoJSON omits scalar defaults, including healthy's exitCode=0.
        {"scenario": "program-runtime", "verdict": "healthy", "source": "registry", "waitedSeconds": 0},
    )

    result = execute({"scenario": "program-runtime", "timeout_seconds": 1}, bindings)

    assert result["status"] == "ok"
    assert result["signals"]["verdict"] == "healthy"
    assert result["signals"]["exit_code"] == 0
    assert result["signals"]["waited_seconds"] == 0
    assert result["errors"] == []
    assert bindings.status_calls == 1
    assert bindings.wait_calls == 1


def test_status_refusal_stays_unavailable_and_never_calls_wait():
    bindings = ScenarioBindings({}, status_error=RuntimeError("scenario missing"))

    result = execute({"scenario": "missing-scenario", "timeout_seconds": 1}, bindings)

    assert result["status"] == "unavailable"
    assert result["errors"][0]["class"] == "scenario_unreachable"
    assert result["evidence"] == []
    assert bindings.status_calls == 1
    assert bindings.wait_calls == 0


def test_explicit_timeout_code_remains_partial():
    bindings = ScenarioBindings(
        {"status": "running", "health_status": "healthy"},
        {"verdict": "timeout", "exitCode": 124, "source": "attached", "waitedSeconds": 1},
    )

    result = execute({"scenario": "program-runtime", "timeout_seconds": 1}, bindings)

    assert result["status"] == "partial"
    assert result["signals"]["exit_code"] == 124
