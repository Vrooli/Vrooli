#!/usr/bin/env python3
"""Reproduce the retained SW23 baseline and account for caller-supplied or Git changes.

This command reads files only. It never reads current service state or infers
current measurements. Without --observations, current values are explicitly
unknown. Without --changes, line accounting is explicitly unknown.

Movement semantics: --changes path added/deleted counts exclude lines listed in
the separate moves array. Each move pairs one source path with one destination
path and counts the relocated lines once in the project total. Per-path `moved`
is the number of paired lines entering or leaving that path; per-boundary
`moved` counts each paired line once when either endpoint is in the boundary.
If a move crosses boundaries, each touched boundary reports it, so summing
boundary moved values can exceed the project total. Moves never increase
added/deleted or net reduction. Pairing is caller-asserted and requires an
evidence reference; this tool does not inspect diffs or validate the claim.

Run: python3 -I scorecard.py [--baseline FILE] [--observations FILE]
                              [--changes FILE | --git-diff BEFORE AFTER --git-paths FILE]
                              [--out FILE]
"""

from __future__ import annotations

import argparse
import hashlib
import json
import subprocess
import re
import sys
from pathlib import Path, PurePosixPath
from typing import Any

HERE = Path(__file__).resolve().parent
DEFAULT_BASELINE = HERE.parent / "templates" / "scorecard-baselines" / "standing-teams-work-routes-2026-11-09-v1.json"
CURRENT_SCHEMA = "vrooli.sw23.current-observations/1"
CHANGES_SCHEMA = "vrooli.sw23.line-accounting/1"
OUTPUT_SCHEMA = "vrooli.sw23.scorecard-report/1"
SHA256_RE = re.compile(r"^[0-9a-f]{64}$")


class InputError(ValueError):
    """A bounded input does not satisfy its declared contract."""


def read_json(path: Path, label: str) -> dict[str, Any]:
    try:
        value = json.loads(path.read_text(encoding="utf-8"))
    except OSError as exc:
        raise InputError(f"cannot read {label} {path}: {exc}") from exc
    except json.JSONDecodeError as exc:
        raise InputError(f"invalid JSON in {label} {path}: {exc}") from exc
    if not isinstance(value, dict):
        raise InputError(f"{label} must be a JSON object")
    return value


def validate_baseline(data: dict[str, Any]) -> list[dict[str, str]]:
    if data.get("schema") != "vrooli.sw23.scorecard-baseline/1":
        raise InputError("unsupported baseline schema")
    if data.get("version") != 1:
        raise InputError("baseline version must be 1")
    if not isinstance(data.get("baseline_id"), str) or not data["baseline_id"].strip():
        raise InputError("baseline_id is required")
    if data.get("baseline_date") != "2026-11-09":
        raise InputError("this SW23 baseline must retain the 2026-11-09 date")
    source = data.get("source")
    if not isinstance(source, dict) or not isinstance(source.get("path"), str):
        raise InputError("baseline source path is required")
    if not isinstance(source.get("sha256"), str) or not SHA256_RE.fullmatch(source["sha256"]):
        raise InputError("baseline source sha256 must be lowercase hex")
    rows = data.get("rows")
    if not isinstance(rows, list) or len(rows) != 8:
        raise InputError("baseline must contain exactly eight scorecard rows")
    seen = set()
    clean = []
    for row in rows:
        if not isinstance(row, dict):
            raise InputError("each baseline row must be an object")
        row_id = row.get("id")
        if not isinstance(row_id, str) or not re.fullmatch(r"[a-z0-9]+(?:-[a-z0-9]+)*", row_id) or row_id in seen:
            raise InputError("baseline row IDs must be unique lowercase kebab-case strings")
        seen.add(row_id)
        for key in ("dimension", "historical_value", "target"):
            if not isinstance(row.get(key), str) or not row[key].strip():
                raise InputError(f"baseline row {row_id} requires {key}")
        clean.append({key: row[key] for key in ("id", "dimension", "historical_value", "target")})
    return clean


