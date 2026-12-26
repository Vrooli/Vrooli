#!/usr/bin/env python3
"""Build tool-use SFT rows from Agent Manager's durable run-event log.

The `runs/*/transcript.ndjson` files on this host are empty; the real event log
is the `run_events` table (404k tool calls, 727k results, 59k messages). This
tool reads that SQLite database read-only, pairs each tool call with its
matching result, normalizes the command into the OpenCode `shell` tool, and
emits the same canonical rows as `build_opencode_tool_dataset.py`.

It intentionally keeps only one tool call at a time (the compact agent
contract), skips unsupported tools, and trims a run at a user boundary. The
result is a real project-CLI corpus: commands such as `vrooli scenario ...`,
`resource-opencode ...`, `image-tools ...`, `search-hub ...`, tests, git, and
file inspection, each with the output that followed.

Usage:
    build_agent_manager_dataset.py --db scenarios/agent-manager/data/agent-manager.db \
        --out /tmp/agent-manager-train.jsonl \
        --heldout-out /tmp/agent-manager-heldout.jsonl
"""

from __future__ import annotations

import argparse
import hashlib
import json
import re
import shlex
import sqlite3
import sys
from pathlib import Path
from typing import Any

from build_opencode_tool_dataset import SYSTEM_PROMPT, TOOLS, row, split_rows, write_jsonl

CMD = re.compile(r'cmd\s*:\s*("(?:[^"\\]|\\.)*")')
WORKDIR = re.compile(r'workdir\s*:\s*("(?:[^"\\]|\\.)*")')
INJECTED = (
    "<codex_internal_context",
    "# AGENTS.md instructions",
    "<INSTRUCTIONS>",
    "pasted text file",
    "User set the goal",
    "Continue working toward the active thread goal",
)


def parse_args(argv: list[str]) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Build Agent Manager tool-use rows")
    parser.add_argument("--db", required=True, help="Agent Manager SQLite database")
    parser.add_argument("--out", required=True)
    parser.add_argument("--heldout-out", default="")
    parser.add_argument("--heldout-fraction", type=float, default=0.2)
    parser.add_argument("--max-runs", type=int, default=200)
    parser.add_argument("--max-rows", type=int, default=1000)
    parser.add_argument("--max-chars", type=int, default=12000)
    parser.add_argument("--max-command-chars", type=int, default=2000)
    return parser.parse_args(argv)


def decode(value: Any) -> dict[str, Any]:
    if isinstance(value, bytes):
        value = value.decode("utf-8", "replace")
    try:
        decoded = json.loads(value)
    except (json.JSONDecodeError, TypeError):
        return {}
    return decoded if isinstance(decoded, dict) else {}


def unwrap_bash(command: str) -> str:
    try:
        argv = shlex.split(command)
    except ValueError:
        return command
    if len(argv) >= 3 and argv[0].endswith("bash") and argv[1] == "-lc":
        return argv[2]
    match = re.match(r"^(?:/bin/)?bash\s+-lc\s+(.*)$", command, re.S)
    if match:
        script = match.group(1).strip()
        if len(script) >= 2 and script[0] == script[-1] and script[0] in "'\"":
            script = script[1:-1]
        return script.replace("'\\''", "'")
    return command


def command_from_call(payload: dict[str, Any]) -> tuple[str, str] | None:
    raw = payload.get("input")
    if isinstance(raw, dict):
        command = raw.get("command") or raw.get("cmd")
        if isinstance(command, str) and command.strip():
            workdir = raw.get("workdir") or ""
            return command.strip(), str(workdir)
        raw = raw.get("input")
    if not isinstance(raw, str):
        return None
    match = CMD.search(raw)
    if not match:
        return None
    try:
        command = json.loads(match.group(1))
    except json.JSONDecodeError:
        command = match.group(1)[1:-1]
    workdir = ""
    work = WORKDIR.search(raw)
    if work:
        try:
            workdir = json.loads(work.group(1))
        except json.JSONDecodeError:
            workdir = work.group(1)[1:-1]
    return unwrap_bash(str(command).strip()), str(workdir)


