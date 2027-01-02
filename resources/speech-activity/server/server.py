"""Small local Silero ONNX speech-probability service.

Each WebSocket owns its frame buffer, 64-sample context, and recurrent state.
No audio is written to disk or shared across connections.
"""

from __future__ import annotations

import asyncio
import importlib
import json
import logging
import os
import secrets
import struct
import time
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

import numpy as np
import onnxruntime as ort
from fastapi import FastAPI, WebSocket, WebSocketDisconnect
from fastapi.responses import JSONResponse


SAMPLE_RATE = 16_000
FRAME_SAMPLES = 512
FRAME_MS = 32
CONTEXT_SAMPLES = 64
MAX_FRAMES_PER_MESSAGE = 8
MAX_AUDIO_BYTES_PER_MESSAGE = FRAME_SAMPLES * 2 * MAX_FRAMES_PER_MESSAGE
MAX_SESSIONS = 8
IDLE_TIMEOUT_SECONDS = 30
MAX_SESSION_SECONDS = 20 * 60
MODEL_PATH = Path(os.environ.get("SPEECH_ACTIVITY_MODEL_PATH", ""))
MODEL_REVISION = "5cd7945676eb32225748052e2e6a0580e4686a08"
MODEL_SHA256 = "1a153a22f4509e292a94e67d6f9b85e8deb25b4988682b7e174c65279d8788e3"
PROTOCOL_VERSION = 1


class ModelUnavailable(RuntimeError):
    pass


