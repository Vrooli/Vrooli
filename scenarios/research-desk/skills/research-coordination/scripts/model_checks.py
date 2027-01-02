#!/usr/bin/env python3
"""Run a topic model's Reach checks with a tool, keep a receipt, and append the `check` reading.

Usage:
  model_checks.py run [--home H] --topic T [--check C] [--target X] [--timeout S] [--json]

  model_checks.py handoff --commission ID --topic T --ws W --check C [--check C ...] [--json]

  model_checks.py verify-handoff --commission ID --topic T --ws CONSUMER --packet-sha256 HASH [--json]

Verify-handoff reads the frozen dependencies and their latest verified releases without running checks.
Handoff checks the selected prerequisites against the frozen plan before child settlement.
It writes new receipts. Only exit 0 means every target passed and its latest receipt verified.
Exit 1 holds the handoff. Exit 2 means usage or contract error. This does not close a workstream.

Each selected check of MODEL.json is taken for each of its targets (or the one `--target`):
- A check with a `results` rule is evaluated from recorded results: the rule's shape is the schema's
  `checks[].results` description (references/model.schema.json); `check_rule` judges it and `evaluate`
  applies it. A blank or unreadable cell, a target with no rows or paths, or fewer than `min_rows` rows
  is unknown, not a failure.
- A check with a `command` runs it under `bash -c` in the topic folder, `<target>` replaced by the
  shell-quoted target. Exit 0 passes (1), any other exit fails (0), except exit 75 (the check could not
  run here, such as a missing device), 126 or 127 (no such command) and a timeout: those leave it
  unknown. A command still holding another `<placeholder>` or prose is refused before it runs.
- A check with neither is reported as having no command.

Passing commands can print one JSON object with verified_inputs_sha256 mapping
topic-relative file paths to their digests. Receipt verification rechecks those
exact bytes before releasing consumers, without executing the command again.

Commands that exit 75 may print a JSON object with a non-empty top-level `unknown` string. When
present, the receipt keeps that source-owned reason in `detail.unknown`; other exit-75 checks
retain the generic unavailable reason. The exit code still determines unknown status.

Every evaluation writes `<topic>/model/receipts/check-<check>-<target>-<stamp>.json` (schema
`research-desk.check-receipt/v1`) and, when the value is known, appends a `check` reading (good, judge
`checks`, source `checks` -> the receipt) through model.py's validation. Unknown appends nothing. For run, exit 0
when every selected check gave a known value, 1 when any is unknown or refused, 2 on bad usage.
"""

from __future__ import annotations

import argparse
import csv
import datetime as dt
import glob
import hashlib
import io
import json
import os
import re
import shlex
import shutil
import stat
import statistics
import subprocess
import sys
import tempfile
import time
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from research_model.quantities import receipt_time
import model  # noqa: E402
import result_contract  # noqa: E402
from research_model.status import write_atomic  # noqa: E402

RECEIPT_SCHEMA = "research-desk.check-receipt/v1"
PLACEHOLDER = re.compile(r"<[^<>\s]+>")
EXIT_UNRUN = 75  # EX_TEMPFAIL: the check could not run here
EXIT_ERROR = (126, 127)
TRUE = {"true", "1", "yes", "pass", "passed", "ok", "success", "succeeded"}
FALSE = {"false", "0", "no", "fail", "failed", "error"}
STATS = {"median": statistics.median, "mean": statistics.fmean, "min": min, "max": max}
TAIL = 4000
DEFAULT_TIMEOUT = 3600
MAX_CHILD_RECEIPT_BYTES = 1024 * 1024
TEST_GENIE_WAIT = re.compile(
    r"(?m)^\s*(test-genie runs wait --json(?: --timeout(?:=|\s)(\d+))? ([a-z0-9][a-z0-9-]*) ([A-Za-z0-9][A-Za-z0-9-]*))\s*$"
)
TEST_GENIE_ACCEPTED = re.compile(r"(?im)^\s*(?:▶\s*)?run\s+[A-Za-z0-9-]+\s+started\b")


def structured_unknown(stdout: str) -> str | None:
    """Read an optional owner-provided reason without changing exit-code semantics."""
    try:
        result = json.loads(stdout)
    except (json.JSONDecodeError, TypeError):
        return None
    if not isinstance(result, dict):
        return None
    reason = result.get("unknown")
    if not isinstance(reason, str) or not reason.strip():
        return None
    return reason.strip()[:1000]


class Unknown(Exception):
    """The evaluation cannot give 1 or 0; the message says why."""


def read_rows(path: Path) -> list[dict]:
    text = path.read_text(encoding="utf-8-sig")
    if path.suffix == ".csv":
        return list(csv.DictReader(io.StringIO(text)))
    if path.suffix == ".jsonl":
        return [json.loads(line) for line in text.splitlines() if line.strip()]
    data = json.loads(text)
    rows = data.get("rows") if isinstance(data, dict) else data
    if not isinstance(rows, list):
        raise Unknown(f"{path} holds no list of rows")
    return rows


def truth(value) -> int:
    text = str(value).strip().lower()
    if text in TRUE:
        return 1
    if text in FALSE:
        return 0
    raise Unknown(f"{value!r} is neither true nor false")


def number(value) -> float:
    try:
        return float(value)
    except (TypeError, ValueError):
        raise Unknown(f"{value!r} is not a number") from None


def matches(row: dict, where: dict) -> bool:
    return all(str(row.get(k, "")).strip() == str(v) for k, v in where.items())


def candidates(topic_dir: Path, pattern: str) -> list[Path]:
    """Files matching the glob, newest first by modification time."""
    base = Path(pattern) if os.path.isabs(pattern) else topic_dir / pattern
    found = [Path(p) for p in glob.glob(str(base)) if Path(p).is_file()]
    if not found:
        raise Unknown(f"no results file matches {pattern}")
    return sorted(found, key=lambda p: (p.stat().st_mtime, str(p)), reverse=True)


def stamp(path: Path) -> dict:
    data = path.read_bytes()
    return {"path": str(path), "sha256": hashlib.sha256(data).hexdigest(),
            "modified_at": model.iso(dt.datetime.fromtimestamp(path.stat().st_mtime, dt.timezone.utc))}


PATH_PART = re.compile(r"""\.?([A-Za-z0-9_-]+)|\[(\d+)\]|\["([^"]*)"\]|\['([^']*)'\]""")


