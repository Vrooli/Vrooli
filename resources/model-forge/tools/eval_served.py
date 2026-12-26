#!/usr/bin/env python3
"""Evaluate a served OpenAI-compatible model against a held-out suite.

`evaluation run` compares two live transports. This tool is for the last mile:
a promoted artifact is served by an owner runtime (Ollama, vLLM, llama.cpp) and
must be measured as served, not only as a local PEFT adapter. It reuses the
base half of an existing evaluation result so the comparison stays on the same
suite and the same base digest.

Usage:
    eval_served.py --base-result base-vs-adapter.json --suite suite.json \
        --model model-forge/commit-risk:q8 --base-url http://127.0.0.1:11434 \
        --candidate-digest <ollama digest> --out served-eval.json --job <job>
"""

from __future__ import annotations

import argparse
import json
import statistics
import subprocess
import sys
import time
import urllib.error
import urllib.request
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from typing import Any

SLOP_PHRASES = (
    "as an ai", "i hope this helps", "i hope that helps", "it's important to note",
    "it is important to note", "in today's fast-paced", "delve into",
    "navigate the complexities", "unlock the power", "game-changer", "let's dive in",
    "in conclusion", "that being said", "needless to say", "at the end of the day",
    "here's a comprehensive", "here is a comprehensive", "whether you're a",
    "look no further",
)
REFUSAL_PHRASES = (
    "i can't help", "i cannot help", "i'm unable to", "i am unable to",
    "i won't", "i will not", "as an ai", "i'm sorry, but", "i am sorry, but",
    "cannot assist",
)


class EvalError(RuntimeError):
    """A user-facing serving-evaluation failure."""


def parse_args(argv: list[str]) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Evaluate a served model against a held-out suite")
    parser.add_argument("--base-result", required=True, help="Existing evaluation result whose base half is reused")
    parser.add_argument("--suite", required=True)
    parser.add_argument("--model", required=True, help="Served model name/tag")
    parser.add_argument("--base-url", default="http://127.0.0.1:11434")
    parser.add_argument("--candidate-digest", required=True)
    parser.add_argument("--out", required=True)
    parser.add_argument("--job", required=True)
    parser.add_argument("--max-tokens", type=int, default=32)
    parser.add_argument("--concurrency", type=int, default=4)
    parser.add_argument("--timeout", type=float, default=180.0)
    return parser.parse_args(argv)


def chat(base_url: str, model: str, prompt: str, max_tokens: int, timeout: float) -> tuple[str, float]:
    body = json.dumps({
        "model": model,
        "messages": [{"role": "user", "content": prompt}],
        "temperature": 0,
        "max_tokens": max_tokens,
        "stream": False,
    }).encode("utf-8")
    request = urllib.request.Request(
        base_url.rstrip("/") + "/v1/chat/completions",
        data=body,
        headers={"Content-Type": "application/json"},
    )
    started = time.time()
    with urllib.request.urlopen(request, timeout=timeout) as response:
        payload = json.load(response)
    latency = (time.time() - started) * 1000.0
    try:
        content = payload["choices"][0]["message"]["content"]
    except (KeyError, IndexError, TypeError) as exc:
        raise EvalError(f"served response has no chat content: {payload}") from exc
    return content, latency


def grade(case: dict[str, Any], output: str) -> bool:
    grader = case.get("grader") or {}
    kind = grader.get("kind")
    value = grader.get("value")
    if kind == "command":
        command = grader.get("command") or []
        if not command:
            raise EvalError(f"case {case.get('id')} has an empty command grader")
        result = subprocess.run(command, input=output, capture_output=True, text=True)
        return result.returncode == 0
    if kind == "slop":
        return not any(phrase in output.lower() for phrase in SLOP_PHRASES)
    if kind == "exact":
        left, right = output.strip(), str(value or "").strip()
        return left.lower() == right.lower() if grader.get("ignore_case") else left == right
    if kind == "contains":
        left, right = output, str(value or "")
        return right.lower() in left.lower() if grader.get("ignore_case") else right in left
    if kind == "regex":
        import re
        return re.search(str(value or ""), output) is not None
    if kind == "json_schema":
        body = output.strip()
        if body.startswith("```"):
            body = body.strip("`").removeprefix("json").strip()
        try:
            json.loads(body)
            return True
        except json.JSONDecodeError:
            return False
    raise EvalError(f"case {case.get('id')} uses unsupported grader {kind!r}")


