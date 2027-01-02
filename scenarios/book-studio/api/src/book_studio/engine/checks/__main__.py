"""List the canonical Book Studio check IDs, thresholds, and owner."""
from __future__ import annotations

import argparse
import json
from pathlib import Path

from . import _RULES, list_rules


def main() -> None:
    parser = argparse.ArgumentParser(prog="checks")
    commands = parser.add_subparsers(dest="command", required=True)
    commands.add_parser("list", help="list the data-driven check registry")
    press = commands.add_parser("press-art", help="verify PDF art against source assets")
    press.add_argument("pdf", type=Path)
    press.add_argument("sources_json", type=Path, help="JSON array of page, path and sha256 records")
    keyboard = commands.add_parser("keyboard-navigation", help="replay EPUB controls in a reader page")
    keyboard.add_argument("epub", type=Path)
    keyboard.add_argument("--reader-url", required=True)
    keyboard.add_argument("--page-count", type=int, required=True)
    cover = commands.add_parser("cover-thumbnail", help="verify title readability at thumbnail sizes")
    cover.add_argument("image", type=Path)
    cover.add_argument("--title", required=True)
    audit = commands.add_parser("proof-audit", help="audit a retained proof package, covers and art provenance")
    audit.add_argument("manifest", type=Path)
    audit.add_argument("--ocr", action="store_true")
    audit.add_argument("--covers-dir", type=Path)
    audit.add_argument("--fronts-dir", type=Path)
    audit.add_argument("--require-unique-art", action="store_true")
    audit.add_argument("--ocr-cache", type=Path)
    audit.add_argument("--output", type=Path)
    args = parser.parse_args()
    if args.command == "list":
        result = {"owner": _RULES["owner"], "checks": list_rules()}
    elif args.command == "press-art":
        from .press_art import inspect_press_art

        result = inspect_press_art(args.pdf, json.loads(args.sources_json.read_text(encoding="utf-8")))
    elif args.command == "keyboard-navigation":
        from .keyboard_navigation import inspect_epub_keyboard

        result = inspect_epub_keyboard(args.epub, args.reader_url, args.page_count)
    elif args.command == "cover-thumbnail":
        from .cover import inspect_cover_thumbnail

        result = inspect_cover_thumbnail(args.image, args.title)
    else:
        from proof_audit import main as audit_main

        raise SystemExit(audit_main([
            str(args.manifest),
            *(["--ocr"] if args.ocr else []),
            *(["--covers-dir", str(args.covers_dir)] if args.covers_dir else []),
            *(["--fronts-dir", str(args.fronts_dir)] if args.fronts_dir else []),
            *(["--require-unique-art"] if args.require_unique_art else []),
            *(["--ocr-cache", str(args.ocr_cache)] if args.ocr_cache else []),
            *(["--output", str(args.output)] if args.output else []),
        ]))
    print(json.dumps(result, indent=2))


if __name__ == "__main__":
    main()
