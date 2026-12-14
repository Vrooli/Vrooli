"""Resolve local executables before the recovery tests isolate HOME."""
import os
from pathlib import Path

AGENTS = {
    "WC_TEST_CLAUDE_BINARY": "claude",
    "WC_TEST_CODEX_EXECUTABLE": "codex",
    "WC_TEST_GROK_BINARY": "grok",
    "WC_TEST_OPENCODE_BINARY": "opencode",
}


def executable(path):
    return (path.is_absolute() and path.is_file() and os.access(path, os.X_OK)
            and path.resolve().name != "vrooli-agent-launcher")


def browser_choices(default):
    yield default
    # Playwright's expected revision may be absent on a shared build host.
    # Restrict fallback to installed Linux shells in the same browser cache.
    cache = default.parents[2] if len(default.parents) > 2 else None
    if cache and default.parents[1].name.startswith("chromium-"):
        shells = cache.glob("chromium_headless_shell-*/chrome-linux/headless_shell")
        for shell in sorted(shells, key=lambda p: p.parents[1].name.split("-")[-1].zfill(10), reverse=True):
            yield shell


def native_tools(env, default_browser, *, agents=True):
    directories = [Path(part) for part in env.get("PATH", "").split(os.pathsep) if os.path.isabs(part)]
    tools, errors = {}, []
    required = dict(AGENTS) if agents else {}
    required["CHROME_BIN"] = "chromium"
    for key, name in required.items():
        if key in env:
            choices = [Path(env[key])]
        elif key == "CHROME_BIN":
            choices = browser_choices(Path(default_browser))
        else:
            choices = (directory / name for directory in directories)
        selected = next((path for path in choices if executable(path)), None)
        if selected is None:
            errors.append(f"{key}: set an absolute executable path to {name} outside the launcher shims")
        else:
            tools[key] = str(selected)
    if errors:
        raise ValueError("\n".join(errors))
    return tools
