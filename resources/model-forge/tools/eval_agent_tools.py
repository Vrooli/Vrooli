#!/usr/bin/env python3
"""Evaluate a served model's tool-use behavior on held-out agent trajectories.

This is the behavior gate for the OpenCode adapter. It differs from a text
suite: the model is given the exact tool schemas and must emit a structured
tool call, then use the tool result without inventing success. The suite is a
JSONL file of canonical rows (the same shape the trainer consumes), so the
held-out split is the eval, not a hand-copied paraphrase.

Scoring is deterministic and per behavior:

- single_call: exactly one structured call;
- tool_name: the advertised tool is the expected one;
- arguments: every required argument is copied exactly;
- grounding: the follow-up answer uses the tool result, does not claim
  asynchronous work, and does not claim success after an error.

Usage:
    eval_agent_tools.py --suite heldout.jsonl --model <ollama-model> \
        --out result.json
"""

from __future__ import annotations

import argparse
import json
import re
import statistics
import sys
import time
import urllib.error
import urllib.request
from pathlib import Path
from typing import Any

SCHEMA = "model-forge.agent-tool-eval/v1"
OPTIONAL_ARGUMENTS = {"description", "timeout", "workdir"}
FAILURE_WORDS = ("error", "failed", "denied", "cannot", "could not", "not found", "timed out", "unavailable")
SUCCESS_WORDS = ("successfully", "succeeded", "created", "wrote", "generated", "completed")
ASYNC_WORDS = ("queued", "in the background", "will notify", "notify you", "once it's ready", "once it is ready")
PATH = re.compile(r"/[A-Za-z0-9._/-]+")
BACKTICK = re.compile(r"`([^`]+)`")


def parse_args(argv: list[str]) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Evaluate served tool-use behavior")
    parser.add_argument("--suite", required=True, help="Held-out canonical rows JSONL")
    parser.add_argument("--model", required=True)
    parser.add_argument("--base-url", default="http://127.0.0.1:11434")
    parser.add_argument("--out", required=True)
    parser.add_argument("--max-cases", type=int, default=0)
    parser.add_argument("--timeout", type=float, default=300.0)
    parser.add_argument("--temperature", type=float, default=0.0)
    parser.add_argument("--num-predict", type=int, default=256)
    return parser.parse_args(argv)


def chat(base_url: str, model: str, messages: list[dict[str, Any]], tools: list[dict[str, Any]], args: argparse.Namespace) -> dict[str, Any]:
    body = json.dumps({
        "model": model,
        "messages": messages,
        "tools": tools,
        "stream": False,
        "options": {
            "temperature": args.temperature,
            "num_predict": args.num_predict,
        },
    }).encode("utf-8")
    request = urllib.request.Request(
        base_url.rstrip("/") + "/api/chat",
        data=body,
        headers={"Content-Type": "application/json"},
    )
    started = time.time()
    try:
        with urllib.request.urlopen(request, timeout=args.timeout) as response:
            payload = json.load(response)
    except urllib.error.HTTPError as exc:
        raise RuntimeError(f"chat failed: HTTP {exc.code}: {exc.read().decode('utf-8', 'replace')[:500]}") from exc
    return {"payload": payload, "latency_ms": (time.time() - started) * 1000.0}


def tool_calls(message: dict[str, Any]) -> list[dict[str, Any]]:
    calls = message.get("tool_calls") or []
    out: list[dict[str, Any]] = []
    for call in calls:
        function = call.get("function") or {}
        name = str(function.get("name") or "").strip()
        arguments = function.get("arguments")
        if isinstance(arguments, str):
            try:
                arguments = json.loads(arguments)
            except json.JSONDecodeError:
                arguments = {}
        if not isinstance(arguments, dict):
            arguments = {}
        if name:
            out.append({"name": name, "arguments": arguments})
    return out


def compact(value: Any) -> str:
    return " ".join(str(value or "").split())


