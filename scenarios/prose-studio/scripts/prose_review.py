#!/usr/bin/env python3
"""Collect and evaluate Prose Studio review evidence.

Subcommands:
  collect  Run every task/model pair through `prose-studio write`, verify the
           actual served model and save exact receipts to runs.json.
  evaluate Evaluate every draft against the task's deterministic rules and
           emit review.json plus an optional Markdown summary.
  build    Build the self-contained HTML review board from the spec, runs and
           evaluation (implemented in the artifact's build_review.py for layout
           ownership; this script owns evidence and checks).

The script only reads, runs, validates and summarizes. It never changes a
situation, prompt, profile, model or external message.
"""
from __future__ import annotations

import argparse
import collections
import datetime
import json
from pathlib import Path
import re
import subprocess
import sys
import time

SCHEMA_SPEC = "prose-review-spec/v1"
SCHEMA_RUNS = "prose-review-runs/v1"
SCHEMA_REVIEW = "prose-review/v1"


def load_json(path: str | Path):
    return json.loads(Path(path).read_text(encoding="utf-8"))


def dump_json(path: str | Path, data) -> None:
    p = Path(path)
    p.parent.mkdir(parents=True, exist_ok=True)
    p.write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")


def now_iso() -> str:
    return datetime.datetime.now(datetime.timezone.utc).replace(microsecond=0).isoformat()


def run_models(run: dict) -> list[str]:
    models = []
    for step in run.get("steps") or []:
        name = str(step.get("provider") or "") + ":" + str(step.get("model") or "")
        if name not in models:
            models.append(name)
    return models


def draft_texts(run: dict) -> list[str]:
    return [str(x) for x in (run.get("drafts") or [])]


def valid_run(rec: dict, model: dict) -> tuple[bool, str]:
    run = rec.get("run") or {}
    drafts = draft_texts(run)
    if run.get("status") != "done":
        return False, f"status {run.get('status')!r}"
    if len(drafts) < 2 or any(not d.strip() for d in drafts):
        return False, f"expected 2 non-empty drafts, got {len(drafts)}"
    if drafts[0].strip() == drafts[1].strip():
        return False, "drafts are identical"
    expected = model.get("expected_model")
    if expected:
        served = {str(step.get("model") or "") for step in (run.get("steps") or [])}
        if served != {expected}:
            return False, f"served model(s) {sorted(served) or ['none']} != expected {expected}"
    return True, ""


def collect_once(task: dict, model: dict) -> dict:
    request = {
        "message": task["brief"],
        "situation": task["situation"],
        "model": model["model"],
        "context": task.get("context", ""),
        "count": 2,
    }
    if model.get("local_only"):
        request["localOnly"] = True
    started = time.time()
    proc = subprocess.run(
        ["prose-studio", "write", "--request-json", json.dumps(request), "--wait", "--json"],
        capture_output=True,
        text=True,
        timeout=900,
    )
    elapsed = round(time.time() - started, 2)
    rec = {
        "task": task["id"],
        "model_id": model["id"],
        "model": model["model"],
        "label": model["label"],
        "situation": task["situation"],
        "elapsed_seconds": elapsed,
        "returncode": proc.returncode,
        "stderr": proc.stderr[-2000:],
        "request": request,
        "collected_at": now_iso(),
    }
    try:
        rec["run"] = json.loads(proc.stdout)
    except Exception as exc:
        rec["parse_error"] = str(exc)
        rec["stdout_raw"] = proc.stdout[:4000]
    return rec


