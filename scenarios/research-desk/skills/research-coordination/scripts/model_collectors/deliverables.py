"""Readings from the deliverable records (tools/deliverable-records), the only owner of ratings and verdicts.

For each workstream whose judge.deliverable_ids names works recorded in the topic, each judged version gives
a `critic_score` (`judge` operator or `critic:<id>`, `version` `<deliverable_id>@<version>`, `unit` the scale
the judge stated, `kept` once the records' keep rule decides), a `publish_as_is` when stated, and a `win`
per blind comparison (1, 0, or 0.5 for a tie; `target` the reference, `critical` its critical defects, cited
pages or timestamps as `#p=` or `#t=` in the source ref). Every reading cites its verdict event file.
Review-experience ratings score the review, not the work, and give no reading.
"""

from __future__ import annotations

import functools
import importlib.util
import re
from pathlib import Path

TOOL = Path("tools/deliverable-records/deliverable_records.py")
RESULT = {"win": 1, "lose": 0, "tie": 0.5}
TIMESTAMP = re.compile(r"\d{1,2}:\d{2}")  # a cite that starts with a time


@functools.cache
def records():
    for root in (Path(__file__).resolve().parents[6], Path.home() / "Vrooli"):
        path = root / TOOL
        if path.is_file():
            spec = importlib.util.spec_from_file_location("model_collectors_deliverable_records", path)
            module = importlib.util.module_from_spec(spec)
            spec.loader.exec_module(module)
            return module
    raise FileNotFoundError(f"the deliverable records tool is missing: {TOOL}")


def collect(topic_dir, model, since=None):
    """Every reading the records hold for the model's workstreams; model.py drops the ones it already has.

    `since` filters nothing: a verdict's `at` is when the judgement was made, which can be earlier than readings other
    collectors already wrote, and the records are small enough to read whole."""
    tool = records()
    wanted = {}
    for ws in model.get("workstreams", []):
        for identity in ws.get("judge", {}).get("deliverable_ids", []):
            wanted.setdefault(identity, []).append(ws["id"])
    if not wanted:
        return []
    works = {}
    for entry in tool.scan(tool.topic_owners(Path(topic_dir)), recursive=False)["entries"]:
        works.setdefault(entry["manifest"]["deliverable_id"], []).append(entry)
    readings = []
    for identity in sorted(wanted.keys() & works.keys()):
        kept, _, _ = tool.keep(works[identity])
        for entry in sorted(works[identity], key=tool.version_order):
            for ws in wanted[identity]:
                readings += version_readings(tool, entry, ws, kept[entry["manifest"]["version"]])
    return readings


def operator_feedback(topic_dir, model):
    """Show open revision feedback and the most recent applied verdict for each modeled deliverable."""
    workstreams = {}
    for ws in model.get("workstreams", []):
        for identity in ws.get("judge", {}).get("deliverable_ids", []):
            workstreams.setdefault(identity, []).append(ws["id"])
    if not workstreams:
        return []
    rows = []
    for work in records().anchors(topic_dir)["works"]:
        identity = work["work"]
        if identity not in workstreams:
            continue
        applied = []
        for version in work["operator"]:
            for verdict in version["verdicts"]:
                if not (problem := verdict.get("problem")):
                    continue
                row = verdict | {"deliverable_id": identity, "version": version["version"],
                                 "artifact": version["path"], "workstreams": workstreams[identity]}
                if problem["state"] in ("open", "revising"):
                    rows.append(row)
                elif problem["state"] == "applied":
                    applied.append(row)
        if applied:
            rows.append(max(applied, key=lambda row: row["at"]))
    return rows


def version_readings(tool, entry, ws, kept):
    """The readings of one judged version for one workstream."""
    manifest = entry["manifest"]
    version = f"{manifest['deliverable_id']}@{manifest['version']}"
    events = tool.judgements(entry)
    scales = {tool.judge_of(event): event["scale"] for event in events if "scale" in event}
    out = []
    for event in events:
        judge = tool.judge_of(event)
        ref = str(tool.event_path(entry, event))
        base = {"at": event["at"], "ws": ws, "reading": "good", "version": version, "judge": judge}
        if "score" in event:
            score = base | {"metric": "critic_score", "value": event["score"],
                            "unit": event.get("scale") or scales.get(judge, "unstated"), "source": source(ref)}
            if kept is not None:
                score["kept"] = kept
            out.append(score)
        if "publish_as_is" in event:
            out.append(base | {"metric": "publish_as_is", "value": int(event["publish_as_is"]), "unit": "yes",
                               "source": source(ref)})
        for comparison in event.get("comparisons", []):
            out.append(base | {"metric": "win", "value": RESULT[comparison["result"]], "unit": "win",
                               "target": comparison["reference"], "critical": comparison["critical"],
                               "source": source(ref + cited(comparison["cites"]))})
    return out


def cited(cites):
    """Pages or timestamps as a source-ref fragment: `#t=` when every cite is a timestamp, else `#p=`."""
    if not cites:
        return ""
    return ("#t=" if all(TIMESTAMP.match(cite) for cite in cites) else "#p=") + ",".join(cites)


def source(ref):
    return {"kind": "deliverable-records", "ref": ref}
