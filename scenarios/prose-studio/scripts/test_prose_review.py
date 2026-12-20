"""Regression tests for the review spec evaluator and run validator."""
import importlib.util
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location("prose_review", HERE / "prose_review.py")
pr = importlib.util.module_from_spec(spec)
spec.loader.exec_module(pr)


class RuleTests(unittest.TestCase):
    def test_word_limits(self):
        self.assertEqual(pr.check_rule("one two three", {"kind": "words_max", "value": 3}), (True, "3 words (max 3)"))
        self.assertFalse(pr.check_rule("one two three four", {"kind": "words_max", "value": 3})[0])
        self.assertTrue(pr.check_rule("one two three", {"kind": "words_min", "value": 3})[0])

    def test_subject_line_length(self):
        self.assertTrue(pr.check_rule("Subject: Hello\nBody", {"kind": "subject_line", "max_chars": 20})[0])
        self.assertFalse(pr.check_rule("No subject here", {"kind": "subject_line"})[0])
        self.assertFalse(pr.check_rule("Subject: " + "x" * 90, {"kind": "subject_line", "max_chars": 78})[0])

    def test_forbidden_and_required_regex(self):
        self.assertTrue(pr.check_rule("Clean copy only.", {"kind": "regex_forbidden", "pattern": r"as an ai"})[0])
        self.assertFalse(pr.check_rule("As an AI, here is a draft", {"kind": "regex_forbidden", "pattern": r"as an ai"})[0])
        self.assertTrue(pr.check_rule("Includes sample lesson", {"kind": "regex_required", "pattern": r"sample lesson"})[0])
        self.assertFalse(pr.check_rule("No invitation", {"kind": "regex_required", "pattern": r"sample lesson"})[0])

    def test_timed_beats_require_four_complete_contiguous_beats(self):
        good = """[0:00-0:07]
Action: owner looks at phone
Narration: content takes time
On-Screen Text: stop guessing
[0:07-0:15]
Action: calendar
Narration: sample month
On-Screen Text: 12 posts
[0:15-0:23]
Action: email
Narration: four emails
On-Screen Text: 4 emails
[0:23-0:30]
Action: button
Narration: inspect sample
On-Screen Text: Inspect sample
"""
        rule = {
            "kind": "timed_beats",
            "min": 4,
            "max_seconds": 30,
            "min_seconds": 25,
            "segment_patterns": {
                "picture/action": r"(?i)\b(?:picture|action|visual)\b",
                "narration": r"(?i)\b(?:narration|voiceover|voice over|vo)\b",
                "on-screen text": r"(?i)\b(?:on[- ]screen\s+text|text\s+on screen|overlay)\b",
            },
        }
        self.assertTrue(pr.check_rule(good, rule)[0])
        self.assertFalse(pr.check_rule("Beat 1 only", rule)[0])
        self.assertFalse(pr.check_rule(good.replace("On-Screen Text: Inspect sample", ""), rule)[0])
        seconds_form = """[0-7 seconds]
Visual: owner
Narration: opening
On-Screen Text: start
[7-15 seconds]
Visual: calendar
Narration: middle
On-Screen Text: posts
[15-23 seconds]
Visual: email
Narration: middle two
On-Screen Text: emails
[23-30 seconds]
Visual: button
Narration: close
On-Screen Text: inspect

Production Notes:
Shot [0-7 seconds]: suggested
"""
        self.assertTrue(pr.check_rule(seconds_form, rule)[0], pr.check_rule(seconds_form, rule))

    def test_segment_words(self):
        text = " ".join(["word"] * 130) + "\nComparison:\n1. first\n2. second"
        rule = {"kind": "segment_words", "split_pattern": r"(?im)^\s*comparison\b", "min": 120, "max": 160}
        self.assertTrue(pr.check_rule(text, rule)[0])
        self.assertFalse(pr.check_rule("too short\nComparison:\n1. first", rule)[0])

    def test_placeholder_labels_are_friendly(self):
        rule = {
            "kind": "placeholders",
            "patterns": [
                {"label": "sender placeholder", "pattern": r"\[Sender Name\]"},
                {"label": "address placeholder", "pattern": r"\[Postal Address\]"},
            ],
        }
        ok, detail = pr.check_rule("Bye\n[Sender Name]\n[Postal Address]", rule)
        self.assertTrue(ok)
        ok, detail = pr.check_rule("Bye\n[Sender Name]", rule)
        self.assertFalse(ok)
        self.assertEqual(detail, "missing address placeholder")


class EvaluationTests(unittest.TestCase):
    def test_evaluation_scores_and_distinctness(self):
        spec = {
            "review_date": "2026-12-15",
            "models": [
                {"id": "a", "label": "A", "model": "write.a", "license": "MIT", "expected_model": "model-a"},
                {"id": "b", "label": "B", "model": "write.b", "license": "MIT", "expected_model": "model-b"},
            ],
            "tasks": [
                {"id": "t1", "title": "Task", "brief": "Brief", "context": "Facts", "situation": "general",
                 "rules": [{"id": "short", "label": "Short", "kind": "words_max", "value": 10}]}
            ],
            "meta_rules": [],
        }
        runs = {
            "tasks": spec["tasks"],
            "models": spec["models"],
            "runs": [
                {"task": "t1", "model_id": "a", "elapsed_seconds": 10,
                 "run": {"id": "run-a", "status": "done", "drafts": ["clean short draft", "another clean draft"],
                         "steps": [{"provider": "local", "model": "model-a"}]}},
                {"task": "t1", "model_id": "b", "elapsed_seconds": 20,
                 "run": {"id": "run-b", "status": "done", "drafts": ["one two three four five six seven eight nine ten eleven", "second clean draft"],
                         "steps": [{"provider": "local", "model": "model-b"}]}},
            ],
        }
        review = pr.evaluate_runs(spec, runs)
        self.assertEqual(review["schema_version"], "prose-review/v1")
        self.assertEqual(review["totals"]["drafts"], 4)
        a = review["tasks"]["t1"]["models"]["a"]
        self.assertTrue(all(d["passed"] == 2 for d in a["drafts"]), a)
        b = review["tasks"]["t1"]["models"]["b"]
        long_draft = b["drafts"][0]
        self.assertFalse([c for c in long_draft["checks"] if c["id"] == "short"][0]["passed"])
        self.assertTrue(all(c["passed"] for d in a["drafts"] for c in d["checks"] if c["id"] == "distinct-draft"))

    def test_valid_run_checks_model_and_drafts(self):
        model = {"expected_model": "gemma4:12b"}
        ok = {
            "run": {
                "status": "done",
                "drafts": ["first draft", "second draft"],
                "steps": [{"provider": "ollama", "model": "gemma4:12b"}],
            }
        }
        self.assertEqual(pr.valid_run(ok, model), (True, ""))
        wrong = {
            "run": {
                "status": "done",
                "drafts": ["first draft", "second draft"],
                "steps": [{"provider": "ollama", "model": "other-model"}],
            }
        }
        valid, why = pr.valid_run(wrong, model)
        self.assertFalse(valid)
        self.assertIn("served model", why)
        dup = {"run": {"status": "done", "drafts": ["same", "same"], "steps": [{"provider": "ollama", "model": "gemma4:12b"}]}}
        self.assertFalse(pr.valid_run(dup, model)[0])


if __name__ == "__main__":
    unittest.main()
