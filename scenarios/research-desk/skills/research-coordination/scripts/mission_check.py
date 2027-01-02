#!/usr/bin/env python3
"""Check research topics and render the portfolio, from each topic's model.

Usage:
  mission_check.py <research-home> [--topic NAME] [--json] [--write-readme]

A topic is its MISSION.md (the operator's words, end state, mode, approval flow, boundaries,
exemplar and traps: references/mission.md) and its model/ folder (workstreams, Later rows,
dimensions, retirement, finish lines and moves: docs/concepts/MODEL.md). Every workstream, Later,
dimension and retirement fact comes from model/MODEL.json through model.py's evaluator; MISSION.md
is read only for its prose. Nothing here parses a mission table.

Every real topic folder is checked (a named symlink selects its owning topic). An error makes a
window fail (no Mode, a missing section, no model, nothing open to plan) and refuses a launch;
everything else is a warning that names what to fix (R1). Exit 0 when no errors, 1 when any topic
has errors, 2 on bad usage. --write-readme replaces the block between the portfolio markers in
<research-home>/README.md with the rendered table.

Status words (one per workstream row; `workstreams` in --json counts them):
  open      decided open in the model, no finish line reached, and no live commission plans it
  active    open, and a live commission's PACKET.json plans it (see live_workstreams)
  landed    model state `landed` (landed before the model), or finish `finished`, `watching`
            or `handed-over` in status: a workstream lands only when its finish line says so
  proposed, paused, declined
            the model's decided state
  retired   the workstream's own state, or every unlanded workstream of a topic whose model is
            retired (a retired topic keeps its landings)
Nothing waits on the operator, so no status word does.
"""

from __future__ import annotations

import argparse
import datetime as dt
import json
import re
import subprocess
import sys
import time
from dataclasses import dataclass, field
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import model  # noqa: E402

MODES = ("build", "propose-then-build", "gated-effect", "artifact", "evidence")
STATUSES = ("open", "active", "landed", "proposed", "paused", "declined", "retired")
LIVE = ("open", "active")  # work an owner can take now; a window plans only these
FINISHED = ("finished", "watching", "handed-over")  # finish states that land a workstream
REQUIRED_SECTIONS = (
    "Operator intent (verbatim)",
    "End state",
    "Approval flow",
    "Real boundaries",
    "Exemplar",
    "Not this",
)
# What the model replaced. A MISSION.md still carrying one keeps two systems, so it is an error that refuses a
# launch (brief 3B removed them from every topic on 2026-12-04; the removed text is in each topic's history/).
LEGACY_SECTIONS = ("Scorecard", "Workstreams", "Later")
LEGACY_RETIRED = re.compile(r"^Retired:\s*\S", re.MULTILINE)
# Self-shrinking qualifiers that turned build missions into evidence missions.
SHRINKING = (
    "decision-ready",
    "evidence for a decision",
    "narrower recommendation",
    "narrower scope",
    "foundation for later",
    "if justified",
)
MIN_WORKSTREAM_HOURS = 20
LIMITS = HERE.parent / "templates" / "limits.json"
RECEIPT_HEADING = re.compile(
    r"^#{2,3} .*(cohort update|hourly|delta screen|probe|datapoint|\b20\d\d-\d\d-\d\d\b)",
    re.IGNORECASE,
)


@dataclass
class Workstream:
    """One model workstream with its computed status."""
    ident: str
    destination: str
    size: tuple[float, float]
    showcase: str
    status: str
    shape: str = ""
    next_move: str | None = None
    why: str = ""
    behind: bool | None = None
    needed_by: str | None = None
    finish: str = ""
    remaining: float = 0.0  # agent-hours left: size high less hours spent (model.plan's `remaining`)
    history: bool = False  # model state `landed`: landed before the model existed
    moved: str = ""  # date of the workstream's newest reading or move

    @property
    def magnitude(self) -> str:
        lo, hi = (int(x) if float(x).is_integer() else x for x in self.size)
        return f"{lo}–{hi} agent-hours"


@dataclass
class Later:
    ident: str
    outcome: str
    size: tuple[float, float]


