#!/usr/bin/env python3
"""Register the prose Vrooli has already written as managed copy deliverables.

Content Desk declares outreach messages and posts; Prose Studio owns the prose.
This bridge reads Content Desk's *published* drafts — the exact approval packets
under ``outreach/prepared/`` and the claim-annotated posts under
``outreach/proof/proposed-posts/`` — retains the exact reader-facing copy under
Prose Studio's own scenario storage, and registers each draft as a ``copy``
deliverable through the shared ``tools/deliverable-records`` writer.

The bridge never rewrites Content Desk's source, never approves, publishes or
sends anything, and never touches the operator's private data. It only turns
"waiting for review" into an entity the ledger, the assessment engine and every
studio can query. Re-running is idempotent: the same draft registers the same
version, and a changed draft is a new version under its own id.

Usage:
  python3 scripts/copy_deliverables.py sync [--at YYYY-MM-DD] [--runtime-home ~/.vrooli] [--json]
  python3 scripts/copy_deliverables.py show outreach-aq-001 [--runtime-home ~/.vrooli]
  python3 scripts/copy_deliverables.py list
"""
from __future__ import annotations

import argparse
from datetime import datetime, timezone
import json
from pathlib import Path
import re
import sys
from typing import Any

REPO_ROOT = Path(__file__).resolve().parents[3]
CONTENT_DESK = REPO_ROOT / "scenarios" / "content-desk" / "outreach"
DELIVERABLE_TOOL = REPO_ROOT / "tools" / "deliverable-records"

# A reader-facing first message lives in a fenced ```text block; the subject on
# the line above it. Both are stable in every packet the packet generator writes.
SUBJECT = re.compile(r"^\*\*Subject:\*\*\s*(.+?)\s*$", re.MULTILINE)
TO = re.compile(r"^\*\*To:\*\*\s*(.+?)\s*$", re.MULTILINE)
LINE = re.compile(r"\*\*Line:\*\*\s*([A-Za-z0-9]+)")
FENCED = re.compile(r"```text\n(.*?)\n```", re.DOTALL)
CAMPAIGN = re.compile(r"^\*\*Campaign:\*\*\s*`([^`]+)`", re.MULTILINE)


def _slug(value: str) -> str:
    return re.sub(r"[^a-z0-9]+", "-", value.lower()).strip("-")


def _today() -> str:
    return datetime.now(timezone.utc).date().isoformat()


def _tool():
    if str(DELIVERABLE_TOOL) not in sys.path:
        sys.path.insert(0, str(DELIVERABLE_TOOL))
    import deliverable_records  # type: ignore

    return deliverable_records


def _owner(runtime_home: Path) -> Path:
    """Prose Studio's scenario-owned storage entry for reviewable copy."""
    return Path(runtime_home).expanduser() / "data" / "vrooli" / "prose-studio" / "outreach"


# --------------------------------------------------------------------------- #
# Reading Content Desk's published drafts.
# --------------------------------------------------------------------------- #

def _packet_files(root: Path = CONTENT_DESK) -> list[Path]:
    if not root.is_dir():
        return []
    return sorted(root.glob("prepared/*/*/packet.md"))


def _source_ref(path: Path) -> str:
    try:
        return str(path.relative_to(REPO_ROOT))
    except ValueError:
        return str(path)


def _read_packet(path: Path) -> dict[str, Any]:
    text = path.read_text(encoding="utf-8")
    body_match = FENCED.search(text)
    if not body_match:
        raise ValueError(f"packet has no exact-message block: {path}")
    body = body_match.group(1).strip("\n")
    lead = path.parent.name
    campaign = CAMPAIGN.search(text)
    subject = SUBJECT.search(text)
    line = LINE.search(text)
    to = TO.search(text)
    return {
        "id": f"outreach-{_slug(lead)}",
        "title": f"Outreach first message · {lead}",
        "line": line.group(1) if line else None,
        "at": None,
        "kind": "copy",
        "copy": body + "\n",
        "subject": subject.group(1) if subject else "",
        "recipient": to.group(1) if to else "",
        "packet": path,
        "source_ref": _source_ref(path),
        "campaign": campaign.group(1) if campaign else path.parent.parent.name,
        "review_prompt": "Would you send this exact message to this recipient?",
    }


def _post_records() -> list[dict[str, Any]]:
    catalog = CONTENT_DESK / "proof" / "proposed-posts" / "posts.json"
    if not catalog.is_file():
        return []
    data = json.loads(catalog.read_text(encoding="utf-8"))
    rows = []
    for post in data.get("posts") or []:
        path = (REPO_ROOT / str(post["path"])).resolve()
        if not path.is_file():
            continue
        rows.append({
            "id": str(post["id"]),
            "title": f"Post · {post.get('title') or post['id']}",
            "line": post.get("line"),
            "at": data.get("updated"),
            "kind": "copy",
            "copy": path.read_text(encoding="utf-8"),
            "subject": str(post.get("title") or ""),
            "recipient": "",
            "packet": None,
            "source_ref": str(post["path"]),
            "campaign": "proposed-posts",
            "channel": post.get("channel"),
            "review_prompt": "Is this draft good enough to publish, once its claims are verified?",
        })
    return rows