def cmd_collect(args) -> int:
    spec = load_json(args.spec)
    out = Path(args.out)
    existing = {}
    if out.exists() and not args.force:
        try:
            old = load_json(out)
            existing = {(r.get("task"), r.get("model_id")): r for r in old.get("runs") or []}
        except Exception:
            existing = {}
    data = {
        "schema_version": SCHEMA_RUNS,
        "review_date": spec.get("review_date"),
        "generated_at": now_iso(),
        "spec": str(args.spec),
        "tasks": spec["tasks"],
        "models": spec["models"],
        "runs": [],
    }
    total = len(spec["tasks"]) * len(spec["models"])
    done = 0
    # Model-major order keeps one local model warm across its tasks instead of
    # forcing a reload between every task; elapsed times then reflect generation
    # rather than repeated model loading.
    for model in spec["models"]:
        for task in spec["tasks"]:
            done += 1
            key = (task["id"], model["id"])
            old = existing.get(key)
            if old and not args.force:
                ok, _ = valid_run(old, model)
                if ok:
                    data["runs"].append(old)
                    print(f"SKIP {task['id']}__{model['id']} (existing valid run)", flush=True)
                    continue
            print(f"[{done}/{total}] RUN {task['id']}__{model['id']}", flush=True)
            rec = None
            for attempt in range(1, args.attempts + 1):
                rec = collect_once(task, model)
                ok, why = valid_run(rec, model)
                if ok:
                    break
                print(f"  attempt {attempt} invalid: {why}", flush=True)
                if attempt < args.attempts:
                    time.sleep(args.retry_wait)
            data["runs"].append(rec)
            dump_json(out, data)
            run = rec.get("run") or {}
            print(
                f"  DONE status={run.get('status')} elapsed={rec.get('elapsed_seconds')}s "
                f"served={run_models(run)} words={[len(d.split()) for d in draft_texts(run)]}",
                flush=True,
            )
    dump_json(out, data)
    print(f"collected {len(data['runs'])} runs -> {out}", flush=True)
    return 0


def as_text(value) -> str:
    return value if isinstance(value, str) else json.dumps(value)


