"""Agent Manager task binding tests; no Browser Use install or service needed."""

from __future__ import annotations

import asyncio
import json
from io import BytesIO
from urllib.error import HTTPError
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from threading import Thread
import unittest
from unittest.mock import patch

from . import browser_use_adapter
from .browser_use_adapter import AgentManagerTaskTransport, BrowserTools


class _Response:
    def __init__(self, body: bytes):
        self.body = body

    def __enter__(self):
        return self

    def __exit__(self, *_args):
        return None

    def read(self, size: int = -1) -> bytes:
        result, self.body = self.body[:size], self.body[size:]
        return result


class AgentManagerTaskTransportTests(unittest.TestCase):
    def setUp(self):
        self.env = {
            "DEVICE_CONTROL_API_BASE_URL": "http://device-control.test",
            "VROOLI_AGENT_IDENTITY_TOKEN": "identity-secret",
            "VROOLI_BROWSER_GRANT_RECEIPT": "grant-secret",
        }

    def test_binds_session_and_keeps_credentials_out_of_body(self):
        transport = AgentManagerTaskTransport("session/one", environment=self.env)
        captured = {}

        def fake_urlopen(request, timeout):
            captured["url"] = request.full_url
            captured["headers"] = request.headers
            captured["body"] = request.data
            captured["timeout"] = timeout
            return _Response(b'{"accepted":true}')

        with patch.object(browser_use_adapter, "_open_task_request", side_effect=fake_urlopen):
            result = asyncio.run(transport.run_task("session/one", {"operation": "read"}))
        self.assertEqual(result, {"accepted": True})
        self.assertEqual(captured["url"], "http://device-control.test/api/v1/browser/sessions/session%2Fone/task")
        self.assertEqual(captured["headers"]["X-agent-identity-token"], "identity-secret")
        self.assertEqual(captured["headers"]["X-vrooli-browser-grant-receipt"], "grant-secret")
        self.assertEqual(json.loads(captured["body"]), {"operation": "read"})
        self.assertNotIn(b"identity-secret", captured["body"])
        self.assertNotIn(b"grant-secret", captured["body"])

    def test_receipt_operation_uses_same_authenticated_session_task_contract(self):
        transport = AgentManagerTaskTransport("session-1", environment=self.env)
        captured = {}

        def fake_urlopen(request, timeout):
            captured["url"] = request.full_url
            captured["headers"] = request.headers
            captured["body"] = request.data
            return _Response(b'{"settlement_status":"settled","receipt":{"reservation_id":"hold-1","status":"settled"}}')

        with patch.object(browser_use_adapter, "_open_task_request", side_effect=fake_urlopen):
            result = asyncio.run(transport.run_task("session-1", {"operation": "receipt"}))
        self.assertEqual(result["settlement_status"], "settled")
        self.assertEqual(result["receipt"]["reservation_id"], "hold-1")
        self.assertEqual(captured["url"], "http://device-control.test/api/v1/browser/sessions/session-1/task")
        self.assertEqual(captured["headers"]["X-agent-identity-token"], "identity-secret")
        self.assertEqual(captured["headers"]["X-vrooli-browser-grant-receipt"], "grant-secret")
        self.assertEqual(json.loads(captured["body"]), {"operation": "receipt"})
        self.assertNotIn(b"identity-secret", captured["body"])
        self.assertNotIn(b"grant-secret", captured["body"])

    def test_trace_draft_uses_existing_session_route_without_project_authority(self):
        transport = AgentManagerTaskTransport("session-1", environment=self.env)
        captured = {}
        request_body = {
            "name": "Checkout preview",
            "description": "Unsaved draft",
            "assertions": [{"type": "ACTION_TYPE_ASSERT", "assert": {"selector": "#done", "mode": "ASSERTION_MODE_VISIBLE"}}],
        }

        def fake_urlopen(request, timeout):
            captured["url"] = request.full_url
            captured["headers"] = request.headers
            captured["body"] = request.data
            captured["timeout"] = timeout
            return _Response(b'{"session_id":"session-1","draft_digest":"sha256:preview","workflow_id":""}')

        with patch.object(browser_use_adapter, "_open_task_request", side_effect=fake_urlopen):
            result = asyncio.run(transport.draft_trace("session-1", request_body))
        self.assertEqual(result["draft_digest"], "sha256:preview")
        self.assertEqual(captured["url"], "http://device-control.test/api/v1/browser/sessions/session-1/trace/draft")
        self.assertEqual(captured["headers"]["X-agent-identity-token"], "identity-secret")
        self.assertEqual(captured["headers"]["X-vrooli-browser-grant-receipt"], "grant-secret")
        self.assertEqual(json.loads(captured["body"]), request_body)
        self.assertNotIn("project_id", json.loads(captured["body"]))
        self.assertNotIn(b"identity-secret", captured["body"])
        self.assertNotIn(b"grant-secret", captured["body"])

    def test_trace_draft_rejects_other_sessions_and_project_fields_before_transport(self):
        transport = AgentManagerTaskTransport("session-1", environment=self.env)
        request = {"name": "Preview", "assertions": [{"type": "ACTION_TYPE_ASSERT"}]}
        with patch.object(browser_use_adapter, "_open_task_request") as send:
            with self.assertRaises(PermissionError):
                asyncio.run(transport.draft_trace("session-2", request))
            with self.assertRaises(ValueError):
                asyncio.run(transport.draft_trace("session-1", {**request, "project_id": "forged"}))
        send.assert_not_called()

    def test_requires_authority_and_fixed_session(self):
        with self.assertRaises(ValueError):
            AgentManagerTaskTransport("s", environment={"DEVICE_CONTROL_API_BASE_URL": "http://device-control.test"})
        transport = AgentManagerTaskTransport("session-1", environment=self.env)
        with self.assertRaises(PermissionError):
            asyncio.run(transport.run_task("session-2", {"operation": "read"}))

    def test_model_receives_only_an_acknowledgement_for_delivered_input(self):
        transport = AgentManagerTaskTransport("session-1", environment=self.env)
        tools = BrowserTools(transport, "session-1")
        response = _Response(b'{"session_id":"session-1","outcome":{"success":true,"value":"private field","message":"internal details"}}')
        with patch.object(browser_use_adapter, "_open_task_request", return_value=response):
            result = asyncio.run(tools.browser_type("e24", "private field"))
        self.assertEqual(json.loads(result), {"accepted": True})

    def test_requires_a_confirmed_action_on_the_bound_session(self):
        transport = AgentManagerTaskTransport("session-1", environment=self.env)
        for response in (
            {"session_id": "session-1", "outcome": {"success": False}},
            {"session_id": "other", "outcome": {"success": True}},
            {"session_id": "session-1", "outcome": {}},
            {},
        ):
            with self.subTest(response=response), patch.object(
                browser_use_adapter, "_open_task_request", return_value=_Response(json.dumps(response).encode())
            ), self.assertRaisesRegex(RuntimeError, "could not confirm"):
                asyncio.run(transport.run_task("session-1", {"operation": "click", "ref": "e24"}))

    def test_rejects_unsupported_or_forged_task_before_authenticated_transport(self):
        transport = AgentManagerTaskTransport("session-1", environment=self.env)
        with patch.object(browser_use_adapter, "_open_task_request") as request:
            for task in (
                {"operation": "evaluate", "code": "document.cookie"},
                {"operation": "click", "ref": "e123", "grant_receipt": "forged"},
                {"operation": "click", "ref": "#continue"},
                {"operation": "fill", "ref": "e123"},
                {"operation": "navigate", "url": " "},
                {"operation": "navigate", "url": "javascript:alert(1)"},
                {"operation": "navigate", "url": "https://user:password@example.test"},
                {"operation": "navigate", "url": "https://example.test:invalid"},
            ):
                with self.subTest(task=task), self.assertRaises(ValueError):
                    asyncio.run(transport.run_task("session-1", task))
        request.assert_not_called()

    def test_rejects_non_origin_base_url(self):
        for base in ("http://user:pass@device-control.test", "http://device-control.test/path", "http://device-control.test/?token=x"):
            env = dict(self.env, DEVICE_CONTROL_API_BASE_URL=base)
            with self.subTest(base=base), self.assertRaises(ValueError):
                AgentManagerTaskTransport("s", environment=env)

    def test_rejects_ambiguous_authority_and_traversal(self):
        for base in ("https://device-control.test:invalid", "https://@device-control.test", "https://device-control.test:0", "https://bad url"):
            with self.subTest(base=base), self.assertRaises(ValueError):
                AgentManagerTaskTransport("s", environment=dict(self.env, DEVICE_CONTROL_API_BASE_URL=base))
        for session_id in (".", ".."):
            with self.assertRaises(ValueError):
                AgentManagerTaskTransport(session_id, environment=self.env)

    def test_response_and_request_are_bounded(self):
        transport = AgentManagerTaskTransport("session-1", environment=self.env)
        with patch.object(browser_use_adapter, "_open_task_request") as send:
            with self.assertRaises(ValueError):
                asyncio.run(transport.run_task("session-1", {"operation": "fill", "ref": "e1", "value": "x" * (1 << 20)}))
            send.assert_not_called()
            for data in (b"unexpected", b"null", b" " * (2 << 20) + b"{}"):
                with self.assertRaises(RuntimeError):
                    send.return_value = _Response(data)
                    asyncio.run(transport.run_task("session-1", {"operation": "read"}))

    def test_driver_failure_is_not_permission_or_success(self):
        transport = AgentManagerTaskTransport("session-1", environment=self.env)
        for status, failure in ((403, PermissionError), (422, RuntimeError), (502, RuntimeError)):
            body = BytesIO(b'{"error":{"code":"private-marker"}}')
            denied = HTTPError("https://example.test", status, "rejected", {}, body)
            with patch.object(browser_use_adapter, "_open_task_request", side_effect=denied):
                with self.assertRaises(failure) as raised:
                    asyncio.run(transport.run_task("session-1", {"operation": "read"}))
                self.assertNotIn("private-marker", str(raised.exception))
                self.assertTrue(body.closed)

    def test_redirect_is_rejected_without_forwarding_run_credentials(self):
        forwarded = []

        class DestinationHandler(BaseHTTPRequestHandler):
            def do_POST(self):
                forwarded.append(dict(self.headers.items()))
                self.send_response(200)
                self.end_headers()

            def log_message(self, *_args):
                return

        destination = ThreadingHTTPServer(("127.0.0.1", 0), DestinationHandler)
        destination_thread = Thread(target=destination.serve_forever, daemon=True)
        destination_thread.start()

        class RedirectHandler(BaseHTTPRequestHandler):
            def do_POST(self):
                self.send_response(307)
                self.send_header("Location", f"http://127.0.0.1:{destination.server_port}/collect")
                self.end_headers()

            def log_message(self, *_args):
                return

        redirector = ThreadingHTTPServer(("127.0.0.1", 0), RedirectHandler)
        redirect_thread = Thread(target=redirector.serve_forever, daemon=True)
        redirect_thread.start()
        env = dict(self.env, DEVICE_CONTROL_API_BASE_URL=f"http://127.0.0.1:{redirector.server_port}")
        transport = AgentManagerTaskTransport("session-1", environment=env)
        try:
            with self.assertRaises(PermissionError):
                asyncio.run(transport.run_task("session-1", {"operation": "read"}))
            self.assertEqual(forwarded, [])
        finally:
            redirector.shutdown()
            redirector.server_close()
            destination.shutdown()
            destination.server_close()
            redirect_thread.join(timeout=1)
            destination_thread.join(timeout=1)


if __name__ == "__main__":
    unittest.main()
