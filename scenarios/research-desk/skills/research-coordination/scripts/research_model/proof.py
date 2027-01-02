"""`model prove`: re-run a workstream's gates, build its proof packet, and file one batched closure ask (SPEC §7).

A packet is tool-built in model/proof/<ws>/<packet-id>/: PACKET.json (every gate's fresh result with its output hash,
the climb's audit and anchor inputs, cost and time per unit, known limits, recommendation and default), CARD.md (what
the operator reads on a phone) and, once asked, ASK.json. Nothing in it is written by hand; closure.py re-checks its
hash on every read. The ask goes through the desk's needs-you path (needs_you.py) into the topic's DECISIONS.md.
"""

import datetime as dt
import errno
import hashlib
import json
import os
import re
import tempfile
from pathlib import Path

from . import closure
from .cli import Verb
from .context import Context
from .quantities import receipt_time, parse_time
from .rules import ASK_DEFAULT_DAYS, ASK_PUSH_SHARE
from .status import blocking, evaluate, write_atomic
from .topic import Topic, UsageError, file_sha

CHOICES = {"land": "Accept it as done", "handover": "Hand it over to everyday operations",
           "continue": "Keep going toward a new target you name", "abandon": "Stop it without landing it"}
SECTION = "Needs you"


def sha(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def tree_state(root: Path) -> dict[str, str]:
    """Hash a topic tree so an isolated proof run can detect concurrent/outside writes."""
    state = {}
    for path in sorted(root.rglob("*"), key=lambda item: str(item)):
        relative = str(path.relative_to(root))
        info = path.lstat()
        metadata = f"{info.st_mode}:{info.st_size}:{info.st_mtime_ns}:{info.st_ino}"
        if path.is_symlink():
            state[relative] = "link:" + os.readlink(path) + ":" + metadata
        elif path.is_file():
            state[relative] = "file:" + (file_sha(path) or "missing") + ":" + metadata
        elif path.is_dir():
            state[relative] = "dir:" + metadata
    return state


def ws_status(topic: Topic, ws_id: str, now: dt.datetime) -> tuple[dict, dict, closure.Case]:
    if blocking(topic):
        raise UsageError(f"{topic.name}: the model has problems: {'; '.join(blocking(topic))}")
    status, _ = evaluate(topic, now)
    row = next((w for w in status["workstreams"] if w["id"] == ws_id), None)
    if row is None:
        raise UsageError(f"{topic.name}: no workstream {ws_id}")
    ws = next(w for w in topic.model["workstreams"] if w["id"] == ws_id)
    return row, ws, closure.Case(Context(topic, now), ws)


# --- gates ----------------------------------------------------------------------------------------------------------

def rerun_gates(topic: Topic, ws: dict, row: dict, timeout: int) -> list[dict]:
    """Every gate re-run now through model_checks (a receipt and, when known, a reading each): a reach's finish checks
    (with the operator's added ones), every other shape's checks."""
    import model_checks  # the one runner of checks; it records receipts and readings
    finish = set(ws.get("finish", {}).get("checks", [])) | set(((row["closure"] or {}).get("target") or {}).get("checks", []))
    gates = []
    for check in topic.model.get("checks", []):
        if check["workstream"] != ws["id"] or (ws["shape"] == "reach" and check["id"] not in finish):
            continue
        spec = check.get("results") if isinstance(check.get("results"), dict) else None
        for target in check["targets"]:
            gate = {"check": check["id"], "name": check["name"], "target": target}
            if spec is None and not check.get("command"):
                gates.append({**gate, "method": None, "state": "unrunnable",
                              "why": "no command or results rule: it cannot be re-run"})
                continue
            if spec is not None:
                problems = model_checks.check_rule(spec)
                result = None if problems else model_checks.evaluate(topic.dir.parent, spec, target)
            else:
                before = tree_state(topic.dir)
                result = model_checks.run_command(topic.dir.parent, check["command"], target, timeout,
                                                  sandbox_topic=topic.dir)
                after = tree_state(topic.dir)
                isolation = result["detail"].setdefault("isolation", {"state": "unavailable"})
                if before != after:
                    isolation.update(state="outside-change", reason="the topic tree changed during the isolated check")
                    result["value"] = None
                    result["detail"]["unknown"] = isolation["reason"]
                elif isolation.get("state") == "enforced":
                    isolation["outside_tree_unchanged"] = True
                problems = [result["detail"]["refused"]] if "refused" in result["detail"] else []
            if problems:
                gates.append({**gate, "method": "results" if spec else "command", "state": "refused", "why": "; ".join(problems)})
                continue
            row_ = model_checks.record(topic, check, target, "results" if spec else "command", result, spec)
            receipt = Path(row_["receipt"])
            data = json.loads(receipt.read_text(encoding="utf-8"))
            output = (data.get("stdout_tail") or "") + "\0" + (data.get("stderr_tail") or "") + "\0" + json.dumps(
                {"files": data.get("files") or [], "isolated_output": data.get("isolated_output") or [],
                 "isolation": data.get("detail", {}).get("isolation")}, sort_keys=True)
            isolation = data.get("detail", {}).get("isolation")
            gates.append({**gate, "method": row_["method"], "state": data["state"], "value": data["value"],
                          "exit_code": data.get("exit_code"), "measured_at": data.get("measured_at"),
                          "wall_s": data.get("wall_s"), "output_sha256": sha(output.encode("utf-8")),
                          "isolation": isolation,
                          "receipt": str(receipt), "receipt_sha256": file_sha(receipt),
                          "why": row_.get("unknown") or row_.get("rejected")})
    return gates


# --- the packet -----------------------------------------------------------------------------------------------------

def inputs(topic: Topic, ws: dict, args) -> tuple[dict, list[str]]:
    """A climb's two required inputs: a blind audit by a session other than the makers, and the anchor comparison."""
    if ws["shape"] != "climb":
        return {}, []
    makers = sorted({m.get("by") for m in topic.moves if m["ws"] == ws["id"] and m.get("by")})
    audit, anchors, missing = getattr(args, "audit", None), getattr(args, "anchors", None), []
    by = getattr(args, "audit_by", None)
    slot = {"blind_audit": {"path": str(audit) if audit else None, "sha256": file_sha(audit) if audit else None,
                            "by": by, "makers": makers},
            "anchor_comparison": {"path": str(anchors) if anchors else None,
                                  "sha256": file_sha(anchors) if anchors else None}}
    if not (audit and audit.is_file()):
        missing.append("a blind audit by a session other than the makers (--audit FILE --audit-by SESSION)")
    elif not by or by in makers:
        missing.append(f"the blind audit's author must be named and must not be a maker ({', '.join(makers) or 'none recorded'})")
    if not (anchors and anchors.is_file()):
        missing.append("the anchor comparison: the best work scored against the lane's anchors (--anchors FILE)")
    return slot, missing


def known_limits(row: dict, gates: list[dict]) -> list[str]:
    out = [f"{g['check']} on {g['target']}: {g['state']}" + (f" ({g['why']})" if g.get("why") else "")
           for g in gates if g["state"] != "pass"]
    out += [f"{k} reading ({x['metric'] or k}) is {x['state']}" for k, x in row["readings"].items() if x["state"] != "known"]
    out += [g["what"] for g in row["gaps"] if not g["what"].startswith(("closure:", "good reading", "cheap reading",
                                                                         "fast reading", "sound reading"))]
    return list(dict.fromkeys(out))


def recommendation(row: dict, holds: bool) -> dict:
    why = row["closure"]["entry"]["why"]
    if not holds:
        return {"choice": "continue", "why": "the entry condition does not hold, so nothing is ready to end"}
    if why.startswith("exhausted"):
        return {"choice": "abandon", "why": f"{why}; continuing needs a new route the operator names"}
    if row["shape"] == "run":
        return {"choice": "handover", "why": why}
    return {"choice": "land", "why": why}


def reading_text(x: dict) -> str:
    """A per-currency cost is a map; currencies never add."""
    value = x["value"]
    if isinstance(value, dict):
        return ", ".join(f"{v} {c}" for c, v in value.items() if v is not None) or "unknown"
    return "unknown" if value is None else f"{value} {x['unit'] or x['metric'] or ''}".strip()


def card(p: dict, row: dict) -> str:
    gates = p["gates"]
    passed = sum(1 for g in gates if g["state"] == "pass")
    lines = [f"# {row['title']}", "",
             f"{p['topic']} · {p['ws']} ({p['shape']}) · built {p['built_at']} · packet {p['packet_id']}", "",
             f"**Why now:** {p['entry']['why'] or 'not ready: the entry condition does not hold'}",
             f"**Recommended:** {p['recommendation']['choice']} — {p['recommendation']['why']}",
             f"**If you say nothing:** work continues at a {p['default']['share']} share after {p['default']['after_days']} "
             "days; nothing ends.", "",
             f"## Re-run just now: {passed} of {len(gates)} passed", "", "| Check | Target | Result | Output |",
             "|---|---|---|---|"]
    lines += [f"| {g['name'].replace('|', '/')} | {g['target'].replace('|', '/')} | {g['state']} | "
              f"{(g.get('output_sha256') or '—')[:12]} |" for g in gates]
    lines += ["", "## Cost and time per unit", "", f"- Cost: {reading_text(p['cost'])}", f"- Time: {reading_text(p['time'])}"]
    if p.get("showcase"):
        lines += ["", "## What to demonstrate", "", p["showcase"]]
    if p["limits"]:
        lines += ["", "## Known limits", ""] + [f"- {x}" for x in p["limits"]]
    if p["missing"]:
        lines += ["", "## Missing: this packet cannot be asked yet", ""] + [f"- {x}" for x in p["missing"]]
    lines += ["", "## Look at", ""] + [f"- {f['what']}: {f['path']}" for f in p["files"]]
    return "\n".join(lines) + "\n"


def build(home: Path, name: str, ws_id: str, args, now: dt.datetime | None = None) -> dict:
    """Re-run, then write the packet from the state after the re-runs."""
    row, ws, case = ws_status(Topic(home, name), ws_id, now or dt.datetime.now(dt.timezone.utc))
    if row["closure"]["state"] is None:
        raise UsageError(f"refused: {ws_id} is {row['closure']['decided']}; a terminal workstream has nothing to prove")
    gates = rerun_gates(case.ctx.topic, ws, row, getattr(args, "timeout", 3600))
    built = now or dt.datetime.now(dt.timezone.utc)
    topic = Topic(home, name)
    row, ws, case = ws_status(topic, ws_id, built)
    slots, missing = inputs(topic, ws, args)
    missing = [f"{g['check']} on {g['target']} has no fresh result ({g['state']})" for g in gates
               if g["state"] not in ("pass", "fail")] + missing
    missing += [f"{g['check']} on {g['target']} was not isolated ({(g.get('isolation') or {}).get('state', 'unknown')})"
                for g in gates if g.get("method") == "command"
                and (g.get("isolation") or {}).get("state") != "enforced"]
    holds = row["closure"]["entry"]["holds"]
    files = [{"what": f"receipt {g['check']} · {g['target']}", "path": g["receipt"], "sha256": g["receipt_sha256"]}
             for g in gates if g.get("receipt")]
    files += [{"what": k.replace("_", " "), "path": v["path"], "sha256": v["sha256"]} for k, v in slots.items() if v["path"]]
    # Showcase is normally a description. Older topics can point to a file.
    # A description longer than a filesystem component is still valid prose.
    showcase = ws.get("showcase") or ""
    if showcase:
        path = topic.dir.parent / showcase
        try:
            digest = file_sha(path)
        except OSError as exc:
            if exc.errno != errno.ENAMETOOLONG:
                raise
            digest = None
        if digest is not None:
            files.append({"what": "showcase", "path": str(path), "sha256": digest})
            showcase = ""
    packet = {"schema": closure.PACKET_SCHEMA, "topic": name, "ws": ws_id, "shape": ws["shape"],
              "packet_id": built.strftime("%Y%m%dT%H%M%S%fZ"), "built_at": receipt_time(built),
              "events_at_build": len(case.times), "newest_event_at": receipt_time(case.times[-1]) if case.times else None,
              "entry": row["closure"]["entry"], "gates": gates, "gates_pass": all(g["state"] != "fail" for g in gates),
              "inputs": slots, "measure": row["measure"], "progress_move": row["next"]["move"],
              "cost": row["readings"]["cheap"], "time": row["readings"]["fast"], "limits": known_limits(row, gates),
              "recommendation": recommendation(row, holds),
              "default": {"choice": "continue", "share": f"{ASK_PUSH_SHARE.numerator}/{ASK_PUSH_SHARE.denominator}",
                          "after_days": ASK_DEFAULT_DAYS},
              "showcase": showcase, "files": files, "complete": not missing, "missing": missing}
    text = card(packet, row).encode("utf-8")
    packet["packet_hash"] = closure.packet_hash(packet, text)
    folder = topic.dir / "proof" / ws_id / packet["packet_id"]
    if folder.exists():
        raise UsageError(f"refused: packet {folder} already exists; build again in a second")
    folder.parent.mkdir(parents=True, exist_ok=True)
    stage = Path(tempfile.mkdtemp(prefix=f".{packet['packet_id']}.", dir=folder.parent))
    (stage / "CARD.md").write_bytes(text)
    (stage / "PACKET.json").write_text(json.dumps(packet, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    os.chmod(stage, 0o755)
    stage.rename(folder)
    return {"ws": ws_id, "path": str(folder), "packet_hash": packet["packet_hash"], "complete": packet["complete"],
            "gates_pass": packet["gates_pass"], "entry": packet["entry"], "missing": missing,
            "gates": f"{sum(g['state'] == 'pass' for g in gates)} of {len(gates)} passed",
            "closure": row["closure"]["state"]}


# --- the ask --------------------------------------------------------------------------------------------------------

def open_closure_ask(folder: Path) -> dict | None:
    """The topic's closure ask still open in DECISIONS.md (not answered in its inbox), if any."""
    import needs_you
    path = folder / "DECISIONS.md"
    items = needs_you.parse(path.read_text(encoding="utf-8"), SECTION, full=True)[0] if path.is_file() else []
    answered = needs_you.inbox_answers(folder)
    return next((i for i in items if i["id"].startswith("CLOSE-")
                 and not any(needs_you.names(body, i["id"]) for body in answered)), None)


def new_ask_id(folder: Path, name: str, now: dt.datetime) -> str:
    base = f"CLOSE-{re.sub(r'[^A-Z0-9]+', '-', name.upper()).strip('-')}-{now:%Y%m%d}"[:120]
    taken = " ".join(p.read_text(encoding="utf-8") for p in (folder / "DECISIONS.md", folder / "INBOX.md",
                                                               folder / "history" / "DECISIONS.md",
                                                               folder / "history" / "INBOX.md") if p.is_file())
    n = 1
    while (f"{base}-{n}" if n > 1 else base) in taken or (folder / "work" / (f"{base}-{n}" if n > 1 else base)).exists():
        n += 1
    return f"{base}-{n}" if n > 1 else base


def askable(home: Path, name: str, now: dt.datetime, ask_id: str | None) -> list[tuple[dict, dict]]:
    """Each workstream whose fresh, complete, passing packet waits to be asked, or is already in the open ask."""
    topic = Topic(home, name)
    status, _ = evaluate(topic, now)
    out = []
    for row in status["workstreams"]:
        c, p = row["closure"], (row["closure"] or {}).get("packet")
        if c["state"] in ("proving", "asking") and p and p["fresh"] and p["complete"] and p["gates_pass"] and (
                c["state"] == "proving" or (c["ask"] or {}).get("ask") == ask_id):
            out.append((row, json.loads((Path(p["path"]) / "PACKET.json").read_text(encoding="utf-8"))))
    return out


def ask_texts(name: str, ask_id: str, batch: list[tuple[dict, dict]], now: dt.datetime, silent_on: str,
              folder: Path) -> tuple[str, str, dict]:
    """(needs-you item, BRIEF.md, operational-decision.json): plain words up top, IDs and paths only in Details."""
    words = name.replace("-", " ")
    titles = [row["title"] for row, _ in batch]
    recs = [p["recommendation"]["choice"] for _, p in batch]
    rec = max(set(recs), key=recs.count)
    keys = [k for k in CHOICES if k in recs or k in ("continue", "abandon")]
    if any(row["shape"] == "run" for row, _ in batch) and "handover" not in keys:
        keys.insert(0, "handover")
    many = len(batch) > 1
    count = ("Two", "Three", "Four", "Five", "Six")[len(batch) - 2] if 1 < len(batch) < 7 else str(len(batch))
    body = [f"{count} pieces" if many else "One piece", f"of the {words} research reached the point where "
            f"{'they' if many else 'it'} can end: " + "; ".join(f"“{t}”" for t in titles) + "."]
    reasons = sorted({p["entry"]["why"] for _, p in batch})
    sentences = [" ".join(body), f"The proof was re-run on {now:%-d %B} at {now:%H:%M} UTC: " + "; ".join(reasons) + ".",
                 "Landing ends the work and keeps its evidence; continuing keeps it going toward a new target you name; "
                 "abandoning stops it.",
                 f"If you say nothing, work continues at a {batch[0][1]['default']['share']} share and nothing ends."]
    rel = lambda p: os.path.relpath(p, folder)  # noqa: E731
    details = "; ".join(f"{p['ws']}: {rel(Path(row['closure']['packet']['path']))} sha256 {p['packet_hash']}"
                        for row, p in batch)
    item = "\n".join([
        f"### {ask_id} — End {len(batch)} finished piece{'s' if many else ''} of {words}?",
        *sentences,
        f"Recommended: {rec} — {CHOICES[rec]}",
        f"Reason: {batch[recs.index(rec)][1]['recommendation']['why'][:1].upper()}{batch[recs.index(rec)][1]['recommendation']['why'][1:]}.",
        "Options: " + "; ".join(f"{k} — {CHOICES[k]}" for k in keys),
        f"If silent: continue on {silent_on}",
        f"Packet: work/{ask_id}/BRIEF.md",
        f"Explainer: work/{ask_id}/operational-decision.json",
        f"Details: proof packets {details}. Record the answer per workstream with model.py operator decide "
        f"(--ask {ask_id}, that workstream's packet hash); a stale packet is refused and re-proved.", ""])
    effects = {
        "land": "each workstream named becomes landed (a run: answer handover). Record "
                "`model.py operator decide --topic {t} --ws <ws> --ask {a} --packet <its hash> --choice land` per workstream.",
        "handover": "each workstream named becomes handed-over to everyday operations; record `--choice handover` likewise.",
        "continue": "the work goes on. With a new target in the operator's words (a higher tier, more checks, a longer "
                    "hold or a date) record `--choice continue --target '<json>'`; the target must make the entry false. "
                    "Without one, this is the default: keep going at the share, nothing ends.",
        "abandon": "each workstream named becomes retired (a proposal: declined); record `--choice abandon` with the "
                   "operator's reason.",
    }
    brief = "\n".join([
        f"# {ask_id} — closure ask for {name}", "",
        f"Checked: {receipt_time(now)} model.py prove re-ran every gate of {', '.join(p['ws'] for _, p in batch)} and built "
        "the proof packets below; each packet's hash covers its results and card.", "",
        "## Destination", "", "The operator decides whether each workstream ends. Nothing ends without that answer.", "",
        "## What changes", "", *[f"- {p['ws']} · {row['title']}: {p['entry']['why']}; recommended {p['recommendation']['choice']}. "
                                 f"Card: {Path(row['closure']['packet']['path']) / 'CARD.md'} · sha256 {p['packet_hash']}"
                                 for row, p in batch], "",
        "## Commands", "",
        f"In any directory, as the research manager: `python3 -I {Path(__file__).resolve().parents[1] / 'model.py'} "
        f"operator decide --topic {name} --ws <ws> --ask {ask_id} --packet <hash> --choice <key> --quote '<the "
        f"operator's words>' --source needs-you:{ask_id}`, then `model.py status --topic {name}`. Undo: none needed; "
        "a later decide replaces it.", "",
        "## On each answer", "",
        *[f"- `{k}`: {effects[k].format(t=name, a=ask_id)}" for k in keys],
        "- `other`: the operator's own words settle each workstream; record one decide per workstream in those words.", ""])
    page = {"situation": (f"{len(batch)} workstream{'s' if many else ''} of {words} passed {'their' if many else 'its'} "
                          f"proof again on {now:%-d %b} {now:%H:%M} UTC. Choose whether each ends.")[:480],
            "facts": [{"label": row["title"][:60],
                       "value": (f"{p['entry']['why']}; {sum(g['state'] == 'pass' for g in p['gates'])} of "
                                 f"{len(p['gates'])} gates passed on re-run; cost per unit {reading_text(p['cost'])}; "
                                 f"card {Path(row['closure']['packet']['path']) / 'CARD.md'}")[:280]}
                      for row, p in batch[:6]],
            "limit": f"Nothing ends without your answer; if silent, work continues at a "
                     f"{batch[0][1]['default']['share']} share."}
    return item, brief, page


def file_ask(home: Path, name: str, now: dt.datetime, dry: bool) -> dict | None:
    """One batched ask per topic through needs_you's validation and merge; reuses the open one, keeping its date."""
    import needs_you
    folder = home / "topics" / name
    existing = open_closure_ask(folder)
    ask_id = existing["id"] if existing else new_ask_id(folder, name, now)
    batch = askable(home, name, now, ask_id)
    if not batch:
        return None
    silent = (existing or {}).get("fields", {}).get("If silent", "")
    silent_on = silent.split(" on ", 1)[1] if " on " in silent else (now + dt.timedelta(days=ASK_DEFAULT_DAYS)).date().isoformat()
    item, brief, page = ask_texts(name, ask_id, batch, now, silent_on, folder)
    draft = f"## {SECTION}\n\n{item}"
    out = {"id": ask_id, "workstreams": [p["ws"] for _, p in batch], "item": item, "brief": brief, "page": page,
           "packet_hashes": {p["ws"]: p["packet_hash"] for _, p in batch},
           "filed": False}
    if dry:
        return out
    work = folder / "work" / ask_id
    work.mkdir(parents=True, exist_ok=True)
    write_atomic(work / "BRIEF.md", brief)
    write_atomic(work / "operational-decision.json", json.dumps(page, indent=2, ensure_ascii=False) + "\n")
    items, problems = needs_you.parse(draft, SECTION, full=True)
    target = folder / "DECISIONS.md"
    current = target.read_text(encoding="utf-8") if target.is_file() else f"# Decisions — {name.replace('-', ' ')}\n"
    have = {i["id"] for i in needs_you.parse(current, SECTION)[0]}
    problems = problems or [x for i in items for x in needs_you.packet_problems(i, folder, now)] or \
        needs_you.silence_problems(items, have)
    merged, refusal = needs_you.merge_section(current, draft, SECTION)
    if problems or refusal:
        raise UsageError("refused: the closure ask does not pass needs_you: " + "; ".join(problems or [refusal]))
    needs_you.write_atomically(target, merged)
    first = min((parse_time(p["ask"]["asked_at"]) for _, p in batch if (p.get("ask") or {}).get("ask") == ask_id),
                default=now)
    for row, p in batch:
        record = {"ask": ask_id, "asked_at": receipt_time(first), "default_on": silent_on, "item_sha256": sha(item.encode()),
                  "decisions": str(target)}
        write_atomic(Path(row["closure"]["packet"]["path"]) / "ASK.json", json.dumps(record, indent=2) + "\n")
    return {**out, "filed": True, "decisions": str(target)}


# --- the verb -------------------------------------------------------------------------------------------------------

def cmd_prove(home: Path, args) -> tuple[int, dict]:
    built = [build(home, args.topic, ws_id.strip(), args) for ws_id in args.ws.split(",") if ws_id.strip()]
    ask = file_ask(home, args.topic, dt.datetime.now(dt.timezone.utc), args.no_ask)
    selected = (ask or {}).get("packet_hashes", {})
    for packet in built:
        packet["ready"] = selected.get(packet["ws"]) == packet["packet_hash"]
        if not packet["ready"] and packet["complete"] and packet["gates_pass"] and packet["entry"]["holds"]:
            packet["missing"].append("packet no longer eligible at ask time; recheck status and newer events")
    ready = bool(built) and all(packet["ready"] for packet in built)
    return (0 if ready else 1), {"topic": args.topic, "packets": built, "ask": ask}


def prove_arguments(parser) -> None:
    parser.add_argument("--topic", required=True)
    parser.add_argument("--ws", required=True, help="workstream id, or several separated by commas (one batched ask)")
    parser.add_argument("--timeout", type=int, default=3600, help="seconds per check command (default 3600)")
    parser.add_argument("--audit", type=Path, help="climb: a blind audit by a session other than the makers")
    parser.add_argument("--audit-by", help="climb: the session that wrote the audit")
    parser.add_argument("--anchors", type=Path, help="climb: the best work scored against the lane's anchors")
    parser.add_argument("--no-ask", action="store_true", help="build packets; print the ask instead of filing it")


def show_prove(result: dict) -> None:
    for b in result["packets"]:
        state = "ready to ask" if b["ready"] else "not ready"
        print(f"{b['ws']}: {b['gates']} · {state} · closure {b['closure']} · {b['path']} · sha256 {b['packet_hash'][:16]}")
        for m in b["missing"]:
            print(f"  missing: {m}")
    ask = result["ask"]
    if ask:
        print(("filed " if ask["filed"] else "would file ") + f"{ask['id']} for {', '.join(ask['workstreams'])}")
        if not ask["filed"]:
            print(ask["item"])


VERBS = (Verb("prove", prove_arguments, cmd_prove, show_prove),)
