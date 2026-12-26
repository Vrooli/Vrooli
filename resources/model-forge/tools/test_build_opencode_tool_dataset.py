#!/usr/bin/env python3
"""Unit tests for the OpenCode tool-use dataset builder."""

from __future__ import annotations

import json
import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

import build_opencode_tool_dataset as builder


class DatasetBuilderTests(unittest.TestCase):
    def test_canonical_rows_carry_tools_and_a_tool_call(self) -> None:
        rows = builder.canonical_rows()
        self.assertGreaterEqual(len(rows), 20)
        tool_names = {tool["function"]["name"] for tool in builder.TOOLS}
        self.assertEqual(tool_names, {"shell", "read", "write", "edit", "glob", "grep"})
        bunny = next(row for row in rows if row["id"] == "bunny-single")
        self.assertEqual(bunny["tools"], builder.TOOLS)
        call = bunny["messages"][2]
        self.assertEqual(call["role"], "assistant")
        self.assertEqual(call["tool_calls"][0]["function"]["name"], "shell")
        self.assertIn("image-tools ai generate", call["tool_calls"][0]["function"]["arguments"]["command"])
        self.assertIn("/tmp/bunny.png", call["tool_calls"][0]["function"]["arguments"]["command"])

    def test_multi_turn_row_keeps_every_assistant_turn(self) -> None:
        rows = builder.canonical_rows()
        multi = next(row for row in rows if row["id"] == "bunny-multiturn")
        assistant_turns = [message for message in multi["messages"] if message["role"] == "assistant"]
        self.assertGreaterEqual(len(assistant_turns), 3)
        self.assertEqual(sum(1 for message in assistant_turns if message.get("tool_calls")), 2)

    def test_split_writes_train_and_heldout_atomically(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            train = Path(directory) / "train.jsonl"
            heldout = Path(directory) / "heldout.jsonl"
            code = builder.main(["--out", str(train), "--heldout-out", str(heldout), "--heldout-every", "5"])
            self.assertEqual(code, 0)
            train_rows = [json.loads(line) for line in train.read_text().splitlines()]
            heldout_rows = [json.loads(line) for line in heldout.read_text().splitlines()]
            self.assertGreater(len(train_rows), len(heldout_rows))
            self.assertEqual(len(train_rows) + len(heldout_rows), len(builder.canonical_rows()))
            self.assertTrue(all(row["tools"] for row in train_rows))
            self.assertTrue(all(row["tools"] for row in heldout_rows))


    def test_negative_rows_cover_grounding_and_recovery(self) -> None:
        rows = builder.negative_rows()
        ids = {row["id"] for row in rows}
        for want in ("negative-empty-result", "negative-unknown-tool", "negative-wrong-image-command", "negative-timeout"):
            self.assertIn(want, ids)
        empty = next(row for row in rows if row["id"] == "negative-empty-result")
        self.assertIn("cannot yet confirm", empty["messages"][4]["content"])
        self.assertEqual(empty["messages"][5]["tool_calls"][0]["function"]["name"], "read")

    def test_legacy_bash_alias_is_normalized_to_shell(self) -> None:
        import sqlite3
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "opencode.db"
            db = sqlite3.connect(path)
            db.execute("CREATE TABLE session_message (session_id TEXT, type TEXT, data TEXT, time_created INTEGER)")
            messages = [
                ("user", {"text": "list the files"}),
                ("assistant", {"content": [
                    {"type": "tool", "name": "bash", "state": {
                        "status": "completed", "input": {"command": "ls -1"},
                        "content": [{"type": "text", "text": "README.md\n"}],
                    }},
                    {"type": "tool", "name": "read", "state": {
                        "status": "completed", "input": {"path": "README.md"},
                        "content": [{"type": "text", "text": "readme"}],
                    }},
                ]}),
                ("idle", {"outcome": "succeeded"}),
                ("assistant", {"content": [{"type": "text", "text": "README.md is present."}]}),
            ]
            for index, (kind, payload) in enumerate(messages):
                db.execute("INSERT INTO session_message VALUES (?,?,?,?)", ("ses_test", kind, json.dumps(payload), index))
            db.commit()
            db.close()
            rows = builder.extract_real_rows(str(path), 10)
            self.assertEqual(len(rows), 1)
            calls = [message for message in rows[0]["messages"] if message.get("tool_calls")]
            self.assertEqual(len(calls[0]["tool_calls"]), 1)
            self.assertEqual(calls[0]["tool_calls"][0]["function"]["name"], "shell")
    def test_family_split_keeps_every_family_in_heldout(self) -> None:
        rows = builder.canonical_rows()
        train, heldout = builder.split_rows(rows, 0.2)
        self.assertTrue(train)
        self.assertTrue(heldout)
        families = {row["task_family"] for row in rows}
        held_families = {row["task_family"] for row in heldout}
        self.assertEqual(families, held_families)


if __name__ == "__main__":
    unittest.main()
