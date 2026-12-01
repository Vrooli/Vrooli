import contextlib
from datetime import datetime, timedelta, timezone
import io
import json
from pathlib import Path
import runpy
from types import SimpleNamespace
import unittest
from unittest.mock import Mock


SOURCE = Path(__file__).resolve().parents[1] / "priority-preflight.py"
ACTIVE = "PRIOR_WORK_KIND_ACTIVE_WORK"
PUBLISHED = "PRIOR_WORK_KIND_PUBLISHED_RESULTS"


def observation(kind, outcome, reference="https://example.org/search", age=0):
    return {
        "kind": kind,
        "outcome": "PRIOR_WORK_OUTCOME_" + outcome,
        "referenceUrl": reference,
        "checkedAt": (datetime.now(timezone.utc) - timedelta(seconds=60, hours=age)).isoformat(),
        "notes": "Compared the scope with the saved source question.",
    }


class PriorityPreflightTest(unittest.TestCase):
    def run_preflight(self, subproblem, observations, max_age=48, claim_id="claim-example"):
        response = {"claim": {"claimId": claim_id, "input": {
            "catalogSnapshotId": "wowii-" + "b" * 64,
            "catalogReferenceUrl": "https://example.org/catalog",
            "sourceLocator": "https://example.org/primary#exact",
            "sourceVersion": "v1",
            "sourceDocumentSha256": "a" * 64,
            "subproblem": subproblem,
            "statement": "Statement",
            "scope": "Scope",
            "outOfScope": "Exclusions",
            "priorWork": observations,
        }}}
        retrieve = Mock(return_value=SimpleNamespace(raw=lambda: response))
        bindings = SimpleNamespace(claim=SimpleNamespace(get=retrieve))
        program = SimpleNamespace(inputs=lambda: {"claim_id": "claim-example", "max_age_hours": max_age})
        output = io.StringIO()
        with contextlib.redirect_stdout(output):
            runpy.run_path(str(SOURCE), init_globals={"program": program, "math_research": bindings})
        if max_age:
            retrieve.assert_called_once_with(claim_id="claim-example")
        else:
            retrieve.assert_not_called()
        return json.loads(output.getvalue())

    def test_wow268_direct_match_survives_stale_other_search(self):
        prior_reference = "https://data.palomar-registry.org/entries/PALOMAR-2026-11-28-000041-v1.json"
        result = self.run_preflight("Written on the Wall II 268", [
            observation(ACTIVE, "INCOMPLETE", age=72),
            observation(PUBLISHED, "DIRECT_MATCH", prior_reference, age=72),
        ])
        self.assertEqual(result["signals"]["disposition"], "prior_work_found")
        self.assertEqual(result["signals"]["direct_matches"][0]["reference_url"], prior_reference)
        self.assertEqual({gap["reason"] for gap in result["signals"]["coverage_gaps"]}, {
            "incomplete_search", "stale_search",
        })

    def test_dinov_other_subproblem_does_not_count_as_match(self):
        result = self.run_preflight("Dinov Problem 3.12", [
            observation(ACTIVE, "RELATED", "https://github.com/Okidoki9903/unsolved-science/pull/1307"),
            observation(PUBLISHED, "NO_MATCH_IN_SEARCH"),
        ])
        self.assertEqual(result["signals"]["disposition"], "reviewed_search")
        self.assertEqual(result["signals"]["direct_matches"], [])
        self.assertEqual(result["evidence"], ["claim-example"])

    def test_missing_or_future_dated_search_needs_review(self):
        result = self.run_preflight("Example", [observation(ACTIVE, "DIRECT_MATCH", age=-1)])
        self.assertEqual(result["status"], "partial")
        self.assertEqual(result["signals"]["disposition"], "refresh_required")
        self.assertEqual({gap["reason"] for gap in result["signals"]["coverage_gaps"]}, {
            "future_timestamp", "missing_search",
        })

    def test_invalid_age_does_not_read(self):
        result = self.run_preflight("Example", [], max_age=0)
        self.assertEqual(result["errors"][0]["class"], "invalid_input")

    def test_rejects_response_for_other_claim(self):
        result = self.run_preflight("Example", [], claim_id="different-claim")
        self.assertEqual(result["errors"][0]["class"], "invalid_response")

    def test_large_claim_reports_counts_and_keeps_preview_bounded(self):
        result = self.run_preflight("ℝ" * 1300, [
            observation(PUBLISHED, "DIRECT_MATCH", "https://example.org/" + "a" * 1900)
            for _ in range(19)
        ] + [observation(ACTIVE, "NO_MATCH_IN_SEARCH")])
        self.assertEqual(result["signals"]["direct_match_count"], 19)
        self.assertEqual(len(result["signals"]["direct_matches"]), 3)
        self.assertEqual(result["signals"]["reviewed_observation_count"], 20)
        self.assertEqual(result["signals"]["source_locator"], "https://example.org/primary#exact")
        self.assertEqual(result["signals"]["subproblem"], "ℝ" * 1300)
        self.assertLess(len(json.dumps(result, ensure_ascii=False).encode("utf-8")), 65536)


if __name__ == "__main__":
    unittest.main()
