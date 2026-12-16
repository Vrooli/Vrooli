#!/usr/bin/env python3
"""Opportunity economics, uncertain-input modeling and marketing schedule for outreach.

This is a planning/modeling layer over the durable outreach state. It does not
send, approve, publish or spend. It reads reviewed opportunity inputs, computes
explicit low/base/high scenarios and one-way sensitivities, reads live campaign
state from the outreach store, validates the dated marketing schedule and
renders a self-contained HTML proof/report.

Every conversion/capacity input is labelled with an evidence grade. Nothing
here turns an assumption into an observed rate; unobserved inputs stay visible
and the cheapest measurement is named.
"""
from __future__ import annotations

import datetime as dt
import html
import json
import math
from pathlib import Path

import outreach_store as store

PLAN_DIR = store.OUTREACH / "planning"
OPPORTUNITIES_PATH = PLAN_DIR / "opportunities.json"
SCHEDULE_PATH = PLAN_DIR / "schedule.json"
MODEL_PATH = PLAN_DIR / "model.json"
POSTS_PATH = store.OUTREACH / "proof" / "proposed-posts" / "posts.json"
REPORT_DIR = store.OUTREACH / "proof" / "money-sprint-plan"
REPO_ROOT = store.SCENARIO.parents[1]

REQUIRED_OPP_FIELDS = (
    "id", "title", "article_play", "portfolio_line", "status", "offer", "audience",
    "channel", "evidence_grade", "evidence_basis", "cheapest_measurement",
    "kill_rule", "next_gate", "first_dollar_window_days", "evidence_refs",
)


def _read(path: Path) -> dict:
    return json.loads(path.read_text())


def load_opportunities(path: Path | None = None) -> dict:
    return _read(path or OPPORTUNITIES_PATH)


def load_schedule(path: Path | None = None) -> dict:
    return _read(path or SCHEDULE_PATH)


def load_posts(path: Path | None = None) -> dict:
    return _read(path or POSTS_PATH)


def _scenario_index_range(value) -> tuple[float, float, float]:
    if isinstance(value, (int, float)):
        v = float(value)
        return v, v, v
    if not isinstance(value, list) or len(value) != 3:
        raise ValueError(f"expected number or [low, base, high], got {value!r}")
    low, base, high = (float(x) for x in value)
    if not (low <= base <= high):
        raise ValueError(f"range must be ordered low<=base<=high, got {value!r}")
    return low, base, high


def _compute_funnel(opp: dict) -> dict:
    funnel = opp.get("funnel") or {}
    sends = _scenario_index_range(funnel["sends_per_month"])
    reply = _scenario_index_range(funnel["reply_rate"])
    meeting = _scenario_index_range(funnel["meeting_rate_of_replies"])
    close = _scenario_index_range(funnel["close_rate_of_meetings"])
    capacity = _scenario_index_range(funnel.get("delivery_capacity_per_month", [999, 999, 999]))
    price = float(opp.get("price_usd") or 0)
    direct_cost = float(opp.get("direct_cost_per_sale_usd") or 0)
    fixed_cost = float(opp.get("fixed_monthly_cost_usd") or 0)
    scenarios = {}
    labels = ("low", "base", "high")
    for i, label in enumerate(labels):
        replies = sends[i] * reply[i]
        meetings = replies * meeting[i]
        raw_wins = meetings * close[i]
        wins = min(raw_wins, capacity[i])
        revenue = wins * price
        variable_cost = wins * direct_cost
        net = revenue - variable_cost - fixed_cost
        scenarios[label] = {
            "sends": round(sends[i], 2),
            "replies": round(replies, 2),
            "meetings": round(meetings, 2),
            "raw_wins": round(raw_wins, 3),
            "wins": round(wins, 3),
            "revenue_usd": round(revenue, 2),
            "direct_cost_usd": round(variable_cost + fixed_cost, 2),
            "net_usd": round(net, 2),
            "repeatable_monthly_net_usd": round(net, 2) if opp.get("repeatable") else 0.0,
        }
    contribution = price - direct_cost
    break_even_units = None
    if contribution > 0:
        break_even_units = 0 if fixed_cost == 0 else math.ceil(fixed_cost / contribution)
    model_inputs = {
        "sends_per_month": sends,
        "reply_rate": reply,
        "meeting_rate_of_replies": meeting,
        "close_rate_of_meetings": close,
        "delivery_capacity_per_month": capacity,
    }
    return {
        "model_kind": "outbound_funnel",
        "scenarios": scenarios,
        "monthly_repeatable_net_usd": {
            "low": scenarios["low"]["repeatable_monthly_net_usd"],
            "base": scenarios["base"]["repeatable_monthly_net_usd"],
            "high": scenarios["high"]["repeatable_monthly_net_usd"],
        },
        "break_even_units": break_even_units,
        "contribution_per_sale_usd": round(contribution, 2),
        "inputs": model_inputs,
        "input_grades": {k: opp.get("evidence_grade", "assumed") for k in model_inputs},
    }


