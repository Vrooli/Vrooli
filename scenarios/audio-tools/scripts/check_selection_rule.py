#!/usr/bin/env python3
"""Check the audio evidence selection rule's data-only lexicographic contract.

Rejects weighted formulas, multipliers, coefficients, scores, and any ranking
that tries to use automatic naturalness/MOS. Exits non-zero on any violation.
Run in CI so a hidden formula cannot enter the live routing rule.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import sys
from pathlib import Path

FORBIDDEN_KEY_TOKENS = (
    "weight",
    "multiplier",
    "multiply",
    "multiplication",
    "coefficient",
    "factor",
    "score",
    "product",
    "formula",
    "linear",
    "dot",
)
REQUIRED_JOBS = ("dictate", "speak", "clone", "converse")
ALLOWED_GATES = {"platform_matches", "has_readings", "all_defect_floors_pass"}


def find_forbidden(node, path="$"):
    if isinstance(node, dict):
        for key, value in node.items():
            lowered = key.lower()
            for token in FORBIDDEN_KEY_TOKENS:
                if token in lowered:
                    yield f"{path}.{key}", token
            yield from find_forbidden(value, f"{path}.{key}")
    elif isinstance(node, list):
        for index, value in enumerate(node):
            yield from find_forbidden(value, f"{path}[{index}]")


def check(rule: dict) -> list[str]:
    errors: list[str] = []
    if rule.get("schema") != "audio-evidence-selection-rule/v1":
        errors.append("schema must be audio-evidence-selection-rule/v1")
    if not str(rule.get("id") or "").strip():
        errors.append("id is required")
    if rule.get("arithmetic") != "none":
        errors.append("arithmetic must be 'none'; weighted arithmetic is forbidden")
    if rule.get("aggregation") not in ("median", "min", "max"):
        errors.append("aggregation must be declared data: median, min or max")

    policy = rule.get("dictation") or {}
    if type(policy.get("min_comparisons")) is not int or policy["min_comparisons"] < 4:
        errors.append("dictation requires at least four comparisons")
    if type(policy.get("max_age_days")) is not int or not 1 <= policy["max_age_days"] <= 365:
        errors.append("dictation requires a freshness limit of 1-365 days")
    gates = rule.get("eligibility")
    if not isinstance(gates, list) or not gates:
        errors.append("eligibility gates are required")
    else:
        if {gate.get("kind") for gate in gates if isinstance(gate, dict)} != ALLOWED_GATES:
            errors.append("missing required eligibility gate")
        seen = set()
        for gate in gates:
            if not isinstance(gate, dict):
                errors.append("each eligibility gate must be an object")
                continue
            gid, kind = gate.get("id"), gate.get("kind")
            if not gid or gid in seen:
                errors.append(f"eligibility gate id must be unique: {gid!r}")
            seen.add(gid)
            if kind not in ALLOWED_GATES:
                errors.append(f"unknown eligibility gate kind {kind!r}")
            if kind == "has_readings" and not (isinstance(gate.get("min"), int) and gate["min"] >= 1):
                errors.append("has_readings gate requires integer min >= 1")

    picks = rule.get("operator_picks") or {}
    if picks.get("kind") != "net_wins":
        errors.append("operator_picks.kind must be net_wins")
    if picks.get("position") not in ("before_readings", "after_readings"):
        errors.append("operator_picks.position must be before_readings or after_readings")
    if picks.get("direction") != "desc":
        errors.append("operator_picks.direction must be desc")

    ranking = rule.get("ranking")
    if not isinstance(ranking, dict):
        errors.append("ranking object is required")
        ranking = {}
    for job in REQUIRED_JOBS:
        criteria = ranking.get(job)
        if not isinstance(criteria, list) or not criteria:
            errors.append(f"ranking for job {job!r} is missing or empty")
            continue
        if job == "dictate":
            expected = {"wer": ("asc", "corpus_wer"), "zero_edit_rate": ("desc", "exact_fraction"), "latency_ms": ("asc", "")}
            actual = {c.get("metric"): (c.get("direction"), c.get("aggregation", "")) for c in criteria if isinstance(c, dict)}
            if actual != expected:
                errors.append("dictation requires lower corpus WER, higher exact fraction and lower latency")
        seen_metrics = set()
        for criterion in criteria:
            if not isinstance(criterion, dict):
                errors.append(f"job {job!r} has a non-object criterion")
                continue
            metric = str(criterion.get("metric") or "").strip().lower()
            direction = criterion.get("direction")
            if not metric:
                errors.append(f"job {job!r} has an empty metric")
            if metric in seen_metrics:
                errors.append(f"job {job!r} repeats metric {metric!r}")
            seen_metrics.add(metric)
            if "naturalness" in metric or "mos" in metric:
                errors.append(f"job {job!r} ranks naturalness metric {metric!r}; it is a defect floor only")
            if direction not in ("asc", "desc"):
                errors.append(f"job {job!r} metric {metric!r} has invalid direction {direction!r}")

    if rule.get("tie_break") != "route_id_asc":
        errors.append("tie_break must be route_id_asc")
    fallback = rule.get("fallback") or {}
    if fallback.get("always_marked_degraded") is not True:
        errors.append("fallback must always be marked degraded")
    if fallback.get("requires_measurement") is not False:
        errors.append("fallback must not require or claim measurement")
    routes = fallback.get("route_by_job") or {}
    for job in REQUIRED_JOBS:
        if not str(routes.get(job) or "").strip():
            errors.append(f"fallback.route_by_job missing job {job!r}")
    template = str(fallback.get("reason_template") or "")
    for marker in ("{job}", "{rejections}"):
        if marker not in template:
            errors.append(f"fallback.reason_template must contain {marker}")
    return errors


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument(
        "--rule",
        default=str(Path(__file__).resolve().parents[1] / "api" / "internal" / "evidence" / "rule.json"),
    )
    args = parser.parse_args()
    path = Path(args.rule)
    raw = path.read_bytes()
    rule = json.loads(raw)
    forbidden = list(find_forbidden(rule))
    errors = check(rule) + [f"forbidden weighted key {path} ({token})" for path, token in forbidden]
    receipt = {
        "ok": not errors,
        "rule": str(path),
        "sha256": hashlib.sha256(raw).hexdigest(),
        "errors": errors,
        "checked_jobs": list(REQUIRED_JOBS),
        "arithmetic": rule.get("arithmetic"),
        "aggregation": rule.get("aggregation"),
    }
    print(json.dumps(receipt, indent=2, sort_keys=True))
    return 0 if not errors else 1


if __name__ == "__main__":
    sys.exit(main())
