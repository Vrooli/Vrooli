import contextlib
import io
import json
from pathlib import Path
import runpy
from types import SimpleNamespace
import unittest
from unittest.mock import Mock


SOURCE = Path(__file__).resolve().parents[1] / "claim-review-evidence.py"
CLAIM_ID = "claim-" + "a" * 64
REVIEW_ID = "peer-review-" + "b" * 64
REPLAY_ID = "replay-" + "c" * 64
TARGET_SHA = "d" * 64
DRAFT_SHA = "e" * 64


class ClaimReviewEvidenceTest(unittest.TestCase):
    def setUp(self):
        self.inputs = {"claim_id": CLAIM_ID, "target_sha256": TARGET_SHA, "draft_sha256": DRAFT_SHA}
        self.detail = {
            "claimId": CLAIM_ID,
            "targetSha256": TARGET_SHA,
            "draftSha256": DRAFT_SHA,
            "reviewer": "sensitive reviewer label",
            "reviewedScope": "sensitive scope description",
            "evidenceKind": "PEER_REVIEW_EVIDENCE_KIND_EXACT_COMPUTATION",
            "verdict": "PEER_REVIEW_VERDICT_CHANGES_REQUIRED",
            "findings": [{
                "resolution": "PEER_REVIEW_FINDING_RESOLUTION_OPEN",
                "description": "sensitive original finding",
            }],
            "replayId": REPLAY_ID,
        }
        self.owner = {"claim": {"claimId": CLAIM_ID}, "reviews": [{
            "reviewId": REVIEW_ID, "input": self.detail, "current": True,
        }], "dispositions": [{
            "evidenceKind": self.detail["evidenceKind"], "verdict": self.detail["verdict"],
        }]}
        self.read = Mock(return_value=SimpleNamespace(raw=lambda: self.owner))

    def run_program(self):
        output = io.StringIO()
        with contextlib.redirect_stdout(output):
            runpy.run_path(str(SOURCE), init_globals={
                "program": SimpleNamespace(inputs=lambda: self.inputs, classify=lambda exc: ("unavailable", "scenario_unreachable")),
                "math_research": SimpleNamespace(claim=SimpleNamespace(peer_reviews=self.read)),
            })
        self.assertNotIn("sensitive", output.getvalue())
        return json.loads(output.getvalue())

    def test_exact_scoped_read_omits_review_bodies(self):
        result = self.run_program()
        self.assertEqual(result["status"], "ok")
        self.assertEqual(result["evidence"], [CLAIM_ID, REVIEW_ID, REPLAY_ID])
        self.assertEqual(result["signals"]["dispositions"], [{"evidence_kind": "exact_computation", "verdict": "changes_required"}])
        self.assertEqual(result["signals"]["reviews"], [{
            "review_id": REVIEW_ID, "current": True, "evidence_kind": "exact_computation",
            "verdict": "changes_required", "open_findings": 1, "resolved_findings": 0, "replay_id": REPLAY_ID,
        }])
        self.read.assert_called_once_with(claim_id=CLAIM_ID, target_sha256=TARGET_SHA, draft_sha256=DRAFT_SHA, rows="reviews")

    def test_mixed_digest_owner_response_is_rejected(self):
        self.detail["draftSha256"] = "0" * 64
        response = self.run_program()
        self.assertEqual(response["status"], "failed")
        self.assertEqual(response["errors"][0]["class"], "invalid_response")
        self.assertEqual(response["signals"]["reviews"], [])

    def test_pagination_absence_and_unavailability_are_distinct(self):
        self.owner["nextAfterReviewId"] = REVIEW_ID
        result = self.run_program()
        self.assertEqual(result["status"], "partial")
        self.assertEqual(result["signals"]["next_after_review_id"], REVIEW_ID)

        self.inputs["after_review_id"] = REVIEW_ID
        self.owner = {"claim": {"claimId": CLAIM_ID}}
        result = self.run_program()
        self.assertEqual(self.read.call_args.kwargs["after"], REVIEW_ID)
        self.assertEqual(result["status"], "ok")
        self.assertEqual(result["signals"]["reviews"], [])

        self.read.side_effect = ConnectionError()
        result = self.run_program()
        self.assertEqual(result["status"], "unavailable")
        self.assertEqual(result["errors"][0]["class"], "scenario_unreachable")


if __name__ == "__main__":
    unittest.main()