def lookup(data, path: str):
    """The value at a dot/bracket path (`tiers.provider_direct.part_recall.rate`, `by_group["G0"].n`, `rows[0]`)."""
    at, pos = data, 0
    while pos < len(path):
        part = PATH_PART.match(path, pos)
        if not part or part.end() == pos:
            raise ValueError(f"bad path {path!r} at {pos}")
        name, index, quoted, single = part.groups()
        key = int(index) if index is not None else next(k for k in (name, quoted, single) if k is not None)
        if isinstance(key, int) and isinstance(at, list) and key < len(at):
            at = at[key]
        elif isinstance(key, str) and isinstance(at, dict) and key in at:
            at = at[key]
        else:
            raise Unknown(f"{path} is not in the file")
        pos = part.end()
    return at


def judge(rows: list[dict], rule: dict) -> tuple[int, dict]:
    """1 or 0 for one group of rows, with the figures that decided it."""
    if "rate" in rule:
        rate = sum(truth(r.get(rule["rate"])) for r in rows) / len(rows)
        return int(rate >= float(rule["min"])), {"rows": len(rows), "rate": round(rate, 4), "min": rule["min"]}
    stat = STATS[rule.get("stat", "median")]
    column = rule["column"]
    if "below" in rule:
        value = stat([number(r.get(column)) for r in rows])
        return int(value < float(rule["below"])), {"rows": len(rows), column: value, "below": rule["below"]}
    sides = {}
    for side in ("lower", "than"):
        chosen = [r for r in rows if matches(r, rule[side])]
        if not chosen:
            raise Unknown(f"no rows for {side} {rule[side]}")
        sides[side] = (len(chosen), stat([number(r.get(column)) for r in chosen]))
    return int(sides["lower"][1] < sides["than"][1]), {
        "column": column, "stat": rule.get("stat", "median"),
        "lower": {"where": rule["lower"], "rows": sides["lower"][0], "value": sides["lower"][1]},
        "than": {"where": rule["than"], "rows": sides["than"][0], "value": sides["than"][1]}}


def value_paths(spec: dict, target: str) -> list[str]:
    value = spec["value"]
    if isinstance(value, str):
        return [value.replace("<target>", target)]
    paths = value.get(target)
    if paths is None:
        raise Unknown(f"the rule names no value for target {target!r}")
    return [paths] if isinstance(paths, str) else list(paths)


def compare(found, spec: dict) -> int:
    if "equals" in spec:
        return int(found == spec["equals"])
    found = number(found)
    return int(found >= float(spec["min"])) if "min" in spec else int(found <= float(spec["max"]))


def evaluate_value(topic_dir: Path, spec: dict, target: str, out: dict) -> None:
    """Summary-value rule: the newest file in which every path the target needs is present."""
    paths, missing = value_paths(spec, target), []
    for path in candidates(topic_dir, spec["files"]):
        try:
            data = json.loads(path.read_text(encoding="utf-8-sig"))
            found = {p: lookup(data, p) for p in paths}
        except (Unknown, ValueError, OSError) as exc:
            missing.append(f"{path.name}: {exc}")
            continue
        out["files"].append(stamp(path))
        verdicts = {p: compare(v, spec) for p, v in found.items()}
        bound = {k: spec[k] for k in ("min", "max", "equals") if k in spec}
        out["detail"] = {"values": {p: {"value": found[p], **bound, "pass": bool(v)} for p, v in verdicts.items()}}
        out["value"] = int(all(verdicts.values()))
        return
    raise Unknown("no matching file holds " + ", ".join(paths) + (f" ({'; '.join(missing[:3])})" if missing else ""))


def evaluate_rows(topic_dir: Path, spec: dict, target: str, out: dict) -> None:
    """Row rule: the newest file that has rows for this target (so a newer file about another target never
    hides this one's result)."""
    where = {k: str(v).replace("<target>", target) for k, v in (spec.get("where") or {}).items()}
    rows, path = [], None
    for candidate in candidates(topic_dir, spec["files"]):
        try:
            rows = [r for r in read_rows(candidate) if isinstance(r, dict) and matches(r, where)]
        except (Unknown, ValueError, OSError, csv.Error):
            continue
        if rows:
            path = candidate
            break
    if path is None:
        raise Unknown(f"no file matching {spec['files']} has rows for {where}")
    out["files"].append(stamp(path))
    if len(rows) < int(spec.get("min_rows", 1)):
        raise Unknown(f"{len(rows)} rows match {where} in {path.name}; at least {spec.get('min_rows', 1)} needed")
    column = spec.get("version_column")
    versions = sorted({str(r.get(column, "")).strip() for r in rows}) if column else []
    if len(versions) == 1 and versions[0]:
        out["version"] = versions[0]
    groups = {}
    for r in rows:
        groups.setdefault(str(r.get(spec["each"], "")) if spec.get("each") else "all", []).append(r)
    results = {name: judge(group, spec) for name, group in sorted(groups.items())}
    out["detail"] = {"where": where, "groups": {name: d for name, (_, d) in results.items()}}
    out["value"] = int(all(v for v, _ in results.values()))


def evaluate(topic_dir: Path, spec: dict, target: str) -> dict:
    """Evaluate a results rule for one target: value 1, 0 or None, with the file read and the figures."""
    out = {"value": None, "files": [], "detail": {}}
    try:
        (evaluate_value if "value" in spec else evaluate_rows)(topic_dir, spec, target, out)
    except Unknown as exc:
        out["value"] = None
        out["detail"]["unknown"] = str(exc)
    except (OSError, ValueError, KeyError) as exc:
        out["value"] = None
        out["detail"]["unknown"] = f"{type(exc).__name__}: {exc}"
    return out


def check_rule(spec: dict) -> list[str]:
    """Problems with a results rule's shape."""
    problems = []
    if not isinstance(spec.get("files"), str):
        problems.append("results needs files (a glob)")
    kinds = [k for k in ("rate", "column", "value") if k in spec]
    if len(kinds) != 1:
        return problems + ["results needs exactly one of rate, column or value"]
    if "value" in spec:
        value = spec["value"]
        ok = isinstance(value, str) and value or isinstance(value, dict) and value and all(
            isinstance(v, str) and v or isinstance(v, list) and v and all(isinstance(x, str) and x for x in v)
            for v in value.values())
        if not ok:
            problems.append("value must be a path, or an object mapping each target to a path or a list of paths")
        bounds = [k for k in ("min", "max", "equals") if k in spec]
        if len(bounds) != 1:
            problems.append("a value rule needs exactly one of min, max or equals")
        elif bounds[0] != "equals" and not isinstance(spec[bounds[0]], (int, float)):
            problems.append(f"{bounds[0]} must be a number")
        elif spec.keys() & {"where", "each", "min_rows", "version_column", "stat", "below", "lower", "than"}:
            problems.append("a value rule takes no row options (where, each, min_rows, version_column, stat, ...)")
    elif "rate" in spec:
        if not isinstance(spec.get("min"), (int, float)):
            problems.append("a rate rule needs min (a number)")
    else:
        if spec.get("stat", "median") not in STATS:
            problems.append(f"stat must be one of {sorted(STATS)}")
        if "below" not in spec and not (isinstance(spec.get("lower"), dict) and isinstance(spec.get("than"), dict)):
            problems.append("a column rule needs below, or lower and than")
    return problems


