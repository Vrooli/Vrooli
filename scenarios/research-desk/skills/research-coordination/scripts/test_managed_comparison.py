import importlib.util
import json
from datetime import datetime, timezone
from pathlib import Path
import shutil
import tempfile
import unittest

SCRIPT = Path(__file__).with_name("managed_comparison.py")
spec = importlib.util.spec_from_file_location("managed_comparison", SCRIPT)
managed = importlib.util.module_from_spec(spec)
spec.loader.exec_module(managed)


class ManagedComparisonTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.home = Path(self.tmp.name)
        self.old_protocol = managed.PROTOCOL
        self.protocol = self.home / "protocol/MANAGED-PROTOCOL.md"
        self.protocol.parent.mkdir(parents=True)
        self.protocol.write_text("pinned pilot protocol\n")
        self.pin_protocol()
        managed.PROTOCOL = self.protocol
        cohort = self.home / "cohorts" / "window-a"
        cohort.mkdir(parents=True)
        (cohort / "PACKET.json").write_text(json.dumps({
            "schema": "research-desk.packet/v1", "commission_id": "window-a", "plan": {}
        }))
        self.cohort = cohort
        self.spec_path = self.home / "plan-input.json"
        self.lock_path = self.home / "state/instance.lock"
        self.write("evidence/match.md", "independent matching review\n")
        self.write("cases/a.json", '{"assignment":"A"}\n')
        self.write("cases/b.json", '{"assignment":"B"}\n')
        self.write("evidence/need-a.md", "case A is needed\n")
        self.write("evidence/need-b.md", "case B is needed\n")
        self.case_a = self.case("case-a", "cases/a.json", "evidence/need-a.md")
        self.case_b = self.case("case-b", "cases/b.json", "evidence/need-b.md")
        self.set_pairs([{"id": "pair-a", "cases": [self.case_a, self.case_b]}])

    def tearDown(self):
        managed.PROTOCOL = self.old_protocol
        if hasattr(self, "outside"):
            shutil.rmtree(self.outside, ignore_errors=True)
        self.tmp.cleanup()

    def pin_protocol(self):
        digest = managed.sha256(self.protocol.read_bytes()).hexdigest()
        self.protocol.with_suffix(self.protocol.suffix + ".sha256").write_text(f"{digest}  {self.protocol}\n")

    def write(self, rel, content):
        path = self.home / rel
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(content)
        return path

    def case(self, ident, source, need):
        return {
            "id": ident, "needed": True, "source": source, "need_evidence": need,
            "gate_ids": ["gate"], "gate_commands": ["make verify"],
            "expected_evidence": ["verified result.json"], "difficulty": "bounded",
            "parent": "owner-a", "tool_access": ["go"], "model": "model-a",
            "runner": "runner-a", "turn_budget": 4,
            "isolated_workspace": "separate temporary checkout",
        }

    def set_pairs(self, pairs):
        self.spec_path.write_text(json.dumps({
            "matching_receipt": "evidence/match.md", "windows": ["window-a"], "pairs": pairs,
        }))

    def register(self, **kwargs):
        return managed.register(
            self.home, "window-a", json.loads(self.spec_path.read_text()),
            {"operation": "research.launch", "target": "research-desk:commission/window-a"}, **kwargs,
        )

    def test_registers_and_locks_cases_and_independent_assignment(self):
        fixed = datetime(2026, 12, 7, 12, 0, tzinfo=timezone.utc)
        matching_digest = managed.sha256(b"independent matching review\n").hexdigest()
        need_digest = managed.sha256(b"case A is needed\n").hexdigest()
        plan = self.register(now=lambda: fixed, bit_source=lambda _: 1, lock_path=self.lock_path)
        pair = plan["windows"][0]["pairs"][0]
        self.assertEqual(pair["matching_receipt_sha256"], matching_digest)
        self.assertEqual(pair["cases"][0]["need_evidence_sha256"], need_digest)
        self.assertEqual(pair["random_bit"], 1)
        self.assertEqual(pair["locked_at"], pair["assigned_at"])
        self.assertEqual(pair["cases"][0]["fingerprint"], managed.sha256(b'{"assignment":"A"}\n').hexdigest())
        self.assertEqual(pair["input_sha256"], managed.canonical_hash(pair["cases"]))
        self.assertEqual(pair["assignment_sha256"], managed.canonical_hash({
            "pair_id": "pair-a", "input_sha256": pair["input_sha256"],
            "random_bit": 1, "assigned_at": fixed.isoformat(),
        }))
        registration_digest = plan["registration_sha256"]
        unsigned = {key: value for key, value in plan.items() if key != "registration_sha256"}
        self.assertEqual(registration_digest, managed.canonical_hash(unsigned))
        self.assertEqual(json.loads((self.cohort / managed.PLAN_NAME).read_text()), plan)
        self.write("evidence/match.md", "changed after registration\n")
        self.write("evidence/need-a.md", "changed after registration\n")
        stored = json.loads((self.cohort / managed.PLAN_NAME).read_text())
        stored_pair = stored["windows"][0]["pairs"][0]
        self.assertEqual(stored_pair["matching_receipt_sha256"], matching_digest)
        self.assertEqual(stored_pair["cases"][0]["need_evidence_sha256"], need_digest)
        self.assertNotEqual(matching_digest, managed.sha256((self.home / "evidence/match.md").read_bytes()).hexdigest())
        self.assertNotEqual(need_digest, managed.sha256((self.home / "evidence/need-a.md").read_bytes()).hexdigest())
        with self.assertRaisesRegex(managed.Refused, "already locked"):
            self.register(bit_source=lambda _: 0, lock_path=self.lock_path)

    def test_verifies_registered_plan_and_all_retained_hashes(self):
        plan = self.register(lock_path=self.lock_path, bit_source=lambda _: 1)
        verified = managed.verify(self.home, "window-a")
        self.assertEqual(verified["registration_sha256"], plan["registration_sha256"])

        self.write("cases/a.json", '{"assignment":"changed"}\n')
        with self.assertRaisesRegex(managed.Refused, "input changed after registration"):
            managed.verify(self.home, "window-a")
        self.write("cases/a.json", '{"assignment":"A"}\n')

        self.write("evidence/match.md", "changed matching review\n")
        with self.assertRaisesRegex(managed.Refused, "matching receipt changed"):
            managed.verify(self.home, "window-a")
        self.write("evidence/match.md", "independent matching review\n")

        self.write("evidence/need-a.md", "changed need evidence\n")
        with self.assertRaisesRegex(managed.Refused, "need evidence changed"):
            managed.verify(self.home, "window-a")

    def test_refuses_changed_packet_protocol_or_registration_hash(self):
        self.register(lock_path=self.lock_path, bit_source=lambda _: 1)
        packet_path = self.cohort / "PACKET.json"
        packet_path.write_text(packet_path.read_text() + " ")
        with self.assertRaisesRegex(managed.Refused, "packet does not match"):
            managed.verify(self.home, "window-a")

        packet_path.write_text(json.dumps({
            "schema": "research-desk.packet/v1", "commission_id": "window-a", "plan": {}
        }))
        self.protocol.write_text("changed protocol\n")
        with self.assertRaisesRegex(managed.Refused, "pinned SHA-256"):
            managed.verify(self.home, "window-a")

        self.protocol.write_text("pinned pilot protocol\n")
        self.pin_protocol()
        plan_path = self.cohort / managed.PLAN_NAME
        plan = json.loads(plan_path.read_text())
        plan["registered_at"] = "tampered"
        plan_path.write_text(json.dumps(plan))
        with self.assertRaisesRegex(managed.Refused, "registration SHA-256"):
            managed.verify(self.home, "window-a")

    def test_missing_plan_is_not_pilot_opt_in(self):
        self.assertIsNone(managed.verify(self.home, "window-a"))

    def test_refuses_missing_or_incompatible_real_cases(self):
        missing = self.case("case-b", "cases/missing.json", "evidence/need-b.md")
        self.set_pairs([{"id": "pair-a", "cases": [self.case_a, missing]}])
        with self.assertRaisesRegex(managed.Refused, "does not exist"):
            self.register(lock_path=self.lock_path)
        incompatible = {**self.case_b, "model": "different-model"}
        self.set_pairs([{"id": "pair-a", "cases": [self.case_a, incompatible]}])
        with self.assertRaisesRegex(managed.Refused, "incompatible model"):
            self.register(lock_path=self.lock_path)
        self.assertFalse((self.cohort / managed.PLAN_NAME).exists())

    def test_refuses_missing_or_foreign_window_identity(self):
        raw = json.loads(self.spec_path.read_text())
        raw.pop("windows")
        self.spec_path.write_text(json.dumps(raw))
        with self.assertRaisesRegex(managed.Refused, "name exactly one real window"):
            self.register(lock_path=self.lock_path)
        raw["windows"] = ["window-1"]
        self.spec_path.write_text(json.dumps(raw))
        with self.assertRaisesRegex(managed.Refused, "exact prepared commission id"):
            self.register(lock_path=self.lock_path)

    def test_refuses_matching_cases_with_different_expected_evidence(self):
        different = {**self.case_b, "expected_evidence": ["other evidence.json"]}
        self.set_pairs([{"id": "pair-a", "cases": [self.case_a, different]}])
        with self.assertRaisesRegex(managed.Refused, "incompatible expected_evidence"):
            self.register(lock_path=self.lock_path)

    def test_refuses_duplicate_input_content_even_at_distinct_paths(self):
        self.write("cases/b.json", '{"assignment":"A"}\n')
        self.set_pairs([{"id": "pair-a", "cases": [self.case_a, self.case_b]}])
        with self.assertRaisesRegex(managed.Refused, "content fingerprint"):
            self.register(lock_path=self.lock_path)

    def test_refuses_symlinked_cohorts_ancestor(self):
        outside = self.home.parent / f"{self.home.name}-outside-cohorts"
        self.outside = outside
        outside.mkdir()
        outside_cohort = outside / "window-a"
        outside_cohort.mkdir()
        (outside_cohort / "PACKET.json").write_text((self.cohort / "PACKET.json").read_text())
        shutil.rmtree(self.home / "cohorts")
        (self.home / "cohorts").symlink_to(outside, target_is_directory=True)
        with self.assertRaisesRegex(managed.Refused, "real directory under the research home"):
            self.register(lock_path=self.lock_path)

    def test_refuses_started_or_incompatible_commission(self):
        (self.cohort / "LAUNCH.json").write_text("{}")
        with self.assertRaisesRegex(managed.Refused, "before launch"):
            self.register(lock_path=self.lock_path)

    def test_refuses_a_pair_without_explicit_need(self):
        no_need = {**self.case_b, "needed": False}
        self.set_pairs([{"id": "pair-a", "cases": [self.case_a, no_need]}])
        with self.assertRaisesRegex(managed.Refused, "needed=true"):
            self.register(lock_path=self.lock_path)


if __name__ == "__main__":
    unittest.main()
