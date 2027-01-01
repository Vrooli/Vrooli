"""Compile pure RGB shots into a silent film.py picture, reusing verified encodes.

The renderer owns its dependency list. Declare every file, setting and environment
value that affects a shot. No Python code is discovered or executed from a plan.
The callback receives the shot and an absolute frame number. For a renderer with
temporal state, supply a self-contained range including all dependent frames.
"""
from __future__ import annotations

import collections
import hashlib
import json
import os
import shutil
import subprocess
import tempfile
import time
from dataclasses import asdict, dataclass
from fractions import Fraction
from pathlib import Path
from typing import Callable, Mapping, Sequence

import film


@dataclass(frozen=True)
class Shot:
    name: str
    frames: int
    sources: Mapping[str, Path]
    settings: dict


@dataclass(frozen=True)
class Picture:
    width: int
    height: int
    fps: int = 30
    crf: int = 19
    max_kbps: int = 11000


def _fingerprint(data: object) -> str:
    payload = json.dumps(data, sort_keys=True, separators=(",", ":"), allow_nan=False)
    return hashlib.sha256(payload.encode()).hexdigest()


def _inputs(paths: Mapping[str, Path]) -> dict:
    return {name: film.sha256(path) for name, path in paths.items()}


def _encode(path: Path, spec: Picture, shot: Shot, start: int, rgb: Callable) -> None:
    # Closed GOPs keep adjacent clips independent. Concurrent x264 workers
    # with a VBV cap produced different bytes from identical input frames.
    # Keep rate control single-threaded and parallelize separate pictures.
    command = [
        "ffmpeg", "-nostdin", "-v", "error",
        "-filter_threads", "1", "-f", "rawvideo", "-pix_fmt", "rgb24", "-s", f"{spec.width}x{spec.height}",
        "-r", str(spec.fps), "-i", "-", "-an",
        "-vf", "scale=in_range=full:out_range=tv:out_color_matrix=bt709:flags=lanczos+accurate_rnd,format=yuv420p",
        "-colorspace", "bt709", "-color_trc", "bt709", "-color_primaries", "bt709",
        "-c:v", "libx264", "-threads", "1", "-crf", str(spec.crf), "-preset", "fast",
        "-maxrate", f"{spec.max_kbps}k", "-bufsize", f"{spec.max_kbps}k",
        "-x264-params", "open-gop=0:bframes=2:b-adapt=0:scenecut=0", "-g", str(2 * spec.fps),
        "-video_track_timescale", str(1000 * spec.fps), str(path),
    ]
    with subprocess.Popen(command, stdin=subprocess.PIPE) as proc:
        for frame in range(start, start + shot.frames):
            block = memoryview(rgb(shot, frame))
            if (block.itemsize != 1 or not block.c_contiguous
                    or block.nbytes != spec.width * spec.height * 3
                    or block.ndim > 1 and block.shape != (spec.height, spec.width, 3)):
                raise ValueError(f"{shot.name} frame {frame} needs packed RGB24")
            proc.stdin.write(block)
        proc.stdin.close()
        if proc.wait():
            raise film.FilmError(f"FFmpeg failed encoding {shot.name}")


def _packets(path: Path, spec: Picture, frames: int) -> list[str]:
    probe = film.run([
        "ffprobe", "-v", "error", "-show_packets", "-show_streams", "-show_data_hash", "sha256",
        "-show_entries", "stream=width,height,codec_name,pix_fmt,time_base:packet=pts,dts,duration,data_hash,flags",
        "-of", "json", path,
    ], capture=True)
    body = json.loads(probe.stdout)
    streams, packets = body["streams"], body["packets"]
    if len(streams) != 1 or len(packets) != frames:
        raise film.FilmError(f"{path.name}: expected one stream and {frames} packets")
    video = streams[0]
    if ((video.get("width"), video.get("height")) != (spec.width, spec.height)
            or video.get("pix_fmt") != "yuv420p" or video.get("codec_name") != "h264"):
        raise film.FilmError(f"{path.name}: picture format mismatch")
    tick = 1 / (Fraction(video["time_base"]) * spec.fps)
    if "K" not in packets[0]["flags"] or any(
        p["dts"] != packets[0]["dts"] + i * tick or p["duration"] != tick
        for i, p in enumerate(packets)
    ):
        raise film.FilmError(f"{path.name}: irregular timestamps or missing initial keyframe")
    ordered = sorted(packets, key=lambda p: p["pts"])
    if any(p["pts"] != i * tick for i, p in enumerate(ordered)):
        raise film.FilmError(f"{path.name}: presentation timeline is not contiguous")
    return [p["data_hash"] for p in ordered]


def _lookup(blob: Path, proof: Path, recipe: dict) -> str:
    if not blob.is_file() or not proof.is_file():
        return "miss"
    try:
        record = film.load_json(proof)
        if record["recipe"] == recipe and record["sha256"] == film.sha256(blob):
            return "reuse"
    except (KeyError, TypeError, ValueError, OSError):
        pass
    return "rejected"


