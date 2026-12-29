"""Read a commission's Codex rollouts into threads, tool steps and tool cells (not a collector).

A commission runs in one Web Console Codex home (`LAUNCH.json` `web_console_session_id`): the supervisor is
the root thread; owners, workers and reviewers are sub-agent threads whose `session_meta` carries
`agent_path` (`/root/nb4_owner/nb4_reader_a`). A thread continued in a second rollout file is merged.

- Active time: gaps between events of up to ACTIVE_GAP_S count as work (effort_anatomy's rule).
- Steps (failures, debt interest): each `CommandExecution` (exit code), `FileChange` (patch applied), exec
  cell that failed as a script, and collaboration tool output, with its FAMILY and ok/failed. A failed
  command whose exit code answers a question is a probe, not a failure (PROBES).
- Cells (record share): each tool call waited on, from the previous output or turn start to its output,
  capped at ACTIVE_GAP_S; WAIT_TOOLS are not cells. A cell writing a RECORD path is record-keeping.
"""

from __future__ import annotations

import datetime as dt
import functools
import json
import os
import re
import shlex
import sys
from dataclasses import dataclass, field
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import _shared  # noqa: E402

ACTIVE_GAP_S = 600

WAIT_TOOLS = {"wait_agent", "wait", "sleep"}
COLLAB_FAILURES = ("collab spawn failed", "collab tool failed", "failed to parse function arguments",
                   "agent_name must use")
# PROBES: a failed command is information, not a failure, when Codex parsed every part of it as a
# read, search or listing; when its family only reads state; or when exit 1 comes from a family
# whose exit 1 means "no", "not found" or "something new".
PROBE_PARSED = {"read", "search", "list_files"}
READ_ONLY = {"ls", "ps", "cat", "head", "tail", "wc", "find", "du", "df", "file", "identify", "ffprobe", "sha256sum",
             "git status", "git diff", "git log", "git show", "git check-ignore", "git rev-parse", "nvidia-smi"}
ANSWERS = {"grep", "egrep", "fgrep", "rg", "test", "[", "[[", "diff", "cmp", "pgrep", "pidof", "which", "stat",
           "python3 footprint.py"}  # footprint.py diff exits 1 when something is new
# EDITS: families whose failure an agent redoes another way (a patch that did not apply, a script
# error); they count toward debt interest when retried, never as a stopped run.
EDITS = ("apply_patch ", "script")
# FAMILY: the last simple command (its exit code is the command's), skipping setup commands, shell
# keywords and wrappers; interpreters add their script name and multi-verb tools their first verb.
# A patch's family is its file; a script error's family is `script`.
SETUP = {"cd", "set", "export", "source", ".", "umask", "date", "true", ":", "echo", "printf", "unset", "shopt",
         "for", "while", "until", "if", "then", "do", "done", "fi", "else", "elif", "case", "esac", "{", "}", "(",
         ")", "'", '"', "exit", "return", "sleep", "wait"}
WRAPPERS = {"sudo", "env", "timeout", "nice", "ionice", "time", "exec", "nohup", "stdbuf", "command"}
INTERPRETERS = {"python", "python3", "node", "bash", "sh", "uv", "deno", "bun"}
MULTI_VERB = {"vrooli", "image-tools", "audio-tools", "agent-manager", "research-desk", "make", "go", "git", "pnpm",
              "npm", "docker", "systemctl", "cargo", "adb", "ffmpeg", "deliverable-records", "test-genie"}
OPERATORS = {"&&", "||", ";", "|", "&"}
ASSIGNMENT = re.compile(r"^[A-Za-z_][A-Za-z0-9_]*=")
DURATION = re.compile(r"^\d+(\.\d+)?[smhd]?$")  # `timeout 60 cmd`
# RECORD: files whose upkeep is record-keeping (supervisor and owner state, ledgers, checkpoints,
# decisions, receipts, mission status and plan tables), and the tools that write them.
RECORD_NAMES = {"STATE.md", "LEDGER.md", "CHECKPOINT.md", "DECISIONS.md", "ATTENTION.md", "SETTLEMENT.json",
                "RETURN.md", "MISSION.md", "INBOX.md"}
RECORD_SEGMENTS = ("/history/", "/receipts/", "/checkpoints/")
RECORD_TOOLS = re.compile(r"\b(needs_you\.py\s+write|inbox\.py\s+drain|deliverable_records\.py\s+(register|verdict|dispose|amend)"
                          r"|model\.py\s+(move|reading)|closeout\.py|landing\.py|evidence_record\.py)\b")
WRITE_TARGET = re.compile(r"(?:\*\*\* (?:Update|Add) File: |>>?\s*|\btee\s+(?:-a\s+)?)['\"]?(/[^\s'\"\\`;|&<>()]+)")

