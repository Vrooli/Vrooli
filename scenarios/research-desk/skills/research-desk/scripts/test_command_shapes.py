import json
import unittest
from pathlib import Path


SCENARIO = Path(__file__).resolve().parents[3]
SKILL = Path(__file__).resolve().parents[1] / "SKILL.md"
MANIFEST = SCENARIO / "cli" / "manifest.json"


class CommandShapeDocsTest(unittest.TestCase):
    def test_launch_options_documents_its_argument_shape(self):
        text = SKILL.read_text()
        manifest = json.loads(MANIFEST.read_text())
        command = next(
            command
            for group in manifest["groups"]
            for command in group.get("commands", [])
            if command["name"] == "launch-options"
        )

        self.assertEqual(command.get("positionals", []), [])
        self.assertEqual([flag["name"] for flag in command.get("flags", [])], ["topics"])
        self.assertIn("no positional arguments", command["description"].lower())
        self.assertIn(
            "`launch-options` takes no positional arguments; `--topics` is optional",
            text,
        )

    def test_launch_workflow_examples_are_registered_and_explicit(self):
        text = SKILL.read_text()
        manifest = json.loads(MANIFEST.read_text())
        registered = {
            command["name"]
            for group in manifest["groups"]
            for command in group.get("commands", [])
        }
        examples = [
            "research-desk launch-options [--topics <topic-a,topic-b>]",
            "research-desk preflight <commission-id>",
            "research-desk preflight --spec-file <spec.json>",
            "research-desk build <spec.json>",
            "research-desk build --relaunch-of <commission-id>",
            "research-desk launch <commission-id>",
            "research-desk launch-status <commission-id>",
            "research-desk launch-messages <commission-id>",
            "research-desk control <commission-id>",
            "research-desk say <commission-id>",
        ]

        for example in examples:
            with self.subTest(example=example):
                command = example.split()[1]
                self.assertIn(command, registered)
                self.assertIn(example, text)

        self.assertIn("do not combine them", text)
        self.assertIn("`--help`", text)


if __name__ == "__main__":
    unittest.main()
