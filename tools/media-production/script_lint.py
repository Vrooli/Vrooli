#!/usr/bin/env python3
"""Deterministic pre-production lint for a video script record.

Reads `vrooli.media.script/v1` JSON (hook, beats, ending, optional package) and
evaluates the script/package rules in `packages/video-floors`. It never scores
a whole film and never replaces operator taste; judgment prompts are printed
for a reviewer and are not counted as pass/fail.
"""
from __future__ import annotations

import argparse
import json
import re
import subprocess
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
FLOORS_CLI = ROOT / "packages" / "video-floors" / "bin" / "rules.mjs"
JUDGMENTS = ROOT / "packages" / "video-floors" / "catalog" / "judgments"


class ScriptLintError(Exception):
    pass


def words(text: str) -> int:
    return len(re.findall(r"[A-Za-z0-9']+", str(text or "")))


def load_script(path: Path) -> dict:
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
    except json.JSONDecodeError as error:
        raise ScriptLintError(f"{path}: invalid JSON: {error}") from None
    if not isinstance(data, dict):
        raise ScriptLintError("script record must be a JSON object")
    return data


def normalize(script: dict) -> tuple[dict, list[str]]:
    issues = []
    schema = script.get("schema")
    if schema and schema != "vrooli.media.script/v1":
        issues.append(f"schema should be vrooli.media.script/v1 (got {schema!r})")
    hook = script.get("hook") or {}
    if not isinstance(hook, dict):
        issues.append("hook must be an object")
        hook = {}
    hook_line = str(hook.get("line") or script.get("hook_line") or "").strip()
    if not hook_line:
        issues.append("hook.line is required")
    beats = script.get("beats") or []
    if not isinstance(beats, list) or len(beats) < 2:
        issues.append("at least two beats are required")
        beats = beats if isinstance(beats, list) else []
    normalized_beats = []
    beat_words = 0
    for index, beat in enumerate(beats, 1):
        if isinstance(beat, str):
            beat = {"text": beat}
        if not isinstance(beat, dict):
            issues.append(f"beat {index} must be an object or string")
            continue
        text = str(beat.get("text") or "").strip()
        if not text:
            issues.append(f"beat {index} needs text")
        beat_words += words(text)
        normalized_beats.append({
            "id": beat.get("id"),
            "text": text,
            "join": str(beat.get("join") or "").lower(),
            "intent": beat.get("intent"),
            "role": beat.get("role"),
        })
    ending = script.get("ending") or {}
    if not isinstance(ending, dict):
        issues.append("ending must be an object")
        ending = {}
    payoff = str(ending.get("payoff") or script.get("payoff") or "").strip()
    if not payoff:
        issues.append("ending.payoff is required")
    subject = str(script.get("subject") or hook.get("subject") or "").strip()
    if not subject:
        issues.append("subject is required (top-level or hook.subject)")
    first_words = str(
        hook.get("first_words")
        or " ".join(part for part in [hook_line, normalized_beats[0]["text"] if normalized_beats else ""] if part)
    ).strip()
    runtime = script.get("runtime_seconds", script.get("runtime"))
    try:
        runtime = float(runtime)
    except (TypeError, ValueError):
        issues.append("runtime_seconds is required and numeric")
        runtime = 0.0
    if runtime <= 0:
        issues.append("runtime_seconds must be positive")
    word_count = script.get("words")
    if not isinstance(word_count, (int, float)) or word_count <= 0:
        word_count = words(hook_line) + beat_words + words(payoff)
    package = script.get("package") or {}
    if not isinstance(package, dict):
        issues.append("package must be an object when present")
        package = {}
    payload = {
        "script": {
            "subject": subject,
            "first_words": first_words,
            "device": str(hook.get("device") or script.get("device") or "").strip(),
            "beats": normalized_beats,
            "runtime_seconds": runtime,
            "words": int(word_count),
            "format": script.get("format"),
            "structure": script.get("structure"),
            "hook": hook,
        },
        "package": {
            "titles": package.get("titles") or [],
            "thumbnail": package.get("thumbnail") or {},
            "expectation": package.get("expectation") or [],
        },
    }
    return payload, issues


def evaluate(payload: dict, domains: list[str]) -> dict:
    with tempfile.NamedTemporaryFile("w", suffix=".json", delete=False, encoding="utf-8") as temp:
        json.dump(payload, temp)
        temp_path = Path(temp.name)
    try:
        completed = subprocess.run(
            ["node", str(FLOORS_CLI), "evaluate", "--input", str(temp_path), "--domain", ",".join(domains), "--json", "--no-fail"],
            cwd=ROOT, capture_output=True, text=True,
        )
        if completed.returncode:
            raise ScriptLintError(completed.stderr.strip() or "video-floors evaluation failed")
        return json.loads(completed.stdout)
    finally:
        temp_path.unlink(missing_ok=True)


def related_judgments(rule_ids: set[str]) -> list[dict]:
    judgments = []
    if not JUDGMENTS.is_dir():
        return judgments
    for path in sorted(JUDGMENTS.glob("*.json")):
        record = json.loads(path.read_text(encoding="utf-8"))
        if not rule_ids or set(record.get("relatedRules", [])) & rule_ids:
            judgments.append({"id": record["id"], "title": record["title"], "prompt": record["prompt"]})
    return judgments


def cmd_lint(args) -> int:
    script = load_script(Path(args.script).resolve())
    payload, issues = normalize(script)
    if issues and not args.allow_invalid:
        output = {"ok": False, "record_issues": issues}
        if args.json:
            print(json.dumps(output, indent=2))
        else:
            for issue in issues:
                print(f"RECORD FAIL {issue}", file=sys.stderr)
        return 1
    domains = [entry.strip() for entry in args.domains.split(",") if entry.strip()]
    report = evaluate(payload, domains)
    failures = [entry for entry in report["results"] if entry["verdict"] == "fail"]
    rule_ids = {entry["rule_id"] for entry in report["results"]}
    output = {
        "ok": not failures and not issues,
        "record_issues": issues,
        "script": payload["script"],
        "floor_report": report,
        "judgments": related_judgments(rule_ids),
    }
    if args.json:
        print(json.dumps(output, indent=2))
    else:
        for issue in issues:
            print(f"RECORD FAIL {issue}")
        for entry in report["results"]:
            print(f"{entry['verdict'].upper().ljust(4)} {entry['rule_id']} — {entry['message']}")
        print("\nJudgment prompts (review, not scored):")
        for judgment in output["judgments"]:
            print(f"  - {judgment['title']}: {judgment['prompt']}")
        print(f"\nResult: {'PASS' if output['ok'] else 'FAIL'}")
    return 0 if output["ok"] else 1


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="cmd", required=True)
    p = sub.add_parser("lint", help="Lint a vrooli.media.script/v1 record")
    p.add_argument("script")
    p.add_argument("--domains", default="script,package")
    p.add_argument("--json", action="store_true")
    p.add_argument("--allow-invalid", action="store_true", help="Run rules even when record fields are missing")
    p.set_defaults(func=cmd_lint)
    args = parser.parse_args()
    try:
        return args.func(args)
    except ScriptLintError as error:
        print(f"Error: {error}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