HEREDOC = re.compile(r"<<-?\s*['\"]?([A-Za-z_][A-Za-z0-9_]*)['\"]?")
TIMESTAMP = re.compile(r'^\{"timestamp":"([^"]+)"')
ORDINAL = re.compile(r'"ordinal":(\d+)')
OUTPUT_HEAD = re.compile(r'"output":\[\{"type":"input_text","text":"(Script (?:completed|failed)|Script running)')
FN_OUTPUT_HEAD = re.compile(r'"output":"((?:[^"\\]|\\.){0,120})')
PATCH_FAILURE = re.compile(r"apply_patch verification failed: Failed to (?:find expected lines in|read file to update) (/[^:\\]+)")


def is_record_path(path: str) -> bool:
    name = path.rsplit("/", 1)[-1]
    return (name in RECORD_NAMES or "receipt" in name.lower() or path.endswith("/work/README.md")
            or any(s in path for s in RECORD_SEGMENTS))


def writes_record(text: str) -> bool:
    """Whether shell or patch text writes a record path or runs a record-writing tool."""
    return bool(RECORD_TOOLS.search(text)) or any(is_record_path(p) for p in WRITE_TARGET.findall(text))


def _tokens(line: str) -> list[str]:
    try:
        lexer = shlex.shlex(line, posix=True, punctuation_chars=";&|")
        lexer.whitespace_split = True
        return list(lexer)
    except ValueError:
        return line.split()


def _segments(command: str) -> list[list[str]]:
    """Simple commands in order; heredoc bodies and comments are skipped."""
    out: list[list[str]] = []
    terminator = None
    for line in command.splitlines():
        if terminator is not None:
            terminator = None if line.strip() == terminator else terminator
            continue
        if line.lstrip().startswith("#"):
            continue
        current: list[str] = []
        for token in _tokens(line):
            if token in OPERATORS:
                if current:
                    out.append(current)
                current = []
            else:
                current.append(token)
        if current:
            out.append(current)
        heredoc = HEREDOC.search(line)
        terminator = heredoc.group(1) if heredoc else None
    return out


def _program(segment: list[str]) -> tuple[str, list[str]]:
    rest = list(segment)
    while rest and (ASSIGNMENT.match(rest[0]) or os.path.basename(rest[0]) in WRAPPERS
                    or (rest[0].startswith("-") and len(rest) > 1) or DURATION.match(rest[0])):
        rest = rest[1:]
    return (os.path.basename(rest[0]), rest[1:]) if rest else ("", [])


def family(command: str) -> str:
    """The family of the last simple command, whose exit code the whole command returns:
    `python3 build_interior.py`, `vrooli capacity`, `rg`. Setup commands are skipped."""
    for segment in reversed(_segments(command)):
        program, args = _program(segment)
        if not program or program in SETUP:
            continue
        if program in INTERPRETERS or program in MULTI_VERB:
            skip_next = False
            for arg in args:
                if skip_next:
                    skip_next = False
                    continue
                if arg in ("-m", "-c") and program in INTERPRETERS:
                    return f"{program} {arg}"
                if arg.startswith("-") and arg != "-":
                    skip_next = arg in ("-C", "--instance", "--api-base")
                    continue
                return f"{program} {os.path.basename(arg)}"
        return program
    return "shell"


def is_probe(command: str, exit_code, parsed_types: set[str]) -> bool:
    name = family(command)
    return (bool(parsed_types) and parsed_types <= PROBE_PARSED or name in READ_ONLY
            or (exit_code == 1 and name in ANSWERS))


@dataclass
class Step:
    at: dt.datetime
    family: str
    ok: bool


@dataclass
class Cell:
    seconds: float
    record: bool


@dataclass
class Thread:
    id: str
    parent: str | None
    depth: int
    path: str | None
    files: list[str] = field(default_factory=list)
    times: list[dt.datetime] = field(default_factory=list)
    steps: list[Step] = field(default_factory=list)
    cells: list[Cell] = field(default_factory=list)

    @property
    def start(self) -> dt.datetime | None:
        return self.times[0] if self.times else None

    @property
    def end(self) -> dt.datetime | None:
        return self.times[-1] if self.times else None

    def active_seconds(self, after: dt.datetime | None = None, until: dt.datetime | None = None) -> float:
        """Active time in (after, until]: the sum of event gaps of at most ACTIVE_GAP_S."""
        total, previous = 0.0, None
        for moment in self.times:
            if until is not None and moment > until:
                break
            if previous is not None and (after is None or previous >= after):
                gap = (moment - previous).total_seconds()
                if 0 < gap <= ACTIVE_GAP_S:
                    total += gap
            previous = moment
        return total


