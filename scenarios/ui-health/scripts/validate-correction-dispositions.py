#!/usr/bin/env python3
"""Fail closed unless every confirmed EX1 correction has a terminal outcome.

Input is a private, versioned JSON manifest. The validator emits counts only; it
never echoes correction IDs, source text, screenshots, or reviewer notes.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import re
import stat
import sys
from datetime import date
from pathlib import Path

SCHEMA = "ex1.correction-dispositions.v1"
GOLD_SCHEMA = "ui-health.ex1-gold.v1"
TEST_SUFFIXES = ("_test.go", ".test.ts", ".test.tsx", ".spec.ts", ".spec.tsx")


class InvalidManifest(ValueError):
    pass


def _contains_symlink(path: Path) -> bool:
    absolute = Path(os.path.abspath(path.expanduser()))
    current = Path(absolute.anchor)
    for part in absolute.parts[1:]:
        current /= part
        try:
            if current.is_symlink():
                return True
        except OSError:
            return True
    return False


def _require_private_mode(path: Path) -> None:
    if stat.S_IMODE(path.stat().st_mode) & 0o077:
        raise InvalidManifest("private EX1 files cannot be group/world accessible")
    directory = path.parent
    while directory.name != "private":
        if stat.S_IMODE(directory.stat().st_mode) & 0o077:
            raise InvalidManifest("private EX1 directories must deny group/world access")
        if directory.parent == directory:
            raise InvalidManifest("private file is outside a private run directory")
        directory = directory.parent
    if stat.S_IMODE(directory.stat().st_mode) & 0o077:
        raise InvalidManifest("private EX1 directories must deny group/world access")


def _private(path: Path) -> None:
    root = Path.home() / ".vrooli/research/topics/experience-engineering/runs"
    if _contains_symlink(path):
        raise InvalidManifest("manifest path cannot traverse symlinks")
    resolved = path.expanduser().resolve()
    try:
        relative = resolved.relative_to(root.resolve())
    except ValueError as exc:
        raise InvalidManifest("manifest must be inside a private experience-engineering run") from exc
    if len(relative.parts) < 3 or relative.parts[1] != "private":
        raise InvalidManifest("manifest must be inside the private experience-engineering runs tree")
    _require_private_mode(resolved)


def _private_file(private_dir: Path, raw: object, label: str) -> Path:
    if not isinstance(raw, str) or not raw.strip():
        raise InvalidManifest(f"{label} must be a private relative path")
    rel = Path(raw)
    if rel.is_absolute() or ".." in rel.parts:
        raise InvalidManifest(f"{label} must stay under the private run directory")
    candidate = private_dir / rel
    if _contains_symlink(candidate):
        raise InvalidManifest(f"{label} path cannot traverse symlinks")
    resolved = candidate.resolve()
    try:
        resolved.relative_to(private_dir.resolve())
    except ValueError as exc:
        raise InvalidManifest(f"{label} resolves outside the private run directory") from exc
    if not resolved.is_file():
        raise InvalidManifest(f"{label} does not name an existing private file")
    _require_private_mode(resolved)
    return resolved


def _read_jsonl(path: Path, label: str) -> list[dict]:
    rows = []
    for number, line in enumerate(path.read_text(encoding="utf-8").splitlines(), 1):
        if not line.strip():
            continue
        try:
            row = json.loads(line)
        except json.JSONDecodeError as exc:
            raise InvalidManifest(f"{label} has invalid JSONL at line {number}") from exc
        if not isinstance(row, dict):
            raise InvalidManifest(f"{label} rows must be objects")
        rows.append(row)
    return rows


def _repo_file(root: Path, raw: object, label: str) -> tuple[Path, str]:
    if not isinstance(raw, str) or not raw.strip():
        raise InvalidManifest(f"{label} must be a repository-relative path")
    rel = Path(raw)
    if rel.is_absolute() or ".." in rel.parts:
        raise InvalidManifest(f"{label} must stay inside the repository")
    candidate = root / rel
    if _contains_symlink(candidate):
        raise InvalidManifest(f"{label} path cannot traverse symlinks")
    resolved = candidate.resolve()
    try:
        resolved.relative_to(root.resolve())
    except ValueError as exc:
        raise InvalidManifest(f"{label} resolves outside the repository") from exc
    if not resolved.is_file():
        raise InvalidManifest(f"{label} does not name an existing file")
    return resolved, rel.as_posix()


def _without_comments(text: str) -> str:
    """Remove line and block comments while preserving quoted rule IDs."""
    out: list[str] = []
    index = 0
    quote = ""
    block = False
    while index < len(text):
        pair = text[index:index + 2]
        char = text[index]
        if block:
            if pair == "*/":
                block = False
                index += 2
            else:
                out.append("\n" if char == "\n" else " ")
                index += 1
            continue
        if quote:
            out.append(char)
            if char == "\\" and quote != "`" and index + 1 < len(text):
                out.append(text[index + 1])
                index += 2
                continue
            if char == quote:
                quote = ""
            index += 1
            continue
        if pair == "//":
            while index < len(text) and text[index] != "\n":
                index += 1
            continue
        if pair == "/*":
            block = True
            index += 2
            continue
        if char in ('"', "'", "`"):
            quote = char
        out.append(char)
        index += 1
    return "".join(out)


def _test_body(text: str, test_name: object, suffix: str) -> str:
    if not isinstance(test_name, str) or not test_name.strip():
        raise InvalidManifest("enforced disposition needs the exact regression test name")
    if suffix.endswith("_test.go"):
        match = re.search(r"\bfunc\s+" + re.escape(test_name) + r"\s*\([^)]*\)\s*\{", text)
        if not match:
            raise InvalidManifest("named Go regression test is absent")
        start = match.end()
        depth = 1
        for index in range(start, len(text)):
            if text[index] == "{":
                depth += 1
            elif text[index] == "}":
                depth -= 1
                if depth == 0:
                    return text[start:index]
        raise InvalidManifest("named Go regression test has unbalanced braces")
    if not re.search(r"\b" + re.escape(test_name) + r"\b", text):
        raise InvalidManifest("named regression test is absent")
    return text


def _asserts_finding_code(body: str, rule_id: str) -> bool:
    """Require the named test to compare a live finding code to this rule ID."""
    executable = _without_comments(body)
    code_ref = r"(?:[A-Za-z_]\w*(?:\[[^\]]+\])?\.(?:Code|code)|[A-Za-z_]\w*\.GetCode\(\))"
    literal_id = r"[\"']" + re.escape(rule_id) + r"[\"']"
    patterns = (
        code_ref + r"[\s\S]{0,160}" + literal_id,
        literal_id + r"[\s\S]{0,160}" + code_ref,
    )
    return any(re.search(pattern, executable) for pattern in patterns)


def validate(manifest: dict, repo_root: Path, private_dir: Path) -> dict:
    if manifest.get("schema") != SCHEMA:
        raise InvalidManifest(f"schema must be {SCHEMA}")
    freeze_path = _private_file(private_dir, manifest.get("freeze_manifest"), "freeze manifest")
    corpus_path = _private_file(private_dir, manifest.get("frozen_corpus"), "frozen corpus")
    gold_path = _private_file(private_dir, manifest.get("gold_labels"), "gold labels")
    freeze = json.loads(freeze_path.read_text(encoding="utf-8"))
    if not isinstance(freeze, dict) or freeze.get("schema") != GOLD_SCHEMA:
        raise InvalidManifest("freeze manifest has an unsupported schema")
    corpus_bytes = corpus_path.read_bytes()
    freeze_sha = hashlib.sha256(corpus_bytes).hexdigest()
    if freeze_sha != freeze.get("freeze_sha256") or freeze_sha != freeze.get("source_sha256"):
        raise InvalidManifest("frozen corpus digest does not match its immutable freeze manifest")

    corpus = _read_jsonl(corpus_path, "frozen corpus")
    source_ids: set[str] = set()
    split_counts = {"train": 0, "heldout_latest_30pct": 0}
    for row in corpus:
        ident, split = row.get("instance_id"), row.get("split")
        if not isinstance(ident, str) or not ident or ident in source_ids:
            raise InvalidManifest("frozen corpus needs unique non-empty instance_id values")
        if split not in split_counts:
            raise InvalidManifest("frozen corpus has an unsupported split")
        source_ids.add(ident)
        split_counts[split] += 1
    if split_counts != freeze.get("split_counts") or len(source_ids) != freeze.get("rows"):
        raise InvalidManifest("frozen corpus membership does not match its freeze manifest")

    gold_rows = _read_jsonl(gold_path, "gold labels")
    gold_ids: set[str] = set()
    eligible: set[str] = set()
    reviewers = manifest.get("human_reviewers")
    adjudicator = manifest.get("human_adjudicator")
    if not isinstance(reviewers, list) or len(reviewers) != 2 or any(not isinstance(x, str) or not x.strip() for x in reviewers) or reviewers[0] == reviewers[1]:
        raise InvalidManifest("manifest must identify two distinct human reviewers")
    if not isinstance(adjudicator, str) or not adjudicator.strip() or adjudicator in reviewers:
        raise InvalidManifest("manifest must identify a distinct human adjudicator")
    excluded = deferred = 0
    valid_classes = {"navigation_crowding", "touch_target", "typography_hierarchy", "spacing_layout",
                     "safe_area_chrome", "color_contrast", "visual_polish", "functionality_regression",
                     "design_system", "no_observed_defect", "uncertain"}
    for row in gold_rows:
        ident, labels = row.get("instance_id"), row.get("labels")
        if not isinstance(ident, str) or ident not in source_ids or ident in gold_ids:
            raise InvalidManifest("gold labels have unknown or duplicate corpus instance IDs")
        if not isinstance(labels, list) or not labels or any(label not in valid_classes for label in labels) or len(set(labels)) != len(labels):
            raise InvalidManifest("gold label row has missing, duplicate, or unsupported labels")
        if row.get("basis") not in ("independent_agreement", "adjudicated"):
            raise InvalidManifest("gold row lacks independent agreement or adjudication provenance")
        row_reviewers = row.get("reviewers")
        if (not isinstance(row_reviewers, list) or len(row_reviewers) != 2
                or any(not isinstance(x, str) for x in row_reviewers)
                or len(set(row_reviewers)) != 2 or set(row_reviewers) != set(reviewers)):
            raise InvalidManifest("gold row reviewer identities do not match the manifest")
        if row["basis"] == "adjudicated" and row.get("adjudicator") != adjudicator:
            raise InvalidManifest("gold row adjudicator does not match the manifest")
        if row["basis"] == "independent_agreement" and "adjudicator" in row:
            raise InvalidManifest("agreement row must not claim an adjudication")
        gold_ids.add(ident)
        if "uncertain" in labels:
            if len(labels) != 1:
                raise InvalidManifest("uncertain cannot be combined with defect labels")
            deferred += 1
        elif "no_observed_defect" in labels:
            if len(labels) != 1:
                raise InvalidManifest("no_observed_defect cannot be combined with defect labels")
            excluded += 1
        else:
            eligible.add(ident)
    if gold_ids != source_ids:
        raise InvalidManifest("gold labels must cover every frozen corpus row exactly once")
    expected_gold_sha = manifest.get("gold_labels_sha256")
    actual_gold_sha = hashlib.sha256(gold_path.read_bytes()).hexdigest()
    if expected_gold_sha != actual_gold_sha:
        raise InvalidManifest("gold label digest does not match disposition manifest")
    if not eligible:
        raise InvalidManifest("no confirmed corrections are present; empty review cannot prove terminal coverage")

    dispositions = manifest.get("dispositions")
    if not isinstance(dispositions, list):
        raise InvalidManifest("dispositions must be an array")

    by_id: dict[str, list[dict]] = {}
    for item in dispositions:
        if not isinstance(item, dict) or not isinstance(item.get("correction_id"), str):
            raise InvalidManifest("each disposition needs a correction_id")
        ident = item["correction_id"]
        if ident not in eligible:
            raise InvalidManifest("disposition references an unknown or excluded correction")
        by_id.setdefault(ident, []).append(item)

    if set(by_id) != eligible:
        raise InvalidManifest("every confirmed correction needs one terminal disposition")
    if any(len(items) != 1 for items in by_id.values()):
        raise InvalidManifest("a correction must have exactly one terminal disposition")

    enforced = declined = 0
    for (item,) in by_id.values():
        kind = item.get("kind")
        if kind == "enforced":
            checks = item.get("checks")
            if not isinstance(checks, list) or not checks:
                raise InvalidManifest("enforced disposition needs at least one live check")
            for check in checks:
                if not isinstance(check, dict):
                    raise InvalidManifest("check entries must be objects")
                rule_id = check.get("rule_id")
                if not isinstance(rule_id, str) or not re.fullmatch(r"[a-z][a-z0-9_]{2,100}", rule_id):
                    raise InvalidManifest("each check needs a stable rule_id")
                source, _ = _repo_file(repo_root, check.get("source"), "check source")
                test, test_rel = _repo_file(repo_root, check.get("test"), "regression test")
                if not test_rel.endswith(TEST_SUFFIXES):
                    raise InvalidManifest("regression test must use a recognized test-file suffix")
                if source.resolve() == test.resolve() or str(source).endswith(TEST_SUFFIXES):
                    raise InvalidManifest("live check source cannot be a regression test file")
                live_source = _without_comments(source.read_text(encoding="utf-8", errors="replace"))
                if rule_id not in live_source:
                    raise InvalidManifest("check rule_id is absent from its declared live source")
                test_text = test.read_text(encoding="utf-8", errors="replace")
                body = _test_body(test_text, check.get("test_name"), test_rel)
                if rule_id not in _without_comments(body):
                    raise InvalidManifest("check rule_id is absent from its declared regression test")
                if not re.search(r"\b(?:assert|expect|require)\b|\bt\.(?:Error|Fatal|Fail)(?:f)?\b", body):
                    raise InvalidManifest("named regression test has no recognizable assertion")
                if not _asserts_finding_code(body, rule_id):
                    raise InvalidManifest("named regression test must assert the exact finding Code for its rule_id")
            enforced += 1
        elif kind == "declined":
            if not isinstance(item.get("owner"), str) or not item["owner"].strip():
                raise InvalidManifest("decline needs an accountable owner")
            rationale = item.get("rationale")
            if not isinstance(rationale, str) or len(rationale.strip()) < 30:
                raise InvalidManifest("decline needs a specific rationale of at least 30 characters")
            reviewed = item.get("reviewed_on")
            try:
                date.fromisoformat(reviewed)
            except (TypeError, ValueError) as exc:
                raise InvalidManifest("decline needs a valid reviewed_on date") from exc
            declined += 1
        else:
            raise InvalidManifest("disposition kind must be enforced or declined")

    return {"status": "complete_for_confirmed", "confirmed": len(eligible), "enforced": enforced,
            "declined": declined, "excluded": excluded, "deferred": deferred}


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("manifest", type=Path, help="private EX1 disposition manifest")
    parser.add_argument("--repo-root", type=Path, default=Path(__file__).resolve().parents[3])
    args = parser.parse_args()
    try:
        _private(args.manifest)
        with args.manifest.open(encoding="utf-8") as stream:
            manifest = json.load(stream)
        if not isinstance(manifest, dict):
            raise InvalidManifest("manifest root must be an object")
        result = validate(manifest, args.repo_root, args.manifest.resolve().parent)
    except (OSError, json.JSONDecodeError, InvalidManifest) as exc:
        print(f"correction disposition validation failed: {exc}", file=sys.stderr)
        return 2
    print(json.dumps(result, sort_keys=True))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
