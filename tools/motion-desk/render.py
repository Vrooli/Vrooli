#!/usr/bin/env python3
"""Render an editable Motion Desk episode to captioned MP4 and audio stems."""

import argparse
from bisect import bisect_right
import json
from pathlib import Path
import re
import subprocess

import numpy as np

from visuals import Layout, SCENES, frame

FPS = 30
RATE = 48000
SAMPLES_PER_FRAME = RATE // FPS
FORMATS = {"landscape": Layout(1280, 720), "portrait": Layout(720, 1280)}


def episode_from(path):
    project = json.loads(path.read_text())
    seen = set()
    for scene in project["scenes"]:
        name = scene["id"]
        if not re.fullmatch("[a-z][a-z0-9-]*", name) or name in seen:
            raise ValueError(f"Invalid or duplicate scene ID {name!r}")
        seen.add(name)
        if scene["kind"] not in SCENES:
            raise ValueError(f"Unknown scene kind {scene['kind']}")
        keys = scene["motion"]
        if (len(keys) < 2 or keys[0][0] != 0 or keys[-1][0] != 1
                or any(left[0] >= right[0] for left, right in zip(keys, keys[1:]))
                or any(not 0 <= k[1] <= 1 for k in keys)):
            raise ValueError(f"{name}: motion needs increasing times across the unit interval")
        if scene.get("tail", 0) < 0 or not scene["phrases"] or not all(scene["phrases"]):
            raise ValueError(f"{name}: nonnegative tail and spoken phrases required")
    if not seen:
        raise ValueError("At least one scene is required")
    return project


