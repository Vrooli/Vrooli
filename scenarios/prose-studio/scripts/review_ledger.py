#!/usr/bin/env python3
"""Prose Studio's review ledger: the shared review reader bound to Prose Studio's copy owner.

Every judgement about a draft lives once in ``tools/deliverable-records`` and is scored once by
``tools/assessment``; this is the thin view Prose Studio's review workflow and any agent reads. The
reading, recording and flagging all come from the shared reader
([`tools/review/review.py`](../../../../tools/review/review.py)); this file only binds it to the
`copy` kind under Prose Studio's `outreach` storage entry and keeps the `copy`/`copy_path` field
names the studio UI expects.

It never invents a judgement, approves a send or edits a draft.

Usage:
  python3 scripts/review_ledger.py list [--json] [--owner DIR]
  python3 scripts/review_ledger.py show <deliverable_id> [--json] [--owner DIR]
  python3 scripts/review_ledger.py verdict --record <verdict.json> [--owner DIR]
  python3 scripts/review_ledger.py flag --from <id> --aspect <a> --to <id> [--owner DIR]
  python3 scripts/review_ledger.py aspects [--json]
"""
from __future__ import annotations

import argparse
import json
from pathlib import Path
import sys

REPO_ROOT = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(REPO_ROOT / "tools" / "review"))
import review_reader as shared  # type: ignore

STUDIO = "prose-studio"
ENTRY = "outreach"
KINDS = ["copy"]


def _imports():
    """The shared record and assessment modules (kept for callers that read them directly)."""
    return shared._imports()


def default_owner(runtime_home: Path | None = None) -> Path:
    return shared.owner_for(STUDIO, ENTRY, runtime_home)


def _as_copy(item: dict) -> dict:
    """The shared item with the studio's `copy`/`copy_path` field names."""
    item = dict(item)
    item["copy"] = item.pop("artifact", "")
    item["copy_path"] = item.pop("artifact_path", "")
    return item


def build(owner: Path) -> dict:
    payload = shared.build(owner, kinds=KINDS, trust_owner=STUDIO)
    payload["owner"] = payload.pop("scope")
    return payload


def show(owner: Path, deliverable_id: str) -> dict:
    return _as_copy(shared.show(owner, deliverable_id))


def record_verdict(owner: Path, verdict: dict) -> dict:
    return shared.record_verdict(owner, verdict)


def propagate(owner: Path, source_id: str, aspect: str, targets: list[str], *, by: str = STUDIO,
              severity: str = "medium", ref: str | None = None, note: str = "", at: str | None = None) -> list[dict]:
    return shared.propagate(owner, source_id, aspect, targets, by=by, severity=severity, ref=ref, note=note, at=at)


def aspects() -> list[dict[str, str]]:
    return shared.aspects("copy")


def owners() -> list[dict[str, str]]:
    return shared.owners()


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--owner", type=Path, default=None)
    parser.add_argument("--runtime-home", type=Path, default=None)
    commands = parser.add_subparsers(dest="command", required=True)
    list_parser = commands.add_parser("list")
    list_parser.add_argument("--json", action="store_true")
    show_parser = commands.add_parser("show")
    show_parser.add_argument("deliverable_id")
    show_parser.add_argument("--json", action="store_true")
    verdict_parser = commands.add_parser("verdict")
    verdict_parser.add_argument("--record", required=True, help="a verdict JSON file, or - to read it from stdin")
    flag_parser = commands.add_parser("flag", help="flag related drafts from a source finding (opens work on them)")
    flag_parser.add_argument("--from", dest="source", required=True, help="the source deliverable id")
    flag_parser.add_argument("--aspect", required=True, help="the aspect the finding is about")
    flag_parser.add_argument("--to", action="append", dest="targets", required=True, help="a related deliverable id (repeatable)")
    flag_parser.add_argument("--severity", default="medium", choices=["low", "medium", "high"])
    flag_parser.add_argument("--by", default=STUDIO)
    flag_parser.add_argument("--ref", help="the source verdict ref being propagated")
    flag_parser.add_argument("--note", default="")
    aspects_parser = commands.add_parser("aspects")
    aspects_parser.add_argument("--json", action="store_true")
    owners_parser = commands.add_parser("owners", help="the declared improvable owners a process finding may name")
    owners_parser.add_argument("--json", action="store_true")
    args = parser.parse_args(argv)

    owner = args.owner or default_owner(args.runtime_home)
    try:
        if args.command == "aspects":
            rows = aspects()
            print(json.dumps(rows, indent=2) if args.json else "\n".join(f"{r['id']}: {r['label']}" for r in rows))
            return 0
        if args.command == "owners":
            rows = owners()
            print(json.dumps(rows, indent=2) if args.json else "\n".join(f"{r['id']}: {r['kind']}" for r in rows))
            return 0
        if args.command == "list":
            print(json.dumps(build(owner), indent=2, ensure_ascii=False, sort_keys=True))
            return 0
        if args.command == "show":
            print(json.dumps(show(owner, args.deliverable_id), indent=2, ensure_ascii=False, sort_keys=True))
            return 0
        if args.command == "flag":
            written = propagate(owner, args.source, args.aspect, args.targets,
                                by=args.by, severity=args.severity, ref=args.ref, note=args.note)
            print(json.dumps(written, indent=2, ensure_ascii=False, sort_keys=True))
            return 0
        verdict = json.loads(sys.stdin.read()) if args.record == "-" else json.loads(Path(args.record).read_text(encoding="utf-8"))
        print(json.dumps(record_verdict(owner, verdict), indent=2, ensure_ascii=False, sort_keys=True))
        return 0
    except (OSError, ValueError, KeyError) as error:
        print(f"review ledger error: {error}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    raise SystemExit(main())