@dataclass
class TopicReport:
    topic: str
    mode: str = ""
    architect_pass: str = ""
    ambition_review: str = ""
    retired: str = ""
    model_ok: bool = False
    status_at: str | None = None
    workstreams: list[Workstream] = field(default_factory=list)
    later: list[Later] = field(default_factory=list)
    dimensions: list[dict] = field(default_factory=list)
    errors: list[str] = field(default_factory=list)
    warnings: list[str] = field(default_factory=list)

    def count(self, status: str) -> int:
        return sum(1 for w in self.workstreams if w.status == status)

    def behind(self) -> int:
        return sum(1 for w in self.workstreams if w.behind and w.status in LIVE)

    def finished(self) -> int:
        """Workstreams whose finish line the model says is reached (not history rows that landed before it)."""
        return sum(1 for w in self.workstreams if w.finish in FINISHED and not w.history)

    def open_hours(self) -> float:
        """Agent-hours still open: each open workstream's remaining size plus each open Later row's high size."""
        if self.retired:
            return 0
        hours = sum(w.remaining for w in self.workstreams if w.status in LIVE)
        return round(hours + sum(x.size[1] for x in self.later), 1)

    def as_dict(self) -> dict:
        return {
            "topic": self.topic,
            "mode": self.mode,
            "architect_pass": self.architect_pass,
            "ambition_review": self.ambition_review,
            "retired": self.retired,
            "model_ok": self.model_ok,
            "status_at": self.status_at,
            "workstreams": {s: self.count(s) for s in STATUSES} | {"later": len(self.later)},
            "behind": self.behind(),
            "finished": self.finished(),
            "workstream_rows": [
                {"id": w.ident, "destination": w.destination, "magnitude": w.magnitude, "showcase": w.showcase,
                 "status": w.status, "shape": w.shape, "next_move": w.next_move, "why": w.why,
                 "behind": w.behind, "needed_by": w.needed_by, "finish": w.finish}
                for w in self.workstreams
            ],
            "later": [{"id": x.ident, "outcome": x.outcome,
                       "magnitude": Workstream(x.ident, x.outcome, x.size, "", "open").magnitude} for x in self.later],
            "dimensions": self.dimensions,
            "open_hours": self.open_hours(),
            "errors": self.errors,
            "warnings": self.warnings,
        }


def split_sections(text: str) -> dict[str, str]:
    """MISSION.md's `## ` sections by heading (prose; the model holds every table)."""
    sections: dict[str, str] = {}
    current = None
    lines: list[str] = []
    for line in text.splitlines():
        if line.startswith("## "):
            if current is not None:
                sections[current] = "\n".join(lines).strip()
            current = line[3:].strip()
            lines = []
        elif current is not None:
            lines.append(line)
    if current is not None:
        sections[current] = "\n".join(lines).strip()
    return sections


def table_rows(body: str) -> list[list[str]]:
    """Read retained mission tables for historical reports."""
    rows = []
    for line in body.splitlines():
        line = line.strip()
        if not line.startswith("|"):
            continue
        cells = [c.strip() for c in line.strip("|").split("|")]
        if not all(re.fullmatch(r":?-{3,}:?", c) for c in cells if c):
            rows.append(cells)
    return rows[1:]


LIVE_WRITE_HOURS = 3  # a live supervisor overwrites its STATE.md header at every hourly review


def live_workstreams(home: Path) -> dict[str, set[str]]:
    """Read active workstream claims from retained state within the recorded allowance."""
    out: dict[str, set[str]] = {}
    cohorts = home / "cohorts"
    now = time.time()
    for state in cohorts.glob("*/STATE.md") if cohorts.is_dir() else []:
        try:
            if now - state.stat().st_mtime > LIVE_WRITE_HOURS * 3600:
                continue
            with state.open(encoding="utf-8") as handle:
                header = handle.read(8192).split("\n## ", 1)[0]
            claims = dict(line.split(": ", 1) for line in header.splitlines()
                          if line.startswith(("Goal: ", "allowance_end: ")))
            if claims.get("Goal") != "active":
                continue
            allowance = claims.get("allowance_end")
            if allowance:
                end = dt.datetime.fromisoformat(allowance.replace("Z", "+00:00"))
                if end.tzinfo is None or end.timestamp() <= now:
                    continue
            packet = json.loads((state.parent / "PACKET.json").read_text(encoding="utf-8"))
        except (OSError, ValueError):
            continue
        for topic, ws in planned(packet):
            out.setdefault(topic, set()).add(ws)
    return out


