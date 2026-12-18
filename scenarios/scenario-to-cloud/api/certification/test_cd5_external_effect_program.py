"""Exercise the CD5 QEMU program's owner idempotency and receipt path offline."""

from __future__ import annotations

import pathlib
import unittest

PROGRAM_SOURCE = pathlib.Path(__file__).resolve().parents[2] / ".vrooli/program-runtime/cd5-qemu-instance-lifecycle.py"


class BindingLost(Exception):
    pass


class Program:
    BindingError = BindingLost

    def __init__(self, inputs):
        self._inputs = inputs
        self.value = None
        self.states = None

    def inputs(self):
        return self._inputs

    def envelope(self, name, version):
        self.value = {"name": name, "version": version, "status": "running", "errors": [], "evidence": [], "signals": {}}
        return self.value

    def run(self, states, _start):
        self.states = states


class Rows:
    def __init__(self, row):
        self.row = row

    def head(self, count):
        return [self.row][:count]


class QEMUOwner:
    def __init__(self, acquire_results, *, current=None, release_results=None):
        self.acquire_results = list(acquire_results)
        self.current = current or {}
        self.release_results = list(release_results or [])
        self.acquire_requests = []
        self.get_ids = []
        self.release_ids = []

    def acquire(self, **kwargs):
        self.acquire_requests.append(kwargs)
        outcome = self.acquire_results.pop(0)
        if isinstance(outcome, Exception):
            raise outcome
        return Rows(outcome)

    def get(self, *, instance_id):
        self.get_ids.append(instance_id)
        return Rows(self.current)

    def release(self, *, instance_id, _confirm):
        self.release_ids.append((instance_id, _confirm))
        outcome = self.release_results.pop(0) if self.release_results else {"instanceId": instance_id, "status": "destroyed"}
        if isinstance(outcome, Exception):
            raise outcome
        return Rows(outcome)


class ScenarioToCloud:
    def __init__(self, qemu):
        self.qemu = qemu


def load_program(owner, request_id="cd5-test-request"):
    program = Program({
        "request_id": request_id,
        "qemu_image": "/var/lib/vm/ubuntu-24.04-server-cloudimg-amd64.img",
        "qemu_image_sha256": "04e8f2461a16a44e78a370284471f29616cdd9baf1893df25807b71f985b6c94",
        "qemu_profile": "headless-linux",
        "authorization_ref": "operator-auth-receipt",
        "capacity_review_id": "capacity-review-1",
        "capacity_review_sha256": "a" * 64,
    })
    scope = {"program": program, "scenario_to_cloud": ScenarioToCloud(owner)}
    exec(compile(PROGRAM_SOURCE.read_text(), str(PROGRAM_SOURCE), "exec"), scope)
    return scope, program


def acquired(instance_id="cm-qemu-owned-1"):
    return {
        "managerInstanceId": instance_id,
        "provider": "local-qemu",
        "region": "local",
        "image": "/var/lib/vm/ubuntu-24.04-server-cloudimg-amd64.img",
        "target": {"computeManagerInstanceId": instance_id},
    }


def current(instance_id="cm-qemu-owned-1"):
    return {**acquired(instance_id), "status": "running"}


class CD5ExternalEffectProgramTests(unittest.TestCase):
    def test_lost_acquire_reply_reuses_request_key_then_releases_exact_owner_instance(self):
        owner = QEMUOwner([BindingLost("reply lost"), acquired()], current=current())
        scope, program = load_program(owner)
        self.assertEqual(scope["step_validate"](), "acquire")
        self.assertEqual(scope["step_acquire"](), "verify")
        self.assertEqual([r["idempotency_key"] for r in owner.acquire_requests], ["cd5-qemu:cd5-test-request"] * 2)
        self.assertTrue(program.value["signals"].get("acquire_reconciled"))
        self.assertEqual(scope["step_verify"](), "release")
        self.assertEqual(owner.get_ids, ["cm-qemu-owned-1"])
        self.assertEqual(scope["step_release"](), "report")
        self.assertEqual(owner.release_ids, [("cm-qemu-owned-1", True)])
        self.assertEqual(program.value["status"], "ok")
        self.assertEqual(program.value["signals"]["release"], {"instance_id": "cm-qemu-owned-1", "status": "destroyed"})
        self.assertIn("compute-manager-release:cm-qemu-owned-1:destroyed", program.value["evidence"])

    def test_unknown_release_reply_stays_failed_and_names_exact_owner_instance(self):
        owner = QEMUOwner([acquired()], current=current(), release_results=[BindingLost("reply lost")])
        scope, program = load_program(owner)
        self.assertEqual(scope["step_validate"](), "acquire")
        self.assertEqual(scope["step_acquire"](), "verify")
        self.assertEqual(scope["step_verify"](), "release")
        self.assertEqual(scope["step_release"](), "report")
        self.assertEqual(owner.release_ids, [("cm-qemu-owned-1", True)])
        self.assertEqual(program.value["status"], "failed")
        self.assertEqual(program.value["signals"]["release"]["instance_id"], "cm-qemu-owned-1")
        self.assertEqual(program.value["signals"]["release"]["status"], "unknown")
        self.assertIn("inspect that manager-owned instance", program.value["signals"]["next_action"])

    def test_unresolved_acquire_retries_only_same_id_and_never_claims_or_releases_instance(self):
        owner = QEMUOwner([BindingLost("first lost"), BindingLost("still unavailable")])
        scope, program = load_program(owner)
        self.assertEqual(scope["step_validate"](), "acquire")
        self.assertEqual(scope["step_acquire"](), "report")
        self.assertEqual([r["idempotency_key"] for r in owner.acquire_requests], ["cd5-qemu:cd5-test-request"] * 2)
        self.assertEqual(owner.get_ids, [])
        self.assertEqual(owner.release_ids, [])
        self.assertEqual(program.value["status"], "failed")
        self.assertIn("cd5-test-request", program.value["errors"][0]["detail"])


if __name__ == "__main__":
    unittest.main()
