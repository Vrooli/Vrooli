"""Freelance pipeline intake, qualification, dedupe and capability-gap ledger.

The pipeline updates opportunities itself, records why each candidate is or is not
ready for an unsent proposal, and ranks capability gaps from real demand. It never
contacts anyone, submits a proposal, or asks the operator to review routine screens.
"""
from __future__ import annotations

import argparse
import datetime as dt
import json
from collections import Counter, defaultdict
from pathlib import Path
import sys

DEFAULT_CAPABILITIES = Path(__file__).with_name("capabilities.json")
MAX_PUBLICATION_AGE_HOURS = 48
MAX_SOURCE_AGE_MINUTES = 60
DETECTION_TARGET_MINUTES = 60
QUALIFYING_FUNDING = {"escrow_funded", "funded_milestone", "stated_payout_terms"}


def _parse(value):
    if not isinstance(value, str) or not value.strip():
        return None
    try:
        stamp = dt.datetime.fromisoformat(value.replace("Z", "+00:00"))
    except ValueError:
        return None
    if stamp.tzinfo is None:
        return None
    return stamp.astimezone(dt.timezone.utc)


def _iso(stamp):
    return stamp.astimezone(dt.timezone.utc).isoformat().replace("+00:00", "Z")


def _load_listings(path):
    data = json.loads(Path(path).read_text(encoding="utf-8"))
    rows = data.get("items") if isinstance(data, dict) else data
    if not isinstance(rows, list):
        raise ValueError("input must be a list or an object with an items list")
    return [row for row in rows if isinstance(row, dict)]


def _load_capabilities(path):
    data = json.loads(Path(path).read_text(encoding="utf-8"))
    categories = data.get("categories") if isinstance(data, dict) else None
    if not isinstance(categories, dict):
        raise ValueError("capabilities file must hold a categories object")
    return categories


def _prior(state_dir):
    path = Path(state_dir) / "opportunities.json"
    if not path.is_file():
        return {}
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError):
        return {}
    return {row["id"]: row for row in data.get("items", []) if isinstance(row, dict) and row.get("id")}


def screen(listing, now, capabilities, prior_row=None):
    """Return a normalized pipeline record with explicit pass reasons."""
    listing_id = str(listing.get("id") or "").strip()
    if not listing_id:
        raise ValueError("each listing requires an id")
    title = str(listing.get("title") or "").strip()
    url = str(listing.get("url") or "").strip()
    category_id = str(listing.get("category") or "").strip()
    category = capabilities.get(category_id) if isinstance(capabilities.get(category_id), dict) else {}
    category_status = str(category.get("status") or "unknown")
    published = _parse(listing.get("published_at"))
    observed = _parse(listing.get("observed_at"))
    checked = _parse(listing.get("source_checked_at"))
    age_hours = ((observed - published).total_seconds() / 3600) if observed and published else None
    source_age_minutes = ((now - checked).total_seconds() / 60) if checked else None
    latency_minutes = ((observed - published).total_seconds() / 60) if observed and published else None
    funding = listing.get("funding") if isinstance(listing.get("funding"), dict) else {}
    funding_evidence = str(funding.get("evidence") or "unknown")
    funding_source = str(funding.get("source_url") or "").strip()
    reasons = []
    hard_pass = False
    if listing.get("status") != "open":
        reasons.append("listing is not open")
        hard_pass = True
    if not published:
        reasons.append("original publication timestamp missing or invalid")
        hard_pass = True
    elif age_hours is not None and age_hours > MAX_PUBLICATION_AGE_HOURS:
        reasons.append(f"original publication is {age_hours:.1f}h old (> {MAX_PUBLICATION_AGE_HOURS}h)")
        hard_pass = True
    if not checked:
        reasons.append("source recheck timestamp missing")
        hard_pass = True
    elif source_age_minutes is not None and (source_age_minutes < -1 or source_age_minutes > MAX_SOURCE_AGE_MINUTES):
        reasons.append(f"source recheck is {source_age_minutes:.1f} min old (> {MAX_SOURCE_AGE_MINUTES} min)")
        hard_pass = True
    if funding_evidence not in QUALIFYING_FUNDING or not funding_source:
        reasons.append(f"funding evidence is {funding_evidence}; funded escrow/milestone or stated payout with source URL is required")
        hard_pass = True
    if listing.get("work_remains") is not True:
        reasons.append("current work-remains evidence is not confirmed true")
        hard_pass = True
    if listing.get("route_permitted") is not True:
        reasons.append("permitted source/read/submit route is not confirmed")
        hard_pass = True
    if listing.get("scope_fit", "direct") != "direct":
        reasons.append(f"scope fit is {listing.get('scope_fit')}, not direct")
        hard_pass = True
    if category_status != "proven":
        reasons.append(f"category {category_id or 'unclassified'} is {category_status}, not proven")
        decision = "capability_gap"
    elif hard_pass:
        decision = "pass"
    else:
        decision = "prepare_unsent_proposal"
        reasons.append("qualified for an unsent proposal packet; no external action authorized")
    existing = prior_row or {}
    return {
        "id": listing_id,
        "title": title,
        "url": url,
        "category": category_id or None,
        "category_name": category.get("name"),
        "category_status": category_status,
        "published_at": listing.get("published_at"),
        "first_seen": existing.get("first_seen") or (observed.isoformat().replace("+00:00", "Z") if observed else None),
        "last_seen": _iso(now),
        "observed_at": listing.get("observed_at"),
        "source_checked_at": listing.get("source_checked_at"),
        "status": listing.get("status"),
        "funding": {"evidence": funding_evidence, "amount": funding.get("amount"), "currency": funding.get("currency"),
                    "source_url": funding_source or None},
        "decision": decision,
        "reasons": reasons,
        "detection_latency_minutes": round(latency_minutes, 1) if latency_minutes is not None else None,
        "detection_sla_met": (latency_minutes is not None and latency_minutes <= DETECTION_TARGET_MINUTES),
        "age_hours": round(age_hours, 2) if age_hours is not None else None,
        "source_age_minutes": round(source_age_minutes, 1) if source_age_minutes is not None else None,
        "unsent_only": True,
    }