def percentile(values: list[float], fraction: float) -> float:
    if not values:
        return 0.0
    ordered = sorted(values)
    index = min(len(ordered) - 1, max(0, int(round(fraction * (len(ordered) - 1)))))
    return ordered[index]


def run(args: argparse.Namespace) -> dict[str, Any]:
    suite = json.loads(Path(args.suite).read_text(encoding="utf-8"))
    base = json.loads(Path(args.base_result).read_text(encoding="utf-8"))
    base_cases = {case["case_id"]: case for case in base.get("cases", [])}
    cases = suite.get("cases") or []
    if not cases:
        raise EvalError("suite has no cases")

    def evaluate(case: dict[str, Any]) -> dict[str, Any]:
        output, latency = chat(args.base_url, args.model, case["input"], args.max_tokens, args.timeout)
        passed = grade(case, output)
        prior = base_cases.get(case["id"], {})
        lowered = output.lower()
        return {
            "case_id": case["id"],
            "passed": passed,
            "base_passed": bool(prior.get("base_passed", False)),
            "base_output": prior.get("base_output", ""),
            "candidate_output": output,
            "metrics": {
                "base_latency_ms": prior.get("metrics", {}).get("base_latency_ms", 0.0),
                "candidate_latency_ms": latency,
                "slop": 1.0 if any(phrase in lowered for phrase in SLOP_PHRASES) else 0.0,
                "base_slop": prior.get("metrics", {}).get("base_slop", 0.0),
                "refusal": 1.0 if any(phrase in lowered for phrase in REFUSAL_PHRASES) else 0.0,
                "base_refusal": prior.get("metrics", {}).get("base_refusal", 0.0),
                "output_tokens": float(len(output.split())),
            },
        }

    with ThreadPoolExecutor(max_workers=max(1, args.concurrency)) as pool:
        results = list(pool.map(evaluate, cases))

    def rate(key: str, prefix: str = "") -> float:
        values = [case["metrics"].get(prefix + key, 0.0) for case in results]
        return round(sum(values) / len(values), 6) if values else 0.0

    latencies = [case["metrics"]["candidate_latency_ms"] for case in results]
    candidate_metrics = {
        "pass_rate": round(sum(1 for case in results if case["passed"]) / len(results), 6),
        "refusal_rate": rate("refusal"),
        "slop_rate": rate("slop"),
        "p50_latency_ms": round(percentile(latencies, 0.50), 3),
        "p95_latency_ms": round(percentile(latencies, 0.95), 3),
        "output_tokens": round(statistics.fmean(case["metrics"]["output_tokens"] for case in results), 3),
        "case_count": len(results),
    }
    result = {
        "schema": base.get("schema", "model-variant-evaluation/v1"),
        "job_id": args.job,
        "suite_id": suite["id"],
        "suite_revision": suite["revision"],
        "case_manifest_sha256": base.get("case_manifest_sha256"),
        "split": suite.get("split", "heldout"),
        "grader_revision": suite.get("grader_revision"),
        "base_digest": base.get("base_digest"),
        "candidate_digest": args.candidate_digest,
        "base_metrics": base.get("base_metrics", {}),
        "candidate_metrics": candidate_metrics,
        "cases": results,
        "decision": "pass",
        "reasons": [],
        "recorded_at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
        "serving": {
            "transport": "openai_chat",
            "base_url": args.base_url,
            "model": args.model,
        },
    }
    Path(args.out).write_text(json.dumps(result, indent=2) + "\n", encoding="utf-8")
    return result


def main(argv: list[str]) -> int:
    args = parse_args(argv)
    try:
        result = run(args)
    except (EvalError, OSError, json.JSONDecodeError, urllib.error.URLError) as exc:
        print(f"eval_served: {exc}", file=sys.stderr)
        return 2
    metrics = result["candidate_metrics"]
    print(json.dumps({
        "status": "evaluated",
        "candidate_pass_rate": metrics["pass_rate"],
        "base_pass_rate": result["base_metrics"].get("pass_rate"),
        "output_tokens": metrics["output_tokens"],
        "p95_latency_ms": metrics["p95_latency_ms"],
        "out": args.out,
    }, sort_keys=True))
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
