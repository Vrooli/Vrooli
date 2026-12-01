#!/usr/bin/env python3
"""Assemble a full-bleed vertical cut from source ranges, narration, and a sound bed."""

import argparse
import json
import math
from pathlib import Path
import subprocess
import sys
import tempfile

from disk_job import disk_job
from motion_graphics import compile_graphics

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "media-production"))
from scene_audio import load_master

WIDTH, HEIGHT, FPS = 1080, 1920, 30
STYLES = r"""[Script Info]
ScriptType: v4.00+
PlayResX: 1080
PlayResY: 1920
WrapStyle: 2
ScaledBorderAndShadow: yes

[V4+ Styles]
Format: Name,Fontname,Fontsize,PrimaryColour,SecondaryColour,OutlineColour,BackColour,Bold,Italic,Underline,StrikeOut,ScaleX,ScaleY,Spacing,Angle,BorderStyle,Outline,Shadow,Alignment,MarginL,MarginR,MarginV,Encoding
Style: dialogue,DejaVu Sans,55,&H00FFF9EE,&H00FFF9EE,&H0014110E,&H7814110E,-1,0,0,0,100,100,-1,0,1,5,2,2,88,140,445,1
Style: emphasis,DejaVu Sans,64,&H0083E9FF,&H0083E9FF,&H0014110E,&H6014110E,-1,0,0,0,100,100,-1,0,1,6,3,2,88,140,445,1
Style: callout,DejaVu Sans,68,&H00FFF6DF,&H00FFF6DF,&H00241B15,&H20241B15,-1,0,0,0,100,100,1,0,3,10,0,5,80,130,360,1
Style: quiet,DejaVu Sans,50,&H00FFF9EE,&H00FFF9EE,&H0014110E,&H6814110E,-1,-1,0,0,100,100,-1,0,1,4,2,2,88,140,445,1

[Events]
Format: Layer,Start,End,Style,Name,MarginL,MarginR,MarginV,Effect,Text
"""
STYLE_NAMES = {"dialogue", "emphasis", "quiet"}


def run(*args, **kwargs):
    return subprocess.run(args, check=True, **kwargs)


def ffmpeg(*args, **kwargs):
    run("ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "error", "-y",
        "-filter_threads", "4", "-filter_complex_threads", "4", *args, **kwargs)


def video_encoding(encoder, intermediate=False):
    quality = "16" if intermediate else "18"
    if encoder == "h264_nvenc":
        return ("-c:v", encoder, "-preset", "p4", "-tune", "hq", "-rc", "vbr",
                "-cq", quality, "-b:v", "0")
    return ("-c:v", encoder, "-threads", "4", "-preset",
            "veryfast" if intermediate else "fast", "-crf", quality)


def duration(path):
    result = run("ffprobe", "-v", "error", "-show_entries", "format=duration",
                 "-of", "csv=p=0", str(path), capture_output=True, text=True)
    return float(result.stdout)


def timecode(seconds, ass=True):
    base = 100 if ass else 1000
    hours, remaining = divmod(round(base * seconds), base * 3600)
    minutes, remaining = divmod(remaining, base * 60)
    whole, fraction = divmod(remaining, base)
    if ass:
        return f"{hours}:{minutes:02}:{whole:02}.{fraction:02}"
    return f"{hours:02}:{minutes:02}:{whole:02},{fraction:03}"


