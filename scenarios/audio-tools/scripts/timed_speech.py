#!/usr/bin/env python3
"""Generate a timed narration against picture windows with a measure-adjust loop.

Each script line declares target_start and target_end in seconds. The tool
synthesizes the line through Audio Tools, measures the produced WAV, adjusts
speed until the line fits its window (and fills it reasonably), then places
the line at its exact target_start in a timeline WAV. Every attempt, hash,
speed change and measured window is retained in receipt.json.
"""

from __future__ import annotations

import argparse
import array
import hashlib
import json
import math
import subprocess
import sys
import wave
from pathlib import Path

MAX_SPEED = 2.0
MIN_SPEED = 0.65
MIN_FILL = 0.82
ATTEMPTS = 6
EDGE_THRESHOLD = 0.004
EDGE_KEEP_S = 0.04
FLOOR_THRESHOLD = 16
FLOOR_AMPLITUDE = 26
FLOOR_MIN_S = 0.020
FLOOR_EDGE_S = 0.010


def apply_silence_floor_pcm(data: bytearray, sample_rate: int) -> int:
    """Fill dead digital-silence gaps in a mono 16-bit PCM timeline with a deterministic dither floor.

    Picture-window gaps are intentional silence, but exact zero runs read as
    internal dropouts to the shared speech defect floor and sound like a gate
    closing. Mirrors internal/audio.AddSilenceFloor:
    only |sample| <= 16/32768 runs of at least 20 ms outside the edge 10 ms are
    filled with +/-26/32768 deterministic dither; speech samples are unchanged.
    Returns the number of frames filled.
    """
    frames = len(data) // 2
    min_frames = max(1, int(sample_rate * FLOOR_MIN_S))
    edge = int(sample_rate * FLOOR_EDGE_S)
    seed = 0x9E3779B9
    filled = 0
    start = -1

    def sample(frame: int) -> int:
        return int.from_bytes(data[frame * 2:frame * 2 + 2], "little", signed=True)

    for frame in range(frames + 1):
        low = frame < frames and abs(sample(frame)) <= FLOOR_THRESHOLD
        if low and start < 0:
            start = frame
            continue
        if not low and start >= 0:
            if frame - start >= min_frames and start > edge and frame < frames - edge:
                for fill in range(start, frame):
                    seed = (seed * 1664525 + 1013904223) & 0xFFFFFFFF
                    value = FLOOR_AMPLITUDE if (seed & 0x80000000) else -FLOOR_AMPLITUDE
                    data[fill * 2:fill * 2 + 2] = value.to_bytes(2, "little", signed=True)
                filled += frame - start
            start = -1
    return filled


def sha256(path: Path) -> str:
    return hashlib.sha256(path.read_bytes()).hexdigest()


def wav_info(path: Path) -> tuple[int, int, int, int]:
    with wave.open(str(path), "rb") as handle:
        return handle.getframerate(), handle.getnchannels(), handle.getsampwidth(), handle.getnframes()


def trim_edges(path: Path) -> dict:
    """Drop near-silent leading/trailing edges so pacing measures the spoken line, not backend padding.

    Keeps a short edge pad for clean onset/release. The written file is rewritten
    in place before its hash/duration is recorded, so receipts stay exact.
    """
    with wave.open(str(path), "rb") as handle:
        params = handle.getparams()
        raw = handle.readframes(params.nframes)
    if params.sampwidth != 2 or params.nchannels < 1 or not raw:
        return {"trimmed_ms": 0.0, "lead_ms": 0.0, "trail_ms": 0.0}
    samples = array.array("h")
    samples.frombytes(raw)
    if sys.byteorder != "little":
        samples.byteswap()
    channels = params.nchannels
    frames = len(samples) // channels
    threshold = int(EDGE_THRESHOLD * 32768)

    def active(frame: int) -> bool:
        base = frame * channels
        return any(abs(samples[base + c]) > threshold for c in range(channels))

    first = next((i for i in range(frames) if active(i)), None)
    if first is None:
        return {"trimmed_ms": 0.0, "lead_ms": 0.0, "trail_ms": 0.0}
    last = next(i for i in range(frames - 1, -1, -1) if active(i))
    keep = max(1, round(params.framerate * EDGE_KEEP_S))
    start = max(0, first - keep)
    end = min(frames, last + 1 + keep)
    if start == 0 and end == frames:
        return {"trimmed_ms": 0.0, "lead_ms": 0.0, "trail_ms": 0.0}
    trimmed = samples[start * channels:end * channels]
    if sys.byteorder != "little":
        trimmed.byteswap()
    with wave.open(str(path), "wb") as handle:
        handle.setparams(params)
        handle.writeframes(trimmed.tobytes())
    original_ms = frames / params.framerate * 1000
    kept_ms = (end - start) / params.framerate * 1000
    return {"trimmed_ms": round(original_ms - kept_ms, 2),
            "lead_ms": round(first / params.framerate * 1000, 2),
            "trail_ms": round((frames - 1 - last) / params.framerate * 1000, 2)}


