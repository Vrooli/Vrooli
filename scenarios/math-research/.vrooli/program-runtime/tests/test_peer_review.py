import contextlib
import hashlib
import io
import json
from pathlib import Path
import re
import runpy
import subprocess
import sys
from tempfile import TemporaryDirectory
from types import SimpleNamespace
import unittest
from unittest.mock import Mock


RUNTIME = Path(__file__).resolve().parents[1]
CONTROLS = json.loads((RUNTIME / "tests/peer-review-controls.json").read_text())
CLAIM_ID = "claim-" + "a" * 64
REPLAY_ID = "replay-" + "b" * 64
REVIEW_IDS = ["peer-review-" + "c" * 64, "peer-review-" + "d" * 64]


def digest(text):
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


def accepted(prior_resolutions=None):
    return {
        "verdict": "accepted",
        "reviewedScope": "Exact mathematical statement and argument supplied.",
        "coverageLimits": "No independent checker execution in this review.",
        "findings": [],
        "priorResolutions": prior_resolutions or [],
    }


def changes_required(finding):
    return {**accepted(), "verdict": "changes_required", "findings": [finding]}


def publication_checks(mode, manuscript="manuscript/main.tex"):
    checks = {
        "methodAttribution": {"status": "supported", "detail": "The proof credits the borrowed counting steps.", "paths": [manuscript]},
        "noveltyScope": {"status": "supported", "detail": "The contribution language is limited to the named result.", "paths": [manuscript]},
    }
    if mode != "manuscript":
        checks.update({
            "centralReplay": {"status": "supported", "detail": "The entry point asserts the central result.",
                              "paths": [manuscript, "evidence/replay.py"]},
            "replayPortability": {"status": "supported", "detail": "The entry point declares its interpreter and uses supplied local files.",
                                  "paths": ["evidence/replay.py"]},
        })
    return checks