def read_voice(path, tempo=1):
    raw = subprocess.check_output([
        "ffmpeg", "-v", "error", "-i", str(path), "-ac", "1", "-ar", str(RATE),
        *(["-af", f"atempo={tempo:.5f}"] if tempo != 1 else []),
        "-f", "f32le", "-",
    ])
    samples = np.frombuffer(raw, dtype="<f4")
    if not np.isfinite(samples).all():
        raise ValueError(f"Invalid samples in {path}")
    voiced = np.flatnonzero(np.abs(samples) > .01)
    if not len(voiced):
        raise ValueError(f"No audible narration in {path}")
    start = max(0, voiced[0] - round(RATE*.055))
    end = min(len(samples), voiced[-1] + round(RATE*.09))
    samples = samples[start:end].copy()
    fade = min(round(.018 * RATE), len(samples)//8)
    if fade:
        samples[:fade] *= np.linspace(0, 1, fade)
        samples[-fade:] *= np.linspace(1, 0, fade)
    rms = np.sqrt(np.mean(samples**2))
    return samples * min(.084/rms, .78/np.max(np.abs(samples)))


def write_wav(path, samples, channels):
    subprocess.run(["ffmpeg", "-y", "-v", "error", "-f", "f32le", "-ar", str(RATE),
                    "-ac", str(channels), "-i", "-", "-c:a", "pcm_s24le", str(path)],
                   input=np.asarray(samples, dtype="<f4").tobytes(), check=True)


def track_audio(project, voice_dir, out):
    """Place each original audio take once and derive subtitle windows from samples."""
    track = []
    captions = []
    scenes = []
    cursor = 0

    def pad(count):
        nonlocal cursor
        track.append(np.zeros(count, dtype=np.float32))
        cursor += count

    for scene in project["scenes"]:
        start = cursor
        pad(round(RATE*.19))
        for index, text in enumerate(scene["phrases"], 1):
            voice = read_voice(voice_dir / f"{scene['id']}-{index:02}.wav")
            cue_start = cursor
            track.append(voice)
            cursor += len(voice)
            captions.append({"scene": scene["id"], "start_s": cue_start/RATE,
                             "end_s": cursor/RATE, "text": text})
            if index < len(scene["phrases"]):
                pad(round(RATE*.105))
        pad(round(RATE * scene.get("tail", .4)))
        pad(-cursor % SAMPLES_PER_FRAME)
        scenes.append({"id": scene["id"], "start_frame": start//SAMPLES_PER_FRAME,
                       "end_frame_exclusive": cursor//SAMPLES_PER_FRAME})
    speech = np.concatenate(track)
    score = score_audio(len(speech), scenes)
    stereo_speech = np.column_stack([speech, speech])
    write_wav(out / "narration.wav", stereo_speech, 2)
    write_wav(out / "score-and-foley.wav", score, 2)
    mix = stereo_speech + score
    write_wav(out / "mix.wav", mix, 2)
    return {"fps": FPS, "frame_count": cursor//SAMPLES_PER_FRAME,
            "duration_s": cursor/RATE, "scenes": scenes, "captions": captions}


def score_audio(count, scenes):
    time = np.arange(count, dtype=np.float32)/RATE
    duration = count/RATE
    envelope = np.minimum(np.clip(time/.5, 0, 1), np.clip((duration-time)/1.1, 0, 1))
    drone = (.004*np.sin(2*np.pi*110*time) + .003*np.sin(2*np.pi*164.81*time))
    score = np.column_stack((drone, drone)) * envelope[:,None]

    def pluck(start, freq, gain, decay, pan):
        offset = round(start*RATE)
        size = min(count-offset, round(decay*6*RATE))
        if size <= 0:
            return
        t = np.arange(size)/RATE
        chirp = np.sin(2*np.pi*freq*t) + .3*np.sin(2*np.pi*freq*2.17*t)
        tone = gain*chirp*np.exp(-t/decay)*np.clip(t/.012, 0, 1)
        score[offset:offset+size] += tone[:,None]*np.array([1-pan,pan])

    notes = (220, 329.63, 261.63, 392, 246.94, 329.63, 293.66, 440)
    for index, start in enumerate(np.arange(.25, duration-.5, .87)):
        pluck(start, notes[index % len(notes)], .012, .29, .31+.38*(index%2))
    for scene in scenes:
        start = scene["start_frame"]/FPS
        pluck(start+.06, 740, .021, .055, .5)
    return score


def timecode(seconds, separator):
    milliseconds = round(seconds * 1000)
    seconds, fraction = divmod(milliseconds, 1000)
    minutes, second = divmod(seconds, 60)
    hour, minute = divmod(minutes, 60)
    return f"{hour:02}:{minute:02}:{second:02}{separator}{fraction:03}"


def write_captions(out, cues):
    for extension, sep, prefix in (("srt", ",", ""), ("vtt", ".", "WEBVTT\n\n")):
        blocks = []
        for index, cue in enumerate(cues, 1):
            start = timecode(cue["start_s"], sep)
            end = timecode(cue["end_s"], sep)
            blocks.append(f"{index}\n{start} --> {end}\n{cue['text']}")
        (out / f"captions.{extension}").write_text(prefix + "\n\n".join(blocks) + "\n")


def render(project, timing, layout, mix, path, captions=True):
    cues = timing["captions"]
    scene_starts = [scene["start_frame"] for scene in timing["scenes"]]
    cue_starts = [cue["start_s"] for cue in cues]
    frames = timing["frame_count"]
    command = [
        "ffmpeg", "-loglevel", "warning", "-y", "-filter_threads", "2", "-f", "rawvideo",
        "-pix_fmt", "rgb24", "-s", f"{layout.width}x{layout.height}", "-framerate", str(FPS),
        "-i", "-", "-i", str(mix), "-map", "0:v:0", "-map", "1:a:0", "-c:v", "libx264",
        "-threads", "4", "-preset", "fast", "-crf", "17", "-pix_fmt", "yuv420p",
        "-c:a", "aac", "-b:a", "192k", "-movflags", "+faststart",
        "-metadata", f"title={project['title']}", str(path),
    ]
    with subprocess.Popen(command, stdin=subprocess.PIPE) as process:
        try:
            for index in range(frames):
                scene_index = bisect_right(scene_starts, index)-1
                span = timing["scenes"][scene_index]
                local = (index-span["start_frame"]) / max(
                    1, span["end_frame_exclusive"]-span["start_frame"]-1)
                current = index/FPS
                cue_index = bisect_right(cue_starts, current)-1
                cue = cues[cue_index] if cue_index >= 0 else None
                text = cue["text"] if captions and cue and current < cue["end_s"] else ""
                image = frame(project, layout, project["scenes"][scene_index], local,
                              index/max(1, frames-1), text)
                process.stdin.write(image.tobytes())
        except BaseException:
            process.terminate()
            raise
        finally:
            process.stdin.close()
        if process.wait():
            raise RuntimeError(f"FFmpeg could not render {path}")
    print(f"Rendered {path} ({frames/FPS:.3f}s)", flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("episode", type=Path)
    parser.add_argument("voice_dir", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("--format", choices=(*FORMATS, "both"), default="both")
    parser.add_argument("--clean", action="store_true", help="Render picture without burned captions")
    parser.add_argument("--storyboard", action="store_true", help="Make stills without rendering audio/video")
    args = parser.parse_args()
    project = episode_from(args.episode)
    args.output.mkdir(parents=True, exist_ok=False)
    formats = FORMATS if args.format == "both" else {args.format: FORMATS[args.format]}
    if args.storyboard:
        for name, layout in formats.items():
            for scene in project["scenes"]:
                frame(project, layout, scene, .78, .5).save(
                    args.output / f"{name}-{scene['id']}.png")
        return
    timing = track_audio(project, args.voice_dir, args.output)
    (args.output / "timing.json").write_text(json.dumps(timing, indent=2) + "\n")
    write_captions(args.output, timing["captions"])
    for name, layout in formats.items():
        render(project, timing, layout, args.output / "mix.wav",
               args.output / f"{name}.mp4", not args.clean)


if __name__ == "__main__":
    main()
