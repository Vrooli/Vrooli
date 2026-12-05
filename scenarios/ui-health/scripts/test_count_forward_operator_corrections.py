"""Focused regressions for coverage-aware forward correction metrics."""
import importlib.util
import unittest
from pathlib import Path
from unittest.mock import patch

SCRIPT = Path(__file__).with_name("count-forward-operator-corrections.py")
spec = importlib.util.spec_from_file_location("forward_count", SCRIPT)
forward = importlib.util.module_from_spec(spec)
spec.loader.exec_module(forward)


def review():
    return {
        "review_id": "review-1", "scenario": "demo", "status": "completed",
        "review_started_at": "2026-01-01T10:00:00Z", "review_ended_at": "2026-01-01T11:00:00Z",
        "review_evidence": [{"label": "review", "uri": "review/index.html"}],
        "reviewed_pages": [
            {"page_id": "phone", "route": "/", "viewport": "phone", "evidence": {"label": "phone", "uri": "phone.png"}},
            {"page_id": "desktop", "route": "/", "viewport": "desktop", "evidence": {"label": "desktop", "uri": "desktop.png"}},
        ],
    }


def coverage(state="readable"):
    return {"source_availability": {name: {"state": state if name != "agent-manager" else "unavailable"}
                                     for name in ("claude", "codex", "web-console", "agent-manager")}}


class ForwardCountTests(unittest.TestCase):
    def test_counts_defect_page_pairs_and_requires_full_adjudication(self):
        manifest = review()
        candidates = [{"evidence_id": "a", "source_anchors": [{"source": "claude", "message": "private"}]},
                     {"evidence_id": "b", "source_anchors": [{"source": "codex", "message": "private"}]}]
        decisions = [
            {"evidence_id": "a", "review_id": "review-1", "decision": "confirmed", "defect_key": "nav", "defect_class": "navigation", "page_ids": ["phone"], "review_anchor": "phone.png#nav"},
            {"evidence_id": "b", "review_id": "review-1", "decision": "confirmed", "defect_key": "nav", "defect_class": "navigation", "page_ids": ["desktop"], "review_anchor": "desktop.png#nav"},
        ]
        with patch.object(forward, "source_inventory", return_value={}):
            result = forward.publish(manifest, candidates, decisions, coverage())
        self.assertEqual(result["defect_page_pairs"], 2)
        self.assertEqual(result["reviewed_page_count"], 2)
        self.assertEqual(result["defects_per_reviewed_page"], 1.0)
        self.assertEqual(result["count_status"], "complete")

    def test_missing_coverage_never_publishes_zero_as_complete(self):
        with patch.object(forward, "source_inventory", return_value={}):
            result = forward.publish(review(), [], [], None)
        self.assertEqual(result["count"], 0)
        self.assertEqual(result["count_status"], "provisional")
        self.assertIn("discovery_coverage_missing", result["coverage"]["degraded_sources"])

    def test_confirmed_mention_requires_valid_page_link(self):
        candidate = [{"evidence_id": "a", "source_anchors": []}]
        decision = [{"evidence_id": "a", "review_id": "review-1", "decision": "confirmed", "defect_key": "x", "defect_class": "layout", "page_ids": ["missing"], "review_anchor": "page.png"}]
        with patch.object(forward, "source_inventory", return_value={}):
            with self.assertRaisesRegex(ValueError, "page_ids"):
                forward.publish(review(), candidate, decision, coverage())

    def test_review_requires_explicit_page_coverage(self):
        manifest = review()
        manifest["reviewed_pages"] = []
        import json
        from tempfile import TemporaryDirectory
        with TemporaryDirectory() as directory:
            path = Path(directory) / "review.json"
            path.write_text(json.dumps(manifest), encoding="utf-8")
            with self.assertRaisesRegex(ValueError, "reviewed_pages"):
                forward.load_review(path)


if __name__ == "__main__":
    unittest.main()