def command_line(command: str, target: str) -> str:
    return command.replace("<target>", shlex.quote(target))


def command_result_value(exit_code: object) -> int | None:
    """The canonical known command verdict; unavailable/error exits stay unknown."""
    if type(exit_code) is not int or exit_code in (*EXIT_ERROR, EXIT_UNRUN):
        return None
    return int(exit_code == 0)


def verified_inputs_current(topic_dir: Path, inputs: dict) -> bool:
    """Recheck only named local inputs. No command execution during admission."""
    if not isinstance(inputs, dict) or not inputs or len(inputs) > 256:
        return False
    root = topic_dir.resolve()
    try:
        for name, expected in inputs.items():
            if not isinstance(name, str) or not name or Path(name).is_absolute():
                return False
            path = root / name
            if path.resolve(strict=True) != path or not path.is_file():
                return False
            with path.open("rb") as stream:
                if hashlib.file_digest(stream, "sha256").hexdigest() != expected:
                    return False
    except (OSError, RuntimeError, ValueError):
        return False
    return True


def receipt_clock_matches(receipt: dict, recorded_at: dt.datetime) -> bool:
    # Older v1 receipts stored only whole seconds alongside the precise filename.
    return receipt.get("recorded_at") in (receipt_time(recorded_at), model.iso(recorded_at))


def run_command(topic_dir: Path, command: str, target: str, timeout: int, *, sandbox_topic: Path | None = None) -> dict:
    """Run a command check, optionally with filesystem writes confined to a private output directory.

    `sandbox_topic` is the topic whose commands are checking. In sandbox mode the
    topic and the rest of the filesystem are read-only; only this invocation's
    private output directory is writable. Callers must treat an unavailable
    sandbox as unknown and must never fall back to an unsandboxed run.
    """
    line = command_line(command, target)
    left = PLACEHOLDER.findall(line)
    out = {"value": None, "command": line, "detail": {}}
    if left:
        out["detail"]["refused"] = f"unbound placeholders {', '.join(sorted(set(left)))}: the command is not runnable as written"
        return out
    started, clock = dt.datetime.now(dt.timezone.utc), time.monotonic()
    output_dir = None

    def execute(argv: list[str], *, cwd: Path, timeout: int):
        if sandbox_topic is None:
            return subprocess.run(argv, cwd=cwd, capture_output=True, text=True, timeout=timeout, check=False)
        nonlocal output_dir
        if output_dir is None:
            output_dir = Path(tempfile.mkdtemp(prefix="research-check-output-"))
        topic = Path(sandbox_topic).expanduser().resolve(strict=True)
        output = output_dir.resolve(strict=True)
        sandbox = ["bwrap", "--die-with-parent", "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc",
                   "--bind", str(output), str(output), "--setenv", "HOME", str(output),
                   "--setenv", "TMPDIR", str(output), "--setenv", "TMP", str(output), "--setenv", "TEMP", str(output),
                   "--setenv", "VROOLI_CHECK_OUTPUT_DIR", str(output),
                   "--setenv", "XDG_CACHE_HOME", str(output / "cache"), "--setenv", "GOCACHE", str(output / "go-cache"),
                   "--ro-bind", str(topic), str(topic), "--chdir", str(cwd), "--"] + argv
        # The unique output directory is mounted at its existing absolute path.
        # Root is read-only, so commands cannot mutate the topic or any other
        # host path, including when they use hard-coded absolute paths.
        done = subprocess.run(sandbox, cwd=cwd, capture_output=True, text=True, timeout=timeout, check=False)
        if done.returncode != 0 and done.stderr.startswith("bwrap:"):
            raise OSError(done.stderr.strip()[:500])
        return done

    try:
        done = execute(["bash", "-c", line], cwd=topic_dir, timeout=timeout)
        code, stdout, stderr = done.returncode, done.stdout, done.stderr
        # Scenario test entry points can return success when Test Genie only
        # accepted a durable run. If the owner printed its canonical wait
        # command, admission is not a verdict: attach once to that exact run.
        # The handle is parsed as data and invoked as argv, never evaluated by
        # a shell. This keeps asynchronous checks honest without polling.
        output = stdout + "\n" + stderr
        match = TEST_GENIE_WAIT.search(output) if code == 0 else None
        if match:
            wait_line, requested_timeout, scenario, run_id = match.groups()
            remaining = max(1, timeout - (time.monotonic() - clock))
            wait_timeout = min(remaining, int(requested_timeout)) if requested_timeout else remaining
            wait_args = ["test-genie", "runs", "wait", "--json"]
            if requested_timeout:
                wait_args.append(f"--timeout={int(requested_timeout)}")
            wait_args.extend([scenario, run_id])
            out["detail"]["accepted_command"] = line
            out["detail"]["wait_command"] = wait_line
            try:
                waited = execute(wait_args, cwd=topic_dir, timeout=wait_timeout)
                code, stdout, stderr = waited.returncode, waited.stdout, waited.stderr
                out["detail"]["wait_exit_code"] = code
                # Provider unavailability is terminal but cannot establish
                # the target behavior. Keep it unknown instead of calling it
                # a regression or a pass.
                if "provider_unavailable" in stdout or "provider_unavailable" in stderr:
                    code = EXIT_UNRUN
            except subprocess.TimeoutExpired as exc:
                code, stdout, stderr = None, exc.stdout or "", exc.stderr or ""
                stdout, stderr = (s.decode(errors="replace") if isinstance(s, bytes) else s
                                  for s in (stdout, stderr))
                out["detail"]["unknown"] = "Test Genie run did not reach a terminal verdict before the check timeout"
        elif code == 0 and "test-genie" in output.lower() and TEST_GENIE_ACCEPTED.search(output):
            code = None
            out["detail"]["unknown"] = "Test Genie accepted a server-owned run but did not print a wait command"
    except FileNotFoundError as exc:
        if sandbox_topic is None:
            raise
        code, stdout, stderr = None, "", str(exc)
        out["detail"]["unknown"] = "filesystem sandbox is unavailable; check was not run"
        out["detail"]["isolation"] = {"state": "unavailable", "reason": "bwrap is unavailable"}
    except (OSError, subprocess.TimeoutExpired) as exc:
        if not isinstance(exc, subprocess.TimeoutExpired):
            if sandbox_topic is None:
                raise
            code, stdout, stderr = None, "", str(exc)
            out["detail"]["unknown"] = "filesystem sandbox could not be established; check was not run"
            out["detail"]["isolation"] = {"state": "unavailable", "reason": str(exc)[:500]}
        else:
            code, stdout, stderr = None, exc.stdout or "", exc.stderr or ""
            stdout, stderr = (s.decode(errors="replace") if isinstance(s, bytes) else s for s in (stdout, stderr))
    out.update(started_at=receipt_time(started), finished_at=receipt_time(dt.datetime.now(dt.timezone.utc)),
               wall_s=round(time.monotonic() - clock, 3), exit_code=code,
               stdout_tail=stdout[-TAIL:], stderr_tail=stderr[-TAIL:])
    if sandbox_topic is not None:
        if "isolation" not in out["detail"]:
            manifest = []
            try:
                if output_dir:
                    for path in sorted(output_dir.rglob("*"), key=lambda item: str(item)):
                        if path.is_file() and not path.is_symlink():
                            digest, size = hashlib.sha256(), 0
                            with path.open("rb") as stream:
                                for chunk in iter(lambda: stream.read(1024 * 1024), b""):
                                    digest.update(chunk)
                                    size += len(chunk)
                            manifest.append({"path": str(path.relative_to(output_dir)), "bytes": size,
                                             "sha256": digest.hexdigest()})
                out["detail"]["isolation"] = {"state": "enforced", "output_dir": "private-per-check"}
                out["isolated_output"] = manifest
            except OSError as exc:
                code = None
                out["value"] = None
                out["exit_code"] = None
                out["detail"]["unknown"] = "private check output could not be hashed"
                out["detail"]["isolation"] = {"state": "output-hash-failed", "reason": str(exc)[:500]}
        if output_dir:
            try:
                shutil.rmtree(output_dir)
            except OSError as exc:
                out["detail"]["isolation"] = {"state": "cleanup-failed", "reason": str(exc)[:500]}
    if code is None:
        out["detail"].setdefault("unknown", f"timed out after {timeout} s")
    elif code == EXIT_UNRUN:
        out["detail"]["unknown"] = structured_unknown(stdout) or "exit 75: the check could not run here"
    elif code in EXIT_ERROR:
        out["detail"]["unknown"] = f"exit {code}: the command could not be started"
    else:
        out["value"] = command_result_value(code)
        if code == 0 and "verified_inputs_sha256" in stdout:
            try:
                payload = json.loads(stdout)
            except (ValueError, RecursionError):
                payload = None
            if isinstance(payload, dict) and "verified_inputs_sha256" in payload:
                inputs = payload["verified_inputs_sha256"]
                if verified_inputs_current(topic_dir, inputs):
                    out["verified_inputs_sha256"] = inputs
                else:
                    out["value"] = None
                    out["detail"]["unknown"] = "declared evidence inputs missing, changed or invalid"
    return out


