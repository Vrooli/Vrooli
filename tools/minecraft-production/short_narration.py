#!/usr/bin/env python3
"""Synthesize spoken beats through Audio Tools and align the written copy with Whisper."""

import argparse
import json
from pathlib import Path
import re
import subprocess
import sys
import wave

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "media-production"))
from narration import WHISPER_ENDPOINT, align, align_take, transcribe


def synthesize(script, output, voice, speed, whisper):
    output.mkdir(parents=True, exist_ok=True)
    beats = []
    for name, copy in json.loads(script.read_text()):
        groups = [part.split() for part in copy.split("|")]
        text = " ".join(word for group in groups for word in group)
        caption_phrases = groups if len(groups) > 1 else None
        if caption_phrases and any(not group or len(" ".join(group)) > 28 for group in groups):
            raise ValueError(f"Invalid caption phrases in {name}")
        if not re.fullmatch(r"[a-z][a-z0-9_-]*", name):
            raise ValueError(f"Invalid beat name {name!r}")
        path = output / f"{name}.wav"
        response = subprocess.check_output([
            "audio-tools", "tts", "synthesize", "--text", text, "--voice", voice,
            "--speed", str(speed), "--format", "wav", "--out", str(path),
            "--json", "--json-metadata-only",
        ], text=True)
        with wave.open(str(path)) as audio:
            duration = audio.getnframes() / audio.getframerate()
        cues = align(text, transcribe(path, whisper), duration, caption_phrases)
        beats.append(dict(id=name, text=text, audio=path.name, duration=duration,
                          provider=json.loads(response), cues=cues))
        print(f"{name:8} {duration:5.2f}s", flush=True)
    (output / "beats.json").write_text(json.dumps(beats, indent=2) + "\n")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("script", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("--voice", default="voice.masculine.warm")
    parser.add_argument("--speed", type=float, default=.98)
    parser.add_argument("--whisper", default=WHISPER_ENDPOINT)
    args = parser.parse_args()
    synthesize(args.script, args.output, args.voice, args.speed, args.whisper)