def _compute_units(opp: dict) -> dict:
    units = _scenario_index_range(opp["monthly_units"])
    capacity = _scenario_index_range(opp.get("delivery_capacity_per_month", [999, 999, 999]))
    price = float(opp.get("price_usd") or 0)
    direct_cost = float(opp.get("direct_cost_per_sale_usd") or 0)
    fixed_cost = float(opp.get("fixed_monthly_cost_usd") or 0)
    scenarios = {}
    for i, label in enumerate(("low", "base", "high")):
        wins = min(units[i], capacity[i])
        revenue = wins * price
        variable_cost = wins * direct_cost
        net = revenue - variable_cost - fixed_cost
        scenarios[label] = {
            "wins": round(wins, 3),
            "revenue_usd": round(revenue, 2),
            "direct_cost_usd": round(variable_cost + fixed_cost, 2),
            "net_usd": round(net, 2),
            "repeatable_monthly_net_usd": round(net, 2) if opp.get("repeatable") else 0.0,
        }
    contribution = price - direct_cost
    break_even_units = None
    if contribution > 0:
        break_even_units = 0 if fixed_cost == 0 else math.ceil(fixed_cost / contribution)
    model_inputs = {"monthly_units": units, "delivery_capacity_per_month": capacity}
    return {
        "model_kind": "unit_sales",
        "scenarios": scenarios,
        "monthly_repeatable_net_usd": {
            "low": scenarios["low"]["repeatable_monthly_net_usd"],
            "base": scenarios["base"]["repeatable_monthly_net_usd"],
            "high": scenarios["high"]["repeatable_monthly_net_usd"],
        },
        "break_even_units": break_even_units,
        "contribution_per_sale_usd": round(contribution, 2),
        "inputs": model_inputs,
        "input_grades": {k: opp.get("evidence_grade", "assumed") for k in model_inputs},
    }


def _sensitivity(opp: dict, model: dict) -> list[dict]:
    """One-at-a-time low/high swing on base net. Assumption sensitivity, not probability."""
    kind = model["model_kind"]
    price = float(opp.get("price_usd") or 0)
    direct_cost = float(opp.get("direct_cost_per_sale_usd") or 0)
    fixed_cost = float(opp.get("fixed_monthly_cost_usd") or 0)
    base = model["scenarios"]["base"]
    if kind == "outbound_funnel":
        inp = model["inputs"]
        base_net = base["net_usd"]

        def net_with(sends, reply, meeting, close_rate, capacity):
            wins = min(sends * reply * meeting * close_rate, capacity)
            return wins * price - wins * direct_cost - fixed_cost

        replay = {
            "sends_per_month": lambda v: net_with(v, inp["reply_rate"][1], inp["meeting_rate_of_replies"][1], inp["close_rate_of_meetings"][1], inp["delivery_capacity_per_month"][1]),
            "reply_rate": lambda v: net_with(inp["sends_per_month"][1], v, inp["meeting_rate_of_replies"][1], inp["close_rate_of_meetings"][1], inp["delivery_capacity_per_month"][1]),
            "meeting_rate_of_replies": lambda v: net_with(inp["sends_per_month"][1], inp["reply_rate"][1], v, inp["close_rate_of_meetings"][1], inp["delivery_capacity_per_month"][1]),
            "close_rate_of_meetings": lambda v: net_with(inp["sends_per_month"][1], inp["reply_rate"][1], inp["meeting_rate_of_replies"][1], v, inp["delivery_capacity_per_month"][1]),
            "delivery_capacity_per_month": lambda v: net_with(inp["sends_per_month"][1], inp["reply_rate"][1], inp["meeting_rate_of_replies"][1], inp["close_rate_of_meetings"][1], v),
        }
        rows = []
        for name, fn in replay.items():
            low, _base, high = inp[name]
            low_net = round(fn(low), 2)
            high_net = round(fn(high), 2)
            rows.append({
                "input": name,
                "low_value": low,
                "high_value": high,
                "low_net_usd": low_net,
                "high_net_usd": high_net,
                "spread_usd": round(abs(high_net - low_net), 2),
                "base_net_usd": base_net,
            })
        return sorted(rows, key=lambda r: -r["spread_usd"])
    inp = model["inputs"]
    low_net = round(min(inp["monthly_units"][0], inp["delivery_capacity_per_month"][0]) * (price - direct_cost) - fixed_cost, 2)
    high_net = round(min(inp["monthly_units"][2], inp["delivery_capacity_per_month"][2]) * (price - direct_cost) - fixed_cost, 2)
    return [{
        "input": "monthly_units",
        "low_value": inp["monthly_units"][0],
        "high_value": inp["monthly_units"][2],
        "low_net_usd": low_net,
        "high_net_usd": high_net,
        "spread_usd": round(abs(high_net - low_net), 2),
        "base_net_usd": base["net_usd"],
    }]


