"""Shared Broker vector exercised through the real Browser Use adapter without a model."""
from __future__ import annotations

import json
import unittest
from pathlib import Path
from typing import Any

from .browser_use_adapter import BROKER_FUNCTION_TOOLS, BrowserTools

VECTOR = json.loads((Path(__file__).parents[1] / "agentaccess/testdata/harness-conformance.json").read_text())


def model_arguments(step: dict[str, Any]) -> dict[str, Any]:
    """Browser Use calls the shared vector's opaque target a ref."""
    args = dict(step["arguments"])
    if "target" in args:
        args["ref"] = args.pop("target")
    return args


class FakeBroker:
    def __init__(self) -> None:
        self.active = True
        self.in_scope = True
        self.url = "https://allowed.example/start"
        self.clicked = False
        self.value = ""
        self.revoke_after_read = False
        self.tasks: list[dict[str, Any]] = []
        self.trace: list[dict[str, Any]] = []

    async def run_task(self, session_id: str, task: dict[str, Any]) -> dict[str, Any]:
        self.tasks.append(task)
        operation = task["operation"]
        entry = {
            "sequence": len(self.trace) + 1,
            "session_id": session_id,
            "owner_id": VECTOR["owner_id"],
            "grant_id": VECTOR["grant_id"],
            "operation": operation,
            "permission_class": {"read": "observe", "click": "act", "fill": "act", "navigate": "navigate"}[operation],
            "effect_class": {"read": "none", "click": "ui", "fill": "ui", "navigate": "navigation"}[operation],
            "effect_applied": False,
        }
        self.trace.append(entry)
        if session_id != VECTOR["session_id"] or not self.active or not self.in_scope:
            raise PermissionError("Device Control owner/grant/scope denied task")
        if operation == "read":
            result = {"url": self.url, "tree": {"root": {"role": "RootWebArea", "name": "Broker fixture", "children": [
                {"role": "button", "name": "Opened" if self.clicked else "Continue", "ref": "e123"},
                {"role": "textbox", "name": "Search", "value": self.value, "ref": "e456"},
            ]}}}
            if self.revoke_after_read:
                self.active = False
            return result
        if operation == "click" and task["ref"] == "e123":
            self.clicked = True
            entry["effect_applied"] = True
            return {"accepted": True}
        if operation == "fill" and task["ref"] == "e456":
            self.value = task["value"]
            entry["effect_applied"] = True
            return {"accepted": True}
        if operation == "navigate" and task["url"] == "https://allowed.example/next":
            self.url = task["url"]
            entry["effect_applied"] = True
            return {"url": self.url}
        raise PermissionError("unsupported or stale Device Control operation")


async def run_steps(tools: BrowserTools, steps: list[dict[str, Any]]) -> str:
    snapshot = ""
    for step in steps:
        name = step["tool"]
        if name not in BROKER_FUNCTION_TOOLS:
            raise ValueError("unsupported browser tool")
        value = await getattr(tools, name)(**model_arguments(step))
        if name == "browser_snapshot":
            snapshot = value
    return snapshot


class HarnessConformanceTests(unittest.IsolatedAsyncioTestCase):
    async def test_shared_rejected_calls_fail_before_transport(self) -> None:
        broker = FakeBroker()
        tools = BrowserTools(broker, VECTOR["session_id"])
        for rejected in VECTOR["rejected_calls"]:
            with self.subTest(case=rejected["id"]):
                function = getattr(tools, rejected["browser_use_tool"])
                with self.assertRaises((TypeError, ValueError)):
                    await function(**rejected["browser_use_arguments"])
                self.assertEqual(broker.tasks, [], rejected["reason"])

    async def test_shared_vector_runs_in_browser_use_adapter(self) -> None:
        broker = FakeBroker()
        tools = BrowserTools(broker, VECTOR["session_id"])
        final_observation = json.loads(await run_steps(tools, VECTOR["steps"]))
        children = final_observation["tree"]["root"]["children"]
        self.assertEqual({
            "url": final_observation["url"],
            "button": next(item["name"] for item in children if item["role"] == "button"),
            "textbox": next(item["name"] for item in children if item["role"] == "textbox"),
        }, VECTOR["expected_final_observation"])
        self.assertEqual(children[0]["name"], VECTOR["expected_final"]["button"])
        self.assertEqual(children[1]["value"], VECTOR["expected_final"]["input"])
        self.assertTrue(broker.clicked)
        self.assertEqual(broker.value, VECTOR["expected_final"]["input"])
        self.assertEqual(broker.url, VECTOR["expected_final"]["url"])
        self.assertEqual(broker.trace, VECTOR["expected_trace"])
        self.assertEqual(broker.tasks, [step["task"] for step in VECTOR["steps"]])
        self.assertEqual([row["session_id"] for row in broker.trace], [VECTOR["session_id"]] * len(VECTOR["steps"]))
        self.assertEqual([row["permission_class"] for row in broker.trace], [step["permission_class"] for step in VECTOR["steps"]])
        self.assertEqual([row["effect_class"] for row in broker.trace], [step["effect_class"] for step in VECTOR["steps"]])
        self.assertEqual([row["effect_applied"] for row in broker.trace], [step["effect_class"] != "none" for step in VECTOR["steps"]])

    async def test_revocation_vector_step_is_denied_without_effect(self) -> None:
        broker = FakeBroker()
        broker.revoke_after_read = True
        tools = BrowserTools(broker, VECTOR["session_id"])
        with self.assertRaises(PermissionError):
            await run_steps(tools, VECTOR["steps"])
        self.assertEqual(broker.trace, VECTOR["expected_revocation"]["trace"])
        self.assertFalse(broker.trace[-1]["effect_applied"])

    async def test_shared_out_of_scope_navigation_is_owner_denied_before_effect(self) -> None:
        broker = FakeBroker()
        tools = BrowserTools(broker, VECTOR["session_id"])
        with self.assertRaises(PermissionError):
            await tools.browser_navigate(url=VECTOR["expected_scope_denial"]["url"])
        self.assertEqual(broker.trace, VECTOR["expected_scope_denial"]["trace"])
        self.assertFalse(broker.trace[-1]["effect_applied"])


if __name__ == "__main__":
    unittest.main()