def ingest(input_path, state_dir, capabilities_path=DEFAULT_CAPABILITIES, now=None):
    state = Path(state_dir).expanduser()
    state.mkdir(parents=True, exist_ok=True)
    capabilities = _load_capabilities(capabilities_path)
    current = _parse(now) if now else dt.datetime.now(dt.timezone.utc)
    if current is None:
        raise ValueError("--now must be timezone-qualified ISO 8601")
    previous = _prior(state)
    existing_items = dict(previous)
    duplicates = 0
    incoming = _load_listings(input_path)
    # Observation-level dedupe inside this batch: for a repeated native id keep
    # the newest observation; equal timestamps keep the first occurrence.
    batch: dict[str, dict] = {}
    ids = []
    for listing in incoming:
        listing_id = str(listing.get("id") or "").strip()
        if not listing_id:
            raise ValueError("each listing requires an id")
        ids.append(listing_id)
        existing = batch.get(listing_id)
        if existing is None:
            batch[listing_id] = listing
            continue
        existing_seen = _parse(existing.get("observed_at"))
        new_seen = _parse(listing.get("observed_at"))
        if new_seen is not None and (existing_seen is None or new_seen > existing_seen):
            batch[listing_id] = listing
    duplicates = max(0, len(ids) - len(set(ids)))
    for listing_id, listing in batch.items():
        record = screen(listing, current, capabilities, existing_items.get(listing_id))
        prior = existing_items.get(listing_id)
        if prior is not None:
            record["first_seen"] = prior.get("first_seen") or record["first_seen"]
        existing_items[listing_id] = record
    rows = sorted(existing_items.values(), key=lambda row: (row.get("last_seen") or "", row["id"]), reverse=True)
    (state / "opportunities.json").write_text(json.dumps({"schema_version": 1, "generated_at": _iso(current), "items": rows}, indent=2) + "\n")
    summary = summarize(rows, capabilities, current)
    (state / "pipeline.json").write_text(json.dumps(summary, indent=2) + "\n")
    (state / "PROGRESS.md").write_text(markdown(summary) + "\n")
    return summary


