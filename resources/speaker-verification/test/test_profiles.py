"""Unit tests for max-over-clips scoring + self-consistency.

These exercise ``server._best_match`` and ``server._self_consistency``, which
use torch, so the whole module is skipped when torch is unavailable. It runs
inside the resource image:

    python -m unittest test_profiles
"""

from __future__ import annotations

import asyncio
import base64
import io
import json
import threading
import unittest
import wave
from types import SimpleNamespace
from unittest.mock import patch

try:  # importing server pulls torch + constructs the VAD; container-only.
    import server

    _HAVE = True
except Exception:  # noqa: BLE001
    _HAVE = False


def _unit(*components: float):
    """A simple (unnormalized) embedding; cosine handles normalization."""
    return list(components)


@unittest.skipUnless(_HAVE, "torch/server unavailable on host")
class InferenceAdmissionTest(unittest.IsolatedAsyncioTestCase):
    @staticmethod
    def request(disconnected=False):
        async def receive():
            if disconnected:
                return {"type": "http.disconnect"}
            await asyncio.Future()

        return server.Request({"type": "http"}, receive)

    @staticmethod
    def upload():
        return server.UploadFile(io.BytesIO(b"fixture upload"))

    async def wait_for(self, predicate):
        async def wait():
            while not predicate():
                await asyncio.sleep(0.001)

        await asyncio.wait_for(wait(), timeout=2)

    def test_info_reports_effective_silero_threshold_and_extraction_limits(self):
        with patch.object(
            server,
            "_get_vad",
            return_value=SimpleNamespace(name="silero", threshold=0.20),
        ):
            payload = server.info(server.BackgroundTasks())
        self.assertEqual(payload["vad"], "silero")
        self.assertEqual(payload["vad_threshold"], 0.20)
        self.assertIs(payload["stream_extraction_batch"], True)
        self.assertIs(type(payload["extraction_batch_max_total_samples"]), int)
        self.assertEqual(payload["extraction_batch_max_total_samples"], 1_440_000)

    async def test_only_requested_idle_cuda_prepares_separation_after_response(self):
        queue = server._InferenceQueue(1)
        with (
            patch.object(server, "_get_vad", return_value=SimpleNamespace(name="silero")),
            patch.object(server, "_separator", None),
            patch.object(server, "_extraction_queue", queue),
            patch.object(server, "_load_separator") as load,
            patch.object(server, "DEVICE", "cuda"),
        ):
            async def request(prepare):
                tasks = server.BackgroundTasks()
                server.info(tasks, prepare_extraction=prepare)
                load.assert_not_called()
                await tasks()

            await request(False)
            with patch.object(server, "DEVICE", "cpu"):
                await request(True)
            with patch.object(server, "_separator", object()):
                await request(True)
            # An in-progress verification owns the only accelerator slot.
            async with queue.worker:
                await asyncio.wait_for(asyncio.create_task(request(True)), timeout=1)
            load.assert_not_called()
            await request(True)
            load.assert_called_once_with()
            self.assertEqual(queue.worker.borrowed_tokens, 0)

    async def test_preparation_failure_keeps_inference_available(self):
        queue = server._InferenceQueue(1)
        with (
            patch.object(server, "_extraction_queue", queue),
            patch.object(server, "_separator", None),
            patch.object(server, "_load_separator", side_effect=RuntimeError("load failed")),
        ):
            await server._prepare_separator()
            self.assertIsNone(server._separator)
            self.assertEqual(await queue.run(self.request(), lambda: "ready"), "ready")

    async def extract_wav(self, ids, frames, rate=16_000):
        from httpx import ASGITransport, AsyncClient

        audio = io.BytesIO()
        with wave.open(audio, "wb") as wav:
            wav.setparams((2, 2, rate, 0, "NONE", ""))
            wav.writeframes(bytes(frames * 2 * 2))
        async with AsyncClient(transport=ASGITransport(app=server.app), base_url="http://test") as client:
            return await client.post("/v1/extract-batch", data={"profile_ids": json.dumps(ids)},
                                     files={"audio": ("test.wav", audio.getvalue(), "audio/wav")})

    async def test_full_extraction_response_fits_json_client_after_resampling(self):
        # 32 slots x 45,000 canonical samples = the exact limit. Use 250-byte
        # profile IDs with JSON control escapes to exercise metadata overhead.
        ids = ["\x01" * 247 + f"{i:03}" for i in range(32)]
        with (
            patch.object(server, "_load_profile", return_value={"clips": [{"embedding": [1.]}]}),
            patch.object(server, "_load_separator") as separator,
            patch.object(server, "_embed_waveform", return_value=[1.]) as embed,
        ):
            split = separator.return_value.separate_batch
            split.side_effect = lambda mix: server.torch.ones_like(mix).unsqueeze(-1)
            response = await self.extract_wav(ids, frames=22_500, rate=8_000)
        self.assertEqual(response.status_code, 200)
        split.assert_called_once()
        embed.assert_called_once()
        self.assertEqual(embed.call_args.args[0].shape, (1, 45_000))
        self.assertLess(len(response.content), 4 * 1024 * 1024)
        rows = response.json()["results"]
        self.assertEqual([row["profile_id"] for row in rows], ids)
        self.assertTrue(all(row["matched"] and len(base64.b64decode(row["audio"])) == 90_000
                            for row in rows))

    async def test_extraction_budget_counts_missing_and_duplicate_slots_before_inference(self):
        ids = ["gone", "a", "a", ""] * 8
        profiles = {"a": {"clips": [{"embedding": [1.]}]}}
        with (
            patch.object(server, "_load_profile", side_effect=profiles.get),
            patch.object(server, "_separated_sources") as split,
        ):
            response = await self.extract_wav(ids, frames=45_001)
        self.assertEqual(response.status_code, 400)
        self.assertIn("sample limit", response.json()["error"])
        split.assert_not_called()

    async def test_two_second_stream_keeps_existing_wire_format_at_max_profile_count(self):
        ids = ["a", "gone", "other", "empty"] * 8
        profiles = {"a": {"clips": [{"embedding": [1., 0.]}]},
                    "other": {"clips": [{"embedding": [0., 1.]}]},
                    "empty": {"clips": []}}
        with (
            patch.object(server, "_load_profile", side_effect=profiles.get) as load,
            patch.object(server, "_decode_to_waveform", return_value=(server.torch.zeros(1, 32_000), 2.)),
            patch.object(server, "_separated_sources", return_value=[(b"pcm", [1., 0.])]) as split,
        ):
            response = await server.extract_batch(self.request(), json.dumps(ids), self.upload())
        self.assertEqual(load.call_count, 4)
        split.assert_called_once()
        self.assertEqual(response, {"results": [
            {"profile_id": "a", "matched": True, "audio": "cGNt"},
            None,
            {"profile_id": "other", "matched": False, "audio": ""},
            None,
        ] * 8})

    async def test_shared_queue_limit_and_abandoned_waiters_keep_single_worker(self):
        queue = server._InferenceQueue(5)
        entered = threading.Event()
        release = threading.Event()
        observed = []

        def infer(value):
            observed.append(value)
            if value == "active":
                entered.set()
                if not release.wait(5):
                    raise TimeoutError("test did not release active inference")
            return value

        tasks = []
        clips = [{"embedding": [1.0]}]
        profiles = {"deleted": {"clips": clips}, "emptied": {"clips": clips}}
        with (
            patch.object(server, "_embedding_queue", queue),
            patch.object(server, "_extraction_queue", queue),
            patch.object(server, "_load_profile", side_effect=profiles.get),
            patch.object(server, "_voiced_embedding") as embed,
            patch.object(server, "_decode_to_waveform") as decode,
        ):
            try:
                tasks.append(asyncio.create_task(queue.run(self.request(), infer, "active")))
                await self.wait_for(entered.is_set)
                tasks.append(asyncio.create_task(queue.run(self.request(disconnected=True), infer, "gone")))
                tasks.append(asyncio.create_task(server.verify(self.request(), "deleted", "0.5", self.upload())))
                tasks.append(asyncio.create_task(server.extract(self.request(), "emptied", audio=self.upload())))
                tasks.append(asyncio.create_task(queue.run(self.request(), infer, "next")))
                await self.wait_for(lambda: queue.requests.borrowed_tokens == 5)
                with self.assertRaises(server.HTTPException) as refused:
                    await queue.run(self.request(), infer, "above limit")
                self.assertEqual(refused.exception.status_code, 503)
                self.assertEqual(observed, ["active"])
                del profiles["deleted"]
                profiles["emptied"] = {"clips": []}
            finally:
                release.set()
                results = await asyncio.gather(*tasks, return_exceptions=True)
            embed.assert_not_called()
            decode.assert_not_called()

        self.assertEqual(results[0], "active")
        self.assertIsInstance(results[1], server.HTTPException)
        self.assertEqual(results[1].status_code, 499)
        self.assertEqual(results[2].status_code, 404)
        self.assertEqual(results[3].status_code, 409)
        self.assertEqual(results[4], "next")
        self.assertEqual(observed, ["active", "next"])
        self.assertEqual(queue.requests.borrowed_tokens, 0)
        self.assertEqual(queue.worker.borrowed_tokens, 0)

    async def test_extraction_disconnect_ends_work_without_reusing_active_model(self):
        for batch in (False, True):
            with self.subTest(batch=batch):
                await self.extraction_interruption(batch, disconnect=True)

    async def test_cancelled_extraction_keeps_admission_until_torch_stops(self):
        await self.extraction_interruption(batch=False, disconnect=False)

    async def extraction_interruption(self, batch, disconnect):
        queue = server._InferenceQueue(2)
        left, observed = asyncio.Event(), asyncio.Event()
        entered, release = threading.Event(), threading.Event()
        calls = []

        async def receive():
            await left.wait()
            observed.set()
            return {"type": "http.disconnect"}

        # A single in-flight kernel cannot be interrupted. The following
        # attention layer and both source embeddings must be skipped.
        torch = server.torch
        attention = torch.nn.MultiheadAttention(2, 1, batch_first=True)

        def separate(mix):
            calls.append("start")
            if not entered.is_set():
                entered.set()
                if not release.wait(5):
                    raise TimeoutError("test did not release first stage")
            x = torch.ones((1, 1, 2))
            attention(x, x, x)
            calls.append("complete")
            return torch.stack([mix, mix], dim=-1)

        model = SimpleNamespace(mods=SimpleNamespace(masknet=attention), separate_batch=separate)
        package = SimpleNamespace(SepformerSeparation=SimpleNamespace(from_hparams=lambda **_: model))

        async def send(request):
            if batch:
                return await server.extract_batch(request, '["profile","other"]', self.upload())
            return await server.extract(request, "profile", audio=self.upload())

        with (
            patch.dict("sys.modules", {"speechbrain.inference.separation": package}),
            patch.object(server, "_extraction_queue", queue),
            patch.object(server, "_separator", None),
            patch.object(server, "EXTRACTION_SAMPLE_RATE", server.SAMPLE_RATE),
            patch.object(server, "_load_profile", return_value={"clips": [{"embedding": [1.]}]}),
            patch.object(server, "_decode_to_waveform", return_value=(torch.ones(1, 16000), 1.0)),
            patch.object(server, "_embed_waveform", return_value=[1.]) as embed,
        ):
            running = asyncio.create_task(send(server.Request({"type": "http"}, receive)))
            pending = None
            try:
                await self.wait_for(entered.is_set)
                if disconnect:
                    left.set()
                    await self.wait_for(observed.is_set)
                else:
                    running.cancel()
                pending = asyncio.create_task(send(self.request()))
                await self.wait_for(lambda: queue.requests.borrowed_tokens == 2)
                self.assertEqual(calls, ["start"])
            finally:
                release.set()
                first, *rest = await asyncio.gather(
                    running, *([pending] if pending else []), return_exceptions=True
                )
            if disconnect:
                self.assertEqual(first.status_code, 499)
            else:
                self.assertIsInstance(first, asyncio.CancelledError)
            if batch:
                self.assertEqual([r["matched"] for r in rest[0]["results"]], [True, True])
            else:
                self.assertEqual(rest[0].status_code, 200)
            self.assertEqual(calls, ["start", "start", "complete"])
            self.assertEqual(embed.call_count, 2)
            self.assertEqual(queue.requests.borrowed_tokens, 0)
            self.assertEqual(queue.worker.borrowed_tokens, 0)

    async def test_cpu_verification_has_room_during_extract_overload(self):
        if server.DEVICE != "cpu":
            self.skipTest("CPU overlap gate")
        embedding = server._embedding_queue
        extraction = server._extraction_queue
        entered = threading.Event()
        release = threading.Event()

        def separate(_raw, _profile):
            entered.set()
            if not release.wait(5):
                raise TimeoutError("test did not release extraction")
            return b"test pcm", 1.0, 4.0

        profile = {"clips": [{"embedding": [1.0]}]}
        tasks = []
        with (
            patch.object(server, "_load_profile", return_value=profile),
            patch.object(server, "_extract_audio", side_effect=separate),
            patch.object(server, "_voiced_embedding", return_value=([1.0], 4.0, 4.0)),
            patch.object(server, "_get_vad", return_value=SimpleNamespace(name="fixture")),
        ):
            try:
                for _ in range(extraction.requests.total_tokens):
                    tasks.append(asyncio.create_task(server.extract(self.request(), "target", audio=self.upload())))
                await self.wait_for(
                    lambda: entered.is_set() and extraction.requests.borrowed_tokens == extraction.requests.total_tokens
                )
                refused = await server.extract(self.request(), "target", audio=self.upload())
                self.assertEqual(refused.status_code, 503)
                verified = await asyncio.wait_for(
                    server.verify(self.request(), "target", "0.5", self.upload()), timeout=2
                )
                self.assertEqual(verified.status_code, 200)
                self.assertIn(b'"matched":true', verified.body)
            finally:
                release.set()
                completed = await asyncio.gather(*tasks)

        self.assertTrue(all(response.status_code == 200 for response in completed))
        self.assertEqual(extraction.requests.total_tokens + embedding.requests.total_tokens, 8)
        self.assertEqual(extraction.requests.borrowed_tokens, 0)
        self.assertEqual(embedding.requests.borrowed_tokens, 0)

    async def test_insufficient_audio_skips_encoder_at_each_configured_minimum(self):
        rate = server.SAMPLE_RATE
        wave = server.torch.zeros(1, rate * 3)
        clips = [{"embedding": [1.0]}]
        # Make the enrollment and verification limits different from defaults.
        # The first clip misses verification by one sample. The second meets it.
        for samples in (rate + 3999, rate + 4000):
            seconds = samples / rate
            vad = SimpleNamespace(name="fixture", trim=lambda *_: (wave[:, :samples], seconds))
            with (
                self.subTest(samples=samples),
                patch.object(server, "MIN_VERIFY_VOICED_SECONDS", 1.25),
                patch.object(server, "MIN_ENROLL_VOICED_SECONDS", 2.0),
                patch.object(server, "_get_vad", return_value=vad),
                patch.object(server, "_decode_to_waveform", return_value=(wave, 3.0)),
                patch.object(server, "_load_profile", return_value={"clips": clips}),
                patch.object(server, "_embed_waveform", return_value=[1.0]) as encode,
            ):
                response = await server.enroll(self.request(), "reader", audio=self.upload())
                self.assertEqual(response.status_code, 422)
                self.assertEqual(json.loads(response.body)["voiced_seconds"], seconds)
                encode.assert_not_called()

                batch = await server.verify_batch(self.request(), '["a","b"]', "0.4", self.upload())
                self.assertEqual(batch.status_code, 200)
                expected = seconds >= 1.25
                for result in json.loads(batch.body)["results"]:
                    self.assertEqual(result["sufficient"], expected)
                    self.assertEqual(result["matched"], expected)
                    self.assertEqual(result["voiced_seconds"], seconds)
                    self.assertEqual(result["audio_seconds"], 3.0)
                    self.assertEqual(result["score"], float(expected))
                self.assertEqual(encode.call_count, int(expected))

    async def test_batch_matches_single_with_one_embedding_and_keeps_slots(self):
        clips = [
            {"embedding": [0.0, 1.0], "label": "other", "clip_id": "b"},
            {"embedding": [1.0, 0.0], "label": "target", "clip_id": "a"},
        ]
        profiles = {"target": {"clips": clips}, "empty": {"clips": []}}
        ids = ["empty", "", "missing", " target ", "target"]
        for embedding in (([1.0, 0.0], 4.0, 3.0), (None, 4.0, 0.0)):
            with (
                self.subTest(embedding=embedding),
                patch.object(server, "_load_profile", side_effect=profiles.get) as load,
                patch.object(server, "_voiced_embedding", return_value=embedding) as embed,
                patch.object(server, "_get_vad", return_value=SimpleNamespace(name="fixture")),
            ):
                batch = await server.verify_batch(self.request(), json.dumps(ids), "0.5", self.upload())
                self.assertEqual(batch.status_code, 200)
                results = json.loads(batch.body)["results"]
                self.assertEqual(len(results), len(ids))
                self.assertIsNone(results[1])
                self.assertIsNone(results[2])
                self.assertEqual(results[3], results[4])
                self.assertEqual([call.args[0] for call in load.call_args_list], ["empty", "missing", "target"])
                embed.assert_called_once_with(b"fixture upload", server.MIN_VERIFY_VOICED_SECONDS)
                for index, profile_id in ((0, "empty"), (3, "target")):
                    single = await server.verify(self.request(), profile_id, "0.5", self.upload())
                    self.assertEqual(single.status_code, 200)
                    expected = json.loads(single.body)
                    del expected["duration_ms"]
                    result = dict(results[index])
                    del result["duration_ms"]
                    self.assertEqual(result, expected)

    async def test_missing_batch_skips_embedding_and_validation_bounds_work(self):
        with (
            patch.object(server, "_load_profile", return_value=None) as load,
            patch.object(server, "_voiced_embedding") as embed,
        ):
            batch = await server.verify_batch(self.request(), json.dumps(["", "unknown"] * 16), "0.5", self.upload())
            self.assertEqual(batch.status_code, 200)
            self.assertEqual(json.loads(batch.body), {"results": [None] * 32})
            load.assert_called_once_with("unknown")
            load.reset_mock()
            for ids in ("invalid JSON", "[1,2]", '["one"]', json.dumps(["x"] * 33), '["x","../outside"]'):
                with self.subTest(ids=ids):
                    response = await server.verify_batch(self.request(), ids, "0.5", self.upload())
                    self.assertEqual(response.status_code, 400)
            for threshold in ("not numeric", "nan", "inf"):
                response = await server.verify_batch(self.request(), '["a","b"]', threshold, self.upload())
                self.assertEqual(response.status_code, 400)
            load.assert_not_called()
            embed.assert_not_called()

    async def test_queued_batch_uses_latest_profiles_at_worker_admission(self):
        queue = server._InferenceQueue(2)
        entered = threading.Event()
        release = threading.Event()
        profiles = {"deleted": {"clips": []}, "target": {"clips": []}}

        def hold():
            entered.set()
            if not release.wait(5):
                raise TimeoutError("test did not release active inference")

        tasks = []
        with (
            patch.object(server, "_embedding_queue", queue),
            patch.object(server, "_load_profile", side_effect=profiles.get) as load,
            patch.object(server, "_voiced_embedding", return_value=([1.0, 0.0], 4.0, 3.0)) as embed,
            patch.object(server, "_get_vad", return_value=SimpleNamespace(name="fixture")),
        ):
            try:
                tasks.append(asyncio.create_task(queue.run(self.request(), hold)))
                await self.wait_for(entered.is_set)
                tasks.append(asyncio.create_task(
                    server.verify_batch(self.request(), '["deleted","target"]', "0.5", self.upload())
                ))
                await self.wait_for(lambda: queue.requests.borrowed_tokens == 2)
                load.assert_not_called()
                embed.assert_not_called()
                del profiles["deleted"]
                profiles["target"]["clips"] = [{"embedding": [1.0, 0.0], "label": "new"}]
            finally:
                release.set()
                completed = await asyncio.gather(*tasks)
            embed.assert_called_once()

        self.assertEqual(completed[1].status_code, 200)
        deleted, target = json.loads(completed[1].body)["results"]
        self.assertIsNone(deleted)
        self.assertEqual(target["best_clip_label"], "new")
        self.assertTrue(target["matched"])


