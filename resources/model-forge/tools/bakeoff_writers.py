#!/usr/bin/env python3
"""Rank candidate writers on a fixed long-form task by measurable evidence.

The write roles shipped with `sample_count: 0` provenance -- the model was
chosen without a measurement. This tool is the measurement. It runs the same
long-form prompt through a set of writers (or scores already-generated samples)
and reports, per writer:

- `mean_ai_likelihood` -- the mean `prosedetect` AI-likelihood over the samples.
  Lower is more human. This is the same metric the `detector` evalrun grader
  promotes on, so a written verdict and a promotion gate agree by construction.
- `slop_per_100w` -- formulaic/hype lexeme density (the shared anti-slop
  lexicon, so a writer cannot win by moving to a near-synonym of a banned word).
- `repeats` -- duplicated long shingles (a degenerate loop, not a deliberate
  refrain).
- `fact_coverage` -- the share of supplied source sentences whose content words
  actually appear in the output. A writer that invents facts it was not given
  scores low here even when its prose reads well.

It is offline-first and transport-neutral: point it at any OpenAI-compatible
chat endpoint for generation, or feed it a `{model: [text, ...]}` samples file.
It never fetches anything and prints no prompt text.
"""

from __future__ import annotations

import argparse
import json
import os
import re
import subprocess
import sys
import tempfile
import urllib.request
from pathlib import Path

# The anti-slop lexicon. Kept in sync with evalrun's slop rubric and the
# long-form banned-cliche list; the point is that "human-sounding" is the same
# judgement everywhere, not a per-tool opinion.
SLOP_PHRASES = [
    "as an ai", "i hope this helps", "i hope that helps", "it's important to note",
    "it is important to note", "in today's fast-paced", "delve into",
    "navigate the complexities", "unlock the power", "game-changer", "let's dive in",
    "in conclusion", "that being said", "needless to say", "at the end of the day",
    "here's a comprehensive", "here is a comprehensive", "whether you're a",
    "look no further", "cornerstone", "testament to", "profound", "transformative",
    "moves the needle", "new era", "unlock the", "tapestry", "synergy",
]

STOPWORDS = {
    "the", "and", "for", "that", "with", "this", "from", "into", "their", "which",
    "have", "were", "been", "they", "them", "than", "then", "when", "what", "where",
    "would", "could", "should", "about", "over", "such", "also", "each", "more",
    "most", "other", "some", "these", "those", "there", "here", "very", "much",
}

_WORD = re.compile(r"[A-Za-z]+")


def words(text: str) -> list[str]:
    return _WORD.findall(text.lower())


def slop_hits(text: str, extra: list[str] | None = None) -> int:
    low = text.lower()
    phrases = SLOP_PHRASES + (extra or [])
    return sum(1 for p in phrases if p in low)


def slop_per_100w(text: str, extra: list[str] | None = None) -> float:
    w = len(words(text))
    if w == 0:
        return 0.0
    return round(100.0 * slop_hits(text, extra) / w, 3)


def repeated_shingles(text: str, n: int = 12) -> int:
    w = words(text)
    shingles = [tuple(w[i:i + n]) for i in range(0, max(0, len(w) - n + 1))]
    return len(shingles) - len(set(shingles))


def content_terms(text: str) -> set[str]:
    return {w for w in words(text) if len(w) > 3 and w not in STOPWORDS}


def fact_coverage(text: str, facts: list[str], threshold: float = 0.6) -> float:
    """Share of supplied facts the output substantially restates.

    A fact counts as covered when at least `threshold` of its content terms
    appear in the output. That is deliberately wording-based: a paraphrase
    reuses the source's own nouns and numbers, an invention does not.
    """
    if not facts:
        return 1.0
    out_terms = content_terms(text)
    covered = 0
    for fact in facts:
        terms = content_terms(fact)
        if not terms:
            covered += 1
            continue
        if len(terms & out_terms) / len(terms) >= threshold:
            covered += 1
    return round(covered / len(facts), 3)


def detector_score(text: str, binary: str, calibration: str | None) -> float | None:
    cmd = [binary, "score", "-text", text]
    if calibration:
        cmd += ["-calibration", calibration]
    try:
        out = subprocess.run(cmd, capture_output=True, text=True, timeout=180)
    except (OSError, subprocess.TimeoutExpired):
        return None
    if out.returncode != 0:
        return None
    try:
        return float(json.loads(out.stdout).get("ai_likelihood"))
    except (ValueError, TypeError):
        return None