class SileroSession:
    """One session's Silero recurrent state and partial-frame buffer."""

    def __init__(self, session: ort.InferenceSession) -> None:
        self.session = session
        self.context = np.zeros((1, CONTEXT_SAMPLES), dtype=np.float32)
        self.state = np.zeros((2, 1, 128), dtype=np.float32)
        self.pending = bytearray()
        self.sample_cursor = 0
        self.processed_samples = 0
        self.last_sequence = -1

    def reset(self) -> int:
        discarded = len(self.pending) // 2
        self.pending.clear()
        self.context.fill(0.0)
        self.state.fill(0.0)
        self.processed_samples = self.sample_cursor
        return discarded

    def score_message(self, sequence: int, audio: bytes) -> dict[str, Any]:
        if sequence != self.last_sequence + 1:
            raise ValueError("message sequence must increase by exactly one")
        if not audio or len(audio) > MAX_AUDIO_BYTES_PER_MESSAGE or len(audio) % 2:
            raise ValueError("audio message must contain 1–8192 even PCM bytes")
        self.last_sequence = sequence
        accepted_start_sample = self.sample_cursor
        self.sample_cursor += len(audio) // 2
        self.pending.extend(audio)
        frame_bytes = FRAME_SAMPLES * 2
        frame_count = min(len(self.pending) // frame_bytes, MAX_FRAMES_PER_MESSAGE)
        scores: list[dict[str, int | float]] = []
        for _ in range(frame_count):
            raw = bytes(self.pending[:frame_bytes])
            del self.pending[:frame_bytes]
            pcm = np.frombuffer(raw, dtype="<i2").astype(np.float32) / 32768.0
            model_input = np.concatenate((self.context[0], pcm)).reshape(1, -1).astype(np.float32)
            outputs = self.session.run(
                None,
                {
                    "input": model_input,
                    "state": self.state,
                    "sr": np.asarray(SAMPLE_RATE, dtype=np.int64),
                },
            )
            if len(outputs) != 2:
                raise ModelUnavailable("Silero model returned an unexpected output count")
            probability = float(np.asarray(outputs[0]).reshape(-1)[0])
            next_state = np.asarray(outputs[1], dtype=np.float32)
            if not np.isfinite(probability) or probability < 0.0 or probability > 1.0:
                raise ModelUnavailable("Silero model returned a non-finite or out-of-range score")
            if next_state.shape != (2, 1, 128) or not np.isfinite(next_state).all():
                raise ModelUnavailable("Silero model returned invalid recurrent state")
            self.state = next_state
            self.context[0] = model_input[0, -CONTEXT_SAMPLES:]
            frame_start = self.processed_samples
            frame_end = frame_start + FRAME_SAMPLES
            scores.append(
                {
                    "start_sample": frame_start,
                    "end_sample": frame_end,
                    "probability": probability,
                }
            )
            self.processed_samples = frame_end
        return {
            "type": "scores",
            "sequence": sequence,
            "accepted_start_sample": accepted_start_sample,
            "accepted_end_sample": self.sample_cursor,
            "pending_samples": len(self.pending) // 2,
            "scores": scores,
        }


@dataclass
class Runtime:
    session: ort.InferenceSession | None = None
    error: str = "model has not loaded"
    websocket_backend: str = ""
    active_sessions: int = 0
    lock: asyncio.Lock = field(default_factory=asyncio.Lock)
    slots: asyncio.Semaphore = field(default_factory=lambda: asyncio.Semaphore(MAX_SESSIONS))

    @property
    def ready(self) -> bool:
        return self.session is not None and bool(self.websocket_backend)

    @property
    def readiness_error(self) -> str:
        errors: list[str] = []
        if self.session is None:
            errors.append(self.error or "Silero model is unavailable")
        if not self.websocket_backend:
            errors.append("no Uvicorn WebSocket backend installed (install websockets or wsproto)")
        return "; ".join(errors)


runtime = Runtime()
app = FastAPI(title="speech-activity", docs_url=None, redoc_url=None)
log = logging.getLogger("speech-activity")


def detect_websocket_backend() -> str:
    """Match Uvicorn's automatic backend availability without opening a socket."""
    for module in ("websockets", "wsproto"):
        try:
            importlib.import_module(module)
            return module
        except Exception:
            # Uvicorn must be able to import the backend, not only locate its files.
            continue
    return ""


def load_model(model_path: Path) -> ort.InferenceSession:
    if not model_path.is_file():
        raise FileNotFoundError(f"Silero model is missing: {model_path}")
    options = ort.SessionOptions()
    options.intra_op_num_threads = 1
    options.inter_op_num_threads = 1
    options.execution_mode = ort.ExecutionMode.ORT_SEQUENTIAL
    return ort.InferenceSession(
        str(model_path),
        sess_options=options,
        providers=["CPUExecutionProvider"],
    )


@app.on_event("startup")
async def startup() -> None:
    runtime.websocket_backend = detect_websocket_backend()
    try:
        runtime.session = load_model(MODEL_PATH)
        runtime.error = ""
    except Exception as exc:  # liveness remains available; readiness fails clearly
        runtime.session = None
        runtime.error = f"{type(exc).__name__}: {exc}"
        log.exception("Silero CPU model failed to load")
    if not runtime.websocket_backend:
        log.error("No supported Uvicorn WebSocket backend installed")


@app.get("/healthz")
async def healthz() -> dict[str, str]:
    return {"status": "ok"}


@app.get("/ready")
async def ready() -> JSONResponse:
    if not runtime.ready:
        return JSONResponse(status_code=503, content={
            "ready": False,
            "model_ready": runtime.session is not None,
            "websocket_ready": bool(runtime.websocket_backend),
            "websocket_backend": runtime.websocket_backend,
            "error": runtime.readiness_error,
        })
    return JSONResponse(status_code=200, content={
        "ready": True,
        "model_ready": True,
        "websocket_ready": True,
        "websocket_backend": runtime.websocket_backend,
        "model_id": "silero-vad-6.2.3",
    })


@app.get("/v1/info")
async def info() -> JSONResponse:
    return JSONResponse(
        status_code=200 if runtime.ready else 503,
        content={
            "ready": runtime.ready,
            "model_ready": runtime.session is not None,
            "websocket_ready": bool(runtime.websocket_backend),
            "websocket_backend": runtime.websocket_backend,
            "model_id": "silero-vad-6.2.3",
            "model_revision": MODEL_REVISION,
            "model_sha256": MODEL_SHA256,
            "model_license": "MIT",
            "runtime": "onnxruntime",
            "runtime_version": ort.__version__,
            "execution_provider": "CPUExecutionProvider",
            "protocol_version": PROTOCOL_VERSION,
            "sample_rate": SAMPLE_RATE,
            "format": "pcm_s16le",
            "frame_samples": FRAME_SAMPLES,
            "frame_ms": FRAME_MS,
            "context_samples": CONTEXT_SAMPLES,
            "max_frames_per_message": MAX_FRAMES_PER_MESSAGE,
            "max_audio_bytes_per_message": MAX_AUDIO_BYTES_PER_MESSAGE,
            "max_sessions": MAX_SESSIONS,
            "idle_timeout_seconds": IDLE_TIMEOUT_SECONDS,
            "max_session_seconds": MAX_SESSION_SECONDS,
            "active_sessions": runtime.active_sessions,
        },
    )


async def receive_control(websocket: WebSocket, timeout: float) -> dict[str, Any]:
    message = await asyncio.wait_for(websocket.receive(), timeout=timeout)
    if message.get("type") == "websocket.disconnect":
        raise WebSocketDisconnect(message.get("code", 1000))
    text = message.get("text")
    if not isinstance(text, str) or len(text) > 1024:
        raise ValueError("expected a control JSON message of at most 1024 characters")
    try:
        control = json.loads(text)
    except json.JSONDecodeError as exc:
        raise ValueError("control message is not valid JSON") from exc
    if not isinstance(control, dict):
        raise ValueError("control message must be a JSON object")
    return control


async def stream_session(websocket: WebSocket) -> None:
    await websocket.accept()
    acquired = False
    session_started = time.monotonic()
    vad: SileroSession | None = None
    session_id = secrets.token_hex(12)
    try:
        if runtime.session is None:
            await websocket.close(code=1013, reason="speech-activity model is unavailable")
            return
        await asyncio.wait_for(runtime.slots.acquire(), timeout=1.0)
        acquired = True
        runtime.active_sessions += 1
        control = await receive_control(websocket, timeout=IDLE_TIMEOUT_SECONDS)
        if control != {
            "type": "start",
            "protocol_version": PROTOCOL_VERSION,
            "sample_rate": SAMPLE_RATE,
            "format": "pcm_s16le",
        }:
            raise ValueError("start must declare protocol v1, 16000 Hz and pcm_s16le")
        vad = SileroSession(runtime.session)
        await websocket.send_json(
            {
                "type": "ready",
                "session_id": session_id,
                "model_id": "silero-vad-6.2.3",
                "model_revision": MODEL_REVISION,
                "model_sha256": MODEL_SHA256,
                "model_license": "MIT",
                "protocol_version": PROTOCOL_VERSION,
                "sample_rate": SAMPLE_RATE,
                "frame_samples": FRAME_SAMPLES,
                "frame_ms": FRAME_MS,
                "max_frames_per_message": MAX_FRAMES_PER_MESSAGE,
                "idle_timeout_seconds": IDLE_TIMEOUT_SECONDS,
                "max_session_seconds": MAX_SESSION_SECONDS,
            }
        )
        while True:
            remaining = MAX_SESSION_SECONDS - (time.monotonic() - session_started)
            if remaining <= 0:
                await websocket.send_json({"type": "closed", "reason": "session_limit"})
                await websocket.close(code=1000, reason="session duration limit reached")
                return
            message = await asyncio.wait_for(
                websocket.receive(), timeout=min(IDLE_TIMEOUT_SECONDS, remaining)
            )
            if message.get("type") == "websocket.disconnect":
                return
            audio = message.get("bytes")
            if isinstance(audio, bytes):
                if len(audio) < 5 or len(audio) > 4 + MAX_AUDIO_BYTES_PER_MESSAGE:
                    raise ValueError("binary message must have a sequence header and at most 8192 audio bytes")
                sequence = struct.unpack(">I", audio[:4])[0]
                result = vad.score_message(sequence, audio[4:])
                await websocket.send_json(result)
                continue
            control_text = message.get("text")
            if not isinstance(control_text, str) or len(control_text) > 1024:
                raise ValueError("expected a bounded control JSON message or binary PCM packet")
            try:
                control = json.loads(control_text)
            except json.JSONDecodeError as exc:
                raise ValueError("control message is not valid JSON") from exc
            if not isinstance(control, dict):
                raise ValueError("control message must be a JSON object")
            if control == {"type": "reset"}:
                discarded = vad.reset()
                await websocket.send_json(
                    {"type": "reset", "discarded_samples": discarded, "sample_cursor": vad.sample_cursor}
                )
                continue
            if control == {"type": "close"}:
                discarded = len(vad.pending) // 2
                vad.pending.clear()
                await websocket.send_json(
                    {"type": "closed", "discarded_samples": discarded, "sample_cursor": vad.sample_cursor}
                )
                await websocket.close(code=1000)
                return
            raise ValueError("control type must be reset or close")
    except asyncio.TimeoutError:
        try:
            await websocket.send_json({"type": "closed", "reason": "idle_or_duration_limit"})
            await websocket.close(code=1000)
        except Exception:
            pass
    except (ValueError, ModelUnavailable) as exc:
        try:
            await websocket.send_json({"type": "error", "message": str(exc)[:256]})
            await websocket.close(code=1008)
        except Exception:
            pass
    except WebSocketDisconnect:
        return
    finally:
        if acquired:
            runtime.active_sessions = max(0, runtime.active_sessions - 1)
            runtime.slots.release()


@app.websocket("/v1/stream")
async def stream(websocket: WebSocket) -> None:
    await stream_session(websocket)
