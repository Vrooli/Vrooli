#!/usr/bin/env python3
"""Deterministic command grader for commit-subject candidates.

The eval harness spawns this once per case with the expected subject as argv[1]
and the candidate model output on stdin. It exits 0 only when the output is a
usable commit subject that preserves the expected intent. It is intentionally
strict about shape and slop and tolerant about exact wording: a candidate may
pass with content-token F1 >= threshold, or with the same leading verb and at
least one shared technical token.

It prints a small JSON verdict to stderr so failures are explainable in the
evaluation result.
"""

from __future__ import annotations

import json
import re
import sys

STOPWORDS = {
    "a", "an", "and", "are", "as", "at", "be", "by", "for", "from", "has",
    "have", "in", "into", "is", "it", "its", "of", "on", "or", "that", "the",
    "their", "this", "to", "was", "were", "with", "we", "you", "your", "our",
    "more", "most", "some", "any", "all", "than", "then", "so", "if", "when",
    "which", "while", "without", "within", "across", "over", "under", "via",
    "new", "now", "also", "just", "only", "both", "each", "other", "same",
}

SLOP_PHRASES = [
    "as an ai", "i hope this helps", "i hope that helps", "it's important to note",
    "it is important to note", "great question", "that's a great question",
    "let's dive", "let us dive", "dive into", "i'd be happy to", "i would be happy to",
    "feel free to", "let me know if", "in conclusion", "to summarize",
    "here's a ", "here is a ", "certainly!", "absolutely!", "of course!",
    "game-changer", "unlock the power", "navigate the complexities",
    "in today's fast-paced", "needless to say", "at the end of the day",
    "hope you're", "hope you are", "wish you", "have a great day",
]

TOKEN = re.compile(r"[a-z0-9][a-z0-9_\-]*")


def clean(output: str) -> tuple[str, list[str]]:
    text = output.strip()
    problems: list[str] = []
    if "```" in text:
        problems.append("markdown fence")
        text = text.replace("```", " ")
    lines = [line.strip() for line in text.splitlines() if line.strip()]
    if len(lines) != 1:
        problems.append(f"expected one line, got {len(lines)}")
    text = lines[0] if lines else ""
    text = text.strip().strip("\"'`")
    text = re.sub(r"^(?:commit(?:\s+message)?\s*:\s*)", "", text, flags=re.IGNORECASE)
    text = text.strip()
    lowered = text.lower()
    for phrase in SLOP_PHRASES:
        if phrase in lowered:
            problems.append(f"slop phrase: {phrase}")
    if len(text) < 8:
        problems.append("too short")
    if len(text) > 100:
        problems.append("too long")
    if text.lower().startswith(("sure", "okay", "ok,", "here", "i ")):
        problems.append("preamble opener")
    return text, problems


def content_tokens(text: str) -> list[str]:
    tokens = TOKEN.findall(text.lower())
    content = [token for token in tokens if token not in STOPWORDS and len(token) > 1]
    return content or tokens


def f1(left: list[str], right: list[str]) -> float:
    if not left or not right:
        return 0.0
    overlap = 0
    remaining = list(right)
    for token in left:
        if token in remaining:
            remaining.remove(token)
            overlap += 1
    precision = overlap / len(left)
    recall = overlap / len(right)
    if precision + recall == 0:
        return 0.0
    return 2 * precision * recall / (precision + recall)


def main(argv: list[str]) -> int:
    if len(argv) != 1:
        print(json.dumps({"ok": False, "reason": "expected subject argument"}))
        return 2
    expected = argv[0]
    candidate, problems = clean(sys.stdin.read())
    expected_tokens = content_tokens(expected)
    candidate_tokens = content_tokens(candidate)
    score = f1(candidate_tokens, expected_tokens)
    expected_verb = expected_tokens[0] if expected_tokens else ""
    candidate_verb = candidate_tokens[0] if candidate_tokens else ""
    verb_match = bool(expected_verb) and expected_verb == candidate_verb
    shared = sorted(set(candidate_tokens) & set(expected_tokens))
    threshold = 0.34
    ok = not problems and (score >= threshold or (verb_match and score >= 0.20 and len(shared) >= 2))
    verdict = {
        "ok": ok,
        "f1": round(score, 4),
        "verb_match": verb_match,
        "shared": shared[:8],
        "problems": problems,
        "expected": expected[:120],
        "candidate": candidate[:120],
    }
    print(json.dumps(verdict, sort_keys=True), file=sys.stderr)
    return 0 if ok else 1


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
