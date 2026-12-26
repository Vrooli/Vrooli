#!/usr/bin/env python3
"""Build a real commit-subject dataset from a git repository.

The dataset is derived from the repository's own history: each row pairs a
bounded change description (files + a short diff excerpt) with the subject the
author actually wrote. It is deliberately deterministic so a rebuild on the
same revision produces the same rows.

This is an operator tool, not a trainer. It writes JSONL rows that the
`datasets build` command can turn into an immutable, rights-pinned dataset.

Usage:
    build_commit_dataset.py --repo PATH --out rows.jsonl \
        --limit 4000 --max-per-area 30 --max-files 40 \
        --diff-chars 1200

Row shape:
    {"id": "<short sha>", "repo": "<top-level area>",
     "task_family": "commit-subject", "prompt": "...", "response": "..."}
"""

from __future__ import annotations

import argparse
import json
import re
import subprocess
import sys
from collections import defaultdict
from pathlib import Path

BLOCK = re.compile(r"^@@COMMIT@@([0-9a-f]{7,40})\t(.*)$")
DIFF_GIT = re.compile(r"^diff --git a/(.+?) b/(.+)$")


def parse_args(argv: list[str]) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Build commit-subject rows from git history")
    parser.add_argument("--repo", required=True, help="Git repository path")
    parser.add_argument("--out", required=True, help="Output JSONL path")
    parser.add_argument("--limit", type=int, default=4000, help="Maximum commits to scan")
    parser.add_argument("--max-per-area", type=int, default=30, help="Cap rows per top-level area")
    parser.add_argument("--max-files", type=int, default=40, help="Skip commits touching more files")
    parser.add_argument("--diff-chars", type=int, default=1200, help="Maximum diff excerpt characters")
    parser.add_argument("--min-subject", type=int, default=10, help="Minimum subject characters")
    parser.add_argument("--max-subject", type=int, default=100, help="Maximum subject characters")
    parser.add_argument("--min-rows", type=int, default=40, help="Fail when fewer rows are produced")
    parser.add_argument("--imperative-only", action="store_true", help="Keep only subjects that start with an imperative verb and look like a finished summary")
    parser.add_argument("--max-per-verb", type=int, default=0, help="Cap rows per leading verb when --imperative-only is set (0 disables)")
    parser.add_argument("--classification", action="store_true", help="Emit commit-type classification rows (one of add/fix/update/refactor/remove)")
    parser.add_argument("--max-per-label", type=int, default=0, help="Cap rows per classification label (0 disables)")
    return parser.parse_args(argv)


def run_git(repo: Path, args: list[str]) -> str:
    result = subprocess.run(
        ["git", "-C", str(repo), *args],
        capture_output=True,
        text=True,
        encoding="utf-8",
        errors="replace",
        check=False,
    )
    if result.returncode != 0:
        raise SystemExit(f"git {' '.join(args)} failed: {result.stderr.strip()}")
    return result.stdout


IMPERATIVE_VERBS = {
    "add", "added", "adds", "allow", "allowed", "allows", "build", "builds",
    "bump", "bumped", "clarify", "clarified", "clean", "cleanup", "clean up",
    "consolidate", "consolidated", "correct", "corrected", "create", "created",
    "creates", "dedupe", "deduplicate", "delete", "deleted", "deprecate",
    "deprecated", "document", "documented", "drop", "dropped", "enable",
    "enabled", "enables", "expand", "expanded", "extract", "extracted", "fix",
    "fixed", "fixes", "harden", "hardened", "implement", "implemented",
    "implements", "improve", "improved", "improves", "introduce", "introduced",
    "introduces", "migrate", "migrated", "move", "moved", "polish", "polished",
    "refactor", "refactored", "remove", "removed", "removes", "rename",
    "renamed", "replace", "replaced", "repair", "repaired", "resolve",
    "resolved", "restructure", "restructured", "rework", "reworked", "route",
    "routed", "simplify", "simplified", "split", "support", "supported",
    "supports", "test", "tested", "tests", "tune", "tuned", "update",
    "updated", "updates", "upgrade", "upgraded", "validate", "validated",
    "wire", "wired",
}
PROGRESS_SUFFIX = re.compile(r"\bp\d+\b", re.IGNORECASE)