def _time(text: str) -> dt.datetime | None:
    try:
        return dt.datetime.fromisoformat(text.replace("Z", "+00:00"))
    except ValueError:
        return None


def _meta(line: str) -> dict:
    payload = json.loads(line).get("payload") or {}
    source = payload.get("source") if isinstance(payload.get("source"), dict) else {}
    subagent = source.get("subagent") if isinstance(source.get("subagent"), dict) else {}
    spawn = subagent.get("thread_spawn") if isinstance(subagent.get("thread_spawn"), dict) else {}
    return {"id": payload.get("id"), "parent": payload.get("parent_thread_id") or spawn.get("parent_thread_id"),
            "depth": int(spawn.get("depth") or 0), "path": payload.get("agent_path") or spawn.get("agent_path"),
            "history_start": int(payload.get("subagent_history_start_ordinal") or 0)}


class _Reader:
    """One pass over one rollout file."""

    def __init__(self, thread: Thread, history_start: int):
        self.t, self.history_start = thread, history_start
        self.boundary: dt.datetime | None = None
        self.calls: dict[str, dict] = {}

    def close_cell(self, call: dict, moment: dt.datetime) -> None:
        start = call["boundary"] or moment
        seconds = min(ACTIVE_GAP_S, max(0.0, (moment - start).total_seconds()))
        self.t.cells.append(Cell(seconds, call["record"]))

    def line(self, line: str) -> None:
        match = TIMESTAMP.match(line)
        moment = _time(match.group(1)) if match else None
        if moment is None:
            return
        if self.history_start:
            ordinal = ORDINAL.search(line[:200])
            if ordinal and int(ordinal.group(1)) < self.history_start:
                return
        self.t.times.append(moment)
        head = line[:400]
        if '"type":"task_started"' in head:
            self.boundary = moment
        elif '"type":"custom_tool_call"' in head or '"type":"function_call"' in head:
            payload = json.loads(line).get("payload") or {}
            text = payload.get("input") if isinstance(payload.get("input"), str) else str(payload.get("arguments") or "")
            self.calls[payload.get("call_id")] = {"name": payload.get("name"), "boundary": self.boundary,
                                                 "record": writes_record(text), "explained": False}
        elif '"item":{"type":"CommandExecution"' in head and '"item_completed"' in head:
            self.command(json.loads(line)["payload"]["item"], moment)
        elif '"item":{"type":"FileChange"' in head and '"item_completed"' in head:
            item = json.loads(line)["payload"]["item"]
            ok = item.get("status") == "completed"
            for path in (item.get("changes") or {}):
                self.t.steps.append(Step(moment, f"apply_patch {path}", ok))
                self._mark_open(record=is_record_path(path), explained=not ok)
        elif '"type":"custom_tool_call_output"' in head:
            self.cell_output(line, moment)
        elif '"type":"function_call_output"' in head:
            self.function_output(line, moment)

    def _mark_open(self, record: bool = False, explained: bool = False) -> None:
        if self.calls:
            call = list(self.calls.values())[-1]
            call["record"] = call["record"] or record
            call["explained"] = call["explained"] or explained

    def command(self, item: dict, moment: dt.datetime) -> None:
        argv = item.get("command") or []
        text = argv[-1] if isinstance(argv, list) and argv else str(argv)
        code = item.get("exit_code")
        parsed = {p.get("type") for p in item.get("parsed_cmd") or [] if isinstance(p, dict)}
        failed = item.get("status") != "completed" or code not in (0, None)
        if failed and is_probe(text, code, parsed):
            failed = False
        self.t.steps.append(Step(moment, family(text), not failed))
        self._mark_open(record=writes_record(text), explained=failed)

    def cell_output(self, line: str, moment: dt.datetime) -> None:
        call_id = re.search(r'"call_id":"([^"]+)"', line[:600])
        call = self.calls.pop(call_id.group(1), None) if call_id else None
        status = OUTPUT_HEAD.search(line[:800])
        if status and status.group(1) == "Script failed" and not (call and call["explained"]):
            patch = PATCH_FAILURE.search(line[:6000])
            self.t.steps.append(Step(moment, f"apply_patch {patch.group(1)}" if patch else "script", False))
        elif status and status.group(1) == "Script completed":
            self.t.steps.append(Step(moment, "script", True))
        if call:
            self.close_cell(call, moment)
        self.boundary = moment

    def function_output(self, line: str, moment: dt.datetime) -> None:
        call_id = re.search(r'"call_id":"([^"]+)"', line[:600])
        call = self.calls.pop(call_id.group(1), None) if call_id else None
        name = (call or {}).get("name") or "tool"
        if name not in WAIT_TOOLS:
            head = FN_OUTPUT_HEAD.search(line[:1200])
            text = head.group(1) if head else ""
            self.t.steps.append(Step(moment, name, not text.startswith(COLLAB_FAILURES)))
            if call:
                self.close_cell(call, moment)
        self.boundary = moment


