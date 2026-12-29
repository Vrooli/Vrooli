"""The design-proposal spine as one command: ground, check, register and assess a web/app proposal.

Reads a work folder's `proposal.json` (contract: `templates/design/proposal/README.md`), enforces
capture-first grounding, runs the declared mechanical checks over the entry, registers the exact
version in `tools/deliverable-records`, records each check as a reading, and reports the number and
whether it may close. Framework-agnostic: any folder with a `proposal.json` and a served entry works.
Nothing here needs React, TypeScript, RCL or a build; RCL and device-control are the config's knobs.

    python3 tools/design-proposal/propose.py run --folder <work-folder> --label v1

The work folder is its own owner home: the records live under `<folder>/.deliverables`, so the
pinned entry and the config travel together. `--allow-ungrounded` registers without capture
artifacts but labels the version in the output, so an ungrounded proposal is visible, not silent.
"""
from __future__ import annotations

import argparse
import datetime as dt
import importlib.util
import json
import re
import shlex
import shutil
import subprocess
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
ASSESSMENT = HERE.parent / "assessment"
DELIVERABLE_TOOL = HERE.parent / "deliverable-records"
for tool in (ASSESSMENT, DELIVERABLE_TOOL):
    if str(tool) not in sys.path:
        sys.path.insert(0, str(tool))

REQUIRED = ("work", "kind", "target", "grounding", "style", "compose", "validators")