def validate_observations(data: dict[str, Any], row_ids: set[str]) -> tuple[str, dict[str, dict[str, Any]]]:
    if data.get("schema") != CURRENT_SCHEMA:
        raise InputError(f"observations schema must be {CURRENT_SCHEMA}")
    observed_at = data.get("observed_at")
    if not isinstance(observed_at, str) or not observed_at.strip():
        raise InputError("observations require a nonempty observed_at")
    rows = data.get("rows")
    if not isinstance(rows, list):
        raise InputError("observations rows must be an array")
    indexed: dict[str, dict[str, Any]] = {}
    for row in rows:
        if not isinstance(row, dict):
            raise InputError("each observation must be an object")
        row_id = row.get("id")
        if not isinstance(row_id, str) or row_id not in row_ids:
            raise InputError(f"observation references unknown scorecard row {row_id!r}")
        if row_id in indexed:
            raise InputError(f"duplicate observation for {row_id}")
        value = row.get("value")
        if value is None or isinstance(value, bool) or not isinstance(value, (str, int, float)):
            raise InputError(f"observation {row_id} value must be a non-null scalar")
        if isinstance(value, float) and (value != value or value in (float("inf"), float("-inf"))):
            raise InputError(f"observation {row_id} value must be finite")
        as_of = row.get("as_of")
        source = row.get("source")
        if not isinstance(as_of, str) or not as_of.strip() or not isinstance(source, str) or not source.strip():
            raise InputError(f"observation {row_id} requires nonempty as_of and source")
        indexed[row_id] = {"value": value, "as_of": as_of, "source": source}
    return observed_at, indexed


def safe_path(value: Any) -> str:
    if not isinstance(value, str) or not value or "\\" in value or value.startswith("/"):
        raise InputError("change path must be a nonempty repository-relative POSIX path")
    parsed = PurePosixPath(value)
    if parsed.as_posix() != value or any(part in ("", ".", "..") for part in parsed.parts):
        raise InputError(f"unsafe or non-normalized change path {value!r}")
    return value


def nonnegative_count(value: Any, label: str) -> int:
    if isinstance(value, bool) or not isinstance(value, int) or value < 0:
        raise InputError(f"{label} must be a nonnegative integer")
    return value


def account_changes(data: dict[str, Any]) -> dict[str, Any]:
    if data.get("schema") != CHANGES_SCHEMA:
        raise InputError(f"changes schema must be {CHANGES_SCHEMA}")
    evidence_kind = data.get("evidence_kind")
    if evidence_kind not in ("measured", "synthetic"):
        raise InputError("changes evidence_kind must be measured or synthetic")
    evidence_note = data.get("evidence_note")
    if not isinstance(evidence_note, str) or not evidence_note.strip():
        raise InputError("changes require an evidence_note stating the measurement basis")
    before = data.get("before_revision")
    after = data.get("after_revision")
    if not isinstance(before, str) or not before.strip() or not isinstance(after, str) or not after.strip():
        raise InputError("changes require before_revision and after_revision")
    if before == after:
        raise InputError("before_revision and after_revision must differ")
    boundary_rows = data.get("boundaries")
    moves = data.get("moves", [])
    if not isinstance(boundary_rows, list) or not boundary_rows:
        raise InputError("changes require at least one named boundary")
    if not isinstance(moves, list):
        raise InputError("moves must be an array")

    boundaries: dict[str, dict[str, Any]] = {}
    paths: dict[str, dict[str, Any]] = {}
    for boundary in boundary_rows:
        if not isinstance(boundary, dict):
            raise InputError("each boundary must be an object")
        name = boundary.get("name")
        entries = boundary.get("paths")
        if not isinstance(name, str) or not name.strip() or name in boundaries:
            raise InputError("boundary names must be nonempty and unique")
        if not isinstance(entries, list) or not entries:
            raise InputError(f"boundary {name} requires at least one path")
        boundaries[name] = {"name": name, "added": 0, "deleted": 0, "moved": 0,
                            "net_reduction": 0, "paths": []}
        for entry in entries:
            if not isinstance(entry, dict):
                raise InputError(f"paths in boundary {name} must be objects")
            path = safe_path(entry.get("path"))
            if path in paths:
                raise InputError(f"path {path} may appear in only one boundary")
            added = nonnegative_count(entry.get("added"), f"{path}.added")
            deleted = nonnegative_count(entry.get("deleted"), f"{path}.deleted")
            path_row = {"path": path, "boundary": name, "added": added, "deleted": deleted,
                        "moved": 0, "moved_in": 0, "moved_out": 0}
            paths[path] = path_row
            boundaries[name]["paths"].append(path_row)
            boundaries[name]["added"] += added
            boundaries[name]["deleted"] += deleted

    seen_pairs = set()
    project_moved = 0
    movement_rows = []
    for move in moves:
        if not isinstance(move, dict):
            raise InputError("each move must be an object")
        from_path = safe_path(move.get("from_path"))
        to_path = safe_path(move.get("to_path"))
        count = nonnegative_count(move.get("lines"), "move.lines")
        evidence = move.get("evidence")
        if count == 0:
            raise InputError("move.lines must be greater than zero")
        if from_path not in paths or to_path not in paths:
            raise InputError("both move endpoints must be listed under a named boundary")
        if not isinstance(evidence, str) or not evidence.strip():
            raise InputError("each move requires an evidence reference")
        pair = (from_path, to_path)
        if pair in seen_pairs:
            raise InputError(f"duplicate move pair {from_path} -> {to_path}")
        seen_pairs.add(pair)
        paths[from_path]["moved"] += count
        paths[from_path]["moved_out"] += count
        paths[to_path]["moved"] += count
        paths[to_path]["moved_in"] += count
        source_boundary = paths[from_path]["boundary"]
        target_boundary = paths[to_path]["boundary"]
        boundaries[source_boundary]["moved"] += count
        if target_boundary != source_boundary:
            boundaries[target_boundary]["moved"] += count
        project_moved += count
        movement_rows.append({"from_path": from_path, "from_boundary": source_boundary,
                              "to_path": to_path, "to_boundary": target_boundary,
                              "lines": count, "evidence": evidence,
                              "classification": move.get("classification", "caller_asserted")})

    for boundary in boundaries.values():
        boundary["net_reduction"] = boundary["deleted"] - boundary["added"]
    return {
        "status": evidence_kind,
        "evidence_note": evidence_note,
        "semantics": {
            "added_deleted": "Counts exclude lines explicitly classified as moved.",
            "moved_project": "Each move record counts once at project level.",
            "moved_path": "A path counts moved lines entering plus leaving it; moved_in and moved_out show direction.",
            "moved_boundary": "A boundary counts each move once if either endpoint is inside it; cross-boundary moves appear in both affected boundaries.",
            "net_reduction": "deleted minus added; moved lines are excluded and never count as reduction.",
            "move_evidence": "Pairing is caller-asserted; evidence references are retained but not independently checked."
        },
        "before_revision": before,
        "after_revision": after,
        "boundaries": list(boundaries.values()),
        "project_totals": {
            "added": sum(row["added"] for row in boundaries.values()),
            "deleted": sum(row["deleted"] for row in boundaries.values()),
            "moved": project_moved,
            "net_reduction": sum(row["deleted"] - row["added"] for row in boundaries.values())
        },
        "moves": movement_rows
    }


