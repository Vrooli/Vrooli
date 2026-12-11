#!/usr/bin/env python3
"""Turn a verified Pumpkin gameplay take and cue timings into a narrated short."""

import argparse
import json
import subprocess
from pathlib import Path


STYLES = """[Script Info]
ScriptType: v4.00+
PlayResX: 720
PlayResY: 1280
WrapStyle: 0
ScaledBorderAndShadow: yes

[V4+ Styles]
Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding
Style: Label,DejaVu Sans Mono,21,&H0086E3E1,&H00FFFFFF,&H00141D16,&H00141D16,-1,0,0,0,100,100,1,0,1,0,0,8,38,38,52,1
Style: Title,DejaVu Sans,52,&H00FFFFFF,&H00FFFFFF,&H00141D16,&H00141D16,-1,0,0,0,100,100,-1,0,1,0,0,8,38,38,85,1
Style: Cue,DejaVu Sans,42,&H00FFFFFF,&H00FFFFFF,&H00141D16,&H00141D16,-1,0,0,0,100,100,-1,0,1,0,0,2,30,30,107,1
Style: Caption,DejaVu Sans,25,&H00D8E0D9,&H00FFFFFF,&H00141D16,&H00141D16,0,0,0,0,100,100,0,0,1,0,0,2,30,30,43,1
Style: Count,DejaVu Sans Mono,21,&H00FFFFFF,&H00FFFFFF,&H00141D16,&H00141D16,-1,0,0,0,100,100,0,0,3,8,0,7,27,27,222,1

[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
"""


def run(args, directory, **kwargs):
    return subprocess.run(args, check=True, cwd=directory, **kwargs)


def duration(path, directory):
    result = run(
        ["ffprobe", "-v", "error", "-show_entries", "format=duration",
         "-of", "default=nw=1:nk=1", str(path)],
        directory, capture_output=True, text=True,
    )
    return float(result.stdout)


def timestamp(seconds):
    centiseconds = round(seconds * 100)
    minutes, within_minute = divmod(centiseconds, 6000)
    return f"{minutes // 60}:{minutes % 60:02}:{within_minute / 100:05.2f}"


def subtitle(start, end, style, text):
    layer = 1 if style == "Caption" else 0
    return f"Dialogue: {layer},{timestamp(start)},{timestamp(end)},{style},,0,0,0,,{text}"


def edit(take, output):
    events = json.loads((take / "events.json").read_text())
    if len(events) != 24 or not events[4]["was_dark"]:
        raise ValueError("Expected 24 verified updates with a dark revisit at step five")
    length = duration("gameplay.mp4", take)
    revisit = events[3]["step_done"]
    wide = events[4]["step_done"] + 0.4
    repeat = events[14]["turn"]
    finish = events[-1]["step_done"] - 1.0
    beats = [
        (0.1, events[0]["turn"] - 0.1, "A CHICKEN CAN COMPUTE",
         "Can a chicken run a program?"),
        (events[0]["turn"] - 0.1, revisit, r"WHITE TILE  →  TURN RIGHT",
         "On white, turn right. Flip the tile to black. Then move one square."),
        (revisit, wide + 1.4, r"BLACK TILE  →  TURN LEFT",
         "Back on black? Turn left, flip it to white, and move."),
        (wide + 1.4, repeat, "THE GRID REMEMBERS",
         "The chicken reads just one tile. Its last visit changed what it reads next."),
        (repeat, finish, "SAME RULE. EVERY STEP.",
         "Repeat the same local rule, and a pattern grows across the grid."),
        (finish, length - 0.03, "LANGTON’S ANT",
         "That is Langton’s ant, a simple cellular automaton."),
    ]
    lines = [
        subtitle(0, length, "Label", "CELLULAR AUTOMATA"),
        subtitle(0, length, "Title", r"The chicken algorithm"),
    ]
    inputs = []
    audio = []
    for index, (start, end, heading, sentence) in enumerate(beats):
        lines.append(subtitle(start, end, "Cue", heading))
        lines.append(subtitle(start, end, "Caption", sentence))
        text_file = f"voice-{index}.txt"
        wave_file = f"voice-{index}.wav"
        (take / text_file).write_text(sentence.replace("’", "'"))
        run(["ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i",
             f"flite=textfile={text_file}:v=slt", wave_file], take)
        inputs.extend(["-i", wave_file])
        tempo = max(1, duration(wave_file, take) / (end - start - 0.12))
        audio.append(f"[{index + 1}:a]atempo={tempo:.3f},adelay={round(start*1000)}[v{index}]")
    for event, following in zip(events, events[1:] + [{"turn": length}], strict=True):
        tile = "BLACK" if event["was_dark"] else "WHITE"
        lines.append(subtitle(event["turn"], following["turn"], "Count",
                              f"STEP {event['step']:02d} / 24   ·   {tile}"))
    (take / "edit.ass").write_text(STYLES + "\n".join(lines) + "\n")
    labels = "".join(f"[v{i}]" for i in range(len(beats)))
    audio.append(f"{labels}amix=inputs={len(beats)}:normalize=0,highpass=f=85,"
                 f"alimiter=limit=0.85,apad=whole_dur={length:.3f}[voice]")
    video = (
        "scale=720:1080,crop=720:980:0:54,pad=720:1280:0:154:color=0x161D14,"
        "drawbox=x=38:y=32:w=46:h=4:color=0xE1E386:t=fill,ass=edit.ass"
    )
    run(["ffmpeg", "-y", "-v", "error", "-i", "gameplay.mp4", *inputs,
         "-vf", video, "-filter_complex", ";".join(audio),
         "-map", "0:v", "-map", "[voice]", "-t", f"{length:.3f}",
         "-c:v", "libx264", "-threads", "4", "-preset", "fast", "-crf", "18",
         "-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "128k",
         "-movflags", "+faststart", str(output)], take)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("take", type=Path)
    parser.add_argument("output", type=Path)
    args = parser.parse_args()
    edit(args.take.resolve(), args.output.resolve())


if __name__ == "__main__":
    main()
