"""Collector: render making time, from the `render` block export tools write into their receipts.

`timing.json` (tools/motion-desk render.py, render_longform.py) and `mix.json` (tools/media-production
scene_audio.py) hold one block; `exports.json` (thumbnails.py) a list, one per image. Receipts from before
the block existed (2026-12-04), and tools that write none (Minecraft Production's vertical_edit.py and
recorders, Book Engine's package_book.py), give nothing: render time is never inferred from file times.

The workstream is named by the receipt's folders, as in media_jobs.py; `run` is the folder under `runs/`.
`wall_s` (fast, `per: run`) is the render's wall time, with `output_seconds` in drivers when known.
"""

from __future__ import annotations

import os
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import _shared  # noqa: E402

RECEIPTS = {"timing.json", "mix.json", "exports.json"}
SKIP_DIRS = {"node_modules", ".git", ".venv", "model", "__pycache__"}
UNIT = "seconds of render wall time"


def blocks(path: Path):
    """(ref, render block) pairs in one receipt."""
    data = _shared.load_json(path)
    entries = data if isinstance(data, list) else [data]
    for entry in entries:
        block = entry.get("render") if isinstance(entry, dict) else None
        if isinstance(block, dict) and isinstance(block.get("wall_s"), (int, float)) and block.get("finished_at"):
            ref = f"{path}#{entry['file']}" if isinstance(data, list) and entry.get("file") else str(path)
            yield ref, block


def run_of(path: Path, topic_dir: Path) -> str | None:
    parts = path.relative_to(topic_dir).parts
    return parts[1] if len(parts) > 2 and parts[0] == "runs" else None


def collect(topic_dir: Path, model: dict, since: str | None) -> list[dict]:
    """`since` is not used: receipts dedupe by path."""
    matcher = _shared.Matcher(_shared.workstream_ids(model))
    out = []
    for root, dirs, files in os.walk(topic_dir):
        dirs[:] = [d for d in dirs if d not in SKIP_DIRS and not d.startswith(".")]
        for name in sorted(RECEIPTS.intersection(files)):
            path = Path(root) / name
            ws = matcher.file_path(path, topic_dir)
            if not ws:
                continue
            for ref, block in blocks(path):
                at = _shared.parse_time(block["finished_at"])
                if at is None:
                    continue
                drivers = {"tool": block.get("tool")}
                if isinstance(block.get("output_seconds"), (int, float)):
                    drivers["output_seconds"] = block["output_seconds"]
                out.append(_shared.reading(at, ws, "fast", "wall_s", _shared.rounded(block["wall_s"], 3),
                                           UNIT, "render", ref, per="run", run=run_of(path, topic_dir),
                                           drivers={k: v for k, v in drivers.items() if v is not None}))
    return out