def slug(text: str) -> str:
    return re.sub(r"[^a-z0-9]+", "-", text.lower()).strip("-")[:60] or "target"


def receipt_name(check_id: str, target: str, recorded_at: dt.datetime) -> str:
    stamp = recorded_at.strftime("%Y%m%dT%H%M%S%fZ")
    return f"check-{slug(check_id)}-{slug(target)}-{stamp}.json"


def record(topic: model.Topic, check: dict, target: str, method: str, result: dict, spec: dict | None) -> dict:
    """Write the receipt; append the reading when the value is known. Returns a summary row."""
    now = dt.datetime.now(dt.timezone.utc)
    receipts = topic.dir.resolve() / "receipts"
    receipts.mkdir(parents=True, exist_ok=True)
    path = receipts / receipt_name(check["id"], target, now)
    measured_at = result.get("finished_at") or max((f["modified_at"] for f in result.get("files", [])), default=None)
    receipt = {"schema": RECEIPT_SCHEMA, "topic": topic.name, "check": check["id"], "workstream": check["workstream"],
               "target": target, "method": method, "recorded_at": receipt_time(now), "measured_at": measured_at,
               "value": result["value"], "state": {1: "pass", 0: "fail"}.get(result["value"], "unknown"),
               "version": result.get("version"), "results": spec, **{k: v for k, v in result.items()
                                                                     if k not in ("value", "version")}}
    content = (json.dumps(receipt, indent=2, ensure_ascii=False) + "\n").encode("utf-8")
    path.write_bytes(content)
    row = {"check": check["id"], "target": target, "method": method, "value": result["value"], "receipt": str(path),
           "appended": False}
    reading = receipt_reading(receipt, path)
    if reading:
        reading["source"]["sha256"] = hashlib.sha256(content).hexdigest()
        row["sha256"] = reading["source"]["sha256"]
        errors = topic.reading_errors(reading)
        if errors:
            row["rejected"] = "; ".join(errors)
        else:
            model.append_line(topic.dir / "readings.jsonl", reading)
            row["appended"] = True
    row.update({k: v for k, v in result["detail"].items() if k in ("unknown", "refused")})
    return row


def receipt_reading(receipt: dict, path: Path) -> dict | None:
    """The `check` reading a receipt proves, or None when its value is unknown."""
    if receipt.get("schema") != RECEIPT_SCHEMA or receipt.get("value") not in (0, 1) or not receipt.get("measured_at"):
        return None
    row = {"at": receipt["measured_at"], "ws": receipt["workstream"], "reading": "good", "metric": "check",
           "value": receipt["value"], "unit": "pass", "check": receipt["check"], "target": receipt["target"],
           "judge": "checks"}
    if receipt.get("version"):
        row["version"] = receipt["version"]
    row["source"] = {"kind": "checks", "ref": str(path)}
    return row


def receipt_superseded(research: Path, topic_name: str, path: Path, check_id: str, target: str, *, as_of=None) -> bool:
    """Unknown runs also supersede a pass, even though they append no reading."""
    prefix = f"check-{slug(check_id)}-{slug(target)}-"
    for candidate in path.parent.glob(prefix + "*.json"):
        if candidate.name <= path.name or not re.fullmatch(r"\d{8}T\d{12}Z\.json", candidate.name[len(prefix):]):
            continue
        if as_of and candidate.name > receipt_name(check_id, target, as_of.astimezone(dt.timezone.utc)):
            continue
        newer = json.loads(_read_child_receipt_nofollow(research, topic_name, candidate.name),
                           object_pairs_hook=_unique_json_object)
        if (newer["check"], newer["target"]) == (check_id, target):
            return True
    return False


