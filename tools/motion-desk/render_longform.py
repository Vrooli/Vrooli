#!/usr/bin/env python3
"""Render source-linked landscape chapters with narration-timed image and caption cuts."""

import argparse
from bisect import bisect_right
import json
import math
from pathlib import Path
import re
import subprocess
import textwrap
import time

import numpy as np
from PIL import Image, ImageDraw

import feature_art
import feature_sound
import proof_visuals
from proof_visuals import H, W
from render import FPS, RATE, SAMPLES_PER_FRAME, read_voice, stamp_render, utc_now, write_captions, write_wav
from select_takes import pick


ENGINES = {"proof": (proof_visuals.SCENES, proof_visuals.frame),
           "kinetic": (feature_art.ART, feature_art.frame)}


def load(path):
    project = json.loads(path.read_text())
    kinds, _ = ENGINES[project.get("visual_engine", "proof")]
    scenes = project["scenes"]
    ids = [scene["id"] for scene in scenes]
    if not ids or len(set(ids)) != len(ids) or any(not re.fullmatch("[a-z][a-z0-9-]*", id) for id in ids):
        raise ValueError("Provide unique lowercase chapter IDs")
    for scene in scenes:
        if scene["kind"] not in kinds or not scene["source_beat"] or not scene["phrases"]:
            raise ValueError(f"Missing stage, evidence, or narration for {scene['id']}")
        if any(not text.strip() for text in scene["phrases"]):
            raise ValueError(f"Empty narration in {scene['id']}")
        if not .85 <= scene.get("read_speed", 1) <= 1.25:
            raise ValueError(f"Out-of-range narration tempo in {scene['id']}")
        if scene["kind"] == "equations" and not 1 <= len(scene.get("rows", ())) <= 3:
            raise ValueError(f"{scene['id']} can show up to three equation rows")
        if scene["kind"] == "bridge" and len(scene.get("nodes", ())) != 3:
            raise ValueError(f"{scene['id']} requires three points on its route")
        if "plate" in scene:
            source = (path.parent / scene["plate"]).resolve(strict=True)
            if not source.is_relative_to(path.parent.resolve()):
                raise ValueError(f"Art plate leaves the episode: {scene['id']}")
            scene["plate"] = str(source)
    return project


def timed_captions(scene, text, offset, length):
    """Split line-level takes into readable cues using approximate sentence cadence."""
    words = text.split()
    if not words or length <= 0:
        raise ValueError("A spoken passage requires text and positive duration")
    preserved = re.sub(r"(?i)\b(?:twenty|a hundred|one hundred) thousand(?: six hundred)?\b",
                       lambda match: match[0].replace(" ", "\u00a0"), text)
    chunks = textwrap.wrap(preserved, width=79, break_long_words=False, break_on_hyphens=False)
    chunks = [chunk.replace("\u00a0", " ") for chunk in chunks]
    if len(chunks) > 1 and len(chunks[-1].split()) < 3 and len(chunks[-2]) + len(chunks[-1]) < 110:
        chunks[-2:] = [" ".join(chunks[-2:])]
    spoken = 0
    for chunk in chunks:
        weight = len(chunk.split())
        yield dict(scene=scene, start_s=(offset + length*spoken/len(words))/RATE,
                   end_s=(offset + length*(spoken+weight)/len(words))/RATE,
                   text=chunk)
        spoken += weight