# Canonical commit-type classes. The mapping is deliberately small and stable so
# the classifier has a closed vocabulary and an exact-match grader.
COMMIT_TYPE_LABELS = ("add", "fix", "update", "refactor", "remove")
CLASS_MAP = {}
for _verb in ("add", "added", "adds", "allow", "allowed", "allows", "build", "builds",
              "create", "created", "creates", "enable", "enabled", "enables", "expand",
              "expanded", "implement", "implemented", "implements", "introduce",
              "introduced", "introduces", "route", "routed", "support", "supported",
              "supports", "wire", "wired"):
    CLASS_MAP[_verb] = "add"
for _verb in ("correct", "corrected", "fix", "fixed", "fixes", "harden", "hardened",
              "repair", "repaired", "resolve", "resolved", "validate", "validated"):
    CLASS_MAP[_verb] = "fix"
for _verb in ("adjust", "adjusted", "bump", "bumped", "improve", "improved", "improves",
              "polish", "polished", "tune", "tuned", "update", "updated", "updates",
              "upgrade", "upgraded"):
    CLASS_MAP[_verb] = "update"
for _verb in ("clean", "cleanup", "clean up", "consolidate", "consolidated", "dedupe",
              "deduplicate", "extract", "extracted", "migrate", "migrated", "move",
              "moved", "refactor", "refactored", "rename", "renamed", "replace",
              "replaced", "restructure", "restructured", "rework", "reworked",
              "simplify", "simplified", "split"):
    CLASS_MAP[_verb] = "refactor"
for _verb in ("delete", "deleted", "deprecate", "deprecated", "drop", "dropped",
              "remove", "removed", "removes"):
    CLASS_MAP[_verb] = "remove"



def leading_verb(subject: str) -> str:
    parts = re.split(r"[^a-z0-9]+", subject.lower())
    return parts[0] if parts and parts[0] else ""


def imperative_subject(subject: str) -> bool:
    if not 10 <= len(subject) <= 100:
        return False
    if PROGRESS_SUFFIX.search(subject):
        return False
    return leading_verb(subject) in IMPERATIVE_VERBS


def area_for(files: list[str]) -> str:
    areas = []
    for path in files:
        parts = [part for part in path.split("/") if part]
        if not parts:
            continue
        # Keep the first two segments for package/scenario grouping when the
        # first segment is a broad container.
        if parts[0] in {"packages", "scenarios", "resources", "docs", "skills"} and len(parts) > 1:
            areas.append(parts[0] + "/" + parts[1])
        else:
            areas.append(parts[0])
    if not areas:
        return "root"
    counts: dict[str, int] = defaultdict(int)
    for area in areas:
        counts[area] += 1
    return sorted(counts.items(), key=lambda item: (-item[1], item[0]))[0][0]


def render_classification_prompt(files: list[str], diff_excerpt: str) -> str:
    shown = "\n".join(f"- {path}" for path in files[:30])
    if len(files) > 30:
        shown += f"\n- ... and {len(files) - 30} more"
    return (
        "Classify one commit into exactly one label: add, fix, update, refactor, "
        "or remove.\n"
        "Return only the single lowercase label. Do not explain or add punctuation.\n\n"
        "Rules:\n"
        "- add: a new capability, file, dependency, or supported behavior\n"
        "- fix: a defect, regression, or validation correction\n"
        "- update: a version bump, tuning, improvement, or behavior change\n"
        "- refactor: a structural change without a behavior change\n"
        "- remove: deletion or deprecation\n\n"
        f"Changed files ({len(files)}):\n{shown}\n\n"
        f"Diff excerpt:\n{diff_excerpt}\n\n"
        "Label:"
    )


def render_prompt(files: list[str], diff_excerpt: str) -> str:
    shown = "\n".join(f"- {path}" for path in files[:30])
    if len(files) > 30:
        shown += f"\n- ... and {len(files) - 30} more"
    return (
        "You write the single subject line for a commit in the Vrooli repository.\n"
        "Return exactly one line. Do not greet the reader, add a preamble, use quotes, "
        "or write markdown.\n"
        "Be direct and specific, and name the affected component or workflow. "
        "Start with a verb when the change is an action.\n\n"
        f"Changed files ({len(files)}):\n{shown}\n\n"
        f"Diff excerpt:\n{diff_excerpt}"
    )