class PeerReviewProgramTest(unittest.TestCase):
    def setUp(self):
        self.inputs = {"claim_id": CLAIM_ID, "cycle_id": "cycle-a"}
        self.claim = {"claim": {"claimId": CLAIM_ID, "input": {
            "statement": "The exact claim.",
            "scope": "The claimed scope.",
        }}}
        self.get = Mock(return_value=SimpleNamespace(raw=lambda: self.claim))
        self.records = []
        self.record = Mock(side_effect=self.record_review)
        self.rows = []
        self.agent = SimpleNamespace(
            start=Mock(side_effect=self.start_execution),
            collect=Mock(side_effect=self.collect_execution),
        )

    def start_execution(self, **kwargs):
        stage = kwargs["idempotency_key"].rsplit("/", 1)[-1]
        return SimpleNamespace(head=lambda limit: [{"execution_id": "execution-" + stage}])

    def collect_execution(self, handle, wait_seconds):
        status, result = self.rows.pop(0)
        return SimpleNamespace(head=lambda limit: [{
            "execution_id": handle.head(1)[0]["execution_id"],
            "status": status,
            "evidence": {"result": result},
        }])

    def record_review(self, input):
        record = {"reviewId": REVIEW_IDS[len(self.records)], "input": input}
        self.records.append(record)
        return SimpleNamespace(raw=lambda: {"review": record})

    def run_program(self):
        output = io.StringIO()
        with contextlib.redirect_stdout(output):
            runpy.run_path(str(RUNTIME / "peer-review.py"), init_globals={
                "program": SimpleNamespace(inputs=lambda: self.inputs, classify=lambda exc: ("failed", "kernel_runtime")),
                "math_research": SimpleNamespace(claim=SimpleNamespace(get=self.get, record_peer_review=self.record)),
                "agent": self.agent,
            })
        self.assertNotIn("kernel_runtime", output.getvalue())
        return json.loads(output.getvalue())

    def test_seeded_defects_remain_preserved_after_scoped_revision(self):
        for fixture in (case for case in CONTROLS if "revision" in case):
            with self.subTest(case=fixture["id"]):
                self.setUp()
                self.inputs.update(draft=fixture["draft"], author="fixture-author", revise=True)
                self.claim["claim"]["input"].update(statement=fixture["statement"], scope=fixture["scope"])
                finding = fixture["finding"]
                self.rows = [
                    ("succeeded", changes_required(finding)),
                    ("succeeded", {"draft": fixture["revision"]}),
                    ("succeeded", accepted([{"index": 0, "resolved": True, "detail": "The revision addresses the gap."}])),
                ]
                report = self.run_program()
                self.assertEqual(report["status"], "ok")
                self.assertEqual(report["signals"]["target_sha256"], digest(fixture["statement"]))
                self.assertEqual(
                    [draft["verdict"] for draft in report["signals"]["drafts"]],
                    ["changes_required", "accepted"],
                )
                self.assertEqual([draft["sha256"] for draft in report["signals"]["drafts"]],
                                 [digest(fixture["draft"]), digest(fixture["revision"])])
                self.assertEqual([stage["stage"] for stage in report["signals"]["executions"]],
                                 ["review", "revision", "re-review"])
                first, second = [record["input"] for record in self.records]
                self.assertEqual(first["findings"][0]["resolution"], "PEER_REVIEW_FINDING_RESOLUTION_OPEN")
                self.assertEqual(second["findings"][0]["resolution"], "PEER_REVIEW_FINDING_RESOLUTION_RESOLVED")
                self.assertEqual(first["findings"][0]["description"], second["findings"][0]["description"])
                self.assertNotEqual(first["reviewer"], second["reviewer"])
                self.assertNotEqual(second["author"], second["reviewer"])
                self.assertEqual(first["targetSha256"], second["targetSha256"])
                self.assertTrue(all(review_id in report["evidence"] for review_id in REVIEW_IDS))
                self.assertNotIn(fixture["draft"], json.dumps(report))
                launches = [call.kwargs for call in self.agent.start.call_args_list]
                self.assertEqual([call["workflow_key"] for call in launches], [
                    "math-research/research-reviewer", "math-research/research-author", "math-research/research-reviewer",
                ])
                self.assertEqual(launches[1]["input"]["findings"], first["findings"])
                self.assertEqual(launches[2]["input"]["findings"], [{
                    "kind": first["findings"][0]["kind"], "description": finding["description"],
                }])

    def frozen_fixture(self, fixture):
        mode = fixture["mode"]
        replay_files = fixture.get("replay_files", {})
        target = {path: digest(body) for path, body in replay_files.items()}
        self.inputs.update(
            draft=json.dumps({
                "entry_point": "main.tex",
                "manuscript": {"main.tex": digest(fixture["draft"])},
                "publication": {"replay_inputs": sorted(target.keys() - {"evidence/replay.py"})},
                "claim_artifacts": target,
            }, indent=2, sort_keys=True) + "\n",
            target=json.dumps(target, indent=2, sort_keys=True) + "\n",
            author="fixture-author", evidence_kind=mode,
            package_sources={"manuscript/main.tex": fixture["draft"], **replay_files},
        )
        self.claim["claim"]["input"].update(
            statement=fixture["statement"], scope=fixture["scope"], priorWork=fixture.get("prior_work", []),
        )
        if mode != "manuscript":
            self.inputs["replay_id"] = REPLAY_ID
            self.claim["replays"] = [{"replayId": REPLAY_ID, "input": {
                "claimId": CLAIM_ID, "kind": "RESEARCH_REPLAY_KIND_EXACT_COMPUTATION",
                "artifacts": [{"role": "REPLAY_ARTIFACT_ROLE_INPUT", "sha256": sha} for sha in target.values()],
                "outcome": "RESEARCH_REPLAY_OUTCOME_PASSED",
            }}]

    def test_seeded_publication_defects_are_retained_with_exact_evidence(self):
        for fixture in (case for case in CONTROLS if "defect" in case):
            with self.subTest(case=fixture["id"]):
                self.setUp()
                self.frozen_fixture(fixture)
                checks = publication_checks(fixture["mode"])
                check = checks[fixture["defect"]]
                check.update(status="defect", detail=fixture["finding"]["description"])
                self.rows = [("succeeded", {**changes_required(fixture["finding"]), "publicationChecks": checks})]

                report = self.run_program()

                self.assertEqual(report["status"], "partial")
                self.assertEqual(report["signals"]["drafts"][0]["verdict"], "changes_required")
                result = self.records[0]["input"]
                self.assertEqual(result["findings"][0]["kind"], "PEER_REVIEW_FINDING_KIND_" + fixture["finding"]["kind"].upper())
                self.assertIn(f"(defect) {json.dumps(check['paths'])} — {check['detail']}", result["coverageLimits"])
                self.assertIn(REVIEW_IDS[0], report["evidence"])
                basis = self.agent.start.call_args.kwargs["input"]["basis"]
                self.assertEqual(basis["packageSources"], self.inputs["package_sources"])
                self.assertEqual(basis["claim"]["priorWork"], fixture.get("prior_work", []))

    def test_frozen_acceptance_requires_supported_checks_anchored_to_exact_sources(self):
        fixture = next(case for case in CONTROLS if case.get("defect") == "centralReplay")
        self.frozen_fixture(fixture)
        missing = accepted()
        generic = {**accepted(), "publicationChecks": publication_checks(fixture["mode"])}
        for status, paths in (
            ("supported", ["manuscript/main.tex"]),
            ("supported", ["manuscript/main.tex", "evidence/unpinned.py"]),
            ("insufficient", []),
            ("defect", ["evidence/replay.py"]),
        ):
            with self.subTest(status=status, paths=paths):
                checks = {**generic["publicationChecks"], "centralReplay": {"status": status, "paths": paths, "detail": "The replay evidence has a gap."}}
                self.rows = [("succeeded", {**generic, "publicationChecks": checks})]
                self.assertEqual(self.run_program()["errors"][0]["class"], "invalid_response")
        self.rows = [("succeeded", missing)]
        self.assertEqual(self.run_program()["errors"][0]["class"], "invalid_response")
        self.record.assert_not_called()

        checks = {**generic["publicationChecks"], "centralReplay": {
            "status": "insufficient", "paths": [], "detail": "The central computation cannot be evaluated.",
        }}
        self.rows = [("succeeded", {**generic, "verdict": "inconclusive", "publicationChecks": checks})]
        self.assertEqual(self.run_program()["status"], "partial")
        self.assertIn("Central replay coverage (insufficient)", self.records[0]["input"]["coverageLimits"])

    def test_author_and_reviewer_are_distinct_and_recoverable(self):
        self.rows = [("succeeded", {"draft": "Exact draft."}), ("running", None)]
        first = self.run_program()
        self.assertEqual(first["status"], "partial")
        self.assertEqual(first["signals"]["executions"][-1]["status"], "running")
        self.record.assert_not_called()

        self.rows = [("succeeded", {"draft": "Exact draft."}), ("succeeded", accepted())]
        second = self.run_program()
        self.assertEqual(second["status"], "ok")
        self.assertEqual(self.agent.start.call_args_list[:2], self.agent.start.call_args_list[2:])
        self.assertTrue(all(call.kwargs["recoverable"] for call in self.agent.start.call_args_list))
        self.assertEqual(self.records[0]["input"]["author"], "agent-manager/execution-author")
        self.assertEqual(self.records[0]["input"]["reviewer"], "agent-manager/execution-review")

    def test_revision_cannot_accept_by_omitting_prior_finding(self):
        fixture = CONTROLS[0]
        self.inputs.update(draft=fixture["draft"], author="fixture-author", revise=True)
        self.rows = [
            ("succeeded", changes_required(fixture["finding"])),
            ("succeeded", {"draft": fixture["revision"]}),
            ("succeeded", accepted()),
        ]
        report = self.run_program()
        self.assertEqual(report["status"], "failed")
        self.assertEqual(report["errors"][0]["class"], "invalid_response")
        self.assertEqual(len(self.records), 1)
        self.assertIn(REVIEW_IDS[0], report["evidence"])

    def test_identical_revision_ends_with_first_review(self):
        fixture = CONTROLS[0]
        self.inputs.update(draft=fixture["draft"], author="fixture-author", revise=True)
        self.rows = [
            ("succeeded", changes_required(fixture["finding"])),
            ("succeeded", {"draft": fixture["draft"]}),
        ]
        report = self.run_program()
        self.assertEqual(report["status"], "partial")
        self.assertEqual(report["errors"][0]["class"], "unchanged_draft")
        self.assertEqual(len(self.records), 1)
        self.assertEqual(self.agent.start.call_count, 2)

    def test_go_encoded_workflow_input_limit_is_checked_before_launch(self):
        self.inputs.update(draft="<" * 15000, author="fixture-author")
        report = self.run_program()
        self.assertEqual(report["errors"][0]["class"], "invalid_input")
        self.agent.start.assert_not_called()

    def test_typed_review_pins_target_and_checks_replay_outcome(self):
        target = "binary CSS matrix fixture"
        self.inputs.update(draft="Finite study.", author="fixture-author",
                           evidence_kind="exact_computation", target=target, replay_id=REPLAY_ID)
        artifact = {"role": "REPLAY_ARTIFACT_ROLE_INPUT", "sha256": "0" * 64}
        replay = {
            "claimId": CLAIM_ID, "kind": "RESEARCH_REPLAY_KIND_EXACT_COMPUTATION",
            "artifacts": [artifact], "outcome": "RESEARCH_REPLAY_OUTCOME_FAILED",
        }
        self.claim["replays"] = [{"replayId": REPLAY_ID, "input": replay}]
        report = self.run_program()
        self.assertEqual(report["errors"][0]["class"], "replay_precondition")
        self.agent.start.assert_not_called()

        artifact["sha256"] = digest(target)
        self.rows = [("succeeded", accepted())]
        report = self.run_program()
        self.assertEqual(report["errors"][0]["class"], "replay_precondition")
        self.record.assert_not_called()

        replay["outcome"] = "RESEARCH_REPLAY_OUTCOME_PASSED"
        self.rows = [("succeeded", accepted())]
        report = self.run_program()
        self.assertEqual(report["status"], "ok")
        self.assertEqual(self.records[0]["input"]["replayId"], REPLAY_ID)
        self.assertIn(REPLAY_ID, report["evidence"])

    def test_publication_inventory_binds_the_review_and_every_manuscript_source(self):
        scenario = RUNTIME.parent.parent
        with TemporaryDirectory() as directory:
            root = Path(directory)
            manuscript = root / "manuscript"
            manuscript.mkdir()
            main = manuscript / "main.tex"
            main.write_bytes(b"\\input{result.tex}\n")
            text = "The integer one is nonzero.\n"
            (manuscript / "result.tex").write_text(text, encoding="utf-8")
            replay = root / "replay.py"
            replay.write_bytes(b"#! /usr/bin/env python3\nassert 1 != 0\n")
            spec = {
                "format_version": 1, "replay_inputs": [],
                "claims": [{"artifacts": ["evidence/replay.py"]}],
            }
            spec_path = root / "publication.json"
            spec_path.write_text(json.dumps(spec))
            output = root / "review-input"
            result = subprocess.run([
                sys.executable, "-B", str(scenario / "manuscript/publication.py"), str(main), str(spec_path),
                "--replay", str(replay), "--review-input-dir", str(output),
            ], check=True, capture_output=True, text=True)
            pins = json.loads(result.stdout)
            draft_text = (output / "draft.txt").read_bytes().decode("utf-8")
            target_text = (output / "target.txt").read_bytes().decode("utf-8")
            sources = json.loads((output / "package-sources.json").read_bytes())
        self.inputs.update(
            draft=draft_text, target=target_text, author="fixture-author",
            evidence_kind="exact_computation", replay_id=REPLAY_ID,
        )
        artifact = {"role": "REPLAY_ARTIFACT_ROLE_INPUT", "sha256": digest(sources["evidence/replay.py"])}
        self.claim["replays"] = [{"replayId": REPLAY_ID, "input": {
            "claimId": CLAIM_ID, "kind": "RESEARCH_REPLAY_KIND_EXACT_COMPUTATION",
            "artifacts": [artifact], "outcome": "RESEARCH_REPLAY_OUTCOME_PASSED",
        }}]
        # The reviewed inventory alone does not supply the manuscript text.
        self.assertEqual(self.run_program()["errors"][0]["class"], "invalid_input")
        self.agent.start.assert_not_called()
        # The source must match the hash in the exact publication inventory.
        self.inputs["package_sources"] = {**sources, "manuscript/result.tex": text.rstrip()}
        self.assertEqual(self.run_program()["errors"][0]["class"], "invalid_input")
        self.agent.start.assert_not_called()

        self.inputs["package_sources"] = sources
        self.rows = [("succeeded", {**accepted(), "publicationChecks": publication_checks("exact_computation", "manuscript/result.tex")})]
        result = self.run_program()
        self.assertEqual(result["status"], "ok")
        self.assertEqual(self.agent.start.call_args.kwargs["input"]["basis"]["packageSources"], sources)
        self.assertEqual(result["signals"]["target_sha256"], pins["target_sha256"])
        self.assertEqual(self.records[0]["input"]["targetSha256"], pins["target_sha256"])
        self.assertEqual(self.records[0]["input"]["draftSha256"], pins["draft_sha256"])
        self.assertEqual(self.records[0]["input"]["replayId"], REPLAY_ID)
        self.assertIn("Central replay coverage (supported)", self.records[0]["input"]["coverageLimits"])

    def test_role_declarations_are_read_only_and_match_prompt_bindings(self):
        service = json.loads((RUNTIME.parent / "service.json").read_text())
        sources = service["dependencies"]["scenarios"]["agent-manager"]["config"]["declarations"]["sources"]
        roles = []
        for name in ("author", "reviewer"):
            base = f".vrooli/agent-manager/research-{name}"
            for suffix in (".json", "-workflow.json"):
                self.assertIn(base + suffix, sources)
            profile = json.loads((RUNTIME.parent.parent / (base + ".json")).read_text())
            workflow = json.loads((RUNTIME.parent.parent / (base + "-workflow.json")).read_text())
            run = workflow["nodes"][0]["run"]
            self.assertEqual(run["profileKey"], profile["profileKey"])
            self.assertEqual(profile["allowedTools"], [])
            self.assertEqual(profile["toolRestrictionPolicy"], "enforced")
            self.assertEqual(profile["networkAccess"], "NETWORK_ACCESS_NONE")
            self.assertEqual(profile["sandboxConfig"]["networkMode"], "NETWORK_ACCESS_FULL")
            self.assertEqual(profile["sandboxConfig"]["writePolicy"]["paths"], [])
            self.assertEqual(run["sandboxConfig"]["writePolicy"]["paths"], [])
            self.assertEqual(run["sandboxConfig"]["networkMode"], "full")
            self.assertEqual(run["resultSpec"]["extractionMode"], "deterministic_only")
            roles.append(profile["roleRef"])
            skill = RUNTIME.parent.parent / "skills" / run["promptRef"]["skillId"] / "SKILL.md"
            prompt = skill.read_text()
            self.assertIn("Work only from the supplied JSON and text.", prompt)
            self.assertIn("one response without calling tools", prompt)
            self.assertEqual(set(re.findall(r"\{\{\.([a-z_]+)\}\}", prompt)),
                             {binding["name"] for binding in run["bindings"]})
        self.assertNotEqual(*roles)


if __name__ == "__main__":
    unittest.main()