def planned(packet: dict) -> list[tuple[str, str]]:
    """(topic, workstream) pairs a packet gives owners: its plan's rows, else the spec's order or targets."""
    rows = ((packet.get("plan") or {}).get("rows")) if isinstance(packet, dict) else None
    if isinstance(rows, list):
        return [(r["topic"], r["ws"]) for r in rows if isinstance(r, dict) and isinstance(r.get("topic"), str)
                and isinstance(r.get("ws"), str)]
    spec = packet.get("spec") if isinstance(packet, dict) else None
    if not isinstance(spec, dict):
        return []
    pairs = [(t, i) for t, ids in (spec.get("order") or {}).items() if isinstance(ids, list) for i in ids
             if isinstance(i, str)]
    pairs += [(x["topic"], x["id"]) for x in spec.get("landing_targets") or []
              if isinstance(x, dict) and isinstance(x.get("topic"), str) and isinstance(x.get("id"), str)]
    return pairs


def status_word(row: dict, ws: dict, retired: bool, live: set[str]) -> str:
    """The one word for a workstream (module docstring)."""
    if ws["state"] == "landed" or row["finish"]["state"] in FINISHED:
        return "landed"
    if retired or ws["state"] == "retired":
        return "retired"
    if ws["state"] != "open":
        return ws["state"]
    return "active" if ws["id"] in live else "open"


def newest_dates(topic: model.Topic) -> dict[str, str]:
    """Each workstream's newest reading or move date."""
    out: dict[str, str] = {}
    for line in topic.readings + topic.moves:
        day = line["at"][:10]
        if day > out.get(line["ws"], ""):
            out[line["ws"]] = day
    return out


def status_file(rep: TopicReport, topic: model.Topic) -> None:
    """When the certified STATUS.json was computed, and whether it is older than its inputs."""
    path = topic.dir / "STATUS.json"
    try:
        stored = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        rep.warnings.append(f"no certified STATUS.json yet: run `model.py status --topic {rep.topic}`")
        return
    rep.status_at = stored.get("computed_at")
    inputs = [topic.dir / n for n in ("readings.jsonl", "moves.jsonl", "BUDGET.json")]
    newer = [p.name for p in inputs if p.is_file() and p.stat().st_mtime > path.stat().st_mtime]
    if stored.get("model_sha256") != model.hashlib.sha256(topic.model_bytes).hexdigest():
        newer.insert(0, "MODEL.json")
    if newer:
        rep.warnings.append(f"STATUS.json ({rep.status_at}) is older than {', '.join(newer)}: "
                            f"run `model.py status --topic {rep.topic}`")


