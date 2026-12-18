"""Research Model owner checks for managed child-submitted Reach receipts."""

import copy
import contextlib
import hashlib
import io
import json
import shutil
import sys
import tempfile
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import model  # noqa: E402
import model_checks  # noqa: E402
import result_contract  # noqa: E402

FIXTURE_HOME = HERE / "testdata" / "collectors" / "vrooli" / "research"
TOPIC = "device-control-and-ambient-devices"
CHECK = "dc7-suite-success"
TARGET = "moto-g7"
WORKSTREAM = "DC7"
MODEL_REF = f"topics/{TOPIC}/model/MODEL.json"


def digest(data):
    return hashlib.sha256(data).hexdigest()


def contract_snapshot(home, *, method=None, target=TARGET, check_id=CHECK, kind="command"):
    model_path = home / "topics" / TOPIC / "model" / "MODEL.json"
    source = json.loads(model_path.read_text())
    check = next(row for row in source["checks"] if row["id"] == check_id)
    if method is None:
        method = {"kind": "command", "command": check["command"]} if kind == "command" else (
            {"kind": "results", "rule": check["results"]} if kind == "results" else {"kind": "manual"})
    content = {
        "schema": result_contract.SCHEMA,
        "topic": TOPIC,
        "workstream": WORKSTREAM,
        "source_model": {"path": MODEL_REF, "sha256": digest(model_path.read_bytes())},
        "required_result": {"state": "unknown", "dimensions": []},
        "quality_gates": {"state": "known" if kind != "manual" else "unknown", "checks": [{
            "id": check_id, "name": check.get("name", "fixture"), "state": "known" if kind != "manual" else "unknown",
            "targets": check.get("targets", [target]), "method": method, "observations": [],
        }]},
        "needed_by": {"state": "unknown", "value": None, "source": None, "references": []},
        "evidence_refs": [],
    }
    content["revision_sha256"] = result_contract._digest(result_contract._revision_content(content))
    content["snapshot_sha256"] = result_contract._digest(content)
    return content


class ChildReceiptVerificationTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.home = Path(temp.name) / "research"
        shutil.copytree(FIXTURE_HOME, self.home)
        self.model_path = self.home / "topics" / TOPIC / "model" / "MODEL.json"
        source = json.loads(self.model_path.read_text())
        self.check = next(row for row in source["checks"] if row["id"] == CHECK)
        self.check["command"] = "true"
        self.check.pop("results", None)
        self.model_path.write_text(json.dumps(source))

    def run_check(self, command=None):
        if command is not None:
            source = json.loads(self.model_path.read_text())
            next(row for row in source["checks"] if row["id"] == CHECK)["command"] = command
            self.model_path.write_text(json.dumps(source))
        with contextlib.redirect_stdout(io.StringIO()):
            code = model_checks.main(["run", "--home", str(self.home), "--topic", TOPIC,
                                      "--check", CHECK, "--target", TARGET, "--json"])
        self.assertEqual(code, 0)
        receipt_dir = self.home / "topics" / TOPIC / "model" / "receipts"
        [receipt] = sorted(receipt_dir.glob("check-dc7-suite-success-moto-g7-*.json"))[-1:]
        return receipt

    def request(self, receipt, snapshot=None, *, ref=None, sha=None, revision=None, check=CHECK, target=TARGET):
        snapshot = snapshot or contract_snapshot(self.home)
        return model_checks.verify_child_receipt(self.home, {
            "contract_snapshot": json.dumps(snapshot),
            "contract_revision_sha256": revision or snapshot["revision_sha256"],
            "check": check, "target": target,
            "ref": str(ref or receipt), "sha256": sha or digest(receipt.read_bytes()),
        })

    def test_canonical_pass_receipt_is_verified_against_frozen_gate_and_latest_reading(self):
        receipt = self.run_check()
        result = self.request(receipt)
        self.assertEqual(result["state"], "verified", result)
        self.assertEqual((result["result"], result["value"], result["contract_revision_sha256"]),
                         ("pass", 1, contract_snapshot(self.home)["revision_sha256"]))

    def test_verified_failure_is_evidence_of_a_failed_gate_not_invalid_receipt(self):
        receipt = self.run_check("false")
        result = self.request(receipt)
        self.assertEqual((result["state"], result["result"], result["value"]), ("verified", "fail", 0), result)

    def test_command_receipt_can_span_multiple_seconds(self):
        receipt = self.run_check("sleep 1.1; true")
        result = self.request(receipt)
        self.assertEqual(result["state"], "verified", result)

    def test_wrong_declared_digest_is_unknown(self):
        receipt = self.run_check()
        result = self.request(receipt, sha="0" * 64)
        self.assertEqual(result["state"], "unknown")
        self.assertEqual(result["reason"], "submitted_receipt_digest_mismatch")

    def test_wrong_target_is_unknown(self):
        receipt = self.run_check()
        result = self.request(receipt, target="api36-emulator")
        self.assertEqual(result["state"], "unknown")

    def test_wrong_revision_is_unknown(self):
        receipt = self.run_check()
        result = self.request(receipt, revision="0" * 64)
        self.assertEqual(result["state"], "unknown")
        self.assertEqual(result["reason"], "frozen_contract_revision_mismatch")

    def test_duplicate_frozen_check_is_ambiguous_and_unknown(self):
        receipt = self.run_check()
        snapshot = contract_snapshot(self.home)
        snapshot["quality_gates"]["checks"].append(copy.deepcopy(snapshot["quality_gates"]["checks"][0]))
        snapshot["revision_sha256"] = result_contract._digest(result_contract._revision_content(snapshot))
        snapshot.pop("snapshot_sha256")
        snapshot["snapshot_sha256"] = result_contract._digest(snapshot)
        result = self.request(receipt, snapshot)
        self.assertEqual(result["state"], "unknown")
        self.assertEqual(result["reason"], "frozen_contract_check_missing_or_ambiguous")

    def test_frozen_method_mismatch_is_unknown(self):
        receipt = self.run_check()
        snapshot = contract_snapshot(self.home, method={"kind": "command", "command": "false"})
        result = self.request(receipt, snapshot)
        self.assertEqual(result["state"], "unknown")
        self.assertEqual(result["reason"], "frozen_contract_method_does_not_match_source_model")

    def test_source_model_revision_change_is_unknown(self):
        receipt = self.run_check()
        snapshot = contract_snapshot(self.home)
        source = json.loads(self.model_path.read_text())
        next(row for row in source["checks"] if row["id"] == CHECK)["command"] = "false"
        self.model_path.write_text(json.dumps(source))
        result = self.request(receipt, snapshot)
        self.assertEqual(result["state"], "unknown")
        self.assertEqual(result["reason"], "source_model_revision_is_not_current")

    def test_path_escape_and_symlink_are_unknown(self):
        receipt = self.run_check()
        elsewhere = self.home / "outside.json"
        shutil.copyfile(receipt, elsewhere)
        escaped = self.request(receipt, ref=str(elsewhere))
        self.assertEqual(escaped["state"], "unknown")
        link = receipt.with_name("receipt-link.json")
        link.symlink_to(receipt)
        linked = self.request(receipt, ref=str(link))
        self.assertEqual(linked["state"], "unknown")

    def test_unbounded_receipt_is_unknown(self):
        receipt = self.run_check()
        receipt.write_bytes(b"x" * (model_checks.MAX_CHILD_RECEIPT_BYTES + 1))
        result = self.request(receipt)
        self.assertEqual(result["state"], "unknown")

    def test_superseded_receipt_is_unknown(self):
        first = self.run_check()
        second = self.run_check()
        self.assertNotEqual(first, second)
        result = self.request(first)
        self.assertEqual(result["state"], "unknown")
        self.assertEqual(result["reason"], "canonical_receipt_was_superseded")

    def test_results_file_change_is_unknown(self):
        results = self.home / "topics" / TOPIC / "gate-results.json"
        results.write_text(json.dumps([{"target": TARGET, "value": 5}]))
        source = json.loads(self.model_path.read_text())
        check = next(row for row in source["checks"] if row["id"] == CHECK)
        check.pop("command", None)
        check["results"] = {"files": "gate-results.json", "where": {"target": "<target>"},
                            "column": "value", "below": 100}
        self.model_path.write_text(json.dumps(source))
        receipt = self.run_check()
        contract = contract_snapshot(self.home, kind="results")
        results.write_text(json.dumps([{"target": TARGET, "value": 500}]))
        result = self.request(receipt, contract)
        self.assertEqual(result["state"], "unknown")
        self.assertEqual(result["reason"], "results_receipt_inputs_or_verdict_changed")

    def test_manual_gate_stays_unknown(self):
        receipt = self.run_check()
        contract = contract_snapshot(self.home, method={"kind": "manual"}, kind="manual")
        result = self.request(receipt, contract)
        self.assertEqual(result["state"], "unknown")
        self.assertEqual(result["reason"], "frozen_contract_gates_unknown")


if __name__ == "__main__":
    unittest.main()
