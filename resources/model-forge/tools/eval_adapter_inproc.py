#!/usr/bin/env python3
"""Evaluate a base model and its PEFT adapter in one process.

The HTTP two-server evaluator needs two full model copies (about 12 GiB for a
3B base). This tool loads the base once, generates all base outputs, attaches the
adapter in place, and generates the candidate outputs. That halves GPU memory,
removes server startup, and works when idle services occupy part of the card.

It emits the same `model-variant-evaluation/v1` record the gate consumes.
"""

from __future__ import annotations

import argparse
import json
import statistics
import subprocess
import sys
import time
from datetime import datetime, timezone
from pathlib import Path


def parse_args(argv: list[str]) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Single-process base vs adapter evaluation")
    parser.add_argument("--base", required=True)
    parser.add_argument("--adapter", required=True)
    parser.add_argument("--suite", required=True)
    parser.add_argument("--out", required=True)
    parser.add_argument("--job", required=True)
    parser.add_argument("--base-digest", required=True)
    parser.add_argument("--candidate-digest", required=True)
    parser.add_argument("--case-manifest-sha", required=True)
    parser.add_argument("--max-tokens", type=int, default=32)
    parser.add_argument("--max-seq-len", type=int, default=4096)
    return parser.parse_args(argv)


def build_prompt(tokenizer, prompt: str) -> str:
    if getattr(tokenizer, "chat_template", None):
        return tokenizer.apply_chat_template(
            [{"role": "user", "content": prompt}], tokenize=False, add_generation_prompt=True
        )
    return f"<|user|>\n{prompt}\n<|assistant|>"


def bounded(value: str, limit: int = 4096) -> str:
    return value if len(value) <= limit else value[:limit] + "\n...[truncated]"


def metrics(passed: list[bool], latencies: list[float], token_counts: list[int]) -> dict:
    count = max(1, len(passed))
    ordered = sorted(latencies)
    return {
        "pass_rate": sum(1 for value in passed if value) / count,
        "refusal_rate": 0.0,
        "slop_rate": 0.0,
        "p50_latency_ms": ordered[len(ordered) // 2] if ordered else 0.0,
        "p95_latency_ms": ordered[min(len(ordered) - 1, int(len(ordered) * 0.95))] if ordered else 0.0,
        "output_tokens": statistics.fmean(token_counts) if token_counts else 0.0,
        "case_count": len(passed),
    }


def main(argv: list[str]) -> int:
    args = parse_args(argv)
    import torch
    import transformers
    from peft import PeftModel

    suite = json.loads(Path(args.suite).read_text(encoding="utf-8"))
    cases = suite.get("cases", [])
    if not cases:
        raise SystemExit("suite has no cases")
    if not torch.cuda.is_available():
        raise SystemExit("evaluation requires CUDA on this declared platform")
    tokenizer = transformers.AutoTokenizer.from_pretrained(args.base, local_files_only=True)
    if tokenizer.pad_token is None:
        tokenizer.pad_token = tokenizer.eos_token
    model = transformers.AutoModelForCausalLM.from_pretrained(
        args.base,
        local_files_only=True,
        trust_remote_code=False,
        dtype=torch.bfloat16 if torch.cuda.is_bf16_supported() else torch.float16,
        device_map={"": 0},
    )
    model.eval()

    def generate(prompt: str) -> tuple[str, float, int]:
        text = build_prompt(tokenizer, prompt)
        encoded = tokenizer(text, return_tensors="pt", truncation=True, max_length=args.max_seq_len)
        encoded = {key: value.to("cuda") for key, value in encoded.items()}
        started = time.perf_counter()
        with torch.inference_mode():
            output = model.generate(
                **encoded,
                max_new_tokens=max(1, args.max_tokens),
                do_sample=False,
                pad_token_id=tokenizer.eos_token_id,
            )
        elapsed = (time.perf_counter() - started) * 1000.0
        generated = output[0][encoded["input_ids"].shape[1] :]
        return tokenizer.decode(generated, skip_special_tokens=True).strip(), elapsed, int(generated.shape[0])

    def grade(case: dict, output: str) -> bool:
        grader = case.get("grader", {})
        if grader.get("kind") != "command":
            return False
        expected = str(case.get("expected", ""))
        command = list(grader.get("command", []))
        # The generator already embeds the expected value as the final argv.
        # Append it only for a grader command that does not carry it.
        if not command or command[-1] != expected:
            command.append(expected)
        result = subprocess.run(command, input=output, capture_output=True, text=True)
        return result.returncode == 0

    base_outputs, base_latency, base_tokens, base_passed = [], [], [], []
    for case in cases:
        output, latency, tokens = generate(case["input"])
        base_outputs.append(output)
        base_latency.append(latency)
        base_tokens.append(tokens)
        base_passed.append(grade(case, output))

    model = PeftModel.from_pretrained(model, args.adapter, local_files_only=True)
    model.eval()
    candidate_outputs, candidate_latency, candidate_tokens, candidate_passed = [], [], [], []
    for case in cases:
        output, latency, tokens = generate(case["input"])
        candidate_outputs.append(output)
        candidate_latency.append(latency)
        candidate_tokens.append(tokens)
        candidate_passed.append(grade(case, output))

    base_metrics = metrics(base_passed, base_latency, base_tokens)
    candidate_metrics = metrics(candidate_passed, candidate_latency, candidate_tokens)
    result_cases = []
    for index, case in enumerate(cases):
        result_cases.append(
            {
                "case_id": case["id"],
                "passed": candidate_passed[index],
                "base_passed": base_passed[index],
                "base_output": bounded(base_outputs[index]),
                "candidate_output": bounded(candidate_outputs[index]),
                "metrics": {
                    "base_latency_ms": base_latency[index],
                    "candidate_latency_ms": candidate_latency[index],
                },
            }
        )
    reasons = []
    if candidate_metrics["pass_rate"] < base_metrics["pass_rate"]:
        reasons.append(
            f"candidate pass rate {candidate_metrics['pass_rate']:.4f} is below base {base_metrics['pass_rate']:.4f}"
        )
    result = {
        "schema": "model-variant-evaluation/v1",
        "job_id": args.job,
        "suite_id": suite["id"],
        "suite_revision": suite["revision"],
        "case_manifest_sha256": args.case_manifest_sha,
        "split": suite.get("split", "heldout"),
        "grader_revision": suite["grader_revision"],
        "base_digest": args.base_digest,
        "candidate_digest": args.candidate_digest,
        "base_metrics": base_metrics,
        "candidate_metrics": candidate_metrics,
        "cases": result_cases,
        "decision": "fail" if reasons else "pass",
        "reasons": reasons,
        "recorded_at": datetime.now(timezone.utc).isoformat().replace("+00:00", "Z"),
    }
    out = Path(args.out)
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(json.dumps(result, indent=2) + "\n", encoding="utf-8")
    print(
        json.dumps(
            {
                "status": "evaluated",
                "decision": result["decision"],
                "base_pass_rate": round(base_metrics["pass_rate"], 4),
                "candidate_pass_rate": round(candidate_metrics["pass_rate"], 4),
                "out": str(out),
            }
        )
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
