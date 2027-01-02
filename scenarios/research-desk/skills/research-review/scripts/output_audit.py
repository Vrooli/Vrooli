#!/usr/bin/env python3
"""Read-only audit of deliverable ownership and research-output maturation.

  output_audit.py [--runtime-home DIR] [--json]

Checks the deliverables the portfolio already knows about against the placement standard
(references/output-placement.md): product/media outputs should mature into the owning
scenario's declared storage and register their exact version in that owner's `.deliverables`;
research topics keep evidence, provenance and pointers, not the only retained copy of a
scenario-owned output. It also reports deliverable-record integrity issues and review-loop
gaps. Read-only; standard library; run with python3 -I.
"""
from __future__ import annotations

import argparse
import collections
import importlib.util
import json
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
RUNTIME_DEFAULT = Path.home() / ".vrooli"
REPO = next((p for p in (HERE.parents[5], Path.home() / "Vrooli") if (p / "tools/deliverable-records/deliverable_records.py").is_file()), None)
TOOL = REPO / "tools/deliverable-records/deliverable_records.py" if REPO else None

# Provisional ownership map for operator-facing product/media kinds. It names the scenario
# that already owns, or is meant to own, the durable bytes and review surface for that kind.
MANAGED_KINDS = {
    "book": "book-studio", "workbook": "book-studio", "book-page": "book-studio",
    "cover": "book-studio", "cover-set": "book-studio",
    "video": "video-studio", "film": "video-studio", "animatic": "video-studio", "walkthrough": "video-studio",
    "copy": "prose-studio",
    "image": "asset-studio", "illustration": "asset-studio", "postcard": "asset-studio",
}
PIPELINE_SCENARIOS = ("book-studio", "video-studio", "prose-studio", "audio-tools", "asset-studio")