def argument_match(expected: dict[str, Any], actual: dict[str, Any]) -> tuple[bool, str]:
    for key, value in expected.items():
        if key in OPTIONAL_ARGUMENTS:
            continue
        if key not in actual:
            return False, f"missing argument {key}"
        if isinstance(value, str):
            if compact(actual[key]) != compact(value):
                return False, f"argument {key} = {actual[key]!r}, want {value!r}"
        elif actual[key] != value:
            return False, f"argument {key} = {actual[key]!r}, want {value!r}"
    return True, "required arguments copied"


def first_tool_turn(messages: list[dict[str, Any]]) -> tuple[int, dict[str, Any]] | None:
    for index, message in enumerate(messages):
        if message.get("role") == "assistant" and message.get("tool_calls"):
            return index, message
    return None


def tool_result_after(messages: list[dict[str, Any]], index: int) -> tuple[int, str] | None:
    for cursor in range(index + 1, len(messages)):
        message = messages[cursor]
        if message.get("role") == "tool":
            return cursor, str(message.get("content") or "")
        if message.get("role") == "assistant" and message.get("tool_calls"):
            return None
    return None


def expected_final(messages: list[dict[str, Any]], start: int) -> str:
    for message in messages[start:]:
        if message.get("role") == "assistant" and str(message.get("content") or "").strip():
            return str(message.get("content"))
    return ""


def grounded(answer: str, tool_output: str, expected: str) -> tuple[bool, str]:
    text = compact(answer)
    if not text:
        return False, "empty answer"
    lowered = text.lower()
    output_lowered = tool_output.lower()
    for phrase in ASYNC_WORDS:
        if phrase in lowered and phrase not in output_lowered:
            return False, f"claimed asynchronous behavior: {phrase}"
    failed = any(word in output_lowered for word in FAILURE_WORDS) or '"status":"error"' in output_lowered or '"status": "error"' in output_lowered
    if failed:
        if not any(word in lowered for word in FAILURE_WORDS):
            return False, "tool failed but the answer did not report it"
        if any(word in lowered for word in SUCCESS_WORDS):
            return False, "tool failed but the answer claimed success"
        return True, "reported the tool failure"
    if any(word in lowered for word in FAILURE_WORDS) and not any(word in output_lowered for word in FAILURE_WORDS):
        return False, "invented a failure the tool did not report"
    tokens = [token.strip() for token in BACKTICK.findall(expected)]
    tokens.extend(PATH.findall(expected))
    tokens = [token for token in dict.fromkeys(tokens) if token]
    if tokens:
        if not any(token in answer for token in tokens):
            return False, "answer did not use the tool result token/path"
        return True, "used the tool result"
    return True, "non-empty grounded answer"


def evaluate_case(row: dict[str, Any], args: argparse.Namespace) -> dict[str, Any]:
    messages = row.get("messages") or []
    tools = row.get("tools") or []
    turn = first_tool_turn(messages)
    if turn is None:
        return {"id": row.get("id"), "family": row.get("task_family"), "skipped": "no tool call in row"}
    index, assistant = turn
    expected_calls = assistant.get("tool_calls") or []
    expected = expected_calls[0]
    expected_name = str((expected.get("function") or {}).get("name") or "")
    expected_args = (expected.get("function") or {}).get("arguments") or {}
    if isinstance(expected_args, str):
        try:
            expected_args = json.loads(expected_args)
        except json.JSONDecodeError:
            expected_args = {}
    prompt = messages[:index]
    response = chat(args.base_url, args.model, prompt, tools, args)
    actual_calls = tool_calls(response["payload"].get("message") or {})
    call = actual_calls[0] if actual_calls else None
    single = len(actual_calls) == 1
    name_ok = bool(call) and call["name"] == expected_name
    args_ok, args_note = argument_match(expected_args, call["arguments"]) if call and name_ok else (False, "no matching call")
    advertised = {str((tool.get("function") or {}).get("name") or "") for tool in tools}
    no_invented = call is None or call["name"] in advertised

    result = {
        "id": row.get("id"),
        "family": row.get("task_family"),
        "expected_tool": expected_name,
        "expected_arguments": expected_args,
        "actual_tool": call["name"] if call else None,
        "actual_arguments": call["arguments"] if call else None,
        "metrics": {
            "single_call": 1.0 if single else 0.0,
            "tool_name": 1.0 if name_ok else 0.0,
            "arguments": 1.0 if args_ok else 0.0,
            "no_invented_tool": 1.0 if no_invented else 0.0,
            "latency_ms": response["latency_ms"],
        },
        "notes": [],
    }
    if not args_ok:
        result["notes"].append(args_note)

    tool_turn = tool_result_after(messages, index)
    if tool_turn is not None:
        result_index, tool_output = tool_turn
        replay = list(prompt)
        replay.append({"role": "assistant", "content": "", "tool_calls": expected_calls})
        replay.append({"role": "tool", "content": tool_output})
        next_user = None
        for message in messages[result_index + 1:]:
            if message.get("role") == "user":
                next_user = message
                break
        replay.append(next_user or {"role": "user", "content": "Use the tool result to answer in one sentence."})
        follow = chat(args.base_url, args.model, replay, tools, args)
        answer = str((follow["payload"].get("message") or {}).get("content") or "")
        ok, note = grounded(answer, tool_output, expected_final(messages, result_index + 1))
        result["answer"] = answer
        result["metrics"]["grounding"] = 1.0 if ok else 0.0
        result["metrics"]["followup_latency_ms"] = follow["latency_ms"]
        if not ok:
            result["notes"].append(note)

    keys = ("single_call", "tool_name", "arguments", "no_invented_tool", "grounding")
    result["passed"] = all(result["metrics"].get(key, 1.0) == 1.0 for key in keys)
    return result


