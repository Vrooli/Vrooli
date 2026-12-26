"""Operator decisions linked to the workstreams they hold, answers to recheck, and courier delivery."""

import collections
import json
import os
import re

import needs_you


def link_decisions(items: list[dict], status: dict | None) -> None:
    workstreams_by_decision = collections.defaultdict(set)
    holds_by_decision = collections.defaultdict(list)
    for stream in (status or {}).get("workstreams", []):
        for blocker in stream["blocked_by"]:
            if blocker.get("ref") and blocker["owner"] == "operator":
                workstreams_by_decision[blocker["ref"]].add(stream["id"])
                holds_by_decision[blocker["ref"]].append(blocker["what"])
    for item in items:
        item["workstreams"] = sorted(workstreams_by_decision.get(item["id"], ()))
        item["holds"] = list(dict.fromkeys(holds_by_decision.get(item["id"], ())))


def recorded_answer_holds(effects: list[dict], status: dict | None, current: set[str]) -> list[dict]:
    latest = {}
    for effect in effects:
        ident = effect["id"]
        if ident not in current and (ident not in latest or
                needs_you.utc(effect["answer_stamp"]) >= needs_you.utc(latest[ident]["answer_stamp"])):
            latest[ident] = effect
    matches = {}
    for stream in (status or {}).get("workstreams", []):
        if stream["state"] != "open":
            continue
        for blocker in stream["blocked_by"]:
            if blocker["owner"] != "operator":
                continue
            # Older models put exact decision IDs in the blocker text.
            refs = ([blocker["ref"]] if blocker.get("ref") else
                    re.findall(r"[A-Za-z0-9_-]+", blocker["what"]))
            for ident in dict.fromkeys(refs):
                if ident not in latest:
                    continue
                effect = latest[ident]
                match = matches.setdefault(ident, {
                    "id": ident, "answer": effect["answer"], "answer_stamp": effect["answer_stamp"],
                    "recorded_at": effect["recorded_at"], "source": effect["source"],
                    "recorded_effect": effect["detail"], "holds": [],
                })
                hold = {"workstream": stream["id"], "what": blocker["what"]}
                if hold not in match["holds"]:
                    match["holds"].append(hold)
    return list(matches.values())


def link_courier(items: list[dict]) -> str | None:
    snapshot = os.environ.get("RESEARCH_DESK_WORKER_COURIER")
    if snapshot == "unavailable":
        return "Live courier status unavailable. File records are shown."
    if snapshot:
        data = json.loads(snapshot)
        rows = data if isinstance(data, list) else data["items"]
        deliveries = {(row["id"], source): row for row in rows for source in row["sources"]}
        for item in items:
            if delivery := deliveries.get((item["id"], item["source"])):
                item["courier"] = delivery
        if isinstance(data, dict) and (reason := data.get("hub_reason")):
            return f"Notification Hub was not read by the courier. {reason}"
    return None


def commissions(home):
    return [needs_you.Commission(folder, home) for folder in sorted((home / "cohorts").glob("*")) if folder.is_dir()]


def resolution_label(receipt: dict) -> str:
    if receipt.get("defaulted"):
        return "Notification Hub default"
    if receipt.get("delegated"):
        return "Delegated answer"
    return "Recorded answer"


def print_answer_recovery_reference(answer: dict, inbox_path: str) -> None:
    print(f"  Answer entry · {inbox_path} · {answer['stamp']}")
    if key := answer.get("executor_key"):
        print(f"  Executor idempotency key · {key}")