def current_command_pass(topic, check, row):
    """Replay receipt identity and declared dependencies without running commands."""

    source = row["source"]
    try:
        name = Path(source["ref"]).name
        if not name.startswith(f"check-{slug(row['check'])}-{slug(row['target'])}-"):
            return False
        path = topic.dir / "receipts" / name
        raw = _read_child_receipt_nofollow(topic.home, topic.name, name)
        if hashlib.sha256(raw).hexdigest() != source["sha256"]:
            return False
        receipt = json.loads(raw, object_pairs_hook=_unique_json_object)
        expected = receipt_reading(receipt, Path(source["ref"]))
        if not expected:
            return False
        expected["source"]["sha256"] = source["sha256"]
        return (expected == row and receipt["topic"] == topic.name
                and receipt["method"] == "command" and receipt["exit_code"] == 0 and receipt["state"] == "pass"
                and receipt["command"] == command_line(check["command"], row["target"])
                and not receipt_superseded(topic.home, topic.name, path, row["check"], row["target"])
                and ("verified_inputs_sha256" not in receipt or verified_inputs_current(
                    topic.dir.parent, receipt["verified_inputs_sha256"])))
    except (OSError, ValueError, KeyError, TypeError, AttributeError):
        return False


def verify_child_receipt(home: Path, request: dict) -> dict:
    """Verify one child-submitted receipt through the Research Model owner.

    The frozen result-contract snapshot supplies the gate semantics. The ref
    must resolve to one non-symlink receipt in that topic's canonical home,
    the exact bytes must match the child's digest, and the standard reading
    written by this module must still be the latest reading for the gate.
    This verifies receipt evidence only; it does not establish output artifact
    meaning or workstream conformance.
    """
    return _verify_receipt(home, request)


