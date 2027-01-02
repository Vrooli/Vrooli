"""Offline control-flow checks for cloud-qemu-qualification cleanup.

These tests execute only the program's Python functions against local fakes;
they never call Program Runtime, Scenario-to-Cloud, Compute Manager or QEMU.
"""

from __future__ import annotations

import pathlib
import unittest


PROGRAM_SOURCE = pathlib.Path(__file__).resolve().parents[2] / ".vrooli/program-runtime/cloud-qemu-qualification.py"


class FakeBindingError(Exception):
    pass


class FakeProgram:
    BindingError = FakeBindingError

    def __init__(self, input_values=None):
        self.input_values = input_values or {}
        self.envelope_value = None
        self.states = None

    def inputs(self):
        return self.input_values

    def envelope(self, name, version):
        self.envelope_value = {"name": name, "version": version, "status": "running", "errors": [], "evidence": [], "signals": {}}
        return self.envelope_value

    def fail(self, status, klass, detail, where):
        self.envelope_value["status"] = status
        self.envelope_value["errors"].append({"class": klass, "detail": str(detail), "where": where})
        return "report"

    def classify(self, _exc):
        return "failed", "binding_error"

    def run(self, states, _start):
        # Capturing the state table verifies the source loads without executing
        # any state or effect.
        self.states = states


class FakeRows:
    def __init__(self, rows):
        self.rows = rows

    def head(self, limit):
        return self.rows[:limit]


class FakeQEMU:
    def __init__(self, *, release_results=None, release_errors=None, acquire_errors=None, current=None):
        self.release_results = list(release_results or [])
        self.release_errors = list(release_errors or [])
        self.acquire_errors = list(acquire_errors or [])
        self.current = current or {}
        self.released = []
        self.get_ids = []
        self.acquire_keys = []

    def get(self, *, instance_id):
        self.get_ids.append(instance_id)
        return FakeRows([self.current])

    def release(self, *, instance_id, _confirm):
        self.released.append((instance_id, _confirm))
        if self.release_errors:
            error = self.release_errors.pop(0)
            if error:
                raise error
        return FakeRows([self.release_results.pop(0) if self.release_results else {"instanceId": instance_id, "status": "destroyed"}])

    def acquire(self, **kwargs):
        self.acquire_keys.append(kwargs["idempotency_key"])
        if self.acquire_errors:
            raise self.acquire_errors.pop(0)
        return FakeRows([])


class FakeS2C:
    def __init__(self, qemu):
        self.qemu = qemu


def load_program(input_values=None):
    fake_program = FakeProgram(input_values)
    scope = {"program": fake_program, "scenario_to_cloud": None, "validate": lambda *_args, **_kwargs: None}
    exec(compile(PROGRAM_SOURCE.read_text(), str(PROGRAM_SOURCE), "exec"), scope)
    return scope, fake_program


class QEMUCleanupProgramTests(unittest.TestCase):
    def test_missing_authorization_refuses_before_any_target_binding(self):
        scope, program = load_program({
            "request_id": "qemu-no-auth-test",
            "release_ref": "sha256:" + "a" * 64,
            "target_ref": "compute-manager:fixture-1",
            "environment_ref": "fixture:staging",
            "workload_ref": "lpbs:rehearsal",
        })

        self.assertEqual(scope["step_validate"](), "report")
        self.assertEqual(program.envelope_value["status"], "refused")
        self.assertEqual(program.envelope_value["errors"][0]["class"], "no_authorization")
        self.assertEqual(program.envelope_value["errors"][0]["where"], "validate")
        self.assertEqual(program.envelope_value["evidence"], [])
        self.assertEqual(program.envelope_value["signals"]["standing"], "refused")
        self.assertIsNone(scope["scenario_to_cloud"])

    def prepare_owned(self, qemu, *, provider="local-qemu", region="local"):
        scope, program = load_program()
        scope["scenario_to_cloud"] = FakeS2C(qemu)
        scope["acquired_manager_id"] = "cm-qemu-test-1"
        scope["acquired_provider"] = provider
        scope["acquired_region"] = region
        scope["pending_completion"] = {"status": "ok"}
        scope["envelope"]["signals"]["cleanup"] = {"standing": "release_required"}
        scope["envelope"]["signals"]["release"] = {}
        return scope, program

    def test_matching_destroy_receipt_completes_success_only_after_release(self):
        qemu = FakeQEMU(release_results=[{"instanceId": "cm-qemu-test-1", "status": "destroyed"}])
        scope, program = self.prepare_owned(qemu)
        self.assertEqual(scope["step_cleanup"](), "report")
        self.assertEqual(qemu.released, [("cm-qemu-test-1", True)])
        self.assertEqual(program.envelope_value["status"], "ok")
        self.assertEqual(program.envelope_value["signals"]["cleanup"]["standing"], "released")

    def test_lost_release_reply_retries_only_exact_manager_id(self):
        qemu = FakeQEMU(release_errors=[FakeBindingError("reply lost"), None])
        scope, program = self.prepare_owned(qemu)
        self.assertEqual(scope["step_cleanup"](), "report")
        self.assertEqual([item[0] for item in qemu.released], ["cm-qemu-test-1", "cm-qemu-test-1"])
        self.assertTrue(program.envelope_value["signals"]["cleanup"]["release_reconciled"])
        self.assertEqual(program.envelope_value["signals"]["release"]["status"], "destroyed")

    def test_nonterminal_operation_defers_release_for_reconciliation(self):
        qemu = FakeQEMU()
        scope, program = self.prepare_owned(qemu)
        result = scope["defer_cleanup"]("operation_pending", "operation op-1 still running", "classify")
        self.assertEqual(result, "report")
        self.assertEqual(qemu.released, [])
        self.assertEqual(program.envelope_value["signals"]["cleanup"]["standing"], "deferred_for_reconciliation")
        self.assertEqual(program.envelope_value["signals"]["cleanup"]["manager_instance_id"], "cm-qemu-test-1")

    def test_unknown_provider_is_read_back_before_release(self):
        qemu = FakeQEMU(current={"managerInstanceId": "cm-qemu-test-1", "provider": "local-qemu", "region": "local"})
        scope, _program = self.prepare_owned(qemu, provider="")
        scope["step_cleanup"]()
        self.assertEqual(qemu.get_ids, ["cm-qemu-test-1"])
        self.assertEqual(qemu.released, [("cm-qemu-test-1", True)])

    def test_unknown_acquire_retries_same_key_and_reports_reconciliation(self):
        qemu = FakeQEMU(acquire_errors=[FakeBindingError("timeout"), FakeBindingError("still unavailable")])
        scope, program = load_program()
        scope["scenario_to_cloud"] = FakeS2C(qemu)
        scope["request_id"] = "unit-rid"
        self.assertEqual(scope["step_acquire"](), "report")
        self.assertEqual(qemu.acquire_keys, ["unit-rid-qemu", "unit-rid-qemu"])
        self.assertEqual(program.envelope_value["signals"]["cleanup"]["standing"], "acquire_unknown")
        self.assertEqual(program.envelope_value["signals"]["cleanup"]["acquire_idempotency_key"], "unit-rid-qemu")
        self.assertEqual(qemu.released, [])


if __name__ == "__main__":
    unittest.main()