def check_rule(text: str, rule: dict) -> tuple[bool, str]:
    kind = rule.get("kind")
    words = text.split()
    if kind == "words_max":
        n = len(words)
        return n <= int(rule["value"]), f"{n} words (max {rule['value']})"
    if kind == "words_min":
        n = len(words)
        return n >= int(rule["value"]), f"{n} words (min {rule['value']})"
    if kind == "regex_required":
        flags = re.I | re.M if rule.get("case_insensitive", True) else re.M
        matches = re.findall(rule["pattern"], text, flags)
        need = int(rule.get("min_count", 1))
        return len(matches) >= need, f"{len(matches)} match(es), need {need}"
    if kind == "regex_forbidden":
        flags = re.I | re.M if rule.get("case_insensitive", True) else re.M
        matches = list(re.finditer(rule["pattern"], text, flags))
        if rule.get("allow_negated"):
            negation = re.compile(
                r"\b(?:not|no|never|without|doesn['’]t|don['’]t|isn['’]t|aren['’]t|cannot|can['’]t|does not|do not|is not)\b",
                re.I,
            )
            matches = [
                m for m in matches
                if not negation.search(text[max(0, m.start() - 70): m.start()])
            ]
        detail = ""
        if matches:
            detail = f"matched {matches[0].group(0)!r}"[:160]
        return len(matches) == 0, detail or "no forbidden match"
    if kind == "subject_line":
        max_chars = int(rule.get("max_chars", 78))
        lines = [line.strip() for line in text.splitlines() if line.strip()]
        for line in lines:
            if line.lower().startswith("subject:"):
                value = line.split(":", 1)[1].strip()
                return bool(value) and len(value) <= max_chars, f"{len(value)} chars (max {max_chars})"
        return False, "missing Subject: line"
    if kind == "bullet_count":
        lines = [line for line in text.splitlines() if re.match(r"^\s*(?:[-*•]|\d+[.)])\s+\S", line)]
        need = int(rule.get("min", 3))
        return len(lines) >= need, f"{len(lines)} bullet/numbered line(s), need {need}"
    if kind == "timed_beats":
        colon = r"(?<![\d:])(\d{1,2}):(\d{2})\s*[\-–—]\s*(\d{1,2}):(\d{2})(?![\d:])"
        seconds = r"(?<![\d])(\d{1,3})\s*[\-–—]\s*(\d{1,3})\s*(?:s\b|sec\b|secs\b|seconds?\b)"
        raw = []
        for m in re.finditer(colon + "|" + seconds, text, re.I):
            if m.group(1) is not None:
                start = int(m.group(1)) * 60 + int(m.group(2))
                end = int(m.group(3)) * 60 + int(m.group(4))
            else:
                start, end = int(m.group(5)), int(m.group(6))
            raw.append((m, start, end))
        need = int(rule.get("min", 4))
        min_seconds = int(rule.get("min_seconds", 25))
        primary = []
        for item in raw:
            if not primary:
                primary.append(item)
                continue
            _, start, end = item
            _, last_start, last_end = primary[-1]
            if start < last_start:
                # Production notes often repeat the beat list after the script.
                break
            if start < last_end - 1:
                if last_end >= min_seconds:
                    break
                continue
            primary.append(item)
        if len(primary) < need:
            return False, f"{len(primary)} timed beat(s), need {need}"
        starts = [item[1] for item in primary]
        ends = [item[2] for item in primary]
        if starts[0] > 0:
            return False, f"first beat starts at {starts[0]}s"
        for i in range(len(primary)):
            if ends[i] <= starts[i]:
                return False, f"beat {i+1} has non-positive duration"
        last_end = ends[-1]
        max_seconds = int(rule.get("max_seconds", 30))
        if last_end > max_seconds:
            return False, f"last beat ends at {last_end}s (max {max_seconds}s)"
        if last_end < min_seconds:
            return False, f"last beat ends at {last_end}s (min {min_seconds}s)"
        required = rule.get("segment_patterns") or {}
        boundaries = [item[0].start() for item in primary] + [len(text)]
        for i in range(len(primary)):
            segment = text[boundaries[i] : boundaries[i + 1]]
            for key, pattern in required.items():
                if not re.search(pattern, segment, re.I | re.S):
                    return False, f"beat {i+1} missing {key}"
        return True, f"{len(primary)} timed beats through {last_end}s"
    if kind == "segment_words":
        pattern = rule["split_pattern"]
        match = re.search(pattern, text, re.I | re.M) if pattern else None
        if rule.get("must_split", True) and not match:
            return False, f"missing split marker {pattern!r}"
        segment = text[: match.start()] if match else text
        n = len(segment.split())
        lo, hi = int(rule.get("min", 0)), int(rule.get("max", 10**9))
        return lo <= n <= hi, f"{n} words before split (want {lo}–{hi})"
    if kind == "placeholders":
        patterns = rule.get("patterns") or []
        missing = []
        for i, entry in enumerate(patterns, 1):
            if isinstance(entry, dict):
                label = entry.get("label", f"placeholder {i}")
                pattern = entry.get("pattern", "")
            else:
                label, pattern = f"placeholder {i}", entry
            if not re.search(pattern, text, re.I | re.M):
                missing.append(label)
        return not missing, ("missing " + ", ".join(missing)) if missing else "all placeholders present"
    if kind == "equals_no_duplicate":
        return text.strip() != str(rule.get("other", "\0")).strip(), "distinct from sibling draft"
    raise ValueError(f"unknown rule kind {kind!r}")


def evaluate_draft(text: str, rules: list[dict], meta_rules: list[dict]) -> dict:
    checks = []
    for rule in list(meta_rules) + list(rules):
        passed, detail = check_rule(text, rule)
        checks.append(
            {
                "id": rule.get("id", rule.get("kind")),
                "label": rule.get("label", rule.get("id", rule.get("kind"))),
                "passed": passed,
                "detail": detail,
                "severity": rule.get("severity", "error"),
            }
        )
    passed = sum(1 for c in checks if c["passed"])
    total = len(checks)
    return {
        "words": len(text.split()),
        "checks": checks,
        "passed": passed,
        "total": total,
        "pass_rate": round(100.0 * passed / total, 1) if total else 0.0,
    }


