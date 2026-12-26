#!/usr/bin/env python3
"""Append, list and drain level inboxes, and append verdicts, with the clock stamping every entry.

Usage:
  inbox.py append <folder> --from SENDER --kind KIND [--source S] [--about A] (--body TEXT | --body-file F)
  inbox.py list <folder> [--json]
  inbox.py drain <folder> --entry STAMP [--nth N] --did "<what you did>" [--execution-receipt FILE]
  inbox.py fail  <folder> --entry STAMP --reason "<failure evidence>"
  inbox.py verdict <review folder> --topic T --source SOURCE (--body TEXT | --body-file F)

<folder> holds INBOX.md: a topic folder, the research home (supervisor level) or the CEO's folder.
An entry is `### <UTC> · from <sender> · <kind>`, its body, then optional `Source:` (where
operator words came from) and `About:` (whom quoted words addressed) lines; the grammar is
docs/agent-system/LEVELS.md. The time is always this machine's UTC clock; nobody types it. Drain
moves one entry verbatim to <folder>/history/INBOX.md with an `Acted:` line; a malformed heading (which
append never writes) drains by its first token, so nothing sticks. A verdict is the operator's words about one topic with their source (a Hub answer
id, an OPERATOR.md line, or the operator's chat with session and UTC); stance quoted in a brief is
never a verdict, so a verdict without a source is refused. Exit 0 ok, 1 refused, 2 bad usage.
"""

from __future__ import annotations

import argparse
import datetime as dt
import json
import re
import sys
import time
from pathlib import Path

KINDS = ("feedback", "friction", "answer", "clarification", "priority", "decision")
SENDER = re.compile(r"^(?:(?:topic|commission):)?[a-z0-9][a-z0-9_.-]{0,127}$")  # operator, ceo, supervisor, topic:<t>, commission:<id>, an agent
HEAD = re.compile(r"^### (\S+) · from (\S+) · (\S+)\s*$")
TOPIC = re.compile(r"^[a-z0-9][a-z0-9-]{0,127}$")