def _campaign_state(conn, campaign_id: str | None) -> dict | None:
    if not campaign_id:
        return None
    row = store.get_campaign(conn, campaign_id)
    if not row:
        return {"campaign_id": campaign_id, "present": False}
    q = store.qualification_summary(conn, campaign_id)
    counts = q["campaigns"].get(campaign_id, {}).get("counts", {})
    total_leads = int(conn.execute("SELECT COUNT(*) FROM leads WHERE campaign_id=?", (campaign_id,)).fetchone()[0])
    return {
        "campaign_id": campaign_id,
        "present": True,
        "status": row["status"],
        "line": row["line"],
        "leads": total_leads,
        "qualified": counts.get("qualified", 0),
        "held": counts.get("held", 0),
        "failed": counts.get("failed", 0),
        "approved": 0,
        "submitted": 0,
        "sends": 0,
    }


def compute_model(conn, *, opportunities: dict | None = None, date: str | None = None) -> dict:
    opportunities = opportunities or load_opportunities()
    date = date or dt.date.today().isoformat()
    results = []
    for opp in opportunities.get("opportunities") or []:
        if opp.get("model_kind") == "none":
            model = {
                "model_kind": "none",
                "scenarios": {
                    "low": {"revenue_usd": 0.0, "direct_cost_usd": 0.0, "net_usd": 0.0, "repeatable_monthly_net_usd": 0.0},
                    "base": {"revenue_usd": 0.0, "direct_cost_usd": 0.0, "net_usd": 0.0, "repeatable_monthly_net_usd": 0.0},
                    "high": {"revenue_usd": 0.0, "direct_cost_usd": 0.0, "net_usd": 0.0, "repeatable_monthly_net_usd": 0.0},
                },
                "monthly_repeatable_net_usd": {"low": 0.0, "base": 0.0, "high": 0.0},
                "break_even_units": None,
                "contribution_per_sale_usd": 0.0,
                "inputs": {},
                "input_grades": {},
            }
        elif opp.get("model_kind") == "unit_sales":
            model = _compute_units(opp)
        else:
            model = _compute_funnel(opp)
        sensitivities = _sensitivity(opp, model) if model["model_kind"] != "none" else []
        campaign_state = _campaign_state(conn, opp.get("linked_campaign"))
        low_days, high_days = _scenario_index_range(opp.get("first_dollar_window_days", [0, 0, 0]))[::2]
        observed = opp.get("evidence_grade") == "observed"
        day7_status = "possible_only_after_exact_approval_and_observed_close" if low_days <= 7 and observed else (
            "possible_only_after_exact_approval_and_observed_close" if low_days <= 7 else "outside_stated_window"
        )
        results.append({
            "id": opp["id"],
            "title": opp["title"],
            "article_play": opp["article_play"],
            "portfolio_line": opp["portfolio_line"],
            "status": opp["status"],
            "offer": opp["offer"],
            "audience": opp["audience"],
            "channel": opp["channel"],
            "price_usd": opp.get("price_usd"),
            "price_state": opp.get("price_state"),
            "repeatable": bool(opp.get("repeatable")),
            "evidence_grade": opp.get("evidence_grade", "assumed"),
            "evidence_basis": opp.get("evidence_basis"),
            "evidence_refs": opp.get("evidence_refs") or [],
            "linked_campaign": opp.get("linked_campaign"),
            "campaign_state": campaign_state,
            "linked_proof": opp.get("linked_proof") or [],
            "research_topic": opp.get("research_topic"),
            "current_blockers": opp.get("current_blockers") or [],
            "cheapest_measurement": opp.get("cheapest_measurement"),
            "kill_rule": opp.get("kill_rule"),
            "next_gate": opp.get("next_gate"),
            "first_dollar_window_days": {
                "low": low_days,
                "high": high_days,
                "day7_status": day7_status,
            },
            "model": model,
            "sensitivity": sensitivities,
            "assumptions": opp.get("assumptions") or [],
        })

    def total(field: str, scenario: str) -> float:
        return round(sum((r["model"]["scenarios"].get(scenario, {}).get(field, 0) or 0) for r in results), 2)

    top_sens = []
    for r in results:
        for s in r["sensitivity"][:2]:
            top_sens.append({
                "opportunity": r["id"],
                "input": s["input"],
                "spread_usd": s["spread_usd"],
                "low_net_usd": s["low_net_usd"],
                "high_net_usd": s["high_net_usd"],
                "evidence_grade": r["evidence_grade"],
            })
    top_sens.sort(key=lambda x: -x["spread_usd"])
    unobserved = [
        {"opportunity": r["id"], "grade": r["evidence_grade"], "inputs": list(r["model"]["inputs"].keys())}
        for r in results if r["evidence_grade"] != "observed"
    ]
    measures = []
    for r in results:
        if r["cheapest_measurement"] and r["cheapest_measurement"] not in measures:
            measures.append(r["cheapest_measurement"])
    db = store.db_status(conn, store.OUTREACH)
    return {
        "schema": "vrooli.outreach.money-model/v1",
        "date": date,
        "generated_at": store.utcnow(),
        "owner_scenario": "content-desk",
        "article": opportunities.get("article"),
        "model_note": opportunities.get("model_note"),
        "currency": "USD",
        "horizon_days": opportunities.get("horizon_days", 30),
        "external_effects": "disabled",
        "send_credential": "none",
        "opportunities": results,
        "summary": {
            "opportunities": len(results),
            "observed_evidence_opportunities": sum(1 for r in results if r["evidence_grade"] == "observed"),
            "assumed_evidence_opportunities": sum(1 for r in results if r["evidence_grade"] != "observed"),
            "modeled_30d_revenue_usd": {"low": total("revenue_usd", "low"), "base": total("revenue_usd", "base"), "high": total("revenue_usd", "high")},
            "modeled_30d_net_usd": {"low": total("net_usd", "low"), "base": total("net_usd", "base"), "high": total("net_usd", "high")},
            "modeled_monthly_repeatable_net_usd": {"low": total("repeatable_monthly_net_usd", "low"), "base": total("repeatable_monthly_net_usd", "base"), "high": total("repeatable_monthly_net_usd", "high")},
            "modeled_cash_by_day7_usd": 0.0,
            "day7_note": "No exact-approved send grant, released paid offer or observed close currently supports a 7-day cash forecast; the modeled 7-day figure stays $0 and first-dollar windows are conditional.",
            "portfolio_note": "Opportunity ranges are separate alternatives, not additive: the aggregate envelope sums alternatives and ignores shared capacity/operator time. It is an uncertainty view, not a plan forecast.",
            "current_reality": {
                "campaigns": db.get("campaigns", 0),
                "leads": db.get("leads", 0),
                "qualified": sum((c.get("counts", {}).get("qualified") or 0) for c in (store.qualification_summary(conn).get("campaigns") or {}).values()),
                "prepared_packets": db.get("prepared_packets", 0),
                "approved": (db.get("approvals") or {}).get("approved", 0),
                "delivered": (db.get("deliveries") or {}).get("delivered", 0),
                "sends": 0,
            },
            "unobserved_inputs": unobserved,
            "top_uncertainty_drivers": top_sens[:8],
            "cheapest_measurements": measures,
        },
    }