def evaluate_runs(spec: dict, runs_data: dict, models_override=None) -> dict:
    tasks = {t["id"]: t for t in spec.get("tasks") or runs_data.get("tasks") or []}
    meta_rules = spec.get("meta_rules") or []
    models_list = models_override or spec.get("models") or runs_data.get("models") or []
    models_cfg = {m["id"]: m for m in models_list}
    runs_by_key = {}
    for rec in runs_data.get("runs") or []:
        runs_by_key[(rec.get("task"), rec.get("model_id"))] = rec

    model_stats = {
        m["id"]: {
            "model_id": m["id"],
            "label": m.get("label", m["id"]),
            "model": m.get("model", ""),
            "license": m.get("license", ""),
            "subtitle": m.get("subtitle", ""),
            "drafts": 0,
            "checks_passed": 0,
            "checks_total": 0,
            "elapsed_seconds": [],
            "word_counts": [],
            "failure_counts": collections.Counter(),
            "tasks": 0,
        }
        for m in models_list
    }
    task_out = {}
    ready_drafts = 0
    total_drafts = 0
    for task_id, task in tasks.items():
        model_out = {}
        for model in models_list:
            mid = model["id"]
            rec = runs_by_key.get((task_id, mid))
            if not rec:
                continue
            run = rec.get("run") or {}
            drafts = draft_texts(run)
            draft_out = []
            passed_all = total_all = 0
            for idx, text in enumerate(drafts, 1):
                ev = evaluate_draft(text, task.get("rules") or [], meta_rules)
                # Basic cross-draft check: each draft must differ.
                sibling = drafts[1] if idx == 1 and len(drafts) > 1 else (drafts[0] if idx == 2 else "")
                distinct = text.strip() != sibling.strip() if sibling else True
                ev["checks"].append(
                    {
                        "id": "distinct-draft",
                        "label": "Draft differs from sibling",
                        "passed": distinct,
                        "detail": "distinct" if distinct else "duplicate wording",
                        "severity": "error",
                    }
                )
                ev["passed"] = sum(1 for c in ev["checks"] if c["passed"])
                ev["total"] = len(ev["checks"])
                ev["pass_rate"] = round(100.0 * ev["passed"] / ev["total"], 1) if ev["total"] else 0.0
                draft_out.append({"index": idx, "text": text, **ev})
                passed_all += ev["passed"]
                total_all += ev["total"]
                total_drafts += 1
                if ev["total"] and ev["passed"] == ev["total"]:
                    ready_drafts += 1
                ms = model_stats[mid]
                ms["drafts"] += 1
                ms["checks_passed"] += ev["passed"]
                ms["checks_total"] += ev["total"]
                ms["word_counts"].append(ev["words"])
                for c in ev["checks"]:
                    if not c["passed"]:
                        ms["failure_counts"][c["id"]] += 1
            elapsed = rec.get("elapsed_seconds")
            if isinstance(elapsed, (int, float)):
                model_stats[mid]["elapsed_seconds"].append(elapsed)
            model_stats[mid]["tasks"] += 1
            model_out[mid] = {
                "label": model.get("label", mid),
                "run_id": run.get("id", ""),
                "run_status": run.get("status", ""),
                "run_error": run.get("error", ""),
                "elapsed_seconds": elapsed,
                "served_models": run_models(run),
                "provider_models": [
                    {"name": s.get("name"), "provider": s.get("provider"), "model": s.get("model")}
                    for s in (run.get("steps") or [])
                ],
                "drafts": draft_out,
                "passed": passed_all,
                "total": total_all,
                "pass_rate": round(100.0 * passed_all / total_all, 1) if total_all else 0.0,
                "run_valid": valid_run(rec, model)[0],
                "invalid_reason": valid_run(rec, model)[1],
            }
        leaders = []
        if model_out:
            best_rate = max(row["pass_rate"] for row in model_out.values())
            leaders = sorted(
                [mid for mid, row in model_out.items() if row["pass_rate"] == best_rate],
                key=lambda mid: model_out[mid].get("elapsed_seconds")
                if isinstance(model_out[mid].get("elapsed_seconds"), (int, float))
                else 1e9,
            )
        task_out[task_id] = {
            "models": model_out,
            "automated_leaders": leaders,
            "automated_leader": leaders[0] if len(leaders) == 1 else None,
        }
    for ms in model_stats.values():
        rates = [ms["checks_passed"], ms["checks_total"]]
        ms["pass_rate"] = round(100.0 * rates[0] / rates[1], 1) if rates[1] else 0.0
        elapsed = [e for e in ms["elapsed_seconds"] if isinstance(e, (int, float))]
        ms["avg_elapsed_seconds"] = round(sum(elapsed) / len(elapsed), 1) if elapsed else None
        ms["avg_words"] = round(sum(ms["word_counts"]) / len(ms["word_counts"]), 1) if ms["word_counts"] else None
        ms["failure_counts"] = dict(ms["failure_counts"].most_common())
        ms.pop("elapsed_seconds")
        ms.pop("word_counts")
    return {
        "schema_version": SCHEMA_REVIEW,
        "generated_at": now_iso(),
        "review_date": spec.get("review_date"),
        "models": model_stats,
        "tasks": task_out,
        "totals": {
            "tasks": len(tasks),
            "models": len(models_list),
            "drafts": total_drafts,
            "production_ready_drafts": ready_drafts,
        },
        "assessment": spec.get("assessment") or {},
    }


