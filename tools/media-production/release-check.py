#!/usr/bin/env python3
"""Verify the local deliverables in a vertical short's publish manifest."""

import argparse
import json
import re
import subprocess
import sys
from decimal import Decimal, InvalidOperation
from fractions import Fraction
from pathlib import Path

TIMECODE = r"(\d{2,}:[0-5]\d:[0-5]\d,\d{3})"
CUE_TIMING = re.compile(rf"{TIMECODE}[ \t]+-->[ \t]+{TIMECODE}(?:[ \t]+.*)?")


def run_tool(*args):
    result = subprocess.run(args, capture_output=True, text=True)
    if result.returncode:
        raise ValueError(result.stderr.strip() or f"{args[0]} exited {result.returncode}")
    return result.stdout


def probe(path):
    return json.loads(run_tool(
        "ffprobe", "-v", "error", "-show_streams", "-show_format", "-of", "json", str(path),
    ))


def decode(path, *streams):
    maps = [arg for stream in streams for arg in ("-map", stream)]
    run_tool(
        "ffmpeg", "-nostdin", "-v", "error", "-xerror", "-abort_on", "empty_output_stream",
        "-i", str(path), *maps, "-f", "null", "-",
    )


def seconds(value):
    try:
        time = Decimal(str(value))
    except InvalidOperation:
        raise ValueError(f"invalid time {value!r}") from None
    if not time.is_finite():
        raise ValueError(f"invalid time {value!r}")
    return time


def video_duration(path):
    metadata = probe(path)
    video = next((stream for stream in metadata["streams"]
                  if stream["codec_type"] == "video"
                  and not stream.get("disposition", {}).get("attached_pic")), {})
    audio = next((stream for stream in metadata["streams"] if stream["codec_type"] == "audio"), {})
    if video.get("codec_name") != "h264" or audio.get("codec_name") != "aac":
        raise ValueError("expected H.264 video and AAC audio")

    display_ratio = Fraction(video["width"], video["height"])
    sar = video.get("sample_aspect_ratio", "N/A")
    if sar not in ("N/A", "0:1"):
        display_ratio *= Fraction(sar.replace(":", "/"))
    rotation = next((side["rotation"] for side in video.get("side_data_list", [])
                     if "rotation" in side), 0)
    if rotation % 180 == 90:
        display_ratio = 1 / display_ratio
    if display_ratio != Fraction(9, 16) or rotation % 90:
        raise ValueError("expected a 9:16 display aspect ratio")

    duration = seconds(video.get("duration", metadata["format"].get("duration")))
    if duration <= 0:
        raise ValueError("expected a positive video duration")
    decode(path, f'0:{video["index"]}', f'0:{audio["index"]}')
    return duration


def caption_time(value):
    hours, minutes, seconds_and_ms = value.split(":")
    return Decimal(int(hours) * 3600 + int(minutes) * 60) + Decimal(seconds_and_ms.replace(",", "."))


def caption_end(path):
    content = path.read_text(encoding="utf-8-sig").strip()
    latest = Decimal(0)
    for number, cue in enumerate(re.split(r"\n(?:[ \t]*\n)+", content), 1):
        lines = cue.splitlines()
        if len(lines) < 3 or not lines[0].strip().isdigit():
            raise ValueError(f"cue {number}: expected cue index, timing and text")
        timing = CUE_TIMING.fullmatch(lines[1].strip())
        if timing is None:
            raise ValueError(f"cue {number}: invalid SRT timing")
        start, end = map(caption_time, timing.groups())
        if start >= end:
            raise ValueError(f"cue {number}: end must follow start")
        latest = max(latest, end)
    return latest


def check_cover(path):
    with path.open("rb") as source:
        if source.read(2) != b"\xff\xd8":
            raise ValueError("expected a JPEG")
    decode(path, "0:v:0")


def local_file(directory, value):
    if not isinstance(value, str) or not value.strip():
        raise ValueError("expected a path relative to publish.json")
    relative = Path(value)
    path = (directory / relative).resolve()
    if relative.is_absolute() or not path.is_relative_to(directory) or not path.is_file():
        raise ValueError(f"expected an existing local file in the release directory: {value!r}")
    return path


def verify(manifest):
    directory = manifest.resolve().parent
    publish = json.loads(manifest.read_text(encoding="utf-8"))
    platforms = publish.get("platforms") if isinstance(publish, dict) else None
    if not isinstance(platforms, dict) or not platforms:
        raise ValueError("expected a nonempty platforms object")
    videos, captions, covers = {}, {}, set()
    receipt = {}
    for platform, delivery in platforms.items():
        try:
            if not isinstance(delivery, dict):
                raise ValueError("expected a platform delivery object")
            video = local_file(directory, delivery.get("video"))
            if video not in videos:
                try:
                    videos[video] = video_duration(video)
                except ValueError as error:
                    raise ValueError(f"{video.name}: {error}") from error
            duration = videos[video]
            subtitle = delivery.get("captions")
            if subtitle != "burned-in":
                srt = local_file(directory, subtitle)
                if srt.suffix.lower() != ".srt":
                    raise ValueError(f"{subtitle}: expected SRT captions")
                if srt not in captions:
                    try:
                        captions[srt] = caption_end(srt)
                    except ValueError as error:
                        raise ValueError(f"{subtitle}: {error}") from error
                if captions[srt] > duration:
                    raise ValueError(f"{subtitle} ends at {captions[srt]}s after video ends at {duration}s")
            for field in ("cover", "cover_concept"):
                if field in delivery:
                    cover = local_file(directory, delivery[field])
                    if cover not in covers:
                        try:
                            check_cover(cover)
                        except ValueError as error:
                            raise ValueError(f"{delivery[field]}: {error}") from error
                        covers.add(cover)
            if "select_cover_in_video_at_seconds" in delivery:
                timestamp = seconds(delivery["select_cover_in_video_at_seconds"])
                if not 0 <= timestamp < duration:
                    raise ValueError(f"cover frame {timestamp}s outside video interval [0, {duration})")
            receipt[platform] = {"video": delivery["video"], "duration_seconds": str(duration)}
        except (OSError, ValueError) as error:
            raise ValueError(f"{platform}: {error}") from error
    return {"status": "passed", "platforms": receipt, "decoded_videos": len(videos),
            "checked_srt_files": len(captions), "decoded_covers": len(covers)}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("publish_manifest", type=Path)
    args = parser.parse_args()
    try:
        print(json.dumps(verify(args.publish_manifest), indent=2))
    except (OSError, ValueError) as error:
        print(f"release-check: {error}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
