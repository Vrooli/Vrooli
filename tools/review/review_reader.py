#!/usr/bin/env python3
"""The shared review reader: one queryable view over the deliverable records, for any owner.

Every judgement about a deliverable version (an operator verdict, a critic critique, a mechanical check reading, a
related-work flag) lives once in ``tools/deliverable-records`` and is scored once by ``tools/assessment``. This tool is
the thin, canonical view a studio's review surface and any agent reads: the deliverables an owner holds, each version's
number and who decided it, what is still open on it, and the exact artifact. It records an operator verdict and a
related-work flag through the same shared writers, so the studio, the assessment engine and the research climb cannot
drift.

A studio is an owner plus the kinds it reviews: Prose Studio reviews `copy`, Book Studio `book`/`cover`, and so on. The
studio's own script is a thin wrapper over this one.

It never invents a judgement, approves a send or edits a deliverable.

Usage:
  python3 tools/review/review.py list --owner DIR [--kind copy] [--studio prose-studio] [--json]
  python3 tools/review/review.py show --owner DIR <deliverable_id> [--json]
  python3 tools/review/review.py verdict --owner DIR --record <verdict.json>     # - reads stdin
  python3 tools/review/review.py flag --owner DIR --from <id> --aspect <a> --to <id> [--to ...]
  python3 tools/review/review.py aspects --kind copy
  python3 tools/review/review.py owners
"""
from __future__ import annotations

import argparse
from datetime import datetime, timezone
import json
import os
from pathlib import Path
import sys
from typing import Any

HERE = Path(__file__).resolve().parent
REPO_ROOT = HERE.parents[1]
RECORDS_DIR = REPO_ROOT / "tools" / "deliverable-records"
ASSESS_DIR = REPO_ROOT / "tools" / "assessment"


def _imports():
    for directory in (RECORDS_DIR, ASSESS_DIR):
        if str(directory) not in sys.path:
            sys.path.insert(0, str(directory))
    import deliverable_records  # type: ignore
    import assessment  # type: ignore

    return deliverable_records, assessment


def owner_for(scenario: str, entry: str = "", runtime_home: Path | None = None) -> Path:
    """The scenario storage entry a studio's review reads: `<runtime-home>/data/vrooli/<scenario>[/<entry>]`."""
    home = Path(runtime_home).expanduser() if runtime_home else Path(os.environ.get("VROOLI_RUNTIME_HOME", Path.home() / ".vrooli"))
    path = home / "data" / "vrooli" / scenario
    return path / entry if entry else path


# The studios that review deliverables, one home for the mapping (R7): the scenario storage entry it owns and the kinds
# it reviews. A studio's own script is a thin wrapper over this reader; an agent reads the same rows.
STUDIOS: dict[str, dict[str, Any]] = {
    "prose-studio": {"entry": "outreach", "kinds": ["copy"]},
    "book-studio": {"entry": "editions",
                    "kinds": ["book", "book-page", "cover", "cover-set", "workbook", "illustration"]},
    "video-studio": {"entry": "", "kinds": ["film", "video", "animatic", "walkthrough"]},
    "web-studio": {"entry": "", "kinds": ["landing-page", "prototype", "ux-preview", "walkthrough"]},
}


def _now() -> str:
    return datetime.now(timezone.utc).isoformat(timespec="seconds").replace("+00:00", "Z")


def _number(outcome: dict | None) -> dict[str, Any] | None:
    if not outcome or outcome.get("kind") != "number":
        return None
    return {"n": outcome.get("n"), "basis": outcome.get("basis"), "confident": bool(outcome.get("confident"))}


def _verified(entries, kinds: list[str] | None) -> list:
    entries = [e for e in entries if e["status"] == "verified"]
    return [e for e in entries if kinds is None or e["manifest"]["kind"] in kinds]


def _payload(entries, *, kinds: list[str] | None = None, trust_owner: str | None = None, scope: str | None = None) -> dict[str, Any]:
    """One review item per verified deliverable in `entries`, with its number and open findings."""
    records, assessment = _imports()
    entries = _verified(entries, kinds)
    config = assessment.Config.load()
    trust_report = assessment.trust(entries, config)
    by_key: dict[tuple[str, str], list[dict[str, Any]]] = {}
    for row in assessment.worklist(entries, config, trust_report):
        by_key.setdefault((row.get("deliverable"), row.get("version")), []).append({
            "finding": row.get("finding"), "severity": row.get("severity"),
            "owner": row.get("owner"), "action": row.get("action"), "aspect": row.get("aspect"),
        })
    items = []
    for entry in sorted(entries, key=lambda e: (e["owner"], e["manifest"]["deliverable_id"])):
        manifest = entry["manifest"]
        outcome = assessment.assess_entry(entry, config, trust_report)
        items.append({
            "owner": entry["owner"],
            "deliverable_id": manifest["deliverable_id"],
            "version": manifest["version"],
            "title": manifest.get("title"),
            "kind": manifest.get("kind"),
            "line": manifest.get("line"),
            "at": manifest.get("at"),
            "summary": entry.get("summary") or manifest.get("summary"),
            "review_prompt": manifest.get("review_prompt"),
            "source": (manifest.get("provenance") or {}).get("ref"),
            "artifact_path": entry.get("path"),
            "preview_path": entry.get("preview_path"),
            "parts": manifest.get("parts") or [],
            "number": _number(outcome.get("overall")),
            "aspects": {name: _number(value) for name, value in (outcome.get("aspects") or {}).items()},
            "open": by_key.get((manifest["deliverable_id"], manifest["version"]), []),
            "can_close": bool(outcome.get("can_close")),
        })
    return {
        "scope": scope,
        "generated_at": _now(),
        "count": len(items),
        "items": items,
        "trust": {name: {"trust": row.get("trust"), "trusted": row.get("trusted")}
                  for name, row in (trust_report.get("critics") or {}).items()
                  if trust_owner is None or row.get("owner") == trust_owner},
    }


