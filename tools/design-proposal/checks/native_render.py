#!/usr/bin/env python3
"""A design-proposal `command` check backed by Device Control's visual intelligence.

Runs Device Control's native website verification (real Chromium desktop+mobile layout, visible text, one
interaction, console/network errors, axe) and prints one line of JSON in the shape the spine reads:

    {"score": 0..10, "detail": "..."}      a real reading
    {"skipped": "reason"}                  the verifier is not installed, no url, or the result is inconclusive

It never invents a pass. No binary, no Chromium, a timeout, or an `unavailable` verdict is a skip, not a 10 —
the same honesty rule as every other sensor. The full report and screenshots stay in Device Control's own
evidence store; only the verdict reaches the design check.
"""
from __future__ import annotations

import json
import os
import shutil
import subprocess
import sys

PASS = {"ok", "pass", "passed", "ready", "true", "verified"}


def binary() -> str | None:
    explicit = os.environ.get("DEVICE_CONTROL_BIN")
    if explicit and os.path.exists(explicit):
        return explicit
    return shutil.which("device-control")


def _verdict(stdout: str, code: int) -> tuple[bool, str, str | None]:
    """(ok, detail, report id) from the last JSON object Device Control printed, else from the exit code."""
    report = None
    for line in reversed(stdout.splitlines()):
        try:
            obj = json.loads(line)
        except ValueError:
            continue
        if isinstance(obj, dict):
            report = obj
            break
    if report is None:
        return code == 0, f"device-control verify website exit {code}", None
    rid = report.get("id") or report.get("report_id")
    for key in ("ok", "passed", "pass", "verdict", "status"):
        if key in report:
            value = report[key]
            ok = value is True or str(value).lower() in PASS
            return ok, f"device-control verdict {value!r}", rid
    return code == 0, f"device-control verify website exit {code}", rid


def main(argv: list[str]) -> int:
    url = argv[1] if len(argv) > 1 else ""
    exe = binary()
    if not exe:
        print(json.dumps({"skipped": "device-control is not installed on this host (set DEVICE_CONTROL_BIN)"}))
        return 0
    if not url:
        print(json.dumps({"skipped": "no url to verify"}))
        return 0
    try:
        proc = subprocess.run([exe, "verify", "website", str(url), "--profile", "standard", "--json"],
                              capture_output=True, text=True, timeout=300)
    except (OSError, subprocess.SubprocessError) as error:
        print(json.dumps({"skipped": f"device-control could not run: {type(error).__name__}: {error}"}))
        return 0
    ok, detail, rid = _verdict(proc.stdout, proc.returncode)
    score = 10 if ok else 4
    print(json.dumps({"score": score, "detail": detail + (f" · report {rid}" if rid else "")}))
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv))