def check_model(rep: TopicReport, home: Path, live: dict[str, set[str]]) -> None:
    """Workstream, Later, dimension and retirement facts from model/MODEL.json, evaluated by model.py."""
    if not (model.model_dir(home, rep.topic) / "MODEL.json").is_file():
        rep.errors.append("no model/MODEL.json: the topic has no workstreams a window can plan (docs/concepts/MODEL.md)")
        return
    try:
        topic, status, _ = model.compute(home, rep.topic, certify=False)
    except model.UsageError as exc:
        rep.errors.append(f"model: {exc}")
        return
    rep.model_ok = not topic.problems
    blocking = model.blocking(topic)
    rep.errors += [f"model: {p}" for p in blocking]
    rep.warnings += [f"model: {p}" for p in topic.problems if p not in blocking]
    if status is None:
        return
    status_file(rep, topic)
    m = topic.model
    retired = m.get("retired")
    if retired:
        rep.retired = f"{retired['on']} — {retired['why']}" + (f"; reopen if {retired['reopen_if']}" if retired.get("reopen_if") else "")
    rep.dimensions = [{"id": d["id"], "name": d["name"], "target": d["target"]} for d in m.get("dimensions", [])]
    rep.later = [Later(x["id"], x["outcome"], tuple(x["size_hours"])) for x in m.get("later", [])
                 if x.get("state", "open") == "open" and not retired]
    defs, dates, mine = {w["id"]: w for w in m["workstreams"]}, newest_dates(topic), live.get(rep.topic, set())
    for row in status["workstreams"]:
        ws = defs[row["id"]]
        rep.workstreams.append(Workstream(
            row["id"], ws["title"], tuple(ws["size_hours"]), ws.get("showcase", ""), status_word(row, ws, bool(retired), mine),
            shape=row["shape"], next_move=row["next"]["move"], why=row["next"]["why"], behind=row["pace"]["behind"],
            needed_by=row["pace"]["needed_by"], finish=row["finish"]["state"], remaining=row["pace"]["remaining_hours"][1],
            moved=dates.get(row["id"], ""), history=ws["state"] == "landed"))
    if retired:
        rep.warnings.append(f"retired {rep.retired}; not commissionable (clear `retired` in model/MODEL.json to reopen it)")
        return
    for w in rep.workstreams:
        if w.status in LIVE and w.size[1] < MIN_WORKSTREAM_HOURS:
            rep.warnings.append(f"{w.ident}: {w.size[1]:g} h is a task, not a workstream; fold it into a larger one")
    staffable = sum(1 for w in rep.workstreams if w.status in LIVE)
    if not any(w.status in LIVE + ("proposed", "paused") for w in rep.workstreams):
        rep.warnings.append("every workstream is landed, retired or declined: record the topic's retirement in "
                            "model/MODEL.json `retired`, or add work with an architect pass")
    elif staffable < 1 and not any(w.status == "proposed" for w in rep.workstreams):
        rep.warnings.append("paused: no open workstream; not commissionable until a workstream is reopened in model/MODEL.json")
    elif staffable < 1:
        rep.errors.append("no open workstream: a window has nothing to plan (run an architect pass)")
    elif staffable < 3:
        rep.warnings.append(f"only {staffable} open workstreams; keep at least two, and add or promote a third when possible")


def check_mission(topic: str, path: Path, live: dict[str, set[str]] | None = None) -> TopicReport:
    """One topic: MISSION.md's prose at `path` and the model beside it."""
    rep = TopicReport(topic)
    home = path.parent.parent.parent
    check_model(rep, home, live_workstreams(home) if live is None else live)
    if not path.is_file():
        rep.errors.append("MISSION.md missing (references/mission.md)")
        return rep
    text = path.read_text(encoding="utf-8")
    m = re.search(r"^Mode:\s*(\S+)", text, re.MULTILINE)
    rep.mode = m.group(1) if m else ""
    if rep.mode not in MODES:
        rep.errors.append(f"Mode line missing or not one of {', '.join(MODES)}")
    m = re.search(r"Last architect pass:\s*([0-9-]+)", text)
    rep.architect_pass = m.group(1) if m else ""
    if not rep.architect_pass:
        rep.warnings.append("missing 'Last architect pass: <date>'")
    m = re.search(r"Last ambition review:\s*([^\n]+)", text)
    rep.ambition_review = m.group(1).strip() if m else ""
    if not rep.ambition_review:
        rep.warnings.append("missing 'Last ambition review:'")
    elif rep.ambition_review.lower().startswith("pending"):
        rep.warnings.append("ambition review pending: run the ambition brief in templates/review-briefs.md before staffing")

    sections = split_sections(text)
    legacy = [f"a {name} table" if name != "Later" else "a Later list" for name in LEGACY_SECTIONS if name in sections]
    legacy += ["a `Retired:` line"] if LEGACY_RETIRED.search(text) else []
    if legacy:
        rep.errors.append(
            f"MISSION.md still carries {', '.join(legacy)}; model/MODEL.json holds them now, so delete them (two systems)")
    if rep.retired:
        return rep

    for name in REQUIRED_SECTIONS:
        if not sections.get(name):
            rep.errors.append(f"section '## {name}' missing or empty")
    intent = sections.get("Operator intent (verbatim)", "")
    if intent and not re.search(r'^>\s*["“]', intent, re.MULTILINE):
        rep.warnings.append("Operator intent has no quoted operator words ('> \"...\"')")
    end_state = sections.get("End state", "").lower()
    if rep.mode != "evidence":
        for phrase in SHRINKING:
            if phrase in end_state:
                rep.warnings.append(f"End state contains self-shrinking qualifier '{phrase}'")
    boundaries = [l for l in sections.get("Real boundaries", "").splitlines() if l.strip().startswith("- ")]
    if len(boundaries) > 6:
        rep.warnings.append(f"{len(boundaries)} real boundaries; six or fewer, human-owned limits only")
    traps = [l for l in sections.get("Not this", "").splitlines() if l.strip().startswith("- ")]
    if sections.get("Not this") and len(traps) < 2:
        rep.warnings.append("Not this names fewer than two traps")
    size, ceiling = len(text.encode("utf-8")), mission_ceiling()
    if ceiling and size > ceiling:
        rep.warnings.append(f"MISSION.md is {size:,} bytes, over the {ceiling:,} an owner should read at start; "
                            "the next architect pass tidies it: receipts and evidence go to the topic LEDGER.md, operator words stay")
    return rep