def build(owners, *, kinds: list[str] | None = None, trust_owner: str | None = None) -> dict[str, Any]:
    """Every deliverable one owner (or a list of owners) holds, with its number and open findings."""
    records, _ = _imports()
    owners = [owners] if isinstance(owners, (str, Path)) else list(owners)
    entries = []
    for owner in owners:
        entries += records.scan([Path(owner).expanduser()])["entries"]
    scope = str(Path(owners[0]).expanduser()) if len(owners) == 1 else f"{len(owners)} owners"
    return _payload(entries, kinds=kinds, trust_owner=trust_owner, scope=scope)


def build_portfolio(runtime_home, *, kinds: list[str] | None = None, trust_owner: str | None = None) -> dict[str, Any]:
    """The operator's whole review queue: every reviewable deliverable across the portfolio, one list.

    With no `kinds`, only the kinds the operator actually reviews (`operator_review`) are listed, so the queue is the
    decisions waiting for him, not the process evidence."""
    records, _ = _imports()
    if kinds is None:
        kinds = [kind for kind, row in records.KINDS.items() if row.get("operator_review") and "use" not in row]
    entries = records.scan_portfolio(runtime_home)["entries"]
    return _payload(entries, kinds=kinds, trust_owner=trust_owner, scope=f"portfolio {runtime_home}")


def show(owner: Path, deliverable_id: str, *, version: str | None = None) -> dict[str, Any]:
    """One deliverable with its exact artifact, parts, flags and recorded judgements."""
    records, _ = _imports()
    owner = Path(owner).expanduser()
    # Join the exact verified version from one scan. A different version
    # (including a missing or modified artifact) can sort ahead of this one.
    entries = _verified(records.scan([owner])["entries"], None)
    entry = next((e for e in entries if e["manifest"]["deliverable_id"] == deliverable_id
                  and (version is None or e["manifest"]["version"] == version)), None)
    if entry is None:
        raise KeyError(deliverable_id)
    item = next(row for row in _payload(entries)["items"]
                if row["deliverable_id"] == deliverable_id and row["version"] == entry["manifest"]["version"])
    artifact_path = Path(entry["path"])
    item = dict(item)
    item["artifact"] = artifact_path.read_text(encoding="utf-8", errors="replace") if artifact_path.is_file() else ""
    item["artifact_path"] = str(artifact_path)
    item["sha256"] = entry["manifest"].get("sha256")
    item["manifest_sha256"] = entry.get("manifest_sha256")
    item["parts"] = entry["manifest"].get("parts") or []
    item["flags"] = entry.get("flags") or []
    item["dismissals"] = entry.get("dismissals") or []
    item["verdicts"] = entry.get("verdicts") or []
    item["critiques"] = entry.get("critiques") or []
    item["dispositions"] = entry.get("dispositions") or []
    return item


def record_verdict(owner: Path, verdict: dict[str, Any]) -> dict[str, Any]:
    """Record a verified operator verdict through the one shared writer."""
    records, _ = _imports()
    return records.record_verdict(Path(owner).expanduser(), verdict)


def propagate(owner: Path, source_id: str, aspect: str, targets: list[str], *, by: str = "review",
              severity: str = "medium", ref: str | None = None, note: str = "", at: str | None = None,
              source_version: str | None = None, target_versions: dict[str, str] | None = None) -> list[dict[str, Any]]:
    """Flag related deliverables: a finding on one version also concerns the named versions' aspect.

    A flag opens work on each target until it is independently assessed for that aspect or dismissed. It carries no
    score, so it never changes a target's number. The caller decides what is related; this records the judgement."""
    records, _ = _imports()
    owner = Path(owner).expanduser()
    source = show(owner, source_id, version=source_version)
    stamp = at or _now()
    written = []
    if target_versions is not None and set(targets) != set(target_versions):
        raise ValueError("A version is required for each related draft")
    selected = [(target, show(owner, target, version=(target_versions or {}).get(target))) for target in targets]
    for target, target_item in selected:
        written.append(records.record_flag(owner, {
            "deliverable_id": target, "version": target_item["version"], "aspect": aspect,
            "from": {"deliverable_id": source_id, "version": source["version"], "ref": ref or f"propagate:{aspect}"},
            "severity": severity, "by": by, "at": stamp, **({"note": note} if note else {})}))
    return written


