#!/usr/bin/env python3
"""Deprecated compatibility shim for the poster compiler.

Poster composition and the durable poster library moved to Graphics Studio:
`scenarios/graphics-studio/poster_library/`, with data in
`scenarios/graphics-studio/catalog/` and storage in
`~/.vrooli/data/vrooli/graphics-studio/posters/`.

Use: PYTHONPATH=scenarios/graphics-studio python3 -m poster_library --help
See: scenarios/graphics-studio/docs/guides/poster-library.md
"""
from __future__ import annotations

import runpy
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "scenarios" / "graphics-studio"))
runpy.run_module("poster_library", run_name="__main__")