def main(argv: list[str]) -> int:
    args = parse_args(argv)
    repo = Path(args.repo).resolve()
    if not (repo / ".git").exists():
        raise SystemExit(f"not a git repository: {repo}")
    raw = run_git(
        repo,
        [
            "log",
            "--no-merges",
            "--no-ext-diff",
            "--unified=0",
            "--pretty=format:@@COMMIT@@%H%x09%s",
            "-n",
            str(args.limit),
        ],
    )
    rows = []
    skipped = defaultdict(int)
    per_area: dict[str, int] = defaultdict(int)
    per_verb: dict[str, int] = defaultdict(int)
    per_label: dict[str, int] = defaultdict(int)
    for block in raw.split("@@COMMIT@@")[1:]:
        header, _, body = block.partition("\n")
        sha, _, subject = header.partition("\t")
        subject = subject.strip()
        if len(subject) < args.min_subject or len(subject) > args.max_subject:
            skipped["subject-length"] += 1
            continue
        if subject.lower().startswith("merge "):
            skipped["merge"] += 1
            continue
        if args.imperative_only and not imperative_subject(subject):
            skipped["non-imperative"] += 1
            continue
        files: list[str] = []
        diff_lines: list[str] = []
        for line in body.splitlines():
            match = DIFF_GIT.match(line)
            if match:
                files.append(match.group(2))
                continue
            if line.startswith("+++ ") or line.startswith("--- "):
                continue
            if line.startswith("+") or line.startswith("-"):
                diff_lines.append(line)
        if not files:
            skipped["no-files"] += 1
            continue
        if len(files) > args.max_files:
            skipped["too-many-files"] += 1
            continue
        excerpt = "\n".join(diff_lines)
        if len(excerpt) > args.diff_chars:
            excerpt = excerpt[: args.diff_chars].rstrip() + "\n..."
        if not excerpt.strip():
            skipped["no-diff"] += 1
            continue
        area = area_for(files)
        if per_area[area] >= args.max_per_area:
            skipped["area-cap"] += 1
            continue
        verb = leading_verb(subject)
        label = ""
        if args.classification:
            label = CLASS_MAP.get(verb, "")
            if not label:
                skipped["unmapped-label"] += 1
                continue
        if args.max_per_verb and per_verb[verb] >= args.max_per_verb:
            skipped["verb-cap"] += 1
            continue
        if args.max_per_label and label and per_label[label] >= args.max_per_label:
            skipped["label-cap"] += 1
            continue
        per_area[area] += 1
        per_verb[verb] += 1
        if label:
            per_label[label] += 1
        rows.append(
            {
                "id": sha[:12],
                "repo": area,
                "task_family": "commit-type" if args.classification else ("commit-subject-quality" if args.imperative_only else "commit-subject"),
                "prompt": render_classification_prompt(files, excerpt) if args.classification else render_prompt(files, excerpt),
                "response": label if args.classification else subject,
            }
        )
    rows.sort(key=lambda row: row["id"])
    if len(rows) < args.min_rows:
        raise SystemExit(
            f"only {len(rows)} rows produced (need {args.min_rows}); "
            f"skipped={dict(sorted(skipped.items()))}"
        )
    out = Path(args.out)
    out.parent.mkdir(parents=True, exist_ok=True)
    with out.open("w", encoding="utf-8") as handle:
        for row in rows:
            handle.write(json.dumps(row, sort_keys=True) + "\n")
    label_counts: dict[str, int] = defaultdict(int)
    if args.classification:
        for row in rows:
            label_counts[row["response"]] += 1
    report = {
        "schema": "model-forge.commit-dataset-build/v1",
        "repo": str(repo),
        "rows": len(rows),
        "areas": len(per_area),
        "per_area": dict(sorted(per_area.items())),
        "per_verb": dict(sorted(per_verb.items())),
        "per_label": dict(sorted(label_counts.items())),
        "skipped": dict(sorted(skipped.items())),
        "out": str(out),
    }
    print(json.dumps(report, indent=2))
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
