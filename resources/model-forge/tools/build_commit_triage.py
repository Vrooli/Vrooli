#!/usr/bin/env python3
"""Build a balanced, file-level commit-triage dataset from a git repository.

Each row asks the model to triage one changed file in its commit context:

    {"kind": "source|test|docs|deps|ci",
     "risk": "low|medium|high"}

The labels are derived from *what changed* by the documented rubric, not from the
author's wording. File-level rows make the categories balanceable: a single
large commit contributes a test row, a docs row, and a source row.

Usage:
    build_commit_triage.py --repo . --out rows.jsonl \
        --limit 4000 --max-files-per-commit 3 --diff-chars 1800
"""

from __future__ import annotations

import argparse
import hashlib
import json
import re
import subprocess
import sys
from collections import Counter
from pathlib import Path

COMMIT_MARKER = "@@COMMIT@@"
DIFF_GIT = re.compile(r"^diff --git a/(.+?) b/(.+)$")
SHA = re.compile(r"^[0-9a-f]{7,40}$")

KIND_ORDER = {"source": 0, "test": 1, "docs": 2, "deps": 3, "ci": 4}

DEPS_NAMES = {
    "go.mod", "go.sum", "package.json", "package-lock.json", "pnpm-lock.yaml",
    "yarn.lock", "uv.lock", "poetry.lock", "pipfile", "pipfile.lock",
    "cargo.toml", "cargo.lock", "gemfile", "gemfile.lock", "composer.json",
    "composer.lock", "pyproject.toml",
}
CI_NAMES = {"makefile", "dockerfile", "jenkinsfile", "justfile", "taskfile", "taskfile.yml"}

HIGH_PATH_TOKENS = (
    "auth", "permission", "credential", "secret", "password", "crypto",
    "payment", "billing", "migration", "migrations", "schema", "database",
    "sql", "security", "privilege", "sandbox", "policy",
)
HIGH_DIFF_PHRASES = (
    "password", "secret", "credential", "private key", "begin rsa", "begin openssh",
    "api_key", "api key", "chmod ", "sudo ", "rm -rf", "drop table",
    "delete from", "alter table", "os.system", "subprocess.", "eval(", "exec(",
    "privilege", "sandbox",
)


def parse_args(argv: list[str]) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Build file-level commit-triage rows")
    parser.add_argument("--repo", required=True)
    parser.add_argument("--out", required=True)
    parser.add_argument("--limit", type=int, default=4000)
    parser.add_argument("--max-files-per-commit", type=int, default=3)
    parser.add_argument("--max-commit-files", type=int, default=120)
    parser.add_argument("--max-file-diff-lines", type=int, default=400)
    parser.add_argument("--diff-chars", type=int, default=1800)
    parser.add_argument("--max-per-kind", type=int, default=700)
    parser.add_argument("--max-per-risk", type=int, default=1200)
    parser.add_argument("--min-rows", type=int, default=300)
    parser.add_argument("--compact-rubric", action="store_true",
                        help="Use a short rubric so the response fits in a 768-token training sequence")
    parser.add_argument("--max-prompt-files", type=int, default=40,
                        help="Maximum changed files listed in the prompt; all files still drive the label")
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


def file_kind(path: str) -> str:
    lowered = path.lower()
    parts = [part for part in lowered.split("/") if part]
    base = parts[-1] if parts else lowered
    if base.endswith("_test.go") or ".test." in base or ".spec." in base or base.startswith("test_"):
        return "test"
    if any(part in ("test", "tests", "__tests__", "spec", "testdata", "fixtures") for part in parts[:-1]):
        return "test"
    if parts and parts[0] == ".github":
        return "ci"
    if parts and parts[0] in (".gitlab", ".circleci"):
        return "ci"
    if base in CI_NAMES or base.startswith("dockerfile") or base.startswith("docker-compose"):
        return "ci"
    if base.endswith(".mk") or base.startswith("taskfile") or base.startswith("jenkinsfile"):
        return "ci"
    if base in DEPS_NAMES or (base.startswith("requirements") and base.endswith(".txt")):
        return "deps"
    if parts and parts[0] == "docs":
        return "docs"
    if base.endswith((".md", ".mdx", ".rst")) or base.startswith(("readme", "changelog", "license")):
        return "docs"
    return "source"


