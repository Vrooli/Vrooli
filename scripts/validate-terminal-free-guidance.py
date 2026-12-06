#!/usr/bin/env python3
"""Reject direct SSH/Bridge setup commands in operator-facing scenario docs."""

from __future__ import annotations

import argparse
import re
import sys
from pathlib import Path

PROHIBITED = (
    ("ssh-keygen", re.compile(r"(?<![\w-])ssh-keygen\b", re.IGNORECASE)),
    ("ssh-copy-id", re.compile(r"(?<![\w-])ssh-copy-id\b", re.IGNORECASE)),
    ("ufw", re.compile(r"(?<![\w-])ufw\s+(?:allow|deny|enable|disable|reset|status|reload|delete)\b", re.IGNORECASE)),
    ("vrooli-bridge onboard", re.compile(r"(?<![\w-])vrooli-bridge\s+onboard\b", re.IGNORECASE)),
    ("edge tls-renew", re.compile(r"(?<![\w-])edge\s+tls-renew\b", re.IGNORECASE)),
)
TECHNICAL_SECTIONS = {"api", "architecture", "decisions", "evidence", "examples", "internal", "reference", "requirements", "schemas", "security"}
QUICKSTART_NAMES = {"quickstart.md", "quick-start.md", "quick_start.md"}
GUIDANCE_SECTIONS = {"guides", "providers", "tiers", "workflows"}


def is_operator_doc(path: Path, root: Path) -> bool:
    relative = path.relative_to(root)
    if relative.parts[0] != "scenarios":
        return False
    parts = relative.parts[2:]
    if "docs" not in parts:
        return path.name.lower() == "readme.md" and len(parts) == 1
    doc_parts = parts[parts.index("docs") + 1 :]
    if any(part.lower() in TECHNICAL_SECTIONS for part in doc_parts[:-1]):
        return False
    if path.name.lower() == "release-notes.md":
        return False
    return path.name.lower() in QUICKSTART_NAMES or any(part.lower() in GUIDANCE_SECTIONS for part in doc_parts[:-1]) or (not doc_parts and path.name.lower() == "readme.md")


def scan(root: Path) -> list[tuple[Path, int, str, str]]:
    findings: list[tuple[Path, int, str, str]] = []
    paths = sorted(root.glob("scenarios/*/docs/**/*.md")) + sorted(root.glob("scenarios/*/README.md"))
    for path in paths:
        if not is_operator_doc(path, root):
            continue
        for line_number, line in enumerate(path.read_text(encoding="utf-8", errors="replace").splitlines(), 1):
            for label, pattern in PROHIBITED:
                if pattern.search(line):
                    findings.append((path, line_number, label, line.strip()))
    return findings


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--root", type=Path, default=Path(__file__).resolve().parents[1])
    root = parser.parse_args().root.resolve()
    findings = scan(root)
    if findings:
        for path, line, label, source in findings:
            print(f"{path.relative_to(root)}:{line}: prohibited operator setup command ({label}): {source}", file=sys.stderr)
        return 1
    print("Terminal-free scenario guidance: passed")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