def result_text(payload: dict[str, Any]) -> str:
    output = payload.get("output")
    if isinstance(output, str) and output.strip():
        return output.strip()
    blocks = payload.get("outputBlocks") or []
    if isinstance(blocks, list):
        parts = []
        for block in blocks:
            if isinstance(block, dict) and isinstance(block.get("text"), str) and block["text"].strip():
                parts.append(block["text"].strip())
        if parts:
            return "\n".join(parts)
    return ""


def user_prompt(payload: dict[str, Any]) -> str:
    content = payload.get("content")
    if not isinstance(content, str):
        return ""
    text = content.strip()
    # Codex wraps the real goal in an internal-context envelope. Extract the
    # goal before applying injection filters: the goal itself can mention a
    # pasted file without becoming an injected context row.
    if text.startswith("<codex_internal_context") or "<objective>" in text:
        for pattern in (
            r"<objective>(.*?)</objective>",
            r'User set the goal:\s*"(.*?)"',
            r"<user_goal>(.*?)</user_goal>",
        ):
            match = re.search(pattern, text, re.S)
            if match:
                goal = re.sub(r"<[^>]+>", " ", match.group(1))
                goal = " ".join(goal.split())
                return goal[:800] if len(goal) >= 10 else ""
        return ""
    if text.startswith("<skills") or "<skill id=" in text:
        match = re.search(r"<skill(?:\s[^>]*)?>(.*?)</skill>", text, re.S)
        if not match:
            return ""
        text = match.group(1).replace("<![CDATA[", "").replace("]]>", "").strip()
    if len(text) < 10:
        return ""
    if any(token in text for token in INJECTED):
        return ""
    text = re.sub(r"<[^>]+>", " ", text)
    text = " ".join(text.split())
    return text[:800]


def messages_for_run(connection: sqlite3.Connection, run_id: str, max_chars: int, max_command_chars: int, max_events: int = 600) -> list[dict[str, Any]]:
    rows = connection.execute(
        "SELECT sequence, event_type, data FROM run_events "
        "WHERE run_id=? AND event_type IN ('message','tool_call','tool_result') "
        "ORDER BY sequence LIMIT ?",
        (run_id, max_events),
    ).fetchall()
    # Pair each call with the best non-empty result. Codex emits a duplicate
    # empty result for the original id and a populated one under the wrapper id;
    # prefer the populated payload.
    calls: dict[str, tuple[int, str, dict[str, Any]]] = {}
    results: dict[str, tuple[int, str]] = {}
    sequence: list[tuple[int, str, dict[str, Any]]] = []
    for seq, kind, data in rows:
        payload = decode(data)
        sequence.append((seq, kind, payload))
        if kind == "tool_call":
            call_id = str(payload.get("toolCallId") or "").strip()
            tool = str(payload.get("toolName") or "").strip()
            if call_id and tool:
                calls[call_id] = (seq, tool, payload)
        elif kind == "tool_result":
            call_id = str(payload.get("toolCallId") or "").strip()
            text = result_text(payload)
            if call_id and text:
                previous = results.get(call_id)
                if previous is None or len(text) > len(previous[1]):
                    results[call_id] = (seq, text)

    messages: list[dict[str, Any]] = [{"role": "system", "content": SYSTEM_PROMPT}]
    pending_call: tuple[str, dict[str, Any]] | None = None
    added_calls = 0
    for seq, kind, payload in sequence:
        if kind == "message":
            role = str(payload.get("role") or "").strip()
            if role == "user":
                text = user_prompt(payload)
                if text and not any(message.get("role") == "user" for message in messages):
                    messages.append({"role": "user", "content": text})
            elif role == "assistant":
                text = " ".join(str(payload.get("content") or "").split())
                if text and pending_call is None:
                    messages.append({"role": "assistant", "content": text[:600]})
            continue
        if kind == "tool_call":
            call_id = str(payload.get("toolCallId") or "").strip()
            if pending_call is not None or not call_id or call_id not in results:
                continue
            tool = str(payload.get("toolName") or "").lower()
            if tool not in ("exec", "command_execution", "bash", "shell"):
                continue
            pending_call = (call_id, payload)
            continue
        if kind == "tool_result":
            call_id = str(payload.get("toolCallId") or "").strip()
            if pending_call is None or call_id != pending_call[0]:
                continue
            call_payload = pending_call[1]
            extracted = command_from_call(call_payload)
            if not extracted:
                pending_call = None
                continue
            command, workdir = extracted
            if not command or len(command) > max_command_chars:
                pending_call = None
                continue
            arguments = {"command": command, "description": "Run a project command"}
            if workdir:
                arguments["workdir"] = workdir
            messages.append({
                "role": "assistant",
                "content": "",
                "tool_calls": [{"function": {"name": "shell", "arguments": arguments}}],
            })
            text = results.get(call_id, ("", ""))[1]
            messages.append({"role": "tool", "content": text[:1200]})
            pending_call = None
            added_calls += 1
            continue

    if added_calls == 0:
        return []
    if not any(message.get("role") == "user" for message in messages):
        return []
    return trim(messages, max_chars)


