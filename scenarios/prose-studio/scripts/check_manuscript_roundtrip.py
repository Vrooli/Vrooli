"""Import a full-length Markdown novel through the real UI and round-trip it.

The input is read-only unless --number-headings is set, in which case a
disposable copy with numbered level-two chapter headings is made inside the
isolated TestBrowserDesk fixture. An optional --plan JSON file or document adds
a local-only check that the plan panel enables Check plan for numbered chapter 1
against unnumbered plan chapter titles without sending a semantic request. No
live library or production store is touched. Playwright uses the production UI
build and `/usr/bin/google-chrome` by default.
"""

import argparse
import json
import os
import re
import subprocess
import tempfile
import time
from pathlib import Path

from playwright.sync_api import sync_playwright

from manuscript_roundtrip_browser import (
    assert_no_document_overflow,
    run_browser,
    verify_server,
    wait_value,
)

ROOT = Path(__file__).resolve().parents[1]
CHAPTER_HEADING = re.compile(r"^## ([^\r\n]+)(?:\r?\n|$)", re.M)
DOCUMENT_TITLE = re.compile(r"^# ([^\r\n]+)(?:\r?\n|$)")
FENCE_OPEN = re.compile(r"^ {0,3}(`{3,}|~{3,})(.*)$")


def without_fenced_code(text: str) -> str:
    lines = []
    fence: tuple[str, int] | None = None
    for line in text.splitlines(keepends=True):
        raw = line.rstrip("\r\n")
        ending = line[len(raw) :]
        masked = re.sub(r"[^\r\n]", " ", raw) + ending
        if fence:
            char, length = fence
            close = rf"^ {{0,3}}{re.escape(char)}{{{length},}}[ \t]*$"
            if re.match(close, raw):
                fence = None
            lines.append(masked)
            continue
        match = FENCE_OPEN.match(raw)
        if match:
            marker, info = match.group(1), match.group(2)
            if not (marker.startswith("`") and "`" in info):
                fence = (marker[0], len(marker))
                lines.append(masked)
                continue
        lines.append(line)
    return "".join(lines)


def number_headings(text: str) -> str:
    masked = without_fenced_code(text)
    edits = []
    for count, match in enumerate(CHAPTER_HEADING.finditer(masked), 1):
        heading = match.group(1).strip()
        if not re.match(r"^\d+\.\s", heading):
            edits.append((match.start(1), match.end(1), f"{count}. {heading}"))
    output = []
    position = 0
    for start, end, replacement in edits:
        output.append(text[position:start])
        output.append(replacement)
        position = end
    output.append(text[position:])
    return "".join(output)


def parse_novel(text: str) -> tuple[str, list[dict]]:
    masked = without_fenced_code(text)
    title_match = DOCUMENT_TITLE.match(masked)
    if not title_match:
        raise AssertionError("missing document title")
    headings = list(CHAPTER_HEADING.finditer(masked))
    chapters = []
    for i, match in enumerate(headings):
        end = headings[i + 1].start() if i + 1 < len(headings) else len(text)
        chapters.append(
            {
                "title": text[match.start(1) : match.end(1)].strip(),
                "text": text[match.end() : end],
            }
        )
    title = text[title_match.start(1) : title_match.end(1)].strip()
    return title, chapters


def validate_plan(raw: str) -> dict:
    try:
        parsed = json.loads(raw)
    except json.JSONDecodeError as exc:
        raise AssertionError(f"plan is not valid JSON: {exc}") from exc
    if not isinstance(parsed, dict):
        raise AssertionError("plan JSON must be an object")
    if not isinstance(parsed.get("title"), str) or not parsed["title"].strip():
        raise AssertionError("plan needs a nonempty string title")
    if not isinstance(parsed.get("continuity"), str) or not parsed["continuity"].strip():
        raise AssertionError("plan needs a nonempty string continuity")
    chapters = parsed.get("chapters")
    if not isinstance(chapters, list) or not chapters:
        raise AssertionError("plan needs a nonempty chapters list")
    for index, chapter in enumerate(chapters, 1):
        if (
            not isinstance(chapter, dict)
            or not isinstance(chapter.get("title"), str)
            or not chapter["title"].strip()
        ):
            raise AssertionError(f"plan chapter {index} needs a nonempty title")
    return parsed