def mission_ceiling() -> int | None:
    """templates/limits.json ceilings.mission_bytes; None when the file is absent (the script runs alone)."""
    try:
        return json.loads(LIMITS.read_text(encoding="utf-8"))["ceilings"]["mission_bytes"]
    except (OSError, ValueError, KeyError):
        return None


def check_readme(rep: TopicReport, readme: Path) -> None:
    if not readme.exists():
        rep.warnings.append("README.md missing")
        return
    text = readme.read_text(encoding="utf-8")
    if "MISSION.md" not in text[:1500]:
        rep.warnings.append("README does not link MISSION.md near the top")
    if model.README_START not in text or model.README_END not in text:
        rep.warnings.append("README has no model status block; add the `model:status` markers under its title "
                            "and run `model.py status`")
    receipts = [l for l in text.splitlines() if RECEIPT_HEADING.match(l)]
    if len(receipts) > 2:
        rep.warnings.append(f"README carries {len(receipts)} per-run receipt headings; move them to LEDGER.md")


def topics(home: Path, only: str | None) -> list[Path]:
    root = home / "topics"
    if not root.is_dir():
        raise SystemExit(f"no topics/ under {home}")
    entries = {p.name: p for p in sorted(root.iterdir()) if not p.name.startswith(".")}
    canonical = {name: p for name, p in entries.items() if not p.is_symlink() and p.is_dir()}
    if not only:
        return list(canonical.values())
    if only in canonical:
        return [canonical[only]]
    alias = entries.get(only)
    if alias and alias.is_symlink():
        try:
            target = alias.resolve(strict=True)
            relative = target.relative_to(root.resolve(strict=True))
            if target.is_dir() and relative.parts and relative.parts[0] in canonical:
                return [canonical[relative.parts[0]]]
        except (OSError, RuntimeError, ValueError):
            pass
    raise SystemExit(f"topic {only!r} not found")


def portfolio(home: Path, only: str | None = None) -> list[TopicReport]:
    """Every selected topic checked: mission prose, model, README and verdict files."""
    live = live_workstreams(home)
    reports = []
    for tdir in topics(home, only):
        rep = check_mission(tdir.name, tdir / "MISSION.md", live)
        check_readme(rep, tdir / "README.md")
        reports.append(rep)
    check_verdicts(home, reports)
    return reports


def render_markdown(reports: list[TopicReport]) -> str:
    """The portfolio table: what the models say, not whether the files are well formed (check output carries that)."""
    lines = [
        "| Topic | Mode | Open | Active | Behind | Landed | Open agent-hours | Status computed |",
        "|---|---|---|---|---|---|---|---|",
    ]
    for r in reports:
        label = f"{r.topic} (retired)" if r.retired else r.topic
        counts = (0, 0, 0) if r.retired else (r.count("open"), r.count("active"), r.behind())
        lines.append(
            f"| [{label}](topics/{r.topic}/MISSION.md) | {r.mode or '—'} | {counts[0]} | {counts[1]} | {counts[2]} "
            f"| {r.count('landed')} | {r.open_hours():g} | {(r.status_at or 'never')[:10]} |"
        )
    return "\n".join(lines)


