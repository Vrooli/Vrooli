"""Browser Use draft-tool binding contract; no optional Browser Use package/provider needed."""

from __future__ import annotations

import unittest
from typing import Any

from .browser_use_adapter import BrowserTools, _validate_broker_task


class _Transport:
    def __init__(self):
        self.drafts: list[tuple[str, dict[str, Any]]] = []
        self.tasks: list[tuple[str, dict[str, Any]]] = []

    async def run_task(self, session_id: str, task: dict[str, Any]) -> Any:
        self.tasks.append((session_id, task))
        return {"accepted": True}

    async def draft_trace(self, session_id: str, request: dict[str, Any]) -> Any:
        self.drafts.append((session_id, request))
        return {"draft_digest": "sha256:preview", "workflow_id": ""}


class BrowserUseDraftAdapterTests(unittest.IsolatedAsyncioTestCase):
    async def test_draft_tool_uses_borrowed_session_without_persistence_fields(self) -> None:
        transport = _Transport()
        tools = BrowserTools(transport, "session-1")
        await tools.browser_draft_trace(
            "Checkout preview",
            [{"type": "ACTION_TYPE_ASSERT", "assert": {"selector": "#done", "mode": "ASSERTION_MODE_VISIBLE"}}],
            "Unsaved draft",
        )
        self.assertEqual(transport.drafts, [("session-1", {
            "name": "Checkout preview",
            "assertions": [{"type": "ACTION_TYPE_ASSERT", "assert": {"selector": "#done", "mode": "ASSERTION_MODE_VISIBLE"}}],
            "description": "Unsaved draft",
        })])
        self.assertNotIn("project_id", transport.drafts[0][1])

    async def test_bounded_keyboard_tool_uses_typed_broker_action(self) -> None:
        transport = _Transport()
        tools = BrowserTools(transport, "session-1")
        await tools.browser_press_key("Control+Enter")
        with self.assertRaises(ValueError):
            await tools.browser_press_key("Alt+F4")
        _validate_broker_task({"operation": "keyboard", "key": "Enter", "modifiers": ["ctrl"]})
        with self.assertRaises(ValueError):
            _validate_broker_task({"operation": "keyboard", "key": "F4", "modifiers": ["alt"]})

        self.assertEqual(transport.tasks, [("session-1", {
            "operation": "keyboard", "key": "Enter", "modifiers": ["ctrl"],
        })])


if __name__ == "__main__":
    unittest.main()