def summarize(rows, capabilities, now):
    latest = {}
    for row in rows:
        # Most recent observation per id wins; first_seen is preserved by ingest.
        latest[row["id"]] = row
    decisions = Counter(row["decision"] for row in latest.values())
    gaps = defaultdict(lambda: {"category": None, "name": None, "status": None, "near_miss_count": 0, "reasons": Counter()})
    for row in latest.values():
        if row["decision"] == "capability_gap":
            gap = gaps[row.get("category") or "unclassified"]
            gap["category"] = row.get("category")
            gap["name"] = row.get("category_name") or "Unclassified"
            gap["status"] = row.get("category_status")
            gap["near_miss_count"] += 1
            gap["reasons"].update([r.split(";")[0] for r in row["reasons"] if "not proven" not in r])
    gap_rows = []
    for gap in gaps.values():
        gap_rows.append({**gap, "reasons": dict(gap["reasons"])})
    gap_rows.sort(key=lambda gap: (-gap["near_miss_count"], gap["category"] or ""))
    capabilities_summary = []
    for cid, row in sorted(capabilities.items()):
        capabilities_summary.append({"id": cid, "name": row.get("name"), "status": row.get("status"),
                                     "gap_demand": next((g["near_miss_count"] for g in gap_rows if g["category"] == cid), 0)})
    return {
        "schema_version": 1,
        "generated_at": _iso(now),
        "total_opportunities": len(latest),
        "decisions": dict(decisions),
        "qualified_unsent": decisions.get("prepare_unsent_proposal", 0),
        "capability_gaps": gap_rows,
        "capabilities": capabilities_summary,
        "detection": {
            "met": sum(1 for row in latest.values() if row.get("detection_sla_met")),
            "missed": sum(1 for row in latest.values() if row.get("detection_latency_minutes") is not None and not row.get("detection_sla_met")),
            "unknown": sum(1 for row in latest.values() if row.get("detection_latency_minutes") is None),
        },
        "source_health": {
            "fresh": sum(1 for row in latest.values() if row.get("source_age_minutes") is not None and 0 <= row["source_age_minutes"] <= MAX_SOURCE_AGE_MINUTES),
            "stale": sum(1 for row in latest.values() if row.get("source_age_minutes") is not None and row["source_age_minutes"] > MAX_SOURCE_AGE_MINUTES),
            "unknown": sum(1 for row in latest.values() if row.get("source_age_minutes") is None),
        },
        "unsent_only": True,
        "opportunities": [latest[key] for key in sorted(latest)],
    }


def markdown(summary):
    lines = [
        "# Freelance pipeline progress",
        "",
        f"Generated {summary['generated_at']} · {summary['total_opportunities']} opportunities tracked",
        "",
        f"- Decisions: {', '.join(f'{k}={v}' for k, v in sorted(summary['decisions'].items())) or 'none'}",
        f"- Unsent proposals qualified: {summary['qualified_unsent']}",
        f"- Detection SLA: {summary['detection']['met']} met · {summary['detection']['missed']} missed · {summary['detection']['unknown']} unknown",
        f"- Source freshness: {summary['source_health']['fresh']} fresh · {summary['source_health']['stale']} stale · {summary['source_health']['unknown']} unknown",
        "",
        "## Capability gaps (where demand is met by building, not operator screening)",
        "",
    ]
    if summary["capability_gaps"]:
        for gap in summary["capability_gaps"]:
            lines.append(f"- **{gap['category']} {gap['name']}** — {gap['status']} · {gap['near_miss_count']} near-miss demand · "
                         f"reasons: {', '.join(f'{k} ({v})' for k, v in sorted(gap['reasons'].items()))}")
    else:
        lines.append("- No current capability gaps in this batch.")
    lines += ["", "## Categories", ""]
    for row in summary["capabilities"]:
        lines.append(f"- {row['id']} {row['name']}: {row['status']} · gap demand {row['gap_demand']}")
    lines += ["", "Nothing external was sent, submitted, or purchased. Routing this state is operational; no operator review is requested for routine screens."]
    return "\n".join(lines)


def query(state_dir, *, category=None, decision=None):
    data = json.loads((Path(state_dir).expanduser() / "pipeline.json").read_text(encoding="utf-8"))
    rows = data.get("opportunities", [])
    if category:
        rows = [row for row in rows if row.get("category") == category]
    if decision:
        rows = [row for row in rows if row.get("decision") == decision]
    return rows


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="command", required=True)
    ingest_p = sub.add_parser("ingest")
    ingest_p.add_argument("--input", required=True)
    ingest_p.add_argument("--state-dir", required=True)
    ingest_p.add_argument("--capabilities", default=str(DEFAULT_CAPABILITIES))
    ingest_p.add_argument("--now")
    report_p = sub.add_parser("report")
    report_p.add_argument("--state-dir", required=True)
    query_p = sub.add_parser("query")
    query_p.add_argument("--state-dir", required=True)
    query_p.add_argument("--category")
    query_p.add_argument("--decision")
    query_p.add_argument("--json", action="store_true")
    args = parser.parse_args(argv)
    if args.command == "ingest":
        summary = ingest(args.input, args.state_dir, args.capabilities, args.now)
        print(json.dumps({k: summary[k] for k in ("generated_at", "total_opportunities", "decisions", "qualified_unsent")} | {"state_dir": str(Path(args.state_dir).expanduser())}, sort_keys=True))
    elif args.command == "report":
        print((Path(args.state_dir).expanduser() / "PROGRESS.md").read_text(encoding="utf-8"), end="")
    else:
        rows = query(args.state_dir, category=args.category, decision=args.decision)
        if args.json:
            print(json.dumps(rows, indent=2))
        else:
            for row in rows:
                print(f"{row['id']} · {row['category']} · {row['decision']} · {row['title']} · {'; '.join(row['reasons'])}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
