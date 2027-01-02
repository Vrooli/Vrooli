#!/usr/bin/env python3
"""Measure enrollment VAD admission on a whispered set and no-speech controls.

Use the resource's pinned runtime (or a compatible test environment with
torch, torchaudio, and silero-vad installed). This calls the production
``SileroVAD.trim`` implementation; it does not run ECAPA or store profiles.
"""

from __future__ import annotations

import argparse
import hashlib
import importlib.metadata
import json
import sys
from pathlib import Path
from typing import Any

import torchaudio

RESOURCE_ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(RESOURCE_ROOT / "server"))
import vad  # noqa: E402

SAMPLE_RATE = 16000


def digest(path: Path) -> str:
    hasher = hashlib.sha256()
    with path.open("rb") as source:
        for block in iter(lambda: source.read(1024 * 1024), b""):
            hasher.update(block)
    return hasher.hexdigest()


def decode(path: Path):
    """Mirror server._decode_to_waveform's WAV downmix/resample path."""
    waveform, sample_rate = torchaudio.load(str(path))
    if waveform.dim() == 2 and waveform.size(0) > 1:
        waveform = waveform.mean(dim=0, keepdim=True)
    elif waveform.dim() == 1:
        waveform = waveform.unsqueeze(0)
    if sample_rate != SAMPLE_RATE:
        waveform = torchaudio.functional.resample(waveform, sample_rate, SAMPLE_RATE)
    return waveform


def records_from_source_manifest(manifest_path: Path, whisper_dir: Path) -> list[tuple[str, Path, str | None]]:
    manifest = json.loads(manifest_path.read_text())
    records = []
    for row in manifest.get("records", []):
        source_id = str(row.get("source_id", ""))
        if not source_id.startswith("en-dictation-whisper/"):
            continue
        path = whisper_dir / Path(source_id).name
        if not path.is_file():
            raise FileNotFoundError(path)
        expected = row.get("source_wav_sha256")
        if expected and digest(path) != expected:
            raise ValueError(f"source digest mismatch: {path.name}")
        records.append((source_id, path, expected))
    return records


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--whisper-dir", type=Path, required=True)
    parser.add_argument("--source-manifest", type=Path)
    parser.add_argument("--nonspeech-manifest", type=Path, required=True)
    parser.add_argument("--thresholds", type=float, nargs="+", default=[0.10, 0.15, 0.20, 0.25, 0.30, 0.35])
    parser.add_argument("--min-voiced-seconds", type=float, default=3.0)
    args = parser.parse_args()

    if args.source_manifest:
        whisper_records = records_from_source_manifest(args.source_manifest, args.whisper_dir)
    else:
        whisper_records = [
            (f"en-dictation-whisper/{path.name}", path, None)
            for path in sorted(args.whisper_dir.glob("*.wav"))
        ]
    if not whisper_records:
        parser.error("no whispered WAV records found")

    control_manifest = json.loads(args.nonspeech_manifest.read_text())
    controls: list[tuple[str, Path, str | None]] = []
    for row in control_manifest.get("files", []):
        path = Path(row["path"])
        if not path.is_absolute():
            path = args.nonspeech_manifest.parent / path
        if not path.is_file():
            raise FileNotFoundError(path)
        expected = row.get("sha256")
        if expected and digest(path) != expected:
            raise ValueError(f"control digest mismatch: {path.name}")
        controls.append((row.get("source_path", path.name), path, expected))

    detector = vad.SileroVAD()
    conditions: dict[str, list[dict[str, Any]]] = {"whispered": [], "non_speech": []}
    for label, records in (("whispered", whisper_records), ("non_speech", controls)):
        for source_id, path, expected in records:
            waveform = decode(path)
            conditions[label].append({
                "source_id": source_id,
                "sha256": expected or digest(path),
                "duration_seconds": waveform.size(-1) / SAMPLE_RATE,
                "waveform": waveform,
            })

    sweep = []
    for threshold in args.thresholds:
        detector.threshold = threshold
        outcomes: dict[str, list[dict[str, Any]]] = {}
        for label, clips in conditions.items():
            rows = []
            for clip in clips:
                _, voiced_seconds = detector.trim(clip["waveform"], SAMPLE_RATE)
                rows.append({
                    "source_id": clip["source_id"],
                    "sha256": clip["sha256"],
                    "duration_seconds": round(clip["duration_seconds"], 3),
                    "voiced_seconds": round(voiced_seconds, 3),
                    "enrollment_admitted": voiced_seconds >= args.min_voiced_seconds,
                })
            outcomes[label] = rows
        sweep.append({
            "threshold": threshold,
            "whispered_admitted": sum(row["enrollment_admitted"] for row in outcomes["whispered"]),
            "whispered_total": len(outcomes["whispered"]),
            "non_speech_admitted": sum(row["enrollment_admitted"] for row in outcomes["non_speech"]),
            "non_speech_total": len(outcomes["non_speech"]),
            "conditions": outcomes,
        })

    try:
        silero_version = importlib.metadata.version("silero-vad")
    except importlib.metadata.PackageNotFoundError:
        silero_version = "unknown"
    print(json.dumps({
        "vad_source_sha256": digest(RESOURCE_ROOT / "server" / "vad.py"),
        "silero_vad_version": silero_version,
        "torch_version": __import__("torch").__version__,
        "torchaudio_version": torchaudio.__version__,
        "min_enroll_voiced_seconds": args.min_voiced_seconds,
        "sweep": sweep,
    }, indent=2))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
