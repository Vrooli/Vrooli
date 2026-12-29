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
import hashlib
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


def show(owner: Path, deliverable_id: str, version: str | None = None) -> dict:
    item = _as_copy(shared.show(owner, deliverable_id, version=version))
    if item["kind"] != "copy":
        raise ValueError("Choose a copy owned by Prose Studio")
    raw = Path(item["copy_path"]).read_bytes()
    if hashlib.sha256(raw).hexdigest() != item["sha256"]:
        raise ValueError("The original copy changed. Reopen the verified version.")
    item["copy"] = raw.decode("utf-8")
    # The trusted reviewer identity belongs to the studio ledger, not the copy
    # text or a caller-supplied field. The desk requires this exact identity.
    item["reviewer"] = STUDIO
    # Multiple aspect ratings can be recorded in one sitting. Only an external
    # change to the subject or its flags invalidates that reading.
    subject = [str(owner.resolve()), deliverable_id, item["version"], item["manifest_sha256"],
               item["sha256"], item["flags"], item["dismissals"]]
    item["review_binding"] = hashlib.sha256(json.dumps(subject, sort_keys=True).encode()).hexdigest()
    return item


def record_verdict(owner: Path, verdict: dict) -> dict:
    verdict = dict(verdict)
    item = show(owner, verdict["deliverable_id"], verdict["version"])
    if verdict.pop("review_binding", item["review_binding"]) != item["review_binding"]:
        raise ValueError("The original or its flags changed. Read it again before recording a verdict.")
    return shared.record_verdict(owner, verdict)


def propagate(owner: Path, source_id: str, aspect: str, targets: list[str], *, by: str = STUDIO,
              severity: str = "medium", ref: str | None = None, note: str = "", at: str | None = None,
              source_version: str | None = None, target_versions: dict[str, str] | None = None) -> list[dict]:
    return shared.propagate(owner, source_id, aspect, targets, by=by, severity=severity, ref=ref, note=note, at=at,
                            source_version=source_version, target_versions=target_versions)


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
    show_parser.add_argument("--version")
    show_parser.add_argument("--json", action="store_true")
    verdict_parser = commands.add_parser("verdict")
    verdict_parser.add_argument("--record", required=True, help="a verdict JSON file, or - to read it from stdin")
    flag_parser = commands.add_parser("flag", help="flag related drafts from a source finding (opens work on them)")
    flag_parser.add_argument("--from", dest="source", required=True, help="the source deliverable id")
    flag_parser.add_argument("--source-version")
    flag_parser.add_argument("--target-versions", type=json.loads)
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
            print(json.dumps(show(owner, args.deliverable_id, args.version), indent=2, ensure_ascii=False, sort_keys=True))
            return 0
        if args.command == "flag":
            written = propagate(owner, args.source, args.aspect, args.targets,
                                by=args.by, severity=args.severity, ref=args.ref, note=args.note,
                                source_version=args.source_version, target_versions=args.target_versions)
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
