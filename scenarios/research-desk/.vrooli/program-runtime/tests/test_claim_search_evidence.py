import builtins
from datetime import datetime, timedelta, timezone
from hashlib import sha256
import json
from pathlib import Path
import sys
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import MagicMock, Mock, patch


SCENARIO = Path(__file__).resolve().parents[3]
SOURCE = SCENARIO / ".vrooli/program-runtime/claim-search-evidence.py"
PREFLIGHT = SCENARIO.parent / "math-research/.vrooli/program-runtime/priority-preflight.json"
sys.path.insert(0, str(SCENARIO.parent / "program-runtime/kernel"))
from host.standalone import execute, resolve_inputs

CLAIM = "claim-" + "a" * 64
SOURCE_SHA = "b" * 64
PACKET_SHA = "c" * 64
EXECUTION_SHA = "d" * 64
COLLECTION_RUN = "prog_11111111-1111-1111-1111-111111111111"
WATCH_RUN = "prog_22222222-2222-2222-2222-222222222222"
DISCOVERY = "math-research.priority-discovery"
WATCH = "math-research.active-claim-watch"
PRIMARY = "https://arxiv.org/abs/2607.07851v1"
CANDIDATE = "https://arxiv.org/abs/1234.5678v2"


def timestamp(hours=1):
    return (datetime.now(timezone.utc) - timedelta(hours=hours)).isoformat(timespec="seconds")


def digest(value):
    return sha256(json.dumps(value, sort_keys=True, ensure_ascii=False, separators=(",", ":")).encode()).hexdigest()


def report(name, signals, status="ok"):
    return {"program": name, "version": "1", "status": status, "phase": "report", "signals": signals, "errors": [], "evidence": []}


def execution(identity, name, envelope):
    return {"id": identity, "programName": name, "programDigest": EXECUTION_SHA,
            "status": "PROGRAM_STATUS_SUCCEEDED", "stdout": json.dumps(envelope)}


