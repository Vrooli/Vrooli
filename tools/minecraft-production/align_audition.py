#!/usr/bin/env python3
"""Align an Audio Tools audition for an existing Minecraft vertical edit."""

import argparse
from pathlib import Path

from short_narration import WHISPER_ENDPOINT, align_take


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("receipts", type=Path)
    parser.add_argument("take")
    parser.add_argument("--output", type=Path, help="New version directory for the aligned edit")
    parser.add_argument("--whisper", default=WHISPER_ENDPOINT)
    parser.add_argument("--glossary", help="Proper nouns or technical vocabulary for Whisper")
    args = parser.parse_args()
    align_take(args.receipts, args.take, args.whisper, args.glossary, output=args.output)
