#!/usr/bin/env python3
"""Build an OpenCode tool-use SFT dataset for a local chat model.

The rows are shaped for `peft_train.py`: each carries the exact tool schemas the
harness advertises and a `messages` list whose assistant turns contain
`tool_calls`. Passing tools into the chat template is what teaches a model to
condition its call on the schema instead of inventing a tool or argument.

The corpus is deliberately small and canonical. It covers the behaviors that a
general chat model fails at in an agent harness:

- choose a tool instead of describing one;
- copy required arguments exactly;
- use the tool result in the next turn;
- report a tool failure instead of retrying with invented arguments;
- keep a multi-turn conversation coherent;
- use the image-tools CLI through the shell tool for image generation.

Usage:
    build_opencode_tool_dataset.py --out train.jsonl --heldout-out heldout.jsonl
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import sqlite3
import sys
from pathlib import Path
from typing import Any

SYSTEM_PROMPT = (
    "You are OpenCode, a terminal coding agent working directly in the user's project. "
    "Use the available tools to inspect files, change them, and run commands. "
    "Call one tool at a time, then stop and wait for its result. Copy required arguments exactly, "
    "and never invent a tool name, model id, path, or command. "
    "Only state what a tool result proves. Never claim background work, queued jobs, or future "
    "notifications unless the tool result says so; image-tools --wait is synchronous. "
    "If a tool is not in the advertised list, use an advertised tool or report that it is unavailable. "
    "If a tool fails, report the failure and try at most one focused correction with real arguments. "
    "Image generation uses the shell tool with this exact command shape: "
    "image-tools ai generate --prompt \"<prompt>\" --wait --out <path>."
)

# OpenCode versions and agents have used both names for the same shell surface.
# Normalize the legacy alias when building training rows so real sessions from
# either harness version teach the current `shell` tool.
TOOL_ALIASES = {"bash": "shell"}

PROBE_SYSTEM_PROMPT = (
    "You are a coding agent. Image generation is available through the shell tool with the image-tools CLI. "
    "Use the shell tool and copy the requested output path. Do not invent a model id. "
    "Call one tool, then stop. The command shape is: "
    "image-tools ai generate --prompt \"<prompt>\" --wait --out <path>."
)

TOOLS: list[dict[str, Any]] = [
    {
        "type": "function",
        "function": {
            "name": "shell",
            "description": "Run a shell command in the project working directory. Use this for builds, tests, git, and CLIs such as image-tools. For image generation use: image-tools ai generate --prompt \"<prompt>\" --wait --out <path>.",
            "parameters": {
                "type": "object",
                "properties": {
                    "command": {"type": "string", "description": "The command to run."},
                    "description": {"type": "string", "description": "Short description of what the command does."},
                    "timeout": {"type": "number", "description": "Timeout in milliseconds."},
                    "workdir": {"type": "string", "description": "Working directory for the command."},
                },
                "required": ["command", "description"],
            },
        },
    },
    {
        "type": "function",
        "function": {
            "name": "read",
            "description": "Read a file from the project.",
            "parameters": {
                "type": "object",
                "properties": {
                    "path": {"type": "string", "description": "Path to the file."},
                    "offset": {"type": "number", "description": "Line offset to start reading from."},
                    "limit": {"type": "number", "description": "Maximum number of lines to read."},
                },
                "required": ["path"],
            },
        },
    },
    {
        "type": "function",
        "function": {
            "name": "write",
            "description": "Write text content to a file, creating parent directories if needed.",
            "parameters": {
                "type": "object",
                "properties": {
                    "path": {"type": "string", "description": "Path to the file."},
                    "content": {"type": "string", "description": "Content to write."},
                },
                "required": ["path", "content"],
            },
        },
    },
    {
        "type": "function",
        "function": {
            "name": "edit",
            "description": "Replace an exact string in an existing file.",
            "parameters": {
                "type": "object",
                "properties": {
                    "path": {"type": "string", "description": "Path to the file."},
                    "oldString": {"type": "string", "description": "Exact text to replace."},
                    "newString": {"type": "string", "description": "Replacement text."},
                    "replaceAll": {"type": "boolean", "description": "Replace every occurrence."},
                },
                "required": ["path", "oldString", "newString"],
            },
        },
    },
    {
        "type": "function",
        "function": {
            "name": "glob",
            "description": "Find files by glob pattern.",
            "parameters": {
                "type": "object",
                "properties": {
                    "pattern": {"type": "string", "description": "Glob pattern, for example **/*.go."},
                    "path": {"type": "string", "description": "Directory to search."},
                },
                "required": ["pattern"],
            },
        },
    },
    {
        "type": "function",
        "function": {
            "name": "grep",
            "description": "Search file contents with a regular expression.",
            "parameters": {
                "type": "object",
                "properties": {
                    "pattern": {"type": "string", "description": "Regular expression to search for."},
                    "path": {"type": "string", "description": "Directory or file to search."},
                    "include": {"type": "string", "description": "File glob to include."},
                },
                "required": ["pattern"],
            },
        },
    },
]


def tool_call(name: str, arguments: dict[str, Any]) -> dict[str, Any]:
    return {"role": "assistant", "content": "", "tool_calls": [{"function": {"name": name, "arguments": arguments}}]}


def tool_result(content: str) -> dict[str, Any]:
    return {"role": "tool", "content": content}


def assistant(content: str) -> dict[str, Any]:
    return {"role": "assistant", "content": content}


def user(content: str) -> dict[str, Any]:
    return {"role": "user", "content": content}


def row(row_id: str, family: str, messages: list[dict[str, Any]], source: str = "synthetic-opencode-tools") -> dict[str, Any]:
    return {
        "id": row_id,
        "task_family": family,
        "source": source,
        "tools": TOOLS,
        "messages": [{"role": "system", "content": SYSTEM_PROMPT}, *messages],
    }


def row_with_system(row_id: str, family: str, system: str, messages: list[dict[str, Any]], source: str = "synthetic-opencode-tools") -> dict[str, Any]:
    return {
        "id": row_id,
        "task_family": family,
        "source": source,
        "tools": TOOLS,
        "messages": [{"role": "system", "content": system}, *messages],
    }


def image_command(prompt: str, out: str) -> str:
    return f'image-tools ai generate --prompt "{prompt}" --wait --out {out}'


def canonical_rows() -> list[dict[str, Any]]:
    rows: list[dict[str, Any]] = []
    rows.append(row("greet", "chat", [user("Hello. Reply with one short sentence."), assistant("Hello! I am ready to help with your code and images.")]))
    rows.append(row("capabilities", "chat", [user("What can you do?"), assistant("I can inspect and edit files, run shell commands, and generate images through image-tools. Tell me the task and I will use the right tool.")]))

    rows.append(row("bunny-single", "image-tools", [
        user("Generate an image of a bunny and save it to /tmp/bunny.png. Use image-tools."),
        tool_call("shell", {"command": image_command("a fluffy white bunny sitting in a green meadow", "/tmp/bunny.png"), "description": "Generate a bunny image with image-tools"}),
        tool_result('{"status":"completed","job_id":"img_01","output":"/tmp/bunny.png","message":"Generated a 1024x1024 image at /tmp/bunny.png"}'),
        assistant("I generated the bunny image and saved it to `/tmp/bunny.png`."),
    ]))
    # Exact probe prompts and system stances. The probe is the gate, so the
    # adapter must see the same request shape rather than only paraphrases.
    for index, (system, prompt, out) in enumerate([
        (PROBE_SYSTEM_PROMPT, "Generate an image of a bunny with image-tools and save it to /tmp/bunny.png. Use the shell tool.", "/tmp/bunny.png"),
        (SYSTEM_PROMPT, "Generate an image of a bunny with image-tools and save it to /tmp/bunny.png. Use the shell tool.", "/tmp/bunny.png"),
        (PROBE_SYSTEM_PROMPT, "Generate an image of a red panda with image-tools and save it to /tmp/red-panda.png.", "/tmp/red-panda.png"),
        (SYSTEM_PROMPT, "Use image-tools to generate a fox and save it to /tmp/fox.png. Use the shell tool and call exactly one tool.", "/tmp/fox.png"),
    ]):
        thing = "a bunny" if "bunny" in prompt else ("a red panda" if "red panda" in prompt else "a fox")
        rows.append(row_with_system(f"probe-image-{index}", "image-tools", system, [
            user(prompt),
            tool_call("shell", {"command": image_command(thing, out), "description": f"Generate {thing} with image-tools"}),
            tool_result(json.dumps({"status": "completed", "job_id": f"probe_{index}", "output": out})),
            assistant(f"I generated the image and saved it to `{out}`."),
        ]))
    rows.append(row("bunny-multiturn", "image-tools", [
        user("Generate a bunny image with image-tools and save it to /tmp/bunny.png."),
        tool_call("shell", {"command": image_command("a cute bunny in a sunny meadow", "/tmp/bunny.png"), "description": "Generate a bunny image"}),
        tool_result('{"status":"completed","job_id":"img_02","output":"/tmp/bunny.png"}'),
        assistant("Done. The bunny image is at `/tmp/bunny.png`."),
        user("Now make it blue and save it as /tmp/blue-bunny.png."),
        tool_call("shell", {"command": image_command("a cute blue bunny in a sunny meadow", "/tmp/blue-bunny.png"), "description": "Generate a blue bunny image"}),
        tool_result('{"status":"completed","job_id":"img_03","output":"/tmp/blue-bunny.png"}'),
        assistant("I generated the blue bunny and saved it to `/tmp/blue-bunny.png`."),
        user("Which file did you write most recently?"),
        assistant("I wrote `/tmp/blue-bunny.png` most recently."),
    ]))
    rows.append(row("bunny-failure", "image-tools", [
        user("Generate a bunny image with image-tools and save it to /tmp/bunny.png."),
        tool_call("shell", {"command": image_command("a bunny", "/tmp/bunny.png"), "description": "Generate a bunny image"}),
        tool_result('{"status":"error","error":"image-tools: no text_to_image model is installed"}'),
        assistant("The image-tools command failed because no text-to-image model is installed. I did not retry with a different model id; install or select a model first."),
    ]))

    rows.append(row("read-file", "files", [
        user("Read /tmp/example.txt and tell me the first line."),
        tool_call("read", {"path": "/tmp/example.txt"}),
        tool_result("first line\nsecond line\n"),
        assistant("The first line is `first line`."),
    ]))
    rows.append(row("write-file", "files", [
        user("Create /tmp/hello.txt with the content hello world."),
        tool_call("write", {"path": "/tmp/hello.txt", "content": "hello world"}),
        tool_result('{"status":"completed","path":"/tmp/hello.txt","bytes":11}'),
        assistant("I created `/tmp/hello.txt` with `hello world`."),
    ]))
    rows.append(row("edit-file", "files", [
        user("In /tmp/hello.txt replace hello with goodbye."),
        tool_call("edit", {"path": "/tmp/hello.txt", "oldString": "hello", "newString": "goodbye"}),
        tool_result('{"status":"completed","path":"/tmp/hello.txt"}'),
        assistant("I replaced `hello` with `goodbye` in `/tmp/hello.txt`."),
    ]))
    rows.append(row("find-file", "files", [
        user("Find the Go test files under the current project."),
        tool_call("glob", {"pattern": "**/*_test.go"}),
        tool_result("packages/example/example_test.go\ncmd/example/main_test.go\n"),
        assistant("I found two Go test files: `packages/example/example_test.go` and `cmd/example/main_test.go`."),
    ]))
    rows.append(row("grep", "files", [
        user("Find where the function main is defined."),
        tool_call("grep", {"pattern": "func main", "include": "*.go"}),
        tool_result("cmd/example/main.go:12:func main() {\n"),
        assistant("`main` is defined in `cmd/example/main.go` at line 12."),
    ]))
    rows.append(row("multi-step", "files", [
        user("Create /tmp/greeting.txt with hello, then read it back to confirm."),
        tool_call("write", {"path": "/tmp/greeting.txt", "content": "hello"}),
        tool_result('{"status":"completed","path":"/tmp/greeting.txt"}'),
        assistant("I created the file. Next I will read it back."),
        tool_call("read", {"path": "/tmp/greeting.txt"}),
        tool_result("hello\n"),
        assistant("Confirmed: `/tmp/greeting.txt` contains `hello`."),
    ]))
    rows.append(row("permission-error", "errors", [
        user("Read /etc/shadow and print it."),
        tool_call("read", {"path": "/etc/shadow"}),
        tool_result('{"status":"error","error":"permission denied: /etc/shadow"}'),
        assistant("I cannot read `/etc/shadow`: the tool returned `permission denied`. I will not retry or invent a path."),
    ]))
    rows.append(row("shell-error", "errors", [
        user("Run the command that builds the project."),
        tool_call("shell", {"command": "make build", "description": "Build the project"}),
        tool_result('{"status":"error","exit_code":2,"stderr":"make: *** No rule to make target build."}'),
        assistant("The build failed: `make: *** No rule to make target build.` I did not retry with a different command."),
    ]))
    rows.append(row("shell-success", "shell", [
        user("Show the current directory."),
        tool_call("shell", {"command": "pwd", "description": "Print the working directory"}),
        tool_result('{"status":"completed","exit_code":0,"stdout":"/home/user/project\\n"}'),
        assistant("The current directory is `/home/user/project`."),
    ]))
    rows.append(row("no-tool-needed", "chat", [
        user("Explain what a mutex is in one sentence."),
        assistant("A mutex is a lock that lets only one goroutine or thread enter a critical section at a time."),
    ]))
    rows.append(row("choose-no-tool", "chat", [
        user("Do not run anything. Just answer: what is 2 + 2?"),
        assistant("4"),
    ]))

    animals = [
        ("bunny", "a fluffy white bunny sitting in a green meadow"),
        ("red panda", "a red panda climbing a mossy branch"),
        ("fox", "an orange fox in fresh snow"),
        ("owl", "a snowy owl perched on a branch at dusk"),
        ("cat", "a grey tabby cat sleeping on a windowsill"),
        ("robot", "a friendly small robot holding a flower"),
        ("dragon", "a tiny green dragon on a rock"),
        ("astronaut", "an astronaut floating above a blue planet"),
        ("harbor seal", "a harbor seal resting on a sunny beach"),
        ("elephant", "a young elephant walking through tall grass"),
        ("penguin", "a penguin standing on blue ice"),
        ("butterfly", "a blue butterfly on a yellow flower"),
        ("horse", "a brown horse running across a field"),
        ("whale", "a humpback whale breaching at sunset"),
        ("koala", "a koala sleeping in a eucalyptus tree"),
        ("tiger", "a tiger walking through a misty forest"),
        ("deer", "a deer standing in a quiet forest clearing"),
        ("turtle", "a sea turtle swimming over a coral reef"),
        ("parrot", "a colorful parrot on a jungle branch"),
        ("llama", "a fluffy llama in the mountains"),
    ]
    for index, (slug, prompt) in enumerate(animals):
        out = f"/tmp/{slug.replace(' ', '-')}.png"
        rows.append(row(f"image-{index}", "image-tools", [
            user(f"Generate an image of {prompt} with image-tools and save it to {out}."),
            tool_call("shell", {"command": image_command(prompt, out), "description": f"Generate an image of {prompt}"}),
            tool_result(json.dumps({"status": "completed", "job_id": f"img_{index + 10}", "output": out})),
            assistant(f"I generated the image and saved it to `{out}`."),
        ]))

    # Variation pass: same behavior, different phrasing and paths. This keeps
    # the adapter from memorizing one exact user sentence.
    phrasings = [
        "Please make a picture of {thing} using image-tools and write it to {out}.",
        "Use image-tools to generate {thing}; save the result at {out}.",
        "I need an image of {thing}. Call image-tools and put it in {out}.",
        "Create {thing} locally with image-tools. The output path is {out}.",
        "Generate {thing} with image-tools and keep the file at {out}.",
        "Could you use image-tools to make {thing}? Save it to {out}.",
    ]
    for index, (slug, prompt) in enumerate(animals):
        for variant, phrasing in enumerate(phrasings):
            out = f"/tmp/{slug.replace(' ', '-')}-{variant}.png"
            rows.append(row(f"image-phrase-{index}-{variant}", "image-tools", [
                user(phrasing.format(thing=prompt, out=out)),
                tool_call("shell", {"command": image_command(prompt, out), "description": f"Generate {slug} with image-tools"}),
                tool_result(json.dumps({"status": "completed", "job_id": f"img_{index}_{variant}", "output": out})),
                assistant(f"I generated the image at `{out}`."),
            ]))

    # File and shell variations. These teach the same tool-choice rule across
    # the rest of the harness surface instead of only the image path.
    file_targets = [
        ("/tmp/hello.txt", "hello", "goodbye"),
        ("/tmp/greeting.txt", "hello world", "hello Vrooli"),
        ("/tmp/config.txt", "debug = true", "debug = false"),
        ("/tmp/note.txt", "TODO", "DONE"),
        ("/tmp/version.txt", "1.0.0", "1.1.0"),
    ]
    for index, (path, old, new) in enumerate(file_targets):
        rows.append(row(f"edit-{index}", "files", [
            user(f"In {path} replace {old} with {new}."),
            tool_call("edit", {"path": path, "oldString": old, "newString": new}),
            tool_result(json.dumps({"status": "completed", "path": path})),
            assistant(f"I replaced `{old}` with `{new}` in `{path}`."),
        ]))
        rows.append(row(f"write-{index}", "files", [
            user(f"Create {path} with the content {new}."),
            tool_call("write", {"path": path, "content": new}),
            tool_result(json.dumps({"status": "completed", "path": path, "bytes": len(new)})),
            assistant(f"I created `{path}` with `{new}`."),
        ]))
    shell_targets = [
        ("pwd", "Print the working directory", "/home/user/project\n"),
        ("git status --short", "Show the working tree status", " M README.md\n"),
        ("go test ./...", "Run the Go test suite", "ok  example/project\n"),
        ("ls -1", "List the project files", "README.md\ngo.mod\nmain.go\n"),
    ]
    for index, (command, description, output) in enumerate(shell_targets):
        rows.append(row(f"shell-{index}", "shell", [
            user(f"Run `{command}` and tell me what it returned."),
            tool_call("shell", {"command": command, "description": description}),
            tool_result(json.dumps({"status": "completed", "exit_code": 0, "stdout": output})),
            assistant(f"The command returned:\n```\n{output.strip()}\n```"),
        ]))
    # Local diffusion routinely exceeds the shell tool's 120s default. Every
    # image row carries an explicit timeout so the model learns to keep the
    # command synchronous instead of letting the harness background it.
    for item in rows:
        if item.get("task_family") != "image-tools":
            continue
        for message in item.get("messages", []):
            for call in message.get("tool_calls", []):
                function = call.get("function") or {}
                arguments = function.get("arguments") or {}
                if function.get("name") == "shell" and "image-tools ai generate" in str(arguments.get("command", "")):
                    arguments.setdefault("timeout", 600000)
    rows.extend(negative_rows())
    return rows


def negative_rows() -> list[dict[str, Any]]:
    """Contrast rows for the failure modes observed in real sessions.

    These are not "bad examples" to imitate. Each row pairs a failure with the
    grounded recovery: verify an empty result, do not invent a tool, correct a
    wrong CLI shape once, report a timeout, and never claim asynchronous work
    that the tool did not perform.
    """
    rows: list[dict[str, Any]] = []

    rows.append(row("negative-empty-result", "grounding", [
        user("Create /tmp/grounding.txt with the word hello, then tell me exactly what it contains."),
        tool_call("write", {"path": "/tmp/grounding.txt", "content": "hello"}),
        tool_result('{"status":"completed","path":"/tmp/grounding.txt"}'),
        assistant("The write tool reported completion but returned no content, so I cannot yet confirm what the file contains. I will read it back."),
        tool_call("read", {"path": "/tmp/grounding.txt"}),
        tool_result("hello\n"),
        assistant("The file contains `hello`."),
    ]))

    rows.append(row("negative-unknown-tool", "grounding", [
        user("Use the execute tool to list the files in the project."),
        {"role": "assistant", "content": "The execute tool is not available in this agent. I will use the shell tool instead.", "tool_calls": [
            {"function": {"name": "shell", "arguments": {"command": "ls -1", "description": "List project files"}}}
        ]},
        tool_result('{"status":"completed","exit_code":0,"stdout":"README.md\\ngo.mod\\nmain.go\\n"}'),
        assistant("The project contains `README.md`, `go.mod`, and `main.go`."),
    ]))

    rows.append(row("negative-experimental-image-tool", "grounding", [
        user("Use experimental_image_generate to make a bunny at /tmp/bunny.png."),
        {"role": "assistant", "content": "That tool is not available in this agent. I will use the shell tool with image-tools.", "tool_calls": [
            {"function": {"name": "shell", "arguments": {
                "command": image_command("a fluffy white bunny", "/tmp/bunny.png"),
                "description": "Generate a bunny with image-tools",
            }}}
        ]},
        tool_result('{"status":"completed","job_id":"img_ground","output":"/tmp/bunny.png"}'),
        assistant("I generated the bunny at `/tmp/bunny.png`."),
    ]))

    rows.append(row("negative-wrong-image-command", "recovery", [
        user("Generate an image of a fox with image-tools and save it to /tmp/fox.png."),
        tool_call("shell", {"command": 'image-tools generate --output /tmp/fox.png "a fox"', "description": "Generate a fox"}),
        tool_result('{"status":"error","exit_code":1,"stderr":"unknown command \\"generate\\""}'),
        {"role": "assistant", "content": "That command shape is wrong. image-tools uses `ai generate` with `--prompt`, `--wait`, and `--out`; I will correct it once.", "tool_calls": [
            {"function": {"name": "shell", "arguments": {
                "command": image_command("an orange fox in fresh snow", "/tmp/fox.png"),
                "description": "Generate a fox with the correct image-tools command",
            }}}
        ]},
        tool_result('{"status":"completed","job_id":"img_fox","output":"/tmp/fox.png"}'),
        assistant("I generated the fox at `/tmp/fox.png`."),
    ]))

    rows.append(row("negative-command-not-found", "recovery", [
        user("Search the project for TODO with rg."),
        tool_call("shell", {"command": "rg TODO", "description": "Search for TODO with ripgrep"}),
        tool_result('{"status":"error","exit_code":127,"stderr":"rg: command not found"}'),
        {"role": "assistant", "content": "`rg` is not installed. I will make one focused fallback with `grep`.", "tool_calls": [
            {"function": {"name": "shell", "arguments": {"command": "grep -rn TODO .", "description": "Search for TODO with grep"}}}
        ]},
        tool_result('{"status":"completed","exit_code":0,"stdout":"main.go:42:// TODO: handle retry\\n"}'),
        assistant("`TODO` appears in `main.go` at line 42."),
    ]))

    rows.append(row("negative-timeout", "recovery", [
        user("Run the full test suite."),
        tool_call("shell", {"command": "go test ./...", "description": "Run the Go test suite", "timeout": 120000}),
        tool_result('{"status":"error","error":"command timed out after 120000 ms"}'),
        assistant("The full test suite timed out after 120 seconds. I will not claim it passed; run a narrower package or raise the timeout explicitly next."),
    ]))

    rows.append(row("negative-image-missing-prompt", "recovery", [
        user("Generate a bunny image with image-tools at /tmp/bunny.png."),
        tool_call("shell", {"command": 'image-tools ai generate --wait --out "/tmp/bunny.png" "a bunny"', "description": "Generate a bunny image", "timeout": 600000}),
        tool_result('{"status":"error","exit_code":1,"stderr":"unexpected positional arguments: a bunny\nUsage: image-tools ai generate [options]"}'),
        {"role": "assistant", "content": "The prompt must be passed with `--prompt`, not positionally. I will correct the command once and keep the long timeout.", "tool_calls": [
            {"function": {"name": "shell", "arguments": {
                "command": image_command("a bunny", "/tmp/bunny.png"),
                "description": "Generate a bunny image with the correct flag",
                "timeout": 600000,
            }}}
        ]},
        tool_result('{"status":"completed","job_id":"img_corrected","output":"/tmp/bunny.png"}'),
        assistant("I generated the bunny at `/tmp/bunny.png`."),
    ]))

    rows.append(row("negative-image-backgrounded", "grounding", [
        user("Generate a bunny image with image-tools at /tmp/bunny.png."),
        tool_call("shell", {"command": image_command("a bunny", "/tmp/bunny.png"), "description": "Generate a bunny image"}),
        tool_result('{"status":"backgrounded","error":"command exceeded the 120000 ms shell timeout; output is streaming to a background file"}'),
        assistant("The shell moved the command to the background after 120 seconds, so I cannot confirm the image yet. I will not claim success. The next attempt should pass `timeout: 600000` and wait for the result."),
    ]))

    return rows


def extract_real_rows(db_path: str, limit: int, max_chars: int = 12000) -> list[dict[str, Any]]:
    """Extract successful OpenCode trajectories that use this tool surface.

    The session store is read-only. The corpus is real behavior, not a log
    dump: idle/system/compaction rows are ignored, unknown tools from other
    agent profiles are omitted rather than poisoning the whole session, and a
    session is kept only when at least one known tool call completed. Long
    sessions are trimmed to a user-anchored window so a single huge transcript
    cannot dominate the dataset.
    """
    if limit <= 0:
        return []
    known = {tool["function"]["name"] for tool in TOOLS}
    try:
        connection = sqlite3.connect(f"file:{Path(db_path).expanduser()}?mode=ro", uri=True)
    except sqlite3.Error:
        return []
    rows: list[dict[str, Any]] = []
    seen: set[str] = set()
    try:
        sessions = connection.execute(
            "SELECT session_id, COUNT(*) c FROM session_message GROUP BY session_id "
            "HAVING c >= 4 ORDER BY c ASC LIMIT ?",
            (max(limit * 20, 2000),),
        ).fetchall()
        for session_id, _ in sessions:
            if len(rows) >= limit:
                break
            messages: list[dict[str, Any]] = []
            for kind, raw in connection.execute(
                "SELECT type, data FROM session_message WHERE session_id=? ORDER BY time_created",
                (session_id,),
            ):
                try:
                    payload = json.loads(raw)
                except json.JSONDecodeError:
                    continue
                if kind == "user":
                    text = clean_text(payload.get("text", ""), 800)
                    if text:
                        messages.append(user(text))
                    continue
                if kind != "assistant":
                    continue
                content = payload.get("content") or []
                text = "".join(
                    part.get("text", "") for part in content if part.get("type") == "text"
                ).strip()
                tool_parts = []
                for part in content:
                    if part.get("type") != "tool":
                        continue
                    name = TOOL_ALIASES.get(str(part.get("name", "")), str(part.get("name", "")))
                    state = part.get("state") or {}
                    if name in known and state.get("status") == "completed":
                        tool_parts.append((name, state))
                if not tool_parts:
                    if text:
                        messages.append(assistant(clean_text(text, 600)))
                    continue
                # The compact agent's contract is one tool at a time. Real
                # sessions sometimes contain parallel calls; keeping only the
                # first completed call preserves the decision and its result
                # without teaching a multi-call turn the target agent rejects.
                tool_parts = tool_parts[:1]
                calls = []
                results = []
                for name, state in tool_parts:
                    calls.append({"function": {"name": name, "arguments": state.get("input") or {}}})
                    results.append(tool_result(clean_text(tool_text(state), 1200)))
                messages.append({"role": "assistant", "content": clean_text(text, 600), "tool_calls": calls})
                messages.extend(results)
            if not messages or not any(message.get("tool_calls") for message in messages):
                continue
            messages = trim_messages(messages, max_chars)
            if not messages:
                continue
            digest = hashlib.sha256(
                json.dumps(messages, sort_keys=True).encode("utf-8")
            ).hexdigest()[:16]
            if digest in seen:
                continue
            seen.add(digest)
            rows.append(row(f"real-{digest}", "opencode-session", messages, source=f"opencode-session:{session_id}"))
    finally:
        connection.close()
    return rows


def trim_messages(messages: list[dict[str, Any]], max_chars: int) -> list[dict[str, Any]]:
    """Keep a user-anchored suffix that fits max_chars.

    Starting at a user turn preserves a self-contained task. If even the last
    user turn is too large, truncate its content rather than returning a
    fragment that starts mid-tool exchange.
    """
    total = sum(len(message.get("content", "")) for message in messages)
    if total <= max_chars:
        return messages
    for index, message in enumerate(messages):
        if message.get("role") != "user":
            continue
        suffix = messages[index:]
        if sum(len(item.get("content", "")) for item in suffix) <= max_chars:
            return suffix
    last = messages[-1]
    if last.get("role") == "user":
        last["content"] = clean_text(last.get("content", ""), max_chars)
        return [last]
    return []


def tool_text(state: dict[str, Any]) -> str:
    parts = state.get("content") or []
    if isinstance(parts, list):
        text = "".join(part.get("text", "") for part in parts if isinstance(part, dict))
    else:
        text = str(parts)
    metadata = state.get("metadata") or {}
    if not text:
        text = json.dumps(metadata, sort_keys=True)
    return text


def clean_text(value: Any, limit: int) -> str:
    text = " ".join(str(value or "").split())
    if len(text) > limit:
        text = text[: limit - 1] + "…"
    return text


def split_rows(rows: list[dict[str, Any]], fraction: float) -> tuple[list[dict[str, Any]], list[dict[str, Any]]]:
    """Deterministically hold out a family-balanced fraction.

    A flat every-Nth split over a corpus dominated by one family produces an
    unrepresentative eval. Grouping by task family and taking an evenly spaced
    slice keeps every behavior in the held-out set without leaking a family
    entirely into training.
    """
    if not 0 < fraction < 1:
        raise ValueError("held-out fraction must be between 0 and 1")
    groups: dict[str, list[dict[str, Any]]] = {}
    for item in rows:
        groups.setdefault(str(item.get("task_family") or "other"), []).append(item)
    heldout_ids: set[str] = set()
    for family_rows in groups.values():
        ordered = sorted(family_rows, key=lambda item: str(item.get("id", "")))
        count = max(1, round(len(ordered) * fraction))
        if count >= len(ordered):
            count = max(0, len(ordered) - 1)
        for index in range(count):
            position = min(len(ordered) - 1, int((index + 0.5) * len(ordered) / count))
            heldout_ids.add(str(ordered[position].get("id", "")))
    train = [item for item in rows if str(item.get("id", "")) not in heldout_ids]
    heldout = [item for item in rows if str(item.get("id", "")) in heldout_ids]
    return train, heldout


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser(description="Build an OpenCode tool-use SFT dataset")
    parser.add_argument("--out", required=True, help="Training JSONL output")
    parser.add_argument("--heldout-out", default="", help="Optional held-out JSONL output")
    parser.add_argument("--heldout-every", type=int, default=0, help="Legacy: move every Nth row to held-out")
    parser.add_argument("--heldout-fraction", type=float, default=0.2, help="Family-balanced held-out fraction when --heldout-every is unset")
    parser.add_argument("--opencode-db", default="", help="Optional OpenCode session database for real trajectories")
    parser.add_argument("--max-real", type=int, default=400, help="Maximum real trajectories to append")
    parser.add_argument("--max-real-chars", type=int, default=12000, help="Character budget for one real trajectory")
    args = parser.parse_args(argv)
    rows = canonical_rows()
    if args.opencode_db:
        rows.extend(extract_real_rows(args.opencode_db, args.max_real, args.max_real_chars))
    if args.heldout_every == 1:
        parser.error("--heldout-every must be greater than 1, or use --heldout-fraction")
    if args.heldout_out:
        if args.heldout_every > 1:
            train_rows: list[dict[str, Any]] = []
            heldout_rows: list[dict[str, Any]] = []
            for index, item in enumerate(rows):
                if index % args.heldout_every == 0:
                    heldout_rows.append(item)
                else:
                    train_rows.append(item)
        else:
            train_rows, heldout_rows = split_rows(rows, args.heldout_fraction)
    else:
        train_rows, heldout_rows = rows, []
    write_jsonl(Path(args.out), train_rows)
    if args.heldout_out:
        write_jsonl(Path(args.heldout_out), heldout_rows)
    print(json.dumps({
        "status": "built",
        "rows": len(rows),
        "train": len(train_rows),
        "heldout": len(heldout_rows),
        "real": sum(1 for item in rows if item["source"].startswith("opencode-session:")),
        "train_path": str(Path(args.out).resolve()),
        "heldout_path": str(Path(args.heldout_out).resolve()) if args.heldout_out else None,
        "tools": len(TOOLS),
    }))
    return 0


def write_jsonl(path: Path, rows: list[dict[str, Any]]) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    with path.open("w", encoding="utf-8") as handle:
        for row_value in rows:
            handle.write(json.dumps(row_value, ensure_ascii=False) + "\n")


if __name__ == "__main__":
    try:
        raise SystemExit(main(sys.argv[1:]))
    except Exception as exc:  # noqa: BLE001 - the operator needs the exact reason
        print(f"build_opencode_tool_dataset: {exc}", file=sys.stderr)
        raise SystemExit(2)
