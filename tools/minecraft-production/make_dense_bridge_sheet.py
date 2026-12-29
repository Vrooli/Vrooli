#!/usr/bin/env python3
"""Create dense CPU contact sheets for exact AV8 bridge clips under disk admission."""
import argparse
import hashlib
import json
import math
import os
from pathlib import Path
import subprocess
import sys
import time

from PIL import Image, ImageDraw, ImageFont

RUN = Path(os.environ.get(
    "AV8_EVIDENCE_ROOT",
    Path.home() / ".vrooli/research/topics/ai-video-production-and-funnels/runs/video-and-book-production-20261202/av8/evidence",
)).resolve()
CLIPS = {"04-path-reveal", "05-crossing", "06-together"}
WIDTH, HEIGHT, LABEL = 240, 427, 24


def sha256(path):
    h = hashlib.sha256()
    with path.open("rb") as f:
        for block in iter(lambda: f.read(1024 * 1024), b""):
            h.update(block)
    return h.hexdigest()


def start_tick():
    return Path("/proc/self/stat").read_text().rsplit(")", 1)[1].split()[19]


def wait_for(path, timeout):
    deadline = time.monotonic() + timeout
    while not path.exists() and time.monotonic() < deadline:
        time.sleep(0.5)
    if not path.exists():
        raise TimeoutError(f"Admission/review signal not received within {timeout}s: {path}")


def probe(path):
    data = json.loads(subprocess.check_output([
        "ffprobe", "-v", "error", "-show_entries", "format=duration:stream=width,height,r_frame_rate",
        "-of", "json", str(path)
    ], text=True))
    return float(data["format"]["duration"]), data["streams"][0]


def frames_at_rate(video, fps):
    cmd = ["ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "error", "-i", str(video),
           "-vf", f"fps={fps},scale={WIDTH}:{HEIGHT}:flags=lanczos,format=rgb24",
           "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1"]
    proc = subprocess.Popen(cmd, stdout=subprocess.PIPE)
    frame_bytes = WIDTH * HEIGHT * 3
    frames = []
    try:
        while True:
            data = proc.stdout.read(frame_bytes)
            if not data:
                break
            if len(data) != frame_bytes:
                raise RuntimeError(f"Truncated raw frame from {video}")
            frames.append(Image.frombytes("RGB", (WIDTH, HEIGHT), data))
        result = proc.wait(timeout=180)
        if result:
            raise subprocess.CalledProcessError(result, cmd)
    finally:
        if proc.stdout:
            proc.stdout.close()
        if proc.poll() is None:
            proc.kill()
            proc.wait()
    return frames


def make_sheet(clip, frames, fps, target):
    cols = 6
    rows = math.ceil(len(frames) / cols)
    panel = Image.new("RGB", (cols * WIDTH, rows * (HEIGHT + LABEL)), (20, 23, 30))
    draw = ImageDraw.Draw(panel)
    font = ImageFont.load_default()
    for idx, frame in enumerate(frames):
        col, row = idx % cols, idx // cols
        x, y = col * WIDTH, row * (HEIGHT + LABEL)
        draw.text((x + 6, y + 5), f"{clip} {idx / fps:.2f}s", font=font, fill=(255, 255, 255))
        panel.paste(frame, (x, y + LABEL))
    panel.save(target, quality=90, optimize=True)
    return panel.size


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--take", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--clip", action="append", choices=sorted(CLIPS), default=[])
    parser.add_argument("--fps", type=int, default=4)
    parser.add_argument("--await-admission", action="store_true")
    parser.add_argument("--lease-file", type=Path, default=Path("/tmp/av8-dense-review-disk.lease"))
    parser.add_argument("--timeout-seconds", type=int, default=3600)
    args = parser.parse_args()
    take, output = args.take.resolve(), args.output.resolve()
    clips = args.clip or ["04-path-reveal", "05-crossing", "06-together"]
    if not take.is_relative_to(RUN) or not output.is_relative_to(RUN):
        raise ValueError("Take and output must be inside AV8 evidence")
    if args.fps < 1 or args.fps > 8 or args.timeout_seconds <= 0:
        raise ValueError("fps must be 1–8 and timeout must be positive")
    if output.exists() and any(output.iterdir()):
        raise FileExistsError(f"Refusing to overwrite evidence: {output}")
    for clip in clips:
        if not (take / f"{clip}.mp4").is_file():
            raise FileNotFoundError(take / f"{clip}.mp4")
    if args.await_admission:
        print(json.dumps({"pid": os.getpid(), "process_start": start_tick(),
                          "take": str(take), "output": str(output),
                          "lease_file": str(args.lease_file), "fps": args.fps,
                          "clips": clips}), flush=True)
        wait_for(args.lease_file, args.timeout_seconds)
    if not args.lease_file.exists():
        raise RuntimeError("A fresh disk lease is required; no review output was written")
    manifest = {"schema":"vrooli.av8.dense-motion-sheet/v1", "take":str(take),
                "fps":args.fps, "clips":[], "permitted_use":"local-research-only",
                "review_status":"generated; visual interpretation pending"}
    review_signal = output / "review-complete.signal"
    try:
        output.mkdir(parents=True, exist_ok=True)
        for clip in clips:
            video = take / f"{clip}.mp4"
            duration, stream = probe(video)
            frames = frames_at_rate(video, args.fps)
            target = output / f"{clip}-dense-{args.fps}fps.jpg"
            dimensions = make_sheet(clip, frames, args.fps, target)
            manifest["clips"].append({"clip":clip, "duration_s":duration,
                "source_sha256":sha256(video), "width":stream["width"],
                "height":stream["height"], "frame_rate":stream["r_frame_rate"],
                "sample_count":len(frames), "sample_times_s":[round(i/args.fps,3) for i in range(len(frames))],
                "sheet":target.name, "sheet_sha256":sha256(target), "sheet_dimensions":dimensions})
        (output / "dense-motion.json").write_text(json.dumps(manifest, indent=2) + "\n")
        print(json.dumps({"status":"sheets_ready", "output":str(output),
                          "sheet_count":len(manifest["clips"]),
                          "samples":sum(x["sample_count"] for x in manifest["clips"])}), flush=True)
        wait_for(review_signal, args.timeout_seconds)
    finally:
        subprocess.run(["vrooli","capacity","disk-complete","--lease-file",str(args.lease_file),
                        "--cleanup-verified"], check=True)


if __name__ == "__main__":
    main()
