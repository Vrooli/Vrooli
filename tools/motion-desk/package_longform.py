#!/usr/bin/env python3
"""Attach timecoded chapters and switchable captions to a rendered long-form film."""

import argparse
from itertools import groupby
import json
from pathlib import Path
import subprocess
import tempfile


def escape(value):
    return "".join("\\" + char if char in "\\=;#\n" else char for char in value)


def metadata(project, timing):
    scenes = project["scenes"]
    shots = timing["scenes"]
    if [item["id"] for item in scenes] != [item["id"] for item in shots]:
        raise ValueError("The project and rendered timeline must have identical shot order")
    fps = timing["fps"]
    rows = [";FFMETADATA1", f"title={escape(project['title'])}"]
    names = project.get("chapter_titles", {})
    for key, group in groupby(zip(scenes, shots), key=lambda pair: pair[0]["chapter"].split("/")[0].strip()):
        members = list(group)
        first_scene, first_shot = members[0]
        last = members[-1][1]
        title = names.get(key) or first_scene.get("title") or first_scene["id"]
        rows.extend(["[CHAPTER]", f"TIMEBASE=1/{fps}", f"START={first_shot['start_frame']}",
                     f"END={last['end_frame']}", f"title={escape(title)}"])
    return "\n".join(rows) + "\n"


def package(project, folder, output):
    timing = json.loads((folder / "timing.json").read_text())
    if output.resolve() == (folder / "longform.mp4").resolve():
        raise ValueError("The packaged film needs a new filename")
    with tempfile.TemporaryDirectory(prefix="chapters-", dir=output.parent) as staging:
        info, movie = Path(staging) / "chapters.txt", Path(staging) / "master.mp4"
        info.write_text(metadata(project, timing))
        subprocess.run([
            "ffmpeg", "-nostdin", "-v", "error", "-y", "-i", str(folder / "longform.mp4"),
            "-f", "ffmetadata", "-i", str(info), "-i", str(folder / "captions.srt"),
            "-map", "0:v:0", "-map", "0:a:0", "-map", "2:s:0", "-map_metadata", "1",
            "-map_chapters", "1", "-c:v", "copy", "-c:a", "copy", "-c:s", "mov_text",
            "-metadata:s:s:0", "language=eng", "-disposition:s:0", "0",
            "-movflags", "+faststart", str(movie),
        ], check=True)
        movie.replace(output)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    for arg in ("project", "render", "output"):
        parser.add_argument(arg, type=Path)
    args = parser.parse_args()
    package(json.loads(args.project.read_text()), args.render, args.output)