def _git(repo: Path, *args: str) -> bytes:
    try:
        result = subprocess.run(["git", "-C", str(repo), *args], check=True,
                                stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    except (OSError, subprocess.CalledProcessError) as exc:
        detail = getattr(exc, "stderr", b"")
        if isinstance(detail, bytes):
            detail = detail.decode("utf-8", "replace").strip()
        raise InputError(f"git command failed: {detail or exc}") from exc
    return result.stdout


def _resolve_revision(repo: Path, revision: str) -> str:
    if not revision or revision.startswith("-"):
        raise InputError("Git revisions must be nonempty revision expressions")
    resolved = _git(repo, "rev-parse", "--verify", "--end-of-options", f"{revision}^{{commit}}").decode().strip()
    if not re.fullmatch(r"[0-9a-f]{40,64}", resolved):
        raise InputError("Git did not resolve a full commit object ID")
    return resolved


def git_changes(repo: Path, before: str, after: str, path_config: dict[str, Any]) -> dict[str, Any]:
    """Measure a declared exact path set from two resolved Git commits.

    Git's rename detector establishes path correspondence. Within a detected
    rename, identical text lines (multiset counted) are movement; remaining
    lines are additions/deletions. This is deterministic line accounting, not
    semantic code-movement detection.
    """
    repo = repo.resolve()
    if _git(repo, "rev-parse", "--show-toplevel").decode().strip() != str(repo):
        raise InputError("--git-repo must name the Git worktree root")
    before_id = _resolve_revision(repo, before)
    after_id = _resolve_revision(repo, after)
    if before_id == after_id:
        raise InputError("before and after must resolve to distinct commits")
    if path_config.get("schema") != "vrooli.sw23.git-path-set/1":
        raise InputError("Git path config schema must be vrooli.sw23.git-path-set/1")
    boundaries = path_config.get("boundaries")
    if not isinstance(boundaries, list) or not boundaries:
        raise InputError("Git path config requires named boundaries")
    declared: dict[str, str] = {}
    boundary_names: set[str] = set()
    for boundary in boundaries:
        if not isinstance(boundary, dict) or not isinstance(boundary.get("name"), str) or not boundary["name"].strip():
            raise InputError("each Git boundary requires a name")
        if boundary["name"] in boundary_names:
            raise InputError("Git boundary names must be unique")
        boundary_names.add(boundary["name"])
        paths = boundary.get("paths")
        if not isinstance(paths, list) or not paths:
            raise InputError(f"Git boundary {boundary['name']} requires paths")
        for path in paths:
            path = safe_path(path)
            if path in declared:
                raise InputError(f"Git path {path} appears in multiple boundaries")
            declared[path] = boundary["name"]

    raw = _git(repo, "diff", "--no-ext-diff", "--no-textconv", "--find-renames", "--numstat", "-z", before_id, after_id)
    # NUL records use an empty third field for renames, followed by old/new path fields.
    fields = raw.split(b"\0")
    if fields and fields[-1] == b"":
        fields.pop()
    changes: list[tuple[str, str | None, int, int]] = []
    i = 0
    while i < len(fields):
        record = fields[i]
        i += 1
        try:
            added_b, deleted_b, path_b = record.split(b"\t", 2)
            if added_b == b"-" or deleted_b == b"-":
                raise InputError("binary diffs are not supported by Git scorecard mode")
            added, deleted = int(added_b), int(deleted_b)
            path = path_b.decode("utf-8")
        except (ValueError, UnicodeDecodeError) as exc:
            if isinstance(exc, InputError):
                raise
            raise InputError("Git diff returned malformed or non-UTF-8 path data") from exc
        old_path = None
        if path == "":
            if i + 1 >= len(fields):
                raise InputError("Git returned an incomplete rename record")
            old_path, path = fields[i].decode("utf-8"), fields[i + 1].decode("utf-8")
            i += 2
        changes.append((path, old_path, added, deleted))

    used: set[str] = set()
    boundary_data = {b["name"]: {"name": b["name"], "paths": []} for b in boundaries}
    moves = []
    for path, old_path, added, deleted in changes:
        paths = [path] + ([old_path] if old_path else [])
        for item in paths:
            safe_path(item)
            if item not in declared:
                raise InputError(f"Git diff path is outside declared path set: {item}")
            used.add(item)
        if old_path:
            old_bytes = _git(repo, "show", f"{before_id}:{old_path}")
            new_bytes = _git(repo, "show", f"{after_id}:{path}")
            if b"\0" in old_bytes or b"\0" in new_bytes:
                raise InputError("binary rename is not supported by Git scorecard mode")
            try:
                old_lines, new_lines = old_bytes.decode("utf-8").splitlines(), new_bytes.decode("utf-8").splitlines()
            except UnicodeDecodeError as exc:
                raise InputError("non-UTF-8 rename is not supported by Git scorecard mode") from exc
            from collections import Counter
            shared = sum((Counter(old_lines) & Counter(new_lines)).values())
            if shared:
                moves.append({"from_path": old_path, "to_path": path, "lines": shared,
                              "evidence": f"git-rename:{before_id}..{after_id}", "classification": "git_rename_overlap"})
        boundary_data[declared[path]]["paths"].append({"path": path, "added": added, "deleted": deleted})
        if old_path:
            boundary_data[declared[old_path]]["paths"].append({"path": old_path, "added": 0, "deleted": 0})
    # Declared paths are the complete scope: every diff path must be in it; unchanged declared paths are retained as zero rows.
    for path, name in declared.items():
        if path not in used:
            boundary_data[name]["paths"].append({"path": path, "added": 0, "deleted": 0})
    data = {"schema": CHANGES_SCHEMA, "evidence_kind": "measured",
            "evidence_note": "Derived from exact resolved Git commits, declared path set, and Git rename detection.",
            "before_revision": before_id, "after_revision": after_id,
            "boundaries": list(boundary_data.values()), "moves": moves}
    result = account_changes(data)
    result["revision_source"] = "git"
    result["rename_detection"] = "git --find-renames; moved lines are identical-line multiset overlap in recognized renames"
    result["semantics"]["move_evidence"] = "Move pairs are Git-recognized renames; moved count is shared identical-line multiset overlap."
    result["path_set"] = [{"path": p, "boundary": name} for p, name in declared.items()]
    return result


def make_report(baseline: dict[str, Any], current: dict[str, Any] | None,
                changes: dict[str, Any] | None) -> dict[str, Any]:
    baseline_rows = validate_baseline(baseline)
    current_observed_at = None
    observed: dict[str, dict[str, Any]] = {}
    if current is not None:
        current_observed_at, observed = validate_observations(current, {row["id"] for row in baseline_rows})
    rows = []
    for row in baseline_rows:
        sample = observed.get(row["id"])
        rows.append({
            **row,
            "baseline": {"date": baseline["baseline_date"], "value": row["historical_value"],
                         "status": "historical", "source": baseline["source"]},
            "current": ({"status": "measured", **sample} if sample else
                        {"status": "unknown", "value": None, "as_of": None, "source": None,
                         "reason": "no caller-supplied current observation"})
        })
    line_accounting = (changes if changes is not None and changes.get("revision_source") == "git"
                       else account_changes(changes)) if changes is not None else {
        "status": "unknown", "reason": "no caller-supplied change accounting"
    }
    current_status = ("unknown" if current is None or not observed else
                      "measured" if len(observed) == len(baseline_rows) else "partial")
    return {
        "schema": OUTPUT_SCHEMA,
        "status": "measured" if current_status == "measured" and line_accounting["status"] == "measured" else "partial",
        "baseline_status": "reproduced",
        "current_status": current_status,
        "baseline": {"id": baseline["baseline_id"], "version": baseline["version"],
                     "date": baseline["baseline_date"], "observed_as": baseline["observed_as"],
                     "source": baseline["source"]},
        "current_observed_at": current_observed_at,
        "rows": rows,
        "line_accounting": line_accounting,
        "limitations": [
            "Historical baseline text reproduces the mission's 2026-11-09 scorecard; it is not a current reading.",
            "Current row values are unknown until caller-supplied observations include value, as_of, and source.",
            "Line counts and move pairings are caller supplied; this command does not inspect source revisions or diffs.",
            "No readiness or success verdict is computed."
        ]
    }


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--baseline", type=Path, default=DEFAULT_BASELINE,
                        help="versioned baseline JSON (default: SW23 2026-11-09)")
    parser.add_argument("--observations", type=Path,
                        help=f"optional current readings JSON using {CURRENT_SCHEMA}")
    parser.add_argument("--changes", type=Path,
                        help=f"optional line accounting JSON using {CHANGES_SCHEMA}")
    parser.add_argument("--git-diff", nargs=2, metavar=("BEFORE", "AFTER"),
                        help="derive line accounting between two Git commits")
    parser.add_argument("--git-repo", type=Path, default=Path.cwd(),
                        help="Git worktree root for --git-diff (default: current directory)")
    parser.add_argument("--git-paths", type=Path,
                        help="JSON path set for --git-diff: schema vrooli.sw23.git-path-set/1")
    parser.add_argument("--out", type=Path, help="write the report JSON here instead of stdout")
    args = parser.parse_args(argv)
    try:
        if args.git_diff and args.changes:
            raise InputError("--git-diff and --changes are mutually exclusive")
        if args.git_diff and not args.git_paths:
            raise InputError("--git-diff requires --git-paths")
        if args.git_paths and not args.git_diff:
            raise InputError("--git-paths requires --git-diff")
        baseline = read_json(args.baseline, "baseline")
        current = read_json(args.observations, "observations") if args.observations else None
        changes = read_json(args.changes, "changes") if args.changes else None
        if args.git_diff:
            changes = git_changes(args.git_repo, args.git_diff[0], args.git_diff[1],
                                  read_json(args.git_paths, "Git path set"))
        report = make_report(baseline, current, changes)
        if args.git_diff:
            report["limitations"] = [
                item for item in report["limitations"]
                if "Line counts and move pairings" not in item
            ] + ["Git line accounting is exact to the resolved commits and declared paths; rename movement counts identical-line overlap, not semantic relocation."]
        rendered = json.dumps(report, ensure_ascii=False, indent=2, allow_nan=False) + "\n"
        if args.out:
            args.out.parent.mkdir(parents=True, exist_ok=True)
            args.out.write_text(rendered, encoding="utf-8")
        else:
            sys.stdout.write(rendered)
        return 0
    except InputError as exc:
        print(f"scorecard: {exc}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    raise SystemExit(main())
