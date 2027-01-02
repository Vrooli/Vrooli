"""Self-assessment over the deliverable records: one number per aspect, sensor trust, and a routed worklist.

`tools/deliverable-records` owns every judgement (operator verdicts and critic/check critiques). This tool is a
*derived* view over them: it reads the records, applies the rules proved in `Assessment.lean`, and answers three
questions without waiting on the operator:

- What is each version's number, per aspect and overall, and who decided it (`assess`)?
- Which critics have earned the authority to decide (`trust`)?
- What should be improved next, and who owns it (`worklist`)?

Every sensor (a critic brief or a mechanical check) and every improvable owner (a skill, tool, scenario or process) is
data in `sensors.json` and `owners.json`, so the pipeline is extended by adding a record, never by editing this file.

The observations the model sees are built here: the operator is always `operator`; a judge whose id is registered as a
`check` becomes a check whose `ok` is `score >= pass_at`; a registered `critic` becomes a critic whose `ok` is its
trust being at or above the floor; an unregistered judge is a critic that never counts, so a new sensor must be
declared before it can decide anything.
"""
from __future__ import annotations

import argparse
import copy
import hashlib
import json
import math
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
REPO = HERE.parents[1]
DELIVERABLE_TOOL = REPO / "tools" / "deliverable-records"


def _records():
    if str(DELIVERABLE_TOOL) not in sys.path:
        sys.path.insert(0, str(DELIVERABLE_TOOL))
    import deliverable_records  # type: ignore

    return deliverable_records


def registry(path: Path) -> dict:
    return json.loads(path.read_text(encoding="utf-8"))


class Config:
    """The data-driven registry: which judges are sensors, how trust is earned, and who owns an improvement."""

    def __init__(self, sensors: dict, owners: dict, calibration: dict | None = None, aspects: dict | None = None):
        self.trust = sensors.get("trust", {})
        self.reserve = sensors.get("reserve", {})
        self.sensors = sensors.get("sensors", {})
        self.default_owner = sensors.get("default_owner", {})
        # The owner a kind with no explicit default falls to, so a finding is never unrouted: a kind that
        # declares no sensor or owner is a registry gap owned by the tool that holds the registry.
        self.fallback_owner = sensors.get("fallback_owner")
        self.owners = owners.get("owners", {})
        # Planted-defect calibration (calibration.json), so a critic earns authority without waiting on the operator.
        self.seeded = calibration or {}
        # The declared aspect vocabulary (aspects.json), so every studio names an aspect the same way.
        self.aspects = aspects or {}

    @classmethod
    def load(cls, directory: Path = HERE) -> "Config":
        def maybe(name: str) -> dict:
            path = directory / name
            return registry(path) if path.is_file() else {}

        return cls(registry(directory / "sensors.json"), registry(directory / "owners.json"),
                   maybe("calibration.json"), maybe("aspects.json"))

    def aspects_for(self, kind: str) -> list[str]:
        """The aspects a version of this kind may be judged on: its own list, else the default."""
        return list(self.aspects.get("kinds", {}).get(kind) or self.aspects.get("default") or ["overall"])

    def sensor(self, judge: str) -> dict:
        return self.sensors.get(judge, {"class": "critic", "registered": False})

    def default_for(self, kind: str, studio: str | None = None) -> str | None:
        """The owner a finding on this kind falls to.

        A skill or tool default is more specific than the studio, so it is kept. A scenario default yields to the studio
        that *owns* the version's home when the two differ, so a finding follows the studio whose data holds it (a
        video-studio recording routes to video-studio, not to the page studio the kind names). A kind with neither falls
        to the declared fallback."""
        declared = self.default_owner.get(kind)
        if declared:
            declared_kind = self.owners.get(declared, {}).get("kind")
            if declared_kind not in ("skill", "tool") and studio and studio in self.owners and declared != studio:
                return studio
            return declared
        if studio and studio in self.owners:
            return studio
        return self.fallback_owner

    def studio_for(self, owner_path) -> str | None:
        """The scenario that owns a deliverable when its home is a scenario storage entry and the scenario is a declared
        owner, so `<runtime-home>/data/vrooli/<scenario>[/...]` routes to `<scenario>`."""
        parts = Path(str(owner_path)).parts
        for index in range(len(parts) - 2):
            if parts[index] == "data" and parts[index + 1] == "vrooli" and parts[index + 2] in self.owners:
                return parts[index + 2]
        return None

    def owner_for(self, verdict: dict, kind: str, aspect: str, studio: str | None = None) -> tuple[str | None, str | None]:
        """The improvable owner a finding points at: what the verdict names, else the sensor's, else the kind's."""
        if verdict.get("owner"):
            return verdict["owner"], self.owners.get(verdict["owner"], {}).get("kind")
        sensor = self.sensor(_records().judge_of(verdict))
        if sensor.get("owner"):
            return sensor["owner"], self.owners.get(sensor["owner"], {}).get("kind")
        default = self.default_for(kind, studio)
        return (default, self.owners.get(default, {}).get("kind")) if default else (None, None)


