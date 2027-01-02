import json
import sys
import unittest
from pathlib import Path
from unittest.mock import patch

import numpy as np
from fastapi.testclient import TestClient

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "server"))
import server


class FakeOnnxSession:
    def __init__(self):
        self.calls = []

    def run(self, _outputs, inputs):
        self.calls.append(inputs)
        state = inputs["state"]
        return [np.asarray([[0.625]], dtype=np.float32), state + 1]


class SileroSessionTests(unittest.TestCase):
    def setUp(self):
        self.model = FakeOnnxSession()
        self.vad = server.SileroSession(self.model)

    def test_partial_audio_is_buffered_until_a_complete_frame(self):
        first = self.vad.score_message(0, bytes(400))
        self.assertEqual(first["scores"], [])
        self.assertEqual(first["pending_samples"], 200)

        second = self.vad.score_message(1, bytes(624))
        self.assertEqual(len(second["scores"]), 1)
        self.assertEqual(second["scores"][0]["start_sample"], 0)
        self.assertEqual(second["scores"][0]["end_sample"], 512)
        self.assertAlmostEqual(second["scores"][0]["probability"], 0.625)
        self.assertEqual(second["pending_samples"], 0)
        self.assertEqual(self.model.calls[0]["input"].shape, (1, 576))

    def test_reset_clears_partial_frame_and_recurrent_state_without_rewinding(self):
        self.vad.score_message(0, bytes(400))
        discarded = self.vad.reset()
        self.assertEqual(discarded, 200)
        self.assertEqual(self.vad.sample_cursor, 200)
        self.assertEqual(self.vad.processed_samples, 200)
        self.assertFalse(np.any(self.vad.context))
        self.assertFalse(np.any(self.vad.state))

        result = self.vad.score_message(1, bytes(1024))
        self.assertEqual(result["scores"][0]["start_sample"], 200)
        self.assertEqual(result["scores"][0]["end_sample"], 712)

    def test_sequence_and_packet_bounds_are_enforced(self):
        with self.assertRaisesRegex(ValueError, "sequence"):
            self.vad.score_message(1, bytes(1024))
        with self.assertRaisesRegex(ValueError, "audio message"):
            self.vad.score_message(0, bytes(server.MAX_AUDIO_BYTES_PER_MESSAGE + 2))

    def test_invalid_model_output_is_rejected(self):
        self.model.run = lambda *_: [np.asarray([[1.2]], dtype=np.float32), self.vad.state]
        with self.assertRaises(server.ModelUnavailable):
            self.vad.score_message(0, bytes(1024))


class StreamingProtocolTests(unittest.TestCase):
    def setUp(self):
        server.runtime.session = FakeOnnxSession()
        server.runtime.error = ""
        server.runtime.websocket_backend = "wsproto"
        server.runtime.active_sessions = 0
        self.client = TestClient(server.app)

    def tearDown(self):
        self.client.close()

    def test_backend_detection_skips_import_failures(self):
        def import_backend(module):
            if module == "websockets":
                raise ImportError("broken optional backend")
            return object()

        with patch.object(server.importlib, "import_module", side_effect=import_backend):
            self.assertEqual(server.detect_websocket_backend(), "wsproto")

    def test_readiness_requires_a_websocket_backend(self):
        server.runtime.websocket_backend = ""
        response = self.client.get("/ready")
        self.assertEqual(response.status_code, 503)
        self.assertFalse(response.json()["ready"])
        self.assertFalse(response.json()["websocket_ready"])
        self.assertIn("no Uvicorn WebSocket backend", response.json()["error"])

    def test_readiness_reports_the_active_websocket_backend(self):
        response = self.client.get("/ready")
        self.assertEqual(response.status_code, 200)
        self.assertTrue(response.json()["websocket_ready"])
        self.assertEqual(response.json()["websocket_backend"], "wsproto")

    def test_stream_start_score_reset_close_and_release(self):
        with self.client.websocket_connect("/v1/stream") as socket:
            socket.send_text(json.dumps({
                "type": "start",
                "protocol_version": 1,
                "sample_rate": 16000,
                "format": "pcm_s16le",
            }))
            ready = socket.receive_json()
            self.assertEqual(ready["type"], "ready")
            self.assertEqual(ready["model_revision"], server.MODEL_REVISION)

            socket.send_bytes((0).to_bytes(4, "big") + bytes(1024))
            scores = socket.receive_json()
            self.assertEqual(scores["type"], "scores")
            self.assertEqual(len(scores["scores"]), 1)
            self.assertEqual(scores["scores"][0]["end_sample"], 512)

            socket.send_text('{"type":"reset"}')
            self.assertEqual(socket.receive_json()["type"], "reset")
            socket.send_text('{"type":"close"}')
            self.assertEqual(socket.receive_json()["type"], "closed")
        self.assertEqual(server.runtime.active_sessions, 0)

    def test_bad_start_closes_the_session_and_releases_slot(self):
        with self.client.websocket_connect("/v1/stream") as socket:
            socket.send_text('{"type":"start","protocol_version":1,"sample_rate":8000,"format":"pcm_s16le"}')
            self.assertEqual(socket.receive_json()["type"], "error")
        self.assertEqual(server.runtime.active_sessions, 0)


if __name__ == "__main__":
    unittest.main()
