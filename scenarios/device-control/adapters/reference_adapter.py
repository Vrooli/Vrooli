#!/usr/bin/env python3
"""Reference external benchmark adapter for the Device Control JSON contract.

This adapter is a conformance fixture: it implements the exact stdin/stdout
contract operators use to wrap upstream suites (OSWorld, WebArena, MiniWoB++,
BrowserGym, ScreenSpot, AndroidWorld, Gymnasium, ...). It does not pretend to
be an upstream benchmark; it lets you verify adapter setup, describe/trial
plumbing, task selection, token/outcome fields and failure diagnostics locally.

Contract: one JSON object on stdin, one JSON object on stdout.
Schema:   vrooli.device-control.benchmark-adapter/v1
"""
import json
import os
import sys

SCHEMA = "vrooli.device-control.benchmark-adapter/v1"
TASKS = ["echo", "echo-fail"]


def describe(request):
    ready = os.environ.get("REFERENCE_ADAPTER_NOT_READY", "") != "1"
    issues = []
    if not ready:
        issues.append("REFERENCE_ADAPTER_NOT_READY=1 simulates a missing upstream dependency")
    return {
        "schema": SCHEMA,
        "adapter": "reference",
        "version": "1.0.0",
        "ready": ready,
        "tasks": TASKS,
        "capabilities": ["describe", "task-selection", "seeded", "token-accounting"],
        "issues": issues,
        "details": {"python": sys.version.split()[0], "conformance_fixture": True},
    }


def trial(request):
    task_id = str(request.get("task_id") or "").strip()
    seed = int(request.get("seed") or 0)
    if not task_id:
        task_id = TASKS[abs(seed) % len(TASKS)]
    if task_id not in TASKS:
        raise ValueError(f"unknown task_id {task_id!r}; available: {TASKS}")
    benchmark = request.get("benchmark") or {}
    metric_name = ((benchmark.get("metric") or {}).get("name") or "")
    if task_id == "echo-fail":
        return {
            "schema": SCHEMA,
            "task_id": task_id,
            "metric": 0,
            "metric_name": metric_name,
            "success": False,
            "outcome": "failed",
            "reason": "echo-fail fixture reports a failed task",
            "details": {"seed": seed, "conformance_fixture": True},
            "actions": 1,
            "observation_calls": 1,
        }
    value = 100 + (abs(seed) % 7)
    return {
        "schema": SCHEMA,
        "task_id": task_id,
        "metric": value,
        "metric_name": metric_name,
        "success": True,
        "outcome": "passed",
        "reason": "",
        "details": {"seed": seed, "conformance_fixture": True},
        "actions": 3,
        "observation_calls": 2,
        "inference_calls": 1,
        "input_tokens": 120,
        "output_tokens": 24,
        "cost_micros": 0,
    }


def main():
    try:
        raw = sys.stdin.read()
        request = json.loads(raw) if raw.strip() else {}
        if request.get("schema") not in (None, "", SCHEMA):
            raise ValueError(f"unsupported schema {request.get('schema')!r}")
        operation = request.get("operation") or "trial"
        if operation == "describe":
            response = describe(request)
        elif operation == "trial":
            response = trial(request)
        else:
            raise ValueError(f"unsupported operation {operation!r}")
        json.dump(response, sys.stdout, separators=(",", ":"))
        sys.stdout.write("\n")
    except Exception as exc:  # pragma: no cover - exercised through the contract
        sys.stderr.write(f"reference adapter error: {exc}\n")
        sys.exit(2)


if __name__ == "__main__":
    main()
