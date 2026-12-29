#!/usr/bin/env python3
"""Reference film critic: probe a video's technical form and cite the defects it finds.

A critic is a *brief* separate from the maker. This one is deterministic so it can be calibrated reproducibly; a
model-backed brief would judge story and pacing and cite the same structural labels. It reads one video and prints:

    {"score": 0..10, "defects": ["<label>", ...]}

Labels are the shared film defect vocabulary (`fixtures/film.json`). The score is a convenience; calibration counts only
the defects. It abstains (no defects) when it cannot read the file, so a missing tool never grades a video as passing.

Usage:
  python3 tools/assessment/critics/film_viewer_v1.py <video>
"""
from __future__ import annotations

import json
from pathlib import Path
import shutil
import subprocess
import sys

MIN_SECONDS = 3.0
MIN_HEIGHT = 720


def probe(path: Path) -> dict | None:
    binary = shutil.which("ffprobe")
    if binary is None:
        return None
    completed = subprocess.run([binary, "-v", "error", "-print_format", "json", "-show_format", "-show_streams", str(path)],
                               capture_output=True, text=True, timeout=120)
    if completed.returncode != 0:
        return None
    try:
        return json.loads(completed.stdout)
    except json.JSONDecodeError:
        return None


def review(path: Path) -> dict:
    data = probe(path)
    if data is None:
        return {"score": 0, "defects": []}
    defects = []
    streams = data.get("streams") or []
    has_video = any(s.get("codec_type") == "video" for s in streams)
    has_audio = any(s.get("codec_type") == "audio" for s in streams)
    heights = [s.get("height") or 0 for s in streams if s.get("codec_type") == "video"]
    try:
        duration = float(data.get("format", {}).get("duration") or 0)
    except (TypeError, ValueError):
        duration = 0.0
    if not has_video:
        defects.append("no_video")
    if not has_audio:
        defects.append("no_audio")
    if duration and duration < MIN_SECONDS:
        defects.append("too_short")
    if heights and max(heights) < MIN_HEIGHT:
        defects.append("low_resolution")
    return {"score": max(0, 10 - 2 * len(defects)), "defects": defects}


def main(argv: list[str] | None = None) -> int:
    args = argv if argv is not None else sys.argv[1:]
    if len(args) != 1:
        print("usage: film_viewer_v1.py <video>", file=sys.stderr)
        return 2
    path = Path(args[0])
    # Abstain (a non-zero exit the runner skips) when the file cannot be probed, so a missing tool never
    # records a zero for a video the critic could not read.
    if probe(path) is None:
        print("abstain: cannot probe", file=sys.stderr)
        return 3
    print(json.dumps(review(path)))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