def score_writer(name: str, texts: list[str], facts: list[str], detector) -> dict:
    nonempty = [t for t in texts if t and t.strip()]
    scores = [detector(t) for t in nonempty]
    scores = [s for s in scores if s is not None]
    joined = "\n\n".join(nonempty)
    return {
        "model": name,
        "samples": len(nonempty),
        "words": sum(len(words(t)) for t in nonempty),
        "mean_ai_likelihood": round(sum(scores) / len(scores), 4) if scores else None,
        "slop_per_100w": slop_per_100w(joined),
        "repeats": repeated_shingles(joined),
        "fact_coverage": fact_coverage(joined, facts),
    }


def rank(rows: list[dict], primary: str = "mean_ai_likelihood", ascending: bool = True) -> list[dict]:
    """Order writers by the primary metric, absent values last."""
    def key(row):
        value = row.get(primary)
        if value is None:
            return (1, 0.0)
        return (0, value if ascending else -value)
    return sorted(rows, key=key)


def generate(endpoint: str, model: str, system: str, prompt: str,
             temperature: float, max_tokens: int) -> str:
    body = json.dumps({
        "model": model,
        "messages": [{"role": "system", "content": system}, {"role": "user", "content": prompt}],
        "temperature": temperature,
        "max_tokens": max_tokens,
        "stream": False,
    }).encode()
    req = urllib.request.Request(endpoint.rstrip("/") + "/chat/completions",
                                 data=body, headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=900) as resp:
        data = json.load(resp)
    return (data.get("choices", [{}])[0].get("message", {}).get("content") or "").strip()


def parse_args(argv: list[str]) -> argparse.Namespace:
    p = argparse.ArgumentParser(description="Rank writers on a long-form task by evidence")
    p.add_argument("--samples", help="JSON file {model: [text, ...]} to score offline")
    p.add_argument("--models", help="comma-separated model names to generate and score")
    p.add_argument("--endpoint", default="http://localhost:11434/v1",
                   help="OpenAI-compatible base URL for generation")
    p.add_argument("--prompt", help="long-form prompt to send to each model")
    p.add_argument("--system", default="Return only the requested prose.",
                   help="system prompt for generation")
    p.add_argument("--facts", help="JSON file with a list of supplied source sentences")
    p.add_argument("--temperature", type=float, default=0.8)
    p.add_argument("--max-tokens", type=int, default=900)
    p.add_argument("--detector", default=os.environ.get("PROSEDETECT_BIN", "prosedetect"))
    p.add_argument("--calibration", default=os.environ.get("PROSEDETECT_CALIBRATION"))
    p.add_argument("--primary", default="mean_ai_likelihood")
    p.add_argument("--json", action="store_true")
    return p.parse_args(argv)


def main(argv: list[str]) -> int:
    args = parse_args(argv)
    facts = json.loads(Path(args.facts).read_text()) if args.facts else []

    samples: dict[str, list[str]] = {}
    if args.samples:
        samples = json.loads(Path(args.samples).read_text())
    if args.models:
        if not args.prompt:
            print("--models requires --prompt", file=sys.stderr)
            return 2
        prompt = Path(args.prompt).read_text() if os.path.exists(args.prompt) else args.prompt
        for model in [m.strip() for m in args.models.split(",") if m.strip()]:
            try:
                samples.setdefault(model, []).append(
                    generate(args.endpoint, model, args.system, prompt, args.temperature, args.max_tokens))
            except Exception as exc:  # noqa: BLE001 - report and continue the sweep
                print(f"{model}: generation failed: {exc}", file=sys.stderr)
                samples.setdefault(model, []).append("")
    if not samples:
        print("nothing to score: pass --samples or --models", file=sys.stderr)
        return 2

    detector = lambda text: detector_score(text, args.detector, args.calibration)  # noqa: E731
    rows = [score_writer(name, texts, facts, detector) for name, texts in samples.items()]
    ordered = rank(rows, args.primary)

    if args.json:
        print(json.dumps({"ranked": ordered}, indent=1))
        return 0
    header = f"{'model':30s} {'samples':>7s} {'words':>6s} {'ai_likelihood':>13s} {'slop/100w':>9s} {'repeats':>7s} {'coverage':>8s}"
    print(header)
    print("-" * len(header))
    for row in ordered:
        ai = "n/a" if row["mean_ai_likelihood"] is None else f"{row['mean_ai_likelihood']:.4f}"
        print(f"{row['model']:30s} {row['samples']:>7d} {row['words']:>6d} {ai:>13s} "
              f"{row['slop_per_100w']:>9.3f} {row['repeats']:>7d} {row['fact_coverage']:>8.3f}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
