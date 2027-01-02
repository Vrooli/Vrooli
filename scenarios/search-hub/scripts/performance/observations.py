"""Reconstruct equal-work timing evidence from ordered, redacted call records."""

from __future__ import annotations

import hashlib
import json
import math
import re
import sys
from typing import Any


def digest(value: Any) -> str:
    encoded = json.dumps(value, sort_keys=True, separators=(",", ":"), allow_nan=False)
    return hashlib.sha256(encoded.encode()).hexdigest()


def distribution(samples: list[float]) -> dict[str, float | None]:
    values = sorted(samples)
    return {
        f"p{p}": values[math.ceil(len(values) * p / 100) - 1] if values else None
        for p in (50, 90, 95, 99)
    } | {"max": values[-1] if values else None}


def succeeded(row: dict) -> bool:
    return (type(row.get("exit_code")) is int and row["exit_code"] == 0
            and row.get("json_response") is True and not row.get("timed_out")
            and not row.get("transport_error") and not row.get("missed_arrival"))


def api_timer(row: dict) -> int | None:
    # Protobuf JSON can omit a default value. Missing timers are unobserved.
    keys = [key for key in ("latencyMs", "latency_ms") if key in row]
    if not succeeded(row) or len(keys) != 1:
        return None
    value = str(row[keys[0]])
    return int(value) if re.fullmatch(r"[0-9]{1,18}", value) else None


def summaries(rows: list[dict]) -> dict:
    started = [row for row in rows if not row.get("missed_arrival")]
    successful = sum(map(succeeded, started))
    counts = {"completed": len(started), "successful_calls": successful,
              "failed_calls": len(started) - successful,
              "timed_out": sum(bool(row.get("timed_out")) for row in started)}
    return {
        "counts": counts,
        "latency_ms": distribution([row["wall_ms"] for row in started]),
        "api_response_latency_ms": distribution([v for row in started if (v := api_timer(row)) is not None]),
    }


def finite_number(value: Any) -> bool:
    return type(value) in (float, int) and value >= 0 and value <= sys.float_info.max


def checked_rows(report: dict) -> list[dict]:
    if "fixed_arrivals" in report:
        raise ValueError("fixed arrivals cannot establish equal work")
    workload = report.get("workload")
    rows = report.get("cases")
    if (not isinstance(workload, dict) or type(workload.get("cases")) is not int
            or not isinstance(rows, list) or not rows or len(rows) != workload["cases"]
            or not re.fullmatch("[0-9a-f]{64}", str(workload.get("sha256")))):
        raise ValueError("invalid workload identity or case count")
    seen = set()
    for index, row in enumerate(rows):
        if not isinstance(row, dict):
            raise ValueError(f"invalid row at position {index}")
        key = row.get("case_id")
        if not isinstance(key, str) or not key.strip() or key in seen:
            raise ValueError(f"missing or duplicate case ID at position {index}")
        seen.add(key)
        for field in ("query_sha256", "request_sha256"):
            if not isinstance(row.get(field), str) or not re.fullmatch("[0-9a-f]{64}", row[field]):
                raise ValueError(f"missing or invalid {field} at position {index}")
        if row.get("traffic_class") not in ("automatic", "scoped", "exhaustive"):
            raise ValueError(f"invalid public request class at position {index}")
        if (row.get("missed_arrival") or not finite_number(row.get("wall_ms"))
                or "exit_code" not in row or (row["exit_code"] is not None and type(row["exit_code"]) is not int)):
            raise ValueError(f"missing or invalid call observation at position {index}")
    for field, expected in summaries(rows).items():
        if digest(report.get(field)) != digest(expected):
            raise ValueError(f"{field} differs from recorded calls")
    return rows


def paired_observations(base: dict, candidate: dict) -> dict:
    for key in ("workload", "phase", "concurrency", "sample_interval_ms", "transport", "timeout_s"):
        if digest(base.get(key)) != digest(candidate.get(key)):
            raise ValueError(f"paired arms differ in {key}")
    if not finite_number(base.get("timeout_s")) or base["timeout_s"] <= 0:
        raise ValueError("paired reports require a positive, finite timeout_s")
    left, right = checked_rows(base), checked_rows(candidate)
    ordered = []
    groups: dict[str, list[tuple[dict, dict]]] = {}
    for index, (a, b) in enumerate(zip(left, right, strict=True)):
        identity = {key: a[key] for key in ("case_id", "query_sha256", "request_sha256", "traffic_class")}
        if any(b[key] != value for key, value in identity.items()):
            raise ValueError(f"ordered requests differ at position {index}")
        ordered.append(identity)
        groups.setdefault(a["traffic_class"], []).append((a, b))
    slices = {}
    for name, pairs in sorted(groups.items()):
        matched = [(a, b) for a, b in pairs if succeeded(a) and succeeded(b)]
        slices[name] = {
            "scheduled": len(pairs),
            "both_succeeded": len(matched),
            "new_failures": sum(succeeded(a) and not succeeded(b) for a, b in pairs),
            "recovered": sum(not succeeded(a) and succeeded(b) for a, b in pairs),
            "both_failed": sum(not succeeded(a) and not succeeded(b) for a, b in pairs),
            "all_calls_wall_ms": {arm: distribution([pair[i]["wall_ms"] for pair in pairs])
                                  for i, arm in enumerate(("baseline", "candidate"))},
            "successful_pair_delta_ms": distribution([round(b["wall_ms"] - a["wall_ms"], 3) for a, b in matched]),
        }
    return {
        "ordered_requests_sha256": digest(ordered),
        "timeout_s": base["timeout_s"],
        "all_calls_succeeded": all(succeeded(row) for rows in (left, right) for row in rows),
        "api_timers_complete": all(api_timer(row) is not None for rows in (left, right) for row in rows),
        "by_traffic_class": slices,
    }