def trim(messages: list[dict[str, Any]], max_chars: int) -> list[dict[str, Any]]:
    """Keep a prefix that fits, never ending on a tool call without its result."""
    total = 0
    out: list[dict[str, Any]] = []
    for index, message in enumerate(messages):
        length = len(str(message.get("content") or ""))
        if total + length > max_chars:
            break
        if message.get("role") == "assistant" and message.get("tool_calls"):
            following = messages[index + 1] if index + 1 < len(messages) else None
            if not following or following.get("role") != "tool":
                break
            if total + length + len(str(following.get("content") or "")) > max_chars:
                break
        out.append(message)
        total += length
    while out and out[-1].get("role") == "assistant" and out[-1].get("tool_calls"):
        out.pop()
    return out


def build(db: str, max_runs: int, max_rows: int, max_chars: int, max_command_chars: int) -> list[dict[str, Any]]:
    connection = sqlite3.connect(f"file:{Path(db).expanduser()}?mode=ro", uri=True)
    try:
        candidates = connection.execute(
            "SELECT run_id, COUNT(*) c FROM run_events WHERE event_type='tool_call' "
            "GROUP BY run_id HAVING c >= 3 ORDER BY c ASC, run_id LIMIT ?",
            (max(1, max_runs),),
        ).fetchall()
        rows: list[dict[str, Any]] = []
        seen: set[str] = set()
        prefixes: dict[str, int] = {}
        for run_id, _ in candidates:
            if len(rows) >= max_rows:
                break
            messages = messages_for_run(connection, run_id, max_chars, max_command_chars)
            if not messages:
                continue
            call = next((message for message in messages if message.get("tool_calls")), None)
            command = ""
            if call:
                command = str((call["tool_calls"][0].get("function") or {}).get("arguments", {}).get("command") or "")
            prefix = (command.split() or ["?"])[0]
            if prefixes.get(prefix, 0) >= 3:
                continue
            digest = hashlib.sha256(json.dumps(messages, sort_keys=True).encode("utf-8")).hexdigest()[:16]
            if digest in seen:
                continue
            seen.add(digest)
            prefixes[prefix] = prefixes.get(prefix, 0) + 1
            rows.append(row(f"agent-{digest}", "agent-manager", messages, source=f"agent-manager:{run_id}"))
        return rows
    finally:
        connection.close()


def main(argv: list[str]) -> int:
    args = parse_args(argv)
    rows = build(args.db, args.max_runs, args.max_rows, args.max_chars, args.max_command_chars)
    if not rows:
        raise SystemExit("no usable agent-manager tool rows")
    if args.heldout_out:
        train, heldout = split_rows(rows, args.heldout_fraction)
    else:
        train, heldout = rows, []
    write_jsonl(Path(args.out), train)
    if args.heldout_out:
        write_jsonl(Path(args.heldout_out), heldout)
    print(json.dumps({
        "status": "built",
        "rows": len(rows),
        "train": len(train),
        "heldout": len(heldout),
        "train_path": str(Path(args.out).resolve()),
        "heldout_path": str(Path(args.heldout_out).resolve()) if args.heldout_out else None,
        "tools": len(TOOLS),
    }))
    return 0


if __name__ == "__main__":
    try:
        raise SystemExit(main(sys.argv[1:]))
    except Exception as exc:  # noqa: BLE001 - the operator needs the exact reason
        print(f"build_agent_manager_dataset: {exc}", file=sys.stderr)
        raise SystemExit(2)
