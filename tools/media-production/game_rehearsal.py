"""Compare a reference still with selected action frames and locate voice pauses or motion stalls."""
import argparse
import io
import json
import math
from pathlib import Path
import re
import subprocess

from PIL import Image, ImageDraw, ImageOps


def pauses(stem):
    """Low-level intervals in isolated dialogue, including head and tail silence."""
    log = subprocess.run([
        "ffmpeg", "-nostdin", "-hide_banner", "-i", str(stem), "-map", "0:a:0",
        "-af", "silencedetect=noise=-35dB:d=0.18", "-f", "null", "-"
    ], check=True, capture_output=True, text=True).stderr
    return [{"start": round(float(end) - float(duration), 3),
             "end": float(end), "duration": float(duration)}
            for end, duration in re.findall(
                r"silence_end: (\S+) \| silence_duration: (\S+)", log)]


def cadence(take):
    """Estimate changed frames from mean absolute luma differences on a proxy."""
    data = subprocess.check_output([
        "ffmpeg", "-nostdin", "-v", "error", "-i", str(take), "-an",
        "-vf", "scale=160:-2,format=yuv420p,signalstats,metadata=print:key=lavfi.signalstats.YDIF:file=-",
        "-f", "null", "-"
    ], text=True)
    samples = [(float(t), float(delta)) for t, delta in re.findall(
        r"pts_time:(\S+)\s+lavfi.signalstats.YDIF=(\S+)", data)]
    if len(samples) < 2 or samples[-1][0] <= samples[0][0]:
        raise ValueError("Need at least two timestamped frames")
    elapsed = samples[-1][0] - samples[0][0]
    changes = [t for t, delta in samples[1:] if delta >= 0.5]
    edges = [samples[0][0], *changes, samples[-1][0]]
    intervals = sorted(((b - a, a) for a, b in zip(edges, edges[1:])), reverse=True)
    return {"decoded_fps": round((len(samples) - 1) / elapsed, 2),
            "changes_per_second": round(len(changes) / elapsed, 2),
            "inspect": [{"start": round(a, 3), "seconds": round(d, 3)}
                        for d, a in intervals[:5] if d >= 0.15]}


def compare(reference, take, times):
    if not 1 <= len(times) <= 5 or any(t < 0 or not math.isfinite(t) for t in times):
        raise ValueError("Choose one to five nonnegative frame times in seconds")
    sheet = Image.new("RGB", (320 * (1 + len(times)), 600), "#141414")
    draw = ImageDraw.Draw(sheet)

    def place(source, index, label):
        with Image.open(source) as image:
            thumbnail = ImageOps.contain(image.convert("RGB"), (316, 568))
            x = 320 * index
            sheet.paste(thumbnail, (x + (320 - thumbnail.width) // 2,
                                    (568 - thumbnail.height) // 2))
            draw.text((x + 10, 576), label, fill="white")

    place(reference, 0, "Reference")
    for i, t in enumerate(times, 1):
        frame = subprocess.check_output([
            "ffmpeg", "-nostdin", "-v", "error", "-ss", str(t), "-i", str(take),
            "-frames:v", "1", "-f", "image2pipe", "-vcodec", "png", "-"
        ])
        if not frame:
            raise ValueError(f"No frame available at {t}s")
        place(io.BytesIO(frame), i, f"Take at {t}s")
    return sheet


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    motion = commands.add_parser("cadence")
    motion.add_argument("take", type=Path)
    voice = commands.add_parser("pauses")
    voice.add_argument("stem", type=Path)
    frames = commands.add_parser("compare")
    frames.add_argument("reference", type=Path)
    frames.add_argument("take", type=Path)
    frames.add_argument("output", type=Path)
    frames.add_argument("times", nargs="+", type=float)
    args = parser.parse_args()
    if args.command == "cadence":
        print(json.dumps(cadence(args.take), indent=2))
    elif args.command == "pauses":
        print(json.dumps(pauses(args.stem), indent=2))
    else:
        compare(args.reference, args.take, args.times).save(args.output)
