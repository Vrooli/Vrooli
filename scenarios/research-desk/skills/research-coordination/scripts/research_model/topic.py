"""One topic's model inputs, with every problem found while reading them."""

import hashlib
import json
import os
from pathlib import Path

from . import climb
from .climb import REF_PREFIX
from .cross_reference import cross_reference, mode_dwell_evidence_problems
from .moves import move_problems
from .quantities import events, parse_time
from .rules import CURRENCIES, DECIDE_CHOICES, OPERATOR_NEEDS, OPERATOR_SOURCES
from .schema import schema, validate
from .tiers import acquisition_checks, frozen_tiers, previous_tiers

SUPERVISION = "_supervision"  # reserved ws of readings that belong to the topic's supervision, not a workstream


class UsageError(Exception):
    """A command that cannot run as asked."""


def file_sha(path: Path) -> str | None:
    if not path.is_file():
        return None
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def research_home(arg: Path | None) -> Path:
    return (arg or Path(os.environ.get("VROOLI_RESEARCH_HOME") or Path.home() / ".vrooli" / "research")).expanduser()


def model_dir(home: Path, topic: str) -> Path:
    return home / "topics" / topic / "model"


def modelled_topics(home: Path) -> list[str]:
    topics = home / "topics"
    return sorted(p.parent.parent.name for p in topics.glob("*/model/MODEL.json") if not p.parent.parent.is_symlink())


def overall_verdict(row: dict, feedback: dict, root: Path) -> bool:
    """Apply today's scoring scope to past imports without rewriting the evidence ledger."""
    source = row["source"]
    if source["kind"] != "deliverable-records" or not row.get("version"):
        return True
    if row["version"].partition("@")[0] in feedback.get(row["ws"], ()):
        return False
    # Older imports omitted aspect. Resolve it only from a retained verdict in this topic.
    path = Path(source["ref"].split("#", 1)[0])
    if path.parent.name != "verdicts" or not path.is_relative_to(root) or ".." in path.parts:
        return True
    try:
        event = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return True
    return isinstance(event, dict) and event.get("aspect", "overall") == "overall"


