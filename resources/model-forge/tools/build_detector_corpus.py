#!/usr/bin/env python3
"""Build a labeled detector corpus: human prose from this repository, AI rewrites
and expansions from an OpenAI-compatible local endpoint (Ollama by default).

The point is a *matched-domain* corpus: every AI row is derived from a specific
human paragraph, so the detector cannot win by recognizing a topic or a format.
Rows are grouped by source file, so a held-out split holds out whole documents,
not paragraphs. Human text comes only from the repository's own rights-clear
files (Apache-2.0); AI rows are recorded with the generator and task that made
them, so a per-generator breakdown is possible later.

Rows (JSONL): {"id","text","label" (0 human/1 ai),"group","source","task","generator"}

Usage:
    build_detector_corpus.py --out corpus.jsonl --rights rights.json \
        --model amkemma-write:3.3-q4 --model qwen3.5:4b \
        --tasks rewrite,expand --max-human 120
"""

from __future__ import annotations

import argparse
import hashlib
import json
import random
import re
import sys
import urllib.error
import urllib.request
from pathlib import Path

DEFAULT_GLOBS = [
    "README.md",
    "docs/**/*.md",
    "packages/*/README.md",
    "scenarios/*/skills/*/SKILL.md",
    "scenarios/*/docs/concepts/*.md",
]
CODE_FENCE = re.compile(r"```.*?```", re.DOTALL)
FRONTMATTER = re.compile(r"\A---\n.*?\n---\n", re.DOTALL)
HEADING = re.compile(r"^\s{0,3}#{1,6}\s")
META_PREFIX = re.compile(r"^\s*(here(?:'| i)?s?\b|sure[,!]|of course|below\b|rewritten\b|expanded\b|certainly)", re.IGNORECASE)

REWRITE = "Rewrite the passage below. Keep every fact and its meaning; change the wording so it reads cleanly. Return only the rewritten passage, with no preamble.\n\n{text}"
EXPAND = "Expand the passage below into a fuller short section, roughly twice as long, keeping the same facts and subject. Return only the expanded passage, with no preamble.\n\n{text}"
TASKS = {"rewrite": REWRITE, "expand": EXPAND}


class CorpusError(RuntimeError):
    """A user-facing corpus-contract failure."""


def parse_args(argv: list[str]) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Build a labeled detector corpus")
    parser.add_argument("--repo", default=str(Path(__file__).resolve().parents[3]))
    parser.add_argument("--glob", action="append", dest="globs", help="repo-relative glob (repeatable)")
    parser.add_argument("--endpoint", default="http://127.0.0.1:11434")
    parser.add_argument("--model", action="append", required=True, help="generator model (repeatable)")
    parser.add_argument("--tasks", default="rewrite,expand")
    parser.add_argument("--out", required=True)
    parser.add_argument("--rights", required=True)
    parser.add_argument("--max-human", type=int, default=120)
    parser.add_argument("--max-per-doc", type=int, default=2)
    parser.add_argument("--min-words", type=int, default=60)
    parser.add_argument("--max-words", type=int, default=220)
    parser.add_argument("--temperature", type=float, default=0.7)
    parser.add_argument("--max-tokens", type=int, default=500)
    parser.add_argument("--timeout", type=int, default=180)
    parser.add_argument("--seed", type=int, default=7)
    parser.add_argument("--observed-at", default="2026-12-17")
    return parser.parse_args(argv)


def extract_paragraphs(text: str, min_words: int, max_words: int) -> list[str]:
    text = FRONTMATTER.sub("", text)
    text = CODE_FENCE.sub(" ", text)
    out: list[str] = []
    for block in re.split(r"\n\s*\n", text):
        paragraph = " ".join(block.split())
        if not paragraph or HEADING.match(block) or paragraph.startswith("|") or paragraph.startswith(">"):
            continue
        if "`" in paragraph or "://" in paragraph:
            continue
        words = paragraph.split()
        if min_words <= len(words) <= max_words and re.search(r"[.!?]", paragraph):
            out.append(paragraph)
    return out


def collect_human(repo: Path, globs: list[str], args: argparse.Namespace) -> list[dict]:
    random.seed(args.seed)
    candidates: list[tuple[str, str]] = []
    seen: set[str] = set()
    for pattern in globs:
        for path in sorted(repo.glob(pattern)):
            if not path.is_file():
                continue
            try:
                text = path.read_text(encoding="utf-8", errors="replace")
            except OSError:
                continue
            rel = path.relative_to(repo).as_posix()
            paragraphs = extract_paragraphs(text, args.min_words, args.max_words)
            random.shuffle(paragraphs)
            for paragraph in paragraphs[: args.max_per_doc]:
                digest = hashlib.sha256(paragraph.encode("utf-8")).hexdigest()
                if digest in seen:
                    continue
                seen.add(digest)
                candidates.append((rel, paragraph))
    random.shuffle(candidates)
    chosen = candidates[: args.max_human]
    rows = []
    for index, (source, paragraph) in enumerate(chosen):
        rows.append({"id": f"human-{index:05d}", "text": paragraph, "label": 0,
                     "group": source, "source": source, "task": "human", "generator": "human"})
    return rows


