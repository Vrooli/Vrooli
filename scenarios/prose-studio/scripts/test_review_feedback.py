"""Regression tests for review_feedback.py (operator review export handling)."""
import importlib.util
import json
from pathlib import Path
import tempfile
import unittest

HERE = Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location("review_feedback", HERE / "review_feedback.py")
rf = importlib.util.module_from_spec(spec)
spec.loader.exec_module(rf)


class ReviewFeedbackTests(unittest.TestCase):
    def test_summarizes_and_records_valid_feedback(self):
        sample = {
            "schema": "prose-review-feedback/v1",
            "tasks": {"email": {"preferred": "human-local", "priority": "voice", "notes": "Shorten the opening."}},
            "models": {"email__human-local": {"model": "human-local", "score": "8", "verdict": "edit",
                                               "defects": ["generic/AI register"], "notes": "Good specifics."}},
            "overall_models": {"human-local": {"scores": {"score_natural": "4", "score_useful": "5"}}},
            "overall": {"decision": "adopt_local", "priorities": ["Collect operator edits as style examples"], "notes": "Useful baseline."},
        }
        with tempfile.TemporaryDirectory() as td:
            src = Path(td) / "feedback.json"
            src.write_text(json.dumps(sample), encoding="utf-8")
            summary = rf.summarize(rf.load(str(src)))
            self.assertEqual(summary["preferred_by_task"], {"email": "human-local"})
            self.assertEqual(summary["model_average_task_scores"], {"human-local": 8.0})
            self.assertEqual(summary["overall_model_averages_1_5"], {"human-local": 4.5})
            self.assertEqual(summary["defect_counts"], {"generic/AI register": 1})
            out = Path(td) / "recorded.json"
            self.assertEqual(rf.main(["record", str(src), "--out", str(out)]), 0)
            self.assertEqual(json.loads(out.read_text(encoding="utf-8"))["schema"], "prose-review-feedback/v1")

    def test_rejects_wrong_schema(self):
        with tempfile.TemporaryDirectory() as td:
            src = Path(td) / "bad.json"
            src.write_text(json.dumps({"schema": "other/v1", "tasks": {}, "models": {}}), encoding="utf-8")
            with self.assertRaises(ValueError):
                rf.load(str(src))
            self.assertEqual(rf.main(["validate", str(src)]), 1)


if __name__ == "__main__":
    unittest.main()