def render_picture(
    cache: Path, output: Path, spec: Picture, shots: Sequence[Shot],
    rgb: Callable[[Shot, int], object], *, renderer: Mapping[str, Path], environment: dict,
) -> dict:
    """Encode misses, verify hits, then stream-copy the ordered shots into output.

    The cache is private to the producing workstation. Receipts protect against
    stale or damaged files. They do not authenticate an untrusted shared cache.
    """
    start_time = time.monotonic()
    if not shots or len({s.name for s in shots}) != len(shots):
        raise ValueError("provide a nonempty list of uniquely named shots")
    if not renderer or not environment:
        raise ValueError("declare the renderer files and runtime identity")
    if not (spec.width > 0 and spec.height > 0 and spec.width % 2 == spec.height % 2 == 0
            and isinstance(spec.fps, int) and spec.fps > 0 and spec.max_kbps > 0):
        raise ValueError("expected even dimensions and positive integer fps and bitrate")
    if any(not s.name or not isinstance(s.frames, int) or s.frames < 3 for s in shots):
        raise ValueError("give each closed GOP a name and at least three frames")
    if output.suffix.lower() != ".mp4":
        raise ValueError("the silent master must be an MP4")
    cache.mkdir(parents=True, exist_ok=True)
    output.parent.mkdir(parents=True, exist_ok=True)
    binaries = {"adapter": Path(__file__), "encoder": Path(shutil.which("ffmpeg") or "ffmpeg")}
    engine = {
        "tools": _inputs(binaries),
        "ffmpeg": film.run(["ffmpeg", "-version"], capture=True).stdout,
        "environment": environment, "renderer": _inputs(renderer), "picture": asdict(spec),
    }
    initial_engine = _fingerprint(engine)
    dependencies = {p for s in shots for p in s.sources.values()}
    if output.resolve() in {p.resolve() for p in [*dependencies, *renderer.values()]}:
        raise ValueError("the master cannot overwrite an input")
    digests = {p: film.sha256(p) for p in dependencies}
    recipes = []
    total = 0
    for shot in shots:
        recipe = {
            "engine": initial_engine, "name": shot.name, "frames": shot.frames, "first": total,
            "sources": {k: digests[p] for k, p in shot.sources.items()}, "settings": shot.settings,
        }
        recipes.append(json.loads(json.dumps(recipe, allow_nan=False)))
        total += shot.frames
    rows = []
    listing = []
    with tempfile.TemporaryDirectory(dir=cache) as scratch:
        stage = Path(scratch)
        pending = []
        for shot, recipe in zip(shots, recipes):
            t0 = time.monotonic()
            key = _fingerprint(recipe)
            blob, proof = cache / f"{key}.mp4", cache / f"{key}.json"
            action = _lookup(blob, proof, recipe)
            if action != "reuse":
                blob = stage / blob.name
                _encode(blob, spec, shot, recipe["first"], rgb)
                _packets(blob, spec, shot.frames)
                pending.append((blob, proof, recipe))
            # Only hex object names appear inside the concat demuxer's file list.
            local = stage / blob.name
            if local != blob:
                os.link(blob, local)
            listing += [f"file {local.name}", f"duration {shot.frames / spec.fps:.9f}"]
            rows.append({
                **recipe, "key": key, "action": action, "sha256": film.sha256(blob),
                "wall_s": round(time.monotonic() - t0, 6),
            })
        join = time.monotonic()
        concat = stage / "shots.txt"
        concat.write_text("\n".join(listing) + "\n", encoding="ascii")
        with tempfile.TemporaryDirectory(dir=output.parent) as final:
            master = Path(final) / output.name
            film.run([
                "ffmpeg", "-nostdin", "-v", "error", "-f", "concat", "-safe", "1",
                "-i", concat, "-map", "0:v:0", "-c:v", "copy", "-an", "-movflags", "+faststart",
                "-video_track_timescale", str(1000 * spec.fps), master,
            ], capture=True)
            packets = _packets(master, spec, total)
            for row in rows:
                offset = row["first"]
                row["packet_sha256"] = _fingerprint(packets[offset:offset + row["frames"]])
            if (any(digests[p] != film.sha256(p) for p in dependencies)
                    or _inputs(renderer) != engine["renderer"] or _inputs(binaries) != engine["tools"]
                    or _fingerprint(engine) != initial_engine
                    or any(_fingerprint(s.settings) != _fingerprint(r["settings"]) for s, r in zip(shots, recipes))):
                raise film.FilmError("source changed while encoding, leaving the old master intact")
            for blob, proof, recipe in pending:
                digest = film.sha256(blob)
                blob.replace(cache / blob.name)
                receipt = stage / proof.name
                film.write_json(receipt, {"recipe": recipe, "sha256": digest})
                receipt.replace(proof)
            master.replace(output)
    return {
        "schema": "vrooli.media.shot-render/v1",
        "finished_at": film.utc_now(), "wall_s": round(time.monotonic() - start_time, 6),
        "join_s": round(time.monotonic() - join, 6),
        "engine": engine, "frames": total, "output": str(output), "sha256": film.sha256(output),
        "shots": rows, "counts": dict(collections.Counter(row["action"] for row in rows)),
        "encoded_frames": sum(r["frames"] for r in rows if r["action"] != "reuse"),
    }