class Topic:

    def __init__(self, home: Path, name: str):
        self.home, self.name, self.dir = home, name, model_dir(home, name)
        self.problems: list[str] = []
        self.warnings: list[str] = []
        self.root = schema()
        path = self.dir / "MODEL.json"
        if not path.is_file():
            raise UsageError(f"{name}: {path} does not exist")
        self.model_bytes = path.read_bytes()
        try:
            self.model = json.loads(self.model_bytes)
        except json.JSONDecodeError as exc:
            raise UsageError(f"{name}: MODEL.json is not JSON ({exc})") from exc
        self.problems += [f"MODEL.json {e}" for e in validate(self.model, self.root, self.root)]
        if not self.problems:
            self.problems += cross_reference(self.model)
            self.problems += mode_dwell_evidence_problems(self.model, self.home)
            unacquired_problems, self.warnings = acquisition_checks(self.model, self.dir.parent)
            self.problems += unacquired_problems
        self.readings, self.rejected_readings = self._lines("readings.jsonl", "readingLine", self.reading_problems)
        # Reclassification must also apply to verdicts already in the append-only ledger.
        if not self.problems:
            feedback = {w["id"]: set(w.get("judge", {}).get("feedback_only_ids", []))
                        for w in self.model["workstreams"]}
            self.readings = [r for r in self.readings if overall_verdict(r, feedback, self.dir.parent)]
        self.moves, self.rejected_moves = self._lines("moves.jsonl", "moveLine", move_problems)
        self.operator = self._operator()
        self.budget = self._budget()
        self.previous = self._previous()
        if not any(p.startswith("MODEL.json") for p in self.problems):
            now = frozen_tiers(self.model)
            self.problems += [f"frozen reference tier {t['tier']} (lane {t['lane'] or 'none'}) was removed, unfrozen or "
                              "changed; a frozen tier never changes" for t in previous_tiers(self.previous) if t not in now]
            self.problems += climb.raise_problems(self) + climb.anchor_problems(self)

    def _lines(self, name: str, shape: str, semantic) -> tuple[list[dict], int]:
        path, kept, rejected = self.dir / name, [], 0
        if not path.is_file():
            return kept, rejected
        for item in events.read(Path(name).stem, path):
            row = {"at": item.at, **item.value} if isinstance(item, events.Event) else None
            errors = list(item.problems) if row is None else (
                validate(row, self.root["$defs"][shape], self.root, "line") or semantic(row))
            if errors:
                rejected += 1
                self.problems.append(f"{name}:{item.line} ignored: {'; '.join(errors)}")
            else:
                kept.append(row)
        kept.sort(key=lambda r: parse_time(r["at"]))
        return kept, rejected

    def _operator(self) -> list[dict]:
        """model/operator.jsonl: the operator's verbatim words, in the order recorded; a bad line is reported, never used."""
        path, kept = self.dir / "operator.jsonl", []
        lines = path.read_text(encoding="utf-8").splitlines() if path.is_file() else []
        for number, text in enumerate(lines, 1):
            if not text.strip():
                continue
            try:
                row = json.loads(text)
                errors = self.operator_errors(row)
            except json.JSONDecodeError as exc:
                errors = [f"not JSON ({exc.msg})"]
            if errors:
                self.problems.append(f"operator.jsonl:{number} ignored: {'; '.join(errors)}")
            else:
                kept.append({**row, "line": number})
        return kept

    def operator_errors(self, e: dict) -> list[str]:
        """What an operator event must carry beyond the schema: its kind's payload and things that exist."""
        errors = validate(e, self.root["$defs"]["operatorLine"], self.root, "line")
        if errors:
            return errors
        errors = [f"{e['kind']} needs {f}" for f in OPERATOR_NEEDS[e["kind"]] if f not in e]
        if not e["quote"].strip():
            errors.append("the operator's words (quote) are required, verbatim")
        if e["source"].split(":", 1)[0] not in OPERATOR_SOURCES:
            errors.append(f"source must be one of {OPERATOR_SOURCES} (needs-you:<id>)")
        ids = {w["id"] for w in self.model.get("workstreams", [])}
        errors += [f"unknown workstream {w}" for w in [e.get("ws"), *e.get("workstreams", [])] if w and w not in ids]
        if e["kind"] == "decide" and e.get("choice") not in DECIDE_CHOICES:
            errors.append(f"choice must be one of {DECIDE_CHOICES}")
        if e["kind"] == "prioritise" and "share" in e and "budget_h" in e:
            errors.append("prioritise takes a share or a budget, not both")
        return errors

    def reading_problems(self, r: dict) -> list[str]:
        """What a reading must carry beyond the schema, by metric."""
        model, errors = self.model, []
        ids = {w["id"] for w in model.get("workstreams", [])}
        if r["ws"] not in ids and r["ws"] != SUPERVISION:
            errors.append(f"unknown workstream {r['ws']}")
        source = r["source"]
        # Historical manual readings only carry a locator. Never invent a
        # fingerprint for them from the current contents of that path.
        if source["kind"] == "manual" and "sha256" in source:
            ref = source["ref"]
            try:
                actual = file_sha(self.home / ref)
            except (OSError, ValueError):
                actual = None
            if actual != source["sha256"]:
                errors.append(f"manual evidence changed or unavailable: {ref}")
        metric, value = r["metric"], r["value"]
        needs = {"win": ("version", "target", "judge", "critical"), "critic_score": ("judge",),
                 "check": ("check", "target"), "range": ("option", "low", "high"), "swing": ("input", "low", "high"),
                 "publish_as_is": ("version", "judge"), "seeded_defect": ("version", "judge")}
        errors += [f"{metric} reading needs {f}" for f in needs.get(metric, ()) if f not in r]
        if metric in ("check", "failure", "publish_as_is", "seeded_defect") and value not in (0, 1, None):
            errors.append(f"{metric} value must be 1 or 0")
        if metric == "win" and value not in (0, 0.5, 1, None):
            errors.append("win value must be 1, 0.5 (a tie) or 0")
        if metric == "critic_score" and "version" not in r:
            errors.append(f"critic_score needs a version ({REF_PREFIX}<item id> for a reference item)")
        if metric == "range" and value is not None and not r.get("low", 0) <= value <= r.get("high", 0):
            errors.append("range value must lie between low and high")
        if metric in ("range", "swing") or "decision" in r:
            blocks = self.blocks_of(r["ws"])
            if "decision" in r and r["decision"] not in {b["id"] for b in blocks}:
                errors.append(f"decision {r['decision']} is not a block of {r['ws']}")
            elif "decision" not in r and len(blocks) != 1:
                errors.append(f"{metric} reading needs decision: {r['ws']} is in {len(blocks)} decision blocks")
        if r["reading"] == "cheap" and metric not in CURRENCIES:
            errors.append(f"cheap metric must be one of {CURRENCIES}")
        if metric == "check":
            check_id = r.get("check")
            check = next((c for c in model.get("checks", []) if c["id"] == check_id), None)
            if check is None:
                errors.append(f"unknown check {check_id}")
            elif r.get("target") not in check["targets"]:
                errors.append(f"unknown target {r.get('target')} for check {check_id}")
        caps = {c["id"]: c for c in model.get("capabilities", [])}
        if "capability" in r and r["capability"] not in caps:
            errors.append(f"unknown capability {r['capability']}")
        if "route" in r and r.get("capability") in caps and r["route"] not in {x["id"] for x in caps[r["capability"]]["routes"]}:
            errors.append(f"unknown route {r['route']}")
        return errors

    def _budget(self) -> dict | None:
        path = self.dir / "BUDGET.json"
        if not path.is_file():
            return None
        try:
            budget = json.loads(path.read_text(encoding="utf-8"))
        except json.JSONDecodeError as exc:
            self.problems.append(f"BUDGET.json is not JSON ({exc})")
            return None
        errors = validate(budget, self.root["$defs"]["budget"], self.root, "BUDGET.json")
        known = {d["id"] for d in self.model.get("deliverables", [])}
        errors += [f"BUDGET.json names unknown deliverable {i['deliverable']}" for i in budget.get("limits", [])
                   if i.get("deliverable") not in known]
        self.problems += errors
        return None if errors else budget

    def _previous(self) -> dict | None:
        path = self.dir / "STATUS.json"
        try:
            return json.loads(path.read_text(encoding="utf-8")) if path.is_file() else None
        except json.JSONDecodeError:
            self.problems.append("STATUS.json is not JSON; it will be rewritten")
            return None

    def blocks_of(self, ws_id: str) -> list[dict]:
        return [b for b in self.model.get("options", []) if ws_id in b["workstreams"]]

    def reading_errors(self, row: dict) -> list[str]:
        return validate(row, self.root["$defs"]["readingLine"], self.root, "reading") or self.reading_problems(row)