def synthesize(line: dict, out: Path, cli: str, speed: float, timeout: int) -> dict:
    command = [
        cli, "tts", "synthesize",
        "--text", line["text"],
        "--voice", line["voice"],
        "--speed", f"{speed:.4f}",
        "--format", "wav",
        "--out", str(out),
        "--json", "--json-metadata-only",
    ]
    if line.get("emotion"):
        command.extend(["--emotion", line["emotion"]])
    if line.get("energy"):
        command.extend(["--energy", line["energy"]])
    proc = subprocess.run(command, text=True, capture_output=True, timeout=timeout)
    if proc.returncode != 0:
        raise RuntimeError(f"synthesize failed for {line['id']}: {proc.stderr.strip() or proc.stdout.strip()}")
    try:
        metadata = json.loads(proc.stdout)
    except json.JSONDecodeError as exc:
        raise RuntimeError(f"synthesize did not return JSON metadata for {line['id']}: {proc.stdout[:300]}") from exc
    return metadata


def validate_lines(script: dict) -> list[dict]:
    lines = script.get("lines")
    if not isinstance(lines, list) or not lines:
        raise ValueError("script requires a non-empty lines array")
    seen = set()
    previous_end = 0.0
    for line in lines:
        required = ("id", "text", "voice", "target_start", "target_end")
        missing = [key for key in required if key not in line]
        if missing:
            raise ValueError(f"line missing {missing}: {line}")
        if not isinstance(line["id"], str) or line["id"] in seen:
            raise ValueError(f"line id must be unique text: {line['id']!r}")
        seen.add(line["id"])
        if not isinstance(line["text"], str) or not line["text"].strip():
            raise ValueError(f"line {line['id']} has empty text")
        start, end = line["target_start"], line["target_end"]
        if type(start) not in (int, float) or type(end) not in (int, float):
            raise ValueError(f"line {line['id']} window must be numeric")
        if not all(math.isfinite(v) for v in (start, end)) or not 0 <= start < end:
            raise ValueError(f"line {line['id']} has invalid window {start}..{end}")
        if start < previous_end - 1e-9:
            raise ValueError(f"line {line['id']} overlaps the previous window")
        previous_end = end
    return lines


