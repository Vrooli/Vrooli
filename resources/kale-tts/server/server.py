"""Experimental OpenAI-shaped HTTP adapter for Kale TTS Nano."""
import io
import json
import os
import threading
import wave
from contextlib import asynccontextmanager

import anyio
import numpy as np
from fastapi import FastAPI, HTTPException, Request
from fastapi.responses import JSONResponse, Response
from pydantic import BaseModel, ConfigDict, Field

MODEL_ID = "kale-tts-1-nano"
# The pinned Nano runtime reserves two graph positions for padding and
# silently slices each inference to this many phoneme IDs.
MAX_SENTENCE_IDS = 510
MODEL_DIR = os.environ.get("KALE_MODEL_DIR", "models/kale-tts-1-nano")
MODEL_FILE = os.environ.get("KALE_MODEL_FILE", "kale-tts-1-nano.onnx")
FRONTEND_DIR = os.environ.get("KALE_FRONTEND_DIR", "frontend")
FRONTEND_BUNDLE = os.environ.get("KALE_FRONTEND_BUNDLE", "kale_frontend.js")
_engine = None
_engine_lock = threading.Lock()


def engine():
    global _engine
    if _engine is None:
        with _engine_lock:
            if _engine is None:
                from kale_tts import KaleTTS, QuickJSFrontEnd
                _engine = KaleTTS(
                    MODEL_DIR,
                    threads=1,
                    frontend=QuickJSFrontEnd(frontend_dir=FRONTEND_DIR, bundle=FRONTEND_BUNDLE),
                    model_file=MODEL_FILE,
                )
    return _engine


@asynccontextmanager
async def lifespan(app):
    # Keep graph/session/voice loading lazy: health probes must remain cheap.
    app.state.synthesis_lock = anyio.Lock()
    yield


app = FastAPI(title="Kale TTS Nano (experimental)", lifespan=lifespan)


class SpeechRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")
    model: str = MODEL_ID
    input: str = Field(min_length=1, max_length=5000)
    voice: str = "kenzie"
    response_format: str = "wav"


@app.middleware("http")
async def bound_request_body(request, call_next):
    # The text limit is the semantic bound; cap JSON overhead as well, including
    # requests rejected later by Pydantic, to avoid oversized body buffering.
    content_length = request.headers.get("content-length")
    if content_length:
        try:
            if int(content_length) > 65536:
                return JSONResponse({"detail": "request body exceeds 64 KiB"}, status_code=413)
        except ValueError:
            return JSONResponse({"detail": "invalid content-length"}, status_code=400)
    return await call_next(request)


@app.get("/healthz")
def healthz():
    ready = all(os.path.isfile(os.path.join(MODEL_DIR, name)) for name in (
        MODEL_FILE, "voices.json", "tokenizer.json"
    )) and all(os.path.isfile(os.path.join(FRONTEND_DIR, "words", name)) for name in (
        "lexicon.tsv", "override.public.tsv", "terms.tsv", "g2p.bin"
    )) and os.path.isfile(FRONTEND_BUNDLE)
    return JSONResponse(status_code=200 if ready else 503,
                        content={"status": "ok" if ready else "model_missing", "model": MODEL_ID,
                                 "loaded": _engine is not None, "ready": ready})


@app.get("/v1/audio/voices")
def voices():
    try:
        with open(os.path.join(MODEL_DIR, "voices.json"), encoding="utf-8") as source:
            metadata = json.load(source)
        listed = []
        for item in metadata.get("voices", []):
            name = item.get("name", item["id"])
            description = item.get("description")
            listed.append({"id": item["id"], "name": name, "description": description,
                           "accent": item.get("accent", "en-us"),
                           "label": f"{name} · {description}" if description else name})
        return {"voices": listed, "model": MODEL_ID}
    except FileNotFoundError as exc:
        raise HTTPException(status_code=503, detail="voice catalogue is not installed") from exc
    except Exception as exc:
        raise HTTPException(status_code=503, detail=f"voice catalogue unavailable: {exc}") from exc