def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("markdown", type=Path, help="Full-length novel Markdown file")
    parser.add_argument(
        "--evidence-dir",
        type=Path,
        default=None,
        help="Directory for screenshots, download and concise log (default: input parent)",
    )
    parser.add_argument(
        "--dist",
        type=Path,
        default=ROOT / "ui/dist",
        help="Production UI build directory",
    )
    parser.add_argument(
        "--chrome",
        default=os.environ.get("CHROMIUM_BIN", "/usr/bin/google-chrome"),
        help="Chrome executable (default /usr/bin/google-chrome)",
    )
    parser.add_argument(
        "--min-words",
        type=int,
        default=50000,
        help="Minimum accepted source and chapter-prose words (default 50000)",
    )
    parser.add_argument(
        "--expected-chapters",
        type=int,
        default=24,
        help="Exact expected level-two chapter count (default 24)",
    )
    parser.add_argument(
        "--number-headings",
        action="store_true",
        help="Number level-two headings in a disposable copy before import",
    )
    parser.add_argument(
        "--video",
        action="store_true",
        help="Record Playwright video as manuscript.webm and hold major steps 2.5s",
    )
    parser.add_argument(
        "--plan",
        default=None,
        metavar="JSON",
        help=(
            "Optional plan JSON file or JSON document to check in the Continuity "
            "plan panel for numbered chapter 1 against unnumbered plan titles"
        ),
    )
    args = parser.parse_args()
    if args.expected_chapters < 2:
        raise SystemExit("--expected-chapters must be at least 2")
    if args.min_words < 1:
        raise SystemExit("--min-words must be at least 1")
    source = args.markdown.resolve(strict=True)
    evidence = (args.evidence_dir or source.parent).resolve()
    evidence.mkdir(parents=True, exist_ok=True)
    dist = args.dist.resolve(strict=True)
    chrome = Path(args.chrome)
    if not chrome.is_file():
        raise SystemExit(f"Chrome executable not found: {chrome}")

    original = source.read_text(encoding="utf-8")
    if "\0" in original:
        raise AssertionError("input contains a NUL byte")
    source_words = len(original.split())
    if source_words < args.min_words:
        raise AssertionError(
            f"source has {source_words} words; expected at least {args.min_words}"
        )
    source_title, chapters = parse_novel(original)
    if len(chapters) < 2:
        raise AssertionError(f"expected at least 2 chapters, found {len(chapters)}")
    if len(chapters) != args.expected_chapters:
        raise AssertionError(
            f"source has {len(chapters)} chapters; "
            f"expected {args.expected_chapters}"
        )
    log = [
        "Prose Studio full-length manuscript roundtrip",
        f"input: {source}",
        f"source words: {source_words}",
        f"server: disposable TestBrowserDesk loopback store",
        f"ui dist: {dist}",
        f"chrome: {chrome}",
        f"number headings: {args.number_headings}",
    ]
    if args.video:
        log.append("video: enabled")
    with tempfile.TemporaryDirectory(prefix="prose-manuscript-") as folder_name:
        folder = Path(folder_name)
        if args.number_headings:
            prepared = number_headings(original)
            input_path = folder / "novel-numbered.md"
            input_path.write_text(prepared, encoding="utf-8")
            source_title, chapters = parse_novel(prepared)
        else:
            input_path = source
        if len(chapters) != args.expected_chapters:
            raise AssertionError(
                f"prepared input has {len(chapters)} chapters; "
                f"expected {args.expected_chapters}"
            )
        body_words = sum(len(c["text"].split()) for c in chapters)
        if body_words < args.min_words:
            raise AssertionError(
                f"chapter prose has {body_words} words; "
                f"expected at least {args.min_words}"
            )
        log.append(f"title: {source_title}")
        log.append(f"chapters: {len(chapters)}")
        log.append(f"body words: {body_words}")
        log.append("headings: " + " | ".join(c["title"] for c in chapters))
        plan_path = None
        plan = None
        if args.plan is not None:
            supplied = Path(args.plan).expanduser()
            if supplied.is_file():
                plan_path = supplied.resolve()
                plan_text = plan_path.read_text(encoding="utf-8")
            else:
                plan_text = args.plan
                try:
                    json.loads(plan_text)
                except json.JSONDecodeError as exc:
                    raise SystemExit(
                        f"--plan is not a readable file or JSON document: {args.plan}"
                    ) from exc
                plan_path = folder / "plan.json"
                plan_path.write_text(plan_text, encoding="utf-8")
            plan = validate_plan(plan_text)
            if not re.match(r"^\d+\.\s", chapters[0]["title"]):
                raise AssertionError(
                    "--plan needs a numbered first chapter; use --number-headings "
                    "or source headings numbered like '1. Title'"
                )
            plan_first = plan["chapters"][0]["title"].strip()
            if re.match(r"^\d+\.\s", plan_first):
                raise AssertionError(
                    "--plan expects unnumbered plan chapter titles; "
                    f"chapter 1 is {plan_first!r}"
                )
            log.append(
                f"plan: {plan_path.name} ({plan['title']!r}, chapter 1 "
                f"{plan_first!r})"
            )
        (folder / "dist").symlink_to(dist, target_is_directory=True)
        marker = folder / "url"
        server = subprocess.Popen(
            [
                "go",
                "test",
                "-count=1",
                "-timeout=10m",
                "-run",
                "^TestBrowserDesk$",
                ".",
            ],
            cwd=ROOT / "api",
            env={**os.environ, "PROSE_BROWSER_TEST_DIR": str(folder)},
        )
        try:
            deadline = time.time() + 180
            while not marker.is_file():
                if server.poll() is not None:
                    raise RuntimeError("TestBrowserDesk exited before publishing URL")
                if time.time() > deadline:
                    raise RuntimeError("TestBrowserDesk did not publish URL")
                time.sleep(0.1)
            base = marker.read_text()
            log.append(f"base URL: {base}")
            with sync_playwright() as playwright:
                browser = playwright.chromium.launch(
                    executable_path=str(chrome), headless=True
                )
                try:
                    run_browser(
                        browser,
                        base,
                        input_path,
                        source_title,
                        chapters,
                        evidence,
                        log,
                        video=args.video,
                        plan_path=plan_path,
                        plan_chapters=len(plan["chapters"]) if plan else None,
                    )
                finally:
                    browser.close()
            log.append("PASS")
            print("\n".join(log), flush=True)
            (evidence / "manuscript-roundtrip.log").write_text(
                "\n".join(log) + "\n", encoding="utf-8"
            )
        finally:
            marker.unlink(missing_ok=True)
            try:
                server.wait(timeout=30)
            except subprocess.TimeoutExpired:
                server.terminate()
                server.wait(timeout=10)


if __name__ == "__main__":
    main()
