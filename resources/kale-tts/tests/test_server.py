import os
import json
import io
import sys
import tempfile
import threading
import unittest
import wave
from unittest.mock import patch

import anyio
import numpy as np
from fastapi import Request
from fastapi.testclient import TestClient

sys.path.insert(0, os.path.join(os.path.dirname(__file__), "..", "server"))
import server as sut  # noqa: E402


class FakeTTS:
    vocab = {" ": 1}

    def list_voices(self):
        return [{"id": "s057b", "name": "Kenzie"}]

    def voice(self, voice):
        if voice not in ("kenzie", "s057b"):
            raise ValueError("unknown voice")
        return {"accent": "en-gb"}, None, None

    def frontend(self, _text, accent):
        if accent != "en-gb":
            raise ValueError("unexpected accent")
        return [{"ipa": [2, 3]}, {"ipa": [4]}]

    def _ids(self, ipa, _accent):
        return ipa

    def speak_ids(self, ids, voice=None):
        samples = {2: 0.0, 3: 0.5, 4: -0.5}
        return np.array([samples[item] for item in ids], dtype=np.float32)


class ServerContractTests(unittest.TestCase):
    def setUp(self):
        self.client = self.enterContext(TestClient(sut.app))
        self.engine_patch = patch.object(sut, "engine", return_value=FakeTTS())
        self.engine_patch.start()

    def tearDown(self):
        self.engine_patch.stop()

    def test_voice_list_shape(self):
        with tempfile.TemporaryDirectory() as model:
            with open(os.path.join(model, "voices.json"), "w", encoding="utf-8") as target:
                json.dump({"voices": [{"id": "s057b", "name": "Kenzie", "accent": "en-us"}]}, target)
            with patch.object(sut, "MODEL_DIR", model):
                response = self.client.get("/v1/audio/voices")
        self.assertEqual(response.status_code, 200)
        self.assertEqual(response.json()["model"], "kale-tts-1-nano")
        self.assertEqual(response.json()["voices"][0]["id"], "s057b")

    def test_wav_and_pcm_responses(self):
        payload = {"model": "kale-tts-1-nano", "input": "hi", "voice": "kenzie"}
        wav = self.client.post("/v1/audio/speech", json=payload)
        pcm = self.client.post("/v1/audio/speech", json={**payload, "response_format": "pcm"})
        self.assertEqual(wav.status_code, 200)
        self.assertEqual(wav.headers["content-type"], "audio/wav")
        self.assertTrue(wav.content.startswith(b"RIFF"))
        with wave.open(io.BytesIO(wav.content), "rb") as audio:
            self.assertEqual((audio.getnchannels(), audio.getsampwidth(), audio.getframerate()), (1, 2, 24000))
            self.assertEqual(audio.readframes(3), np.array([0, 16383, -16383], dtype="<i2").tobytes())
        self.assertEqual(pcm.status_code, 200)
        self.assertEqual(pcm.headers["content-type"], "audio/pcm")
        self.assertEqual(pcm.headers["x-sample-rate"], "24000")
        self.assertEqual(pcm.content, np.array([0, 16383, -16383], dtype="<i2").tobytes())

    def test_chunk_conversion_clips_without_mutating_source(self):
        source = np.array([-2.0, 2.0], dtype=np.float32)
        output = io.BytesIO()
        sut._write_pcm_chunks(output, [source])
        self.assertEqual(output.getvalue(), np.array([-32767, 32767], dtype="<i2").tobytes())
        np.testing.assert_array_equal(source, [-2.0, 2.0])

    def test_synthesis_preserves_words_past_graph_limit(self):
        first, second = [3] * 510, [4] * 11
        tts = FakeTTS()
        with patch.object(tts, "frontend", return_value=[{"ipa": first + [1] + second}]) as front, \
                patch.object(tts, "speak_ids", wraps=tts.speak_ids) as graph, patch.object(sut, "engine", return_value=tts):
            response = self.client.post("/v1/audio/speech", json={"input": "one long sentence", "response_format": "pcm"})
        self.assertEqual(response.status_code, 200)
        self.assertEqual(len(response.content), 2 * (len(first) + len(second)))
        self.assertEqual([call.args[0] for call in graph.call_args_list], [first, second])
        front.assert_called_once_with("one long sentence", "en-gb")

    def test_synthesis_refuses_instead_of_cutting_an_unsplittable_span(self):
        tts = FakeTTS()
        with patch.object(tts, "frontend", return_value=[{"ipa": [3] * 511}]), \
                patch.object(tts, "speak_ids", wraps=tts.speak_ids) as graph, patch.object(sut, "engine", return_value=tts):
            response = self.client.post("/v1/audio/speech", json={"input": "one unbroken span"})
        self.assertEqual(response.status_code, 400)
        self.assertIn("without a word boundary", response.json()["detail"])
        graph.assert_not_called()

    def test_disconnect_stops_before_the_next_span_of_the_same_sentence(self):
        stopped = threading.Event()
        tts = FakeTTS()
        with patch.object(tts, "frontend", return_value=[{"ipa": [3] * 510 + [1] + [4] * 11}]), \
                patch.object(tts, "speak_ids", wraps=tts.speak_ids) as graph:
            stream = sut._stream_nano(tts, "one long sentence", "kenzie", stopped)
            self.assertEqual(len(next(stream)), 510)
            stopped.set()
            self.assertEqual(list(stream), [])
        self.assertEqual(graph.call_count, 1)

    def test_disconnect_discards_native_chunk_in_progress_and_does_not_request_another(self):
        stopped = threading.Event()

        def chunks():
            yield np.array([0.5], dtype=np.float32)
            stopped.set()
            yield np.array([-0.5], dtype=np.float32)
            self.fail("renderer started another sentence after disconnect")

        output = io.BytesIO()
        sut._write_pcm_chunks(output, chunks(), stopped)
        self.assertEqual(output.getvalue(), np.array([16383], dtype="<i2").tobytes())

    def test_invalid_request_is_rejected(self):
        for payload in (
            {"model": "wrong", "input": "hi"},
            {"model": "kale-tts-1-nano", "input": " "},
            {"model": "kale-tts-1-nano", "input": "hi", "response_format": "mp3"},
            {"model": "kale-tts-1-nano", "input": "x" * 5001},
        ):
            with self.subTest(payload=payload):
                self.assertGreaterEqual(self.client.post("/v1/audio/speech", json=payload).status_code, 400)

    def test_health_does_not_load_model(self):
        with tempfile.TemporaryDirectory() as model, tempfile.TemporaryDirectory() as frontend:
            for name in ("kale-tts-1-nano.onnx", "voices.json", "tokenizer.json"):
                with open(os.path.join(model, name), "wb"):
                    pass
            os.makedirs(os.path.join(frontend, "words"))
            for name in ("lexicon.tsv", "override.public.tsv", "terms.tsv", "g2p.bin"):
                with open(os.path.join(frontend, "words", name), "wb"):
                    pass
            bundle = os.path.join(frontend, "kale_frontend.js")
            with open(bundle, "wb"):
                pass
            with patch.object(sut, "MODEL_DIR", model), patch.object(sut, "MODEL_FILE", "kale-tts-1-nano.onnx"), \
                    patch.object(sut, "FRONTEND_DIR", frontend), patch.object(sut, "FRONTEND_BUNDLE", bundle), \
                    patch.object(sut, "_engine", None):
                response = self.client.get("/healthz")
            self.assertEqual(response.status_code, 200)
            self.assertEqual(response.json(), {"status": "ok", "model": "kale-tts-1-nano", "loaded": False, "ready": True})

    def test_health_reports_missing_artifacts_as_unavailable(self):
        with tempfile.TemporaryDirectory() as model, tempfile.TemporaryDirectory() as frontend, \
                patch.object(sut, "MODEL_DIR", model), patch.object(sut, "FRONTEND_DIR", frontend):
            response = self.client.get("/healthz")
        self.assertEqual(response.status_code, 503)
        self.assertEqual(response.json()["status"], "model_missing")
        self.assertFalse(response.json()["ready"])


class CancellationTests(unittest.TestCase):
    def test_disconnect_removes_waiter_without_opening_the_model(self):
        async def run():
            async with sut.lifespan(sut.app):
                occupied = anyio.Event()
                release = anyio.Event()

                async def hold_model():
                    async with sut.app.state.synthesis_lock:
                        occupied.set()
                        await release.wait()

                async def disconnect():
                    return {"type": "http.disconnect"}

                async with anyio.create_task_group() as tasks:
                    tasks.start_soon(hold_model)
                    await occupied.wait()
                    conn = Request({"type": "http", "app": sut.app}, disconnect)
                    with patch.object(sut, "engine") as engine, anyio.fail_after(1):
                        try:
                            result = await sut.speech(sut.SpeechRequest(input="queued speech"), conn)
                            self.assertEqual(result.status_code, 499)
                            engine.assert_not_called()
                        finally:
                            release.set()

        anyio.run(run)


if __name__ == "__main__":
    unittest.main()
