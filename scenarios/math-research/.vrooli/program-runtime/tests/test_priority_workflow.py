import contextlib
import copy
from datetime import datetime, timedelta, timezone
import hashlib
import io
import json
from pathlib import Path
import runpy
from types import SimpleNamespace
import unittest
from unittest.mock import Mock


HERE = Path(__file__).resolve().parent
CONTROLS = json.loads((HERE / "priority-workflow-controls.json").read_text(encoding="utf-8"))


def packet_digest(value):
    return hashlib.sha256(json.dumps(
        value, sort_keys=True, ensure_ascii=False, separators=(",", ":"),
    ).encode("utf-8")).hexdigest()


def run_program(name, inputs, **bindings):
    program = SimpleNamespace(
        inputs=lambda: inputs, classify=lambda _: ("unavailable", "scenario_unreachable"),
    )
    virtual_stdout = io.StringIO()
    with contextlib.redirect_stdout(virtual_stdout):
        runpy.run_path(str(HERE.parent / (name + ".py")), init_globals={"program": program, **bindings})
    return json.loads(virtual_stdout.getvalue())


def handle(response):
    return SimpleNamespace(raw=lambda: response)


class PriorityWorkflowTest(unittest.TestCase):
    def setUp(self):
        self.searched_at = (datetime.now(timezone.utc) - timedelta(minutes=3)).isoformat()
        self.saved = {}

        def claim_read(claim_id):
            return handle({"claim": self.saved[claim_id]})

        def record_claim(input):
            identity = "claim-" + packet_digest(input)
            if identity not in self.saved:
                self.saved[identity] = {"claimId": identity, "input": input}
            return handle({"claim": self.saved[identity]})

        self.claim_get = Mock(side_effect=claim_read)
        self.claim_record = Mock(side_effect=record_claim)
        self.owner = SimpleNamespace(claim=SimpleNamespace(get=self.claim_get, record=self.claim_record))

    def discover(self, case_name, *, prior="", outages=(), extra=None, category="", citation=False,
                 scholarly_alias="", scholarly_results=None):
        observed = copy.deepcopy(CONTROLS[case_name])
        claim, source = observed["claim"], observed["catalog"]
        snapshot_id = claim["catalogSnapshotId"]
        snapshot = {"snapshotId": snapshot_id, "sha256": snapshot_id[-64:], "source": source}
        checked = copy.deepcopy(snapshot)
        for provider, field in (("palomar", "priorityCheck"), ("github", "githubPriorityCheck")):
            candidates = [
                {key: value for key, value in row.items() if key not in ("review", "source")}
                for row in observed["candidates"] if row["source"] == provider
            ]
            if extra and provider == "github":
                candidates.extend(extra)
            checked[field] = {
                "status": "candidate_matches" if candidates else "no_matches",
                "checkedAt": self.searched_at, "complete": provider not in outages,
                "queries": [{"text": source["title"], "complete": provider not in outages}],
                "candidates": candidates,
            }
        self.catalog_search = Mock(return_value=handle({"snapshot": checked}))
        self.catalog_get = Mock(return_value=handle({"snapshot": snapshot}))
        self.owner.catalog = SimpleNamespace(get=self.catalog_get, search_priority=self.catalog_search)
        self.web_search = Mock(return_value=handle({"results": []}))

        def scholarly(**arguments):
            provider = arguments["provider"]
            injected = (scholarly_results or {}).get((provider, arguments["query"]))
            if injected:
                return handle(injected)
            return handle({
                "papers": [],
                "coverage": [{"provider": provider, "status": "quota" if provider in outages else "empty",
                              "retrievedAt": self.searched_at}],
            })

        self.scholarly_search = Mock(side_effect=scholarly)
        web_search = SimpleNamespace(
            search=SimpleNamespace(search=self.web_search),
            scholarly=SimpleNamespace(papers=self.scholarly_search),
        )
        result = run_program("priority-discovery", {
            **({"claim_id": prior} if prior else {"claim": claim}),
            "public_queries": observed["public_queries"], "arxiv_category": category,
            "public_citation": observed["public_citation"] if citation else {},
            "public_scholarly_alias": scholarly_alias,
        }, math_research=self.owner, web_search=web_search)
        return result, observed

    def review_input(self, result, observed):
        packet = result["signals"]["packet"]
        reviewed_by_url = {item["recordUrl"]: item["review"] for item in observed["candidates"]}
        if "public_citation" in observed:
            reviewed_by_url[observed["public_citation"]["url"]] = observed["citation_review"]
        return {
            "packet": packet, "packet_sha256": result["signals"]["packet_sha256"], "reviewer": "Fixture reviewer",
            "reviewed_at": datetime.now(timezone.utc).isoformat(), "primary_reference_notes": observed["primary_notes"],
            "comparisons": {row["id"]: reviewed_by_url[row["url"]] for row in packet["candidates"]},
        }

    def test_wowii_268_same_statement_and_pinned_registered_artifact(self):
        discovered, observed = self.discover("wowii_268", outages={"github", "arxiv"})
        self.assertEqual(discovered["status"], "partial")
        collection = discovered["signals"]["packet"]
        self.assertEqual(collection["catalog"]["status"], "open")
        self.assertNotIn("outcome", collection["candidates"][0])
        self.assertEqual(collection["candidates"][0]["version"], "v1")
        self.claim_record.assert_not_called()
        parameters = self.review_input(discovered, observed)
        recorded = run_program("priority-review", parameters, math_research=self.owner)
        repeated = run_program("priority-review", parameters, math_research=self.owner)
        self.assertEqual(recorded, repeated)
        self.assertEqual(recorded["status"], "ok")
        preflight = run_program("priority-preflight", {
            "claim_id": recorded["signals"]["claim_id"], "max_age_hours": 48,
        }, math_research=self.owner)
        signals = preflight["signals"]
        self.assertEqual(signals["claim_pin_sha256"], collection["claim_pin_sha256"])
        self.assertEqual(signals["disposition"], "prior_work_found")
        self.assertEqual(signals["direct_matches"][0]["source"], "palomar")
        self.assertEqual(signals["coverage_gap_reasons"], ["incomplete_search"])
        self.assertEqual(signals["reviewed_observation_count"], 8)

    def test_dinov_neighbor_and_own_exact_submission_stay_distinct(self):
        discovered, observed = self.discover("dinov_312", category="math-ph")
        packet = discovered["signals"]["packet"]
        self.assertTrue(packet["claim"]["sourceLocator"].endswith("#S3.Thmtheorem12"))
        self.assertEqual([row["provider_id"] for row in packet["candidates"]], ["1307", "1838"])
        self.assertEqual([row["publication_status"] for row in packet["candidates"]], ["closed", "open"])
        self.catalog_search.assert_called_once_with(
            snapshot_id=observed["claim"]["catalogSnapshotId"], public_queries=observed["public_queries"],
        )
        self.web_search.assert_called_once_with(query=observed["public_queries"][0], limit=2, rows="results")
        for invocation in self.scholarly_search.call_args_list:
            self.assertEqual(invocation.kwargs["query"], observed["public_queries"][0])
            self.assertNotIn("statement", invocation.kwargs)
            if invocation.kwargs["provider"] != "openalex":
                self.assertEqual(invocation.kwargs["arxiv_category"], "math-ph")
        recorded = run_program("priority-review", self.review_input(discovered, observed), math_research=self.owner)
        self.assertEqual(recorded["status"], "ok")
        preflight = run_program("priority-preflight", {
            "claim_id": recorded["signals"]["claim_id"], "max_age_hours": 48,
        }, math_research=self.owner)
        signals = preflight["signals"]
        self.assertEqual(signals["disposition"], "reviewed_search")
        self.assertEqual(signals["direct_match_count"], 0)
        comparisons = [row for row in signals["reviewed_observations"] if row["candidate_id"]]
        self.assertEqual([row["attribution"] for row in comparisons], ["external", "own_submission"])
        self.assertEqual({row["outcome"] for row in comparisons}, {"PRIOR_WORK_OUTCOME_RELATED"})

    def test_source_cap_marks_dropped_hits_and_never_gives_fresh_review(self):
        discovered, observed = self.discover("dinov_312", extra=[{
            "id": "1538", "recordUrl": "https://github.com/Okidoki9903/unsolved-science/pull/1538",
            "title": "More scoped work on 3.17", "kind": "pull_request",
        }])
        self.assertEqual(discovered["status"], "partial")
        coverage = next(row for row in discovered["signals"]["packet"]["coverage"] if row["source"] == "github")
        self.assertEqual((coverage["status"], coverage["candidate_count"]), ("partial", 3))
        record = run_program("priority-review", self.review_input(discovered, observed), math_research=self.owner)
        preflight = run_program("priority-preflight", {
            "claim_id": record["signals"]["claim_id"], "max_age_hours": 48,
        }, math_research=self.owner)
        self.assertEqual(preflight["signals"]["disposition"], "refresh_required")

    def test_modified_packet_missing_comparison_and_own_direct_match_do_not_write(self):
        discovered, observed = self.discover("dinov_312")
        original = self.review_input(discovered, observed)
        packet_tampered = copy.deepcopy(original)
        packet_tampered["packet"]["claim"]["subproblem"] = "Dinov Problem 3.17"
        missing = copy.deepcopy(original)
        missing["comparisons"].pop(next(iter(missing["comparisons"])))
        self_match = copy.deepcopy(original)
        next(item for item in self_match["comparisons"].values() if item["attribution"] == "own_submission")["outcome"] = "direct_match"
        for packet in (packet_tampered, missing, self_match):
            with self.subTest(packet=packet["packet_sha256"]):
                result = run_program("priority-review", packet, math_research=self.owner)
                self.assertEqual(result["errors"][0]["class"], "invalid_input")
        self.claim_record.assert_not_called()

    def test_stored_claim_refresh_preserves_earlier_direct_match(self):
        discovered, observed = self.discover("wowii_268")
        reviewed = run_program("priority-review", self.review_input(discovered, observed), math_research=self.owner)
        reviewed_id = reviewed["signals"]["claim_id"]
        refreshed, observed = self.discover("wowii_268", prior=reviewed_id)
        refresh_inputs = self.review_input(refreshed, observed)
        refresh_inputs["packet"]["candidates"] = []
        coverage = next(row for row in refresh_inputs["packet"]["coverage"] if row["source"] == "palomar")
        coverage["status"], coverage["candidate_count"] = "empty", 0
        refresh_inputs["comparisons"] = {}
        refresh_inputs["packet_sha256"] = packet_digest(refresh_inputs["packet"])
        next_review = run_program("priority-review", refresh_inputs, math_research=self.owner)
        self.assertEqual(next_review["status"], "ok")
        self.assertNotEqual(next_review["signals"]["claim_id"], reviewed_id)
        preflight = run_program("priority-preflight", {
            "claim_id": next_review["signals"]["claim_id"], "max_age_hours": 48,
        }, math_research=self.owner)
        self.assertEqual(preflight["signals"]["disposition"], "prior_work_found")
        self.assertEqual(preflight["signals"]["direct_match_count"], 1)
        previous_digest = reviewed["signals"]["packet_sha256"]
        match = next(row for row in preflight["signals"]["reviewed_observations"] if row["candidate_id"])
        self.assertEqual(match["search_packet_sha256"], previous_digest)

    def test_related_proof_comparison_requires_pinned_evidence_and_remains_related(self):
        discovered, observed = self.discover("dinov_312")
        inputs = self.review_input(discovered, observed)
        external = next(item for item in inputs["comparisons"].values() if item["attribution"] == "external")
        comparison = "The fixed-spectrum proof uses symplectic interlacing. Its construction differs from the expected-bracket argument."
        external["method_comparison"] = comparison
        pinned = external.pop("evidence_sha256")
        failed = run_program("priority-review", inputs, math_research=self.owner)
        self.assertEqual(failed["errors"][0]["class"], "invalid_input")
        self.claim_record.assert_not_called()

        external["evidence_sha256"] = pinned
        reviewed = run_program("priority-review", inputs, math_research=self.owner)
        self.assertEqual(reviewed["status"], "ok")
        saved = self.saved[reviewed["signals"]["claim_id"]]["input"]
        related = next(row for row in saved["priorWork"] if row.get("attribution") == "external")
        self.assertEqual(related["outcome"], "PRIOR_WORK_OUTCOME_RELATED")
        self.assertEqual(related["evidenceSha256"], pinned)
        self.assertEqual(related["notes"], external["notes"] + "\n\nProof method comparison\n" + comparison)

    def test_explicit_citation_can_be_reviewed_without_fabricating_a_web_hit(self):
        discovered, observed = self.discover("wowii_268", citation=True)
        packet = discovered["signals"]["packet"]
        provider = next(row for row in packet["coverage"] if row["source"] == "web")
        citation = next(row for row in packet["candidates"] if row["kind"] == "public_citation")
        self.assertEqual((provider["status"], provider["candidate_count"]), ("empty", 0))
        self.assertEqual(citation["discovery_source"], "caller_citation")
        self.assertEqual(citation["url"], observed["public_citation"]["url"])
        self.web_search.assert_called_once_with(query=observed["public_queries"][0], limit=2, rows="results")
        reviewed = run_program("priority-review", self.review_input(discovered, observed), math_research=self.owner)
        self.assertEqual(reviewed["status"], "ok")
        preflight = run_program("priority-preflight", {
            "claim_id": reviewed["signals"]["claim_id"], "max_age_hours": 48,
        }, math_research=self.owner)
        self.assertEqual(preflight["signals"]["direct_match_count"], 2)

    def test_catalog_reference_must_exist_before_egress(self):
        self.discover("dinov_312")
        self.catalog_search.reset_mock()
        self.web_search.reset_mock()
        self.scholarly_search.reset_mock()
        initial = dict(CONTROLS["dinov_312"]["claim"], catalogReferenceUrl="https://example.org/other-document")
        redacted = Mock()
        response = run_program("priority-discovery", {"claim": initial}, math_research=self.owner, web_search=redacted)
        self.assertEqual(response["errors"][0]["class"], "invalid_response")
        self.catalog_search.assert_not_called()
        self.assertEqual(redacted.mock_calls, [])

    def test_scholarly_alias_has_own_coverage_and_survives_the_provider_cap(self):
        primary = CONTROLS["dinov_312"]["public_queries"][0]
        alternate = "phase-space entropy geometric mean of the Jacobian"

        def response(provider, status, *identifiers):
            return {
                "papers": [{"provider": provider, "canonicalUrl": f"https://arxiv.org/abs/{identity}",
                            "title": f"Paper {identity}"} for identity in identifiers],
                "coverage": [{"provider": provider, "status": status, "retrievedAt": self.searched_at}],
            }

        discovered, observed = self.discover("dinov_312", scholarly_alias=alternate, scholarly_results={
            ("openalex", primary): response("openalex", "ok", "2607.00001", "2607.00002"),
            ("openalex", alternate): response("openalex", "ok", "2607.07851v1"),
            ("arxiv", alternate): response("arxiv", "quota"),
        })
        packet = discovered["signals"]["packet"]
        self.assertEqual(discovered["status"], "partial")
        self.assertEqual(packet["plan"]["public_scholarly_alias"], alternate)
        by_provider = {row["source"]: row for row in packet["coverage"]}
        self.assertEqual(by_provider["openalex"]["status"], "partial")
        self.assertEqual(by_provider["openalex"]["candidate_count"], 3)
        self.assertEqual([query["query"] for query in by_provider["openalex"]["queries"]], [primary, alternate])
        self.assertEqual(by_provider["arxiv"]["status"], "partial")
        self.assertEqual([query["provider_status"] for query in by_provider["arxiv"]["queries"]], ["empty", "quota"])
        self.assertEqual([row["url"].split("/")[-1] for row in packet["candidates"] if row["source"] == "openalex"],
                         ["2607.00001", "2607.07851v1"])
        self.web_search.assert_called_once_with(query=primary, limit=2, rows="results")
        self.assertEqual(self.catalog_search.call_args.kwargs["public_queries"], observed["public_queries"])
        self.assertEqual(self.scholarly_search.call_count, 6)

    def test_scholarly_alias_rejects_directed_github_leads_before_egress(self):
        owner = Mock()
        response = run_program("priority-discovery", {
            "claim": CONTROLS["dinov_312"]["claim"],
            "public_scholarly_alias": "github-pr:https://github.com/Okidoki9903/unsolved-science/pull/1838",
        }, math_research=owner)
        self.assertEqual(response["errors"][0]["class"], "invalid_input")
        self.assertEqual(owner.mock_calls, [])


if __name__ == "__main__":
    unittest.main()
