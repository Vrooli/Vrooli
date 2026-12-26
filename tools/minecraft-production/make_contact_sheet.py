#!/usr/bin/env python3
"""Extract and visually review a six-shot contact sheet under CPU disk admission."""

import argparse
import hashlib
import json
from pathlib import Path
import subprocess
import time

from PIL import Image, ImageDraw, ImageFont


CLIPS = ("01-gap-wide", "02-west-signal", "03-east-answer", "04-path-reveal", "05-crossing", "06-together")


def process_start():
    return Path("/proc/self/stat").read_text().rsplit(")", 1)[1].split()[19]


def wait_for_file(path, label, timeout=900):
    deadline = time.monotonic() + timeout
    while not path.exists() and time.monotonic() < deadline:
        time.sleep(0.5)
    if not path.exists():
        raise TimeoutError(f"Timed out waiting for {label}: {path}")


def generate(take, output, frames_per_shot=1):
    output.mkdir(parents=True, exist_ok=True)
    samples = []
    for clip in CLIPS:
        video = take / f"{clip}.mp4"
        if not video.is_file():
            raise FileNotFoundError(f"Missing shot: {video}")
        duration = float(subprocess.check_output([
            "ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", str(video)
        ], text=True).strip())
        if frames_per_shot == 1:
            sample_times = [min(1.5, duration / 2)]
        else:
            sample_times = [min(0.25, duration / 4), duration / 2, max(duration - 0.25, duration / 2)]
        frames = []
        for sample_index, time_s in enumerate(sample_times, 1):
            suffix = "" if frames_per_shot == 1 else f"-{sample_index:02d}"
            frame_path = output / f"{clip}{suffix}.jpg"
            if frame_path.is_file():
                try:
                    with Image.open(frame_path) as existing:
                        existing.verify()
                except Exception:
                    frame_path.unlink()
            if not frame_path.is_file():
                subprocess.run([
                    "ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "error", "-y", "-ss", str(time_s),
                    "-i", str(video), "-frames:v", "1", "-vf", "scale=360:640:flags=lanczos",
                    "-q:v", "3", str(frame_path),
                ], check=True, timeout=60)
            frame_info = {"path": frame_path, "time_s": time_s,
                          "sha256": hashlib.sha256(frame_path.read_bytes()).hexdigest()}
            frames.append(frame_info)
        samples.append({"clip": clip, "duration_s": duration,
                        "video_sha256": hashlib.sha256(video.read_bytes()).hexdigest(), "frames": frames})
    font = ImageFont.load_default()
    cell_w, frame_h, label_h, cols = 360 * frames_per_shot, 640, 42, 3
    sheet = Image.new("RGB", (cell_w * cols, (frame_h + label_h) * 2), (20, 23, 30))
    draw = ImageDraw.Draw(sheet)
    for i, item in enumerate(samples):
        col, row = i % cols, i // cols
        x, y = col * cell_w, row * (frame_h + label_h)
        for frame_i, frame_info in enumerate(item["frames"]):
            fx = x + frame_i * 360
            draw.text((fx + 8, y + 8), f"{i+1:02d} {item['clip']} {frame_info['time_s']:.2f}s",
                      font=font, fill=(255, 255, 255))
            with Image.open(frame_info["path"]) as im:
                sheet.paste(im.convert("RGB"), (fx, y + label_h))
    target = output / ("contact-sheet.jpg" if frames_per_shot == 1 else "motion-sheet.jpg")
    sheet.save(target, quality=91, optimize=True)
    manifest = {
        "schema": "vrooli.av8.contact-sheet/v1", "take": str(take), "output": target.name,
        "output_sha256": hashlib.sha256(target.read_bytes()).hexdigest(),
        "dimensions": list(sheet.size), "frames_per_shot": frames_per_shot,
        "permitted_use": "local-research-only",
        "samples": [{"clip":item["clip"],"duration_s":item["duration_s"],
                     "video_sha256":item["video_sha256"],
                     "frames":[{"path":frame["path"].name,"time_s":frame["time_s"],"sha256":frame["sha256"]}
                               for frame in item["frames"]]} for item in samples],
        "review_status": "generated; human visual inspection pending"
    }
    (output / "contact-sheet.json").write_text(json.dumps(manifest, indent=2) + "\n")
    return target, manifest


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--take", type=Path, required=True)
    parser.add_argument("--await-admission", action="store_true")
    parser.add_argument("--frames-per-shot", type=int, choices=(1,3), default=1,
                        help="Use midpoint samples (1) or start/middle/end samples (3)")
    parser.add_argument("--lease-file", type=Path, default=Path("/tmp/av8-take07-review-disk.lease"))
    parser.add_argument("--review-complete-file", type=Path)
    args = parser.parse_args()
    take = args.take.resolve()
    output = take / "review"
    args.review_complete_file = args.review_complete_file or (output / "review-complete.signal")
    if args.await_admission:
        print(json.dumps({"pid":__import__("os").getpid(), "process_start":process_start(),
                          "lease_file":str(args.lease_file), "take":str(take), "output":str(output)}), flush=True)
        wait_for_file(args.lease_file, "disk lease")
    if args.lease_file.exists():
        try:
            target, manifest = generate(take, output, args.frames_per_shot)
            print(json.dumps({"status":"contact_sheet_ready","path":str(target),
                              "sha256":manifest["output_sha256"]}), flush=True)
            wait_for_file(args.review_complete_file, "visual review completion")
        finally:
            subprocess.run(["vrooli", "capacity", "disk-complete", "--lease-file", str(args.lease_file),
                            "--cleanup-verified"], check=True)
    else:
        raise RuntimeError("No disk lease was granted; no contact-sheet files were written")


if __name__ == "__main__":
    main()