def _summary(record: dict[str, Any]) -> str:
    if record["packet"] is not None:
        where = f" to {record['recipient']}" if record["recipient"] else ""
        return (f"First-touch outreach message{where}. Drafted by Content Desk; awaiting the "
                "operator's review, then the channel owner's approval to send.")
    channel = record.get("channel")
    where = f" for {channel}" if channel else ""
    return (f"Claim-annotated article draft{where}. Drafted by Content Desk; awaiting the "
            "operator's review, then claim verification before publication.")


def _manifest(record: dict[str, Any], *, at: str | None = None) -> dict[str, Any]:
    row: dict[str, Any] = {
        "deliverable_id": record["id"],
        "version": "v1",
        "title": record["title"][:200],
        "kind": record["kind"],
        "at": at or record["at"] or _today(),
        "path": f"{record['id']}/v1/copy.md",
        "summary": _summary(record),
        "review_requested": True,
        "review_prompt": record["review_prompt"],
        "provenance": {"source": "content-desk-outreach", "ref": record["source_ref"]},
    }
    if record["line"]:
        row["line"] = record["line"]
    return row


# --------------------------------------------------------------------------- #
# Retaining the copy and registering it.
# --------------------------------------------------------------------------- #

def _retain(owner: Path, record: dict[str, Any]) -> None:
    directory = owner / record["id"] / "v1"
    directory.mkdir(parents=True, exist_ok=True)
    (directory / "copy.md").write_text(record["copy"], encoding="utf-8")
    if record["packet"] is not None:
        (directory / "packet.md").write_text(record["packet"].read_text(encoding="utf-8"), encoding="utf-8")


def register_record(owner: Path, record: dict[str, Any], *, runtime_home: Path | None, at: str | None = None) -> dict[str, Any]:
    manifest = _manifest(record, at=at)
    _retain(owner, record)
    tool = _tool()
    reason = None
    try:
        written = tool.register(owner, manifest, runtime_home=runtime_home)
    except Exception as error:  # owner-only validation when the host layout differs
        reason = str(error)
        written = tool.register(owner, manifest)
    result = {
        "deliverable_id": written["deliverable_id"],
        "version": written["version"],
        "path": written["path"],
        "manifest": str(owner / ".deliverables" / record["id"] / "v1" / "manifest.json"),
    }
    if reason:
        result["host_check_fallback"] = reason
    return result


def all_records() -> list[dict[str, Any]]:
    rows = [_read_packet(path) for path in _packet_files()]
    rows.extend(_post_records())
    return rows


def sync(*, owner: Path, runtime_home: Path | None, at: str | None = None) -> dict[str, Any]:
    owner = Path(owner).expanduser()
    rows = []
    for record in all_records():
        try:
            rows.append({"id": record["id"], "status": "registered", **register_record(owner, record, runtime_home=runtime_home, at=at)})
        except Exception as error:  # keep going; a single bad draft must not stop the rest
            rows.append({"id": record["id"], "status": "error", "error": str(error)})
    return {
        "owner": str(owner),
        "count": len(rows),
        "registered": sum(1 for row in rows if row["status"] == "registered"),
        "errors": [row for row in rows if row["status"] == "error"],
        "rows": rows,
    }


def _show(owner: Path, deliverable_id: str) -> dict[str, Any]:
    manifest = owner / ".deliverables" / deliverable_id / "v1" / "manifest.json"
    return json.loads(manifest.read_text(encoding="utf-8"))


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--runtime-home", type=Path, default=Path.home() / ".vrooli")
    parser.add_argument("--owner", type=Path, help="override the Prose Studio copy owner directory")
    commands = parser.add_subparsers(dest="command", required=True)
    sync_parser = commands.add_parser("sync", help="register every waiting Content Desk draft as a copy deliverable")
    sync_parser.add_argument("--at", help="delivery day YYYY-MM-DD (default today or the draft's date)")
    sync_parser.add_argument("--json", action="store_true")
    show_parser = commands.add_parser("show", help="print the manifest for one deliverable id")
    show_parser.add_argument("deliverable_id")
    commands.add_parser("list", help="list every waiting draft the bridge would register")
    args = parser.parse_args(argv)

    owner = args.owner or _owner(args.runtime_home)
    try:
        if args.command == "list":
            print(json.dumps([{"id": r["id"], "title": r["title"], "line": r["line"], "source": r["source_ref"]} for r in all_records()],
                             indent=2, ensure_ascii=False))
            return 0
        if args.command == "show":
            print(json.dumps(_show(owner, args.deliverable_id), indent=2, ensure_ascii=False, sort_keys=True))
            return 0
        runtime_home = args.runtime_home if args.runtime_home.is_dir() else None
        result = sync(owner=owner, runtime_home=runtime_home, at=args.at)
    except (OSError, ValueError, KeyError) as error:
        print(f"copy deliverable sync failed: {error}", file=sys.stderr)
        return 2
    if args.json:
        print(json.dumps(result, indent=2, ensure_ascii=False, sort_keys=True))
    else:
        print(f"registered {result['registered']}/{result['count']} waiting drafts under {result['owner']}")
        for row in result["rows"]:
            mark = "ok " if row["status"] == "registered" else "ERR"
            print(f"  {mark} {row['id']}" + (f" — {row['error']}" if row.get("error") else ""))
    return 2 if result["errors"] else 0


if __name__ == "__main__":
    raise SystemExit(main())
