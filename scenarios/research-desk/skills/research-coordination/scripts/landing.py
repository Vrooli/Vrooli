#!/usr/bin/env python3
"""Write or check a workstream's prospective landing contract: work/<id>/LANDING.json and its pinned verifier.

`write TOPIC ID --receipt SPEC.json` is the one preparation step a window needs before it can bind a topic. The spec
names the portfolio gate, next task, owner, a one-sentence landing test, and exactly what the evidence must show:
  {"portfolio_gate", "next_task", "owner", "landing_test",
   "checks": {check_id: {"command": exact shell command text (compared literally after trimming surrounding whitespace),
                         "expect": "pass" | "fail",
                         "require": [regexes its retained log must show: named tests, counts, report lines]}},
   "artifacts": {role: {"path": path in the workstream folder, "require": [content regexes], "min_bytes": N}}}
Command text is literal, so regex metacharacters are ordinary characters. `checks[].require` and
`artifacts[].require` are regular expressions. It writes verify_landing.py from templates/landing_verifier.py,
pins its SHA-256 in LANDING.json, and proves the verifier refuses absent evidence and a hollow receipt (command `true`,
logs that say only "ok", placeholder artifacts) for a commission bound to it.
`check [TOPIC ID]` reruns those proofs for one contract or every contract in the home (symlinked topic aliases are
skipped; a verifier from the retired v1 template is reported, because it accepts hollow receipts).
FILE-CONTRACT.md "Bounded evidence and closeout" is the format; closeout.py runs the verifier after the window.
"""

from __future__ import annotations

import argparse
import hashlib
import importlib.util
import json
import os
import re
import subprocess
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
TEMPLATE = HERE.parent / "templates" / "landing_verifier.py"
LANDING = "research-desk.landing-target/v1"
VERIFIER = "verify_landing.py"
EVIDENCE = "evidence/landing-receipt.json"
FIELDS = ("portfolio_gate", "next_task", "owner", "landing_test")
RECEIPT = "research-landing-receipt/v2"
RETIRED_RECEIPT = "research-landing-receipt/v1"
# What a hollow result looks like. Every pinned pattern must refuse all of these.
HOLLOW_COMMANDS = ("true", ":", "exit 0", "echo ok", "echo passed", "anything at all", "")
HOLLOW_TEXTS = ("", "ok\n", "PASS\n", "passed\n", "ok\n1 passed\n", "ok  \texample.com/pkg\t0.01s\n",
                "1 passed in 0.01s\n", "All tests passed.\n", "done\n", "TODO\n",
                "# Checkpoint\n\n## Result\n\nPassed.\n")


def _closeout():
    """closeout.py by path (python3 -I leaves the script folder off sys.path)."""
    module = sys.modules.get("_landing_closeout")
    if module is None:
        spec = importlib.util.spec_from_file_location("_landing_closeout", HERE / "closeout.py")
        module = importlib.util.module_from_spec(spec)
        sys.modules["_landing_closeout"] = module
        spec.loader.exec_module(module)
    return module


def target(contract):
    """The packet-shaped target a LANDING.json declares (closeout's validators read this shape)."""
    return dict({key: contract.get(key) for key in ("topic", "evidence_path", "verification")}, id=contract.get("workstream_id"))


def _run(path, evidence):
    return subprocess.run([sys.executable, "-I", str(path), str(evidence)], cwd=path.parent,
                          env={"PATH": os.defpath, "LANG": "C.UTF-8"}, stdin=subprocess.DEVNULL,
                          stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, timeout=30, check=False)


def _refuses(completed):
    return completed.returncode == 1 and completed.stdout.strip() == b"failed"


def probe(home, contract):
    """Run the pinned verifier on evidence that cannot exist; it must answer `failed` with exit 1."""
    CO = _closeout()
    path, _ = CO.verifier_file(home, target(contract))
    absent = home / contract["evidence_path"]
    absent = absent.with_name(absent.name + ".absent-probe")
    if absent.exists():
        raise ValueError(f"{absent} exists; the probe needs an absent path")
    completed = _run(path, absent)
    if not _refuses(completed):
        raise ValueError(f"{path}: on absent evidence the verifier must print `failed` and exit 1 "
                         f"(got exit {completed.returncode}, stdout {completed.stdout.strip()[:40]!r})")


def embedded(body):
    """The CONTRACT a template-rendered verifier's source carries, or None for an owner-written verifier."""
    for line in body.split("\nCONTRACT = ", 1)[1:]:
        try:
            return json.JSONDecoder().raw_decode(line)[0]
        except ValueError:
            return None
    return None