def goalhome_topic(destination_ref: str, goalhome_path: str, home: Path) -> str | None:
    """Return a topic only for an explicit research-topic path in an Agent Manager row."""
    candidates = (destination_ref.removeprefix("path:"), goalhome_path)
    root = home.resolve()
    for raw in candidates:
        if not raw:
            continue
        path = Path(raw)
        if not path.is_absolute():
            path = root / path
        try:
            rel = path.resolve(strict=False).relative_to(root)
        except (OSError, ValueError, RuntimeError):
            continue
        if len(rel.parts) >= 2 and rel.parts[0] == "topics":
            return rel.parts[1]
    return None


def _value(obj: dict, *names):
    for name in names:
        if name in obj:
            return obj[name]
    return None


def score_report(home: Path, board_pages: list[dict]) -> dict:
    """Project topic score fields from Agent Manager's effort board, preserving absent facts as unknown."""
    topics_here = topics(home, None)
    by_topic: dict[str, list[dict]] = {p.name: [] for p in topics_here}
    for page in board_pages:
        for row in page.get("rows", []):
            if not isinstance(row, dict):
                continue
            enrollment = row.get("enrollment") or {}
            goal = row.get("goalHome") or row.get("outcome") or {}
            topic = goalhome_topic(str(enrollment.get("destinationRef") or ""),
                                   str(goal.get("path") or ""), home)
            if topic in by_topic:
                by_topic[topic].append(row)
    output = []
    for topic in topics_here:
        matches = by_topic[topic.name]
        if not matches:
            output.append({"topic": topic.name, "today": None, "target": None, "trend": None,
                           "source": "Agent Manager effort board", "gaps": [
                               "no Agent Manager effort is explicitly enrolled against this research topic",
                               "current measurement and target are unavailable",
                               "trend history is not exposed by the effort board"],
                           "next_owner": "Agent Manager / Research Desk instrumentation: enroll the topic GoalHome and expose epoch history"})
            continue
        row = matches[-1]
        goal = row.get("goalHome") or row.get("outcome") or {}
        destination = goal.get("destination") or {}
        current = goal.get("current") or {}
        today = _value(current, "value", "Value")
        if today is None:
            today = _value(goal, "currentValue", "current_value")
        target_value = _value(destination, "target", "Target", "value", "Value")
        if target_value is None:
            target_value = _value(goal, "destinationTarget", "destination_target")
        metric = _value(destination, "metric", "Metric") or _value(goal, "destinationMetric", "destination_metric")
        op = _value(destination, "op", "Op", "operator", "Operator") or _value(goal, "destinationOp", "destination_op")
        trend = goal.get("trend")
        gaps = []
        if today is None:
            gaps.append("GoalHome current value is unknown")
        if target_value is None:
            gaps.append("GoalHome destination target is unknown")
        if trend is None:
            gaps.append("Agent Manager effort board exposes no historical trend")
        output.append({"topic": topic.name, "today": today,
                       "target": ({"metric": metric, "op": op, "value": target_value}
                                  if target_value is not None or metric is not None or op is not None else None),
                       "trend": trend,
                       "source": {"effort_ref": (row.get("enrollment") or {}).get("effortRef"),
                                  "goalhome_path": goal.get("path"), "state": goal.get("state")},
                       "gaps": gaps,
                       "next_owner": "Agent Manager / Research Desk instrumentation" if gaps else None})
    return {"schema": "research-desk.topic-score/v1", "source": "Agent Manager effort board",
            "topic_count": len(topics_here), "topics": output,
            "limitations": ["unknown fields are retained as null; no elapsed time or topic value is inferred"]}


