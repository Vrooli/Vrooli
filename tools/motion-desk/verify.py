#!/usr/bin/env python3
"""Check exact masters, cue ranges, narration signal and illustrative physics."""

import argparse
import hashlib
import json
import math
from pathlib import Path
import subprocess

import numpy as np
from PIL import Image, ImageDraw

from render import FORMATS, FPS, RATE, episode_from
from visuals import caption_lines, rolling_pose


def verify_motion():
    for lap in np.linspace(0, 1, 17):
        orbit, spin = rolling_pose(lap)
        assert math.isclose(orbit, math.pi + math.tau*lap)
        assert math.isclose(spin, 2*math.tau*lap)
    eps = 1e-5
    for ratio in (.5, 1, 2):
        angle, spin = rolling_pose(.4, ratio)
        next_angle, next_spin = rolling_pose(.4+eps, ratio)
        assert math.isclose((1+ratio)*(next_angle-angle), next_spin-spin, abs_tol=1e-12)


def check_voice(path, timing):
    raw = subprocess.check_output([
        "ffmpeg", "-v", "error", "-i", str(path), "-ac", "1", "-ar", str(RATE),
        "-f", "f32le", "-",
    ])
    signal = np.frombuffer(raw, dtype="<f4")
    assert len(signal) == round(timing["duration_s"]*RATE)
    previous = 0
    readings = []
    for cue in timing["captions"]:
        start = round(cue["start_s"]*RATE)
        end = round(cue["end_s"]*RATE)
        assert previous <= start < end <= len(signal)
        speech = signal[start:end]
        assert np.sqrt(np.mean(speech**2)) > .023
        assert np.mean(np.abs(speech) > .01) > .15
        readings.append({"text": cue["text"],
                         "rms_dbfs": float(20*np.log10(np.sqrt(np.mean(speech**2))))})
        previous = end
    return readings


def probe(path):
    raw = subprocess.check_output(["ffprobe", "-v", "error", "-show_streams",
                                   "-show_format", "-of", "json", str(path)], text=True)
    return json.loads(raw)


def digest(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def measure_sound(path, out):
    p = subprocess.run(["ffmpeg", "-v", "info", "-i", str(path), "-vn",
                        "-af", "ebur128=peak=true", "-f", "null", "-"],
                       capture_output=True, text=True, check=True)
    summary = p.stderr.rsplit("Summary:", 1)[-1].strip()
    out.write_text(summary+"\n")


def inspect(master, aspect, timing, out):
    layout = FORMATS[aspect]
    info = probe(master)
    video, audio = info["streams"]
    assert (video["codec_name"], audio["codec_name"]) == ("h264", "aac")
    assert (video["width"], video["height"]) == (layout.width, layout.height)
    assert video["avg_frame_rate"] == f"{FPS}/1"
    assert int(video["nb_frames"]) == timing["frame_count"]
    for stream in (video, audio):
        assert abs(float(stream["duration"])-timing["duration_s"]) <= 1/FPS
    for cue in timing["captions"]:
        face, lines = caption_lines(cue["text"], layout)
        assert len(lines) <= 2 and max(map(face.getlength, lines)) <= layout.width-150
    subprocess.run(["ffmpeg", "-v", "error", "-xerror", "-threads", "2",
                    "-i", str(master), "-f", "null", "-"], check=True)
    measure_sound(master, out/f"{aspect}-audio-measurement.txt")
    (out/f"{aspect}-probe.json").write_text(json.dumps(info,indent=2)+"\n")

    width, height = (252, 448) if layout.portrait else (384, 216)
    columns = min(3, len(timing["scenes"]))
    rows = math.ceil(len(timing["scenes"])/columns)
    sheet = Image.new("RGB", (width*columns, (height+24)*rows), "#101d2a")
    d = ImageDraw.Draw(sheet)
    for i, scene in enumerate(timing["scenes"]):
        cues = [cue for cue in timing["captions"] if cue["scene"] == scene["id"]]
        cue = cues[-1]
        at = (cue["start_s"] + cue["end_s"])/2
        still = out/f"{aspect}-{scene['id']}.jpg"
        subprocess.run(["ffmpeg", "-y", "-v", "error", "-threads", "2", "-ss", f"{at:.3f}",
                        "-i", str(master), "-frames:v", "1", "-vf", f"scale={width}:{height}",
                        str(still)], check=True)
        x, y = (i % columns)*width, (i // columns)*(height+24)
        sheet.paste(Image.open(still), (x, y))
        d.text((x+7,y+height+4), f"{scene['id']}  ·  {at:.2f}s", fill="#f8f1df")
    sheet.save(out/f"{aspect}-contact-sheet.jpg", quality=94)
    return {"path": str(master), "sha256": digest(master),
            "frame_count": int(video["nb_frames"]),
            "duration_s": timing["duration_s"], "width": layout.width,
            "height": layout.height, "fps": FPS, "full_av_decode": "passed"}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("episode", type=Path)
    parser.add_argument("delivery", type=Path)
    parser.add_argument("evidence", type=Path)
    args = parser.parse_args()
    project = episode_from(args.episode)
    timing = json.loads((args.delivery/"timing.json").read_text())
    assert [s["id"] for s in project["scenes"]] == [s["id"] for s in timing["scenes"]]
    assert [text for scene in project["scenes"] for text in scene["phrases"]] == [
        cue["text"] for cue in timing["captions"]]
    verify_motion()
    voice = check_voice(args.delivery/"narration.wav", timing)
    args.evidence.mkdir(parents=True, exist_ok=False)
    masters = []
    for aspect in FORMATS:
        path = args.delivery/f"{aspect}.mp4"
        if path.is_file():
            masters.append(inspect(path, aspect, timing, args.evidence))
    if not masters:
        raise ValueError("No masters to verify")
    receipt = {"episode": project["id"], "masters": masters, "caption_phrase_count": len(voice),
               "narration": voice, "physics": "verified no-slip kinematics"}
    (args.evidence/"verification.json").write_text(json.dumps(receipt,indent=2)+"\n")
    print(json.dumps({"episode": project["id"], "masters": masters},indent=2))


if __name__ == "__main__":
    main()