def load_tool(path: Path):
    spec = importlib.util.spec_from_file_location("output_audit_deliverable_records", path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def owner_category(owner: str, runtime_home: Path) -> tuple[str, str | None]:
    """(category, owner_id): scenario storage, research topic, review, steward, portfolio or other."""
    root = Path(owner)
    try:
        rel = root.resolve().relative_to(runtime_home.resolve())
    except (OSError, ValueError):
        return "other", None
    parts = rel.parts
    if len(parts) >= 3 and parts[:2] == ("data", "vrooli"):
        return "scenario", parts[2]
    if len(parts) >= 2 and parts[:2] == ("research", "topics"):
        return "research-topic", parts[2]
    if len(parts) >= 1 and parts[0] == "research":
        return "research-other", None
    if "delegations" in parts:
        return "steward-delegation", None
    if len(parts) >= 1 and parts[0] == "portfolio":
        return "portfolio", None
    return "other", None


def scenario_deliverable_scenarios(runtime_home: Path) -> dict[str, list[str]]:
    """Scenarios under data/vrooli that hold a .deliverables directory, with its relative paths."""
    out: dict[str, list[str]] = {}
    base = runtime_home / "data" / "vrooli"
    if not base.is_dir():
        return out
    for scenario in sorted(p for p in base.iterdir() if p.is_dir()):
        found = []
        for path in sorted(scenario.rglob(".deliverables")):
            if path.is_dir() and ".deliverables" not in path.relative_to(scenario).parts[:-1]:
                found.append(str(path.relative_to(scenario)))
        if found:
            out[scenario.name] = found
    return out


def summarize(entries: list[dict], issues: list[dict], runtime_home: Path) -> dict:
    counts = collections.Counter()
    owner_kind = collections.defaultdict(collections.Counter)
    candidates = collections.defaultdict(collections.Counter)
    pipeline = collections.defaultdict(collections.Counter)
    awaiting_review = []
    awaiting_disposition = []
    for entry in entries:
        manifest = entry.get("manifest") or {}
        kind = manifest.get("kind") or "unknown"
        category, owner_id = owner_category(entry.get("owner") or "", runtime_home)
        counts[category] += 1
        owner_kind[kind][category] += 1
        expected = MANAGED_KINDS.get(kind)
        if expected:
            pipeline[expected][category] += 1
            if category != "scenario":
                candidates[expected][f"{category}:{kind}"] += 1
        if manifest.get("review_requested") and not entry.get("verdicts"):
            awaiting_review.append({"owner": entry.get("owner"), "deliverable_id": manifest.get("deliverable_id"),
                                    "version": manifest.get("version"), "kind": kind})
        if entry.get("verdicts") and not entry.get("dispositions"):
            awaiting_disposition.append({"owner": entry.get("owner"), "deliverable_id": manifest.get("deliverable_id"),
                                         "version": manifest.get("version"), "kind": kind})
    issue_codes = collections.Counter(issue.get("code") or "unknown" for issue in issues)
    return {
        "runtime_home": str(runtime_home),
        "entries": len(entries),
        "withdrawn": 0,
        "issues": len(issues),
        "issue_codes": dict(issue_codes.most_common()),
        "entries_by_owner_category": dict(counts.most_common()),
        "managed_kinds_by_owner": {kind: dict(by) for kind, by in sorted(owner_kind.items()) if kind in MANAGED_KINDS},
        "managed_pipeline_by_expected_scenario": {s: dict(pipeline[s]) for s in sorted(pipeline)},
        "migration_candidates": {s: dict(c) for s, c in sorted(candidates.items()) if c},
        "scenario_deliverable_dirs": scenario_deliverable_scenarios(runtime_home),
        "pipeline_scenarios": list(PIPELINE_SCENARIOS),
        "awaiting_review_count": len(awaiting_review),
        "awaiting_review_sample": awaiting_review[:10],
        "awaiting_disposition_count": len(awaiting_disposition),
        "awaiting_disposition_sample": awaiting_disposition[:10],
    }


def run(runtime_home: Path) -> dict:
    if TOOL is None or not TOOL.is_file():
        raise SystemExit("deliverable_records.py not found")
    records = load_tool(TOOL)
    scanned = records.scan_portfolio(runtime_home)
    result = summarize(scanned["entries"], scanned["issues"], runtime_home)
    result["withdrawn"] = len(scanned.get("withdrawn") or [])
    return result


def show(result: dict) -> None:
    print(f"Deliverable ownership audit — {result['entries']} active records "
          f"({result['withdrawn']} withdrawn), {result['issues']} integrity issues")
    print("Owners:", ", ".join(f"{k} {v}" for k, v in result["entries_by_owner_category"].items()) or "none")
    print("Scenario .deliverables dirs:", ", ".join(f"{k} ({', '.join(v)})" for k, v in result["scenario_deliverable_dirs"].items()) or "none")
    for scenario, counts in result["managed_pipeline_by_expected_scenario"].items():
        print(f"  {scenario:14s} " + ", ".join(f"{k} {v}" for k, v in counts.items()))
    if result["migration_candidates"]:
        print("\nManaged-kind records still outside scenario storage (migration candidates):")
        for scenario, counts in result["migration_candidates"].items():
            print(f"  {scenario}: " + ", ".join(f"{k} {v}" for k, v in counts.items()))
    missing = [s for s in result["pipeline_scenarios"] if s not in result["scenario_deliverable_dirs"]]
    if missing:
        print("\nExpected scenario pipeline missing a .deliverables owner store:", ", ".join(missing))
    if result["awaiting_review_count"] or result["awaiting_disposition_count"]:
        print(f"\nReview loop: {result['awaiting_review_count']} review_requested without verdict; "
              f"{result['awaiting_disposition_count']} verdicts without owner disposition")
    if result["issue_codes"]:
        print("\nIntegrity issues:", ", ".join(f"{k} {v}" for k, v in result["issue_codes"].items()))
    print("\nRead-only audit. See references/output-placement.md for the placement and maturation decision tree.")


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--runtime-home", type=Path, default=RUNTIME_DEFAULT)
    parser.add_argument("--json", action="store_true")
    args = parser.parse_args(argv)
    result = run(args.runtime_home.expanduser())
    if args.json:
        print(json.dumps(result, indent=2, ensure_ascii=False))
    else:
        show(result)
    return 0


if __name__ == "__main__":
    sys.exit(main())
