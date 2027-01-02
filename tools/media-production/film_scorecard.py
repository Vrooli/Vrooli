#!/usr/bin/env python3
"""Whole-film scorecard: measure one exact cut and build a cold-read packet for a critic who cannot watch it.

  build CUT OUT         measure the cut and write the scorecard folder OUT
  critic-brief OUT      print the brief for the critic agent that fills the critic section
  record OUT            validate the critic section and print the deliverable-records verdict command
"""

import argparse
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime
from difflib import SequenceMatcher
import hashlib
import importlib.util
import json
import math
import os
from pathlib import Path
import re
import shutil
import statistics
import subprocess
import sys
import tempfile
import time

from episode import file_hash
from narration import WHISPER_ENDPOINT, expand_numerals, heard_words, normalize, transcribe

SCHEMA = "vrooli.media.film-scorecard/v1"
REPO = Path(__file__).resolve().parents[2]
REVIEW_BRIEFS = REPO / "scenarios/research-desk/skills/research-coordination/templates/review-briefs.md"
DELIVERABLE_RECORDS = REPO / "tools/deliverable-records/deliverable_records.py"
BENCHMARK = Path("research/topics/ai-video-production-and-funnels/knowledge/VIDEO-QUALITY-BENCHMARK.md")

# Measurement thresholds. Each finding in the scorecard names the threshold it was measured against.
# Loudness, true peak and sentence reading speed come from templates/video/craft/.
def _craft_thresholds():
    try:
        targets = json.loads((REPO / "templates/video/craft/audio/targets.json").read_text())
        row = targets["destinations"][targets.get("default", "short_form")]
        reading = json.loads((REPO / "templates/video/craft/text/reading.json").read_text())
        return {
            "loudness_target_lufs": float(row["integrated_lufs"]),
            "loudness_tolerance_lu": float(row["tolerance_lu"]),
            "true_peak_max_dbtp": float(row["hard_peak_dbtp"]),
            "caption_cps_flag": float(reading["sentence"]["reading_speed_cps_adult"]),
        }
    except Exception:
        return {"loudness_target_lufs": -14.0, "loudness_tolerance_lu": 1.0,
                "true_peak_max_dbtp": -1.0, "caption_cps_flag": 17.0}


_CRAFT_THRESHOLDS = _craft_thresholds()
PROFILE = {
    "loudness_target_lufs": _CRAFT_THRESHOLDS["loudness_target_lufs"],
    "loudness_tolerance_lu": _CRAFT_THRESHOLDS["loudness_tolerance_lu"],
    "true_peak_max_dbtp": _CRAFT_THRESHOLDS["true_peak_max_dbtp"],
    "silence_floor_db": -50,
    "silence_min_s": 1.0,
    "internal_silence_flag_s": 2.0,
    "av_offset_flag_s": 0.04,
    "cut_threshold": 10.0,              # scdet scene score, 0-100
    "min_shot_s": 0.25,
    "long_shot_s": 6.0,
    "freeze_noise": 0.003,
    "freeze_min_s": 1.0,
    "black_min_s": 0.5,
    "motion_bins": ((0.02, "still"), (0.3, "low"), (1.0, "medium"), (math.inf, "high")),
    "stutter_share_flag": 0.1,
    "max_frames": 120,
    "min_floor_s": 2.0,
    "floor_frames_per_film": 60,        # a 10-minute film gets a frame at least every 10 s
    "merge_frames_s": 0.35,
    "caption_offset_flag_s": 0.3,
    "caption_cps_flag": _CRAFT_THRESHOLDS["caption_cps_flag"],
    "wer_flag": 0.05,
    "uncertain_word": 0.7,              # marked (?) in the transcript
    "motion_strips": 8,                 # the most animated seconds, each shown as 4 frames 1/3 s apart
    "motion_strip_s": 1.0,
}
COMMON_ASPECTS = [(16 / 9, "16:9"), (9 / 16, "9:16"), (4 / 3, "4:3"), (3 / 4, "3:4"), (1.0, "1:1"),
                  (4 / 5, "4:5"), (21 / 9, "21:9"), (2.39, "2.39:1")]
TEXT_SUBTITLES = {"mov_text", "subrip", "srt", "ass", "ssa", "webvtt", "text"}
# One judge id per critic brief and model (deliverable-records `judge`). Change it when the packet notes,
# the answer shape or the cold-viewer questions change, so calibration never carries over to a different brief.
CRITIC_BRIEF = "film-packet-v2"
SEVERITIES = ("critical", "major", "minor")
RESULTS = ("win", "lose", "tie")
COLD_QUESTIONS = {
    "promise": "After the first few seconds, what does this film promise, and why would you keep watching?",
    "changes": "What changes from beginning to end? Name the turns in order with timestamps.",
    "payoff": "What is the payoff at the end, and is it earned by what came before?",
    "explain": "Explain the film's central rule, mechanism, reveal or argument in your own words.",
    "audience": "Who is this for, and where would they watch it?",
}


class ScorecardError(Exception):
    pass


# ---------------------------------------------------------------- small helpers

def clock(seconds):
    minutes, rest = divmod(max(0.0, float(seconds)), 60)
    return f"{int(minutes)}:{rest:04.1f}"


def seconds_of(value):
    """Seconds from a number or an m:ss(.s) / h:mm:ss(.s) string."""
    if type(value) in (int, float) and math.isfinite(value):
        return float(value)
    if isinstance(value, str) and re.fullmatch(r"(\d+:){1,2}\d+(\.\d+)?", value.strip()):
        total = 0.0
        for part in value.strip().split(":"):
            total = total * 60 + float(part)
        return total
    raise ScorecardError(f"not a timestamp: {value!r}")


def run(command, **kwargs):
    return subprocess.run(command, capture_output=True, text=True, errors="replace", check=True, **kwargs)


def fraction(text):
    try:
        top, _, bottom = str(text).partition("/")
        value = float(top) / float(bottom or 1)
        return value if math.isfinite(value) and value > 0 else None
    except (ValueError, ZeroDivisionError):
        return None


def number(text):
    try:
        value = float(text)
        return round(value, 3) if math.isfinite(value) else None
    except (TypeError, ValueError):
        return None


def spans_overlap(spans, start, end):
    return sum(max(0.0, min(end, b) - max(start, a)) for a, b in spans)


# ---------------------------------------------------------------- format

def probe(cut):
    data = json.loads(run(["ffprobe", "-v", "error", "-show_format", "-show_streams", "-of", "json", str(cut)]).stdout)
    streams = data.get("streams", [])
    video = next((s for s in streams if s.get("codec_type") == "video"
                  and not s.get("disposition", {}).get("attached_pic")), None)
    if video is None:
        raise ScorecardError(f"{cut} has no video stream")
    audio = next((s for s in streams if s.get("codec_type") == "audio"), None)
    width, height = int(video["width"]), int(video["height"])
    rotation = next((abs(int(item.get("rotation", 0))) for item in video.get("side_data_list", [])
                     if "rotation" in item), 0)
    if rotation in (90, 270):
        width, height = height, width
    sar = fraction(video.get("sample_aspect_ratio", "1/1")) or 1.0
    display = width * sar / height
    divisor = math.gcd(round(width * sar), height) or 1
    aspect = f"{round(width * sar) // divisor}:{height // divisor}"
    nearest = min(COMMON_ASPECTS, key=lambda ratio: abs(display / ratio[0] - 1))
    if abs(display / nearest[0] - 1) < 0.01:
        aspect = nearest[1]
    avg, nominal = fraction(video.get("avg_frame_rate")), fraction(video.get("r_frame_rate"))
    duration = number(data.get("format", {}).get("duration")) or number(video.get("duration"))
    if not duration:
        raise ScorecardError(f"{cut} has no duration")
    out = {
        "duration_s": duration,
        "width": width, "height": height,
        "aspect": aspect,
        "display_aspect": round(display, 4),
        "fps": round(avg or nominal or 0, 3),
        "variable_frame_rate": bool(avg and nominal and abs(avg - nominal) > 0.01),
        "video_codec": video.get("codec_name"), "pixel_format": video.get("pix_fmt"),
        "bit_rate": int(data.get("format", {}).get("bit_rate") or 0) or None,
        "audio_codec": audio.get("codec_name") if audio else None,
        "audio_rate": int(audio.get("sample_rate") or 0) or None if audio else None,
        "audio_channels": audio.get("channels") if audio else None,
        "subtitle_streams": [s.get("codec_name") for s in streams if s.get("codec_type") == "subtitle"],
        "other_streams": [s.get("codec_name") or s.get("codec_type") for s in streams
                          if s.get("codec_type") in ("data", "attachment")],
    }
    if audio:
        start_gap = (number(audio.get("start_time")) or 0) - (number(video.get("start_time")) or 0)
        out["av_start_offset_s"] = round(start_gap, 3)
        lengths = [number(s.get("duration")) for s in (audio, video)]
        out["av_length_gap_s"] = round(lengths[0] - lengths[1], 3) if None not in lengths else None
    return out


# ---------------------------------------------------------------- sound