class ClaimSearchEvidenceTest(unittest.TestCase):
    def setUp(self):
        self.contract = json.loads(SOURCE.with_suffix(".json").read_text())
        preflight = json.loads(PREFLIGHT.read_text())
        self.observation = {
            "kind": "PRIOR_WORK_KIND_PUBLISHED_RESULTS", "outcome": "PRIOR_WORK_OUTCOME_DIRECT_MATCH",
            "checked_at": timestamp(), "reference_url": CANDIDATE, "source": "arxiv", "attribution": "A. Author",
            "search_packet_sha256": PACKET_SHA, "candidate_id": "arxiv:1234.5678", "evidence_sha256": "e" * 64,
            "notes": "private notes",
        }
        self.review = report(preflight["name"], {
            "claim_id": CLAIM, "source_locator": PRIMARY, "source_document_sha256": SOURCE_SHA,
            "subproblem": "Exact case 199", "disposition": "prior_work_found",
            "reviewed_observation_count": 1, "reviewed_observations": [self.observation],
            "coverage_gap_count": 0, "coverage_gap_reasons": [], "coverage_gaps": [],
            "direct_match_count": 1, "direct_matches": [self.observation],
        })
        self.review["inputs"] = {"claim_id": CLAIM, "max_age_hours": 48}
        self.preflight = Mock(return_value=SimpleNamespace(count=lambda: 1, head=lambda n: [self.review],
            meta=lambda: {"output_contract": preflight["outputs"]}))
        self.coverage = [{"source": "arxiv", "status": "ok", "checked_at": timestamp(), "reference_url": "https://arxiv.org/"}]
        self.packet = {
            "version": 1, "prior_claim_id": "", "claim": {"sourceLocator": PRIMARY, "sourceDocumentSha256": SOURCE_SHA,
                "subproblem": "Exact case 199", "statement": "exact statement"},
            "collected_at": timestamp(), "coverage": self.coverage,
            "candidates": [{"id": "arxiv:1234.5678", "source": "arxiv", "title": "A linked paper",
                            "url": CANDIDATE, "publication_status": "preprint"}],
        }
        self.review["signals"]["claim_pin_sha256"] = digest(self.packet["claim"])
        self.watch = {
            "schema_version": 1, "watch_id": "watch_" + "f" * 64, "claim_id": CLAIM, "source_document_sha256": SOURCE_SHA,
            "checked_at": timestamp(), "collection_sha256": PACKET_SHA, "disposition": "changed", "coverage": self.coverage,
            "previous_program_id": "prog_33333333-3333-3333-3333-333333333333", "change_count": 1,
            "changes": [{"id": "updated-1", "kind": "new_candidate", "source": "arxiv", "candidate_id": "arxiv:1234.5678", "reference_url": CANDIDATE}],
        }
        self.runtime = Mock(side_effect=self.owner)

    def watch_receipt(self):
        return {**self.watch, "receipt_id": "watch_receipt_" + digest(self.watch)}

    def watch_artifact(self):
        receipt = self.watch_receipt()
        return {"schema_version": 1, "scope": {"claim_id": CLAIM}, "attempted_at": timestamp(),
                "baseline_receipt_id": receipt["receipt_id"], "runtime": {"id": WATCH_RUN, "program_name": WATCH,
                "program_digest": EXECUTION_SHA}, "envelope": report(WATCH, {"receipt": receipt})}

    def owner(self, id):
        if id == COLLECTION_RUN:
            row = execution(id, DISCOVERY, report(DISCOVERY, {"packet_sha256": digest(self.packet), "packet": self.packet}))
        else:
            row = execution(id, WATCH, report(WATCH, {"receipt": self.watch_receipt()}))
        return SimpleNamespace(raw=lambda: {"program": row})

    def run_program(self, **overrides):
        inputs = resolve_inputs(self.contract["inputs"], {"claim_id": CLAIM, **overrides})
        _, result = execute(str(SOURCE), inputs, contract=self.contract,
                            lib=SimpleNamespace(math_research=SimpleNamespace(priority_preflight=self.preflight)),
                            program_runtime=SimpleNamespace(programs=SimpleNamespace(get=self.runtime)))
        return result

    def test_exact_projection_with_source_links_uses_owner_disposition(self):
        result = self.run_program(collection_program_id=COLLECTION_RUN, watch_program_id=WATCH_RUN)
        self.assertEqual(result["status"], "ok", result["errors"])
        signals = result["signals"]
        self.assertEqual(signals["reviewed"]["disposition"], "prior_work_found")
        self.assertEqual(signals["collection"]["program_digest"], EXECUTION_SHA)
        self.assertEqual(signals["watch"]["change_count"], 1)
        self.assertEqual(result["evidence"], [CLAIM, COLLECTION_RUN, digest(self.packet), WATCH_RUN, self.watch_receipt()["receipt_id"]])
        self.assertIn(f"[Exact claim source]({PRIMARY})", signals["markdown"])
        self.assertIn(f"[Open candidate]({CANDIDATE})", signals["markdown"])
        self.assertIn(f"[Open changed source]({CANDIDATE})", signals["markdown"])
        self.assertNotIn("private notes", json.dumps(result))
        self.preflight.assert_called_once_with(claim_id=CLAIM, max_age_hours=48)

    def test_states_preserve_missing_stale_and_unavailable(self):
        self.review["signals"].update(coverage_gap_count=5, coverage_gap_reasons=["stale_search", "incomplete_search"])
        self.watch["checked_at"] = timestamp(49)
        self.packet["candidates"] = []
        result = self.run_program(collection_program_id=COLLECTION_RUN, watch_program_id=WATCH_RUN)
        self.assertEqual(result["status"], "partial")
        self.assertEqual([result["signals"][x]["state"] for x in ("reviewed", "collection", "watch")], ["stale", "empty", "stale"])
        self.assertIn("No evidence rows returned", result["signals"]["markdown"])
        self.assertIn("Direct prior-work match recorded", result["signals"]["markdown"])

        self.preflight.side_effect = ConnectionError("connection refused")
        result = self.run_program()
        self.assertEqual(result["status"], "unavailable")
        self.assertEqual(result["signals"]["reviewed"]["state"], "unavailable")
        self.assertIn("No execution selected", result["signals"]["markdown"])

    def test_receipts_for_other_claims_do_not_contribute_links_or_evidence(self):
        self.packet["claim"]["statement"] = "Different statement at the same source locator"
        self.watch["claim_id"] = "claim-" + "7" * 64
        result = self.run_program(collection_program_id=COLLECTION_RUN, watch_program_id=WATCH_RUN)
        self.assertEqual(result["status"], "partial")
        self.assertEqual(result["evidence"], [CLAIM])
        self.assertEqual([result["signals"][x]["state"] for x in ("collection", "watch")], ["invalid", "invalid"])
        self.assertNotIn("[Open candidate]", result["signals"]["markdown"])
        self.assertNotIn("[Open changed source]", result["signals"]["markdown"])

    def test_watch_file_uses_scoped_path_and_pins_its_bytes(self):
        artifact = self.watch_artifact()
        with tempfile.TemporaryDirectory(prefix="Desk search ") as root, tempfile.TemporaryDirectory() as outside:
            path = Path(root, "receipt.json")
            raw = json.dumps(artifact).encode()
            path.write_bytes(raw)
            result = self.run_program(research_home=root, watch_artifact_path=path.name)
            self.assertEqual(result["status"], "ok", result["errors"])
            self.assertEqual(result["signals"]["watch"]["provenance"], "research_home_artifact")
            self.assertEqual(result["signals"]["watch"]["artifact_sha256"], sha256(raw).hexdigest())
            self.assertIn("%20search%20", result["signals"]["markdown"])
            self.runtime.assert_not_called()

            escaped = Path(outside, "receipt.json")
            escaped.write_bytes(raw)
            pointer = Path(root, "escape.json")
            pointer.symlink_to(escaped)
            result = self.run_program(research_home=root, watch_artifact_path=pointer.name)
            self.assertEqual(result["signals"]["watch"]["state"], "invalid")

            result = self.run_program(research_home=root, watch_artifact_path="missing.json")
            self.assertEqual(result["signals"]["watch"]["state"], "unavailable")

            artifact["envelope"]["signals"]["receipt"]["disposition"] = "unchanged"
            path.write_text(json.dumps(artifact))
            result = self.run_program(research_home=root, watch_artifact_path=path.name)
            self.assertEqual(result["signals"]["watch"]["state"], "invalid")

            artifact.update(runtime={}, envelope=report(WATCH, {}, status="unavailable"))
            path.write_text(json.dumps(artifact))
            result = self.run_program(research_home=root, watch_artifact_path=path.name)
            self.assertEqual(result["signals"]["watch"]["state"], "unavailable")
            self.assertIn("Open previous retained receipt", result["signals"]["markdown"])

    def test_saved_discovery_execution_works_across_runs(self):
        with tempfile.TemporaryDirectory() as root:
            path = Path(root, "discovery-run.json")
            row = self.owner(COLLECTION_RUN).raw()["program"]
            row["program_name"] = row.pop("programName")
            row["program_digest"] = row.pop("programDigest")
            path.write_text(json.dumps({"terminal": True, "program": row}))
            result = self.run_program(research_home=root, collection_artifact_path=path.name)
            self.assertEqual(result["status"], "ok", result["errors"])
            self.assertEqual(result["signals"]["collection"]["artifact_sha256"], sha256(path.read_bytes()).hexdigest())
            self.assertIn("Open research-home collection artifact", result["signals"]["markdown"])
            self.runtime.assert_not_called()

    def test_input_validation_happens_before_owner_reads(self):
        result = self.run_program(research_home="/tmp", watch_artifact_path="../outside.json")
        self.assertEqual(result["status"], "failed")
        self.preflight.assert_not_called()
        self.runtime.assert_not_called()

    def test_actual_owner_program_is_composed_through_kernel_binding(self):
        # The entrypoint installs a process-level write guard. Keep it local to
        # the kernel import so this test does not alter other fixture tooling.
        with patch.object(builtins, "open", builtins.open):
            from host.engine import SessionKernel

        claim_pin = {"catalogSnapshotId": "wowii-" + SOURCE_SHA, "catalogReferenceUrl": PRIMARY,
                     "sourceLocator": PRIMARY, "sourceVersion": "v1", "sourceDocumentSha256": SOURCE_SHA,
                     "subproblem": "Exact case 199", "statement": "exact statement", "scope": "exact scope",
                     "outOfScope": "other cases"}
        self.packet["claim"] = claim_pin
        observation = {"kind": "PRIOR_WORK_KIND_ACTIVE_WORK", "outcome": "PRIOR_WORK_OUTCOME_RELATED",
                       "checkedAt": timestamp(49), "referenceUrl": PRIMARY}
        claim_row = {"claim": {"claimId": CLAIM, "input": {**claim_pin, "priorWork": [observation, {
            **observation, "kind": "PRIOR_WORK_KIND_PUBLISHED_RESULTS", "outcome": "PRIOR_WORK_OUTCOME_DIRECT_MATCH",
            "checkedAt": timestamp(),
        }]}}}

        def library(path):
            declaration = json.loads(path.read_text())
            return {"name": declaration["name"], "scenario": declaration["name"].split(".")[0], "version": 1,
                    "source": path.with_suffix(".py").read_text(), "contract": True, "current": True,
                    "digest": EXECUTION_SHA, "declaration": declaration}

        bindings = [{"id": "math-research/claim/get", "scenario": "math-research", "group": "claim",
                     "command": "get", "effect": "read", "rows_field": "replays"},
                    {"id": "program-runtime/programs/get", "scenario": "program-runtime", "group": "programs",
                     "command": "get", "effect": "read", "rows_field": "$response"}]
        kernel = SessionKernel(bindings, session_id="desk-evidence-fixture",
                               bridge_url="http://fixture/internal/program-runtime/bindings/execute",
                               libraries=[library(PREFLIGHT), library(SOURCE.with_suffix(".json"))])
        self.addCleanup(kernel._loop.close)

        def owner(request, **_):
            call = json.loads(request.data)
            if call["binding_id"] == "math-research/claim/get":
                self.assertEqual(call["args"], {"claim_id": CLAIM})
                data = claim_row
            else:
                data = self.owner(call["args"]["id"]).raw()
            response = MagicMock()
            response.__enter__.return_value.read.return_value = json.dumps(data).encode()
            return response

        source = ("import json\n"
                  f"report = lib.research_desk.claim_search_evidence(claim_id={CLAIM!r}, "
                  f"collection_program_id={COLLECTION_RUN!r}, watch_program_id={WATCH_RUN!r})\n"
                  "print(json.dumps(report.head(1)[0]))")
        with patch("host.engine.urllib.request.urlopen", side_effect=owner) as bridge:
            result = kernel.execute(source, include_materialized=True, test_mode=True)
        self.assertTrue(result["ok"], result)
        envelope = json.loads(result["stdout"])
        self.assertEqual(bridge.call_count, 3)
        self.assertEqual(envelope["status"], "partial", envelope["errors"])
        self.assertEqual(envelope["signals"]["reviewed"]["disposition"], "prior_work_found")
        self.assertEqual(envelope["signals"]["reviewed"]["state"], "stale")
        self.assertEqual(envelope["signals"]["collection"]["state"], "fresh")
        self.assertEqual(envelope["signals"]["watch"]["state"], "fresh")


if __name__ == "__main__":
    unittest.main()
