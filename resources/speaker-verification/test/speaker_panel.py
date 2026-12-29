"""Shared, offline-only CPU speaker evaluation on pinned WAV panels."""

from __future__ import annotations

import argparse
import contextlib
import hashlib
import importlib.metadata
import io
import json
import math
import os
from pathlib import Path
import sys
import tempfile
import time
import wave

RATE = 16_000
EXPECTED = {"target": "match", "outside": "reject"}
SERVER = Path(__file__).resolve().parents[1] / "server"


class PanelError(ValueError):
    """A fixed diagnostic code safe to include in the report."""


def digest(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def wav_bytes(pcm: bytes) -> bytes:
    buf = io.BytesIO()
    with wave.open(buf, "wb") as out:
        out.setparams((1, 2, RATE, 0, "NONE", ""))
        out.writeframes(pcm)
    return buf.getvalue()


def read_clip(root: Path, row: dict) -> bytes:
    if row.keys() - {"path", "sha256", "start_sample", "samples", "expected"}:
        raise PanelError("unknown_field")
    raw = (root / row["path"]).read_bytes()
    if digest(raw) != row["sha256"]:
        raise PanelError("digest")
    with wave.open(io.BytesIO(raw)) as wav:
        if wav.getparams()[:3] != (1, 2, RATE):
            raise PanelError("format")
        start = row.get("start_sample", 0)
        if type(start) is not int or start < 0:
            raise PanelError("range")
        size = row.get("samples", wav.getnframes() - start)
        if type(size) is not int or not 0 < size <= wav.getnframes() - start:
            raise PanelError("range")
        wav.setpos(start)
        pcm = wav.readframes(size)
        if len(pcm) != size * 2:
            raise PanelError("truncated")
        return pcm


def load_panel(path: Path) -> tuple[dict, dict]:
    raw = path.read_bytes()
    manifest = json.loads(raw)
    enrollment = manifest["enrollment"]
    probes = manifest["probes"]
    if not enrollment or any("expected" in e for e in enrollment):
        raise PanelError("invalid_enrollment")
    if {p["expected"] for p in probes} != EXPECTED.keys():
        raise PanelError("probe_labels")
    sources = {e["sha256"] for e in enrollment}
    if sources.intersection(p["sha256"] for p in probes):
        raise PanelError("enrollment_reused")
    panel = {"enrollment": [], "target": [], "outside": []}
    seen = set()
    for row in enrollment + probes:
        pcm = read_clip(path.parent, row)
        key = digest(pcm)
        if key in seen:
            raise PanelError("repeated_audio")
        seen.add(key)
        panel[row.get("expected", "enrollment")].append(pcm)
    sources.update(p["sha256"] for p in probes)
    pins = {"manifest_sha256": digest(raw), "wav_sha256": sorted(sources)}
    return panel, pins


def offline(event, args):
    if event in ("socket.connect", "socket.getaddrinfo"):
        raise RuntimeError("offline only")


def expose_snapshot(tmp: Path, hf_home: Path, name: str, revision: str) -> Path:
    # SpeechBrain fetches subcomponents through the main ref, even with revision set.
    repo = "models--" + name.replace("/", "--")
    snapshot = hf_home / "hub" / repo / "snapshots" / revision
    cache = tmp / "hf" / "hub" / repo
    (cache / "snapshots").mkdir(parents=True)
    (cache / "snapshots" / revision).symlink_to(snapshot.resolve(strict=True))
    (cache / "refs").mkdir()
    (cache / "refs/main").write_text(revision)
    return snapshot


def load_runtime(tmp: Path, hf_home: Path, pins: dict):
    """CLI process only. Expose the pinned local model in an isolated cache."""
    sys.addaudithook(offline)
    for key in list(os.environ):
        if key.startswith(("SPEAKER_", "HF_", "HUGGINGFACE_")):
            del os.environ[key]
    os.environ.update(
        HOME=str(tmp), HF_HOME=str(tmp / "hf"), HF_HUB_OFFLINE="1",
        HF_HUB_DISABLE_TELEMETRY="1", TRANSFORMERS_OFFLINE="1",
        TORCH_HOME=str(tmp / "torch"), XDG_CACHE_HOME=str(tmp / "cache"),
        SPEAKER_VERIFICATION_PROFILE_DIR=str(tmp / "profiles"),
        SPEAKER_VERIFICATION_MODEL_CACHE=str(tmp / "models"),
        SPEAKER_VERIFICATION_TEMP_DIR=str(tmp / "wav"),
        SPEAKER_VERIFICATION_DEVICE="cpu", CUDA_VISIBLE_DEVICES="",
        OMP_NUM_THREADS="2", MKL_NUM_THREADS="2", OPENBLAS_NUM_THREADS="1",
    )
    sys.path.insert(0, str(SERVER))
    import server

    server.torch.set_num_interop_threads(1)
    snapshot = expose_snapshot(tmp, hf_home, server.MODEL_NAME, server.MODEL_REVISION)
    # Silero sets the thread count on first import. The worker saves and
    # restores that count during warmup, so it must import Silero first.
    server._warm_models()
    if server._model_warm_error or server.torch.get_num_threads() != 2:
        raise PanelError("worker_warmup")
    vad = server._get_vad()
    if vad.name != "silero" or server.DEVICE != "cpu" or server.SAMPLE_RATE != RATE:
        raise RuntimeError("unexpected backend")
    silero_vad = sys.modules["silero_vad"]
    pins.update(
        threads=server.torch.get_num_threads(),
        panel_tool_sha256=digest(Path(__file__).read_bytes()),
        server_sha256=digest((SERVER / "server.py").read_bytes()),
        vad_sha256=digest((SERVER / "vad.py").read_bytes()),
        ecapa_revision=server.MODEL_REVISION,
        ecapa_sha256=digest((snapshot / "embedding_model.ckpt").read_bytes()),
        silero_sha256=digest((Path(silero_vad.__file__).parent / "data/silero_vad.jit").read_bytes()),
        versions={k: importlib.metadata.version(k) for k in ("torch", "torchaudio", "speechbrain", "silero-vad")},
        vad_threshold=vad.threshold,
        match_threshold=float(server.DEFAULT_VERIFY_THRESHOLD),
        enroll_seconds=server.MIN_ENROLL_VOICED_SECONDS,
        verify_seconds=server.MIN_VERIFY_VOICED_SECONDS,
    )
    return server


def enroll(server, enrollment: list[bytes], centroid: bool = False) -> list[dict]:
    clips = []
    for pcm in enrollment:
        embedding, _, _ = server._voiced_embedding(wav_bytes(pcm), server.MIN_ENROLL_VOICED_SECONDS)
        if not embedding:
            raise PanelError("insufficient_enrollment")
        clips.append({"embedding": embedding})

    if centroid:
        # ECAPA returns a unit embedding for each complete enrollment clip.
        if len(clips) < 2:
            raise PanelError("centroid_requires_multiple_clips")
        axes = zip(*(clip["embedding"] for clip in clips), strict=True)
        vector = [math.fsum(axis) for axis in axes]
        norm = math.hypot(*vector)
        if not math.isfinite(norm) or norm < 1e-8:
            raise PanelError("invalid_centroid")
        clips = [{"embedding": [value / norm for value in vector]}]

    return clips


def decisions(server, clips: list[dict], threshold: float):
    def decide(pcm):
        try:
            start = time.perf_counter()
            evidence = server._voiced_embedding(wav_bytes(pcm), server.MIN_VERIFY_VOICED_SECONDS)
            result = server._verification_result(
                "offline", clips, evidence, threshold, start
            )
            if not result["sufficient"]:
                return "insufficient"
            return "match" if result["matched"] else "reject"
        except Exception:
            # Count every failed comparison without emitting paths or model logs.
            return "error"

    return decide


def run_panel(description, script, configure, measure) -> int:
    """Run one isolated command. Suppress library diagnostics containing local paths."""
    parser = argparse.ArgumentParser(description=description)
    parser.add_argument("manifest", type=Path)
    parser.add_argument("--hf-home", type=Path, required=True)
    parser.add_argument("--threshold", type=float, help="Override the match threshold for this run")
    configure(parser)
    args = parser.parse_args()
    result = {"schema": 1}
    stage = "manifest"
    try:
        panel, pins = load_panel(args.manifest)
        result["pins"] = pins
        if args.threshold is not None and not 0 <= args.threshold <= 1:
            raise PanelError("threshold")
        stage = "runtime"
        with tempfile.TemporaryDirectory() as tmp, open(os.devnull, "w") as quiet:
            with contextlib.redirect_stdout(quiet), contextlib.redirect_stderr(quiet):
                server = load_runtime(Path(tmp), args.hf_home, pins)
                pins["tool_sha256"] = digest(Path(script).read_bytes())
                if args.threshold is not None:
                    pins["match_threshold"] = args.threshold
                stage = "enrollment"
                centroid = getattr(args, "centroid", False)
                pins["enrollment_aggregation"] = "centroid" if centroid else "max"
                clips = enroll(server, panel["enrollment"], centroid)
                decide = decisions(server, clips, pins["match_threshold"])
                stage = "measurement"
                result.update(measure(args, server, panel, clips, decide, pins))
    except Exception as exc:
        result.update(passed=False, errors=1, failed_stage=stage)
        if isinstance(exc, PanelError):
            result["reason"] = str(exc)
    print(json.dumps(result, sort_keys=True, allow_nan=False))
    return 2 if result["errors"] else int(not result["passed"])