def align(project, takes, out):
    if (takes / "takes.json").is_file():
        expected = [{"id": f"{scene['id']}-{index:02d}", "text": line}
                    for scene in project["scenes"] for index, line in enumerate(scene["phrases"], 1)]
        pick({"lines": expected}, [takes])
    speech = []
    captions = []
    timeline = []
    cursor = 0

    def pad(seconds):
        nonlocal cursor
        frames = round(seconds*FPS)
        if frames < 0:
            raise ValueError("Negative picture hold")
        length = frames*SAMPLES_PER_FRAME
        speech.append(np.zeros(length, dtype=np.float32))
        cursor += length

    for scene in project["scenes"]:
        start = cursor
        pad(.26)
        phrases = []
        for index, text in enumerate(scene["phrases"], 1):
            take = read_voice(takes / f"{scene['id']}-{index:02}.wav", scene.get("read_speed", 1))
            phrases.append(cursor//SAMPLES_PER_FRAME)
            speech.append(take)
            captions.extend(timed_captions(scene["id"], text, cursor, len(take)))
            cursor += len(take)
            pad(.07 if index < len(scene["phrases"]) else scene.get("tail", .55))
        alignment = (-cursor) % SAMPLES_PER_FRAME
        speech.append(np.zeros(alignment, dtype=np.float32))
        cursor += alignment
        timeline.append(dict(id=scene["id"], start_frame=start//SAMPLES_PER_FRAME,
                             end_frame=cursor//SAMPLES_PER_FRAME, speech_starts=phrases,
                             source_beat=scene["source_beat"], read_speed=scene.get("read_speed", 1)))
    write_wav(out / "narration.wav", np.concatenate(speech), 1)
    if project.get("visual_engine") == "kinetic":
        write_wav(out / "original-score.wav", feature_sound.score(cursor, FPS, RATE, timeline), 2)
    return dict(fps=FPS, scenes=timeline, captions=captions, frame_count=cursor//SAMPLES_PER_FRAME,
                duration_s=cursor/RATE, caption_timing="Exact take bounds; cue splits estimated by word count")


def encode(project, timing, out):
    engine = project.get("visual_engine", "proof")
    _, frame = ENGINES[engine]
    source_image = Image.new("RGB", (W, H), (8, 15, 31))
    spans = timing["scenes"]
    total = timing["frame_count"]
    start_frames = [shot["start_frame"] for shot in spans]
    command = [
        "ffmpeg", "-nostdin", "-v", "error", "-y", "-f", "rawvideo", "-pix_fmt", "rgb24",
        "-s", f"{W}x{H}", "-framerate", str(FPS), "-i", "-", "-i", str(out / "narration.wav"),
    ]
    normalize = "loudnorm=I=-16:TP=-1.5:LRA=8"
    if engine == "kinetic":
        command += ["-i", str(out / "original-score.wav"), "-filter_complex",
                    "[1:a]pan=stereo|c0=c0|c1=c0[voice];"
                    f"[voice][2:a]amix=normalize=0,{normalize}[mix]", "-map", "0:v:0", "-map", "[mix]"]
    else:
        command += ["-map", "0:v:0", "-map", "1:a:0", "-af", normalize]
    command += [
        "-c:v", "libx264", "-threads", "4", "-preset", "veryfast", "-crf", "17", "-pix_fmt", "yuv420p",
        "-c:a", "aac", "-ar", "48000", "-b:a", "160k", "-movflags", "+faststart",
        "-metadata", f"title={project['title']}", str(out / ".longform.mp4"),
    ]
    with subprocess.Popen(command, stdin=subprocess.PIPE) as encoder:
        try:
            for index in range(total):
                shot_index = bisect_right(start_frames, index)-1
                span = spans[shot_index]
                scene = project["scenes"][shot_index]
                elapsed = index-span["start_frame"]
                remaining = span["end_frame"]-index
                step = max(0, bisect_right(span["speech_starts"], index)-1)
                # Visual reveals use shot time. The speech can cross multiple reveals without a reset.
                pace = (span["end_frame"]-span["start_frame"])*.92
                if engine == "proof":
                    pace = min(15*FPS, pace)
                progress = min(1., elapsed/max(1, pace))
                brightness = min(1, (elapsed+1)/7, remaining/7)
                image = frame(scene, step, progress, index/max(1, total-1))
                if brightness < 1:
                    image = Image.blend(source_image, image, brightness)
                encoder.stdin.write(image.tobytes())
        except BaseException:
            encoder.terminate()
            raise
        finally:
            encoder.stdin.close()
        if encoder.wait():
            raise RuntimeError("Long-form video encoder failed")
    (out / ".longform.mp4").replace(out / "longform.mp4")


def storyboard(project, out):
    _, frame = ENGINES[project.get("visual_engine", "proof")]
    contact = Image.new("RGB", (1280, math.ceil(len(project["scenes"])/4)*200), "#080f20")
    draw = ImageDraw.Draw(contact)
    for index, scene in enumerate(project["scenes"]):
        art = frame(scene, 1, .83, index/len(project["scenes"]))
        art.save(out / f"{scene['id']}.png")
        x, y = index%4*320, index//4*200
        contact.paste(art.resize((320, 180), Image.Resampling.LANCZOS), (x, y))
        draw.text((x+6, y+181), scene["id"], fill="#f5efdc")
    contact.save(out / "contact-sheet.jpg", quality=90)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("project", type=Path)
    parser.add_argument("takes", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("--storyboard", action="store_true")
    args = parser.parse_args()
    project = load(args.project)
    args.output.mkdir(parents=True, exist_ok=False)
    if args.storyboard:
        storyboard(project, args.output)
        return
    started_at, clock = utc_now(), time.monotonic()
    timing = align(project, args.takes, args.output)
    (args.output / "timing.json").write_text(json.dumps(timing, indent=2) + "\n")
    write_captions(args.output, timing["captions"])
    encode(project, timing, args.output)
    stamp_render(args.output, timing, "motion-desk/render_longform.py", started_at, clock,
                 sorted(p.name for p in args.output.glob("*.mp4")))


if __name__ == "__main__":
    main()
