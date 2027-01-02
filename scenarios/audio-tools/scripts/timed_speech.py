#!/usr/bin/env python3
"""Generate local timed narration and check each measured line against its route and window.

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
import re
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
ROUTE_FIELDS = ("provider_id", "model_id", "voice_used")


def sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as source:
        for chunk in iter(lambda: source.read(1 << 20), b""):
            digest.update(chunk)
    return digest.hexdigest()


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
    if params.sampwidth != 2 or params.nchannels != 1 or not raw or len(raw) != params.nframes * 2:
        raise ValueError("synthesis requires complete, nonempty mono PCM16 audio")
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
        raise ValueError("synthesis returned silent audio")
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
        cli, "tts", "synthesize", "--local-only",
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
            raise ValueError(f"line missing {missing}")
        if not isinstance(line["id"], str) or not re.fullmatch(r"[A-Za-z0-9_-][A-Za-z0-9_.-]*", line["id"]) or line["id"] in seen:
            raise ValueError("line id must be a unique filename-safe identifier")
        if not isinstance(line["voice"], str) or not line["voice"].strip():
            raise ValueError(f"line {line['id']} requires a voice")
        expected = line.get("expect", {})
        if not isinstance(expected, dict) or any(key not in ROUTE_FIELDS or not isinstance(value, str)
                                                or not value.strip() for key, value in expected.items()):
            raise ValueError(f"line {line['id']} has invalid expected route fields")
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


def measure_line(evidence: str, part: Path, record: dict, case: str, timeout: int) -> dict:
    """Send the exact kept line through the shared read-only speak sensor."""
    producer = part.with_suffix(".json")
    producer.write_text(json.dumps({
        "producer": "timed_speech", "record_id": record["sha256"], "job": "speak",
        "case_key": case, "completed": True, "audio_path": str(part.resolve()),
        "route_id": record["model_id"], "latency_ms": record["latency_ms"],
        "audio_sha256": record["sha256"], "metadata": {k: record[k] for k in ROUTE_FIELDS},
    }) + "\n")
    proc = subprocess.run([evidence, "evaluate", "--record", str(producer)], check=True,
                          text=True, capture_output=True, timeout=timeout)
    measured = json.loads(proc.stdout)
    result = measured["result"]
    if (measured["job"] != "speak" or measured["route_id"] != record["model_id"]
            or measured["record_id"] != record["sha256"] or not result.get("readings")
            or type(result.get("passed")) is not bool):
        raise ValueError("speech sensor returned incomplete or mismatched evidence")
    return result


def render(script: dict, out_dir: Path, cli: str, max_speed: float, min_speed: float,
           min_fill: float, timeout: int, evidence: str | None = None) -> dict:
    lines = validate_lines(script)
    if not 0 < min_fill <= 1 or not 0 < min_speed <= max_speed <= 4:
        raise ValueError("invalid fill or speed limits")
    for line in lines:
        speed = line.get("speed", 1.0)
        if type(speed) not in (int, float) or not min_speed <= speed <= max_speed:
            raise ValueError(f"line {line['id']} has invalid speed")
    voices = {}
    rate = None
    out_dir.mkdir(parents=True, exist_ok=True)
    parts = out_dir / "lines"
    # Claim the run atomically. Concurrent attempts must never overwrite
    # another experiment's lines or leave a stale timeline next to a failure.
    if (out_dir / "timeline.wav").exists() or (out_dir / "receipt.json").exists():
        raise FileExistsError("timed speech requires a fresh output directory")
    parts.mkdir()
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
            if metadata.get("provider_tier") != "PROVIDER_TIER_LOCAL" or any(
                    not isinstance(metadata.get(k), str) or not metadata[k].strip() for k in ROUTE_FIELDS):
                raise ValueError(f"line {line['id']} is missing a verified local provider, model or voice")
            route = tuple(metadata[k] for k in ROUTE_FIELDS)
            if any(metadata[k] != v for k, v in line.get("expect", {}).items()):
                raise ValueError(f"line {line['id']} did not use the requested route")
            if voices.setdefault(line["voice"], route) != route:
                raise ValueError(f"line {line['id']} switched provider, model or voice")
            latency = metadata.get("latency_ms")
            if type(latency) not in (int, float) or not math.isfinite(latency) or latency < 0:
                raise ValueError(f"line {line['id']} has invalid synthesis latency")
            trim = trim_edges(part)
            sample_rate, _, _, frames = wav_info(part)
            if rate is None:
                rate = sample_rate
                if lines[-1]["target_end"] * rate > (0xFFFFFFFF - 36) // 2:
                    raise ValueError("timeline exceeds the PCM16 RIFF size limit")
            if sample_rate != rate:
                raise ValueError("timed speech lines must share a sample rate")
            start_frame = round(line["target_start"] * rate)
            window_frames = round(line["target_end"] * rate) - start_frame
            if window_frames <= 0:
                raise ValueError("line window is shorter than one audio frame")
            duration = frames / rate
            record = {
                "attempt": attempt,
                "speed": round(speed, 4),
                "duration_s": round(duration, 4),
                "file": str(part.relative_to(out_dir)),
                "sha256": sha256(part),
                "trimmed_edges": trim,
                "frames": frames,
                **{key: metadata[key] for key in ROUTE_FIELDS},
                "latency_ms": latency,
            }
            attempts.append(record)
            if frames > window_frames:
                next_speed = min(max_speed, speed * duration / (window * 0.97))
                if next_speed <= speed + 1e-4:
                    chosen = record
                    break
                speed = next_speed
                continue
            if frames < window_frames * min_fill and speed > min_speed + 1e-4:
                next_speed = max(min_speed, speed * duration / (window * 0.94))
                if next_speed < speed - 1e-4:
                    speed = next_speed
                    continue
            chosen = record
            break
        if chosen is None:
            chosen = attempts[-1]
        fit = window_frames * min_fill <= chosen["frames"] <= window_frames
        measurement = None
        if evidence:
            measurement = measure_line(evidence, out_dir / chosen["file"], chosen, line["id"], timeout)
        if not fit or (measurement and not measurement["passed"]):
            reason = "defect_floor" if fit else "underfill" if chosen["frames"] < window_frames else "overrun"
            failed.append({"line": line["id"], "reason": reason, "window_s": round(window, 4), "duration_s": chosen["duration_s"]})
        segments.append({
            "id": line["id"],
            "text_sha256": hashlib.sha256(line["text"].encode()).hexdigest(),
            "voice": line["voice"],
            "emotion": line.get("emotion", ""),
            "energy": line.get("energy", ""),
            "target_start": line["target_start"],
            "target_end": line["target_end"],
            "window_s": round(window, 4),
            "final": chosen,
            "fit": fit,
            "fill_ratio": round(chosen["frames"] / window_frames, 4),
            "measurement": measurement,
            "attempts": attempts,
            "final_start": start_frame / rate,
            "final_end": (start_frame + chosen["frames"]) / rate,
        })
    result = {
        "schema": "audio-tools.timed-speech/v2",
        "script_id": script.get("id", "script"),
        "script_sha256": sha256(Path(script["_path"])) if "_path" in script else None,
        "route_cli": cli,
        "parameters": {"max_speed": max_speed, "min_speed": min_speed, "min_fill": min_fill, "attempts": ATTEMPTS},
        "segments": segments,
        "all_fit": all(s["fit"] for s in segments),
        "defect_floor_passed": all(s["measurement"]["passed"] for s in segments) if evidence else None,
        "failed": failed,
    }
    if failed:
        (out_dir / "receipt.json").write_text(json.dumps(result, indent=2) + "\n")
        return result
    total_frames = round(segments[-1]["target_end"] * rate)
    output = out_dir / "timeline.wav"
    partial = output.with_suffix(".part")
    # Keep memory bounded by the current block for long, sparse timelines.
    silence = bytes(65536)
    with wave.open(str(partial), "wb") as timeline:
        timeline.setparams((1, 2, rate, total_frames, "NONE", ""))

        def pad_to(frame: int) -> None:
            if frame < timeline.tell():
                raise ValueError("timeline overlaps the previous line")
            while timeline.tell() < frame:
                timeline.writeframesraw(silence[:(frame - timeline.tell()) * 2])

        for segment in segments:
            pad_to(round(segment["target_start"] * rate))
            part = out_dir / segment["final"]["file"]
            if sha256(part) != segment["final"]["sha256"]:
                raise ValueError(f"line {segment['id']} changed after measurement")
            with wave.open(str(part), "rb") as handle:
                while pcm := handle.readframes(32768):
                    timeline.writeframesraw(pcm)
        pad_to(total_frames)
    partial.replace(output)
    result["timeline"] = {
        "file": output.name,
        "sha256": sha256(output),
        "sample_rate": rate,
        "duration_s": round(total_frames / rate, 4),
        "bytes": output.stat().st_size,
    }
    (out_dir / "receipt.json").write_text(json.dumps(result, indent=2) + "\n")
    return result


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("script", type=Path)
    parser.add_argument("out_dir", type=Path)
    parser.add_argument("--cli", default="audio-tools")
    parser.add_argument("--evidence", help="path to the Audio Tools evidence executable to require per-line defect floors")
    parser.add_argument("--max-speed", type=float, default=MAX_SPEED)
    parser.add_argument("--min-speed", type=float, default=MIN_SPEED)
    parser.add_argument("--min-fill", type=float, default=MIN_FILL)
    parser.add_argument("--timeout", type=int, default=120)
    args = parser.parse_args()
    script = json.loads(args.script.read_text())
    script["_path"] = str(args.script.resolve())
    result = render(script, args.out_dir, args.cli, args.max_speed, args.min_speed, args.min_fill, args.timeout, args.evidence)
    print(json.dumps({"all_fit": result["all_fit"], "defect_floor_passed": result["defect_floor_passed"],
                      "failed": result["failed"],
                      "segments": [{k: s[k] for k in ("id", "fit", "fill_ratio", "final_start", "final_end")} for s in result["segments"]]}, indent=2))
    return 1 if result["failed"] else 0


if __name__ == "__main__":
    raise SystemExit(main())