def aspects(kind: str) -> list[dict[str, str]]:
    """The aspects a verdict on this kind may rate, from the shared declared vocabulary, with a plain label."""
    _, assessment = _imports()
    config = assessment.Config.load()
    return [{"id": aspect, "label": aspect.replace("-", " ").title()} for aspect in config.aspects_for(kind)]


def owners() -> list[dict[str, str]]:
    """The declared improvable owners a process-level finding may name, from the one registry.

    A verdict names one of these as `owner` when the finding is about a skill, tool, template or process rather than the
    deliverable itself ("prose in general is weak"), so the fix routes to the owner's own home instead of the draft."""
    registry = json.loads((ASSESS_DIR / "owners.json").read_text(encoding="utf-8"))
    return [{"id": key, "kind": row.get("kind", ""), "path": row.get("path", ""),
             "description": row.get("description", "")} for key, row in sorted(registry["owners"].items())]


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--owner", type=Path, help="the owner directory to review")
    parser.add_argument("--studio", help="a scenario whose storage entry is the owner, e.g. prose-studio")
    parser.add_argument("--entry", default="", help="a storage entry below the scenario, e.g. outreach")
    parser.add_argument("--runtime-home", type=Path, default=None)
    commands = parser.add_subparsers(dest="command", required=True)
    list_parser = commands.add_parser("list")
    list_parser.add_argument("--kind", action="append", help="only this kind (repeatable)")
    list_parser.add_argument("--portfolio", action="store_true", help="every owner in the runtime home, one review queue")
    list_parser.add_argument("--json", action="store_true")
    show_parser = commands.add_parser("show")
    show_parser.add_argument("deliverable_id")
    show_parser.add_argument("--json", action="store_true")
    verdict_parser = commands.add_parser("verdict")
    verdict_parser.add_argument("--record", required=True, help="a verdict JSON file, or - to read it from stdin")
    flag_parser = commands.add_parser("flag", help="flag related deliverables from a source finding")
    flag_parser.add_argument("--from", dest="source", required=True)
    flag_parser.add_argument("--aspect", required=True)
    flag_parser.add_argument("--to", action="append", dest="targets", required=True)
    flag_parser.add_argument("--severity", default="medium", choices=["low", "medium", "high"])
    flag_parser.add_argument("--by", default="review")
    flag_parser.add_argument("--ref")
    flag_parser.add_argument("--note", default="")
    aspects_parser = commands.add_parser("aspects")
    aspects_parser.add_argument("--kind", default="copy")
    aspects_parser.add_argument("--json", action="store_true")
    owners_parser = commands.add_parser("owners", help="the declared improvable owners a process finding may name")
    owners_parser.add_argument("--json", action="store_true")
    args = parser.parse_args(argv)

    portfolio = bool(getattr(args, "portfolio", False))
    if args.command == "owners":
        rows = owners()
        print(json.dumps(rows, indent=2) if args.json else "\n".join(f"{r['id']}: {r['kind']}" for r in rows))
        return 0
    if args.owner is None and args.studio is None and not portfolio:
        parser.error("pass --owner, --studio or --portfolio")
    studio = STUDIOS.get(args.studio) if args.studio else None
    entry = args.entry or (studio["entry"] if studio else "")
    kinds = args.kind or (studio["kinds"] if studio else None)
    owner = args.owner or (owner_for(args.studio, entry, args.runtime_home) if args.studio else None)
    try:
        if args.command == "aspects":
            rows = aspects(args.kind)
            print(json.dumps(rows, indent=2) if args.json else "\n".join(f"{r['id']}: {r['label']}" for r in rows))
            return 0
        if args.command == "list":
            if args.portfolio:
                payload = build_portfolio(args.runtime_home or Path(os.environ.get("VROOLI_RUNTIME_HOME", Path.home() / ".vrooli")), kinds=kinds)
            else:
                payload = build(owner, kinds=kinds)
            print(json.dumps(payload, indent=2, ensure_ascii=False, sort_keys=True))
            return 0
        if args.command == "show":
            print(json.dumps(show(owner, args.deliverable_id), indent=2, ensure_ascii=False, sort_keys=True))
            return 0
        if args.command == "flag":
            print(json.dumps(propagate(owner, args.source, args.aspect, args.targets, by=args.by,
                                       severity=args.severity, ref=args.ref, note=args.note),
                             indent=2, ensure_ascii=False, sort_keys=True))
            return 0
        verdict = json.loads(sys.stdin.read()) if args.record == "-" else json.loads(Path(args.record).read_text(encoding="utf-8"))
        print(json.dumps(record_verdict(owner, verdict), indent=2, ensure_ascii=False, sort_keys=True))
        return 0
    except (OSError, ValueError, KeyError) as error:
        print(f"review error: {error}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    raise SystemExit(main())