def _verify_receipt(home, request, *, review_end=None, as_of=None, expected_inputs=None):
    """Only closeout can request a second, independently checked historical receipt."""
    selector = {key: request.get(key) for key in ("check", "target", "ref")}

    def unknown(reason: str, state: str = "unknown") -> dict:
        return {**selector, "state": state, "reason": reason}

    try:
        raw_snapshot = request.get("contract_snapshot")
        if not isinstance(raw_snapshot, str):
            return unknown("frozen_contract_snapshot_unavailable")
        snapshot_bytes = raw_snapshot.encode("utf-8")
        snapshot = json.loads(snapshot_bytes, object_pairs_hook=_unique_json_object)
        if not isinstance(snapshot, dict) or result_contract.validate(snapshot):
            return unknown("frozen_contract_snapshot_invalid")
        revision = request.get("contract_revision_sha256")
        if revision != snapshot.get("revision_sha256"):
            return unknown("frozen_contract_revision_mismatch")
        topic_name = snapshot.get("topic")
        workstream = snapshot.get("workstream")
        check_id, target = request.get("check"), request.get("target")
        if (not isinstance(topic_name, str) or not topic_name or Path(topic_name).name != topic_name
                or topic_name in (".", "..") or not isinstance(workstream, str) or not workstream
                or not isinstance(check_id, str) or not check_id or not isinstance(target, str) or not target):
            return unknown("frozen_contract_gate_selector_invalid")
        gates = snapshot.get("quality_gates")
        if not isinstance(gates, dict) or gates.get("state") not in ("known", "unknown"):
            return unknown("frozen_contract_gates_unknown")
        # An unresolved sibling limits the aggregate, not the evidence for
        # this exact automated target. Never promote the aggregate here.
        if gates["state"] == "unknown" and not any(
                isinstance(other, dict) and other.get("id") != check_id
                and (other.get("state") == "unknown" or not other.get("targets"))
                for other in gates.get("checks", [])):
            return unknown("frozen_contract_gates_unknown")
        matches = [gate for gate in gates.get("checks", []) if isinstance(gate, dict) and gate.get("id") == check_id]
        if len(matches) != 1:
            return unknown("frozen_contract_check_missing_or_ambiguous")
        gate = matches[0]
        if gate.get("state") != "known" or target not in gate.get("targets", []):
            return unknown("frozen_contract_target_or_gate_unknown")
        method = gate.get("method")
        if not isinstance(method, dict) or method.get("kind") not in ("command", "results"):
            return unknown("frozen_contract_method_unsupported_or_manual")

        research = Path(home).expanduser().resolve(strict=True)
        topic_dir = research / "topics" / topic_name
        model_dir = topic_dir / "model"
        model_path = model_dir / "MODEL.json"
        receipt_dir = model_dir / "receipts"
        # Bind to the frozen revision, including all original references.
        expected_model_ref = str(Path("topics") / topic_name / "model" / "MODEL.json")
        source_model = snapshot.get("source_model")
        if not isinstance(source_model, dict) or source_model.get("path") != expected_model_ref:
            return unknown("frozen_contract_source_model_path_mismatch")
        if model_path.resolve(strict=True) != model_path:
            return unknown("canonical_model_path_uses_symlink")
        model_bytes = model_path.read_bytes()
        if not result_contract.matches_source(model_bytes, source_model.get("sha256")):
            return unknown("source_model_revision_is_not_current")
        topic = model.Topic(research, topic_name)
        model_checks = [item for item in topic.model.get("checks", []) if item.get("id") == check_id]
        if len(model_checks) != 1:
            return unknown("source_model_check_missing_or_ambiguous")
        model_check = model_checks[0]
        if (model_check.get("workstream") != workstream or target not in model_check.get("targets", [])
                or gate.get("name") != model_check.get("name") or gate.get("targets") != model_check.get("targets")):
            return unknown("source_model_gate_identity_mismatch")
        if method["kind"] == "command":
            expected_method = {"kind": "command", "command": model_check.get("command")}
            if not isinstance(expected_method["command"], str) or model_check.get("results"):
                return unknown("source_model_command_method_unavailable")
        else:
            expected_method = {"kind": "results", "rule": model_check.get("results")}
            if not isinstance(expected_method["rule"], dict) or model_check.get("command"):
                return unknown("source_model_results_method_unavailable")
            if check_rule(expected_method["rule"]):
                return unknown("source_model_results_rule_invalid")
        if method != expected_method:
            return unknown("frozen_contract_method_does_not_match_source_model")

        if receipt_dir.resolve(strict=True) != receipt_dir or not receipt_dir.is_dir():
            return unknown("canonical_receipt_home_unavailable_or_symlinked")
        ref = request.get("ref")
        if not isinstance(ref, str) or not Path(ref).is_absolute():
            return unknown("receipt_reference_is_not_an_absolute_canonical_path")
        path = Path(ref)
        if path.parent != receipt_dir or path.resolve(strict=True) != path:
            return unknown("receipt_reference_is_outside_canonical_home_or_uses_symlink")
        try:
            content = _read_child_receipt_nofollow(research, topic_name, path.name)
        except (OSError, ValueError) as exc:
            return unknown(f"canonical_receipt_unavailable_or_not_regular: {type(exc).__name__}")
        digest = hashlib.sha256(content).hexdigest()
        claimed_digest = request.get("sha256")
        if not isinstance(claimed_digest, str) or digest != claimed_digest:
            return unknown("submitted_receipt_digest_mismatch")
        receipt = json.loads(content, object_pairs_hook=_unique_json_object)
        if not isinstance(receipt, dict):
            return unknown("canonical_receipt_is_not_one_json_object")
        identity = {"topic": topic_name, "check": check_id, "workstream": workstream,
                    "target": target, "method": method["kind"]}
        if any(receipt.get(key) != value for key, value in identity.items()):
            return unknown("receipt_identity_does_not_match_frozen_gate")
        value = receipt.get("value")
        if type(value) is not int or value not in (0, 1) or receipt.get("state") != ("pass" if value else "fail"):
            return unknown("receipt_has_no_known_pass_or_fail_value")
        recorded_at = dt.datetime.strptime(path.name.removeprefix(
            f"check-{slug(check_id)}-{slug(target)}-"), "%Y%m%dT%H%M%S%fZ.json").replace(tzinfo=dt.timezone.utc)
        if path.name != receipt_name(check_id, target, recorded_at) or not receipt_clock_matches(receipt, recorded_at):
            return unknown("receipt_filename_or_clock_is_not_canonical")
        reading = receipt_reading(receipt, path)
        if reading is None:
            return unknown("receipt_reading_projection_unavailable")
        reading["source"]["sha256"] = digest
        measured_at = model.parse_time(reading["at"])
        # Isolation and input checks can finish after the command, across a clock
        # boundary. The command interval is checked below against the reading.
        if measured_at > recorded_at:
            return unknown("receipt_measurement_after_recording")

        # Only owner-produced readings with the exact receipt byte hash count.
        # The latest reading must still point to this receipt; a newer check
        # result supersedes it for the child query.
        matching_readings = [row for row in topic.readings if row.get("metric") == "check"
                             and row.get("check") == check_id and row.get("target") == target]
        if as_of:
            if recorded_at > as_of or not expected_inputs or receipt.get("verified_inputs_sha256") != expected_inputs:
                return unknown("historical_inputs_or_recording_time_do_not_match")
            matching_readings = [r for r in matching_readings if model.parse_time(r["at"]) <= as_of]
        if reading not in matching_readings:
            return unknown("canonical_receipt_reading_or_hash_not_persisted")
        if not matching_readings or matching_readings[-1] != reading:
            return unknown("canonical_receipt_was_superseded")

        if receipt_superseded(research, topic_name, path, check_id, target, as_of=as_of):
            return unknown("canonical_receipt_was_superseded")

        if method["kind"] == "command":
            if "verified_inputs_sha256" in receipt and not verified_inputs_current(
                    topic.dir.parent, receipt["verified_inputs_sha256"]):
                return unknown("command_receipt_inputs_changed")
            code = receipt.get("exit_code")
            command = command_line(expected_method["command"], target)
            started = receipt.get("started_at")
            try:
                started_at = model.parse_time(started)
            except (TypeError, ValueError):
                return unknown("command_receipt_start_time_unavailable")
            if (receipt.get("command") != command or command_result_value(code) != value
                    or receipt.get("finished_at") != reading["at"]
                    or started_at > measured_at):
                return unknown("command_receipt_does_not_match_frozen_check_execution", "invalid")
        else:
            if receipt.get("results") != expected_method["rule"]:
                return unknown("results_receipt_rule_does_not_match_frozen_check", "invalid")
            result = evaluate(topic.dir.parent, expected_method["rule"], target)
            if (result.get("value") != value or receipt.get("files") != result.get("files")
                    or result.get("value") is None
                    or reading["at"] != max((f["modified_at"] for f in result["files"]), default=None)):
                return unknown("results_receipt_inputs_or_verdict_changed")
        verified = {
            **selector, "state": "verified", "value": value,
            "result": "pass" if value else "fail", "measured_at": reading["at"],
            "sha256": digest, "contract_revision_sha256": revision,
        }
        # A fresh pass cannot prove when the outcome first held. Require
        # the last reading by the deadline, its original persisted digest,
        # matching inputs and no intervening failure or unknown by then.
        if review_end and value == 1 and measured_at > review_end and method["kind"] == "command":
            prior = next((r for r in reversed(matching_readings) if model.parse_time(r["at"]) <= review_end), None)
            if prior and receipt.get("verified_inputs_sha256"):
                source = prior.get("source") or {}
                original = _verify_receipt(home, dict(request, ref=source.get("ref"), sha256=source.get("sha256")),
                                           as_of=review_end, expected_inputs=receipt["verified_inputs_sha256"])
                if original["state"] == "verified" and original["result"] == "pass":
                    verified["original"] = original
        return verified
    except (OSError, ValueError, TypeError, KeyError, json.JSONDecodeError) as exc:
        return unknown(f"receipt_verification_unavailable: {type(exc).__name__}")


def _unique_json_object(pairs):
    value = {}
    for key, item in pairs:
        if key in value:
            raise ValueError(f"duplicate JSON key {key!r}")
        value[key] = item
    return value


def _read_child_receipt_nofollow(research: Path, topic_name: str, filename: str) -> bytes:
    """Open the canonical receipt by dirfd with O_NOFOLLOW at every owner boundary."""
    if not hasattr(os, "O_NOFOLLOW") or not hasattr(os, "O_DIRECTORY"):
        raise OSError("the platform cannot enforce no-follow receipt opens")
    flags = os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW
    directory_fd = os.open(research, flags)
    try:
        for component in ("topics", topic_name, "model", "receipts"):
            next_fd = os.open(component, flags, dir_fd=directory_fd)
            os.close(directory_fd)
            directory_fd = next_fd
        file_fd = os.open(filename, os.O_RDONLY | os.O_NOFOLLOW, dir_fd=directory_fd)
        try:
            info = os.fstat(file_fd)
            if not stat.S_ISREG(info.st_mode) or info.st_size > MAX_CHILD_RECEIPT_BYTES:
                raise OSError("receipt is not a bounded regular file")
            chunks = []
            total = 0
            while True:
                chunk = os.read(file_fd, 1024 * 1024)
                if not chunk:
                    break
                total += len(chunk)
                if total > MAX_CHILD_RECEIPT_BYTES:
                    raise OSError("receipt grew beyond the bounded size while reading")
                chunks.append(chunk)
            return b"".join(chunks)
        finally:
            os.close(file_fd)
    finally:
        os.close(directory_fd)


