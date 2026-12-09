#!/usr/bin/env python3
"""Unit tests for the reference PEFT trainer's data contract."""

from __future__ import annotations

import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

import peft_train


class FakeTokenizer:
    chat_template = "fake"

    def __init__(self) -> None:
        self.calls: list[dict] = []
        self._markers = {
            "<|start_of_role|>assistant<|end_of_role|>": [90, 91],
            "<|end_of_text|>": [99],
            "<|im_start|>assistant\n": [80, 81],
            "<|im_end|>": [89],
        }

    def apply_chat_template(self, messages, tokenize=False, add_generation_prompt=False, **kwargs):
        self.calls.append({"messages": messages, "add_generation_prompt": add_generation_prompt, **kwargs})
        return "rendered"

    def encode(self, value: str, add_special_tokens: bool = False):
        return list(self._markers.get(value, [ord(ch) for ch in value]))


class RenderRowTests(unittest.TestCase):
    def test_tools_are_passed_to_the_chat_template(self) -> None:
        tokenizer = FakeTokenizer()
        tools = [{"type": "function", "function": {"name": "shell"}}]
        row = {"messages": [{"role": "user", "content": "hi"}], "tools": tools}
        self.assertEqual(peft_train.render_row(row, tokenizer), "rendered")
        self.assertEqual(tokenizer.calls[0]["tools"], tools)
        self.assertFalse(tokenizer.calls[0]["add_generation_prompt"])

    def test_rows_without_tools_do_not_pass_an_empty_tools_list(self) -> None:
        tokenizer = FakeTokenizer()
        peft_train.render_row({"messages": [{"role": "user", "content": "hi"}]}, tokenizer)
        self.assertNotIn("tools", tokenizer.calls[0])


class AssistantLabelsTests(unittest.TestCase):
    def test_labels_every_assistant_span_and_masks_prompt_and_tool_results(self) -> None:
        tokenizer = FakeTokenizer()
        start = [90, 91]
        end = [99]
        ids = (
            [1, 2] + start + [10, 11] + end
            + [3, 4] + start + [20, 21, 22] + end
            + [5]
        )
        labels = peft_train.assistant_labels(ids, tokenizer)
        self.assertEqual(labels[:4], [-100, -100, -100, -100])
        self.assertEqual(labels[4:6], [10, 11])
        self.assertEqual(labels[6], -100)
        self.assertEqual(labels[9:11], [-100, -100])
        self.assertEqual(labels[11:14], [20, 21, 22])
        self.assertEqual(labels[14], -100)
        self.assertEqual(labels[-1], -100)

    def test_chatml_markers_are_supported(self) -> None:
        tokenizer = FakeTokenizer()
        ids = [1] + [80, 81] + [7, 8] + [89] + [2]
        labels = peft_train.assistant_labels(ids, tokenizer)
        self.assertEqual(labels[3:5], [7, 8])
        self.assertEqual(labels[5], -100)

    def test_unknown_template_falls_back_to_the_final_assistant_marker(self) -> None:
        tokenizer = FakeTokenizer()
        ids = [1, 2, 3]
        self.assertEqual(peft_train.assistant_labels(ids, tokenizer), [1, 2, 3])


if __name__ == "__main__":
    unittest.main()