def split_files(block: str):
    """Yield (path, status, added, deleted, diff_text) per changed file."""
    lines = block.splitlines()
    current = None
    entry = None
    for line in lines:
        match = DIFF_GIT.match(line)
        if match:
            if entry:
                yield entry
            left, right = match.group(1), match.group(2)
            path = right if right != "/dev/null" else left
            entry = {"path": path, "status": "M", "added": 0, "deleted": 0, "binary": False, "diff": []}
            continue
        if entry is None:
            continue
        if line.startswith("new file mode"):
            entry["status"] = "A"
        elif line.startswith("deleted file mode"):
            entry["status"] = "D"
        elif line.startswith("rename from") or line.startswith("rename to"):
            entry["status"] = "R"
        elif line.startswith("Binary files ") or line.startswith("GIT binary patch"):
            entry["binary"] = True
        elif line.startswith("+") and not line.startswith("+++"):
            entry["added"] += 1
            entry["diff"].append(line)
        elif line.startswith("-") and not line.startswith("---"):
            entry["deleted"] += 1
            entry["diff"].append(line)
        elif line.startswith("@@"):
            entry["diff"].append(line)
    if entry:
        yield entry


def select_excerpt(lines: list[str], diff_chars: int) -> str:
    """Keep the evidence a risk label depends on inside the prompt budget.

    A plain prefix truncation can hide the one line that makes a file high risk.
    Include every high-risk line (plus one line of context) first, then fill the
    remaining budget from the start of the diff.
    """
    priority: list[int] = []
    lowered = [line.lower() for line in lines]
    for index, line in enumerate(lowered):
        if line.startswith("@@") or any(phrase in line for phrase in HIGH_DIFF_PHRASES):
            priority.extend(range(max(0, index - 1), min(len(lines), index + 2)))
    ordered: list[int] = []
    seen: set[int] = set()
    for index in priority + list(range(len(lines))):
        if index not in seen:
            seen.add(index)
            ordered.append(index)
    selected: list[str] = []
    used = 0
    for index in ordered:
        line = lines[index]
        if used + len(line) + 1 > diff_chars:
            continue
        selected.append(line)
        used += len(line) + 1
    if len(selected) < len(lines):
        selected.append("... [diff excerpt is bounded; high-risk lines are prioritized]")
    return "\n".join(selected)


COMPACT_RUBRIC = (
    "Rubric: return {\"risk\":\"low|medium|high\"}.\n"
    "high: path or diff has auth, permissions, credentials, secrets, passwords, crypto, payment, billing, migrations, schema, database, SQL, destructive deletes, chmod/sudo, sandbox, privilege, security, or policy; or the file deletes >=80 lines.\n"
    "medium: source or dependency file, or >=30 changed lines.\n"
    "low: docs, tests, CI, or small non-code changes with no high-risk signal."
)


def build_prompt(files: list[tuple[str, str]], target: dict, commit_stats: dict, diff_chars: int, compact: bool = False, max_files: int = 40) -> str:
    # Keep the prompt inside the training sequence budget. The label still uses
    # every file; the model sees a bounded sample plus the remaining count.
    listed = files[: max(1, max_files)]
    file_lines = "\n".join(f"{status}\t{path}" for status, path in listed)
    if len(files) > len(listed):
        file_lines += f"\n... +{len(files) - len(listed)} more files"
    excerpt = select_excerpt(target["diff"], diff_chars)
    rubric = COMPACT_RUBRIC if compact else (
        "Rubric:\n"
        "- risk: high if this file's path or diff indicates auth, permissions, credentials, secrets, passwords, crypto, payment, billing, migrations, schema, database, SQL, destructive deletes, chmod/sudo, sandboxing, privilege, security, or policy; or if this file deletes at least 80 lines.\n"
        "  medium if the file is source code or a dependency manifest/lock (for example .go, .py, .ts, .js, .rs, .sql, go.mod, package.json, uv.lock, requirements.txt), or the file changes at least 30 lines.\n"
        "  low otherwise: documentation, tests, CI config, and small non-code changes with no high-risk indicators."
    )
    return (
        ("You triage one changed file in a git commit. Return exactly one JSON object and nothing else.\n\n" if not compact else "")
        + rubric + "\n\n"
        f"Commit changes {commit_stats['files']} files, +{commit_stats['added']}/-{commit_stats['deleted']} lines:\n{file_lines}\n\n"
        f"File under review: {target['path']} ({target['status']}, +{target['added']}/-{target['deleted']})\n"
        f"Diff:\n{excerpt}\n\n"
        'Return JSON: {"risk": "..."}'
    )