def selected(topic: model.Topic, check_id: str | None, target: str | None) -> list[tuple[dict, list[str]]]:
    checks = topic.model.get("checks", [])
    if check_id:
        checks = [c for c in checks if c["id"] == check_id]
        if not checks:
            raise model.UsageError(f"{topic.name}: no check {check_id}")
    out = []
    for c in checks:
        targets = c.get("targets", [])
        if target:
            if target not in targets:
                if check_id:
                    raise model.UsageError(f"{c['id']} has no target {target!r} (targets: {', '.join(targets)})")
                continue
            targets = [target]
        out.append((c, targets))
    return out


def cmd_run(home: Path, args) -> tuple[int, dict]:
    topic = model.Topic(home, args.topic)
    rows, code = [], 0
    for check, targets in selected(topic, args.check, args.target):
        spec = check.get("results") if isinstance(check.get("results"), dict) else None
        if spec is None and not check.get("command"):
            rows.append({"check": check["id"], "method": None, "value": None, "unknown": "no command or results"})
            code = 1
            continue
        for target in targets:
            if spec is not None:
                problems = check_rule(spec)
                if problems:
                    rows.append({"check": check["id"], "target": target, "value": None, "refused": "; ".join(problems)})
                    code = 1
                    continue
                result = evaluate(topic.dir.parent, spec, target)
                rows.append(record(topic, check, target, "results", result, spec))
            else:
                result = run_command(topic.dir.parent, check["command"], target, args.timeout)
                if "refused" in result["detail"]:
                    rows.append({"check": check["id"], "target": target, "method": "command", "value": None,
                                 "refused": result["detail"]["refused"]})
                else:
                    rows.append(record(topic, check, target, "command", result, None))
            code = code or int(rows[-1]["value"] is None or "rejected" in rows[-1])
    return code, {"topic": topic.name, "checks": rows}


def handoff_path(folder: Path, topic: str, producer: str) -> Path:
    if not all(name and Path(name).name == name and name not in (".", "..") for name in (topic, producer)):
        raise ValueError("invalid topic or workstream")
    path = folder / "handoffs" / f"{topic}--{producer}.json"
    if path.resolve() != path:
        raise ValueError("noncanonical handoff path")
    return path


def frozen_checks(home, packet, topic, producer, selected_ids):
    matches = [r.get("result_contract") for r in packet["plan"]["rows"]
               if (r["topic"], r["ws"]) == (topic, producer)]
    if len(matches) != 1:
        raise ValueError("expected exactly one planned producer")
    contract = matches[0]
    if (result_contract.validate(contract) or contract["topic"] != topic
            or contract["workstream"] != producer):
        raise ValueError("invalid frozen result contract")
    source = contract["source_model"]
    ref = Path("topics") / topic / "model" / "MODEL.json"
    if source["path"] != str(ref) or not result_contract.matches_source((home / ref).read_bytes(), source["sha256"]):
        raise ValueError("source model differs from the frozen contract")
    expected = []
    if selected_ids is None:
        # At closeout the original contract defines the entire automated
        # scope, including any check now absent from the live projection.
        selected_ids = [g["id"] for g in contract["quality_gates"]["checks"]
                        if g["method"]["kind"] in ("command", "results")]
    if selected_ids and not contract["quality_gates"]["checks"]:
        raise ValueError("no frozen Reach checks. For a climb use model.py reading against the frozen reference "
                         "and inspect the judge evidence. Keep dependent work held without a verified release.")
    for ident in selected_ids:
        gates = [g for g in contract["quality_gates"]["checks"] if g["id"] == ident]
        if len(gates) != 1:
            raise ValueError(f"missing or ambiguous frozen check {ident}")
        gate = gates[0]
        if gate["state"] != "known" or not gate["targets"] or gate["method"]["kind"] not in ("command", "results"):
            raise ValueError(f"unavailable check {ident}")
        expected.extend((ident, target) for target in gate["targets"])
    return contract, expected


def verify_rows(home, contract, rows, *, review_end=None):
    ready = True
    for row in rows:
        verification = _verify_receipt(home, {
            "contract_snapshot": json.dumps(contract), "contract_revision_sha256": contract["revision_sha256"],
            "check": row["check"], "target": row["target"], "ref": row["receipt"],
            "sha256": row["sha256"],
        }, review_end=review_end)
        row["verification"] = verification
        if verification.get("state") != "verified" or verification.get("result") != "pass":
            ready = False
    return ready


def verify_finish_cells(home: Path, packet: dict, definition: dict, status: dict, topic: str, *, end=None) -> list[dict]:
    """Recheck the canonical receipts behind the model's automated Reach finish cells."""
    contract, expected = frozen_checks(home, packet, topic, definition["id"], None)
    projected = (status.get("progress") or {}).get("cells", [])
    cells = {(c["check"], c["target"]): c for c in projected}
    routed = {key for key, cell in cells.items() if cell["route"] in ("command", "results")}
    if len(cells) != len(projected) or set(expected) != routed or len(set(expected)) != len(expected):
        raise ValueError("frozen targets differ from current finish cells")
    rows = []
    for check, target in expected:
        cell = cells.get((check, target))
        if not cell:
            raise ValueError(f"missing model cell for {check}/{target}")
        source = cell.get("source") or {}
        row = {"check": check, "target": target, "method": cell["route"], "state": cell["state"]}
        if cell["state"] == "pass":
            evidence = {"check": check, "target": target, "receipt": source.get("ref"),
                        "sha256": source.get("sha256")}
            if verify_rows(home, contract, [evidence], review_end=end):
                current = evidence["verification"]
                verified = current.get("original", current)
                if "original" in current:
                    row["current_pass"] = {"receipt": str(Path(current["ref"]).relative_to(home.resolve())),
                                           "sha256": current["sha256"], "measured_at": current["measured_at"]}
                row.update(state="verified", receipt=str(Path(verified["ref"]).relative_to(home.resolve())),
                           sha256=verified["sha256"], measured_at=verified["measured_at"],
                           contract_revision_sha256=verified["contract_revision_sha256"])
            else:
                row.update(state="unknown", reason=evidence["verification"].get("reason", "receipt did not pass"))
        rows.append(row)
    return rows