@functools.lru_cache(maxsize=4096)
def _read_file(path: str, size: int, mtime_ns: int) -> Thread | None:
    """One rollout file as a partial thread; cached on (path, size, mtime)."""
    with open(path, encoding="utf-8", errors="replace") as handle:
        first = handle.readline()
        if '"session_meta"' not in first[:200]:
            return None
        meta = _meta(first)
        if not meta["id"]:
            return None
        thread = Thread(meta["id"], meta["parent"], meta["depth"], meta["path"], [path])
        reader = _Reader(thread, meta["history_start"])
        reader.line(first)
        for line in handle:
            reader.line(line)
    return thread


def threads(codex_home: Path) -> dict[str, Thread]:
    """Every thread under `<codex_home>/sessions`, continuation files merged, events in time order."""
    merged: dict[str, Thread] = {}
    files = sorted((codex_home / "sessions").glob("*/*/*/rollout-*.jsonl"))
    for path in files:
        stat = path.stat()
        part = _read_file(str(path), stat.st_size, stat.st_mtime_ns)
        if part is None:
            continue
        if part.id not in merged:
            merged[part.id] = Thread(part.id, part.parent, part.depth, part.path)
        whole = merged[part.id]
        whole.files.append(part.files[0])
        whole.parent, whole.path = whole.parent or part.parent, whole.path or part.path
        whole.depth = max(whole.depth, part.depth)
        whole.times += part.times
        whole.steps += part.steps
        whole.cells += part.cells
    for thread in merged.values():
        thread.times.sort()
        thread.steps.sort(key=lambda s: s.at)
    return merged


def codex_sessions(research_home: Path) -> Path:
    """Web Console's per-session Codex homes, beside the research home in the Vrooli home."""
    return research_home.parent / "state" / "vrooli" / "web-console" / "sessions" / "codex"


@dataclass
class Work:
    """One commission's threads for this topic, grouped by workstream, with its supervisor."""
    commission: str
    sessions: Path
    by_ws: dict[str, list[Thread]]
    unattributed: list[Thread]
    supervisor: list[Thread] = field(default_factory=list)
    topics: int = 1  # topics the commission serves
    share: float = 1.0  # this topic's share of the commission's attributed owner hours


def commission_work(topic_dir: Path, model: dict, skip: set[str], *, terminal: bool = True) -> list[Work]:
    """Commissions of the selected disposition naming the topic, each thread attributed by its agent path; the supervisor (depth 0)
    is returned apart. Only transient evaluations may request open commissions."""
    research_home = topic_dir.parent.parent
    sessions_root = codex_sessions(research_home)
    out = []
    for c in _shared.commissions(research_home, topic_dir.name):
        if c.id in skip or c.terminal != terminal:
            continue
        home = c.codex_home(sessions_root)
        if home is None:
            continue
        ids = {t: _shared.workstream_ids(model if t == topic_dir.name else _shared.topic_model(research_home, t) or {})
               for t in c.topics}
        matchers = {t: _shared.Matcher.in_commission(ids, t) for t in ids}
        by_ws: dict[str, list[Thread]] = {}
        unattributed, supervisor, hours = [], [], dict.fromkeys(c.topics, 0.0)
        try:
            retained = threads(home)
        except OSError:
            if terminal:
                raise
            # A disappearing or unreadable live rollout cannot support a complete sample.
            continue
        for thread in retained.values():
            if not thread.times:
                continue
            if thread.depth == 0:
                supervisor.append(thread)
                continue
            for t, matcher in matchers.items():
                ws = matcher.agent_path(thread.path)
                if ws:
                    hours[t] += thread.active_seconds()
                    if t == topic_dir.name:
                        by_ws.setdefault(ws, []).append(thread)
            if not matchers[topic_dir.name].agent_path(thread.path):
                unattributed.append(thread)
        total = sum(hours.values())
        share = hours[topic_dir.name] / total if total else (1.0 if len(c.topics) == 1 else 0.0)
        out.append(Work(c.id, home / "sessions", by_ws, unattributed, supervisor, len(c.topics), share))
    return out


def agents_ref(sessions: Path, group: list[Thread]) -> str:
    """A source ref a reviewer can follow: the session's rollouts and the exact agent paths."""
    return f"{sessions}#agents=" + ",".join(sorted(t.path or t.id for t in group))