def sound(cut, duration):
    log = run(["ffmpeg", "-nostats", "-hide_banner", "-loglevel", "verbose", "-i", str(cut), "-map", "0:a:0", "-af",
               f"ebur128=peak=true:framelog=verbose,"
               f"silencedetect=n={PROFILE['silence_floor_db']}dB:d={PROFILE['silence_min_s']},"
               "astats=measure_perchannel=none", "-f", "null", "-"]).stderr
    summary = log[log.rfind("Summary:"):]

    def find(pattern, text):
        match = re.search(pattern, text)
        return None if not match or match.group(1) == "-inf" else number(match.group(1))

    silences, start = [], None
    for kind, value in re.findall(r"silence_(start|end): (-?[\d.]+)", log):
        if kind == "start":
            start = max(0.0, float(value))
        elif start is not None:
            silences.append([round(start, 2), round(float(value), 2)])
            start = None
    if start is not None:
        silences.append([round(start, 2), round(duration, 2)])
    peak = find(r"Peak level dB: (-?[\d.]+|-inf)", log)
    flat = find(r"Flat factor: ([\d.]+)", log) or 0.0
    peak_count = find(r"Peak count: ([\d.]+)", log) or 0
    internal = [s for s in silences if s[0] > 0.05 and s[1] < duration - 0.05]
    momentary = [(float(t), float(m)) for t, m in re.findall(r"t:\s*([\d.]+)\s+TARGET:\S+ LUFS\s+M:\s*(-?[\d.]+)", log)]
    return momentary, {
        "integrated_lufs": find(r"I:\s+(-?[\d.]+|-inf) LUFS", summary),
        "loudness_range_lu": find(r"LRA:\s+(-?[\d.]+) LU", summary),
        "true_peak_dbtp": find(r"Peak:\s+(-?[\d.]+|-inf) dBFS", summary[summary.find("True peak"):]),
        "sample_peak_dbfs": peak,
        "flat_factor": flat,
        "peak_count": int(peak_count),
        "clipped": bool(peak is not None and peak >= -0.1 and (flat > 0 or peak_count >= 4)),
        "silences": silences,
        "leading_silence_s": round(silences[0][1], 2) if silences and silences[0][0] <= 0.05 else 0.0,
        "trailing_silence_s": round(duration - silences[-1][0], 2) if silences and silences[-1][1] >= duration - 0.05 else 0.0,
        "longest_internal_silence_s": round(max((b - a for a, b in internal), default=0.0), 2),
    }


def sound_bed(momentary, words):
    """Momentary loudness (400 ms) while speaking against real pauses: is there a bed of music or ambience,
    and how far above it does the voice sit?"""
    if not momentary or not words:
        return None
    spans = [(w["start"] - 0.1, w["end"] + 0.3) for w in words]
    gaps = [(a["end"] + 0.4, b["start"] - 0.1) for a, b in zip(words, words[1:]) if b["start"] - a["end"] >= 0.8]
    gaps += [(0.5, words[0]["start"] - 0.1), (words[-1]["end"] + 0.4, momentary[-1][0])]
    inside = lambda t, ranges: any(a <= t <= b for a, b in ranges)
    voice = [m for t, m in momentary if inside(t, spans)]
    pauses = [m for t, m in momentary if inside(t, gaps)]
    floor = PROFILE["silence_floor_db"]
    voiced = statistics.median(voice) if voice else None
    sounding = [m for m in pauses if m > floor]
    bed = statistics.median(sounding) if sounding else None
    return {
        "speech_median_lufs": round(voiced, 1) if voiced is not None else None,
        "pause_s": round(len(pauses) / 10, 1),
        "pause_with_sound_share": round(len(sounding) / len(pauses), 2) if pauses else None,
        "pause_sound_median_lufs": round(bed, 1) if bed is not None else None,
        "speech_over_bed_lu": round(voiced - bed, 1) if voiced is not None and bed is not None else None,
    }


# ---------------------------------------------------------------- picture: cuts, motion, freezes

def picture(cut, duration):
    filters = (f"scale=256:-2,scdet=threshold={PROFILE['cut_threshold']},"
               f"blackdetect=d={PROFILE['black_min_s']}:pix_th=0.10,"
               f"freezedetect=n={PROFILE['freeze_noise']}:d={PROFILE['freeze_min_s']},metadata=mode=print")
    log = run(["ffmpeg", "-nostats", "-hide_banner", "-loglevel", "info", "-i", str(cut), "-map", "0:v:0",
               "-an", "-sn", "-dn", "-vf", filters, "-f", "null", "-"]).stderr
    frames, cuts, freezes, blacks, pending = [], [], [], [], {}
    for line in log.splitlines():
        body = line.split("] ", 1)[-1].strip()
        if body.startswith("frame:"):
            match = re.search(r"pts_time:(-?[\d.e+-]+)", body)
            frames.append([float(match.group(1)) if match else 0.0, 0.0, 0.0])
        elif body.startswith("lavfi.") and frames:
            key, _, value = body.partition("=")
            if key == "lavfi.scd.mafd":
                frames[-1][1] = float(value)
            elif key == "lavfi.scd.score":
                frames[-1][2] = float(value)
            elif key == "lavfi.scd.time":
                cuts.append(float(value))
            elif key in ("lavfi.freezedetect.freeze_start", "lavfi.black_start"):
                pending[key.rsplit("_", 1)[0]] = float(value)
            elif key in ("lavfi.freezedetect.freeze_end", "lavfi.black_end"):
                begin = pending.pop(key.rsplit("_", 1)[0], None)
                if begin is not None:
                    (freezes if "freeze" in key else blacks).append([round(begin, 2), round(float(value), 2)])
    for key, begin in pending.items():
        (freezes if "freeze" in key else blacks).append([round(begin, 2), round(duration, 2)])
    if not frames:
        raise ScorecardError("ffmpeg returned no frame measurements")
    freezes = [span for span in freezes if span[1] - span[0] >= PROFILE["freeze_min_s"]]
    blacks = [span for span in blacks if span[1] - span[0] >= PROFILE["black_min_s"]]
    bounds = [0.0]
    for at in sorted(cuts):
        if at - bounds[-1] >= PROFILE["min_shot_s"] and duration - at >= PROFILE["min_shot_s"]:
            bounds.append(at)
    bounds.append(duration)
    score_at = {round(t, 3): score for t, _, score in frames}
    shots, index = [], 0
    for number_, (start, end) in enumerate(zip(bounds, bounds[1:]), 1):
        values = []
        while index < len(frames) and frames[index][0] < end - 1e-6:
            if frames[index][0] > start + 1e-6:   # the first frame of a shot differs from the last shot
                values.append(frames[index][1])
            index += 1
        mean = statistics.fmean(values) if values else 0.0
        median = statistics.median(values) if values else 0.0
        moving = [v > 0.3 for v in values]
        stutter = sum(1 for i in range(1, len(values) - 1)
                      if values[i] < 0.02 and moving[i - 1] and moving[i + 1])
        spikes = sum(1 for v in values if v > max(1.0, 4 * median))
        label = next(name for limit, name in PROFILE["motion_bins"] if mean < limit)
        shots.append({
            "shot": number_, "start": round(start, 3), "end": round(end, 3), "length_s": round(end - start, 3),
            "cut_score": round(score_at.get(round(start, 3), 0.0), 2) if number_ > 1 else None,
            "motion_mean": round(mean, 3), "motion_p90": round(sorted(values)[int(0.9 * (len(values) - 1))], 3) if values else 0.0,
            "motion": label,
            "frozen_share": round(spans_overlap(freezes, start, end) / max(end - start, 1e-6), 2),
            "stutter_frames": stutter, "spike_frames": spikes, "frames": len(values) + 1,
        })
    lengths = [shot["length_s"] for shot in shots]
    longest = max(shots, key=lambda shot: shot["length_s"])
    return {
        "shots": shots,
        "cut_count": len(shots) - 1,
        "cuts_per_minute": round((len(shots) - 1) / duration * 60, 2),
        "median_shot_s": round(statistics.median(lengths), 2),
        "longest_shot": {"start": longest["start"], "length_s": longest["length_s"]},
        "motion_mean": round(statistics.fmean(v for _, v, _ in frames), 3),
        "frozen": freezes, "frozen_share": round(sum(b - a for a, b in freezes) / duration, 3),
        "black": blacks,
    }, frames


# ---------------------------------------------------------------- captions

def _read_text(path):
    raw = Path(path).read_bytes()
    for bom, codec in ((b"\xef\xbb\xbf", "utf-8-sig"), (b"\xff\xfe", "utf-16"), (b"\xfe\xff", "utf-16")):
        if raw.startswith(bom):
            return raw.decode(codec, errors="replace")
    return raw.decode("utf-8", errors="replace")


def _clean(text):
    text = re.sub(r"\{[^}]*\}", "", text)
    text = re.sub(r"</?[^>]{1,40}>", "", text)
    return re.sub(r"\s+", " ", text.replace("\\N", " ").replace("\\n", " ").replace("\\h", " ")).strip()


def parse_cues(text, kind):
    """Caption cues from SRT, WebVTT or ASS text. Never raises: odd blocks are counted and skipped."""
    cues, skipped = [], {}

    def skip(reason):
        skipped[reason] = skipped.get(reason, 0) + 1

    text = text.replace("\r\n", "\n").replace("\r", "\n").lstrip("\ufeff")
    if kind in ("ass", "ssa") or re.search(r"^\[Events\]", text, re.M):
        fields = None
        for line in text.split("\n"):
            if line.lower().startswith("format:") and fields is None and "start" in line.lower():
                fields = [f.strip().lower() for f in line.split(":", 1)[1].split(",")]
            elif line.startswith("Dialogue:"):
                names = fields or ["layer", "start", "end", "style", "name", "marginl", "marginr", "marginv", "effect", "text"]
                values = line.split(":", 1)[1].split(",", len(names) - 1)
                if len(values) != len(names):
                    skip("malformed dialogue line")
                    continue
                row = dict(zip(names, values))
                if re.search(r"\\p[1-9]", row.get("text", "")):
                    skip("vector drawing")
                    continue
                try:
                    start, end = seconds_of(row["start"].strip()), seconds_of(row["end"].strip())
                except (KeyError, ScorecardError):
                    skip("unreadable time")
                    continue
                body = _clean(row.get("text", ""))
                if body:
                    cues.append({"start": round(start, 3), "end": round(end, 3), "text": body})
                else:
                    skip("no text")
        return sorted(cues, key=lambda cue: cue["start"]), skipped
    stamp = r"((?:\d+:)?\d{1,2}:\d{2}[.,]\d{1,3})"
    for block in re.split(r"\n\s*\n", text):
        lines = [line for line in block.strip().split("\n") if line.strip()]
        if not lines or lines[0].startswith(("WEBVTT", "NOTE", "STYLE", "REGION")):
            continue
        position = next((i for i, line in enumerate(lines) if "-->" in line), None)
        match = re.search(stamp + r"\s*-->\s*" + stamp, lines[position]) if position is not None else None
        if not match:
            skip("no timing line")
            continue
        start, end = (seconds_of(value.replace(",", ".")) for value in match.groups())
        body = _clean(" ".join(lines[position + 1:]))
        if body:
            cues.append({"start": round(start, 3), "end": round(end, 3), "text": body})
        else:
            skip("no text")
    return sorted(cues, key=lambda cue: cue["start"]), skipped