def _module(name: str, path: Path):
    spec = importlib.util.spec_from_file_location(name, path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def _checks():
    import checks  # tools/assessment/checks.py
    return checks


def _records():
    import deliverable_records
    return deliverable_records


def _assessment():
    import assessment
    return assessment


def _slug(value: str) -> str:
    return re.sub(r"[^a-z0-9]+", "-", value.lower()).strip("-")[:128] or "work"


def load(folder: Path) -> dict:
    """Read and shape-check a work's `proposal.json`."""
    path = folder / "proposal.json"
    if not path.is_file():
        raise SystemExit(f"no proposal.json in {folder}: the spine starts from one")
    try:
        config = json.loads(path.read_text(encoding="utf-8"))
    except json.JSONDecodeError as error:
        raise SystemExit(f"invalid proposal.json: {error}")
    missing = [key for key in REQUIRED if key not in config]
    if missing:
        raise SystemExit(f"proposal.json is missing {', '.join(missing)}")
    return config


FRESH_DAYS_DEFAULT = 14


def _hex_of(value: str) -> str | None:
    """A normalised `#rrggbb` for a hex or `rgb()/rgba()` colour string, else None."""
    value = (value or "").strip().lower()
    m = re.search(r"#([0-9a-f]{6})", value)
    if m:
        return "#" + m.group(1)
    m = re.search(r"rgba?\(\s*(\d+)[,\s]+(\d+)[,\s]+(\d+)", value)
    if m:
        return "#" + "".join(f"{int(x):02x}" for x in m.groups())
    return None


def _find(value, key):
    """The first list stored under `key` anywhere in a capture census (top level or nested per view)."""
    if isinstance(value, dict):
        if isinstance(value.get(key), list):
            return value[key]
        for child in value.values():
            found = _find(child, key)
            if found:
                return found
    elif isinstance(value, list):
        for child in value:
            found = _find(child, key)
            if found:
                return found
    return None


def _census(folder: Path, declared: list[str]) -> tuple[str | None, dict | None]:
    for name in declared:
        if name.endswith(".json"):
            path = folder / name
            if path.is_file():
                try:
                    return name, json.loads(path.read_text(encoding="utf-8"))
                except json.JSONDecodeError:
                    return name, None
    return None, None


def _declared_fonts(config: dict) -> list[str]:
    style = config.get("style") or {}
    raw = [style.get("typeFamily"), (style.get("constraints") or {}).get("typeFamily")]
    fonts: list[str] = []
    for value in raw:
        if not value:
            continue
        head = re.split(r"[(\[]", str(value))[0]
        for token in re.split(r"[,/·]|\s+and\s+", head):
            token = token.strip()
            if token and token.lower() not in ("display", "body", "sub", "substitute", "screen"):
                fonts.append(token)
    return fonts


def _declared_accent(config: dict) -> str | None:
    constraints = (config.get("style") or {}).get("constraints") or {}
    return _hex_of(str(constraints.get("reservedAccent", "")))


def grounding(folder: Path, config: dict, entry: str = "index.html") -> dict:
    """Whether the capture-first rule is satisfied *and verified*.

    A declared file that merely exists is not grounding — that is the defect the operator named: a
    proposal that reused a stale capture, or substituted the target's type and palette, while claiming
    to obey it. Three facts are checked against the capture census and fail closed: the capture is fresh,
    the proposal's declared type family and reserved accent are the capture's own, and the entry keeps
    the target's shell. An unverifiable grounding is incomplete, never a pass.
    """
    cfg = config.get("grounding") or {}
    declared = cfg.get("artifacts") or []
    required = bool(cfg.get("required"))
    present = [name for name in declared if (folder / name).exists()]
    missing = [name for name in declared if not (folder / name).exists()]
    result = {"required": required, "declared": len(declared), "present": present, "missing": missing,
              "verified": False, "reasons": []}
    if not required:
        result["ok"] = True
        result["reasons"].append("grounding.required is false")
        return result
    if not declared or missing:
        result["ok"] = False
        return result

    census_name, census = _census(folder, declared)
    if census is None:
        result["reasons"].append("no capture census (.json) among grounding.artifacts")
        result["ok"] = False
        return result

    max_days = int(cfg.get("max_age_days", FRESH_DAYS_DEFAULT))
    captured = census.get("captured_at") or census.get("capturedAt")
    when = None
    if isinstance(captured, str):
        try:
            when = dt.datetime.fromisoformat(captured.replace("Z", "+00:00"))
            if when.tzinfo is None:
                when = when.replace(tzinfo=dt.timezone.utc)
        except ValueError:
            when = None
    if when is None:
        when = dt.datetime.fromtimestamp((folder / census_name).stat().st_mtime, tz=dt.timezone.utc)
    age_days = (dt.datetime.now(tz=dt.timezone.utc) - when).days
    result["age_days"] = age_days
    if age_days > max_days:
        result["reasons"].append(f"the capture is {age_days} days old (max {max_days}); run `capture` again")

    census_fonts = [str(f[0] if isinstance(f, list) else f) for f in (_find(census, "fonts") or [])]
    for font in _declared_fonts(config):
        if not any(font.lower() in cf.lower() for cf in census_fonts):
            result["reasons"].append(
                f"declared type family {font!r} is not in the capture ({', '.join(census_fonts[:4]) or 'none'})")

    accent = _declared_accent(config)
    if accent:
        census_colors = {_hex_of(str(c[0] if isinstance(c, list) else c)) for c in (_find(census, "colors") or [])}
        if accent not in census_colors:
            result["reasons"].append(f"declared accent {accent} is not in the capture")

    markers = cfg.get("shell_markers") or []
    entry_path = folder / entry
    if not markers:
        result["reasons"].append("no grounding.shell_markers: record the target's shell (nav / selector / status) and retain it")
    elif not entry_path.is_file():
        result["reasons"].append(f"entry {entry} not found")
    else:
        text = entry_path.read_text(encoding="utf-8", errors="ignore")
        dropped = [m for m in markers if m not in text]
        if dropped:
            result["reasons"].append("the entry drops the target shell: " + ", ".join(map(str, dropped[:3])))

    result["verified"] = not result["reasons"]
    result["ok"] = result["verified"]
    return result


def _sensor_for(name: str, kind: str, sensors: dict) -> dict | None:
    """The declared sensor a config check name resolves to: a built-in of that name, or the `-<name>` suffix of a
    command check's id (e.g. `native-render` -> `critic:check-native-render`), for a sensor that reads this kind."""
    for sensor_id, row in sensors.items():
        if kind not in row.get("kinds", []):
            continue
        key = row.get("builtin") or sensor_id.split(":check-")[-1]
        if key == name:
            return {"id": sensor_id, **row}
    return None


def mechanical(config: dict, sensors: dict) -> list[dict]:
    """The mechanical checks the config declares, resolved to their declared sensor (pass_at + judge id).

    The `deviceControl` knob is wired here, not merely declared: enabling it adds the declared
    native-render sensor, which abstains honestly (a recorded skip with a reason) when device-control
    is unavailable — never a fabricated pass.
    """
    names = list((((config.get("validators") or {}).get("mechanical") or {}).get("checks")) or [])
    if ((config.get("validators") or {}).get("deviceControl") or {}).get("enabled") and "native-render" not in names:
        names.append("native-render")
    kind = config["kind"]
    resolved = []
    for name in names:
        sensor = _sensor_for(name, kind, sensors)
        resolved.append({"builtin": name, "sensor": sensor})
    return resolved


def _command_row(name: str, sensor: dict, context: dict) -> dict:
    """Run a declarative `command` check and read one JSON line: {score,detail} scores it; {skipped} abstains."""
    pass_at = sensor.get("pass_at", 10)
    base = {"check": name, "sensor": sensor["id"]}
    try:
        command = sensor["command"].format(**context)
    except KeyError as error:
        return {**base, "skipped": True, "reason": f"command template is missing {error}"}
    try:
        proc = subprocess.run(shlex.split(command), capture_output=True, text=True, timeout=360)
    except (OSError, subprocess.SubprocessError) as error:
        return {**base, "skipped": True, "reason": f"command could not run: {type(error).__name__}"}
    payload = None
    for line in reversed(proc.stdout.splitlines()):
        try:
            candidate = json.loads(line)
        except ValueError:
            continue
        if isinstance(candidate, dict):
            payload = candidate
            break
    if payload is None:
        return {**base, "skipped": True, "reason": f"command produced no JSON (exit {proc.returncode})"}
    if "skipped" in payload:
        return {**base, "skipped": True, "reason": payload["skipped"]}
    score = payload.get("score")
    if not isinstance(score, (int, float)):
        return {**base, "skipped": True, "reason": "command produced no score"}
    score = int(score)
    return {**base, "score": score, "detail": payload.get("detail", ""), "pass_at": pass_at,
            "passed": score >= pass_at, "skipped": False}


def check_entry(folder: Path, entry: str, kind: str, config: dict, sensors: dict) -> list[dict]:
    """Run each declared check over the entry. A built-in check that cannot read the artifact, and a command
    check whose verifier is unavailable, both abstain (skip) — never a fabricated pass."""
    checks = _checks()
    probes = {"path": str(folder / entry), "manifest": {"kind": kind}}
    context = {"folder": str(folder), "entry": entry, "here": str(HERE),
               "url": ((config.get("target") or {}).get("url") or "")}
    rows = []
    for item in mechanical(config, sensors):
        name, sensor = item["builtin"], item["sensor"]
        if sensor and sensor.get("command") and not sensor.get("builtin"):
            rows.append(_command_row(name, sensor, context))
            continue
        result = checks.run(name, probes, sensor=sensor)
        if result is None:
            if sensor is None and name not in checks.BUILTINS:
                reason = f"no declared sensor named {name!r} (declare one in sensors.json)"
            else:
                reason = "not applicable to this artifact"
            rows.append({"check": name, "skipped": True, "reason": reason})
            continue
        score, detail = result
        pass_at = (sensor or {}).get("pass_at", 10)
        rows.append({"check": name, "sensor": (sensor or {}).get("id"), "score": score, "detail": detail,
                     "pass_at": pass_at, "passed": score >= pass_at, "skipped": False})
    return rows


def run(folder: Path, label: str, *, entry: str = "index.html", allow_ungrounded: bool = False,
        sensors_dir: Path = ASSESSMENT, at: str | None = None, title: str | None = None) -> dict:
    """Ground, check, register and assess one work. The work folder is its own owner home: the records
    live under `<folder>/.deliverables`, so the pinned entry and the config travel with the work."""
    folder = Path(folder)
    config = load(folder)
    sensors = json.loads((sensors_dir / "sensors.json").read_text(encoding="utf-8"))["sensors"]
    ground = grounding(folder, config, entry)
    if ground["required"] and not ground["ok"] and not allow_ungrounded:
        reason = "capture-first grounding is required and not verified"
        return {"registered": False, "reason": reason, "grounding": ground,
                "missing": ground["missing"], "why": ground["reasons"]}
    if not (folder / entry).exists():
        return {"registered": False, "reason": f"entry {entry} not found in {folder}", "grounding": ground}

    kind = config["kind"]
    rows = check_entry(folder, entry, kind, config, sensors)

    # Each version pins its own bytes. The folder's entry is overwritten by the next attempt, so snapshot the
    # entry and the grounding into `snapshots/<label>/` and pin those paths — otherwise a second version would
    # silently change the first version's pinned file.
    snapshot = folder / "snapshots" / label

    def _snap(name: str) -> str:
        destination = snapshot / name
        destination.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(folder / name, destination)
        return destination.relative_to(folder).as_posix()

    records = _records()
    day = at or dt.date.today().isoformat()
    manifest = {
        "deliverable_id": _slug(config["work"]), "version": label, "title": title or config["work"],
        "kind": kind, "at": day, "path": _snap(entry),
        "provenance": {"source": "owner", "ref": "proposal.json"},
        "summary": (title or config["work"]) + " — a grounded design proposal.",
    }
    if (records.KINDS.get(kind) or {}).get("made_with") and "made_with" not in manifest:
        manifest["made_with"] = []
    present = [name for name in (config.get("grounding") or {}).get("artifacts", []) if (folder / name).exists()]
    if present:
        manifest["parts"] = [{"role": "capture", "path": _snap(name)} for name in present]
        census = next((name for name in present if name.endswith(".json")), None)
        if census:
            manifest["evidence"] = {"path": _snap(census)}
    owner = folder
    record = records.register(owner, manifest)
    sha = record["sha256"]

    recorded = []
    for row in rows:
        if row["skipped"] or not row["sensor"]:
            continue
        verdict = {"deliverable_id": manifest["deliverable_id"], "version": label, "sha256": sha,
                   "decision": "rate_only", "source": "critic-file", "ref": f"propose:{label}:{row['check']}",
                   "at": day + "T00:00:00Z" if "T" not in day else day,
                   "judge": row["sensor"], "score": row["score"]}
        records.record_verdict(owner, verdict)
        recorded.append(row["check"])

    assessment = _assessment()
    config_assess = assessment.Config.load(sensors_dir)
    entries = records.scan([owner], recursive=False)["entries"]
    ours = next((e for e in entries if e["manifest"]["deliverable_id"] == manifest["deliverable_id"]
                 and e["manifest"]["version"] == label), None)
    result = {"registered": True, "deliverable_id": manifest["deliverable_id"], "version": label,
              "kind": kind, "grounding": ground, "checked": recorded, "rows": rows,
              "knobs": {"rcl": (config.get("compose") or {}).get("rcl", "off"),
                        "deviceControl": bool(((config.get("validators") or {}).get("deviceControl") or {}).get("enabled"))}}
    if ours is not None:
        trust = assessment.trust(entries, config_assess)
        assessed = assessment.assess_entry(ours, config_assess, trust)
        result["number"] = assessed["overall"]
        result["can_close"] = assessed["can_close"]
    return result


ENGINE = ("react-component-library", "page", "capture")


def _views(config: dict) -> str:
    viewports = (((config.get("grounding") or {}).get("capture") or {}).get("viewports")) or []
    named: list[str] = []
    for vp in viewports:
        width = vp[0] if isinstance(vp, (list, tuple)) and vp else vp
        if width == 1440:
            named.append("desktop")
        elif width == 390:
            named.append("phone")
        elif width == 320:
            named.append("small-phone")
        elif isinstance(width, int):
            named.append(f"{width}x{vp[1] if isinstance(vp, (list, tuple)) and len(vp) > 1 else 900}")
    return ",".join(dict.fromkeys(named)) or "desktop,phone"


def capture(folder: Path, *, out: str | None = None, dry_run: bool = False) -> dict:
    """Run the one capture engine for the target and print the bundle it wrote.

    The executable half of capture-first: it replaces hand-placed PNGs with a real capture of the
    target's current state, through the same engine the rest of the setup names
    (`react-component-library page capture`). When that engine's backend is unavailable it fails
    loudly, so an agent cannot proceed ungrounded without seeing why.
    """
    folder = Path(folder)
    config = load(folder)
    target = config.get("target") or {}
    capture_cfg = (config.get("grounding") or {}).get("capture") or {}
    out_dir = Path(out) if out else (folder / "grounding" / "capture")
    command = list(ENGINE)
    if target.get("scenario") or target.get("name"):
        command += ["--scenario", str(target.get("scenario") or target.get("name")),
                    "--route", str(target.get("route") or "/")]
    elif target.get("url"):
        command += ["--url", str(target["url"])]
    else:
        return {"captured": False, "reason": "target names no scenario, url or file"}
    command += ["--views", _views(config),
                "--themes", ",".join(capture_cfg.get("themes") or ["dark", "light"]),
                "--out", str(out_dir), "--json"]
    if dry_run:
        return {"captured": False, "dry_run": True, "command": " ".join(shlex.quote(p) for p in command)}
    try:
        proc = subprocess.run(command, capture_output=True, text=True, timeout=600)
    except (OSError, subprocess.SubprocessError) as error:
        return {"captured": False, "reason": f"the capture engine could not run: {type(error).__name__}"}
    lines = (proc.stderr or proc.stdout).strip().splitlines()
    if proc.returncode != 0:
        return {"captured": False, "engine": " ".join(ENGINE), "out": str(out_dir),
                "reason": (lines[-1] if lines else f"exit {proc.returncode}")}
    return {"captured": True, "engine": " ".join(ENGINE), "out": str(out_dir),
            "next": "list the bundle in grounding.artifacts, take typeFamily + reservedAccent from the "
                    "census, and add grounding.shell_markers from the captured shell"}


def _capture_text(result: dict) -> str:
    if result.get("dry_run"):
        return "DRY RUN — would run: " + result["command"]
    if result.get("captured"):
        return f"captured via {result['engine']} → {result['out']}\nnext: {result['next']}"
    return f"CAPTURE FAILED — {result.get('reason')}" + (f" (engine {result['engine']})" if result.get("engine") else "")


def _text(result: dict) -> str:
    if not result.get("registered"):
        why = result.get("why")
        detail = "\n  ! " + "\n  ! ".join(why) if why else (f" (missing {result.get('missing')})" if result.get("missing") else "")
        return f"NOT REGISTERED — {result['reason']}{detail}"
    ground = result["grounding"]
    state = "verified" if ground.get("verified") else ("ok" if ground["ok"] else "INCOMPLETE")
    lines = [f"{result['deliverable_id']}@{result['version']} ({result['kind']}) registered",
             f"grounding: {state} ({len(ground['present'])}/{ground['declared']} artifacts)"]
    for reason in ground.get("reasons", []):
        lines.append(f"  ! {reason}")
    for row in result["rows"]:
        if row["skipped"]:
            lines.append(f"  - {row['check']}: skipped ({row['reason']})")
        else:
            mark = "pass" if row["passed"] else "FAIL"
            lines.append(f"  - {row['check']}: {row['score']}/{row['pass_at']} {mark} — {row['detail']}")
    knobs = result.get("knobs") or {}
    lines.append(f"knobs: rcl={knobs.get('rcl')} · deviceControl={'on' if knobs.get('deviceControl') else 'off'}")
    if "number" in result:
        n = result["number"]
        shown = f"{n['n']}/10 via {n['basis']}" if n.get("kind") == "number" else "unknown"
        lines.append(f"number: {shown} · may close: {result['can_close']}")
    return "\n".join(lines)


def _cli(argv=None) -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    commands = parser.add_subparsers(dest="command", required=True)
    run_parser = commands.add_parser("run", help="ground, check, register and assess one work (the folder is its owner home)")
    run_parser.add_argument("--folder", required=True)
    run_parser.add_argument("--label", required=True)
    run_parser.add_argument("--entry", default="index.html")
    run_parser.add_argument("--title")
    run_parser.add_argument("--at")
    run_parser.add_argument("--allow-ungrounded", action="store_true")
    run_parser.add_argument("--json", action="store_true")
    cap_parser = commands.add_parser("capture", help="run the one capture engine for the target and print the bundle it wrote")
    cap_parser.add_argument("--folder", required=True)
    cap_parser.add_argument("--out")
    cap_parser.add_argument("--dry-run", action="store_true")
    cap_parser.add_argument("--json", action="store_true")
    args = parser.parse_args(argv)
    if args.command == "capture":
        result = capture(Path(args.folder), out=args.out, dry_run=args.dry_run)
        print(json.dumps(result, indent=2, sort_keys=True) if args.json else _capture_text(result))
        return 0 if result.get("captured") else 1
    result = run(Path(args.folder), args.label, entry=args.entry,
                 allow_ungrounded=args.allow_ungrounded, at=args.at, title=args.title)
    print(json.dumps(result, indent=2, sort_keys=True) if args.json else _text(result))
    return 0 if result.get("registered") else 1


if __name__ == "__main__":
    raise SystemExit(_cli())
