#!/usr/bin/env python3
"""Replay OE1 data cases against the real Content Desk rule gate in isolated stores."""
from __future__ import annotations

import argparse
import copy
import json
import sys
import tempfile
from pathlib import Path

import outreach_rules
import outreach_store

ALLOWED_LEAD_FIELDS = {"origin", "source_family", "recipient_language", "recipient_type",
                       "audience_evidence_ref"}
ALLOWED_ROUTE_FIELDS = {"channel", "jurisdiction", "stage"}
ALLOWED_REGISTER_FIELDS = {"checked_on", "clause", "source", "source_revision", "application",
                           "route_gate.allowed_channels", "route_gate.source_markers"}


def set_field(row: dict, path: str, value) -> None:
    parts = path.split(".")
    target = row
    for part in parts[:-1]:
        target = target.setdefault(part, {})
    target[parts[-1]] = value


def evaluate_case(case: dict) -> dict:
    route = {"campaign_id": "aquila-launch-partners", "lead_id": "AQ-001", "channel": "email",
             "jurisdiction": "US", "stage": "prepare"}
    with tempfile.TemporaryDirectory(prefix="oe1-case-") as tmp:
        conn = outreach_store.connect(Path(tmp) / "outreach.db")
        try:
            outreach_store.init_db(conn)
            outreach_store.sync_registry(conn)
            # Frozen synthetic default: all ordinary-route cases start with explicit eligible facts.
            conn.execute(
                "UPDATE leads SET gates_json=? WHERE campaign_id=? AND lead_id=?",
                ('{"audience_profile_json":"{\\"recipient_language\\":\\"en\\",\\"recipient_type\\":\\"business\\",\\"audience_evidence_ref\\":\\"https://evidence.invalid/oe1-us-b2b\\"}"}',
                 "aquila-launch-partners", "AQ-001"),
            )
            register = copy.deepcopy(outreach_rules.load_register())
            for change in case.get("mutations", []):
                target = change.get("target")
                if target == "route" and change.get("field") in ALLOWED_ROUTE_FIELDS:
                    route[change["field"]] = change.get("value")
                elif target == "lead" and change.get("field") in ALLOWED_LEAD_FIELDS:
                    row = conn.execute("SELECT gates_json FROM leads WHERE campaign_id=? AND lead_id=?",
                                       (route["campaign_id"], route["lead_id"])).fetchone()
                    gates = json.loads(row["gates_json"] or "{}")
                    if change["field"] in {"origin", "source_family"}:
                        conn.execute(f"UPDATE leads SET {change['field']}=? WHERE campaign_id=? AND lead_id=?",
                                     (change.get("value"), route["campaign_id"], route["lead_id"]))
                    else:
                        profile = json.loads(gates.get("audience_profile_json") or "{}")
                        profile[change["field"]] = change.get("value")
                        gates["audience_profile_json"] = json.dumps(profile)
                        conn.execute("UPDATE leads SET gates_json=? WHERE campaign_id=? AND lead_id=?",
                                     (json.dumps(gates), route["campaign_id"], route["lead_id"]))
                elif target == "register":
                    platform = change.get("platform")
                    rows = register.get("platform_clauses", [])
                    if change.get("op") == "remove-platform":
                        register["platform_clauses"] = [row for row in rows if row.get("platform") != platform]
                    elif change.get("op") == "duplicate-platform":
                        match = next((row for row in rows if row.get("platform") == platform), None)
                        if match:
                            register["platform_clauses"].append(copy.deepcopy(match))
                    elif change.get("op") == "set-platform-field" and change.get("field_path") in ALLOWED_REGISTER_FIELDS:
                        match = next((row for row in rows if row.get("platform") == platform), None)
                        if match:
                            set_field(match, change["field_path"], change.get("value"))
                    else:
                        raise ValueError(f"unsupported register mutation: {change!r}")
                elif target == "suppression":
                    outreach_store.add_suppression(conn, change["kind"], change["value"],
                                                    "OE1 fixture", export_path=Path(tmp) / "suppressions.json")
                else:
                    raise ValueError(f"unsupported mutation: {change!r}")
            conn.commit()
            result = outreach_rules.evaluate(conn, **route, register=register)
            expected = case["expect"]
            failures = []
            if result["status"] != expected.get("status"):
                failures.append(f"status expected {expected.get('status')} got {result['status']}")
            for block in expected.get("blocks_all", []):
                if block not in result["blocks"]:
                    failures.append(f"missing block {block}")
            for pending in expected.get("pending_all", []):
                if pending not in result["pending"]:
                    failures.append(f"missing pending {pending}")
            for check_id, status in (expected.get("checks") or {}).items():
                found = next((row for row in result["checks"] if row["id"] == check_id), None)
                if not found or found["status"] != status:
                    failures.append(f"check {check_id} expected {status} got {found and found['status']}")
            if result.get("external_effects") != "disabled" or result.get("send_credential") != "none":
                failures.append("external-effect boundary changed")
            return {"id": case.get("id"), "pass": not failures, "failures": failures,
                    "actual_status": result["status"], "actual_blocks": result["blocks"],
                    "actual_pending": result["pending"]}
        finally:
            conn.close()


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("cases", type=Path)
    args = parser.parse_args(argv)
    try:
        data = json.loads(args.cases.read_text(encoding="utf-8"))
    except (OSError, ValueError) as exc:
        parser.error(str(exc))
    if data.get("schema") != "oe1.rule-cases/v1" or not isinstance(data.get("cases"), list):
        parser.error("case file must use oe1.rule-cases/v1 and contain a cases list")
    ids = [case.get("id") for case in data["cases"]]
    if any(not isinstance(ident, str) or not ident.strip() for ident in ids) or len(ids) != len(set(ids)):
        parser.error("every case needs a unique nonempty id")
    results = [evaluate_case(case) for case in data["cases"]]
    for row in results:
        print(f"{row['id']} {'PASS' if row['pass'] else 'FAIL'} status={row['actual_status']} blocks={','.join(row['actual_blocks']) or 'none'}")
        for failure in row["failures"]:
            print(f"  {failure}")
    print(f"cases: {sum(row['pass'] for row in results)}/{len(results)} passed")
    return 0 if all(row["pass"] for row in results) else 1


if __name__ == "__main__":
    raise SystemExit(main())