def label_file(target: dict) -> dict:
    kind = file_kind(target["path"])
    path_text = target["path"].lower()
    diff_text = "\n".join(target["diff"]).lower()
    high = any(token in path_text for token in HIGH_PATH_TOKENS) or any(
        phrase in diff_text for phrase in HIGH_DIFF_PHRASES
    )
    if target["deleted"] >= 80:
        high = True
    if high:
        risk = "high"
    elif kind in ("source", "deps") or (target["added"] + target["deleted"]) >= 30:
        risk = "medium"
    else:
        risk = "low"
    return {"risk": risk}


def parse_commit(block: str, args: argparse.Namespace):
    lines = block.splitlines()
    if not lines:
        return []
    sha = lines[0].strip()
    if not SHA.fullmatch(sha):
        return []
    entries = [entry for entry in split_files(block) if not entry["binary"]]
    if not entries or len(entries) > args.max_commit_files:
        return []
    files = [(entry["path"], entry["status"]) for entry in entries]
    commit_stats = {
        "files": len(entries),
        "added": sum(entry["added"] for entry in entries),
        "deleted": sum(entry["deleted"] for entry in entries),
    }
    rows = []
    area = entries[0]["path"].split("/")[0] if "/" in entries[0]["path"] else "root"
    for target in entries:
        if target["added"] + target["deleted"] > args.max_file_diff_lines:
            continue
        labels = label_file(target)
        response = json.dumps(labels, sort_keys=True)
        prompt = build_prompt(files, target, commit_stats, args.diff_chars, compact=args.compact_rubric, max_files=args.max_prompt_files)
        if len(prompt) > 7000:
            continue
        text = (
            f"<|im_start|>user\n{prompt}<|im_end|>\n"
            f"<|im_start|>assistant\n{response}<|im_end|>"
        )
        rows.append({
            "id": f"{sha}:{target['path']}",
            "commit": sha,
            "repo": area,
            "task_family": "commit-file-triage",
            "prompt": prompt,
            "response": response,
            "text": text,
            "labels": labels,
            "stats": {
                "kind": file_kind(target["path"]),
                "files": commit_stats["files"], "added": commit_stats["added"],
                "deleted": commit_stats["deleted"], "file_added": target["added"], "file_deleted": target["deleted"],
            },
        })
        if len(rows) >= args.max_files_per_commit:
            break
    return rows


def main(argv: list[str]) -> int:
    args = parse_args(argv)
    repo = Path(args.repo).resolve()
    output = run_git(repo, [
        "log", "--no-merges", "--no-color", "--no-ext-diff", "--unified=1",
        f"--format={COMMIT_MARKER}%H", f"--max-count={args.limit}", "-p",
    ])
    rows: list[dict] = []
    seen: set[str] = set()
    kind_counts: Counter = Counter()
    risk_counts: Counter = Counter()
    skipped = 0
    for block in output.split(COMMIT_MARKER):
        if not block.strip():
            continue
        for row in parse_commit(block, args):
            labels = row["labels"]
            kind = row["stats"]["kind"]
            if row["id"] in seen:
                continue
            if args.max_per_kind and kind_counts[kind] >= args.max_per_kind:
                skipped += 1
                continue
            if args.max_per_risk and risk_counts[labels["risk"]] >= args.max_per_risk:
                skipped += 1
                continue
            seen.add(row["id"])
            kind_counts[kind] += 1
            risk_counts[labels["risk"]] += 1
            rows.append(row)

    if len(rows) < args.min_rows:
        raise SystemExit(f"produced {len(rows)} rows, below the minimum {args.min_rows}")
    rows.sort(key=lambda row: row["id"])
    out = Path(args.out)
    out.parent.mkdir(parents=True, exist_ok=True)
    with out.open("w", encoding="utf-8") as handle:
        for row in rows:
            handle.write(json.dumps(row, sort_keys=True) + "\n")
    summary = {
        "status": "built",
        "rows": len(rows),
        "skipped": skipped,
        "kind": dict(kind_counts),
        "risk": dict(risk_counts),
        "out": str(out),
        "sha256": hashlib.sha256(out.read_bytes()).hexdigest(),
    }
    print(json.dumps(summary, indent=2))
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