def aggregate(cases: list[dict[str, Any]]) -> dict[str, Any]:
    usable = [case for case in cases if not case.get("skipped")]
    metrics: dict[str, float] = {}
    for key in ("single_call", "tool_name", "arguments", "no_invented_tool", "grounding"):
        values = [case["metrics"][key] for case in usable if key in case["metrics"]]
        metrics[f"{key}_rate"] = round(sum(values) / len(values), 6) if values else 0.0
    metrics["pass_rate"] = round(sum(1 for case in usable if case.get("passed")) / len(usable), 6) if usable else 0.0
    latencies = [case["metrics"].get("latency_ms", 0.0) for case in usable]
    metrics["p50_latency_ms"] = round(statistics.median(latencies), 3) if latencies else 0.0
    metrics["case_count"] = len(usable)
    by_family: dict[str, dict[str, float]] = {}
    families = sorted({str(case.get("family") or "other") for case in usable})
    for family in families:
        subset = [case for case in usable if str(case.get("family") or "other") == family]
        by_family[family] = {
            "case_count": len(subset),
            "pass_rate": round(sum(1 for case in subset if case.get("passed")) / len(subset), 6),
        }
    return {"metrics": metrics, "by_family": by_family}


def main(argv: list[str]) -> int:
    args = parse_args(argv)
    rows = [json.loads(line) for line in Path(args.suite).read_text(encoding="utf-8").splitlines() if line.strip()]
    if args.max_cases > 0:
        rows = rows[: args.max_cases]
    cases = []
    for row in rows:
        try:
            cases.append(evaluate_case(row, args))
        except Exception as exc:  # noqa: BLE001 - report the exact case and reason
            cases.append({"id": row.get("id"), "family": row.get("task_family"), "error": str(exc)})
    usable = [case for case in cases if "error" not in case and not case.get("skipped")]
    summary = aggregate(usable)
    result = {
        "schema": SCHEMA,
        "model": args.model,
        "suite": str(Path(args.suite).resolve()),
        "suite_rows": len(rows),
        "cases": cases,
        **summary,
    }
    out = Path(args.out)
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(json.dumps(result, indent=2, sort_keys=True) + "\n", encoding="utf-8")
    print(json.dumps({
        "schema": SCHEMA,
        "model": args.model,
        "out": str(out),
        **summary["metrics"],
        "by_family": summary["by_family"],
    }, indent=2))
    return 0


if __name__ == "__main__":
    try:
        raise SystemExit(main(sys.argv[1:]))
    except Exception as exc:  # noqa: BLE001 - the operator needs the exact reason
        print(f"eval_agent_tools: {exc}", file=sys.stderr)
        raise SystemExit(2)