def render(script: dict, out_dir: Path, cli: str, max_speed: float, min_speed: float,
           min_fill: float, timeout: int) -> dict:
    lines = validate_lines(script)
    out_dir.mkdir(parents=True, exist_ok=True)
    parts = out_dir / "lines"
    parts.mkdir(exist_ok=True)
    segments = []
    failed = []
    for line in lines:
        window = float(line["target_end"] - line["target_start"])
        speed = float(line.get("speed", 1.0))
        attempts = []
        chosen = None
        for attempt in range(1, ATTEMPTS + 1):
            part = parts / f"{line['id']}-try{attempt}.wav"
            metadata = synthesize(line, part, cli, speed, timeout)
            trim = trim_edges(part)
            sample_rate, channels, width, frames = wav_info(part)
            duration = frames / sample_rate
            record = {
                "attempt": attempt,
                "speed": round(speed, 4),
                "duration_s": round(duration, 4),
                "file": str(part.relative_to(out_dir)),
                "sha256": sha256(part),
                "trimmed_edges": trim,
                "provider_id": metadata.get("provider_id"),
                "model_id": metadata.get("model_id"),
                "voice_used": metadata.get("voice_used"),
                "latency_ms": metadata.get("latency_ms"),
            }
            attempts.append(record)
            if duration > window + 1e-4:
                next_speed = min(max_speed, speed * duration / (window * 0.97))
                if next_speed <= speed + 1e-4:
                    chosen = record
                    break
                speed = next_speed
                continue
            if duration < window * min_fill and speed > min_speed + 1e-4:
                next_speed = max(min_speed, speed * duration / (window * 0.94))
                if next_speed < speed - 1e-4:
                    speed = next_speed
                    continue
            chosen = record
            break
        if chosen is None:
            chosen = attempts[-1]
        fit = chosen["duration_s"] <= window + 1e-4
        if not fit:
            failed.append({"line": line["id"], "window_s": round(window, 4), "duration_s": chosen["duration_s"]})
        segments.append({
            "id": line["id"],
            "text": line["text"],
            "voice": line["voice"],
            "emotion": line.get("emotion", ""),
            "energy": line.get("energy", ""),
            "target_start": line["target_start"],
            "target_end": line["target_end"],
            "window_s": round(window, 4),
            "final": chosen,
            "fit": fit,
            "fill_ratio": round(chosen["duration_s"] / window, 4),
            "attempts": attempts,
            "final_start": line["target_start"],
            "final_end": round(line["target_start"] + chosen["duration_s"], 4),
        })
    result = {
        "schema": "audio-tools.timed-speech/v1",
        "script_id": script.get("id", "script"),
        "script_sha256": sha256(Path(script["_path"])) if "_path" in script else None,
        "route_cli": cli,
        "parameters": {"max_speed": max_speed, "min_speed": min_speed, "min_fill": min_fill, "attempts": ATTEMPTS},
        "segments": segments,
        "all_fit": not failed,
        "failed": failed,
    }
    if failed:
        (out_dir / "receipt.json").write_text(json.dumps(result, indent=2) + "\n")
        return result
    rate = None
    for segment in segments:
        part = out_dir / segment["final"]["file"]
        sr, channels, width, _frames = wav_info(part)
        if channels != 1 or width != 2:
            raise ValueError(f"timed speech expects mono 16-bit WAV, got channels={channels} width={width} from {part}")
        if rate is None:
            rate = sr
        elif sr != rate:
            raise ValueError(f"timed speech lines must share a sample rate, got {sr} and {rate}")
    total = max(segment["target_end"] for segment in segments)
    total_frames = round(total * rate)
    timeline = bytearray(total_frames * 2)
    for segment in segments:
        part = out_dir / segment["final"]["file"]
        with wave.open(str(part), "rb") as handle:
            pcm = handle.readframes(handle.getnframes())
        start_frame = round(segment["target_start"] * rate)
        end_frame = start_frame + len(pcm) // 2
        if end_frame > total_frames:
            raise ValueError(f"line {segment['id']} exceeds timeline after fit check")
        timeline[start_frame * 2:end_frame * 2] = pcm
    filled_frames = apply_silence_floor_pcm(timeline, rate)
    output = out_dir / "timeline.wav"
    with wave.open(str(output), "wb") as handle:
        handle.setnchannels(1)
        handle.setsampwidth(2)
        handle.setframerate(rate)
        handle.writeframes(bytes(timeline))
    result["timeline"] = {
        "file": output.name,
        "sha256": sha256(output),
        "sample_rate": rate,
        "duration_s": round(total_frames / rate, 4),
        "bytes": output.stat().st_size,
        "silence_floor_filled_frames": filled_frames,
    }
    (out_dir / "receipt.json").write_text(json.dumps(result, indent=2) + "\n")
    return result


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("script", type=Path)
    parser.add_argument("out_dir", type=Path)
    parser.add_argument("--cli", default="audio-tools")
    parser.add_argument("--max-speed", type=float, default=MAX_SPEED)
    parser.add_argument("--min-speed", type=float, default=MIN_SPEED)
    parser.add_argument("--min-fill", type=float, default=MIN_FILL)
    parser.add_argument("--timeout", type=int, default=120)
    args = parser.parse_args()
    script = json.loads(args.script.read_text())
    script["_path"] = str(args.script.resolve())
    result = render(script, args.out_dir, args.cli, args.max_speed, args.min_speed, args.min_fill, args.timeout)
    print(json.dumps({"all_fit": result["all_fit"], "failed": result["failed"],
                      "segments": [{k: s[k] for k in ("id", "fit", "fill_ratio", "final_start", "final_end")} for s in result["segments"]]}, indent=2))
    return 0 if result["all_fit"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