@unittest.skipUnless(_HAVE, "torch/server unavailable on host")
class BestMatchTest(unittest.TestCase):
    def test_zero_cutoff_requires_an_enrolled_embedding(self):
        voice = (_unit(1.0, 0.0), 2.0, 2.0)
        with patch.object(server, "_get_vad", return_value=SimpleNamespace(name="silero")):
            for clips in ([], [{"embedding": []}], [{"embedding": _unit(0.0, 1.0)}]):
                with self.subTest(clips=clips):
                    result = server._verification_result("reader", clips, voice, 0.0, 0.0)
                    self.assertTrue(result["sufficient"])
                    self.assertEqual(result["score"], 0.0)
                    self.assertEqual(result["matched"], result["n_clips"] > 0)

    def test_empty_profile_returns_negative(self):
        score, label, clip_id = server._best_match(_unit(1.0, 0.0), [])
        self.assertEqual(score, -1.0)
        self.assertEqual(label, "")
        self.assertEqual(clip_id, "")

    def test_max_over_clips_picks_best_label_and_id(self):
        clips = [
            {"embedding": _unit(1.0, 0.0), "label": "normal", "clip_id": "n1"},
            {"embedding": _unit(0.0, 1.0), "label": "whisper", "clip_id": "w1"},
        ]
        # A test vector aligned with whisper: per-clip cosine = 1.0
        score, label, clip_id = server._best_match(_unit(0.0, 1.0), clips)
        self.assertAlmostEqual(score, 1.0, places=5)
        self.assertEqual(label, "whisper")
        self.assertEqual(clip_id, "w1")

    def test_max_over_clips_picks_better_of_two(self):
        clips = [
            {"embedding": _unit(1.0, 0.0), "label": "normal", "clip_id": "n1"},
            {"embedding": _unit(0.5, 0.5), "label": "mixed", "clip_id": "m1"},
        ]
        # Vector closer to "normal" than "mixed"
        score, label, _id = server._best_match(_unit(0.9, 0.1), clips)
        self.assertEqual(label, "normal")
        self.assertGreater(score, 0.95)