GENERATED_PATHS = {
    "scenarios/content-desk/outreach/planning/model.json",
    "scenarios/content-desk/outreach/proof/money-sprint-plan/index.html",
}


def _ref_exists(ref: str, *, allow_generated_missing: bool = False) -> bool:
    if allow_generated_missing and ref in GENERATED_PATHS:
        return True
    if ref.startswith("~"):
        return True
    return (REPO_ROOT / ref).exists()


def validate(conn=None, *, allow_generated_missing: bool = False) -> list[str]:
    errors: list[str] = []
    try:
        opportunities = load_opportunities()
    except Exception as exc:
        return [f"opportunities unreadable: {exc}"]
    if opportunities.get("schema") != "vrooli.outreach.opportunities/v1":
        errors.append("opportunities: wrong schema")
    ids = set()
    campaigns = store.load_campaigns_dir(store.OUTREACH)
    for opp in opportunities.get("opportunities") or []:
        oid = opp.get("id")
        if not oid:
            errors.append("opportunity without id")
            continue
        if oid in ids:
            errors.append(f"duplicate opportunity id {oid}")
        ids.add(oid)
        for field in REQUIRED_OPP_FIELDS:
            if field not in opp or opp.get(field) in (None, "", []):
                errors.append(f"{oid}: missing {field}")
        if opp.get("evidence_grade") not in {"assumed", "inferred", "observed"}:
            errors.append(f"{oid}: invalid evidence_grade {opp.get('evidence_grade')!r}")
        if opp.get("model_kind") not in {None, "outbound_funnel", "unit_sales", "none"}:
            errors.append(f"{oid}: invalid model_kind")
        try:
            _scenario_index_range(opp.get("first_dollar_window_days"))
        except Exception as exc:
            errors.append(f"{oid}: first_dollar_window_days {exc}")
        if opp.get("model_kind") == "unit_sales":
            try:
                _scenario_index_range(opp.get("monthly_units"))
            except Exception as exc:
                errors.append(f"{oid}: monthly_units {exc}")
        elif opp.get("model_kind") != "none":
            f = opp.get("funnel") or {}
            for key in ("sends_per_month", "reply_rate", "meeting_rate_of_replies", "close_rate_of_meetings"):
                try:
                    _scenario_index_range(f.get(key))
                except Exception as exc:
                    errors.append(f"{oid}: funnel.{key} {exc}")
        for ref in opp.get("evidence_refs") or []:
            if not _ref_exists(ref, allow_generated_missing=allow_generated_missing):
                errors.append(f"{oid}: evidence ref missing: {ref}")
        for ref in opp.get("linked_proof") or []:
            if not _ref_exists(ref, allow_generated_missing=allow_generated_missing):
                errors.append(f"{oid}: linked proof missing: {ref}")
        cid = opp.get("linked_campaign")
        if cid and cid not in campaigns:
            errors.append(f"{oid}: linked campaign missing: {cid}")

    try:
        schedule = load_schedule()
    except Exception as exc:
        errors.append(f"schedule unreadable: {exc}")
        schedule = {}
    if schedule.get("schema") != "vrooli.outreach.marketing-schedule/v1":
        errors.append("schedule: wrong schema")
    window = schedule.get("window") or {}
    try:
        start = dt.date.fromisoformat(window.get("start"))
        end = dt.date.fromisoformat(window.get("end"))
        if end < start:
            errors.append("schedule: window end before start")
    except Exception:
        start = end = None
        errors.append("schedule: invalid window start/end")
    item_ids = set()
    for item in schedule.get("items") or []:
        iid = item.get("id")
        if not iid:
            errors.append("schedule item without id")
            continue
        if iid in item_ids:
            errors.append(f"duplicate schedule item {iid}")
        item_ids.add(iid)
        for field in ("date", "line", "title", "type", "status", "approval_gate", "owner", "evidence_target"):
            if not item.get(field):
                errors.append(f"schedule {iid}: missing {field}")
        if item.get("status") not in {"done", "planned", "blocked"}:
            errors.append(f"schedule {iid}: invalid status {item.get('status')!r}")
        if start and end:
            try:
                d = dt.date.fromisoformat(item.get("date"))
                if not (start <= d <= end):
                    errors.append(f"schedule {iid}: date outside window")
            except Exception:
                errors.append(f"schedule {iid}: invalid date {item.get('date')!r}")
        cid = item.get("linked_campaign")
        if cid and cid not in campaigns:
            errors.append(f"schedule {iid}: unknown campaign {cid}")
        for ref in item.get("linked_proof") or []:
            if not _ref_exists(ref, allow_generated_missing=allow_generated_missing):
                errors.append(f"schedule {iid}: linked proof missing: {ref}")

    try:
        posts = load_posts()
    except Exception as exc:
        errors.append(f"proposed posts unreadable: {exc}")
        posts = {}
    if posts.get("schema") != "vrooli.outreach.proposed-posts/v1":
        errors.append("proposed posts: wrong schema")
    post_ids = set()
    for post in posts.get("posts") or []:
        pid = post.get("id")
        if not pid:
            errors.append("post without id")
            continue
        if pid in post_ids:
            errors.append(f"duplicate post id {pid}")
        post_ids.add(pid)
        p = post.get("path")
        if not p or not (REPO_ROOT / p).exists():
            errors.append(f"post {pid}: missing file {p}")
        for field in ("title", "line", "channel", "status", "claims_status", "next_gate"):
            if not post.get(field):
                errors.append(f"post {pid}: missing {field}")
    for item in schedule.get("items") or []:
        for pid in item.get("linked_posts") or []:
            if pid not in post_ids:
                errors.append(f"schedule {item.get('id')}: unknown linked post {pid}")
    if not errors and conn is not None:
        try:
            compute_model(conn, opportunities=opportunities)
        except Exception as exc:
            errors.append(f"model computation failed: {exc}")
    return errors