# --- The core: the rules proved in Assessment.lean, on plain observation dicts ------------------------


def _latest(observations: list[dict], sensor: str) -> dict | None:
    found = None
    for observation in observations:
        if observation["sensor"] == sensor:
            found = observation
    return found


def _operator(observations: list[dict]) -> int | None:
    found = _latest(observations, "operator")
    return None if found is None else found["score"]


def _critic(observations: list[dict]) -> dict | None:
    return _latest(observations, "critic")


def _cap(observations: list[dict]) -> int | None:
    failed = [o["score"] for o in observations if o["sensor"] == "check" and not o["ok"]]
    return min(failed) if failed else None


def _floor(observations: list[dict]) -> int | None:
    scores = [o["score"] for o in observations if o["sensor"] == "check"]
    return min(scores) if scores else None


def assess_observations(observations: list[dict]) -> dict:
    """The number for one aspect from its observations. Mirrors `Assessment.assess`, checked by the vectors."""
    operator = _operator(observations)
    if operator is not None:
        return {"kind": "number", "n": operator, "basis": "operator", "confident": True}
    critic = _critic(observations)
    if critic is not None:
        cap = _cap(observations)
        if cap is not None:
            return {"kind": "number", "n": min(critic["score"], cap), "basis": "check", "confident": False}
        confident = bool(critic.get("ok")) and bool(critic.get("frozen", True))
        return {"kind": "number", "n": critic["score"], "basis": "critic", "confident": confident}
    floor = _floor(observations)
    if floor is not None:
        return {"kind": "number", "n": floor, "basis": "check", "confident": False}
    return {"kind": "unknown"}