def load_effort_board(command="agent-manager", run=subprocess.run) -> list[dict]:
    """Read every board page through the supported Agent Manager CLI."""
    pages, token = [], None
    while True:
        args = [command, "effort", "board", "--json", "--page-size", "100"]
        if token:
            args.extend(("--page-token", token))
        proc = run(args, capture_output=True, text=True, check=False, timeout=60)
        if proc.returncode:
            raise RuntimeError(f"Agent Manager effort board exited {proc.returncode}: {proc.stderr.strip()}")
        try:
            page = json.loads(proc.stdout)
        except ValueError as exc:
            raise RuntimeError(f"Agent Manager effort board returned invalid JSON: {exc}") from exc
        if not isinstance(page, dict) or not isinstance(page.get("rows"), list):
            raise RuntimeError("Agent Manager effort board response has no rows array")
        pages.append(page)
        token = page.get("nextPageToken") or page.get("next_page_token")
        if not token:
            return pages


def render_score(home: Path, run=subprocess.run) -> dict:
    return score_report(home, load_effort_board(run=run))


def score_report_problems(report: dict, expected_topics: list[str]) -> list[str]:
    """Require complete topic enumeration and provenance-shaped unknowns before a score check passes."""
    rows = report.get("topics") if isinstance(report, dict) else None
    if report.get("source") != "Agent Manager effort board" or not isinstance(rows, list):
        return ["score report has no Agent Manager source or topic rows"]
    names = [row.get("topic") for row in rows if isinstance(row, dict)]
    if len(names) != len(rows) or len(names) != len(expected_topics) or set(names) != set(expected_topics):
        return [f"score report topic coverage mismatch: expected {len(expected_topics)}, got {len(names)}"]
    problems = []
    for row in rows:
        if not all(key in row for key in ("today", "target", "trend", "source", "gaps", "next_owner")):
            problems.append(f"{row.get('topic')}: missing score/provenance fields")
            continue
        if not isinstance(row["gaps"], list):
            problems.append(f"{row['topic']}: gaps must be a list")
            continue
        if isinstance(row["source"], dict):
            if not row["source"].get("effort_ref") or not row["source"].get("goalhome_path"):
                problems.append(f"{row['topic']}: matched score lacks effort_ref or GoalHome path")
        elif row["source"] != "Agent Manager effort board":
            problems.append(f"{row['topic']}: unknown score lacks source route")
        for field_name in ("today", "target", "trend"):
            if row[field_name] is None and not row["gaps"]:
                problems.append(f"{row['topic']}: unknown {field_name} lacks a named gap")
    return problems


PORTFOLIO_START = "<!-- portfolio:start (generated by mission_check.py --write-readme) -->"
PORTFOLIO_END = "<!-- portfolio:end -->"


def write_readme(home: Path, table: str) -> None:
    readme = home / "README.md"
    text = readme.read_text(encoding="utf-8")
    if PORTFOLIO_START not in text or PORTFOLIO_END not in text:
        raise SystemExit(f"{readme} has no portfolio markers; add {PORTFOLIO_START} and {PORTFOLIO_END}")
    head, rest = text.split(PORTFOLIO_START, 1)
    _, tail = rest.split(PORTFOLIO_END, 1)
    readme.write_text(f"{head}{PORTFOLIO_START}\n{table}\n{PORTFOLIO_END}{tail}", encoding="utf-8")


SOURCED_SINCE = "2026-11-15T12"  # hand verdicts written from here on carry a Source: line (inbox.py verdict)