def _esc(value) -> str:
    return html.escape("" if value is None else str(value))


def _money(value) -> str:
    if value in (None, ""):
        return "—"
    try:
        v = float(value)
    except Exception:
        return _esc(value)
    return f"${v:,.0f}" if v == int(v) else f"${v:,.2f}"


def _range(bits: dict) -> str:
    return f"{_money(bits.get('low'))} – {_money(bits.get('high'))} (base {_money(bits.get('base'))})"


def render_report(conn, *, model: dict | None = None, out_dir: Path | None = None) -> dict:
    out_dir = Path(out_dir) if out_dir else REPORT_DIR
    out_dir.mkdir(parents=True, exist_ok=True)
    model = model or compute_model(conn)
    schedule = load_schedule()
    posts = load_posts()
    summary = model["summary"]
    opp_rows = []
    for r in model["opportunities"]:
        scen = r["model"]["scenarios"]
        cs = r["campaign_state"]
        cs_text = "—"
        if cs:
            cs_text = f"{cs.get('status')} · {cs.get('qualified', 0)}/{cs.get('leads', 0)} qualified" if cs.get("present") else "campaign missing"
        proof_links = "<br>".join(
            f"<a href='{_esc(Path(p).relative_to(store.OUTREACH / 'proof') if Path(p).is_relative_to(store.OUTREACH / 'proof') else p)}'>{_esc(Path(p).name)}</a>"
            for p in r["linked_proof"]
        ) or "—"
        opp_rows.append(
            "<tr>"
            f"<td><strong>{_esc(r['title'])}</strong><br><code>{_esc(r['id'])}</code><br><span class='meta'>{_esc(r['article_play'])}</span></td>"
            f"<td>{_esc(r['portfolio_line'])}<br><code>{_esc(r['status'])}</code><br>{_esc(cs_text)}</td>"
            f"<td>{_money(r['price_usd'])}<br><span class='meta'>{_esc(r['price_state'] or r['channel'])}</span></td>"
            f"<td>{_money(scen['low']['net_usd'])} / {_money(scen['base']['net_usd'])} / {_money(scen['high']['net_usd'])}</td>"
            f"<td>{_esc(r['first_dollar_window_days']['low'])}–{_esc(r['first_dollar_window_days']['high'])} d<br><span class='meta'>{_esc(r['first_dollar_window_days']['day7_status'])}</span></td>"
            f"<td><span class='grade {_esc(r['evidence_grade'])}'>{_esc(r['evidence_grade'])}</span><br><span class='meta'>{_esc(r['evidence_basis'])}</span></td>"
            f"<td>{_esc(r['next_gate'])}<br><span class='meta'>{_esc(r['cheapest_measurement'])}</span></td>"
            f"<td>{proof_links}</td>"
            "</tr>"
        )
    sens_rows = "".join(
        f"<tr><td><code>{_esc(s['opportunity'])}</code></td><td>{_esc(s['input'])}</td>"
        f"<td>{_money(s['low_net_usd'])}</td><td>{_money(s['high_net_usd'])}</td><td>{_money(s['spread_usd'])}</td></tr>"
        for s in summary["top_uncertainty_drivers"]
    )
    schedule_rows = "".join(
        f"<tr><td>{_esc(i.get('date'))}<br><span class='meta'>{_esc(i.get('day') or '')}</span></td>"
        f"<td><span class='st {_esc(i.get('status'))}'>{_esc(i.get('status'))}</span></td>"
        f"<td>{_esc(i.get('line'))}</td><td><strong>{_esc(i.get('title'))}</strong><br><span class='meta'>{_esc(i.get('notes') or '')}</span></td>"
        f"<td>{_esc(i.get('type'))}<br><span class='meta'>gate: {_esc(i.get('approval_gate'))}</span></td>"
        f"<td>{_esc(i.get('evidence_target'))}</td></tr>"
        for i in schedule.get("items") or []
    )
    post_rows = "".join(
        f"<tr><td><strong>{_esc(p.get('title'))}</strong><br><code>{_esc(p.get('id'))}</code></td>"
        f"<td>{_esc(p.get('line'))} / {_esc(p.get('channel'))}</td>"
        f"<td><code>{_esc(p.get('status'))}</code><br><span class='meta'>{_esc(p.get('claims_status'))}</span></td>"
        f"<td>{_esc(p.get('next_gate'))}</td>"
        f"<td><a href='{_esc(Path(p.get('path')).relative_to(store.OUTREACH / 'proof') if Path(p.get('path')).is_relative_to(store.OUTREACH / 'proof') else p.get('path'))}'>{_esc(Path(p.get('path')).name)}</a></td></tr>"
        for p in posts.get("posts") or []
    )
    reality = summary["current_reality"]
    now = model["generated_at"]
    page = f"""<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Money-sprint model and marketing schedule — prepared, not sent</title>
<style>
:root{{--ink:#17231f;--muted:#5b6a63;--line:#d8e1dc;--soft:#f5f8f6;--accent:#17664d;--warn:#8a5a00;--bad:#8a2b2b;--good:#17664d}}
*{{box-sizing:border-box}}body{{margin:0;background:#fff;color:var(--ink);font:15px/1.55 system-ui,-apple-system,Segoe UI,sans-serif}}
main{{max-width:1180px;margin:0 auto;padding:30px 20px 64px}}
.kicker{{font:600 11px/1.4 system-ui;letter-spacing:.12em;text-transform:uppercase;color:var(--accent)}}
h1{{font-size:1.7rem;line-height:1.15;margin:.2em 0}}h2{{font-size:1.08rem;margin:1.9em 0 .45em;border-bottom:1px solid var(--line);padding-bottom:.25em}}
.meta{{color:var(--muted);font-size:12px}} .note{{background:var(--soft);border-left:3px solid var(--accent);padding:10px 14px;margin:12px 0}}
.stats{{display:grid;grid-template-columns:repeat(auto-fit,minmax(150px,1fr));gap:9px;margin:14px 0}}
.stat{{border:1px solid var(--line);border-radius:9px;padding:9px 11px;background:var(--soft)}}.stat b{{display:block;font-size:1.3rem;line-height:1.15}}.stat span{{font-size:11px;color:var(--muted)}}
.scroll{{overflow-x:auto;border:1px solid var(--line);border-radius:9px}}
table{{border-collapse:collapse;width:100%;font-size:12.5px}}th,td{{text-align:left;vertical-align:top;padding:7px 8px;border-bottom:1px solid var(--line)}}
th{{background:var(--soft);font-size:10.5px;text-transform:uppercase;letter-spacing:.04em;color:var(--muted)}}
code{{font-size:.9em;background:var(--soft);padding:1px 4px;border-radius:3px}}
.grade{{font-size:11px;padding:1px 6px;border-radius:999px;border:1px solid var(--line)}}.grade.assumed{{color:var(--warn);border-color:var(--warn)}}.grade.inferred{{color:var(--warn)}}.grade.observed{{color:var(--good);border-color:var(--good)}}
.st{{font-size:11px;padding:1px 6px;border-radius:999px;border:1px solid var(--line)}}.st.done{{color:var(--good);border-color:var(--good)}}.st.planned{{color:var(--accent)}}.st.blocked{{color:var(--bad);border-color:var(--bad)}}
ul{{margin:.4em 0}}a{{color:var(--accent)}}footer{{margin-top:32px;border-top:1px solid var(--line);padding-top:12px;color:var(--muted);font-size:12px}}
</style></head><body><main>
<p class="kicker">Content Desk · outreach planning proof · prepared, not sent</p>
<h1>Money-sprint model and marketing schedule</h1>
<p class="meta">Generated {_esc(now)} · horizon {_esc(model['horizon_days'])} days · currency {_esc(model['currency'])} · all external effects disabled</p>
<div class="note"><strong>Boundary.</strong> No message, publication, payment or send is authorized by this report. Outputs are conditional scenario ranges from labelled assumptions, not forecasts or promises. Every conversion/capacity input is <span class="grade assumed">assumed</span> unless marked observed; current approved sends: <strong>0</strong>.</div>

<div class="stats">
  <div class="stat"><b>{reality['campaigns']}</b><span>campaigns</span></div>
  <div class="stat"><b>{reality['leads']}</b><span>real leads</span></div>
  <div class="stat"><b>{reality['qualified']}</b><span>qualified leads</span></div>
  <div class="stat"><b>{reality['prepared_packets']}</b><span>prepared packets</span></div>
  <div class="stat"><b>{reality['approved']}</b><span>approved</span></div>
  <div class="stat"><b>{reality['delivered']}</b><span>delivered</span></div>
  <div class="stat"><b>0</b><span>sends</span></div>
  <div class="stat"><b>{summary['observed_evidence_opportunities']}</b><span>opportunities with observed evidence</span></div>
</div>

<h2>What the model says (and does not)</h2>
<p><strong>Modeled 30-day net range (sum of separate alternatives, conditional):</strong> {_range(summary['modeled_30d_net_usd'])}. <strong>Modeled repeatable monthly net range:</strong> {_range(summary['modeled_monthly_repeatable_net_usd'])}. <strong>Modeled 7-day cash:</strong> {_money(summary['modeled_cash_by_day7_usd'])}. {_esc(summary['day7_note'])}</p>
<p class="meta">{_esc(summary['portfolio_note'])}</p>
<p class="meta">{_esc(model.get('model_note'))}</p>
<p class="meta"><strong>Assumed/observed split:</strong> {summary['assumed_evidence_opportunities']} assumed/inferred opportunities, {summary['observed_evidence_opportunities']} observed. This gap is the main uncertainty to close with real sends, replies, meetings and receipts.</p>

<h2>Opportunity model</h2>
<div class="scroll"><table><thead><tr><th>Opportunity</th><th>Line / status / live campaign</th><th>Price / channel</th><th>30d net low / base / high</th><th>First-dollar window</th><th>Evidence</th><th>Next gate / cheapest measurement</th><th>Proof</th></tr></thead><tbody>
{''.join(opp_rows)}
</tbody></table></div>

<h2>Where the uncertainty is largest (one-way sensitivity)</h2>
<div class="scroll"><table><thead><tr><th>Opportunity</th><th>Input</th><th>Net at low</th><th>Net at high</th><th>Spread</th></tr></thead><tbody>
{sens_rows}
</tbody></table></div>
<p class="meta">Sensitivity holds the other inputs at base and varies one range at a time. It ranks which measurement would reduce uncertainty most; it is not a probability model.</p>

<h2>Cheapest measurements that reduce uncertainty</h2>
<ul>{''.join(f"<li>{_esc(m)}</li>" for m in summary['cheapest_measurements'])}</ul>

<h2>Marketing schedule ({_esc((schedule.get('window') or {}).get('start'))} → {_esc((schedule.get('window') or {}).get('end'))})</h2>
<p class="meta"><strong>Send policy:</strong> {_esc(schedule.get('send_policy'))}</p>
<div class="scroll"><table><thead><tr><th>Date</th><th>Status</th><th>Line</th><th>Work item</th><th>Type / gate</th><th>Evidence target</th></tr></thead><tbody>
{schedule_rows}
</tbody></table></div>

<h2>Proposed posts and articles (drafted for review, not published)</h2>
<div class="scroll"><table><thead><tr><th>Post</th><th>Line / channel</th><th>Status / claims</th><th>Next gate</th><th>File</th></tr></thead><tbody>
{post_rows}
</tbody></table></div>

<footer>Prepared report · no sends, approvals, publications, payments or external scripts · assumptions stay labelled · live approval remains Vrooli Mail / Notification Hub + operator send grant.</footer>
</main></body></html>
"""
    (out_dir / "index.html").write_text(page)
    return {"out_dir": str(out_dir), "generated_at": now, "opportunities": len(model["opportunities"])}


def build(conn, *, out_dir: Path | None = None) -> dict:
    errors = validate(conn, allow_generated_missing=True)
    if errors:
        raise ValueError("plan validation failed: " + "; ".join(errors[:8]))
    model = compute_model(conn)
    PLAN_DIR.mkdir(parents=True, exist_ok=True)
    MODEL_PATH.write_text(json.dumps(model, indent=2, ensure_ascii=False) + "\n")
    report = render_report(conn, model=model, out_dir=out_dir)
    return {
        "schema": "vrooli.outreach.plan-build/v1",
        "generated_at": model["generated_at"],
        "opportunities": len(model["opportunities"]),
        "model_path": str(MODEL_PATH),
        "report": report,
        "external_effects": "disabled",
        "summary": model["summary"],
    }