def verify_handoff(home, folder, packet, digest, args, dependencies):
    rows = []
    for producer, required in dependencies.items():
        path = handoff_path(folder, args.topic, producer)
        if not path.is_file():
            raise ValueError(f"waiting for handoff from {args.topic}/{producer}")
        release = json.loads(path.read_bytes(), object_pairs_hook=_unique_json_object)
        contract, expected = frozen_checks(home, packet, args.topic, producer, required)
        identity = {"packet_sha256": digest, "topic": args.topic, "workstream": producer,
                    "revision": contract["revision_sha256"]}
        if any(release[key] != value for key, value in identity.items()):
            raise ValueError(f"stale or mismatched handoff from {producer}")
        selected_rows = [row for row in release["checks"] if row["check"] in required]
        if sorted((row["check"], row["target"]) for row in selected_rows) != sorted(expected):
            raise ValueError(f"incomplete or duplicate handoff evidence from {producer}")
        if not verify_rows(home, contract, selected_rows):
            reason = next((r["verification"]["reason"] for r in selected_rows if "reason" in r["verification"]),
                          "check failed")
            raise ValueError(f"handoff from {producer} held: {reason}")
        rows.extend(selected_rows)
    return 0, {"ready": True, "checks": rows, "producers": sorted(dependencies), "packet_sha256": digest}


def cmd_handoff(home: Path, args) -> tuple[int, dict]:
    """Invalidate before rerunning. Publish only once all targets have verified passes."""
    from packet import handoff_dependencies, validate_handoffs

    home = home.resolve()
    if not args.commission or Path(args.commission).name != args.commission or args.commission in (".", ".."):
        raise model.UsageError("expected a commission folder name")
    folder = home / "cohorts" / args.commission
    path = folder / "PACKET.json"
    verify = args.cmd == "verify-handoff"
    try:
        if path.resolve() != path:
            raise ValueError("noncanonical commission packet path")
        if not verify:
            release = handoff_path(folder, args.topic, args.ws)
            if release.is_file():
                try:
                    previous = json.loads(release.read_bytes(), object_pairs_hook=_unique_json_object)
                    owner = previous["topic"], previous["workstream"]
                except (ValueError, KeyError, TypeError):
                    owner = None  # a corrupt record cannot release work and may be replaced
                if owner and owner != (args.topic, args.ws):
                    raise ValueError("handoff filename belongs to a different producer")
                release.unlink()
        raw = path.read_bytes()
        digest = hashlib.sha256(raw).hexdigest()
        packet = json.loads(raw, object_pairs_hook=_unique_json_object)
        if packet["schema"] != "research-desk.packet/v1" or packet["commission_id"] != args.commission:
            raise ValueError("wrong commission")
        spec = packet.get("spec", {})
        validate_handoffs(spec, packet["plan"])
        dependencies = handoff_dependencies(spec, args.topic, args.ws if verify else None)
        if verify:
            if digest != args.packet_sha256:
                raise ValueError("commission packet digest mismatch")
            if not any((row["topic"], row["ws"]) == (args.topic, args.ws) for row in packet["plan"]["rows"]):
                raise ValueError("consumer is outside the frozen plan")
            return verify_handoff(home, folder, packet, digest, args, dependencies)
        selected_ids = list(dict.fromkeys(args.check))
        missing = set(dependencies.get(args.ws, [])) - set(selected_ids)
        if missing:
            raise ValueError(f"missing declared checks: {sorted(missing)}")
        contract, expected = frozen_checks(home, packet, args.topic, args.ws, selected_ids)
    except (OSError, KeyError, ValueError, TypeError, AttributeError) as exc:
        if verify:
            return 1, {"ready": False, "reason": str(exc), "checks": []}
        raise model.UsageError(f"cannot establish frozen handoff for {args.topic}/{args.ws}: {exc}") from exc

    rows = []
    for ident in selected_ids:
        _, report = cmd_run(home, argparse.Namespace(topic=args.topic, check=ident, target=None, timeout=args.timeout))
        rows.extend(report["checks"])
    appended = [row for row in rows if row.get("appended")]
    ready = verify_rows(home, contract, appended) and len(appended) == len(rows)
    ready = ready and [(r["check"], r.get("target")) for r in rows] == expected
    identity = {"packet_sha256": digest, "topic": args.topic, "workstream": args.ws,
                "revision": contract["revision_sha256"]}
    if ready:
        evidence = [{key: row[key] for key in ("check", "target", "receipt", "sha256")} for row in rows]
        if path.read_bytes() != raw:
            raise model.UsageError("commission packet changed during handoff")
        release.parent.mkdir(exist_ok=True)
        write_atomic(release, json.dumps({**identity, "checks": evidence}, indent=2) + "\n")
    return int(not ready), {**identity, "commission": args.commission, "ready": ready, "checks": rows}


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="cmd", required=True)
    run = sub.add_parser("run")
    run.add_argument("--home", type=Path, help="research home (default $VROOLI_RESEARCH_HOME or ~/.vrooli/research)")
    run.add_argument("--topic", required=True)
    run.add_argument("--check")
    run.add_argument("--target")
    run.add_argument("--json", action="store_true")
    run.add_argument("--timeout", type=int, default=DEFAULT_TIMEOUT, help="seconds per command (default 3600)")
    handoff = sub.add_parser("handoff", help="rerun all targets of selected frozen checks and require verified passes")
    handoff.add_argument("--home", type=Path)
    handoff.add_argument("--commission", required=True)
    handoff.add_argument("--topic", required=True)
    handoff.add_argument("--ws", required=True)
    handoff.add_argument("--check", required=True, action="append")
    handoff.add_argument("--timeout", type=int, default=DEFAULT_TIMEOUT)
    handoff.add_argument("--json", action="store_true")
    verify = sub.add_parser("verify-handoff", help="verify the frozen prerequisites of a consumer without rerunning")
    verify.add_argument("--home", type=Path)
    for flag in ("--commission", "--topic", "--ws", "--packet-sha256"):
        verify.add_argument(flag, required=True)
    verify.add_argument("--json", action="store_true")
    args = parser.parse_args(argv)
    try:
        code, result = (cmd_run if args.cmd == "run" else cmd_handoff)(model.research_home(args.home), args)
    except (model.UsageError, OSError) as exc:
        print(f"model_checks: {exc}", file=sys.stderr)
        return 2
    if args.json:
        print(json.dumps(result, indent=2, ensure_ascii=False))
    elif args.cmd == "verify-handoff":
        print("Handoff ready" if result["ready"] else "Handoff held: " + result["reason"])
    else:
        for row in result["checks"]:
            state = {1: "pass", 0: "fail"}.get(row["value"], "unknown")
            why = row.get("refused") or row.get("unknown") or row.get("rejected") or row.get("receipt", "")
            print(f"{row['check']} {row.get('target', '')}: {state} · {why}")
            if row.get("verification", {}).get("reason"):
                print("  " + row["verification"]["reason"])
        if "ready" in result:
            print("Handoff ready" if result["ready"] else "Handoff held")
    return code


if __name__ == "__main__":
    sys.exit(main())