def clean_response(text: str) -> str:
    lines = [line for line in text.strip().splitlines()]
    while lines and META_PREFIX.match(lines[0]) and lines[0].rstrip().endswith((":", ".")):
        lines.pop(0)
    return "\n".join(lines).strip()


def generate(endpoint: str, model: str, prompt: str, args: argparse.Namespace) -> str:
    """One generation. Thinking is disabled so the answer lands in `content`; a model that rejects the flag is retried."""
    url = endpoint.rstrip("/") + "/api/chat"

    def call(disable_thinking: bool) -> str:
        payload: dict = {
            "model": model,
            "messages": [{"role": "user", "content": prompt}],
            "stream": False,
            "options": {"temperature": args.temperature, "num_predict": args.max_tokens},
        }
        if disable_thinking:
            payload["think"] = False
        request = urllib.request.Request(url, data=json.dumps(payload).encode("utf-8"),
                                         headers={"Content-Type": "application/json"})
        with urllib.request.urlopen(request, timeout=args.timeout) as response:
            body = json.loads(response.read().decode("utf-8"))
        if body.get("error"):
            raise CorpusError(f"generator {model} error: {body['error']}")
        return clean_response((body.get("message") or {}).get("content", ""))

    try:
        content = call(True)
    except (urllib.error.URLError, TimeoutError, json.JSONDecodeError, CorpusError):
        try:
            content = call(False)
        except (urllib.error.URLError, TimeoutError, json.JSONDecodeError, CorpusError) as exc:
            raise CorpusError(f"generator {model} failed: {exc}") from exc
    return content


def main(argv: list[str]) -> int:
    args = parse_args(argv)
    tasks = [task.strip() for task in args.tasks.split(",") if task.strip()]
    for task in tasks:
        if task not in TASKS:
            raise CorpusError(f"unknown task {task!r}; known: {sorted(TASKS)}")
    repo = Path(args.repo)
    if not repo.is_dir():
        raise CorpusError(f"--repo is not a directory: {repo}")
    globs = args.globs or DEFAULT_GLOBS

    human_rows = collect_human(repo, globs, args)
    if not human_rows:
        raise CorpusError("no human paragraphs found; check --glob/--min-words")
    print(f"collected {len(human_rows)} human paragraphs from {len({r['group'] for r in human_rows})} documents",
          file=sys.stderr)

    rows = list(human_rows)
    failed = 0
    # Model-outermost keeps one generator resident across a whole pass instead of
    # swapping weights on every request.
    for model in args.model:
        for index, row in enumerate(human_rows):
            for task in tasks:
                try:
                    generated = generate(args.endpoint, model, TASKS[task].format(text=row["text"]), args)
                except CorpusError as exc:
                    print(f"  skip {model} {task} {row['id']}: {exc}", file=sys.stderr)
                    failed += 1
                    continue
                if len(generated.split()) < 25:
                    failed += 1
                    continue
                rows.append({
                    "id": f"ai-{len(rows):05d}", "text": generated, "label": 1,
                    "group": row["group"], "source": row["source"], "task": task, "generator": model,
                })
        print(f"  generator {model} done: {len(rows)} rows so far", file=sys.stderr)

    ai_count = sum(1 for row in rows if row["label"] == 1)
    if ai_count == 0:
        raise CorpusError("no AI rows were generated; is the endpoint reachable?")
    print(f"generated {ai_count} AI rows ({failed} skipped)", file=sys.stderr)
    out = Path(args.out)
    out.parent.mkdir(parents=True, exist_ok=True)
    body = "".join(json.dumps(row, ensure_ascii=False) + "\n" for row in rows)
    out.write_text(body, encoding="utf-8")

    rights = {
        "classification": "reviewed",
        "license": "Apache-2.0",
        "notes": [
            "Human rows are paragraphs from this repository, licensed Apache-2.0.",
            "AI rows were generated locally by the listed generators from those paragraphs; no external text.",
        ],
        "reviewed": args.observed_at,
        "source": "repository markdown + local generator rewrites/expansions",
    }
    rights_path = Path(args.rights)
    rights_path.parent.mkdir(parents=True, exist_ok=True)
    rights_path.write_text(json.dumps(rights, indent=2, sort_keys=True) + "\n", encoding="utf-8")

    print(json.dumps({
        "rows": len(rows), "human": len(human_rows), "ai": ai_count,
        "documents": len({row["group"] for row in rows}),
        "models": args.model, "tasks": tasks, "out": str(out),
        "rows_sha256": hashlib.sha256(body.encode("utf-8")).hexdigest(),
    }, indent=2))
    return 0


if __name__ == "__main__":
    try:
        raise SystemExit(main(sys.argv[1:]))
    except CorpusError as error:
        print(f"build_detector_corpus: {error}", file=sys.stderr)
        raise SystemExit(1)