@unittest.skipUnless(_HAVE, "torch/server unavailable on host")
class SelfConsistencyTest(unittest.TestCase):
    def test_no_existing_clips_returns_negative(self):
        score, label, clip_id = server._self_consistency(_unit(1.0, 0.0), [])
        self.assertEqual(score, -1.0)
        self.assertEqual(label, "")
        self.assertEqual(clip_id, "")

    def test_consistent_clip_scores_high(self):
        existing = [{"embedding": _unit(1.0, 0.0), "label": "normal", "clip_id": "n1"}]
        # New clip extremely similar to existing
        score, label, _id = server._self_consistency(_unit(0.99, 0.05), existing)
        self.assertGreater(score, 0.95)
        self.assertEqual(label, "normal")

    def test_divergent_clip_scores_low(self):
        existing = [{"embedding": _unit(1.0, 0.0), "label": "normal", "clip_id": "n1"}]
        # Orthogonal new clip
        score, _label, _id = server._self_consistency(_unit(0.0, 1.0), existing)
        self.assertLess(score, 0.1)


@unittest.skipUnless(_HAVE, "torch/server unavailable on host")
class TotalVoicedTest(unittest.TestCase):
    def test_sum(self):
        clips = [{"voiced_seconds": 3.0}, {"voiced_seconds": 1.5}, {}]
        self.assertAlmostEqual(server._total_voiced_seconds(clips), 4.5)


