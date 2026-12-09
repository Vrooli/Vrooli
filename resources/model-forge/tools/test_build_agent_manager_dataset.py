#!/usr/bin/env python3
"""Unit tests for the Agent Manager event-log dataset builder."""

from __future__ import annotations

import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

import build_agent_manager_dataset as builder


class PromptTests(unittest.TestCase):
    def test_extracts_a_codex_goal_instead_of_the_envelope(self) -> None:
        payload = {"content": '<codex_internal_context source="user_goal">\nUser set the goal: "Fix the failing build and run the tests"'}
        self.assertEqual(builder.user_prompt(payload), "Fix the failing build and run the tests")

    def test_extracts_an_objective_element(self) -> None:
        payload = {"content": "<objective>Implement the harness projection</objective>"}
        self.assertEqual(builder.user_prompt(payload), "Implement the harness projection")

    def test_skips_skill_headers_and_agents_injections(self) -> None:
        self.assertEqual(builder.user_prompt({"content": '<skills count="1"><skill id="x">...</skill></skills>'}), "")
        self.assertEqual(builder.user_prompt({"content": "# AGENTS.md instructions for /repo\n<INSTRUCTIONS>..."}), "")


class CommandTests(unittest.TestCase):
    def test_unwraps_bash_login_shell(self) -> None:
        self.assertEqual(builder.unwrap_bash("/bin/bash -lc 'cat a && echo hi'"), "cat a && echo hi")

    def test_extracts_cmd_from_a_codex_exec_script(self) -> None:
        payload = {"input": 'const r = await tools.exec_command({cmd:"git status --short",workdir:"/repo"}); text(r.output)'}
        command, workdir = builder.command_from_call(payload)
        self.assertEqual(command, "git status --short")
        self.assertEqual(workdir, "/repo")

    def test_prefers_a_direct_command_argument(self) -> None:
        command, _ = builder.command_from_call({"input": {"command": "ls -1"}})
        self.assertEqual(command, "ls -1")


if __name__ == "__main__":
    unittest.main()