def now() -> str:
    return dt.datetime.now(dt.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def refuse(msg: str) -> int:
    print(f"refused: {msg}", file=sys.stderr)
    return 1


def body_of(a) -> str:
    text = Path(a.body_file).read_text(encoding="utf-8") if a.body_file else (a.body or "")
    text = text.strip("\n")
    if not text.strip():
        raise ValueError("the body is empty")
    if re.search(r"^### ", text, re.M):
        raise ValueError("the body may not contain a '### ' heading line")
    return text


def entries(path: Path) -> tuple[str, list[dict]]:
    """The file's preamble and its entries, each with stamp, level, kind, body and raw text."""
    text = path.read_text(encoding="utf-8") if path.exists() else ""
    parts = re.split(r"(?m)^(?=### )", text)
    pre, out = parts[0], []
    for raw in parts[1:]:
        head, _, body = raw.partition("\n")
        m = HEAD.match(head)
        loose = re.match(r"^### (\S+)", head)  # a malformed heading still drains by its first token
        out.append({"stamp": m.group(1) if m else (loose.group(1) if loose else None), "from": m.group(2) if m else None,
                    "kind": m.group(3) if m else None, "body": body.strip("\n"), "raw": raw, "valid": bool(m)})
    return pre, out


def drained_entries(folder: Path) -> set[str]:
    """Exact live entries whose effects were recorded in the inbox history."""
    history = folder / "history" / "INBOX.md"
    return {body for row in entries(history)[1] if (body := row["raw"].rstrip("\n").rpartition("\nActed: ")[0])}


EXECUTION_RECEIPT_LINE = "\nExecution receipt: "


def reviewed_answer_choices(text: str) -> list[str]:
    return [key.strip() for key in re.findall(r"(?m)^Require reviewed Hub answer:([^\n]*)", text)]


def requires_execution_receipt(body: str, folder: Path) -> bool:
    choice = re.match(r"^[A-Z0-9][A-Z0-9_-]{0,127}: ([a-z0-9-]{1,32})(?=\s|$)", body)
    locator = re.search(r"(?m)^Packet: (.+)$", body)
    if not choice or not locator:
        return False
    packet = folder / Path(locator[1].strip()).expanduser()
    try:
        return choice[1] in reviewed_answer_choices(packet.read_text(encoding="utf-8"))
    except FileNotFoundError:
        return False


def verified_execution_receipt(body: str, receipt: dict) -> dict:
    """Validate the operation result against the exact approved Hub choice and packet hash."""
    fields = {"operation_ref", "choice", "scope_sha256"}
    if (not isinstance(receipt, dict) or set(receipt) != fields
            or not all(isinstance(value, str) for value in receipt.values())
            or not re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9._:/@-]{0,254}", receipt["operation_ref"])):
        raise ValueError("execution receipt needs operation_ref, choice and scope_sha256")
    choice = re.match(r"^[A-Z0-9][A-Z0-9_-]{0,127}: ([a-z0-9-]{1,32})\b", body)
    proof = re.search(
        r"(?m)^Source: hub ask [A-Za-z0-9_-]+\n"
        r"(?:Attachment notes \(exact path and text, JSON\): [^\n]*\n)?"
        r"Hub resolution: answered \S+\nHub decision revision: (\d+)\n"
        r"Reviewed packet SHA-256: ([0-9a-f]{64})\s*\Z", body,
    )
    if not choice or not proof:
        raise ValueError("execution receipt requires an explicitly answered Hub revision and reviewed scope")
    if receipt["choice"] != choice[1] or receipt["scope_sha256"] != proof[2]:
        raise ValueError("execution receipt choice or scope differs from the reviewed Hub answer")
    return receipt


def split_effect(text: str) -> tuple[str, str, dict | None]:
    """Recover the original inbox answer, its recorded action and optional verified receipt."""
    body, marker, acted = text.rstrip("\n").rpartition("\nActed: ")
    if not marker:
        return "", "", None
    acted_text, receipt_marker, encoded = acted.rpartition(EXECUTION_RECEIPT_LINE)
    if receipt_marker:
        try:
            receipt = verified_execution_receipt(body.partition("\n")[2] if body.startswith("### ") else body,
                                                 json.loads(encoded))
        except (ValueError, json.JSONDecodeError):
            return body, acted, None
        return body, acted_text, receipt
    return body, acted, None


def append(path: Path, title: str, block: str) -> None:
    text = path.read_text(encoding="utf-8") if path.exists() else f"# {title}\n"
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(text.rstrip("\n") + "\n\n" + block.rstrip("\n") + "\n", encoding="utf-8")


def main(argv: list[str] | None = None) -> int:
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = p.add_subparsers(dest="cmd", required=True)
    ap = sub.add_parser("append")
    ap.add_argument("folder")
    ap.add_argument("--from", dest="level", required=True)
    ap.add_argument("--source")
    ap.add_argument("--about")
    ap.add_argument("--kind", required=True, choices=KINDS)
    lp = sub.add_parser("list")
    lp.add_argument("folder")
    lp.add_argument("--json", action="store_true")
    dp = sub.add_parser("drain")
    dp.add_argument("folder")
    dp.add_argument("--entry", required=True, help="the entry's stamp, as `list` prints it")
    dp.add_argument("--nth", type=int, default=0, help="which of several entries sharing the stamp (1 = first)")
    dp.add_argument("--did", required=True)
    dp.add_argument("--execution-receipt", type=Path, help="operation result JSON with operation_ref, choice and scope_sha256")
    fp = sub.add_parser("fail")
    fp.add_argument("folder")
    fp.add_argument("--entry", required=True)
    fp.add_argument("--reason", required=True)
    vp = sub.add_parser("verdict")
    vp.add_argument("folder")
    vp.add_argument("--topic", required=True)
    vp.add_argument("--source", required=True)
    for sp in (ap, vp):
        g = sp.add_mutually_exclusive_group(required=True)
        g.add_argument("--body")
        g.add_argument("--body-file")
    a = p.parse_args(argv)
    folder = Path(a.folder).expanduser()
    if not folder.is_dir():
        return refuse(f"{folder} is not a folder")
    try:
        if a.cmd == "append":
            if not SENDER.match(a.level):
                return refuse(f"--from {a.level!r}: use operator, ceo, supervisor, topic:<name>, commission:<id> or an agent name")
            body = body_of(a)
            taken = {e["stamp"] for e in entries(folder / "INBOX.md")[1]}
            while now() in taken:  # stamps name entries for drain, so they stay unique
                time.sleep(0.2)
            extra = "".join(f"\n{k}: {' '.join(v.split())}" for k, v in (("Source", a.source), ("About", a.about)) if v)
            block = f"### {now()} · from {a.level} · {a.kind}\n{body}{extra}"
            append(folder / "INBOX.md", f"Inbox — {folder.name}", block)
            print(block.splitlines()[0])
        elif a.cmd == "list":
            _, es = entries(folder / "INBOX.md")
            if a.json:
                print(json.dumps([{k: e[k] for k in ("stamp", "from", "kind", "body", "valid")} for e in es], indent=1))
            else:
                for e in es:
                    print(f"{e['stamp']} · from {e['from']} · {e['kind']}" if e["valid"] else f"MALFORMED {e['raw'].splitlines()[0]}")
        elif a.cmd == "drain":
            path = folder / "INBOX.md"
            pre, es = entries(path)
            hit = [e for e in es if e["stamp"] == a.entry]
            if a.nth:
                hit = hit[a.nth - 1:a.nth]
            if len(hit) != 1:
                return refuse(f"{len(hit)} entries carry the stamp {a.entry!r}; name one with --nth")
            e = hit[0]
            receipt_line = ""
            if requires_execution_receipt(e["body"], folder) and not a.execution_receipt:
                return refuse("this reviewed choice requires --execution-receipt; record a failed attempt with inbox.py fail")
            if a.execution_receipt:
                if not e["valid"] or e["kind"] != "answer" or e["from"] != "operator":
                    return refuse("an execution receipt requires an operator answer")
                receipt = verified_execution_receipt(e["body"], json.loads(a.execution_receipt.read_text(encoding="utf-8")))
                receipt_line = EXECUTION_RECEIPT_LINE + json.dumps(receipt, sort_keys=True, separators=(",", ":"))
            append(folder / "history" / "INBOX.md", f"Inbox history — {folder.name}",
                   e["raw"].rstrip("\n") + f"\nActed: {' '.join(a.did.split())} ({now()})" + receipt_line)
            path.write_text(pre.rstrip("\n") + "\n" + "".join("\n" + x["raw"].rstrip("\n") + "\n" for x in es if x is not e),
                            encoding="utf-8")
            print(f"drained {a.entry}")
        elif a.cmd == "fail":
            if not a.reason.strip():
                return refuse("--reason must describe the confirmed execution failure")
            path = folder / "INBOX.md"
            pre, es = entries(path)
            hit = [e for e in es if e["stamp"] == a.entry and e["kind"] == "answer"]
            if len(hit) != 1:
                return refuse(f"{len(hit)} answer entries carry the stamp {a.entry!r}; failure was not recorded")
            if re.search(r"(?m)^Execution failure:", hit[0]["body"]):
                return refuse(f"answer {a.entry!r} already has an execution failure receipt")
            failed = hit[0]["raw"].rstrip("\n") + f"\nExecution failure: {' '.join(a.reason.split())}\n"
            path.write_text(pre.rstrip("\n") + "\n" + "".join(
                "\n" + (failed if e is hit[0] else e["raw"].rstrip("\n")) + "\n" for e in es), encoding="utf-8")
            print(f"recorded execution failure for {a.entry}")
        else:
            if not TOPIC.match(a.topic):
                return refuse(f"--topic {a.topic!r} is not a topic slug")
            if len(a.source.strip()) < 8:
                return refuse("--source must name the Hub answer id, the OPERATOR.md line, or the chat session and UTC")
            block = f"### {now()} · verdict {a.topic} · via hand\n{body_of(a)}\nSource: {' '.join(a.source.split())}"
            append(folder / "VERDICTS.md", f"Verdicts — {folder.name}", block)
            print(block.splitlines()[0])
    except (OSError, ValueError) as err:
        return refuse(str(err))
    return 0


if __name__ == "__main__":
    sys.exit(main())