def cmd_evaluate(args) -> int:
    spec = load_json(args.spec)
    runs = load_json(args.runs)
    models_override = None
    if args.models_from_runs:
        models_override = runs.get("models") or []
    review = evaluate_runs(spec, runs, models_override)
    dump_json(args.out, review)
    if args.markdown:
        Path(args.markdown).write_text(render_markdown(review, spec), encoding="utf-8")
    print(f"evaluated {review['totals']['drafts']} drafts -> {args.out}", flush=True)
    return 0


def render_markdown(review: dict, spec: dict) -> str:
    lines = [f"# {spec.get('title', 'Prose Studio review')}", ""]
    lines.append(f"Generated: {review.get('generated_at')}")
    lines.append("")
    totals = review.get("totals") or {}
    lines.append(
        f"Drafts evaluated: {totals.get('drafts', 0)}. Fully passing drafts: "
        f"{totals.get('production_ready_drafts', 0)}/{totals.get('drafts', 0)}."
    )
    lines.append("")
    lines.append("## Model summary")
    lines.append("")
    lines.append("| Model | Route/model | License | Checklist pass | Avg latency | Avg words | Top failures |")
    lines.append("|---|---|---|---:|---:|---:|---|")
    for mid, ms in (review.get("models") or {}).items():
        failures = ", ".join(f"{k} ({v})" for k, v in list((ms.get("failure_counts") or {}).items())[:5]) or "none"
        lines.append(
            f"| {ms.get('label', mid)} | {ms.get('model','')} | {ms.get('license','')} | "
            f"{ms.get('checks_passed',0)}/{ms.get('checks_total',0)} ({ms.get('pass_rate',0)}%) | "
            f"{ms.get('avg_elapsed_seconds','—')}s | {ms.get('avg_words','—')} | {failures} |"
        )
    lines.append("")
    lines.append("## Task results")
    for task_id, task_result in (review.get("tasks") or {}).items():
        task = next((t for t in spec.get("tasks") or [] if t["id"] == task_id), {})
        lines.append("")
        lines.append(f"### {task.get('title', task_id)}")
        lines.append("")
        leaders = task_result.get("automated_leaders") or (
            [task_result.get("automated_leader")] if task_result.get("automated_leader") else []
        )
        labels = {
            mid: row.get("label", mid)
            for mid, row in (task_result.get("models") or {}).items()
        }
        if not leaders:
            leader_text = "—"
        else:
            leader_text = ", ".join(labels.get(mid, mid) for mid in leaders)
            if len(leaders) > 1:
                leader_text = "Tie: " + leader_text
        lines.append(f"Checklist leader: {leader_text}")
        lines.append("")
        lines.append("| Model | Checklist pass | Elapsed | Drafts |")
        lines.append("|---|---:|---:|---|")
        for mid, row in (task_result.get("models") or {}).items():
            word_counts = ", ".join(str(d.get("words")) for d in row.get("drafts") or [])
            lines.append(
                f"| {row.get('label', mid)} | {row.get('passed',0)}/{row.get('total',0)} ({row.get('pass_rate',0)}%) | "
                f"{row.get('elapsed_seconds','—')}s | words: {word_counts} |"
            )
        for mid, row in (task_result.get("models") or {}).items():
            lines.append("")
            lines.append(f"**{row.get('label', mid)}** — run `{row.get('run_id','')}`")
            for d in row.get("drafts") or []:
                failed = [c for c in d.get("checks") or [] if not c["passed"]]
                status = "PASS" if not failed else "FAIL"
                lines.append(
                    f"- Draft {d['index']}: {status} {d.get('passed',0)}/{d.get('total',0)} "
                    f"({d.get('pass_rate',0)}%), {d.get('words')} words"
                )
                for c in failed:
                    lines.append(f"  - ✗ {c.get('label')}: {c.get('detail')}")
    assessment = review.get("assessment") or spec.get("assessment") or {}
    if assessment:
        lines.append("")
        lines.append("## Editorial assessment")
        lines.append("")
        if assessment.get("summary"):
            lines.append(str(assessment["summary"]).strip())
            lines.append("")
        for title, key in (("Current call", "current_call"), ("Production readiness", "production_readiness")):
            if assessment.get(key):
                lines.append(f"### {title}")
                lines.append("")
                lines.append(str(assessment[key]).strip())
                lines.append("")
        if assessment.get("model_notes"):
            lines.append("### Model notes")
            lines.append("")
            for mid, note in assessment["model_notes"].items():
                lines.append(f"- **{mid}**: {note}")
            lines.append("")
        if assessment.get("task_notes"):
            lines.append("### Task notes")
            lines.append("")
            for tid, note in assessment["task_notes"].items():
                lines.append(f"- **{tid}**: {note}")
            lines.append("")
        if assessment.get("next_actions"):
            lines.append("### Next actions")
            lines.append("")
            for action in assessment["next_actions"]:
                lines.append(f"- {action}")
            lines.append("")
    return "\n".join(lines).rstrip() + "\n"


def main(argv=None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="command", required=True)
    collect = sub.add_parser("collect")
    collect.add_argument("--spec", required=True)
    collect.add_argument("--out", required=True)
    collect.add_argument("--force", action="store_true")
    collect.add_argument("--attempts", type=int, default=2)
    collect.add_argument("--retry-wait", type=float, default=4.0)
    collect.set_defaults(func=cmd_collect)
    evaluate = sub.add_parser("evaluate")
    evaluate.add_argument("--spec", required=True)
    evaluate.add_argument("--runs", required=True)
    evaluate.add_argument("--out", required=True)
    evaluate.add_argument("--markdown")
    evaluate.add_argument("--models-from-runs", action="store_true")
    evaluate.set_defaults(func=cmd_evaluate)
    args = parser.parse_args(argv)
    return args.func(args)


if __name__ == "__main__":
    raise SystemExit(main())