def sensor_reserve(slots: int, share: int, sensors_open: int) -> int:
    """The moves reserved for sensor work while a sensor is below the trust floor. Mirrors `Assessment.sensorReserve`."""
    if sensors_open == 0:
        return 0
    return max(1, min(slots, slots * share // 100))


def can_close(outcome: dict) -> bool:
    return outcome.get("kind") == "number" and bool(outcome.get("confident"))


# --- Trust: a critic earns authority by ordering what the operator ordered ---------------------------


def _latest_scores(entry, judge: str, aspect: str) -> dict:
    """The judge's latest score per version for one aspect: {version: (score, unit, at)}."""
    records = _records()
    version = entry["manifest"]["version"]
    found = {}
    for event in records.judgements(entry):
        if records.judge_of(event) != judge or "score" not in event:
            continue
        if event.get("aspect", "overall") != aspect:
            continue
        found[version] = (event["score"], event.get("scale", "unstated"), event["at"])
    return found


def _orders(entries, critic_id: str, aspect: str) -> tuple[int, int]:
    """(correct, seen) unambiguous operator orderings this critic matched. A gap at or under 0.5 is not an order."""
    records = _records()
    works: dict[str, list] = {}
    for entry in entries:
        if entry["status"] != "verified" or not entry["verdicts_valid"]:
            continue
        works.setdefault(entry["manifest"]["deliverable_id"], []).append(entry)
    correct = seen = 0
    for versions in works.values():
        scores = {}
        for entry in versions:
            operator = _latest_scores(entry, "operator", aspect)
            critic = _latest_scores(entry, critic_id, aspect)
            if operator and critic:
                (over, ounit, _), (cscore, _, _) = operator[entry["manifest"]["version"]], critic[entry["manifest"]["version"]]
                scores[entry["manifest"]["version"]] = (over, cscore, ounit)
        keys = sorted(scores)
        for i in range(len(keys)):
            for j in range(i + 1, len(keys)):
                a, b = keys[i], keys[j]
                over_a, critic_a, unit_a = scores[a]
                over_b, critic_b, unit_b = scores[b]
                if unit_a != unit_b or abs(over_a - over_b) <= 0.5:
                    continue
                seen += 1
                better, worse = (over_a, over_b) if over_a > over_b else (over_b, over_a)
                critic_better, critic_worse = (critic_a, critic_b) if over_a > over_b else (critic_b, critic_a)
                if critic_better - critic_worse > 0.5:
                    correct += 1
    return correct, seen


def seeded_trusted(planted: int, found: int) -> bool:
    """A critic calibrated on planted defects: it finds at least four fifths of at least three. Mirrors the model."""
    return planted >= 3 and found * 5 >= planted * 4


def trust(entries, config: Config, seeded: dict | None = None) -> dict:
    """Each registered critic's trust: operator orderings first, else planted defects.

    `seeded` maps `judge -> {"planted": n, "found": m}` from the topic's planted-defect readings, so a critic with no
    operator orderings can still earn authority. An uncalibrated critic is `basis: none` and never trusted."""
    spec = config.trust
    floor, minimum, prior = spec.get("floor", 0.6), spec.get("min_orders", 3), spec.get("prior", 1.0)
    seeded = config.seeded if seeded is None else seeded
    aspects = sorted({event.get("aspect", "overall") for entry in entries for event in _records().judgements(entry)})
    out = {}
    for judge, row in config.sensors.items():
        if row.get("class") != "critic":
            continue
        correct = seen = 0
        for aspect in aspects:
            c, s = _orders(entries, judge, aspect)
            correct += c
            seen += s
        planted, found = seeded.get(judge, {}).get("planted", 0), seeded.get(judge, {}).get("found", 0)
        if seen >= minimum:
            basis, value, trusted = "operator", (correct + prior) / (seen + 2 * prior), (correct + prior) / (seen + 2 * prior) >= floor
        elif planted >= 3:
            basis, value, trusted = "seeded", found / planted, seeded_trusted(planted, found)
        else:
            basis, value, trusted = "none", (correct + prior) / (seen + 2 * prior), False
        out[judge] = {"trust": round(value, 4), "correct": correct, "seen": seen, "planted": planted, "found": found,
                      "basis": basis, "trusted": trusted, "owner": row.get("owner")}
    return {"floor": floor, "min_orders": minimum, "critics": out}


def disagreements(entries, critic_id: str, aspect: str = "overall") -> list[dict]:
    """The version pairs the operator ordered where this critic ordered them the other way.

    This is what sends a critic back to its brief: a disagreement can only lower its trust. Read-only."""
    records = _records()
    works: dict[str, list] = {}
    for entry in entries:
        if entry["status"] != "verified" or not entry["verdicts_valid"]:
            continue
        works.setdefault(entry["manifest"]["deliverable_id"], []).append(entry)
    out = []
    for identity, versions in works.items():
        scores = {}
        for entry in versions:
            operator = _latest_scores(entry, "operator", aspect)
            critic = _latest_scores(entry, critic_id, aspect)
            if operator and critic:
                (over, ounit, _), (cscore, _, _) = operator[entry["manifest"]["version"]], critic[entry["manifest"]["version"]]
                scores[entry["manifest"]["version"]] = (over, cscore, ounit)
        keys = sorted(scores)
        for i in range(len(keys)):
            for j in range(i + 1, len(keys)):
                a, b = keys[i], keys[j]
                over_a, critic_a, unit_a = scores[a]
                over_b, critic_b, unit_b = scores[b]
                if unit_a != unit_b or abs(over_a - over_b) <= 0.5:
                    continue
                critic_better, critic_worse = (critic_a, critic_b) if over_a > over_b else (critic_b, critic_a)
                if critic_better - critic_worse <= 0.5:
                    better, worse = (a, b) if over_a > over_b else (b, a)
                    out.append({"work": identity, "operator_better": better, "operator_worse": worse,
                                "operator_gap": round(abs(over_a - over_b), 2), "critic_gap": round(critic_better - critic_worse, 2)})
    return out


# --- Observations from the records -------------------------------------------------------------------


def observations(entry, config: Config, trust_report: dict) -> dict[str, list[dict]]:
    """Per aspect, the observations the model reads for one version, with each sensor's `ok` resolved."""
    records = _records()
    by_aspect: dict[str, list[dict]] = {}
    for event in records.judgements(entry):
        judge = records.judge_of(event)
        if judge == "operator":
            sensor, ok = "operator", True
        else:
            row = config.sensor(judge)
            if row.get("class") == "check":
                sensor, ok = "check", event.get("score", 0) >= row.get("pass_at", 10)
            else:
                sensor = "critic"
                ok = bool(trust_report["critics"].get(judge, {}).get("trusted"))
        if "score" not in event:
            continue
        # The judge must have been frozen before the attempt it scores. The ledger rejects a late freeze at write
        # time; this is the defensive read, so a record that slipped through is still not trusted to close.
        frozen = True
        stamp = event.get("judge_frozen_at")
        if stamp is not None:
            frozen = stamp <= entry["manifest"]["recorded_at"]
        aspect = event.get("aspect", "overall")
        by_aspect.setdefault(aspect, []).append({"sensor": sensor, "score": event["score"], "ok": ok, "judge": judge,
                                                 "frozen": frozen, "at": event["at"], "ref": event["ref"]})
    # A failed check is a gate on the whole version, not only its own aspect: inject each failed check into every
    # aspect, so a defect in one aspect caps a critic's number for any other. (The model caps per aspect; the engine
    # decides which observations an aspect sees, and a check that failed anywhere means the version is not ready.)
    failed = [row for rows in by_aspect.values() for row in rows if row["sensor"] == "check" and not row["ok"]]
    if failed:
        for rows in by_aspect.values():
            present = {(row["sensor"], row["ref"]) for row in rows}
            rows.extend(row for row in failed if (row["sensor"], row["ref"]) not in present)
    for rows in by_aspect.values():
        rows.sort(key=lambda row: row["at"])
    return by_aspect


def assess_entry(entry, config: Config, trust_report: dict) -> dict:
    """One version's assessment: each aspect's outcome, the overall, and whether it may close."""
    records = _records()
    by_aspect = observations(entry, config, trust_report)
    outcomes = {aspect: assess_observations(rows) for aspect, rows in sorted(by_aspect.items())}
    if "overall" in outcomes:
        overall = outcomes["overall"]
    else:
        numbers = [(o["n"], o) for o in outcomes.values() if o["kind"] == "number"]
        overall = {"kind": "unknown"} if not numbers else min(numbers, key=lambda pair: pair[0])[1]
    operator_verdicts = [e for e in entry["verdicts"] if True]
    open_problems = [e for e in operator_verdicts if _is_problem(e, entry["dispositions"])]
    return {
        "deliverable_id": entry["manifest"]["deliverable_id"],
        "version": entry["manifest"]["version"],
        "kind": entry["manifest"]["kind"],
        "title": entry["manifest"]["title"],
        "at": entry["manifest"]["at"],
        "status": entry["status"],
        "aspects": outcomes,
        "overall": overall,
        "can_close": can_close(overall),
        "open_problems": len(open_problems),
        "evidence": str(entry["manifest_path"]),
    }


def _is_problem(event, dispositions) -> bool:
    records = _records()
    return records._problem(event, dispositions) is not None


def _flag_is_open(entry, flag, config: Config, trust_report: dict) -> bool:
    """Whether a related-work flag still opens work on this version.

    A flag is open until the owner dismisses it or this version is independently assessed for the flag's aspect (a
    confident number). Mirrors `Assessment.flagOpen`, replayed by `test_related_work_vectors.py`."""
    records = _records()
    if records.flag_dismissed(entry, flag):
        return False
    outcome = assess_entry(entry, config, trust_report)["aspects"].get(flag["aspect"])
    return not (outcome is not None and can_close(outcome))


# --- The worklist: what to improve next, and who owns it ---------------------------------------------


def worklist(entries, config: Config, trust_report: dict) -> list[dict]:
    """Every open item as (finding, owner, action): the loop's sensor, routed to a real improvable owner."""
    records = _records()
    seen_judges = {records.judge_of(event) for entry in entries for event in entry.get("critiques", [])}
    candidates = {}
    for entry in entries:
        identity = entry["manifest"]["deliverable_id"]
        if identity not in candidates or records.version_order(entry) > records.version_order(candidates[identity]):
            candidates[identity] = entry
    rows = []
    for entry in entries:
        if entry["status"] != "verified":
            continue
        manifest = entry["manifest"]
        identity, version, kind = manifest["deliverable_id"], manifest["version"], manifest["kind"]
        # The studio that owns this version's home wins over the kind default, so a finding follows the studio whose
        # data holds it (a video-studio recording routes to video-studio, not to the page studio the kind names).
        studio = config.studio_for(entry["owner"])
        default_owner = config.default_for(kind, studio)

        def add(finding, aspect, owner, owner_kind, action, ref, severity="medium"):
            rows.append({"deliverable": identity, "version": version, "kind": kind, "aspect": aspect,
                         "finding": finding, "owner": owner, "owner_kind": owner_kind, "action": action,
                         "severity": severity, "evidence": ref})

        for event in entry["verdicts"]:
            problem = records._problem(event, entry["dispositions"])
            if problem is None:
                continue
            owner, owner_kind = config.owner_for(event, kind, event.get("aspect", "overall"), studio)
            add("operator open problem", event.get("aspect", "overall"), owner, owner_kind,
                "resolve the operator's finding", f"{entry['manifest_path']} · {event['ref']}",
                severity="high" if event["decision"] == "revise" else "medium")

        trust_report_critics = trust_report["critics"]
        for event in entry["critiques"]:
            judge = records.judge_of(event)
            row = config.sensor(judge)
            if not row.get("registered", True) or row.get("class") not in ("critic", "check"):
                add(f"judge {judge} is not a registered sensor", event.get("aspect", "overall"),
                    row.get("owner") or default_owner, "process",
                    f"declare {judge} in sensors.json as a critic or check", f"{entry['manifest_path']} · {event['ref']}")
            if row.get("class") == "check" and event.get("score", 10) < row.get("pass_at", 10):
                owner, owner_kind = config.owner_for(event, kind, event.get("aspect", "overall"), studio)
                add("mechanical check failed", event.get("aspect", "overall"), owner, owner_kind,
                    "fix the output so the check passes", f"{entry['manifest_path']} · {event['ref']}",
                    severity="high")
            if row.get("class") == "critic" and judge in trust_report_critics and not trust_report_critics[judge]["trusted"]:
                add("critic below the trust floor", event.get("aspect", "overall"),
                    row.get("owner"), "process", "calibrate the critic", f"{entry['manifest_path']} · {event['ref']}")

        for flag in records.flags(entry):
            if not _flag_is_open(entry, flag, config, trust_report):
                continue
            owner = default_owner
            add("related work flagged", flag["aspect"], owner, config.owners.get(owner, {}).get("kind"),
                f"resolve the flag from {flag['from']['deliverable_id']}@{flag['from']['version']}",
                f"{entry['manifest_path']} · flag {flag['id']}", severity=flag["severity"])

        if candidates.get(identity) is entry and records.kind_info(kind)["operator_review"]:
            assessment = assess_entry(entry, config, trust_report)
            if assessment["overall"]["kind"] == "unknown":
                owner = default_owner
                add("candidate has no sensor number", "overall", owner, config.owners.get(owner, {}).get("kind"),
                    "run a sensor to score the candidate", assessment["evidence"], severity="high")
            elif not assessment["can_close"]:
                owner = default_owner
                add("candidate's number is provisional", "overall", owner,
                    config.owners.get(owner, {}).get("kind"),
                    "earn confidence: fix the failing check or calibrate the critic", assessment["evidence"],
                    severity="medium")
    for judge, row in trust_report["critics"].items():
        if judge in seen_judges and not row["trusted"]:
            rows.append({"deliverable": None, "version": None, "kind": None, "aspect": None,
                         "finding": "critic uncalibrated", "owner": row.get("owner"), "owner_kind": "process",
                         "action": "calibrate the critic against operator orders or seeded defects",
                         "severity": "medium", "evidence": f"{judge}: {row['correct']}/{row['seen']} orders"})
    rows.sort(key=lambda r: ({"high": 0, "medium": 1, "low": 2}[r["severity"]], r["owner"] or "", r["deliverable"] or ""))
    return rows


# --- Running the sensors: turn a declared check into a recorded observation -----------------------


def _scorecard_path(entry, sensor_id: str, signature: str = "") -> Path:
    safe = sensor_id.replace(":", "-")
    name = f"{safe}.json" if not signature else f"{safe}-{signature}.json"
    return Path(entry["manifest_path"]).parent / "checks" / name


def _reading_signature(sensor_id: str, score: int, detail: str) -> str:
    """A short digest of one reading: a corrected reading is a new ref, an unchanged one is idempotent."""
    raw = f"{sensor_id}|{score}|{detail}"
    return hashlib.sha256(raw.encode("utf-8")).hexdigest()[:12]


def sensor_verdict(entry, sensor_id: str, score: int, detail: str, at: str) -> dict:
    """The critic verdict one check reading becomes.

    Idempotent by its stable (source, ref) for an unchanged reading. The ref carries a digest of the reading, so a
    corrected reading — a fixed check, or a changed file — is a new ref: it is recorded as the latest reading and
    supersedes the stale one, instead of being skipped as "already recorded"."""
    signature = _reading_signature(sensor_id, score, detail)
    ref = _scorecard_path(entry, sensor_id, signature).as_posix()
    return {"deliverable_id": entry["manifest"]["deliverable_id"], "version": entry["manifest"]["version"],
            "sha256": entry["manifest"]["sha256"], "decision": "rate_only", "score": score,
            "judge": sensor_id, "source": "critic-file", "ref": ref, "at": at, "aspect": "mechanics"}


def runnable(config: Config, kind: str) -> list[str]:
    """The declared checks that (a) may read this kind and (b) have a runner (a builtin or a command)."""
    out = []
    for sensor_id, row in config.sensors.items():
        if row.get("class") != "check" or kind not in row.get("kinds", []):
            continue
        if row.get("builtin") or row.get("command"):
            out.append(sensor_id)
    return sorted(out)


def run_sensors(entries, config: Config, *, only=None, apply=True, now=None) -> list[dict]:
    """Run every applicable mechanical check and record its reading as a critic verdict. No operator, no model."""
    import checks  # noqa: E402  (sibling module)

    records = _records()
    at = now or records._now()
    rows = []
    for entry in entries:
        if entry["status"] != "verified":
            continue
        kind = entry["manifest"]["kind"]
        for sensor_id in runnable(config, kind):
            if only and sensor_id not in only:
                continue
            row = config.sensors[sensor_id]
            if row.get("builtin"):
                result = checks.run(row["builtin"], entry, sensor=row)
                if result is None:
                    continue
                score, detail = result
            else:
                continue  # a command-based check is run by its owning studio, not here
            verdict = sensor_verdict(entry, sensor_id, score, detail, at)
            passed = score >= row.get("pass_at", 10)
            recorded = "dry-run"
            if apply:
                event = Path(entry["manifest_path"]).parent / "verdicts" / records._event_name(verdict)
                if event.exists():
                    recorded = "already recorded"
                else:
                    _write_scorecard(entry, sensor_id, verdict, detail)
                    records.record_verdict(Path(entry["owner"]), verdict)
                    recorded = "recorded"
            rows.append({"deliverable": entry["manifest"]["deliverable_id"], "version": entry["manifest"]["version"],
                         "kind": kind, "sensor": sensor_id, "score": score, "pass_at": row.get("pass_at", 10),
                         "passed": passed, "detail": detail, "result": recorded})
    return rows


def _write_scorecard(entry, sensor_id: str, verdict: dict, detail: str) -> None:
    """Retain the raw reading beside the version so the recorded verdict cites a real file."""
    import json as _json

    records = _records()
    path = Path(verdict["ref"])
    records._mkdirs(Path(entry["manifest_path"]).parent, "checks")
    if not path.exists():
        records._append(path, {"sensor": sensor_id, "verdict_ref": verdict["ref"], "score": verdict["score"],
                               "detail": detail, "at": verdict["at"]})


# --- Running a critic brief: a score from a judge separate from the maker -----------------------------------

def critics_registry(directory: Path = HERE) -> dict:
    """The declared critic briefs (`critics.json`): each a runnable command over a version's file."""
    path = directory / "critics.json"
    return json.loads(path.read_text(encoding="utf-8")).get("critics", {}) if path.is_file() else {}


def _critic_scorecard(entry, critic: str) -> Path:
    safe = critic.replace(":", "-")
    return Path(entry["manifest_path"]).parent / "critiques" / f"{safe}.json"


def critique(entries, config: Config, registry: dict | None = None, *, only=None, apply=True, now=None) -> list[dict]:
    """Run each declared critic brief over the versions it serves and record its score. No operator, no maker.

    The brief is a separate command (a model or a script); its verdict is a `critic:<id>` record, so the trust rule
    decides whether its number may close work. The raw reading is retained beside the version, so the verdict cites a
    real file."""
    import subprocess

    records = _records()
    registry = registry if registry is not None else critics_registry()
    at = now or records._now()
    rows = []
    for entry in entries:
        if entry["status"] != "verified":
            continue
        kind = entry["manifest"]["kind"]
        for critic, row in registry.items():
            if kind not in config.sensor(critic).get("kinds", []):
                continue
            if only and critic not in only:
                continue
            try:
                completed = subprocess.run([*row["command"], entry["path"]], cwd=REPO, capture_output=True,
                                           text=True, timeout=120)
                if completed.returncode != 0:
                    continue
                reading = json.loads(completed.stdout)
            except (OSError, subprocess.SubprocessError, json.JSONDecodeError):
                continue
            score = max(0, min(10, int(round(float(reading.get("score", 0))))))
            aspect = row.get("aspect", "overall")
            scorecard = _critic_scorecard(entry, critic)
            verdict = {"deliverable_id": entry["manifest"]["deliverable_id"], "version": entry["manifest"]["version"],
                       "sha256": entry["manifest"]["sha256"], "decision": "rate_only", "judge": critic,
                       "source": "critic-file", "ref": scorecard.as_posix(), "at": at, "aspect": aspect, "score": score}
            recorded = "dry-run"
            if apply:
                event = Path(entry["manifest_path"]).parent / "verdicts" / records._event_name(verdict)
                if event.exists():
                    recorded = "already recorded"
                else:
                    records._mkdirs(Path(entry["manifest_path"]).parent, "critiques")
                    if not scorecard.exists():
                        records._append(scorecard, {"critic": critic, "score": score,
                                                    "defects": reading.get("defects") or [], "at": at})
                    records.record_verdict(Path(entry["owner"]), verdict)
                    recorded = "recorded"
            rows.append({"deliverable": entry["manifest"]["deliverable_id"], "version": entry["manifest"]["version"],
                         "kind": kind, "critic": critic, "aspect": aspect, "score": score,
                         "defects": reading.get("defects") or [], "result": recorded})
    return rows


def loop(entries, config: Config, registry: dict | None = None, *, apply=True, now=None, rescan=None) -> dict:
    """Advance a studio one step: run the declared checks and critic briefs, then report what is open.

    With `apply` and a `rescan` callable, the worklist is recomputed from the freshly recorded readings, so a run shows
    the state it produced rather than the state it started from."""
    checks = run_sensors(entries, config, apply=apply, now=now)
    critics = critique(entries, config, registry, apply=apply, now=now)
    if apply and rescan is not None:
        entries = rescan()
    trust_report = trust(entries, config)
    return {"checks": checks, "critics": critics, "worklist": worklist(entries, config, trust_report),
            "trust": trust_report}


# --- The portfolio index: what Vrooli should improve, by owner ---------------------------------------
def index(entries, config: Config, seeded: dict | None = None) -> dict:
    """One row per improvable owner across every scanned deliverable, plus the portfolio totals."""
    records = _records()
    verified = [entry for entry in entries if entry["status"] == "verified"]
    review = [e for e in verified if records.kind_info(e["manifest"]["kind"])["operator_review"]]
    trust_report = trust(entries, config, seeded)
    assessments = [assess_entry(entry, config, trust_report) for entry in review]
    rows = worklist(entries, config, trust_report)
    owners: dict[str, dict] = {}
    for row in rows:
        owner = row["owner"] or "(unrouted)"
        bucket = owners.setdefault(owner, {"owner": owner, "high": 0, "medium": 0, "low": 0,
                                           "findings": [], "actions": [], "sensor_work": False})
        bucket[row["severity"]] += 1
        bucket["findings"].append(row["finding"])
        bucket["actions"].append(row["action"])
        if row["finding"] in ("critic uncalibrated", "candidate has no sensor number", "candidate's number is provisional",
                              "critic below the trust floor", "judge is not a registered sensor"):
            bucket["sensor_work"] = True
    ordered = sorted(owners.values(), key=lambda b: (-b["high"], -b["medium"], b["owner"]))
    slots = config.reserve.get("slots", 4)
    share = config.reserve.get("share", 25)
    for bucket in ordered:
        bucket["open"] = bucket["high"] + bucket["medium"] + bucket["low"]
        bucket["findings"] = sorted(set(bucket["findings"]))
        bucket["actions"] = sorted(set(bucket["actions"]))
        if bucket["sensor_work"]:
            reserve = sensor_reserve(slots, share, 1)
            bucket["next"] = {"slots": slots, "sensor_moves": reserve, "deliverable_moves": slots - reserve}
    unassessed = sum(1 for a in assessments if a["overall"]["kind"] == "unknown")
    return {"totals": {"deliverables": len({e["manifest"]["deliverable_id"] for e in review}),
                       "versions": len(review), "process_versions": len(verified) - len(review),
                       "assessed": len(assessments) - unassessed, "unassessed": unassessed,
                       "can_close": sum(1 for a in assessments if a["can_close"]), "open_findings": len(rows)},
            "owners": ordered, "trust": trust_report}


# --- Reading the records -----------------------------------------------------------------------------

def entries_for(topic: Path | None, root: Path | None, runtime_home: Path | None):
    records = _records()
    if root is not None:
        return records.scan([root])["entries"]
    if runtime_home is not None:
        return records.scan_portfolio(runtime_home)["entries"]
    if topic is not None:
        return records.scan(records.topic_owners(topic), recursive=False)["entries"]
    raise SystemExit("pass --topic, --root or --runtime-home")


def report(entries, config: Config, seeded: dict | None = None) -> dict:
    trust_report = trust(entries, config, seeded)
    assessments = [assess_entry(entry, config, trust_report) for entry in entries if entry["status"] == "verified"]
    return {"trust": trust_report, "assessments": assessments, "worklist": worklist(entries, config, trust_report)}


def _table(rows, columns):
    width = {c: max(len(c), *(len(str(r.get(c, ""))) for r in rows)) if rows else len(c) for c in columns}
    out = ["  ".join(c.ljust(width[c]) for c in columns)]
    out += ["  ".join(str(r.get(c, "") or "").ljust(width[c]) for c in columns) for r in rows]
    return "\n".join(out)


def _cli(argv=None) -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    scope = parser.add_mutually_exclusive_group()
    scope.add_argument("--topic", type=Path, help="research topic directory")
    scope.add_argument("--root", type=Path, help="an owner tree to scan recursively")
    scope.add_argument("--runtime-home", type=Path, help="runtime home with the canonical portfolio owner layout")
    parser.add_argument("--seeded", type=Path, help="JSON of planted-defect counts per critic for calibration")
    commands = parser.add_subparsers(dest="command", required=True)
    commands.add_parser("assess", help="each version's number, per aspect and overall")
    commands.add_parser("worklist", help="what to improve next, and who owns it")
    commands.add_parser("trust", help="each critic's earned authority")
    commands.add_parser("critics", help="each critic's authority and where it disagreed with the operator")
    commands.add_parser("index", help="portfolio totals and one row per improvable owner")
    run = commands.add_parser("run", help="run the declared mechanical checks and record their readings")
    run.add_argument("--sensor", action="append", help="only this sensor id (repeatable); default all runnable")
    run.add_argument("--kind", action="append", help="only this deliverable kind (repeatable)")
    run.add_argument("--dry-run", action="store_true", help="compute but do not record")
    critique_parser = commands.add_parser("critique", help="run the declared critic briefs and record their scores")
    critique_parser.add_argument("--critic", action="append", help="only this critic id (repeatable); default all declared")
    critique_parser.add_argument("--kind", action="append", help="only this deliverable kind (repeatable)")
    critique_parser.add_argument("--dry-run", action="store_true", help="compute but do not record")
    loop_parser = commands.add_parser("loop", help="run the checks and critic briefs, then report what is open")
    loop_parser.add_argument("--kind", action="append", help="only this deliverable kind (repeatable)")
    loop_parser.add_argument("--dry-run", action="store_true", help="compute but do not record")
    commands.add_parser("sensors", help="the declared sensors")
    commands.add_parser("owners", help="the declared improvable owners")
    aspects_parser = commands.add_parser("aspects", help="the declared aspect vocabulary, by kind")
    aspects_parser.add_argument("--kind", help="only this kind's aspects")
    for name in ("assess", "worklist", "trust"):
        parser.set_defaults(command=name)
    for command in commands.choices.values():
        command.add_argument("--json", action="store_true")
    args = parser.parse_args(argv)
    config = Config.load()
    seeded = json.loads(args.seeded.read_text(encoding="utf-8")) if args.seeded else None
    if args.command == "sensors":
        print(json.dumps(config.sensors, indent=2, sort_keys=True))
        return 0
    if args.command == "owners":
        print(json.dumps(config.owners, indent=2, sort_keys=True))
        return 0
    if args.command == "aspects":
        result = config.aspects_for(args.kind) if args.kind else config.aspects
        print(json.dumps(result, indent=2, sort_keys=True))
        return 0
    def scoped():
        found = entries_for(args.topic, args.root, args.runtime_home)
        kinds = getattr(args, "kind", None)
        return [e for e in found if kinds is None or e["manifest"]["kind"] in kinds]

    entries = scoped()
    if args.command == "run":
        result = run_sensors(entries, config, only=set(args.sensor) if args.sensor else None, apply=not args.dry_run)
        if args.json:
            print(json.dumps(result, indent=2, sort_keys=True))
        else:
            print(_table(result, ["deliverable", "version", "sensor", "score", "pass_at", "passed", "result", "detail"]))
        return 0
    if args.command == "critique":
        result = critique(entries, config, only=set(args.critic) if args.critic else None, apply=not args.dry_run)
        if args.json:
            print(json.dumps(result, indent=2, sort_keys=True))
        else:
            print(_table(result, ["deliverable", "version", "critic", "aspect", "score", "defects", "result"]))
        return 0
    if args.command == "loop":
        rescan = scoped if not args.dry_run else None
        result = loop(entries, config, apply=not args.dry_run, rescan=rescan)
        if args.json:
            print(json.dumps(result, indent=2, sort_keys=True))
        else:
            print(f"checks run {len(result['checks'])} · critics run {len(result['critics'])} · open {len(result['worklist'])}")
            shown = [{**row, "owner": row["owner"] or "(unrouted)"} for row in result["worklist"]]
            print(_table(shown, ["severity", "finding", "owner", "action", "deliverable", "version"]))
        return 0
    if args.command == "index":
        result = index(entries, config, seeded)
        if args.json:
            print(json.dumps(result, indent=2, sort_keys=True))
        else:
            totals = result["totals"]
            print(f"deliverables {totals['deliverables']} · versions {totals['versions']} (process {totals['process_versions']})"
                  f" · assessed {totals['assessed']} · unassessed {totals['unassessed']} · can-close {totals['can_close']}"
                  f" · open findings {totals['open_findings']}")
            print(_table([{"owner": b["owner"], "open": b["open"], "high": b["high"], "medium": b["medium"],
                           "sensor_work": b["sensor_work"],
                           "next": (f"{b['next']['sensor_moves']} sensor / {b['next']['deliverable_moves']} deliverable"
                                    if b.get("next") else ""),
                           "actions": "; ".join(b["actions"])}
                          for b in result["owners"]],
                         ["owner", "open", "high", "medium", "sensor_work", "next", "actions"]))
        return 0
    if args.command == "trust":
        result = trust(entries, config, seeded)
        if args.json:
            print(json.dumps(result, indent=2, sort_keys=True))
        else:
            print(_table([{"critic": k, **v} for k, v in result["critics"].items()],
                         ["critic", "trust", "basis", "correct", "seen", "planted", "found", "trusted", "owner"]))
        return 0
    if args.command == "critics":
        trust_report = trust(entries, config, seeded)
        result = {"floor": trust_report["floor"], "critics": {
            name: {**row, "disagreements": disagreements(entries, name)} for name, row in trust_report["critics"].items()}}
        if args.json:
            print(json.dumps(result, indent=2, sort_keys=True))
        else:
            for name, row in result["critics"].items():
                mark = "trusted" if row["trusted"] else "untrusted"
                print(f"{name} · {row['basis']} · {row['trust']} · {mark} · {row['correct']}/{row['seen']} operator orders")
                for gap in row["disagreements"]:
                    print(f"    disagreed on {gap['work']}: you ranked {gap['operator_better']} above {gap['operator_worse']}"
                          f" (gap {gap['operator_gap']}); the critic did not")
        return 0
    if args.command == "assess":
        result = report(entries, config, seeded)["assessments"]
        if args.json:
            print(json.dumps(result, indent=2, sort_keys=True))
        else:
            rows = [{"deliverable": r["deliverable_id"], "version": r["version"], "overall":
                     _describe(r["overall"]), "aspects": ", ".join(sorted(r["aspects"])), "can_close": r["can_close"]}
                    for r in result]
            print(_table(rows, ["deliverable", "version", "overall", "aspects", "can_close"]))
        return 0
    result = report(entries, config, seeded)["worklist"]
    if args.json:
        print(json.dumps(result, indent=2, sort_keys=True))
    else:
        shown = [{**row, "owner": row["owner"] or "(unrouted)"} for row in result]
        print(_table(shown, ["severity", "finding", "owner", "action", "deliverable", "version"]))
    return 0


def _describe(outcome: dict) -> str:
    if outcome["kind"] == "unknown":
        return "unassessed"
    mark = "" if outcome["confident"] else " (provisional)"
    return f"{outcome['n']}/10 by {outcome['basis']}{mark}"


if __name__ == "__main__":
    sys.exit(_cli())