@unittest.skipUnless(_HAVE, "torch/server unavailable on host")
class ExtractionAlignmentTest(unittest.TestCase):
    def test_detector_import_does_not_shrink_the_cpu_budget(self):
        for initial, expected in [(1, 1), (2, 2), (16, 2)]:
            threads = [initial]
            def load():
                threads[0] = 1
                return object()

            with patch.object(server, "_vad", None), patch.object(server, "DEVICE", "cpu"), \
                 patch.object(server, "build_vad", side_effect=load) as build, \
                 patch.object(server.torch, "get_num_threads", side_effect=lambda: threads[0]), \
                 patch.object(server.torch, "set_num_threads", side_effect=lambda n: threads.__setitem__(0, n)):
                self.assertIs(server._get_vad(), server._get_vad())
                build.assert_called_once()
                self.assertEqual(threads[0], expected)

    def test_missing_batch_skips_audio_and_duplicates(self):
        with patch.object(server, "_load_profile", return_value=None) as load, \
             patch.object(server, "_decode_to_waveform") as decode:
            rows = server._extract_windows(b"audio", ["gone", "", "gone"])["results"]
            self.assertEqual(rows, [None, None, None])
            load.assert_called_once_with("gone")
            decode.assert_not_called()

    def test_batch_separates_once_and_matches_each_current_profile(self):
        mix = server.torch.ones(1, 32)
        profiles = {"a": {"clips": [{"embedding": [1., 0.]}]},
                    "b": {"clips": [{"embedding": [0., 1.]}]}}
        with patch.object(server, "_decode_to_waveform", return_value=(mix, 1)), \
             patch.object(server, "_load_profile", side_effect=profiles.get), \
             patch.object(server, "_separated_sources", return_value=[
                 (b"first", [1., 0.]), (b"second", [0., 1.])]) as split:
            rows = server._extract_windows(b"audio", ["b", "missing", "a"])["results"]
            split.assert_called_once()
            self.assertIsNone(rows[1])
            self.assertEqual([base64.b64decode(row["audio"]) for row in (rows[0], rows[2])],
                             [b"second", b"first"])
            del profiles["a"]
            self.assertIsNone(server._extract_windows(b"audio", ["a", "b"])["results"][0])
            self.assertEqual(split.call_count, 2)

    def test_only_valid_sources_can_win(self):
        mix = server.torch.full((1, 32), 0.25)
        bad = server.torch.tensor([0., float("inf"), float("nan")]).expand(1, 32, 3)
        separator = SimpleNamespace(separate_batch=lambda _: bad)
        with patch.object(server, "_load_separator", return_value=separator), \
             patch.object(server, "EXTRACTION_SAMPLE_RATE", server.SAMPLE_RATE), \
             patch.object(server, "_embed_waveform", return_value=[1.0]) as embed:
            clips = [{"embedding": [1.0]}]
            self.assertEqual(server._extract_target(mix, clips),
                             (server._waveform_to_pcm16(mix), 0.0))
            embed.assert_not_called()
            separator.separate_batch = lambda _: server.torch.cat((bad, mix.unsqueeze(-1)), 2)
            pcm, score = server._extract_target(mix, clips)
            embed.assert_called_once()
            self.assertEqual(pcm, server._waveform_to_pcm16(mix * 4))
            self.assertAlmostEqual(score, 1.)
            separator.separate_batch = lambda _: mix
            with self.assertRaisesRegex(ValueError, "shape"):
                server._extract_target(mix, clips)

    def extract(self, n, extra=0):
        def separate(batch):
            return server.torch.ones(1, batch.size(-1) + extra, 1)

        separator = SimpleNamespace(separate_batch=separate)
        with patch.object(server, "_load_separator", return_value=separator), \
             patch.object(server, "EXTRACTION_SAMPLE_RATE", 8000), \
             patch.object(server, "_embed_waveform", return_value=[1.0]) as embed:
            pcm, _ = server._extract_target(server.torch.ones(1, n), [{"embedding": [1.0]}])
            self.assertEqual(embed.call_args.args[0].shape[-1], n)
            self.assertEqual(len(pcm), 2 * n)

    def test_roundtrip_preserves_capture_clock_before_scoring(self):
        for n in (46249, 46250):
            with self.subTest(n=n):
                self.extract(n)

    def test_separator_duration_error_is_not_hidden_by_resampling(self):
        for extra in (-1, 1):
            with self.subTest(extra=extra), self.assertRaisesRegex(ValueError, "duration"):
                self.extract(46249, extra)


if __name__ == "__main__":
    unittest.main()
