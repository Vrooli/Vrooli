"""Check worker diagnostics using in-memory ASGI requests and synthetic clips."""

import io
import json
import unittest
from contextlib import redirect_stderr, redirect_stdout
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch

import vad

try:
    import server
    from httpx import ASGITransport, AsyncClient
except ImportError:  # Native worker dependencies are optional on the host.
    server = None


PRIVATE = "/private-fixture/profile.json"


class DetectorDiagnosticsTest(unittest.TestCase):
    def test_managed_worker_does_not_log_profile_paths(self):
        manifest = Path(__file__).resolve().parents[1] / "resource.json"
        args = json.loads(manifest.read_text())["managed_service"]["arguments"]
        self.assertIn("--no-access-log", args)
        self.assertNotIn("--access-log", args)

    def test_fallback_warns_without_echoing_model_error(self):
        with (
            patch.object(vad, "SileroVAD", side_effect=OSError(PRIVATE)),
            redirect_stdout(io.StringIO()) as log,
        ):
            self.assertEqual(vad.build_vad("silero").name, "energy")
        self.assertIn("falling back to energy VAD", log.getvalue())
        self.assertNotIn(PRIVATE, log.getvalue())


@unittest.skipIf(server is None, "native worker dependencies unavailable")
class WorkerDiagnosticsTest(unittest.IsolatedAsyncioTestCase):
    async def asyncSetUp(self):
        self.log = self.enterContext(redirect_stdout(io.StringIO()))
        self.enterContext(redirect_stderr(self.log))
        self.profile = {
            "id": "fixture", "created_at": "2026-01-01",
            "clips": [{"embedding": [1.0], "label": "private-label", "clip_id": "private-clip"}],
        }
        self.load = self.enterContext(patch.object(server, "_load_profile", return_value=self.profile))
        self.enterContext(patch.object(server, "_save_profile"))
        self.enterContext(patch.object(server, "_get_vad", return_value=SimpleNamespace(name="fixture")))
        self.client = await self.enterAsyncContext(
            AsyncClient(transport=ASGITransport(app=server.app), base_url="http://test")
        )

    async def upload(self, endpoint):
        fields = {"profile_id": "fixture"}
        if endpoint.endswith("-batch"):
            fields = {"profile_ids": '["fixture","fixture"]'}
        return await self.client.post(
            "/v1/" + endpoint, data=fields, files={"audio": ("clip.wav", b"fixture", "audio/wav")}
        )

    async def test_comparison_details_reach_the_caller_only(self):
        with patch.object(server, "_voiced_embedding", return_value=([1.0], 4.0, 4.0)):
            result = (await self.upload("verify")).json()
            enrollment = (await self.upload("profiles")).json()
        self.assertTrue(result["matched"])
        self.assertEqual(result["profile_id"], "fixture")
        self.assertEqual(result["best_clip_label"], "private-label")
        self.assertEqual(result["best_clip_id"], "private-clip")
        self.assertEqual(enrollment["self_consistency_best_clip_label"], "private-label")
        self.assertEqual(enrollment["self_consistency_best_clip_id"], "private-clip")
        self.assertEqual(self.log.getvalue(), "")

    async def test_validation_identifies_the_field_without_its_value(self):
        for field, response in (
            ("audio", await self.client.post("/v1/verify", data={"profile_id": "fixture", "audio": PRIVATE})),
            ("prepare_extraction", await self.client.get("/v1/info", params={"prepare_extraction": PRIVATE})),
        ):
            self.assertEqual(response.status_code, 422)
            detail = response.json()["detail"][0]
            self.assertEqual(detail["loc"][-1], field)
            self.assertTrue(detail["type"])
            self.assertNotIn(PRIVATE, response.text)

    async def test_short_enrollment_retains_recoverable_duration_error(self):
        with patch.object(server, "_voiced_embedding", return_value=(None, 1.0, 0.25)):
            response = await self.upload("profiles")
        self.assertEqual(response.status_code, 422)
        body = response.json()
        self.assertEqual(body["error"], "insufficient voiced audio")
        self.assertEqual(body["voiced_seconds"], 0.25)
        self.assertEqual(body["min_voiced_seconds"], server.MIN_ENROLL_VOICED_SECONDS)

    async def test_model_mismatch_keeps_the_enrollment_reason(self):
        self.profile["model_name"] = "older-model"
        with patch.object(server, "_voiced_embedding", return_value=([1.0], 4.0, 4.0)):
            response = await self.upload("profiles")
        self.assertEqual(response.status_code, 409)
        self.assertEqual(response.json(), {
            "error": "profile model mismatch",
            "profile_model": "older-model",
            "server_model": server.MODEL_NAME,
        })

    async def test_decode_failures_keep_the_status_and_omit_backend_details(self):
        with patch.object(server, "_decode_to_waveform", side_effect=RuntimeError(PRIVATE)):
            for endpoint in ("profiles", "verify", "verify-batch", "extract", "extract-batch"):
                with self.subTest(endpoint=endpoint):
                    response = await self.upload(endpoint)
                    self.assertEqual(response.status_code, 500 if endpoint == "extract-batch" else 400)
                    reason = "extraction failed" if endpoint.startswith("extract") else "failed to embed audio"
                    self.assertEqual(response.json(), {"error": reason})
        self.assertNotIn(PRIVATE, self.log.getvalue())

    async def test_profile_failures_do_not_disclose_paths(self):
        url = "/v1/profiles/fixture"
        with patch.object(server, "_profile_path") as path:
            path.return_value.unlink.side_effect = PermissionError(PRIVATE)
            for endpoint in (url, url + "/clips/private-clip"):
                response = await self.client.delete(endpoint)
                self.assertEqual(response.status_code, 500)
                self.assertEqual(response.json(), {"error": "failed to delete profile"})
        self.load.side_effect = PermissionError(PRIVATE)
        response = await self.client.get(url)
        self.assertEqual(response.status_code, 500)
        self.assertNotIn(PRIVATE, response.text + self.log.getvalue())

    async def test_warmup_reports_failure_without_publishing_raw_exceptions(self):
        with (
            patch.object(server, "_classifier", None),
            patch.object(server, "_model_warm_error", None),
            patch.object(server, "_load_model", side_effect=RuntimeError(PRIVATE)),
        ):
            server._warm_models()
            response = await self.client.get("/ready")
        self.assertEqual(response.status_code, 503)
        self.assertTrue(response.json()["model_error"])
        self.assertIn("model warmup failed", self.log.getvalue())
        self.assertNotIn(PRIVATE, response.text + self.log.getvalue())
