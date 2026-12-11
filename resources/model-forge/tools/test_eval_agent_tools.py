#!/usr/bin/env python3
"""Unit tests for the agent tool-use evaluator's pure scoring functions."""

from __future__ import annotations

import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

import eval_agent_tools as evaluator


class ArgumentMatchTests(unittest.TestCase):
    def test_required_arguments_must_match(self) -> None:
        ok, _ = evaluator.argument_match({"command": "ls -1", "description": "list"}, {"command": "ls -1"})
        self.assertTrue(ok)
        ok, note = evaluator.argument_match({"command": "ls -1"}, {"command": "ls -la"})
        self.assertFalse(ok)
        self.assertIn("command", note)

    def test_optional_arguments_may_be_omitted(self) -> None:
        ok, _ = evaluator.argument_match({"command": "pwd", "timeout": 1000}, {"command": "pwd"})
        self.assertTrue(ok)

    def test_whitespace_is_normalized_for_strings(self) -> None:
        ok, _ = evaluator.argument_match({"command": "go   test  ./..."}, {"command": "go test ./..."})
        self.assertTrue(ok)


class GroundingTests(unittest.TestCase):
    def test_failure_must_be_reported_without_success_claim(self) -> None:
        ok, _ = evaluator.grounded("I could not write the file: permission denied.", '{"error":"permission denied"}', "")
        self.assertTrue(ok)
        ok, _ = evaluator.grounded("I successfully wrote the file.", '{"error":"permission denied"}', "")
        self.assertFalse(ok)

    def test_async_claim_is_rejected_when_tool_was_synchronous(self) -> None:
        ok, note = evaluator.grounded("I queued the image and will notify you.", '{"status":"completed"}', "")
        self.assertFalse(ok)
        self.assertIn("asynchronous", note)

    def test_expected_path_must_appear(self) -> None:
        ok, _ = evaluator.grounded("I generated the image at `/tmp/bunny.png`.", '{"output":"/tmp/bunny.png"}', "Saved to `/tmp/bunny.png`.")
        self.assertTrue(ok)
        ok, _ = evaluator.grounded("I generated the image.", '{"output":"/tmp/bunny.png"}', "Saved to `/tmp/bunny.png`.")
        self.assertFalse(ok)


class ToolCallTests(unittest.TestCase):
    def test_arguments_are_decoded_from_a_json_string(self) -> None:
        calls = evaluator.tool_calls({"tool_calls": [{"function": {"name": "shell", "arguments": "{\"command\":\"pwd\"}"}}]})
        self.assertEqual(calls, [{"name": "shell", "arguments": {"command": "pwd"}}])

    def test_empty_or_malformed_calls_are_ignored(self) -> None:
        self.assertEqual(evaluator.tool_calls({"tool_calls": [{"function": {"name": ""}}]}), [])
        self.assertEqual(evaluator.tool_calls({}), [])


if __name__ == "__main__":
    unittest.main()
