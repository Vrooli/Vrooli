#!/usr/bin/env python3
"""Build an ordered performance from exact matches in original and retake receipts."""

import argparse
import json
from pathlib import Path
import shutil
import wave


def pick(recipe, folders):
    candidates = {}
    for folder in folders:
        [receipt] = json.loads((folder / "takes.json").read_text())
        for segment in receipt["segments"]:
            candidates[segment["line"], segment["text"]] = folder, segment
    selected = []
    for line in recipe["lines"]:
        key = line["id"], line["text"]
        if key not in candidates:
            raise ValueError(f"No exact-text performance for {line['id']}")
        folder, segment = candidates[key]
        selected.append((folder / (line["id"] + ".wav"), segment))
    return selected


def publish(recipe, folders, output):
    selected = pick(recipe, folders)
    output.mkdir(exist_ok=False)
    cursor = 0
    segments = []
    with wave.open(str(output / "selected.wav"), "wb") as combined:
        for original, segment in selected:
            with wave.open(str(original), "rb") as source:
                spec = source.getnchannels(),source.getsampwidth(),source.getframerate()
                if not cursor:
                    combined.setnchannels(spec[0])
                    combined.setsampwidth(spec[1])
                    combined.setframerate(spec[2])
                elif spec != (combined.getnchannels(),combined.getsampwidth(),combined.getframerate()):
                    raise ValueError(f"Different audio format for {original}")
                count = source.getnframes()
                combined.writeframesraw(source.readframes(count))
            shutil.copyfile(original, output / original.name)
            segments.append(dict(segment, start=cursor/spec[2], end=(cursor+count)/spec[2],
                                 selected_from=original.parent.name))
            cursor += count
    (output / "takes.json").write_text(json.dumps([dict(file="selected.wav",segments=segments)],
                                                 indent=2,ensure_ascii=False)+"\n")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("recipe", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("take_folders", type=Path, nargs="+")
    args = parser.parse_args()
    publish(json.loads(args.recipe.read_text()), args.take_folders, args.output)