def compile_captions(voice, out, length, callouts=(), graphics=()):
    ass = [STYLES, *compile_graphics(graphics, length, timecode)]
    srt = []
    last_end = 0
    for beat, placement in voice:
        start = placement["at"]
        style = placement.get("style", "dialogue")
        # Placement is measured from the top of frame, in output pixels.
        y = placement.get("caption_y", 1430)
        if not 290 <= y <= 1500 or style not in STYLE_NAMES:
            raise ValueError(f"Invalid caption placement for {beat['id']}")
        if start < last_end - .001 or start + beat["duration"] > length + .001:
            raise ValueError(f"Narration overlaps or exceeds cut at {beat['id']}")
        last_end = start + beat["duration"]
        for cue in beat["cues"]:
            before, after = start + cue["start"], start + cue["end"]
            text = cue["text"]
            if any(mark in text for mark in "{}\\\n"):
                raise ValueError(f"Unsupported character in subtitle {text!r}")
            ass.append(
                f"Dialogue: 2,{timecode(before)},{timecode(after)},{style},,0,0,0,,"
                rf"{{\pos(510,{y})}}{text}"
            )
            srt.append(f"{len(srt)+1}\n{timecode(before, False)} --> "
                       f"{timecode(after, False)}\n{text}\n")
    for cue in callouts:
        start, end, text = cue["start"], cue["end"], cue["text"]
        y = cue.get("y", 350)
        if not 0 <= start < end <= length or not 290 <= y <= 1500:
            raise ValueError(f"Callout outside the cut or safe region: {cue}")
        if not text or len(text) > 28 or any(mark in text for mark in "{}\\\n"):
            raise ValueError(f"Invalid callout text: {text!r}")
        ass.append(
            f"Dialogue: 1,{timecode(start)},{timecode(end)},callout,,0,0,0,,"
            rf"{{\pos(510,{y})}}{text}"
        )
    (out / "captions.ass").write_text("\n".join(ass) + "\n")
    (out / "captions.srt").write_text("\n".join(srt) + "\n")


def shot_frames(shot):
    count = round(float(shot["duration"]) * FPS)
    if count < 1 or not math.isclose(count / FPS, shot["duration"], abs_tol=.0001):
        raise ValueError(f"Shot duration must align to a {FPS} fps frame: {shot}")
    return count


def assemble_picture(shots, root, temporary, encoder):
    clips = []
    lengths = {}
    for index, shot in enumerate(shots):
        source = (root / shot["source"]).resolve(strict=True)
        start = shot.get("in", 0)
        speed = shot.get("speed", 1)
        frames = shot_frames(shot)
        source_take = frames / FPS * speed
        if source not in lengths:
            lengths[source] = duration(source)
        if speed <= 0 or start < 0 or start + source_take > lengths[source] + 1/FPS:
            raise ValueError(f"Invalid source range: {shot}")
        zoom = shot.get("zoom", 1)
        focus_x = shot.get("focus_x", .5)
        focus_y = shot.get("focus_y", .5)
        if zoom < 1 or not 0 <= focus_x <= 1 or not 0 <= focus_y <= 1:
            raise ValueError(f"Invalid crop: {shot}")
        width = round(WIDTH * zoom / 2) * 2
        height = round(HEIGHT * zoom / 2) * 2
        filt = (f"setpts=(PTS-STARTPTS)/{speed},fps={FPS},"
                f"scale={width}:{height}:force_original_aspect_ratio=increase:"
                "force_divisible_by=2:flags=lanczos,"
                f"crop={WIDTH}:{HEIGHT}:(iw-ow)*{focus_x}:(ih-oh)*{focus_y},"
                "setsar=1,tpad=stop_mode=clone:stop_duration=0.1")
        clip = temporary / f"shot-{index:03}.mp4"
        ffmpeg("-ss", str(start), "-t", f"{source_take + .1:.4f}", "-i", str(source),
               "-an", "-vf", filt, "-frames:v", str(frames), *video_encoding(encoder, intermediate=True),
               "-pix_fmt", "yuv420p",
               str(clip))
        if abs(duration(clip) - frames / FPS) > .002:
            raise ValueError(f"Rendered shot has the wrong length: {shot}")
        clips.append(f"file '{clip.name}'\n")
    listing = temporary / "shots.ffconcat"
    listing.write_text("ffconcat version 1.0\n" + "".join(clips))
    base = temporary / "picture.mp4"
    ffmpeg("-f", "concat", "-safe", "1", "-i", str(listing), "-c", "copy", str(base))
    return base