def hollow_probe(body, topic, stream, verifier_rel):
    """Place verifier source `body` in a scratch home with a commission bound to it, then hand it a hollow receipt
    (command `true`, logs that say only "ok", placeholder artifacts at the pinned paths). It must refuse."""
    import datetime as dt
    import tempfile
    rules = embedded(body)
    if rules is None:
        return
    digest = hashlib.sha256(body.encode("utf-8")).hexdigest()
    with tempfile.TemporaryDirectory(prefix="landing-hollow-") as scratch:
        root = Path(scratch)
        folder = root / "topics" / topic / "work" / stream
        folder.mkdir(parents=True)
        copy = folder / Path(verifier_rel).name
        copy.write_text(body, encoding="utf-8")
        cohort = root / "cohorts" / "hollow-probe"
        cohort.mkdir(parents=True)
        launched = dt.datetime.now(dt.timezone.utc) - dt.timedelta(hours=1)
        bound = {"topic": topic, "id": stream, "verification": {"path": verifier_rel, "sha256": digest}}
        (cohort / "PACKET.json").write_text(json.dumps({"schema": "research-desk.packet/v1", "commission_id": "hollow-probe",
                                                        "spec": {"manager_runtime": "agent-manager", "landing_targets": [bound]}}))
        authority = {"source": "agent_provenance", "actor_kind": "agent", "actor_id": "hollow-probe-run",
                     "operation": "research.launch", "target": "research-desk:commission/hollow-probe",
                     "grant_id": "hollow-probe-grant", "checked_at": launched.isoformat()}
        (cohort / "LAUNCH.json").write_text(json.dumps({
            "schema": "research-desk.launch/v1", "commission_id": "hollow-probe", "launched_by": "desk",
            "managed_run_id": "76a4082b-3973-4c03-91a5-1443ca3a67e3", "web_console_session_id": "hollow-session",
            "thread_id": "hollow-thread", "steps": [
                {"step": "goal_sent", "at": launched.isoformat()}, {"step": "goal_verified", "at": launched.isoformat()}],
            "failed": None, "authority": authority, "managed_checks": [authority]}))
        checks, artifacts = [], []
        for ident in rules.get("checks") or {}:
            log = folder / "evidence" / f"{ident}.log"
            log.parent.mkdir(exist_ok=True)
            log.write_text("ok\n")
            checks.append({"id": ident, "command": "true", "exit_code": 0, "log": f"evidence/{ident}.log",
                           "sha256": hashlib.sha256(log.read_bytes()).hexdigest()})
        for role, rule in (rules.get("artifacts") or {}).items():
            artifact = folder / rule["path"]
            artifact.parent.mkdir(parents=True, exist_ok=True)
            artifact.write_text("TODO\n" * max(1, rule.get("min_bytes", 1) // 5 + 1))
            artifacts.append({"role": role, "path": rule["path"], "sha256": hashlib.sha256(artifact.read_bytes()).hexdigest()})
        receipt = folder / EVIDENCE
        receipt.parent.mkdir(exist_ok=True)
        receipt.write_text(json.dumps({"schema": RECEIPT, "workstream": stream, "commission_id": "hollow-probe",
                                       "claim": "The workstream landed.", "limits": "None stated.", "queue": f"{stream}: landed",
                                       "checks": checks, "artifacts": artifacts}))
        completed = _run(copy, receipt)
        if not _refuses(completed):
            raise ValueError(f"{verifier_rel}: a hollow receipt (command `true`, logs saying only `ok`, placeholder artifacts) "
                             f"was not refused (exit {completed.returncode}, stdout {completed.stdout.strip()[:40]!r})")


def check(home, topic, stream):
    """Problems with one published contract, or [] when it is complete, pinned and refuses absent and hollow evidence."""
    CO = _closeout()
    contract = CO.workstream_landing(home, topic, stream)
    if not contract:
        return [f"{topic}/{stream}: no readable {LANDING} at work/{stream}/LANDING.json"]
    found = [f"{topic}/{stream}: {key} must be concrete text" for key in FIELDS + ("evidence_path",)
             if not CO.text(contract.get(key)) or contract[key].strip().lower() in CO.PLACEHOLDERS]
    if contract.get("midpoint") != "half-allowance":
        found.append(f"{topic}/{stream}: midpoint must be half-allowance")
    if not CO.canonical_target_path(target(contract)):
        found.append(f"{topic}/{stream}: evidence_path must be under topics/{topic}/work/{stream}/")
    if not found:
        try:
            path, _ = CO.verifier_file(home, target(contract))
            if RETIRED_RECEIPT in path.read_text(encoding="utf-8"):
                found.append(f"{topic}/{stream}: {path.name} is from the retired v1 template, which accepts hollow "
                             f"receipts; write the successor contract with `landing.py write`")
            else:
                probe(home, contract)
                hollow_probe(path.read_text(encoding="utf-8"), topic, stream, contract["verification"]["path"])
        except (OSError, ValueError, subprocess.TimeoutExpired) as exc:
            found.append(f"{topic}/{stream}: {exc}")
    return found


DIMENSION_OWNER_SCHEMA = "research-desk.dimension-owner-rule/v1"
DIMENSION_OWNER = "research-desk.landing"


def resolve_dimension_binding(home, topic, stream, role):
    """Freeze one dimension selector from its canonical LANDING.json owner rule."""
    CO = _closeout()
    contract = CO.workstream_landing(home, topic, stream)
    if not contract:
        raise ValueError("landing contract is missing or invalid")
    if not CO.canonical_target_path(target(contract)):
        raise ValueError("landing evidence path is not canonical")
    verifier, verifier_digest = CO.verifier_file(home, target(contract))
    body = verifier.read_text(encoding="utf-8")
    if RETIRED_RECEIPT in body:
        raise ValueError("retired landing verifier cannot own dimension evidence")
    rules = embedded(body)
    artifact = (rules or {}).get("artifacts", {}).get(role)
    if not isinstance(artifact, dict):
        raise ValueError("landing role is not declared by the pinned verifier")
    rel = artifact.get("path")
    if (not isinstance(rel, str) or not rel or rel.startswith("/") or "\\" in rel
            or any(part in ("", ".", "..") for part in rel.split("/"))):
        raise ValueError("pinned landing role path is unsafe")
    rule_material = {"owner": DIMENSION_OWNER, "version": "v1", "topic": topic, "workstream": stream,
                     "role": role, "path": rel, "rule": artifact, "verifier_sha256": verifier_digest}
    rule_digest = hashlib.sha256(json.dumps(rule_material, sort_keys=True, separators=(",", ":"),
                                            ensure_ascii=False).encode("utf-8")).hexdigest()
    return {"schema": DIMENSION_OWNER_SCHEMA, "owner": DIMENSION_OWNER, "version": "v1",
            "topic": topic, "workstream": stream, "role": role, "path": rel,
            "verifier_path": str(verifier.relative_to(home)), "verifier_sha256": verifier_digest,
            "rule_sha256": rule_digest}


def verify_dimension_binding(home, binding, artifact_sha256, expected_commission):
    """Verify one run-owned artifact by digest against its frozen landing role, then run the owner verifier."""
    unknown = {"state": "unknown", "reason": "landing_owner_evidence_unavailable", "result": ""}
    invalid = {"state": "invalid", "reason": "landing_owner_binding_or_artifact_mismatch", "result": ""}
    if not isinstance(binding, dict) or binding.get("schema") != DIMENSION_OWNER_SCHEMA:
        return unknown
    try:
        expected = resolve_dimension_binding(home, binding.get("topic"), binding.get("workstream"),
                                             binding.get("role"))
    except (OSError, ValueError, TypeError):
        return unknown
    if binding != expected or not isinstance(artifact_sha256, str) or not re.fullmatch(r"[0-9a-f]{64}", artifact_sha256):
        return invalid
    CO = _closeout()
    owner_file = CO.regular_path(home, CO.canonical_target_path({
        "topic": binding["topic"], "id": binding["workstream"],
        "evidence_path": f"topics/{binding['topic']}/work/{binding['workstream']}/{binding['path']}"}))
    if owner_file is None:
        return unknown
    if hashlib.sha256(owner_file.read_bytes()).hexdigest() != artifact_sha256:
        return invalid
    landing = CO.workstream_landing(home, binding["topic"], binding["workstream"])
    if not landing:
        return unknown
    target_spec = target(landing)
    evidence = home / target_spec["evidence_path"]
    receipt = CO.read_record(evidence)[0]
    if not isinstance(expected_commission, str) or not CO.NAME.fullmatch(expected_commission) or not receipt:
        return unknown
    if receipt.get("commission_id") != expected_commission:
        return {"state": "invalid", "reason": "landing_receipt_commission_mismatch", "result": ""}
    commission_id = receipt["commission_id"]
    folder = CO.cohort_path(home, commission_id)
    launch, _ = CO.read_record(folder / "LAUNCH.json") if folder else (None, "invalid")
    steps = (launch or {}).get("steps")
    verified = [row for row in steps or [] if isinstance(row, dict) and row.get("step") == "goal_sent"]
    launched = CO.stamp(verified[0].get("at")) if len(verified) == 1 else None
    if not launched:
        return unknown
    try:
        result, _, _ = CO.observe_target(home, target_spec, launched, CO.dt.datetime.now(CO.dt.timezone.utc), commission_id=commission_id)
    except (OSError, ValueError, CO.subprocess.TimeoutExpired):
        return unknown
    return {"state": "verified", "reason": "", "result": result}


def contracts(home):
    """(topic, workstream) for every LANDING.json under a real topic folder; symlinked topic aliases are skipped."""
    for path in sorted((home / "topics").glob("*/work/*/LANDING.json")):
        topic_dir, work_dir = path.parents[2], path.parent
        if not topic_dir.is_symlink() and not work_dir.is_symlink() and not path.is_symlink():
            yield path.parts[-4], path.parts[-2]


def _command_text(value, label):
    """Normalize a literal shell command and reject exact known hollow no-ops."""
    if not isinstance(value, str) or not value.strip():
        raise ValueError(f"{label} must be a non-empty literal shell command")
    command = value.strip()
    if command in HOLLOW_COMMANDS:
        raise ValueError(f"{label} {command!r} is a hollow no-op command; name the exact command")
    return command


def _pattern(value, label, hollow, *, full=False):
    if not isinstance(value, str) or not value:
        raise ValueError(f"{label} must be a non-empty regex")
    try:
        compiled = re.compile(value, re.MULTILINE)
    except re.error as exc:
        raise ValueError(f"{label} is not a valid regex: {exc}") from None
    admitted = [h for h in hollow if (compiled.fullmatch(h.strip()) if full else compiled.search(h))]
    if admitted:
        raise ValueError(f"{label} {value!r} admits the hollow {admitted[0]!r}; name the exact command, test or result")
    return value


def rules(spec):
    """Validated, normalized checks and artifacts from a spec; refuses anything a hollow result could satisfy."""
    CO = _closeout()
    checks, artifacts = spec.get("checks") or {}, spec.get("artifacts") or {}
    if not isinstance(checks, dict) or not isinstance(artifacts, dict) or not (checks or artifacts):
        raise ValueError("spec needs checks {id: {command, expect, require}} and/or artifacts {role: {path, require}}")
    out = {"checks": {}, "artifacts": {}}
    for ident, rule in checks.items():
        if not CO.NAME.fullmatch(str(ident)) or not isinstance(rule, dict):
            raise ValueError(f"check {ident!r} needs a name and {{command, expect, require}}")
        expect = rule.get("expect", "pass")
        if expect not in ("pass", "fail"):
            raise ValueError(f"check {ident}: expect must be pass or fail")
        require = rule.get("require")
        if not isinstance(require, list) or not require:
            raise ValueError(f"check {ident}: require must list what its log shows (named tests, counts, report lines)")
        out["checks"][ident] = {
            "command": _command_text(rule.get("command"), f"check {ident}: command"),
            "expect": expect,
            "require": [_pattern(p, f"check {ident}: require", HOLLOW_TEXTS) for p in require]}
    for role, rule in artifacts.items():
        if not CO.NAME.fullmatch(str(role)) or not isinstance(rule, dict):
            raise ValueError(f"artifact {role!r} needs a name and {{path, require, min_bytes}}")
        rel = rule.get("path")
        if (not isinstance(rel, str) or not rel or rel.startswith("/") or "\\" in rel or ".." in rel.split("/")
                or rel == EVIDENCE or rel == VERIFIER):
            raise ValueError(f"artifact {role}: path must be a file inside the workstream folder")
        require = rule.get("require")
        if not isinstance(require, list) or not require:
            raise ValueError(f"artifact {role}: require must list the content it must show")
        size = rule.get("min_bytes", 200)
        if not isinstance(size, int) or isinstance(size, bool) or size < 1:
            raise ValueError(f"artifact {role}: min_bytes must be a positive integer")
        out["artifacts"][role] = {"path": rel, "min_bytes": size,
                                  "require": [_pattern(p, f"artifact {role}: require", HOLLOW_TEXTS) for p in require]}
    return out


def render(topic, stream, checks, artifacts):
    text = TEMPLATE.read_text(encoding="utf-8")
    contract = json.dumps({"topic": topic, "workstream": stream, "checks": checks, "artifacts": artifacts},
                          indent=4, ensure_ascii=False)
    lines = text.splitlines(keepends=True)
    marks = [i for i, line in enumerate(lines) if line.startswith("CONTRACT = {}  #")]
    if len(marks) != 1:
        raise ValueError(f"{TEMPLATE} lost its CONTRACT line")
    lines[marks[0]] = f"CONTRACT = {contract}\n"
    return "".join(lines)


def describe(checks, artifacts):
    parts = [f"check {k} runs a command matching {v['command']!r}, {'passes' if v['expect'] == 'pass' else 'fails as planted'} "
             f"and its log shows " + ", ".join(repr(p) for p in v["require"]) for k, v in checks.items()]
    parts += [f"artifact {k} at {v['path']} (at least {v['min_bytes']} bytes) shows " + ", ".join(repr(p) for p in v["require"])
              for k, v in artifacts.items()]
    return "; ".join(parts)


def write(home, topic, stream, spec):
    """Publish the contract and its verifier; an identical retry returns the existing contract."""
    CO = _closeout()
    folder = home / "topics" / topic / "work" / stream
    if not (CO.NAME.fullmatch(topic) and CO.NAME.fullmatch(stream)) or not (folder / "BRIEF.md").is_file():
        raise ValueError(f"{topic}/{stream}: the workstream needs work/{stream}/BRIEF.md before a contract")
    if (home / "topics" / topic).is_symlink():
        raise ValueError(f"{topic} is an alias; write the contract in the real topic folder")
    missing = [key for key in FIELDS if not CO.text(spec.get(key))]
    if missing:
        raise ValueError(f"spec needs {', '.join(missing)}")
    checked = rules(spec)
    verifier = folder / VERIFIER
    body = render(topic, stream, checked["checks"], checked["artifacts"])
    if verifier.exists() and verifier.read_text(encoding="utf-8") != body:
        raise ValueError(f"{verifier} exists with other content; a pinned verifier is never rewritten")
    base = f"topics/{topic}/work/{stream}"
    hollow_probe(body, topic, stream, f"{base}/{VERIFIER}")
    contract = {"schema": LANDING, "source": f"{base}/BRIEF.md", "topic": topic, "workstream_id": stream,
                "portfolio_gate": spec["portfolio_gate"].strip(), "next_task": spec["next_task"].strip(),
                "owner": spec["owner"].strip(), "evidence_path": f"{base}/{EVIDENCE}",
                "landing_test": (spec["landing_test"].strip() + f" Evidence is the {RECEIPT} receipt at {base}/{EVIDENCE}, "
                                 f"naming the commission that did the work; the pinned {VERIFIER} requires: "
                                 + describe(checked["checks"], checked["artifacts"]) + "; every retained file postdates "
                                 "that commission's launch."),
                "midpoint": "half-allowance",
                "verification": {"path": f"{base}/{VERIFIER}", "sha256": hashlib.sha256(body.encode("utf-8")).hexdigest()}}
    path = folder / "LANDING.json"
    if path.exists():
        existing, _ = CO.read_record(path)
        if existing != contract:
            raise ValueError(f"{path} exists with another contract; archive it first or write the next workstream's")
    if not verifier.exists():
        verifier.write_text(body, encoding="utf-8")
    if not path.exists():
        CO.publish_record(path, contract, ())
    probe(home, contract)
    return contract


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--home", type=Path, default=Path.home() / ".vrooli/research")
    parser.add_argument("action", choices=("write", "check"))
    parser.add_argument("topic", nargs="?")
    parser.add_argument("workstream", nargs="?")
    parser.add_argument("--receipt", type=Path, help="JSON spec for write")
    args = parser.parse_args()
    home = args.home.expanduser().absolute()
    try:
        if args.action == "write":
            if not (args.topic and args.workstream and args.receipt):
                raise ValueError("write needs TOPIC ID --receipt SPEC.json")
            spec = json.loads(args.receipt.read_text(encoding="utf-8"))
            print(json.dumps(write(home, args.topic, args.workstream, spec), indent=2, ensure_ascii=False))
            return 0
        pairs = [(args.topic, args.workstream)] if args.topic else list(contracts(home))
        found = [line for topic, stream in pairs for line in check(home, topic, stream)]
        print(json.dumps({"checked": len(pairs), "problems": found}, indent=2, ensure_ascii=False))
        return 1 if found else 0
    except (OSError, ValueError) as exc:
        print(exc, file=sys.stderr)
        return 2


if __name__ == "__main__":
    raise SystemExit(main())
