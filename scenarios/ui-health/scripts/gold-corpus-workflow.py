#!/usr/bin/env python3
"""Freeze a private correction corpus and prepare blind human gold labels.

This tool never assigns labels. Suggested labels, source rows, packets, decisions, and
the row-to-case key must remain in a local private runs/.../private directory.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import secrets
import stat
from pathlib import Path
from typing import Any

SCHEMA = "ui-health.ex1-gold.v1"
CLASSES = frozenset({
    "navigation_crowding", "touch_target", "typography_hierarchy",
    "spacing_layout", "safe_area_chrome", "color_contrast", "visual_polish",
    "functionality_regression", "design_system", "no_observed_defect", "uncertain",
})
DEFAULT_PRIVATE = Path.home() / ".vrooli/research/topics/experience-engineering/runs/steward-raise-ux-tooling-20261112/private"
PRIVATE_RUNS_ROOT = Path.home() / ".vrooli/research/topics/experience-engineering/runs"


class WorkflowError(ValueError):
    pass


def _secure_dir(path: Path) -> None:
    path.mkdir(parents=True, exist_ok=True, mode=0o700)
    os.chmod(path, 0o700)
    if stat.S_IMODE(path.stat().st_mode) & 0o077:
        raise WorkflowError("private directory permissions could not be enforced")


def _write_private(path: Path, data: bytes) -> None:
    _secure_dir(path.parent)
    fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(fd, "wb") as out:
        out.write(data)
    os.chmod(path, 0o600)


def _is_private_run_path(path: Path) -> bool:
    """Accept paths below any private run and reject symlink traversal."""
    try:
        if ".." in path.parts:
            return False
        absolute = Path(os.path.abspath(path.expanduser()))
        resolved_root = PRIVATE_RUNS_ROOT.resolve(strict=False)
        resolved = absolute.resolve(strict=False)
        relative = resolved.relative_to(resolved_root)
        if len(relative.parts) < 2 or relative.parts[1] != "private":
            return False
        # Inspect every existing component using the original absolute path. A
        # symlinked run dir, private dir, file, or ancestor invalidates the path.
        current = Path(absolute.anchor)
        for part in absolute.parts[1:]:
            current /= part
            try:
                if stat.S_ISLNK(current.lstat().st_mode):
                    return False
            except FileNotFoundError:
                continue
        return True
    except (ValueError, OSError):
        return False


def _jsonl(path: Path) -> tuple[list[dict[str, Any]], bytes]:
    raw = path.read_bytes()
    rows = []
    for number, line in enumerate(raw.splitlines(), 1):
        if not line.strip():
            continue
        try:
            row = json.loads(line)
        except (UnicodeDecodeError, json.JSONDecodeError) as exc:
            raise WorkflowError(f"invalid JSONL at line {number}") from exc
        if not isinstance(row, dict):
            raise WorkflowError(f"non-object row at line {number}")
        rows.append(row)
    return rows, raw


def freeze(source: Path, private_dir: Path) -> dict[str, Any]:
    if private_dir.exists() and any(private_dir.iterdir()):
        if (private_dir / "frozen-corpus.jsonl").exists():
            raise WorkflowError("a frozen corpus already exists; freezes are immutable")
    rows, raw = _jsonl(source)
    seen: set[str] = set()
    split_counts = {"train": 0, "heldout_latest_30pct": 0}
    for row in rows:
        ident = row.get("instance_id")
        split = row.get("split")
        if not isinstance(ident, str) or not ident or ident in seen:
            raise WorkflowError("every row needs a unique non-empty instance_id")
        seen.add(ident)
        if split not in split_counts:
            raise WorkflowError("source split is missing or outside the approved train/heldout partition")
        split_counts[split] += 1
    if not split_counts["train"] or not split_counts["heldout_latest_30pct"]:
        raise WorkflowError("both calibration and heldout rows are required")
    digest = hashlib.sha256(raw).hexdigest()
    manifest = {
        "schema": SCHEMA, "freeze_sha256": digest, "rows": len(rows),
        "split_counts": split_counts, "source_sha256": digest,
        "label_policy": "labels are human-authored; suggested labels are excluded from blind packets",
    }
    _write_private(private_dir / "frozen-corpus.jsonl", raw)
    _write_private(private_dir / "freeze-manifest.json", (json.dumps(manifest, sort_keys=True, indent=2) + "\n").encode())
    return {"rows": len(rows), "split_counts": split_counts, "freeze_sha256": digest}


def make_packets(corpus_path: Path, private_dir: Path, reviewer_a: str, reviewer_b: str) -> dict[str, int]:
    if not reviewer_a.strip() or not reviewer_b.strip() or reviewer_a == reviewer_b:
        raise WorkflowError("two distinct, named reviewers are required")
    rows, raw = _jsonl(corpus_path)
    manifest = json.loads((private_dir / "freeze-manifest.json").read_text())
    if hashlib.sha256(raw).hexdigest() != manifest.get("freeze_sha256"):
        raise WorkflowError("frozen corpus digest mismatch")
    case_ids = {row["instance_id"]: secrets.token_hex(16) for row in rows}
    mappings: dict[str, dict[str, str]] = {reviewer_a: {}, reviewer_b: {}}
    for reviewer in (reviewer_a, reviewer_b):
        packet = []
        for row in rows:
            # Do not expose source IDs, split, weak labels, prior labels, or reviewer identity.
            case_id = case_ids[row["instance_id"]]
            mappings[reviewer][case_id] = row["instance_id"]
            item: dict[str, Any] = {"case_id": case_id, "text": row.get("text", "")}
            if row.get("private_screenshots"):
                item["private_screenshots"] = row["private_screenshots"]
            packet.append(item)
        _write_private(private_dir / f"blind-{hashlib.sha256(reviewer.encode()).hexdigest()[:12]}.jsonl",
                       b"".join((json.dumps(x, ensure_ascii=False) + "\n").encode() for x in packet))
    _write_private(private_dir / "blind-key.json", (json.dumps({"reviewers": mappings}, sort_keys=True) + "\n").encode())
    return {"reviewers": 2, "cases_each": len(rows)}


def adjudicate(key_path: Path, review_a_path: Path, review_b_path: Path,
               decisions_path: Path, adjudicator: str, output_path: Path) -> dict[str, int]:
    key = json.loads(key_path.read_text())
    reviewers = list(key.get("reviewers", {}))
    if len(reviewers) != 2 or reviewers[0] == reviewers[1] or adjudicator in reviewers or not adjudicator.strip():
        raise WorkflowError("adjudicator and two independent reviewers must be distinct")
    maps = key["reviewers"]
    reviews = [json.loads(p.read_text()) for p in (review_a_path, review_b_path)]
    if {review.get("reviewer_id") for review in reviews} != set(reviewers):
        raise WorkflowError("review packet identity mismatch")
    review_by_id = {review["reviewer_id"]: review for review in reviews}
    def by_case(doc: dict[str, Any], expected: set[str]) -> dict[str, list[str]]:
        entries = doc.get("labels")
        if not isinstance(entries, list):
            raise WorkflowError("review requires a labels array")
        result: dict[str, list[str]] = {}
        for entry in entries:
            if not isinstance(entry, dict) or entry.get("case_id") not in expected or entry["case_id"] in result:
                raise WorkflowError("unknown or duplicate case in review")
            labels = entry.get("labels")
            if not isinstance(labels, list) or not labels or any(x not in CLASSES for x in labels) or len(set(labels)) != len(labels):
                raise WorkflowError("each reviewed case needs explicit valid labels (including uncertain/no_observed_defect when appropriate)")
            result[entry["case_id"]] = sorted(labels)
        if set(result) != expected:
            raise WorkflowError("both blind reviews must cover every frozen case")
        return result
    cases_a, cases_b = set(maps[reviewers[0]]), set(maps[reviewers[1]])
    if cases_a != cases_b:
        raise WorkflowError("blind packets do not cover the same frozen cases")
    a = by_case(review_by_id[reviewers[0]], cases_a)
    b = by_case(review_by_id[reviewers[1]], cases_b)
    decisions_doc = json.loads(decisions_path.read_text())
    decisions = decisions_doc.get("adjudications")
    if not isinstance(decisions, list):
        raise WorkflowError("explicit adjudications array is required")
    by_decision = {}
    for item in decisions:
        if not isinstance(item, dict) or item.get("case_id") not in cases_a or item["case_id"] in by_decision:
            raise WorkflowError("unknown or duplicate adjudication case")
        labels = item.get("labels")
        rationale = item.get("rationale")
        if not isinstance(labels, list) or not labels or any(x not in CLASSES for x in labels) or len(set(labels)) != len(labels):
            raise WorkflowError("adjudication needs explicit valid labels")
        if not isinstance(rationale, str) or len(rationale.strip()) < 20:
            raise WorkflowError("adjudication disagreement requires a specific rationale")
        by_decision[item["case_id"]] = {"labels": sorted(labels), "rationale": rationale.strip()}
    output = []
    disagreements = 0
    for case in sorted(cases_a):
        source_id = maps[reviewers[0]][case]
        if maps[reviewers[1]].get(case) != source_id:
            raise WorkflowError("blind key maps reviewers to different source rows")
        if a[case] == b[case]:
            output.append({"instance_id": source_id, "labels": a[case], "basis": "independent_agreement",
                           "reviewers": reviewers})
        else:
            disagreements += 1
            if case not in by_decision:
                raise WorkflowError("every disagreement requires explicit adjudication")
            decision = by_decision.pop(case)
            output.append({"instance_id": source_id, "labels": decision["labels"], "basis": "adjudicated",
                           "reviewers": reviewers, "adjudicator": adjudicator,
                           "rationale": decision["rationale"]})
    if by_decision:
        raise WorkflowError("adjudication supplied for a case without disagreement")
    _write_private(output_path, ("\n".join(json.dumps(x, ensure_ascii=False, sort_keys=True) for x in output) + "\n").encode())
    return {"gold_rows": len(output), "agreements": len(output) - disagreements, "adjudicated": disagreements}


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="command", required=True)
    f = sub.add_parser("freeze"); f.add_argument("source", type=Path); f.add_argument("--private-dir", type=Path, default=DEFAULT_PRIVATE)
    p = sub.add_parser("packets"); p.add_argument("--corpus", type=Path, default=DEFAULT_PRIVATE / "frozen-corpus.jsonl"); p.add_argument("--private-dir", type=Path, default=DEFAULT_PRIVATE); p.add_argument("--reviewer-a", required=True); p.add_argument("--reviewer-b", required=True)
    a = sub.add_parser("adjudicate"); a.add_argument("--private-dir", type=Path, default=DEFAULT_PRIVATE); a.add_argument("--review-a", type=Path, required=True); a.add_argument("--review-b", type=Path, required=True); a.add_argument("--decisions", type=Path, required=True); a.add_argument("--adjudicator", required=True); a.add_argument("--output", type=Path, default=DEFAULT_PRIVATE / "gold-labels.jsonl")
    args = parser.parse_args()
    if args.command == "freeze":
        if not _is_private_run_path(args.source) or not _is_private_run_path(args.private_dir):
            raise WorkflowError("freeze source and output must stay under a local ~/.vrooli/research/topics/experience-engineering/runs/<run>/private tree")
        result = freeze(args.source, args.private_dir)
    elif args.command == "packets":
        if not _is_private_run_path(args.corpus) or not _is_private_run_path(args.private_dir):
            raise WorkflowError("corpus and packet outputs must stay under a local private run tree")
        result = make_packets(args.corpus, args.private_dir, args.reviewer_a, args.reviewer_b)
    else:
        paths = (args.review_a, args.review_b, args.decisions, args.output, args.private_dir / "blind-key.json")
        if any(not _is_private_run_path(path) for path in paths):
            raise WorkflowError("reviews, decisions, key, and gold output must stay under a local private run tree")
        result = adjudicate(args.private_dir / "blind-key.json", args.review_a, args.review_b, args.decisions, args.adjudicator, args.output)
    print(json.dumps(result, sort_keys=True))


if __name__ == "__main__":
    try:
        main()
    except (WorkflowError, OSError, json.JSONDecodeError) as exc:
        raise SystemExit(f"gold corpus workflow failed: {exc}")