def load_captions(cut, info, explicit=None):
    """The caption track: an explicit file, else the first embedded track, else a same-name sidecar."""
    if explicit:
        path = Path(explicit)
        return dict(source="file", name=path.name), *parse_cues(_read_text(path), path.suffix.lower().lstrip("."))
    if info["subtitle_streams"]:
        codec = info["subtitle_streams"][0]
        if codec not in TEXT_SUBTITLES:
            return dict(source="embedded", codec=codec, unknown=f"image-based subtitle codec {codec} has no text"), [], {}
        try:
            text = run(["ffmpeg", "-v", "error", "-i", str(cut), "-map", "0:s:0", "-c:s", "srt", "-f", "srt", "-"]).stdout
        except subprocess.CalledProcessError as exc:
            return dict(source="embedded", codec=codec, unknown=f"ffmpeg could not extract it: {exc.stderr.strip()[-200:]}"), [], {}
        return dict(source="embedded", codec=codec), *parse_cues(text, "srt")
    for suffix in (".srt", ".vtt", ".ass", ".ssa"):
        sidecar = Path(cut).with_suffix(suffix)
        if sidecar.is_file():
            return dict(source="sidecar", name=sidecar.name), *parse_cues(_read_text(sidecar), suffix[1:])
    return None, [], {}


def caption_checks(cues, words, duration):
    out = {"cues": len(cues)}
    if not cues:
        return out
    overlaps = sum(1 for a, b in zip(cues, cues[1:]) if b["start"] < a["end"] - 0.01)
    beyond = [cue for cue in cues if cue["end"] > duration + 0.05 or cue["start"] < 0]
    fast = [cue for cue in cues if len(cue["text"]) / max(cue["end"] - cue["start"], 0.05) > PROFILE["caption_cps_flag"]]
    out.update(first_at=cues[0]["start"], last_end=cues[-1]["end"], overlaps=overlaps,
               outside_film=len(beyond), too_fast=[{"at": c["start"], "text": c["text"][:60]} for c in fast[:8]],
               too_fast_count=len(fast))
    if not words:
        out["speech_timing"] = "unknown: no transcript"
        return out
    caption_words = []
    for index, cue in enumerate(cues):
        spoken = [normalize(w) for w in cue["text"].split()]
        caption_words += [(index, position, w) for position, w in enumerate(w for w in spoken if w)]
    heard = [normalize(word["word"]) for word in words]
    matcher = SequenceMatcher(a=[w for _, _, w in caption_words], b=heard, autojunk=False)
    opening, heard_cues, covered = {}, set(), set()
    for block in matcher.get_matching_blocks():
        for k in range(block.size):
            cue_index, position, _ = caption_words[block.a + k]
            heard_cues.add(cue_index)
            covered.add(block.b + k)
            if position == 0:
                opening[cue_index] = words[block.b + k]
    offsets, early, late, unheard = [], [], [], []
    for index, cue in enumerate(cues):
        if index not in heard_cues:
            unheard.append({"at": cue["start"], "text": cue["text"][:60]})
        word = opening.get(index)
        if word is None:
            continue
        offset = cue["start"] - word["start"]
        offsets.append(abs(offset))
        if offset < -PROFILE["caption_offset_flag_s"]:
            early.append({"at": cue["start"], "by_s": round(-offset, 2), "text": cue["text"][:60]})
        elif offset > PROFILE["caption_offset_flag_s"]:
            late.append({"at": cue["start"], "by_s": round(offset, 2), "text": cue["text"][:60]})
    out["speech_timing"] = {
        "text_agreement": round(matcher.ratio(), 3),
        "median_start_offset_s": round(statistics.median(offsets), 3) if offsets else None,
        "early": early[:8], "early_count": len(early), "late": late[:8], "late_count": len(late),
        "cues_not_heard": unheard[:8], "cues_not_heard_count": len(unheard),
        "speech_words_uncaptioned_share": round(1 - len(covered) / len(heard), 3) if heard else None,
    }
    return out


# ---------------------------------------------------------------- speech

def script_lines(path):
    """Spoken lines from a script: Markdown table column or paragraphs, JSON beats, captions or plain text."""
    path = Path(path)
    text = _read_text(path)
    suffix = path.suffix.lower()
    if suffix in (".srt", ".vtt", ".ass", ".ssa"):
        return [cue["text"] for cue in parse_cues(text, suffix[1:])[0]]
    if suffix == ".json":
        lines = []

        def walk(node):
            if isinstance(node, list) and len(node) == 2 and all(isinstance(v, str) for v in node):
                lines.append(node[1].replace(" | ", " ").replace("|", " "))
            elif isinstance(node, list):
                for item in node:
                    walk(item)
            elif isinstance(node, dict):
                for key in ("spoken_text", "text", "line", "spoken", "copy", "narration"):
                    if isinstance(node.get(key), str):
                        lines.append(node[key])
                        return
                for value in node.values():
                    if isinstance(value, (list, dict)):
                        walk(value)
        walk(json.loads(text))
        return [line.strip() for line in lines if line.strip()]
    rows = [line for line in text.split("\n") if line.strip().startswith("|")]
    if len(rows) >= 3:
        header = [cell.strip().lower() for cell in rows[0].strip().strip("|").split("|")]
        column = next((i for i, cell in enumerate(header)
                       if re.search(r"\b(line|spoken|copy|text|narration|dialogue)\b", cell)), None)
        if column is not None:
            out = []
            for row in rows[2:]:
                cells = [cell.strip() for cell in row.strip().strip("|").split("|")]
                if column < len(cells) and cells[column]:
                    out.append(cells[column])
            return out
    return [line.strip() for line in text.split("\n")
            if line.strip() and not line.lstrip().startswith(("#", "|", ">", "```"))]


def word_errors(reference, hypothesis):
    """Minimum substitutions, deletions and insertions turning reference into hypothesis."""
    previous = list(range(len(hypothesis) + 1))
    for i, ref in enumerate(reference, 1):
        current = [i]
        for j, hyp in enumerate(hypothesis, 1):
            current.append(min(previous[j] + 1, current[j - 1] + 1, previous[j - 1] + (ref != hyp)))
        previous = current
    return previous[-1]


def against_script(lines, words):
    script = [w for line in lines for w in line.split()]
    owner = [n for n, line in enumerate(lines) for _ in line.split()]
    heard = list(expand_numerals([dict(w) for w in words], script))
    ref = [normalize(w) for w in script]
    keep = [i for i, w in enumerate(ref) if w]
    ref, owner = [ref[i] for i in keep], [owner[i] for i in keep]
    hyp = [normalize(w["word"]) for w in heard]
    errors = word_errors(ref, hyp)
    matcher = SequenceMatcher(a=ref, b=hyp, autojunk=False)
    matched_ref, matched_hyp = set(), set()
    for block in matcher.get_matching_blocks():
        matched_ref.update(range(block.a, block.a + block.size))
        matched_hyp.update(range(block.b, block.b + block.size))
    missing = []
    for n, line in enumerate(lines):
        positions = [i for i, o in enumerate(owner) if o == n]
        if positions and sum(i in matched_ref for i in positions) / len(positions) < 0.5:
            missing.append(line)
    extra, run_ = [], []
    for j in range(len(hyp) + 1):
        if j < len(hyp) and j not in matched_hyp:
            run_.append(j)
            continue
        if len(run_) >= 4:
            extra.append({"at": round(heard[run_[0]]["start"], 2), "text": " ".join(heard[i]["word"].strip() for i in run_)})
        run_ = []
    return {"script_words": len(ref), "word_error_rate": round(errors / max(len(ref), 1), 4),
            "missing_lines": missing, "extra_lines": extra}


def speech(cut, work, duration, whisper, glossary, script):
    audio = work / "speech.wav"
    run(["ffmpeg", "-v", "error", "-y", "-i", str(cut), "-map", "0:a:0", "-ac", "1", "-ar", "16000",
         "-c:a", "pcm_s16le", str(audio)])
    started = time.monotonic()
    try:
        segments = transcribe(audio, whisper, glossary)
    except (subprocess.SubprocessError, OSError, ValueError, KeyError) as exc:
        return {"state": "unknown", "reason": f"Whisper at {whisper} gave no transcript: {exc}"}, [], None
    finally:
        audio.unlink(missing_ok=True)
    whisper_s = round(time.monotonic() - started, 2)
    words = [dict(word=w["text"], start=round(w["start"], 2), end=round(w["end"], 2),
                  **({"p": round(w["probability"], 3)} if "probability" in w else {}))
             for w in heard_words(segments)]
    out = {"state": "known", "whisper": whisper, "words": len(words)}
    if words:
        span = max(words[-1]["end"] - words[0]["start"], 0.1)
        gaps = [b["start"] - a["end"] for a, b in zip(words, words[1:])]
        probabilities = [w["p"] for w in words if "p" in w]
        out.update(
            first_word_at=words[0]["start"], last_word_end=words[-1]["end"],
            words_per_minute=round(len(words) / span * 60, 1),
            speech_share=round(sum(w["end"] - w["start"] for w in words) / duration, 3),
            longest_pause_s=round(max(gaps, default=0.0), 2),
            uncertain_share=round(sum(p < PROFILE["uncertain_word"] for p in probabilities) / len(probabilities), 3)
            if probabilities else None,
        )
    if script is not None:
        out["script"] = against_script(script, words) if words else {"state": "unknown", "reason": "no words heard"}
    return out, words, whisper_s


