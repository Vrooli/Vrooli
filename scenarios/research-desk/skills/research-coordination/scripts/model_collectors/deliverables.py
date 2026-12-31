"""Readings from the deliverable records (tools/deliverable-records), the only owner of ratings and verdicts.

For each workstream whose judge.deliverable_ids names works recorded in the topic, each judged version gives
a `critic_score` (`judge` operator or `critic:<id>`, `version` `<deliverable_id>@<version>`, `unit` the scale
the judge stated, `kept` once the records' keep rule decides), a `publish_as_is` when stated, and a `win`
per blind comparison (1, 0, or 0.5 for a tie; `target` the reference, `critical` its critical defects, cited
pages or timestamps as `#p=` or `#t=` in the source ref). Every reading cites its verdict event file.
Review-experience ratings score the review, not the work, and give no reading.

The operator's recorded choices become style standings: one `style_win_rate` and `style_picks` reading per
style, for each workstream that names the work family the choice was about (`option` the style, citing the
choice file). This is how "which styles win" reaches the climb without a terminal step, and it keeps the
losers the old flow threw away.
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
            if identity not in ws["judge"].get("feedback_only_ids", []):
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
    readings += style_readings(tool, Path(topic_dir), wanted)
    return readings


def style_readings(tool, topic_dir, wanted):
    """The operator's recorded choices as style standings, one reading per style per workstream that names the work
    family. Keeps the losers: a style that keeps winning is a signal to keep making it; one that keeps losing is a
    signal to improve the skill or tool behind it. Nothing is read when no choice has been recorded."""
    tally = {}
    for owner in tool.topic_owners(topic_dir):
        for choice in tool.read_choices(owner):
            identity = choice["deliverable_id"]
            if identity not in wanted:
                continue
            for option in choice["options"]:
                style = option.get("style")
                if not style:
                    continue
                row = tally.setdefault((identity, style), {"wins": 0, "picks": 0, "at": choice["at"],
                                                           "ref": choice.get("_source", "")})
                row["picks"] += 1
                if option["id"] == choice["chosen"]:
                    row["wins"] += 1
                if choice["at"] > row["at"]:
                    row["at"], row["ref"] = choice["at"], choice.get("_source", row["ref"])
    out = []
    for (identity, style), row in sorted(tally.items()):
        for ws in wanted[identity]:
            out.append(reading(row["at"], ws, "style_win_rate", round(row["wins"] / row["picks"], 4), "ratio",
                               row["ref"], option=style, per="option"))
            out.append(reading(row["at"], ws, "style_picks", row["picks"], "picks", row["ref"], option=style))
    return out


def reading(at, ws, metric, value, unit, ref, **fields):
    """One style reading, in the readingLine field set, citing the choice file that proves it."""
    row = {"at": at, "ws": ws, "reading": "good", "metric": metric, "value": value, "unit": unit}
    row.update({key: value for key, value in fields.items() if value is not None})
    row["source"] = {"kind": "deliverable-records", "ref": ref}
    return row


def operator_feedback(topic_dir, model):
    """Show open revision feedback and the most recent applied verdict for each modeled deliverable."""
    workstreams = {}
    for ws in model.get("workstreams", []):
        judge = ws.get("judge", {})
        for identity in set(judge.get("deliverable_ids", [])) | set(judge.get("feedback_only_ids", [])):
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
    out = []
    for event in tool.overall_judgements(entry):
        judge = tool.judge_of(event)
        ref = str(tool.event_path(entry, event))
        base = {"at": event["at"], "ws": ws, "reading": "good", "version": version, "judge": judge}
        if "score" in event:
            score = base | {"metric": "critic_score", "value": event["score"],
                            "unit": event.get("scale", "unstated"), "source": source(ref)}
            if correction := event.get("_scale_event"):
                # Citing both events keeps a later return to the same scale distinct in the ledger.
                path = tool.event_path(entry, correction)
                score.update(at=correction["at"], source=source(f"{ref}#scale={path.name}"))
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