@app.post("/v1/audio/speech")
async def speech(request: SpeechRequest, connection: Request):
    if request.model != MODEL_ID:
        raise HTTPException(status_code=400, detail=f"model must be {MODEL_ID}")
    fmt = request.response_format.lower()
    if not request.input.strip():
        raise HTTPException(status_code=400, detail="input must contain non-whitespace text")
    if fmt not in ("wav", "pcm"):
        raise HTTPException(status_code=400, detail="response_format must be wav or pcm")
    stopped = threading.Event()
    data = b""
    failure = None
    async with anyio.create_task_group() as tasks:
        tasks.start_soon(_watch_disconnect, connection, stopped, tasks.cancel_scope)
        try:
            # Waiting requests use no inference thread. A running worker keeps
            # the lock until its current native sentence returns and it exits.
            async with connection.app.state.synthesis_lock:
                data = await anyio.to_thread.run_sync(_render, request, fmt, stopped)
        except Exception as exc:
            failure = exc
        finally:
            tasks.cancel_scope.cancel()
    if stopped.is_set():
        return Response(status_code=499)
    if isinstance(failure, ValueError):
        raise HTTPException(status_code=400, detail=str(failure)) from failure
    if failure is not None:
        raise HTTPException(status_code=500, detail=f"synthesis failed: {failure}") from failure
    if fmt == "pcm":
        return Response(data, media_type="audio/pcm", headers={"X-Sample-Rate": "24000"})
    return Response(data, media_type="audio/wav")


async def _watch_disconnect(connection, stopped, scope):
    while (await connection.receive())["type"] != "http.disconnect":
        pass
    stopped.set()
    scope.cancel()


def _render(request, fmt, stopped):
    if stopped.is_set():
        return b""
    out = io.BytesIO()
    chunks = _stream_nano(engine(), request.input, request.voice, stopped)
    if fmt == "wav":
        with wave.open(out, "wb") as wav:
            wav.setnchannels(1)
            wav.setsampwidth(2)
            wav.setframerate(24000)
            _write_pcm_chunks(wav, chunks, stopped)
    else:
        _write_pcm_chunks(out, chunks, stopped)
    return b"" if stopped.is_set() else out.getvalue()


def _stream_nano(tts, text, voice, stopped):
    meta, _, _ = tts.voice(voice)
    accent = meta.get("accent", "en-us")
    word_break = tts.vocab.get(" ")
    # Phonemize the whole sentence once, preserving pronunciation context.
    # Nano takes the resulting IDs directly. Splitting input text before this
    # step could change the reading of abbreviations and numbers.
    for sentence in tts.frontend(text, accent):
        ids = tts._ids(sentence["ipa"], accent)
        for span in _bounded_sentence_ids(ids, word_break):
            if stopped.is_set():
                return
            yield tts.speak_ids(span, voice=voice)


def _bounded_sentence_ids(ids, word_break):
    start = 0
    while len(ids) - start > MAX_SENTENCE_IDS:
        end = start + MAX_SENTENCE_IDS
        while end > start and ids[end] != word_break:
            end -= 1
        if end == start:
            raise ValueError("a speech span exceeds the Nano phoneme limit without a word boundary")
        yield ids[start:end]
        start = end + 1
    if start < len(ids):
        yield ids[start:]


def _write_pcm_chunks(target, chunks, stopped=None):
    """Convert float audio chunks to the API's signed 16-bit little-endian PCM."""
    if stopped is None:
        stopped = threading.Event()
    write = target.write if isinstance(target, io.BytesIO) else target.writeframesraw
    wrote_audio = False
    chunks = iter(chunks)
    while not stopped.is_set():
        chunk = next(chunks, None)
        if chunk is None or stopped.is_set():
            break
        # Do not modify arrays owned by the TTS library. Clipping allocates one
        # chunk-sized float array; subsequent conversion is chunk bounded.
        clipped = np.clip(np.asarray(chunk, dtype=np.float32), -1.0, 1.0)
        np.multiply(clipped, 32767.0, out=clipped)
        write(clipped.astype("<i2").tobytes())
        wrote_audio = True
    if not wrote_audio and not stopped.is_set():
        raise ValueError("synthesis returned no audio")

