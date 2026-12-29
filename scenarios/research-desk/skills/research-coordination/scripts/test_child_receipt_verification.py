"""Research Model owner checks for managed child-submitted Reach receipts."""

import copy
import datetime as dt
import contextlib
import hashlib
import io
import json
import os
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

    def test_no_frozen_gates_directs_climbs_to_readings_without_releasing_work(self):
        contract = contract_snapshot(self.home)
        contract["quality_gates"] = {"state": "unknown", "checks": []}
        contract.pop("snapshot_sha256")
        contract["revision_sha256"] = result_contract._digest(result_contract._revision_content(contract))
        contract["snapshot_sha256"] = result_contract._digest(contract)
        packet = {"plan": {"rows": [{"topic": TOPIC, "ws": WORKSTREAM, "result_contract": contract}]}}
        with self.assertRaisesRegex(ValueError, "no frozen Reach checks.*model.py reading"):
            model_checks.frozen_checks(self.home, packet, TOPIC, WORKSTREAM, [CHECK])
        self.assertEqual(model_checks.frozen_checks(self.home, packet, TOPIC, WORKSTREAM, None)[1], [])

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

    def test_handoff_requires_all_frozen_targets_and_a_current_contract(self):
        folder = self.home / "cohorts" / "fixture"
        folder.mkdir(parents=True, exist_ok=True)

        def freeze(command):
            source = json.loads(self.model_path.read_text())
            check = next(row for row in source["checks"] if row["id"] == CHECK)
            check["command"] = command
            self.model_path.write_text(json.dumps(source))
            contract = contract_snapshot(self.home)
            packet = {"schema": "research-desk.packet/v1", "commission_id": "fixture",
                      "plan": {"rows": [{"topic": TOPIC, "ws": WORKSTREAM, "result_contract": contract}]}}
            (folder / "PACKET.json").write_text(json.dumps(packet))
            return check["targets"]

        def run(expected, *extra):
            with contextlib.redirect_stdout(io.StringIO()) as output, contextlib.redirect_stderr(io.StringIO()) as errors:
                code = model_checks.main(["handoff", "--home", str(self.home), "--commission", "fixture",
                                          "--topic", TOPIC, "--ws", WORKSTREAM, "--check", CHECK, "--json", *extra])
            self.assertEqual(code, expected, errors.getvalue() + output.getvalue())
            if code != 2:
                report = json.loads(output.getvalue())
                self.assertEqual(report["ready"], expected == 0)
                return report["checks"]

        targets = freeze("true")
        run(2, "--check", "not-in-contract")
        self.assertFalse(list(self.model_path.parent.glob("receipts/check-*.json")))
        rows = run(0)
        self.assertEqual([r["target"] for r in rows], targets)
        self.assertTrue(all(r["verification"]["state"] == "verified" for r in rows))
        self.model_path.write_text(self.model_path.read_text() + " ")
        run(2)
        freeze("false")
        self.assertEqual(run(1)[0]["verification"]["result"], "fail")
        freeze("exit 75")
        self.assertIsNone(run(1)[0]["value"])

    def test_consumer_rechecks_complete_packet_bound_evidence_without_running_commands(self):
        folder = self.home / "cohorts" / "fixture"
        folder.mkdir(parents=True, exist_ok=True)
        path = folder / "PACKET.json"
        edge = {"topic": TOPIC, "producer": WORKSTREAM, "consumers": ["DC8"], "checks": [CHECK]}
        contract = contract_snapshot(self.home)
        packet = {"schema": "research-desk.packet/v1", "commission_id": "fixture",
                  "spec": {"topics": [TOPIC], "handoffs": [edge]},
                  "plan": {"rows": [{"topic": TOPIC, "ws": WORKSTREAM, "result_contract": contract},
                                    {"topic": TOPIC, "ws": "DC8"}]}}
        path.write_text(json.dumps(packet))
        release = folder / "handoffs" / f"{TOPIC}--{WORKSTREAM}.json"
        common = ["--home", str(self.home), "--commission", "fixture", "--topic", TOPIC, "--json"]
        publish = ["handoff", *common, "--ws", WORKSTREAM, "--check"]
        verify = ["verify-handoff", *common, "--packet-sha256", digest(path.read_bytes()), "--ws"]

        def call(argv, expected):
            with contextlib.redirect_stdout(io.StringIO()) as output, contextlib.redirect_stderr(io.StringIO()) as errors:
                code = model_checks.main(argv)
            self.assertEqual(code, expected, errors.getvalue() + output.getvalue())
            if code != 2:
                report = json.loads(output.getvalue())
                self.assertEqual(report["ready"], expected == 0)
                return report

        call([*verify, WORKSTREAM], 0)
        call([*verify, "DC8"], 1)
        call([*publish, CHECK], 0)
        original = release.read_bytes()
        receipt = json.loads(original)
        self.assertEqual(receipt["packet_sha256"], digest(path.read_bytes()))
        self.assertEqual(receipt["revision"], contract["revision_sha256"])
        self.assertEqual([r["target"] for r in receipt["checks"]], self.check["targets"])
        call([*verify, "DC8"], 0)
        call([*verify, "DC8"], 0)
        self.assertEqual(release.read_bytes(), original)
        receipt["checks"].pop()
        release.write_text(json.dumps(receipt))
        call([*verify, "DC8"], 1)
        release.write_bytes(original)
        self.run_check()
        self.assertIn("superseded", call([*verify, "DC8"], 1)["reason"])
        call([*publish, CHECK], 0)
        path.write_text(path.read_text() + " ")
        call([*verify, WORKSTREAM], 1)
        verify[-2] = digest(path.read_bytes())
        self.assertIn("stale", call([*verify, "DC8"], 1)["reason"])
        call([*publish, "other"], 2)
        self.assertFalse(release.exists())

    def test_command_evidence_is_rechecked_after_the_worker_stops(self):
        artifact = self.model_path.parent.parent / "review.txt"
        artifact.write_bytes(b"original")
        manifest = {"verified_inputs_sha256": {"review.txt": digest(artifact.read_bytes())}}
        receipt = self.run_check("echo '" + json.dumps(manifest) + "'")
        self.assertEqual(self.request(receipt)["state"], "verified")
        artifact.write_bytes(b"changed")
        self.assertEqual(self.request(receipt)["reason"], "command_receipt_inputs_changed")
        artifact.unlink()
        self.assertEqual(self.request(receipt)["reason"], "command_receipt_inputs_changed")

    def test_closeout_matches_original_command_only_with_current_intact_evidence(self):
        artifact = self.model_path.parent.parent / "review.txt"
        artifact.write_bytes(b"original")
        manifest = {"verified_inputs_sha256": {"review.txt": digest(artifact.read_bytes())}}
        first = self.run_check("echo '" + json.dumps(manifest) + "'")
        end = dt.datetime.now(dt.timezone.utc)
        topic = model.Topic(self.home, TOPIC)
        model_checks.record(topic, self.check, TARGET, "command",
                            {"value": None, "detail": {"unknown": "unavailable"}}, None)
        after_unknown = dt.datetime.now(dt.timezone.utc)
        current = self.run_check()
        self.assertEqual(self.request(first)["reason"], "canonical_receipt_was_superseded")

        def review(cutoff):
            row = {"check": CHECK, "target": TARGET, "receipt": str(current), "sha256": digest(current.read_bytes())}
            model_checks.verify_rows(self.home, contract_snapshot(self.home), [row], review_end=cutoff)
            return row["verification"]

        verified = review(end)
        self.assertEqual(verified["ref"], str(current))
        self.assertEqual(verified["original"]["ref"], str(first))
        self.assertLessEqual(model.parse_time(verified["original"]["measured_at"]), end)
        self.assertGreater(model.parse_time(verified["measured_at"]), end)
        self.assertNotIn("original", review(after_unknown))
        original = first.read_bytes()
        first.write_bytes(original + b" ")
        self.assertNotIn("original", review(end))
        first.write_bytes(original)
        artifact.write_bytes(b"changed")
        self.assertEqual(review(end)["reason"], "command_receipt_inputs_changed")

    def test_later_unpinned_pass_does_not_reconstruct_an_earlier_outcome(self):
        self.run_check()
        end = dt.datetime.now(dt.timezone.utc)
        latest = self.run_check()
        row = {"check": CHECK, "target": TARGET, "receipt": str(latest), "sha256": digest(latest.read_bytes())}
        self.assertTrue(model_checks.verify_rows(self.home, contract_snapshot(self.home), [row], review_end=end))
        self.assertNotIn("original", row["verification"])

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

    def test_command_measurement_precedes_recording_even_across_second_boundary(self):
        topic = model.Topic(self.home, TOPIC)
        for offset, expected in ((-2, "verified"), (60, "unknown")):
            finished = dt.datetime.now(dt.timezone.utc) + dt.timedelta(seconds=offset)
            result = model_checks.run_command(topic.dir.parent, "true", TARGET, 5)
            result.update(started_at=model_checks.receipt_time(finished - dt.timedelta(milliseconds=10)),
                          finished_at=model_checks.receipt_time(finished))
            row = model_checks.record(topic, self.check, TARGET, "command", result, None)
            verified = self.request(Path(row["receipt"]))
            self.assertEqual(verified["state"], expected, verified)
            if offset > 0:
                self.assertEqual(verified["reason"], "receipt_measurement_after_recording")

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

    def test_corpus_registration_preserves_only_the_original_assignment(self):
        source = json.loads(self.model_path.read_text())
        corpora = source.setdefault("references", {}).setdefault("corpora", [])
        corpora.append({"id": "original"})
        def write():
            self.model_path.write_text(json.dumps(source, ensure_ascii=False, indent=2) + "\n")
        write()
        receipt = self.run_check()
        snapshot = contract_snapshot(self.home)
        corpora.append({"id": "acquired"})
        write()
        self.assertEqual(self.request(receipt, snapshot)["state"], "verified")
        corpora.append({"id": "original"})
        write()
        self.assertEqual(self.request(receipt, snapshot)["state"], "unknown")
        corpora.pop()
        corpora[-2]["id"] = "replaced"
        write()
        self.assertEqual(self.request(receipt, snapshot)["state"], "unknown")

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

    def test_newer_unknown_receipt_supersedes_pass_without_appending_a_reading(self):
        receipt = self.run_check()
        topic = model.Topic(self.home, TOPIC)
        row = model_checks.record(topic, self.check, TARGET, "command",
                                  {"value": None, "detail": {"unknown": "unavailable"}}, None)
        self.assertFalse(row["appended"])
        self.assertEqual(self.request(receipt)["reason"], "canonical_receipt_was_superseded")

    def test_results_file_change_is_unknown(self):
        results = self.home / "topics" / TOPIC / "gate-results.json"
        results.write_text(json.dumps([{"target": TARGET, "value": 5}]))
        os.utime(results, (1700000000, 1700000000))
        source = json.loads(self.model_path.read_text())
        check = next(row for row in source["checks"] if row["id"] == CHECK)
        check.pop("command", None)
        check["results"] = {"files": "gate-results.json", "where": {"target": "<target>"},
                            "column": "value", "below": 100}
        self.model_path.write_text(json.dumps(source))
        receipt = self.run_check()
        contract = contract_snapshot(self.home, kind="results")
        self.assertEqual(self.request(receipt, contract)["state"], "verified")
        results.write_text(json.dumps([{"target": TARGET, "value": 500}]))
        result = self.request(receipt, contract)
        self.assertEqual(result["state"], "unknown")
        self.assertEqual(result["reason"], "results_receipt_inputs_or_verdict_changed")

    def test_manual_sibling_leaves_automated_evidence_verifiable(self):
        source = json.loads(self.model_path.read_text())
        manual = dict(self.check, id="dc7-review", name="Review")
        manual.pop("command")
        source["checks"].append(manual)
        self.model_path.write_text(json.dumps(source))
        receipt = self.run_check()
        snapshot = contract_snapshot(self.home)
        gates = snapshot["quality_gates"]
        gates["state"] = "unknown"
        gates["checks"].append(dict(gates["checks"][0], id=manual["id"], name=manual["name"],
                                    state="unknown", method={"kind": "manual"}))
        snapshot["revision_sha256"] = result_contract._digest(result_contract._revision_content(snapshot))
        snapshot.pop("snapshot_sha256")
        snapshot["snapshot_sha256"] = result_contract._digest(snapshot)
        self.assertEqual(self.request(receipt, snapshot)["state"], "verified")
        self.assertEqual(self.request(receipt, snapshot, check=manual["id"])["state"], "unknown")
        self.assertEqual(gates["state"], "unknown")

    def test_manual_gate_stays_unknown(self):
        receipt = self.run_check()
        contract = contract_snapshot(self.home, method={"kind": "manual"}, kind="manual")
        result = self.request(receipt, contract)
        self.assertEqual(result["state"], "unknown")
        self.assertEqual(result["reason"], "frozen_contract_gates_unknown")


if __name__ == "__main__":
    unittest.main()