def check_verdicts(home: Path, reports: list["TopicReport"]) -> None:
    """Warn on hand verdicts whose words may not be the operator's about that topic.

    A later `provenance correction` entry voids the verdicts above it. Of the rest, warn when the
    same words were filed as verdicts on different topics (a stance pasted per topic), or when a
    verdict written since SOURCED_SINCE has no `Source:` line.
    """
    found = []
    for path in sorted(home.glob("reviews/*/VERDICTS.md")) + sorted(home.glob("topics/*/history/VERDICTS*.md")):
        live = []
        for block in re.split(r"(?m)^(?=### )", path.read_text(encoding="utf-8", errors="replace"))[1:]:
            head, _, body = block.partition("\n")
            if "provenance correction" in head:
                live = []
                continue
            m = re.match(r"### (\S+) · verdict ([a-z0-9, -]+?)\s*(?:[A-Za-z0-9_-]*[A-Z][A-Za-z0-9_-]*)?\s*· via hand", head)
            if m:
                words = " ".join(l for l in body.split("\n") if not l.startswith("Source:")).split()
                live.append({"at": m.group(1), "topics": [t for t in re.split(r"[,\s]+", m.group(2)) if t],
                             "key": " ".join(words[:12]).strip("\"“”").lower(), "sourced": "\nSource:" in "\n" + body,
                             "file": path.relative_to(home)})
        found += live
    spread: dict[str, set] = {}  # words -> the topic sets of the separate entries carrying them
    for v in found:
        spread.setdefault(v["key"], set()).add(tuple(v["topics"]))
    by_topic = {r.topic: r for r in reports}
    for v in found:
        for t in v["topics"]:
            r = by_topic.get(t)
            if not r:
                continue
            if v["key"] and len(spread[v["key"]]) > 1:
                r.warnings.append(f"verdict {v['at']} in {v['file']}: the same words were filed as {len(spread[v['key']])} "
                                  "separate topic verdicts; check that the operator said them about this one (research-review)")
            elif not v["sourced"] and v["at"] >= SOURCED_SINCE:
                r.warnings.append(f"verdict {v['at']} in {v['file']} has no Source: line; it may not be the operator's words")


def main(argv: list[str]) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("home", type=Path, nargs="?", default=Path.home() / ".vrooli" / "research")
    ap.add_argument("--topic")
    ap.add_argument("--json", action="store_true")
    ap.add_argument("--score", action="store_true", help="render today, target and trend from Agent Manager GoalHome")
    ap.add_argument("--strict-score", action="store_true", help="fail when any real topic lacks a computed value, target or trend")
    ap.add_argument("--write-readme", action="store_true", help="regenerate the portfolio block in README.md")
    args = ap.parse_args(argv)

    if args.score:
        if args.topic:
            ap.error("--score covers every real topic; omit --topic")
        try:
            result = render_score(args.home)
        except (OSError, RuntimeError, subprocess.TimeoutExpired) as exc:
            print(f"ERROR score source: {exc}", file=sys.stderr)
            return 1
        problems = score_report_problems(result, [p.name for p in topics(args.home, None)])
        if args.strict_score:
            incomplete = [row["topic"] for row in result["topics"]
                          if row.get("today") is None or row.get("target") is None or row.get("trend") is None]
            if incomplete:
                problems.append(f"{len(incomplete)} topics lack a computed value, target or trend (first: {', '.join(incomplete[:5])})")
        if problems:
            print("ERROR score report: " + "; ".join(problems), file=sys.stderr)
            return 1
        if args.json:
            print(json.dumps(result, indent=2, ensure_ascii=False))
        else:
            print("| Topic | Today | Target | Trend | Gaps |")
            print("|---|---:|---|---|---|")
            for row in result["topics"]:
                print(f"| {row['topic']} | {row['today'] if row['today'] is not None else 'unknown'} | "
                      f"{json.dumps(row['target'], ensure_ascii=False) if row['target'] is not None else 'unknown'} | "
                      f"{row['trend'] if row['trend'] is not None else 'unknown'} | "
                      f"{' ; '.join(row['gaps']) if row['gaps'] else '—'} |")
            print(f"\n{result['topic_count']} real topics; unknowns are explicit; no score is inferred.")
        return 0

    reports = portfolio(args.home, args.topic)
    if args.write_readme:
        if args.topic:
            raise SystemExit("--write-readme renders the whole portfolio; omit --topic")
        write_readme(args.home, render_markdown(reports))
    if args.json:
        print(json.dumps([r.as_dict() for r in reports], indent=2, ensure_ascii=False))
    else:
        print(render_markdown(reports))
        for r in reports:
            for e in r.errors:
                print(f"ERROR {r.topic}: {e}")
            for w in r.warnings:
                print(f"warn  {r.topic}: {w}")
    return 1 if any(r.errors for r in reports) else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
