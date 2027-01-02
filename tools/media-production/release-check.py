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


def video_duration(path, expected_aspect=Fraction(9, 16)):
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
    if display_ratio != expected_aspect or rotation % 90:
        raise ValueError(f"expected a {expected_aspect.numerator}:{expected_aspect.denominator} display aspect ratio")

    duration = seconds(video.get("duration", metadata["format"].get("duration")))
    if duration <= 0:
        raise ValueError("expected a positive video duration")
    decode(path, f'0:{video["index"]}', f'0:{audio["index"]}')
    return duration


def check_picture_motion(path, maximum_hold):
    """Reject a near-static hold longer than the delivery's allowed interval."""
    if maximum_hold <= 0:
        raise ValueError("max_picture_hold_seconds must be positive")
    metadata = run_tool(
        "ffmpeg", "-nostdin", "-v", "error", "-xerror", "-i", str(path),
        "-map", "0:v:0", "-an",
        "-vf", f"freezedetect=n=-55dB:d={maximum_hold},metadata=mode=print:file=-",
        "-f", "null", "-",
    )
    # freeze_start is emitted even when the hold continues to end of file.
    if match := re.search(r"lavfi\.freezedetect\.freeze_start=(\S+)", metadata):
        raise ValueError(f"near-static picture starts at {match[1]}s and reaches {maximum_hold}s")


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


def check_audio(path, minimum_voice_lufs, maximum_peak_dbtp):
    """Measure integrated loudness and peak; measurements do not replace listening."""
    # FFmpeg prints the final ebur128 summary to stderr.
    completed = subprocess.run(["ffmpeg", "-nostats", "-hide_banner", "-i", str(path), "-map", "0:a:0",
                                "-af", "ebur128=peak=true", "-f", "null", "-"],
                               capture_output=True, text=True)
    if completed.returncode:
        raise ValueError(completed.stderr.strip() or "audio measurement failed")
    summary = completed.stderr[completed.stderr.rfind("Summary:"):]
    loudness = re.search(r"I:\s*(-?[\d.]+) LUFS", summary)
    peak = re.search(r"Peak:\s*(-?[\d.]+) dBFS", summary[summary.find("True peak"):])
    if not loudness or not peak:
        raise ValueError("could not read integrated loudness and true peak")
    lufs, dbtp = float(loudness.group(1)), float(peak.group(1))
    if lufs < minimum_voice_lufs:
        raise ValueError(f"integrated loudness {lufs:.1f} LUFS is below configured floor {minimum_voice_lufs:.1f}")
    if dbtp > maximum_peak_dbtp:
        raise ValueError(f"true peak {dbtp:.1f} dBFS exceeds configured ceiling {maximum_peak_dbtp:.1f}")
    return {"integrated_lufs": lufs, "true_peak_dbtp": dbtp}


def check_review_map(directory, value, duration):
    """Require an explicit, time-bounded creative review map for four story functions."""
    path = local_file(directory, value)
    data = json.loads(path.read_text(encoding="utf-8"))
    beats = data.get("beats") if isinstance(data, dict) else None
    required = {"hook", "mechanism", "proof", "payoff"}
    if not isinstance(beats, list):
        raise ValueError("review_map must contain a beats array")
    found, times = set(), set()
    for beat in beats:
        if not isinstance(beat, dict) or beat.get("role") not in required:
            raise ValueError("each review beat needs role hook, mechanism, proof, or payoff")
        role, at = beat["role"], seconds(beat.get("at"))
        if role in found:
            raise ValueError(f"duplicate review beat: {role}")
        if not 0 <= at < duration:
            raise ValueError(f"review beat {role} at {at}s falls outside the video")
        if at in times:
            raise ValueError(f"review beat {role} shares a timestamp with another beat")
        if not isinstance(beat.get("question"), str) or not beat["question"].strip():
            raise ValueError(f"review beat {role} needs a cold-viewer question")
        found.add(role)
        times.add(at)
    missing = sorted(required - found)
    if missing:
        raise ValueError("review_map is missing: " + ", ".join(missing))
    return {"file": str(value), "beats": len(beats), "roles": sorted(found)}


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
    videos, captions, covers, motion_checks = {}, {}, set(), set()
    receipt = {}
    for platform, delivery in platforms.items():
        try:
            if not isinstance(delivery, dict):
                raise ValueError("expected a platform delivery object")
            video = local_file(directory, delivery.get("video"))
            aspect_value = delivery.get("display_aspect", "9:16")
            if not isinstance(aspect_value, str) or not re.fullmatch(r"\d{1,4}:\d{1,4}", aspect_value):
                raise ValueError("display_aspect must be a width:height ratio such as 9:16 or 16:9")
            try:
                expected_aspect = Fraction(aspect_value.replace(":", "/"))
            except (ValueError, ZeroDivisionError):
                raise ValueError(f"invalid display_aspect: {aspect_value!r}") from None
            video_key = (video, expected_aspect)
            if video_key not in videos:
                try:
                    videos[video_key] = video_duration(video, expected_aspect)
                except ValueError as error:
                    raise ValueError(f"{video.name}: {error}") from error
            duration = videos[video_key]
            platform_receipt = {"video": delivery["video"], "duration_seconds": str(duration),
                                "display_aspect": aspect_value}
            if "min_integrated_lufs" in delivery or "max_true_peak_dbtp" in delivery:
                audio_result = check_audio(video,
                    float(delivery.get("min_integrated_lufs", -70)),
                    float(delivery.get("max_true_peak_dbtp", 0)))
                platform_receipt["audio"] = audio_result
            if "review_map" in delivery:
                platform_receipt["review_map"] = check_review_map(directory, delivery["review_map"], duration)
            if "max_picture_hold_seconds" in delivery:
                maximum_hold = seconds(delivery["max_picture_hold_seconds"])
                if (video, maximum_hold) not in motion_checks:
                    check_picture_motion(video, maximum_hold)
                    motion_checks.add((video, maximum_hold))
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
            receipt[platform] = platform_receipt
        except (OSError, ValueError) as error:
            raise ValueError(f"{platform}: {error}") from error
    return {"status": "passed", "platforms": receipt, "decoded_videos": len({video for video, _ in videos}),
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