# ---------------------------------------------------------------- key frames

def select_frames(duration, shots, cues, max_frames=None, frozen=()):
    """Frame times: first and last, every cut, the picture each still stretch holds, long-shot midpoints,
    caption entrances and a time floor."""
    max_frames = max_frames or PROFILE["max_frames"]
    floor = max(PROFILE["min_floor_s"], duration / PROFILE["floor_frames_per_film"])
    rank = {"floor": 0, "midpoint": 1, "caption": 2, "still": 3, "cut": 4, "first": 9, "last": 9}
    candidates = [(0.0, "first"), (max(0.0, duration - 0.1), "last")]
    candidates += [(shot["start"] + 0.12, "cut") for shot in shots[1:]]
    candidates += [(a + min(0.3, (b - a) / 2), "still") for a, b in frozen]
    candidates += [((shot["start"] + shot["end"]) / 2, "midpoint") for shot in shots
                   if shot["length_s"] >= PROFILE["long_shot_s"]]
    candidates += [(min(cue["start"] + 0.2, (cue["start"] + cue["end"]) / 2), "caption") for cue in cues
                   if 0 <= cue["start"] < duration]
    steps = int(duration // floor)
    candidates += [(k * floor, "floor") for k in range(1, steps + 1) if k * floor < duration - 0.1]
    held = lambda at: any(a + 0.5 < at < b for a, b in frozen)   # same picture as the stretch's first frame
    candidates = [(at, reason) for at, reason in candidates if reason != "caption" or not held(at)]
    frames = []
    for at, reason in sorted(candidates):
        if frames and at - frames[-1]["at"] < PROFILE["merge_frames_s"]:
            frames[-1]["reasons"].append(reason)
            if rank[reason] > rank[frames[-1]["reasons"][0]] and reason not in ("first", "last"):
                frames[-1]["at"] = at
            frames[-1]["reasons"].sort(key=lambda r: -rank[r])
            continue
        frames.append({"at": at, "reasons": [reason]})
    while len(frames) > max_frames:
        def cost(i):
            span = frames[i + 1]["at"] - frames[i - 1]["at"]
            top = rank[frames[i]["reasons"][0]]
            return (top + (10 if span > floor * 1.5 else 0), span)
        frames.pop(min(range(1, len(frames) - 1), key=cost))
    for number_, frame in enumerate(frames, 1):
        frame["id"] = f"F{number_:03d}"
        frame["at"] = round(min(max(frame["at"], 0.0), max(duration - 0.05, 0.0)), 2)
        frame["shot"] = next((s["shot"] for s in shots if s["start"] <= frame["at"] < s["end"]), shots[-1]["shot"])
    return frames, floor


def motion_windows(samples, shots, duration):
    """The most animated one-second stretches without a cut, at least two seconds apart."""
    span, count = PROFILE["motion_strip_s"], PROFILE["motion_strips"]
    cuts = [shot["start"] for shot in shots[1:]]
    times = [t for t, _, _ in samples]
    scored, j = [], 0
    for i, (start, _, _) in enumerate(samples):
        if start + span > duration or any(start - 0.2 <= c <= start + span + 0.2 for c in cuts):
            continue
        j = max(j, i)
        while j < len(samples) and times[j] < start + span:
            j += 1
        values = [v for _, v, _ in samples[i + 1:j]]
        if values and statistics.fmean(values) >= PROFILE["motion_bins"][0][0]:
            scored.append((statistics.fmean(values), start))
    chosen = []
    for energy, start in sorted(scored, reverse=True):
        if all(abs(start - other) >= 2 * span for _, other in chosen):
            chosen.append((energy, start))
        if len(chosen) == count:
            break
    return [{"start": round(start, 2), "motion_mean": round(energy, 3)} for energy, start in sorted(chosen, key=lambda c: c[1])]


def strip_frames(windows):
    frames = []
    for n, window in enumerate(windows, 1):
        for k in range(4):
            frames.append({"id": f"M{n}.{k + 1}", "at": round(window["start"] + k * PROFILE["motion_strip_s"] / 3, 2),
                           "reasons": ["motion"]})
    return frames


def tile_size(info):
    aspect = info["display_aspect"]
    if aspect < 1:
        return 2 * round(320 * aspect), 640
    return 512, 2 * round(256 / aspect)


def extract_tiles(cut, frames, info, folder, max_width=None):
    width, height = tile_size(info)
    if max_width and width > max_width:
        width, height = max_width, 2 * round(height * max_width / width / 2)
    bar = 34

    def one(frame):
        label = f"{frame['id']}  {clock(frame['at'])}  {'+'.join(dict.fromkeys(frame['reasons']))}"
        text = label.replace("\\", "\\\\").replace(":", "\\:").replace("'", "")
        target = folder / f"{frame['id']}.png"
        vf = (f"scale={width}:{height}:force_original_aspect_ratio=decrease,"
              f"pad={width}:{height + bar}:(ow-iw)/2:0:black,"
              f"drawtext=font='DejaVu Sans':text='{text}':fontsize=22:fontcolor=white:x=8:y={height + 6}")
        for at in (frame["at"], max(0.0, frame["at"] - 0.5)):
            subprocess.run(["ffmpeg", "-v", "error", "-y", "-ss", f"{at:.3f}", "-i", str(cut), "-map", "0:v:0",
                           "-frames:v", "1", "-vf", vf, str(target)], capture_output=True)
            if target.is_file() and target.stat().st_size:
                return target
        raise ScorecardError(f"could not extract frame {frame['id']} at {frame['at']}s")

    with ThreadPoolExecutor(max_workers=min(4, os.cpu_count() or 1)) as pool:
        return list(pool.map(one, frames)), (width, height + bar)


def contact_sheets(tiles, size, folder, prefix="sheet"):
    from PIL import Image
    width, height = size
    columns = max(1, 1536 // width)
    rows = max(1, 1400 // height)
    per_sheet = columns * rows
    sheets = []
    for start in range(0, len(tiles), per_sheet):
        batch = tiles[start:start + per_sheet]
        used_rows = math.ceil(len(batch) / columns)
        sheet = Image.new("RGB", (columns * width + (columns - 1) * 6, used_rows * height + (used_rows - 1) * 6), (24, 24, 24))
        for k, tile in enumerate(batch):
            with Image.open(tile) as image:
                sheet.paste(image.convert("RGB"), ((k % columns) * (width + 6), (k // columns) * (height + 6)))
        path = folder / f"{prefix}-{len(sheets) + 1:02d}.jpg"
        sheet.save(path, quality=88)
        sheets.append(path)
    return sheets, per_sheet


# ---------------------------------------------------------------- findings (objective, against PROFILE)

def findings(info, audio, pic, speech_, captions):
    out = []

    def add(part, text, at=None):
        out.append({"part": part, "at": at, "finding": text})

    if min(info["width"], info["height"]) < 720:
        add("format", f"short side {min(info['width'], info['height'])} px is below 720 px")
    if info["variable_frame_rate"]:
        add("format", "variable frame rate")
    if not info["audio_codec"]:
        add("sound", "no audio stream")
    if abs(info.get("av_start_offset_s") or 0) > PROFILE["av_offset_flag_s"]:
        add("sync", f"audio starts {info['av_start_offset_s']:+.3f} s from picture")
    if audio:
        lufs, target, tol = audio["integrated_lufs"], PROFILE["loudness_target_lufs"], PROFILE["loudness_tolerance_lu"]
        if lufs is not None and abs(lufs - target) > tol:
            add("sound", f"integrated loudness {lufs} LUFS is {lufs - target:+.1f} LU from the {target} LUFS online target")
        if audio["true_peak_dbtp"] is not None and audio["true_peak_dbtp"] > PROFILE["true_peak_max_dbtp"]:
            add("sound", f"true peak {audio['true_peak_dbtp']} dBTP is above {PROFILE['true_peak_max_dbtp']} dBTP")
        if audio["clipped"]:
            add("sound", f"clipping: sample peak {audio['sample_peak_dbfs']} dBFS, flat factor {audio['flat_factor']}")
        for a, b in audio["silences"]:
            if b - a >= PROFILE["internal_silence_flag_s"]:
                add("sound", f"silence below {PROFILE['silence_floor_db']} dB for {b - a:.1f} s", a)
    for kind, spans, what in (("picture", pic["black"], "black picture"), ("motion", pic["frozen"], "picture held still")):
        if len(spans) <= 3:
            for a, b in spans:
                add(kind, f"{what} for {b - a:.1f} s", a)
        elif spans:
            a, b = max(spans, key=lambda span: span[1] - span[0])
            add(kind, f"{what} in {len(spans)} stretches, {sum(y - x for x, y in spans) / info['duration_s']:.0%} "
                      f"of the film; longest {b - a:.1f} s", a)
    for shot in pic["shots"]:
        moving = shot["frames"] - 1
        if moving and shot["stutter_frames"] / moving > PROFILE["stutter_share_flag"]:
            add("motion", f"shot {shot['shot']}: {shot['stutter_frames']} repeated frames inside motion (judder)", shot["start"])
        if shot["spike_frames"]:
            add("motion", f"shot {shot['shot']}: {shot['spike_frames']} sudden frame changes without a cut "
                          "(a fast move, flicker or a soft cut)", shot["start"])
    if speech_.get("state") == "unknown":
        add("speech", f"transcript unknown: {speech_['reason']}")
    script = speech_.get("script") or {}
    if script.get("word_error_rate", 0) > PROFILE["wer_flag"]:
        add("speech", f"word error rate against the script is {script['word_error_rate']:.1%}")
    for line in script.get("missing_lines", []):
        add("speech", f"script line not heard: {line[:80]}")
    for line in script.get("extra_lines", []):
        add("speech", f"heard but not in the script: {line['text'][:80]}", line["at"])
    if captions:
        for key in ("overlaps", "outside_film", "too_fast_count"):
            if captions.get(key):
                add("captions", f"{captions[key]} caption cues {key.replace('_count', '').replace('_', ' ')}")
        timing = captions.get("speech_timing")
        if isinstance(timing, dict):
            for kind in ("early", "late"):
                if timing[f"{kind}_count"]:
                    worst = max(timing[kind], key=lambda cue: cue["by_s"])
                    add("captions", f"{timing[kind + '_count']} captions start {kind} by more than "
                                    f"{PROFILE['caption_offset_flag_s']} s; worst {worst['by_s']} s: {worst['text']}", worst["at"])
    return out


# ---------------------------------------------------------------- packet

def transcript_markdown(words, shots, frames, speech_, frozen=()):
    lines = ["# Timed transcript", "",
             "Speech from the film's own audio, with each cut marked. Frame IDs point to the contact sheets.", ""]
    if speech_.get("state") == "unknown":
        lines += [f"Transcript unknown: {speech_['reason']}", ""]
    by_shot = {}
    for frame in frames:
        by_shot.setdefault(frame["shot"], []).append(frame["id"])
    events = ([(shot["start"], 0, shot) for shot in shots] + [(w["start"], 1, w) for w in words]
              + [(a, 2, (a, b)) for a, b in frozen])
    current, line_start, previous_end = [], None, None

    def flush():
        if current:
            lines.append(f"    [{clock(line_start)}] {' '.join(current)}")
            current.clear()

    for at, kind, item in sorted(events, key=lambda e: (e[0], e[1])):
        if kind == 0:
            flush()
            ids = by_shot.get(item["shot"], [])
            frames_text = f"frames {ids[0]}-{ids[-1]}" if len(ids) > 1 else (f"frame {ids[0]}" if ids else "no frame")
            lines.append(f"-- {clock(item['start'])} shot {item['shot']} · {item['length_s']:.1f} s · "
                         f"motion {item['motion']} · {frames_text}")
            continue
        if kind == 2:
            flush()
            lines.append(f"   .. {clock(item[0])}-{clock(item[1])} picture held still {item[1] - item[0]:.1f} s")
            continue
        if current and (item["start"] - previous_end > 0.7 or len(current) >= 14):
            flush()
        if not current:
            line_start = item["start"]
        current.append(item["word"] + ("(?)" if item.get("p", 1) < PROFILE["uncertain_word"] else ""))
        previous_end = item["end"]
        if item["word"].endswith((".", "?", "!")) and not current[-1].endswith("(?)"):
            flush()
    flush()
    return "\n".join(lines) + "\n"


def summary_markdown(machine, sheets, per_sheet, frames, brief_present, motion_sheets=(), windows=()):
    info, audio, pic = machine["format"], machine["sound"], machine["picture"]
    sp, cap = machine["speech"], machine.get("captions")
    row = lambda *cells: "| " + " | ".join(str(c) for c in cells) + " |"
    out = ["# Machine measurements", "",
           "Measured by ffprobe, ffmpeg (ebur128, silencedetect, astats, scdet, freezedetect, blackdetect) and Whisper. "
           "No model judgment. These replace listening and playback: treat them as measured facts.", "",
           "## Findings against the delivery profile", ""]
    out += [f"- {('[' + clock(f['at']) + '] ') if f['at'] is not None else ''}{f['part']}: {f['finding']}"
            for f in machine["findings"]] or ["- none"]
    out += ["", "## Format", "",
            f"{info['duration_s']:.1f} s · {info['width']}x{info['height']} ({info['aspect']}) · {info['fps']} fps"
            f"{' (variable)' if info['variable_frame_rate'] else ''} · {info['video_codec']} {info['pixel_format']} · "
            + (f"audio {info['audio_codec']} {info['audio_rate']} Hz {info['audio_channels']} ch · "
               f"A/V start offset {info['av_start_offset_s']} s · " if info["audio_codec"] else "no audio · ")
            + f"subtitles {', '.join(info['subtitle_streams']) or 'none'}", ""]
    out += ["## Sound", ""]
    if audio:
        out += [f"Integrated {audio['integrated_lufs']} LUFS · range {audio['loudness_range_lu']} LU · true peak "
                f"{audio['true_peak_dbtp']} dBTP · sample peak {audio['sample_peak_dbfs']} dBFS · clipped {audio['clipped']}",
                f"Silences below {PROFILE['silence_floor_db']} dB of {PROFILE['silence_min_s']} s or more: "
                + (", ".join(f"{clock(a)}-{clock(b)}" for a, b in audio["silences"]) or "none")]
        bed = audio.get("bed")
        if bed and bed["pause_s"]:
            out.append(f"In {bed['pause_s']} s of pauses between speech, sound (music, ambience or effects) is present "
                       f"{bed['pause_with_sound_share']:.0%} of the time"
                       + (f" at a median {bed['pause_sound_median_lufs']} LUFS; speech sits at a median "
                          f"{bed['speech_median_lufs']} LUFS, {bed['speech_over_bed_lu']} LU above it"
                          if bed["speech_over_bed_lu"] is not None else "") + ".")
        out.append("")
    else:
        out += ["No audio stream.", ""]
    out += ["## Speech", ""]
    if sp.get("state") == "known" and sp["words"]:
        out += [f"{sp['words']} words · first word at {clock(sp['first_word_at'])} · {sp['words_per_minute']} words per minute "
                f"while speaking · speech covers {sp['speech_share']:.0%} of the film · longest pause {sp['longest_pause_s']} s"
                + (f" · {sp['uncertain_share']:.0%} of words heard with confidence below {PROFILE['uncertain_word']}, "
                   "marked (?) in the transcript: uncertain hearing, not proof of what the voice says"
                   if sp.get("uncertain_share") is not None else "")]
        script = sp.get("script")
        if script and "word_error_rate" in script:
            out += [f"Against the script ({script['script_words']} words): word error rate {script['word_error_rate']:.1%}, "
                    f"{len(script['missing_lines'])} lines not heard, {len(script['extra_lines'])} heard passages not in the script."]
        out.append("")
    else:
        out += [sp.get("reason") or "No speech heard.", ""]
    out += ["## Cuts and motion", "",
            f"{pic['cut_count']} cuts · {pic['cuts_per_minute']} per minute · median shot {pic['median_shot_s']} s · "
            f"longest shot {pic['longest_shot']['length_s']} s at {clock(pic['longest_shot']['start'])} · "
            f"frozen {pic['frozen_share']:.0%} of the film · mean frame difference {pic['motion_mean']}", "",
            "Motion is the mean frame-to-frame pixel difference (0-100): still < 0.02, low < 0.3, medium < 1, high above.", "",
            row("Shot", "Start", "Length s", "Motion", "Frozen", "Judder frames", "Jumps"), row(*["---"] * 7)]
    out += [row(s["shot"], clock(s["start"]), s["length_s"], f"{s['motion']} {s['motion_mean']}", f"{s['frozen_share']:.0%}",
                s["stutter_frames"], s["spike_frames"]) for s in pic["shots"]]
    out += ["", "## Captions", ""]
    if not cap:
        out += ["No caption track.", ""]
    elif "unknown" in cap:
        out += [f"Caption track present but unreadable: {cap['unknown']}", ""]
    else:
        out += [f"{cap['cues']} cues from the {cap['source']} track"
                + (f" ({sum(cap['skipped'].values())} entries skipped: " + ", ".join(f"{n} {k}" for k, n in cap["skipped"].items()) + ")"
                   if cap.get("skipped") else "")
                + f" · overlaps {cap.get('overlaps', 0)} · faster than {PROFILE['caption_cps_flag']:.0f} characters per second "
                f"{cap.get('too_fast_count', 0)}"]
        timing = cap.get("speech_timing")
        if isinstance(timing, dict):
            out += [f"Against speech: text agreement {timing['text_agreement']:.0%} · median start offset "
                    f"{timing['median_start_offset_s']} s · early {timing['early_count']} · late {timing['late_count']} · "
                    f"cues not heard {timing['cues_not_heard_count']} · speech not captioned "
                    f"{timing['speech_words_uncaptioned_share']:.0%}"]
        elif timing:
            out.append(f"Against speech: {timing}")
        out.append("")
    out += ["## Contact sheets", ""]
    for k, sheet in enumerate(sheets):
        batch = frames[k * per_sheet:(k + 1) * per_sheet]
        out.append(f"- `sheets/{sheet.name}`: {batch[0]['id']}-{batch[-1]['id']}, {clock(batch[0]['at'])}-{clock(batch[-1]['at'])}")
    if motion_sheets:
        out += ["", f"Motion strips show the {len(windows)} most animated one-second stretches without a cut. Each row is one "
                "stretch, four frames 1/3 s apart, read left to right:", ""]
        out += [f"- `sheets/{sheet.name}`" for sheet in motion_sheets]
        out += [f"- M{n}: {clock(w['start'])}-{clock(w['start'] + PROFILE['motion_strip_s'])}, mean frame difference {w['motion_mean']}"
                for n, w in enumerate(windows, 1)]
    out += ["", "Frame labels give the ID, time and why the frame was taken: first, last, cut (just after a cut), "
            "still (the picture a still stretch holds), midpoint (of a long shot), caption (as a caption enters) "
            "or floor (the regular time grid)."]
    if brief_present:
        out += ["", "The film's intended audience and purpose are in `brief.md`."]
    return "\n".join(out) + "\n"


def readme_markdown(label, brief_present, references, previous=False):
    parts = [f"# Film packet {label}", "",
             "This packet stands in for watching the film. It holds key frames in time order, the timed transcript and "
             "machine measurements of sound, speech, cuts, motion and captions.", "",
             "Read in this order:", "",
             "1. Every contact sheet (`sheets/sheet-*.jpg`) in order, with `transcript.md` beside them, then the motion "
             "strips (`sheets/motion-*.jpg`): the most animated seconds, four frames 1/3 s apart per row.",
             "2. Answer the cold-viewer questions now, before reading anything else.",
             "3. `summary.md`, the measurements.",
             *(["4. `brief.md`, the intended audience and purpose."] if brief_present else []),
             *(["The last version of this film is in `previous/`, a packet of the same form."] if previous else []),
             *(["The reference films are in `references/`, each a packet of the same form."] if references else [])]
    return "\n".join(parts) + "\n"


def brief_fields(path):
    """Audience and purpose from a JSON or Markdown brief."""
    text = _read_text(path)
    wanted = {"audience": ("audience", "voice_and_audience", "viewer"), "purpose": ("purpose", "promise", "destination", "goal")}
    found = {}
    if Path(path).suffix.lower() == ".json":
        data = json.loads(text)
        for field, keys in wanted.items():
            value = next((data[k] for k in keys if isinstance(data.get(k), str)), None)
            if value:
                found[field] = value.strip()
    else:
        for field, keys in wanted.items():
            for key in keys:
                match = re.search(rf"^\W*{key}\W*:\s*(.+)$", text, re.I | re.M)
                heading = re.search(rf"^#+\s*{key}\b.*\n+((?:(?!#).+\n?)+)", text, re.I | re.M)
                value = match.group(1) if match else (heading.group(1) if heading else None)
                if value:
                    found[field] = value.strip()
                    break
    if not found:
        raise ScorecardError(f"{path} names no audience or purpose")
    return found


# ---------------------------------------------------------------- build

def measure(cut, packet, work, label, *, whisper, glossary=None, script=None, captions=None, brief=None, max_frames=None):
    """Machine parts for one cut, and its packet written to `packet`."""
    timing, clock_start = {}, time.monotonic()

    def lap(name, started):
        timing[name] = round(time.monotonic() - started, 2)

    started = time.monotonic()
    info = probe(cut)
    lap("probe_s", started)
    started = time.monotonic()
    momentary, audio = sound(cut, info["duration_s"]) if info["audio_codec"] else ([], None)
    lap("sound_s", started)
    started = time.monotonic()
    pic, samples = picture(cut, info["duration_s"])
    lap("picture_s", started)
    started = time.monotonic()
    lines = script_lines(script) if script else None
    if info["audio_codec"]:
        speech_, words, whisper_s = speech(cut, work, info["duration_s"], whisper, glossary, lines)
        timing["whisper_s"] = whisper_s
    else:
        speech_, words = {"state": "unknown", "reason": "the cut has no audio stream"}, []
    lap("speech_s", started)
    if audio is not None:
        audio["bed"] = sound_bed(momentary, words)
    caption_source, cues, skipped = load_captions(cut, info, captions)
    caps = None
    if caption_source:
        caps = dict(caption_source, skipped=skipped)
        if "unknown" not in caps:
            caps.update(caption_checks(cues, words, info["duration_s"]))
    started = time.monotonic()
    frames, floor = select_frames(info["duration_s"], pic["shots"], cues, max_frames, pic["frozen"])
    tiles_dir = work / f"tiles-{label}"
    tiles_dir.mkdir()
    tiles, size = extract_tiles(cut, frames, info, tiles_dir)
    (packet / "sheets").mkdir(parents=True)
    sheets, per_sheet = contact_sheets(tiles, size, packet / "sheets")
    windows = motion_windows(samples, pic["shots"], info["duration_s"])
    strips = strip_frames(windows)
    motion_sheets = []
    if strips:
        tiles, size = extract_tiles(cut, strips, info, tiles_dir, max_width=384)
        motion_sheets, _ = contact_sheets(tiles, size, packet / "sheets", prefix="motion")
    shutil.rmtree(tiles_dir)
    lap("frames_s", started)
    machine = {"format": info, "sound": audio, "picture": pic, "speech": speech_, "captions": caps}
    machine["findings"] = findings(info, audio, pic, speech_, caps)
    brief_ = brief_fields(brief) if brief else None
    (packet / "transcript.md").write_text(transcript_markdown(words, pic["shots"], frames, speech_, pic["frozen"]))
    (packet / "summary.md").write_text(summary_markdown(machine, sheets, per_sheet, frames, bool(brief_), motion_sheets, windows))
    if brief_:
        (packet / "brief.md").write_text("# Brief\n\n" + "".join(f"**{k.title()}:** {v}\n\n" for k, v in brief_.items()))
    timing["total_s"] = round(time.monotonic() - clock_start, 2)
    return {
        "machine": machine,
        "words": words,
        "frames": {"floor_s": round(floor, 2), "count": len(frames), "items": frames,
                   "sheets": [str(s.relative_to(packet.parent)) for s in sheets], "per_sheet": per_sheet,
                   "motion": {"windows": windows, "sheets": [str(s.relative_to(packet.parent)) for s in motion_sheets]}},
        "brief": brief_,
        "timing": timing,
    }


def pinned(path):
    path = Path(path).resolve()
    return {"path": str(path), "sha256": file_hash(path), "bytes": path.stat().st_size}


def rubric(runtime_home):
    """Dimensions, lane tests and scoring boundary read from the benchmark."""
    path = Path(runtime_home) / BENCHMARK
    text = path.read_text()

    def table(header):
        rows = []
        lines = text.split("\n")
        start = next((i for i, line in enumerate(lines) if line.startswith(f"| {header} |")), None)
        if start is None:
            raise ScorecardError(f"{path} has no '{header}' table")
        for line in lines[start + 2:]:
            if not line.startswith("|"):
                break
            name, evidence = [cell.strip() for cell in line.strip().strip("|").split("|", 1)]
            rows.append({"id": re.sub(r"[^a-z0-9]+", "-", name.lower()).strip("-"), "name": name, "evidence": evidence})
        return rows

    if "## Evidence and score boundary" in text and "## What changes by category" in text:
        boundary = text.split("## What changes by category", 1)[0]
        evidence = text.split("## Evidence and score boundary", 1)[1].split("\n| Shared dimension |", 1)[0]
    else:
        # Small fixture/legacy benchmark: retain its actual scoring statement without inventing policy.
        boundary = text.split("\n| Shared dimension |", 1)[0]
        evidence = "\n".join(line for line in text.splitlines() if re.match(r"\d+\. ", line))
    if not boundary or not evidence.strip():
        raise ScorecardError(f"{path} does not declare the benchmark's score boundary")
    return {"source": str(path), "sha256": hashlib.sha256(text.encode()).hexdigest(),
            "dimensions": table("Shared dimension"), "lanes": table("Lane"),
            "score_boundary": evidence.strip(), "ten_target": boundary.strip()}


def build(cut, out, *, script=None, brief=None, captions=None, references=(), previous=None,
          whisper=WHISPER_ENDPOINT, glossary=None, runtime_home=None, max_frames=None):
    cut, out = Path(cut).resolve(), Path(out).resolve()
    if out.exists():
        raise FileExistsError(f"Scorecard folder already exists: {out}")
    runtime_home = Path(runtime_home or Path.home() / ".vrooli")
    rubric_ = rubric(runtime_home)
    out.parent.mkdir(parents=True, exist_ok=True)
    started = time.monotonic()
    with tempfile.TemporaryDirectory(prefix=".scorecard-", dir=out.parent) as scratch:
        stage = Path(scratch) / "scorecard"
        work = stage / "work"
        packet = stage / "packet"
        work.mkdir(parents=True)
        packet.mkdir()
        main = measure(cut, packet, work, "film", whisper=whisper, glossary=glossary, script=script,
                       captions=captions, brief=brief, max_frames=max_frames)
        alignment = work / "speech.alignment.json"
        if alignment.exists():
            alignment.replace(stage / "transcript.whisper.json")
        others = []
        for role, label, path in [("previous", "previous", previous)] * bool(previous) + \
                [("reference", f"ref-{n}", ref) for n, ref in enumerate(references, 1)]:
            reference_id, path = path if role == "reference" else (None, path)
            folder = packet / ("previous" if role == "previous" else f"references/{label}")
            folder.mkdir(parents=True)
            part = measure(Path(path).resolve(), folder, work, label, whisper=whisper, max_frames=max_frames)
            (folder / "README.md").write_text(readme_markdown(label, False, []))
            others.append({"role": role, "label": label, "reference": reference_id, "cut": pinned(path),
                           "machine": part["machine"], "frames": part["frames"], "timing": part["timing"]})
        (packet / "README.md").write_text(readme_markdown(
            "under review", bool(main["brief"]), [o for o in others if o["role"] == "reference"],
            previous=any(o["role"] == "previous" for o in others)))
        shutil.rmtree(work)
        scorecard = {
            "schema": SCHEMA,
            "cut": pinned(cut),
            "inputs": {name: pinned(value) for name, value in
                       (("script", script), ("brief", brief), ("captions", captions)) if value},
            "rubric": rubric_,
            "profile": dict(PROFILE, motion_bins=[[None if math.isinf(limit) else limit, name]
                                                  for limit, name in PROFILE["motion_bins"]]),
            "machine": main["machine"],
            "words": main["words"],
            "frames": main["frames"],
            "brief": main["brief"],
            "compared": others,
            "timing": dict(main["timing"], wall_s=round(time.monotonic() - started, 2)),
            "built_at": datetime.now().astimezone().isoformat(timespec="seconds"),
            "critic": None,
        }
        (stage / "scorecard.json").write_text(json.dumps(scorecard, indent=2) + "\n")
        stage.rename(out)
    return scorecard


# ---------------------------------------------------------------- critic brief

def shared_critic_text():
    text = REVIEW_BRIEFS.read_text()
    match = re.search(r"^## Critic\b.*?```text\n(.*?)\n```", text, re.S | re.M)
    if not match:
        raise ScorecardError(f"{REVIEW_BRIEFS} has no critic brief")
    return match.group(1).strip()


def critic_template(scorecard):
    dims = {d["id"]: {"score": "1-10", "evidence": "one sentence"} for d in scorecard["rubric"]["dimensions"]}
    template = {
        "brief": CRITIC_BRIEF,
        "critic_id": "<your model and a unique run name>",
        "lane": "<one lane name from the lane table>",
        "cold_viewer": {key: "<answer>" for key in COLD_QUESTIONS},
        "dimensions": dims,
        "overall": "1-10",
        "defects": [{"at": "0:12.5", "dimension": "<dimension id>",
                     "severity": "critical | major | minor", "observation": "<what the audience experiences>",
                     "fix": "<the source change that would fix it>"}],
        "could_not_take_in": ["<packet part that was missing or unreadable>"],
        "ten_has": "<what a 10 has that this lacks>",
    }
    if any(o["role"] == "reference" for o in scorecard["compared"]):
        template["references"] = [{"label": o["label"], "result": "win | lose | tie", "at": ["0:12.5"],
                                   "why": "<this film against the reference>"}
                                  for o in scorecard["compared"] if o["role"] == "reference"]
    if any(o["role"] == "previous" for o in scorecard["compared"]):
        template["previous"] = {"result": "win | lose | tie", "why": "<this version against the last>"}
    return template


def critic_brief(folder, packet=None, answer=None):
    folder = Path(folder).resolve()
    scorecard = json.loads((folder / "scorecard.json").read_text())
    packet = Path(packet).resolve() if packet else folder / "packet"
    answer = Path(answer).resolve() if answer else folder / "critic.json"
    refs = [o for o in scorecard["compared"] if o["role"] == "reference"]
    shared = shared_critic_text()
    fills = {
        "<play it start to finish with sound, then muted, from its tools/media-production/film_scorecard.py packet | read every page and do the reader's task>":
            "go through every contact sheet in time order beside the timed transcript, then the measurements of "
            "sound, speech, cuts, motion and captions",
        "the lane's frozen reference tier <tier and paths>": "the lane's frozen reference tier " +
            (", ".join(str(packet / "references" / o["label"]) for o in refs) or "(none given)"),
        "<rubric path>": "the rubric below",
    }
    for placeholder, value in fills.items():
        if placeholder not in shared:
            raise ScorecardError(f"the shared critic brief no longer has '{placeholder}'; update film_scorecard.py")
        shared = shared.replace(placeholder, value)
    owned_placeholders = ("<artifact and exact version>", "<tier and paths>", "<rubric path>")
    if any(token in shared for token in owned_placeholders):
        raise ScorecardError("the shared critic brief has a film-packet placeholder film_scorecard.py does not fill")
    rub = scorecard["rubric"]
    score_boundary = rub.get("score_boundary") or rub.get("anchors")
    if not score_boundary:
        raise ScorecardError("the saved scorecard does not include its scoring guidance")
    previous_note = (f"The best kept version's packet is {packet / 'previous'}. Compare it as requested above."
                     if any(o["role"] == "previous" for o in scorecard["compared"]) else "")
    lines = [shared, "", previous_note,
             f"(Shared critic brief: {REVIEW_BRIEFS.relative_to(REPO)}. The film-packet notes below say how it applies when the film is a packet.)", "",
             "## Film-packet notes", "",
             f"You cannot play this film. {packet}/README.md says what stands in for it. Read in that order:",
             "contact sheets with the transcript first, then answer the cold-viewer questions, then the measurements"
             + (", then the brief" if (packet / "brief.md").exists() else "") + ".",
             "The measurements in summary.md describe this exact cut; missing perceptual evidence stays unknown.",
             "Judge only dimensions supported by the packet modalities; mark unsupported perception unknown.",
             "A word marked (?) was heard with low confidence: do not count it as a defect unless the captions or picture confirm it.",
             "In this packet, 'could not take in'",
             "means a packet part that is missing, unknown or unreadable. Name it, and score 1 any dimension that depends only on it.",
             "Do not open anything outside the packet. Do not look for other scores of this film.", "",
             "## Rubric", "", score_boundary, "", "| Dimension id | Dimension | Evidence an exceptional cut supplies |", "| --- | --- | --- |"]
    lines += [f"| `{d['id']}` | {d['name']} | {d['evidence']} |" for d in rub["dimensions"]]
    lines += ["", "Apply the lane that fits the film:", "", "| Lane | Distinctive tests |", "| --- | --- |"]
    lines += [f"| {d['name']} | {d['evidence']} |" for d in rub["lanes"]]
    if rub.get("ten_target"):
        lines += ["", "## 10/10 target", "", rub["ten_target"]]
    lines += ["", "## Cold-viewer questions", "", "Answer these from the sheets and transcript alone, before the measurements" +
              (" and brief" if (packet / "brief.md").exists() else "") + ":", ""]
    lines += [f"- `{key}`: {question}" for key, question in COLD_QUESTIONS.items()]
    lines += ["", "## Your answer", "",
              f"Write one JSON object to {answer} in this shape. Defects are worst first (critical, then major, then minor), "
              "each with a timestamp inside the film: one m:ss.s string, or a JSON list of two for a span, "
              "like [\"0:12.5\", \"0:15.0\"]. Score every dimension, or give `{\"applicable\": false, \"why\": \"...\"}` "
              "for one that does not apply to this film. `overall` is your own whole-film score, not an average.", "",
              "```json", json.dumps(critic_template(scorecard), indent=2), "```"]
    return "\n".join(lines) + "\n"


# ---------------------------------------------------------------- record

def validate_critic(critic, scorecard):
    problems = []
    duration = scorecard["machine"]["format"]["duration_s"]

    def need(condition, message):
        if not condition:
            problems.append(message)

    def score_ok(value):
        return type(value) in (int, float) and 1 <= value <= 10 and (value * 2) == int(value * 2)

    need(isinstance(critic, dict), "critic must be an object")
    if problems:
        raise ScorecardError("; ".join(problems))
    need(isinstance(critic.get("critic_id"), str) and critic["critic_id"].strip(), "critic_id is required")
    lanes = {lane["name"] for lane in scorecard["rubric"]["lanes"]}
    need(critic.get("lane") in lanes, f"lane must be one of: {', '.join(sorted(lanes))}")
    cold = critic.get("cold_viewer") or {}
    for key in COLD_QUESTIONS:
        need(isinstance(cold.get(key), str) and cold[key].strip(), f"cold_viewer.{key} is unanswered")
    dims = critic.get("dimensions") or {}
    known = {d["id"] for d in scorecard["rubric"]["dimensions"]}
    need(set(dims) == known, f"dimensions must be exactly: {', '.join(sorted(known))}")
    for key, value in dims.items():
        if isinstance(value, dict) and value.get("applicable") is False:
            need(isinstance(value.get("why"), str) and value["why"].strip(), f"dimensions.{key} needs why it does not apply")
        else:
            need(isinstance(value, dict) and score_ok(value.get("score")), f"dimensions.{key}.score must be 1-10 in half points")
            need(isinstance(value, dict) and isinstance(value.get("evidence"), str) and value["evidence"].strip(),
                 f"dimensions.{key}.evidence is required")
    need(score_ok(critic.get("overall")), "overall must be 1-10 in half points")
    defects = critic.get("defects")
    need(isinstance(defects, list), "defects must be a list")
    order = []
    for n, defect in enumerate(defects or []):
        where = f"defects[{n}]"
        if not isinstance(defect, dict):
            problems.append(f"{where} must be an object")
            continue
        need(defect.get("severity") in SEVERITIES, f"{where}.severity must be one of {', '.join(SEVERITIES)}")
        need(defect.get("dimension") in known, f"{where}.dimension must be a dimension id")
        for field in ("observation", "fix"):
            need(isinstance(defect.get(field), str) and defect[field].strip(), f"{where}.{field} is required")
        stamps = defect.get("at")
        if isinstance(stamps, str) and re.fullmatch(r"\[[^,\]]+,[^,\]]+\]", stamps.strip()):
            stamps = [part.strip(" '\"") for part in stamps.strip()[1:-1].split(",")]
        stamps = stamps if isinstance(stamps, list) else [stamps]
        try:
            times = [seconds_of(stamp) for stamp in stamps]
            need(times and all(0 <= t <= duration + 0.5 for t in times), f"{where}.at is outside the film")
        except ScorecardError as exc:
            problems.append(f"{where}.at: {exc}")
        if defect.get("severity") in SEVERITIES:
            order.append(SEVERITIES.index(defect["severity"]))
    need(order == sorted(order), "defects must be worst first: critical, then major, then minor")
    labels = [o["label"] for o in scorecard["compared"] if o["role"] == "reference"]
    given = critic.get("references") or []
    need(sorted(r.get("label") for r in given if isinstance(r, dict)) == sorted(labels),
         f"references must compare against exactly: {', '.join(labels) or 'none'}")
    for r in given:
        if isinstance(r, dict):
            need(r.get("result") in RESULTS, f"references[{r.get('label')}].result must be win, lose or tie")
            need(isinstance(r.get("why"), str) and r["why"].strip(), f"references[{r.get('label')}].why is required")
            need(isinstance(r.get("at"), list) and r["at"], f"references[{r.get('label')}].at needs timestamps")
    if any(o["role"] == "previous" for o in scorecard["compared"]):
        need(isinstance(critic.get("previous"), dict) and critic["previous"].get("result") in RESULTS,
             "previous.result must be win, lose or tie")
    need(isinstance(critic.get("could_not_take_in"), list), "could_not_take_in must be a list")
    need(isinstance(critic.get("ten_has"), str) and critic["ten_has"].strip(), "ten_has is required")
    if problems:
        raise ScorecardError("critic section is not valid:\n  " + "\n  ".join(problems))
    return critic


def load_deliverable_records():
    spec = importlib.util.spec_from_file_location("deliverable_records", DELIVERABLE_RECORDS)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def match_version(scan, sha256, wanted=None):
    """The registered version whose primary file, or review-playback part, is exactly this cut."""
    hits = []
    for entry in scan["entries"]:
        manifest = entry["manifest"]
        name = f"{manifest['deliverable_id']}@{manifest['version']}"
        if wanted and name != wanted:
            continue
        if manifest["sha256"] == sha256:
            hits.append((0, name, entry))
        elif any(part.get("sha256") == sha256 and part.get("role") == "review-playback" for part in manifest.get("parts", [])):
            hits.append((1, name, entry))
    best = [hit for hit in hits if hit[0] == min((h[0] for h in hits), default=0)]
    if not best:
        raise ScorecardError(f"no registered deliverable version has this cut ({sha256[:12]}) as its file"
                             + (f" under {wanted}" if wanted else "") + "; register it first")
    if len(best) > 1:
        raise ScorecardError("several versions hold this cut; pass --deliverable with one of: "
                             + ", ".join(name for _, name, _ in best))
    return best[0][0] == 1, best[0][2]


def judge_for(brief, model):
    """critic:<brief>.<model>: one judge per critic brief and model, so calibration never carries over."""
    slug = re.sub(r"[^a-z0-9._-]+", "-", str(model or "").lower()).strip("-.")
    if not slug:
        raise ScorecardError("name the model that ran the critic (--model), so its judge id is stable per brief and model")
    if not re.fullmatch(r"film-packet-v\d+", str(brief or "")):
        raise ScorecardError("the critic answer does not name the brief it answered (`brief`, from critic-brief)")
    return f"critic:{brief}.{slug}"[:135]


def record(folder, critic_file=None, deliverable=None, runtime_home=None, scan=None, model=None):
    folder = Path(folder).resolve()
    judge_for("film-packet-v0", model)   # fail early on a missing model
    path = folder / "scorecard.json"
    scorecard = json.loads(path.read_text())
    if scorecard.get("schema") != SCHEMA:
        raise ScorecardError(f"{path} is not a {SCHEMA} scorecard")
    critic_file = Path(critic_file) if critic_file else folder / "critic.json"
    if critic_file.is_file():
        critic = json.loads(critic_file.read_text())
        held = {k: v for k, v in (scorecard["critic"] or {}).items() if k != "answered_at"}
        if scorecard["critic"] is not None and held != critic:
            raise ScorecardError(f"{path} already holds critic {scorecard['critic'].get('critic_id')}; "
                                 "build a separate scorecard folder for another critic")
        # The tool stamps when the answer was written; an agent cannot know the time.
        critic["answered_at"] = (scorecard["critic"] or {}).get("answered_at") or \
            datetime.fromtimestamp(critic_file.stat().st_mtime).astimezone().isoformat(timespec="seconds")
        scorecard["critic"] = critic
    if scorecard["critic"] is None:
        raise ScorecardError(f"no critic section: fill {critic_file} using `film_scorecard.py critic-brief {folder}`")
    validate_critic(scorecard["critic"], scorecard)
    cut = Path(scorecard["cut"]["path"])
    if cut.exists() and file_hash(cut) != scorecard["cut"]["sha256"]:
        raise ScorecardError(f"{cut} no longer matches the bytes this scorecard measured")
    staged = path.with_suffix(".json.tmp")
    staged.write_text(json.dumps(scorecard, indent=2) + "\n")
    staged.replace(path)
    records = load_deliverable_records()
    if scan is None:
        scan = records.scan_portfolio(Path(runtime_home or Path.home() / ".vrooli"))
    is_part, entry = match_version(scan, scorecard["cut"]["sha256"], deliverable)
    manifest, critic = entry["manifest"], scorecard["critic"]
    judge = judge_for(critic.get("brief"), model)
    worst = (critic["defects"] or [{}])[0]
    note = (f"Film scorecard critic {critic['critic_id']} (scorecard sha256 {file_hash(path)[:12]}): "
            f"overall {critic['overall']}/10"
            + (f"; worst defect at {worst['at']}: {worst['observation']}" if worst else "; no defects listed"))
    verdict = {
        "deliverable_id": manifest["deliverable_id"], "version": manifest["version"],
        "sha256": manifest["sha256"], "decision": "rate_only", "source": "critic-file", "judge": judge,
        "ref": str(path), "at": critic["answered_at"], "score": critic["overall"], "note": note[:1000],
    }
    reference_ids = {o["label"]: o["reference"] for o in scorecard["compared"] if o["role"] == "reference"}
    if reference_ids:
        critical = sum(d["severity"] == "critical" for d in critic["defects"])
        verdict["comparisons"] = [{"reference": reference_ids[r["label"]], "result": r["result"], "critical": critical,
                                   "cites": [str(at) for at in r["at"]]} for r in critic["references"]]
    if is_part:
        verdict["reviewed_sha256"] = scorecard["cut"]["sha256"]
    target = folder / "critic-verdict.json"
    target.write_text(json.dumps(verdict, indent=2) + "\n")
    command = (f"python3 {DELIVERABLE_RECORDS.relative_to(REPO)} verdict "
               f"--owner {entry['owner']} --record {target}")
    refusal = None
    check = getattr(records, "_verdict", None)
    if check:
        try:
            check(dict(verdict))
        except records.RecordError as exc:
            refusal = str(exc)
    return command, refusal


# ---------------------------------------------------------------- CLI

def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    verbs = parser.add_subparsers(dest="verb", required=True)
    b = verbs.add_parser("build", help="measure one exact cut and write its scorecard folder")
    b.add_argument("cut", type=Path)
    b.add_argument("out", type=Path, help="new scorecard folder")
    b.add_argument("--script", type=Path, help="script: Markdown table or paragraphs, JSON beats, captions or text")
    b.add_argument("--brief", type=Path, help="brief naming the audience and purpose (JSON or Markdown)")
    b.add_argument("--captions", type=Path, help="caption file; default: embedded track, then a same-name sidecar")
    b.add_argument("--reference", action="append", default=[], metavar="ID=CUT",
                   help="reference cut to compare against, with its stable reference id")
    b.add_argument("--previous", type=Path, help="the last version of this film")
    b.add_argument("--whisper", default=WHISPER_ENDPOINT)
    b.add_argument("--glossary", help="proper nouns or technical vocabulary for Whisper")
    b.add_argument("--max-frames", type=int, default=PROFILE["max_frames"])
    b.add_argument("--runtime-home", type=Path)
    c = verbs.add_parser("critic-brief", help="print the critic brief for a scorecard folder")
    c.add_argument("folder", type=Path)
    c.add_argument("--packet", type=Path, help="where the critic will read the packet (default: the folder's packet)")
    c.add_argument("--answer", type=Path, help="where the critic writes its JSON (default: FOLDER/critic.json)")
    r = verbs.add_parser("record", help="validate the critic section and print the verdict command")
    r.add_argument("folder", type=Path)
    r.add_argument("--critic", type=Path, help="critic JSON to place in the scorecard (default: FOLDER/critic.json)")
    r.add_argument("--deliverable", help="ID@VERSION when several versions hold the cut")
    r.add_argument("--model", required=True, help="the model that ran the critic; with the brief it names the judge")
    r.add_argument("--runtime-home", type=Path)
    args = parser.parse_args(argv)
    try:
        if args.verb == "build":
            references = [tuple(item.split("=", 1)) for item in args.reference]
            if any(len(ref) != 2 or not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]*", ref[0]) for ref in references):
                parser.error("each --reference is ID=CUT, the ID a stable reference item id")
            card = build(args.cut, args.out, script=args.script, brief=args.brief, captions=args.captions,
                         references=references, previous=args.previous, whisper=args.whisper,
                         glossary=args.glossary, runtime_home=args.runtime_home, max_frames=args.max_frames)
            m = card["machine"]
            print(json.dumps({"scorecard": str(args.out.resolve() / "scorecard.json"),
                              "frames": card["frames"]["count"], "sheets": len(card["frames"]["sheets"]),
                              "cuts": m["picture"]["cut_count"], "speech": m["speech"]["state"],
                              "findings": len(m["findings"]), "timing": card["timing"]}, indent=2))
        elif args.verb == "critic-brief":
            sys.stdout.write(critic_brief(args.folder, args.packet, args.answer))
        else:
            command, refusal = record(args.folder, args.critic, args.deliverable, args.runtime_home, model=args.model)
            print(command)
            if refusal:
                print(f"deliverable-records would refuse this record: {refusal}", file=sys.stderr)
    except (ScorecardError, FileExistsError, subprocess.CalledProcessError, json.JSONDecodeError) as exc:
        detail = exc.stderr.strip()[-400:] if isinstance(exc, subprocess.CalledProcessError) and exc.stderr else exc
        print(f"film_scorecard: {detail}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