def legacy_audio(voice, voice_dir, bed):
    inputs, tracks = [], []
    for index, (beat, placement) in enumerate(voice, 1):
        inputs += ["-i", str(voice_dir / beat["audio"])]
        delay = round(1000 * placement["at"])
        tracks.append(f"[{index}:a]aresample=48000,aformat=channel_layouts=stereo,"
                      f"highpass=f=75,adelay={delay}:all=1[v{index}]")
    labels = "".join(f"[v{index}]" for index in range(1, len(voice) + 1))
    tracks.append(f"{labels}amix=inputs={len(voice)}:normalize=0[voice]")
    tracks.append(f"[{len(voice)+1}:a]aresample=48000,aformat=channel_layouts=stereo[bed]")
    tracks.append("[voice][bed]amix=inputs=2:normalize=0,"
                  "loudnorm=I=-16:TP=-1.5:LRA=8,aresample=48000,apad[a]")
    return [*inputs, "-i", str(bed), "-filter_complex", ";".join(tracks)], "[a]"


def export_picture(base, audio_args, output, length, encoder):
    inputs, audio_map = audio_args
    deliverable = output.with_name(f".{output.stem}.render.mp4")
    ffmpeg("-i", str(base), *inputs,
           "-vf", "ass=captions.ass", "-map", "0:v", "-map", audio_map, "-t", f"{length:.6f}",
           *video_encoding(encoder), "-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "192k",
           "-movflags", "+faststart", str(deliverable), cwd=output.parent)
    deliverable.replace(output)


def assemble_audio(voice, voice_dir, bed, base, output, length, encoder):
    export_picture(base, legacy_audio(voice, voice_dir, bed), output, length, encoder)


def scene_caption_placements(beats, narration):
    authored = {placement["beat"]: placement for placement in narration}
    if len(authored) != len(narration) or authored.keys() - {beat["id"] for beat in beats}:
        raise ValueError("Caption placements must identify distinct lines from the scene audio")
    for beat in beats:
        placement = authored.get(beat["id"], {})
        start = beat["at"]
        if not math.isclose(placement.get("at", start), start, rel_tol=0, abs_tol=.000001):
            raise ValueError(f"Caption placement differs from scene audio timing at {beat['id']}")
        style = {key: placement[key] for key in ("style", "caption_y") if key in placement}
        yield beat, beat | style


def edit(manifest, output, encoder):
    plan = json.loads(manifest.read_text())
    root = manifest.parent.resolve()
    length = sum(map(shot_frames, plan["shots"])) / FPS
    if length < plan.get("minimum_duration", 1):
        raise ValueError("The cut is shorter than its required runtime")
    if "scene_audio" in plan:
        master, beats = load_master(root / plan["scene_audio"], length)
        voice = list(scene_caption_placements(beats, plan.get("narration", ())))
        audio_args = (["-i", str(master)], "1:a:0")
    else:
        voice_dir = root / plan["voice_dir"]
        bed = root / plan["sound_bed"]
        beats = {beat["id"]: beat for beat in json.loads((voice_dir / "beats.json").read_text())}
        voice = [(beats[place["beat"]], place) for place in plan["narration"]]
        if not voice or duration(bed) + .01 < length:
            raise ValueError("The cut needs narration and a sound bed spanning its required runtime")
        audio_args = legacy_audio(voice, voice_dir, bed)
    output.parent.mkdir(parents=True, exist_ok=True)
    with disk_job(output.parent, "vertical-edit", 2 * 1024**3):
        compile_captions(voice, output.parent, length, plan.get("callouts", ()),
                         plan.get("graphics", ()))
        with tempfile.TemporaryDirectory(prefix="vertical-edit-", dir=output.parent) as temp:
            base = assemble_picture(plan["shots"], root, Path(temp), encoder)
            export_picture(base, audio_args, output, length, encoder)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("manifest", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("--encoder", choices=("libx264", "h264_nvenc"), default="libx264")
    args = parser.parse_args()
    edit(args.manifest, args.output.resolve(), args.encoder)
