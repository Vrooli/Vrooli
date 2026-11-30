import contextlib
import io
import json
from pathlib import Path
import runpy
from types import SimpleNamespace
import unittest
from unittest.mock import Mock


SOURCE = Path(__file__).resolve().parents[1] / "prove.py"


class ProofProgramTest(unittest.TestCase):
    def setUp(self):
        self.input = {"problem_id": "example", "attempt_id": "attempt-b", "resume_from": "attempt-a"}
        self.attempt = {"problemId": "example", "attemptId": "attempt-b", "resumeFrom": "attempt-a"}
        self.prepare = Mock(return_value=SimpleNamespace(raw=lambda: {
            "attempt": {**self.attempt, "status": "pending"},
            "problem": {"id": "example", "sourceUrl": "https://example.com", "statement": "True", "target": "def MathResearchTarget.Goal := True"},
            "resumeCheckpoint": "Use the constructor of True.",
        }))
        self.finish = Mock()
        self.agent = Mock()
        self.agent.start.return_value.head.return_value = [{"execution_id": "execution-b"}]

    def invoke(self):
        bindings = SimpleNamespace(attempt=SimpleNamespace(prepare=self.prepare, finish=self.finish))
        program = SimpleNamespace(inputs=lambda: self.input, classify=lambda exc: ("failed", "kernel_runtime"))
        output = io.StringIO()
        with contextlib.redirect_stdout(output):
            runpy.run_path(str(SOURCE), init_globals={"program": program, "math_research": bindings, "agent": self.agent})
        return json.loads(output.getvalue())

    def collect(self, status, result=None):
        self.agent.collect.return_value.head.return_value = [{
            "execution_id": "execution-b",
            "status": status,
            "evidence": {"result": result},
        }]

    def finish_with(self, verdict, receipt_id=""):
        self.finish.return_value = SimpleNamespace(raw=lambda: {"attempt": {
            **self.attempt,
            "status": "finished",
            "executionId": "execution-b",
            "verdict": verdict,
            "proofReceiptId": receipt_id,
        }})

    def test_pending_retry_reuses_execution_key_and_passes_checkpoints(self):
        self.collect("running")
        pending = self.invoke()
        self.assertEqual(pending["status"], "partial")
        self.assertEqual(pending["signals"]["execution_id"], "execution-b")
        self.finish.assert_not_called()

        self.collect("succeeded", {"outcome": "checkpoint", "proof": "", "checkpoint": "Try `True.intro`."})
        self.finish_with("unsubmitted")
        finished = self.invoke()
        self.assertEqual(finished["status"], "partial")
        self.assertEqual(finished["signals"]["attempt_status"], "finished")
        self.assertEqual(self.agent.start.call_args_list[0], self.agent.start.call_args_list[1])
        self.assertIs(self.agent.start.call_args.kwargs["recoverable"], True)
        self.assertEqual(self.agent.start.call_args.kwargs["input"]["checkpoint"], "Use the constructor of True.")
        self.finish.assert_called_once_with(problem_id="example", attempt_id="attempt-b", execution_id="execution-b", proof="", checkpoint="Try `True.intro`.")

    def test_only_the_independent_receipt_establishes_verification(self):
        self.collect("succeeded", {"outcome": "candidate", "proof": "True.intro", "checkpoint": "Constructor."})
        for verdict, expected in (("rejected", "partial"), ("verified", "ok")):
            with self.subTest(verdict=verdict):
                self.finish_with(verdict, "lean-receipt")
                result = self.invoke()
                self.assertEqual(result["status"], expected)
                self.assertEqual(result["signals"]["verdict"], verdict)
                self.assertIn("lean-receipt", result["evidence"])
                self.assertEqual(self.finish.call_args.kwargs["proof"], "True.intro")

    def test_finished_attempt_has_no_workflow_effect(self):
        self.finish_with("verified", "lean-receipt")
        self.prepare.return_value = self.finish.return_value
        self.assertEqual(self.invoke()["status"], "ok")
        self.agent.start.assert_not_called()
        self.agent.collect.assert_not_called()
        self.finish.assert_not_called()

    def test_malformed_terminal_result_saves_an_infrastructure_checkpoint(self):
        self.collect("succeeded", {"outcome": "candidate", "proof": "", "checkpoint": "No term yet."})
        self.finish_with("unsubmitted")
        result = self.invoke()
        self.assertEqual(result["status"], "failed")
        self.assertEqual(result["signals"]["attempt_status"], "finished")
        self.assertEqual(result["errors"][0]["class"], "invalid_response")
        self.assertEqual(self.finish.call_args.kwargs["proof"], "")
        self.assertIn("Use the constructor of True.", self.finish.call_args.kwargs["checkpoint"])

    def test_terminal_failure_preserves_owner_diagnostic_and_predecessor(self):
        self.agent.collect.return_value.head.return_value = [{
            "execution_id": "execution-b",
            "status": "WORKFLOW_EXECUTION_STATUS_BUDGET_EXHAUSTED",
            "terminal_reason": {"code": "budget_exhausted", "message": "Turn limit reached"},
        }]
        self.finish_with("unsubmitted")
        result = self.invoke()
        self.assertEqual(result["status"], "failed")
        self.assertEqual(result["signals"]["attempt_status"], "finished")
        self.assertEqual(result["errors"][0]["class"], "workflow_failed")
        self.assertIn("Turn limit reached", result["errors"][0]["detail"])
        self.assertIn("Prior checkpoint from attempt-a", self.finish.call_args.kwargs["checkpoint"])
        self.assertIn("Use the constructor of True.", self.finish.call_args.kwargs["checkpoint"])

    def test_unrecognized_execution_status_does_not_finalize_the_attempt(self):
        self.collect("unknown")
        result = self.invoke()
        self.assertEqual(result["status"], "failed")
        self.assertEqual(result["signals"]["attempt_status"], "pending")
        self.finish.assert_not_called()
