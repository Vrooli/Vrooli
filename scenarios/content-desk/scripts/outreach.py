#!/usr/bin/env python3
"""Read, validate and operate the Content Desk outreach packs and store.

Durable outreach control-plane state lives in this scenario:
  outreach/campaigns/*.json        reviewable campaign + lead registry
  outreach/sequences/**/*.json     complete branching sequences
  outreach/rules/register.json     dated rule register (fail-closed)
  outreach/prepared/               prepared approval packets (never submitted)
  outreach/responses/              staged reply drafts (never sent)
  outreach/proof/                  sample/proof assets referenced by packets
  outreach/outreach.db             SQLite operational state (phases, replies,
                                   suppressions, approvals, deliveries, audit)
  outreach/suppressions.json       portable export of the suppression list

Hard boundary: this CLI never contacts anyone and holds no send credential.
Vrooli Mail / Notification Hub owns exact-revision approval and the send grant.
"""
from __future__ import annotations

import argparse
import datetime as dt
import json
import re
import sqlite3
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
if str(HERE) not in sys.path:
    sys.path.insert(0, str(HERE))

import outreach_approval as approval_mod  # noqa: E402
import outreach_copy_review as copy_review_mod  # noqa: E402
import outreach_dashboard as dashboard_mod  # noqa: E402
import outreach_ops as ops_mod  # noqa: E402
import outreach_directory as directory_mod  # noqa: E402
import outreach_discover as discover_mod  # noqa: E402
import outreach_packet as packet_mod  # noqa: E402
import outreach_planning as planning_mod  # noqa: E402
import outreach_reply as reply_mod  # noqa: E402
import outreach_rehearsal as rehearsal_mod  # noqa: E402
import outreach_reply_packet as reply_packet_mod  # noqa: E402
import outreach_review_mining as review_mining_mod  # noqa: E402
import outreach_rules as rules_mod  # noqa: E402
import outreach_store as store  # noqa: E402

SCENARIO = HERE.parent
DATA = SCENARIO / "outreach"
PRIVATE_SCRYR = Path.home() / "private" / "scryr" / "prospects" / "outreach-pack-20261215.json"

CAMPAIGN_STATUS = {
    "prepared_not_approved",
    "prepared_awaiting_offer_release",
    "prepared_held",
}
REQUIRED_BRANCH_CLASSES = {
    "positive", "curious", "send_info", "price", "not_now_dated",
    "not_now_indefinite", "no", "wrong_person", "referral", "already_have",
    "busy", "no_mail", "call_requested", "opt_out", "who_are_you",
    "how_got_email", "after_call", "proposal_sent", "stall", "won", "lost",
    "reengage",
}
TOKEN = re.compile(r"\{\{([a-z_]+)\}\}")


def load_campaigns():
    return {p.stem: json.loads(p.read_text()) for p in sorted((DATA / "campaigns").glob("*.json"))}


def load_sequences():
    out = {}
    for p in sorted((DATA / "sequences").rglob("*.json")):
        if p.name in {"universal-branches.json", "sequence-index.json"}:
            continue
        out[p.stem] = json.loads(p.read_text())
    return out


def load_suppressions():
    return json.loads((DATA / "suppressions.json").read_text())


def _db_conn():
    path = store.DB_PATH
    if not path.exists():
        return None
    conn = store.connect(path)
    store.ensure_db(conn)
    return conn


def summary(as_json: bool) -> int:
    campaigns = load_campaigns()
    sequences = load_sequences()
    packets = sorted((DATA / "prepared").glob("*/*/packet.md")) if (DATA / "prepared").exists() else []
    rows = []
    for cid, c in campaigns.items():
        rows.append({
            "campaign": cid,
            "line": c.get("line"),
            "project": c.get("project"),
            "status": c.get("status"),
            "leads": len(c.get("leads", [])),
            "sequences": len(c.get("sequence_ids", [])),
            "approved": c.get("approval", {}).get("approved_count", 0),
            "submitted_to_mail": c.get("approval", {}).get("submitted_to_mail_count", 0),
            "ext_effects": "disabled",
        })
    out = {
        "schema": "vrooli.outreach.summary/v1",
        "generated_at": dt.datetime.now(dt.timezone.utc).isoformat(),
        "campaigns": rows,
        "sequence_files": len(sequences),
        "prepared_packets": len(packets),
        "suppressions": len(load_suppressions().get("entries", [])),
        "external_effects": "disabled",
        "send_credential": "none",
    }
    conn = _db_conn()
    if conn:
        out["store"] = store.db_status(conn)
        conn.close()
    else:
        out["store"] = {"initialized": False, "note": "run outreach.py db init && db sync"}
    if as_json:
        print(json.dumps(out, indent=2))
    else:
        for r in rows:
            print(f"{r['campaign']}: {r['leads']} leads, status={r['status']}, approved={r['approved']}, submitted={r['submitted_to_mail']}")
        print(f"sequence files: {out['sequence_files']}; prepared packets: {out['prepared_packets']}; suppressions: {out['suppressions']}")
        if out["store"].get("initialized") is False:
            print("store: not initialized")
        else:
            st = out["store"]
            print(f"store: schema={st.get('schema')}, events={st.get('events')}, response_drafts={st.get('response_drafts')}, suppressions={st.get('suppressions')}")
    return 0


def validate() -> list[str]:
    errors: list[str] = []
    campaigns = load_campaigns()
    sequences = load_sequences()
    if not campaigns:
        errors.append("no campaigns found")
    allowed_origins = set()
    try:
        register = rules_mod.load_register()
        allowed_origins = set(register.get("allowed_origins") or [])
        for field in ("schema", "updated", "jurisdictions", "channels", "rules"):
            if not register.get(field):
                errors.append(f"rule register: missing {field}")
        if register.get("schema") != "vrooli.outreach.rule-register/v1":
            errors.append("rule register: wrong schema")
    except Exception as exc:
        errors.append(f"rule register unreadable: {exc}")
    try:
        src_reg = json.loads((DATA / "sources" / "registry.json").read_text())
        if src_reg.get("schema") != "vrooli.outreach.source-register/v1":
            errors.append("source register: wrong schema")
        if "blocked_sources" not in (src_reg.get("families") or {}):
            errors.append("source register: missing blocked_sources family")
    except Exception as exc:
        errors.append(f"source register unreadable: {exc}")

    for cid, c in campaigns.items():
        for field in ("schema", "id", "line", "project", "title", "offer", "audience", "status", "approval", "sequence_ids", "leads", "source_log", "evidence_refs"):
            if field not in c:
                errors.append(f"{cid}: missing field {field}")
        if c.get("id") != cid:
            errors.append(f"{cid}: id mismatch {c.get('id')}")
        if c.get("status") not in CAMPAIGN_STATUS:
            errors.append(f"{cid}: unexpected status {c.get('status')}")
        if c.get("approval", {}).get("approved_count", 0) != 0:
            errors.append(f"{cid}: prepared pack claims approved_count != 0")
        if c.get("approval", {}).get("submitted_to_mail_count", 0) != 0:
            errors.append(f"{cid}: prepared pack claims submitted_to_mail_count != 0")
        lead_ids = []
        for lead in c.get("leads", []):
            lid = lead.get("lead_id")
            if not lid:
                errors.append(f"{cid}: lead without lead_id")
                continue
            if lid in lead_ids:
                errors.append(f"{cid}: duplicate lead_id {lid}")
            lead_ids.append(lid)
            if not lead.get("source_date"):
                errors.append(f"{cid}/{lid}: missing source_date")
            if "strategy" not in lead:
                errors.append(f"{cid}/{lid}: missing strategy")
            if lead.get("origin") not in allowed_origins:
                errors.append(f"{cid}/{lid}: origin {lead.get('origin')!r} not in allowed origins {sorted(allowed_origins)}")
            if lead.get("status", "").startswith("approved") or lead.get("status") == "sent":
                errors.append(f"{cid}/{lid}: unexpected terminal status {lead.get('status')}")
        for seq_id in c.get("sequence_ids", []):
            if seq_id not in sequences:
                alias = seq_id.removeprefix("scryr-")
                if alias not in sequences:
                    errors.append(f"{cid}: sequence not found: {seq_id}")
    for sid, seq in sequences.items():
        if "nodes" not in seq or not seq["nodes"]:
            errors.append(f"{sid}: no nodes")
            continue
        ids = [n.get("id") for n in seq["nodes"]]
        if len(ids) != len(set(ids)):
            errors.append(f"{sid}: duplicate node ids")
        if "reply_branches" not in seq:
            classes = {n.get("trigger_class") for n in seq["nodes"] if n.get("trigger_class")}
            missing = REQUIRED_BRANCH_CLASSES - classes
            if missing:
                errors.append(f"{sid}: missing branch classes {sorted(missing)}")
            for n in seq["nodes"]:
                if n.get("kind") == "outbound":
                    if not n.get("body"):
                        errors.append(f"{sid}/{n.get('id')}: empty body")
                    if "send_guard" not in n:
                        errors.append(f"{sid}/{n.get('id')}: missing send_guard")
    for packet in sorted((DATA / "prepared").glob("*/*/packet.md")):
        cid, lid = packet.parts[-3], packet.parts[-2]
        c = campaigns.get(cid)
        if not c:
            errors.append(f"packet {cid}/{lid}: unknown campaign")
            continue
        if lid not in {l.get("lead_id") for l in c.get("leads", [])}:
            errors.append(f"packet {cid}/{lid}: unknown lead")
        for name in ("draft.request.template.json", "review.request.template.json"):
            req = packet.parent / name
            if not req.exists():
                errors.append(f"packet {cid}/{lid}: missing {name}")
                continue
            try:
                data = json.loads(req.read_text())
            except json.JSONDecodeError as exc:
                errors.append(f"packet {cid}/{lid}/{name}: invalid json: {exc}")
                continue
            if name.startswith("draft"):
                if data.get("content", {}).get("to", [None])[0] in (None, ""):
                    errors.append(f"packet {cid}/{lid}/{name}: missing recipient placeholder")
            if name.startswith("review"):
                if data.get("verificationStatus") == "verified" or data.get("approval") == "approved":
                    errors.append(f"packet {cid}/{lid}/{name}: must not contain verified/approval state")
    sup = load_suppressions()
    if sup.get("schema") != "vrooli.outreach.suppressions/v1":
        errors.append("suppressions: wrong schema")
    try:
        errors.extend(planning_mod.validate())
    except Exception as exc:
        errors.append(f"planning validation failed: {exc}")
    return errors


def privacy_scan() -> tuple[int, list[str]]:
    """SCRYR repo rows must carry lead IDs only; private names/urls/emails stay out."""
    errors: list[str] = []
    if not PRIVATE_SCRYR.exists():
        return 0, ["private store unavailable; cannot complete privacy comparison"]
    private = json.loads(PRIVATE_SCRYR.read_text())
    repo_text = ""
    paths: list[Path] = [
        DATA / "campaigns" / "scryr-fence-south-jersey.json",
        *sorted((DATA / "prepared" / "scryr-fence-south-jersey").glob("*/*")),
    ]
    if (DATA / "proof").exists():
        paths.extend(sorted((DATA / "proof").rglob("*")))
    if (DATA / "responses").exists():
        paths.extend(sorted((DATA / "responses" / "scryr-fence-south-jersey").rglob("*")))
    for path in paths:
        if path.is_file() and path.suffix in (".json", ".md", ".html", ".txt", ".csv"):
            repo_text += "\n" + path.read_text(errors="ignore")
    # Scan operational DB text for SCRYR identity leakage if the store exists.
    if store.DB_PATH.exists():
        try:
            conn = store.connect(store.DB_PATH)
            rows = conn.execute(
                "SELECT lead_id, organization, public_contact, display_label, notes FROM leads WHERE campaign_id=?",
                ("scryr-fence-south-jersey",),
            ).fetchall()
            for row in rows:
                if row["organization"] or row["public_contact"]:
                    errors.append(f"SCRYR lead {row['lead_id']} stores organization/public contact in repo DB")
                repo_text += "\n" + " ".join(str(row[k] or "") for k in ("lead_id", "display_label", "notes"))
            for row in conn.execute(
                "SELECT lead_id, body, missing_tokens_json FROM response_drafts WHERE campaign_id=?",
                ("scryr-fence-south-jersey",),
            ).fetchall():
                repo_text += "\n" + str(row["body"] or "") + " " + str(row["missing_tokens_json"] or "")
            for row in conn.execute(
                "SELECT payload_json FROM events WHERE campaign_id=?",
                ("scryr-fence-south-jersey",),
            ).fetchall():
                repo_text += "\n" + str(row["payload_json"] or "")
            for row in conn.execute(
                "SELECT value FROM suppressions WHERE kind IN ('email','domain')"
            ).fetchall():
                repo_text += "\n" + str(row["value"] or "")
            conn.close()
        except sqlite3.Error as exc:
            errors.append(f"could not scan outreach.db: {exc}")

    needles = []
    for lead in private.get("leads", []):
        for key in ("business_name", "website", "public_email", "public_phone", "contact_route"):
            val = lead.get(key)
            if not val or val in (
                "contact form", "contact route needs re-check", "see website contact section",
                "public business contact form", "contact page", "public site",
            ):
                continue
            needles.append((lead.get("lead_id"), key, val))
    hits = 0
    for lid, key, val in needles:
        if val.lower() in repo_text.lower():
            errors.append(f"{lid}: {key} appears in repo outreach data")
            hits += 1
    for m in re.finditer(r"\(\d{3}\)\s?\d{3}-\d{4}", repo_text):
        # Phone-like text in SCRYR repo data is forbidden; check whether it matches a private number.
        if any(m.group(0) == (lead.get("public_phone") or "") for lead in private.get("leads", [])):
            errors.append(f"phone-like pattern in SCRYR repo data: {m.group(0)}")
            hits += 1
    return hits, errors


# ---------------------------------------------------------------------------
# CLI helpers
# ---------------------------------------------------------------------------

def _read_text(args) -> str:
    if getattr(args, "text", None) is not None:
        return args.text
    if getattr(args, "file", None):
        return Path(args.file).read_text()
    if not sys.stdin.isatty():
        return sys.stdin.read()
    return ""


def _print_rules(result: dict) -> None:
    print(f"rules check {result['campaign']}/{result['lead_id']} channel={result['channel']} jurisdiction={result['jurisdiction']} stage={result['stage']}: {result['status']}")
    for c in result["checks"]:
        print(f"  [{c['status']}] {c['id']}: {c['detail']}")
    if result["blocks"]:
        print("  blocks: " + ", ".join(result["blocks"]))
    if result["pending"]:
        print("  pending: " + ", ".join(result["pending"]))


def _print_reply(result: dict) -> None:
    cls = result["classification"]
    print(f"campaign={result['campaign']} lead={result['lead_id']} dry_run={result['dry_run']}")
    print(f"class={cls['class']} confidence={cls['confidence']} reason={cls['reason']} ambiguous={cls.get('ambiguous')}")
    if result.get("route") == "branch":
        print(f"branch={result.get('branch_node_id')} source={result.get('branch_source')} next={result.get('branch_state')} phase_after={result.get('phase_after')}")
        if result.get("missing_tokens"):
            print("missing_tokens=" + ", ".join(result["missing_tokens"]))
        if result.get("response_file"):
            print(f"response_file={result['response_file']}")
        print("--- draft response (NOT APPROVED) ---")
        print(result.get("body", ""))
    else:
        print(f"route={result.get('route')} note={result.get('note')}")


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = ap.add_subparsers(dest="cmd", required=True)

    p_sum = sub.add_parser("summary")
    p_sum.add_argument("--json", action="store_true")

    sub.add_parser("validate")
    sub.add_parser("privacy-scan")

    pk = sub.add_parser("packet")
    pk.add_argument("--campaign", required=True)
    pk.add_argument("--lead", required=True)

    db = sub.add_parser("db")
    db_sub = db.add_subparsers(dest="db_cmd", required=True)
    db_sub.add_parser("init")
    db_sub.add_parser("sync")
    p_st = db_sub.add_parser("status")
    p_st.add_argument("--json", action="store_true")

    sup = sub.add_parser("suppress")
    sup_sub = sup.add_subparsers(dest="sup_cmd", required=True)
    sa = sup_sub.add_parser("add")
    g = sa.add_mutually_exclusive_group(required=True)
    g.add_argument("--email")
    g.add_argument("--domain")
    g.add_argument("--lead-id")
    g.add_argument("--campaign")
    sa.add_argument("--reason", required=True)
    sa.add_argument("--source", default="operator_or_reply")
    sa.add_argument("--json", action="store_true")
    sl = sup_sub.add_parser("list")
    sl.add_argument("--json", action="store_true")
    sc = sup_sub.add_parser("check")
    sc.add_argument("--email")
    sc.add_argument("--domain")
    sc.add_argument("--lead-id")
    sc.add_argument("--campaign")
    sc.add_argument("--json", action="store_true")

    rules = sub.add_parser("rules")
    rules_sub = rules.add_subparsers(dest="rules_cmd", required=True)
    rl = rules_sub.add_parser("list")
    rl.add_argument("--json", action="store_true")
    rc = rules_sub.add_parser("check")
    rc.add_argument("--campaign", required=True)
    rc.add_argument("--lead", required=True)
    rc.add_argument("--channel", default="email")
    rc.add_argument("--jurisdiction", default="US")
    rc.add_argument("--stage", default="prepare", choices=["prepare", "send"])
    rc.add_argument("--json", action="store_true")

    rep = sub.add_parser("reply")
    rep_sub = rep.add_subparsers(dest="rep_cmd", required=True)
    rcls = rep_sub.add_parser("classify")
    rcls.add_argument("--text")
    rcls.add_argument("--file")
    rcls.add_argument("--phase")
    rcls.add_argument("--json", action="store_true")
    rpk = rep_sub.add_parser("packet-generate")
    rpk.add_argument("--campaign", required=True)
    rpk.add_argument("--lead", required=True)
    rpk.add_argument("--draft-id", type=int)
    rpk.add_argument("--force", action="store_true")
    rpk.add_argument("--dry-run", action="store_true")
    rpk.add_argument("--out-root")
    rpk.add_argument("--json", action="store_true")

    rroute = rep_sub.add_parser("route")
    rroute.add_argument("--campaign", required=True)
    rroute.add_argument("--lead", required=True)
    rroute.add_argument("--text")
    rroute.add_argument("--file")
    rroute.add_argument("--override-class", choices=list(reply_mod.CLASSES))
    rroute.add_argument("--dry-run", action="store_true")
    rroute.add_argument("--no-file", action="store_true")
    rroute.add_argument("--json", action="store_true")

    st = sub.add_parser("state")
    st_sub = st.add_subparsers(dest="state_cmd", required=True)
    ss = st_sub.add_parser("show")
    ss.add_argument("--campaign", required=True)
    ss.add_argument("--lead", required=True)
    ss.add_argument("--json", action="store_true")

    ev = sub.add_parser("events")
    ev_sub = ev.add_subparsers(dest="ev_cmd", required=True)
    el = ev_sub.add_parser("list")
    el.add_argument("--campaign")
    el.add_argument("--lead")
    el.add_argument("--limit", type=int, default=50)
    el.add_argument("--json", action="store_true")

    oc = sub.add_parser("outcome")
    oc_sub = oc.add_subparsers(dest="oc_cmd", required=True)
    oa = oc_sub.add_parser("add")
    oa.add_argument("--campaign", required=True)
    oa.add_argument("--lead")
    oa.add_argument("--kind", required=True, choices=["meeting", "proposal", "win", "operator_minutes", "agent_minutes", "note"])
    oa.add_argument("--value", type=float)
    oa.add_argument("--evidence", required=True)
    oa.add_argument("--json", action="store_true")

    met = sub.add_parser("metrics")
    met.add_argument("--json", action="store_true")

    setup = sub.add_parser("setup")
    setup_sub = setup.add_subparsers(dest="setup_cmd", required=True)
    sst = setup_sub.add_parser("status")
    sst.add_argument("--json", action="store_true")

    rcpt = sub.add_parser("receipt")
    rcpt_sub = rcpt.add_subparsers(dest="rcpt_cmd", required=True)
    ra = rcpt_sub.add_parser("apply")
    ra.add_argument("--file", required=True)
    ra.add_argument("--json", action="store_true")

    dsc = sub.add_parser("discover")
    dsc.add_argument("--campaign", required=True)
    dsc.add_argument("--query", action="append", default=[])
    dsc.add_argument("--exclude-host", action="append", default=[])
    dsc.add_argument("--max-per-query", type=int, default=6)
    dsc.add_argument("--min-score", type=int, default=60)
    dsc.add_argument("--apply", action="store_true")
    dsc.add_argument("--out-root")
    dsc.add_argument("--json", action="store_true")

    dash = sub.add_parser("dashboard")
    dash_sub = dash.add_subparsers(dest="dash_cmd", required=True)
    dashb = dash_sub.add_parser("build")
    dashb.add_argument("--out", default=str(DATA / "dashboard"))
    dashb.add_argument("--json", action="store_true")

    rehearse = sub.add_parser("rehearsal")
    rh_sub = rehearse.add_subparsers(dest="rh_cmd", required=True)
    rh_run = rh_sub.add_parser("run")
    rh_run.add_argument("--campaign", default="aquila-launch-partners")
    rh_run.add_argument("--lead", default="AQ-001")
    rh_run.add_argument("--out")
    rh_run.add_argument("--json", action="store_true")

    docp = sub.add_parser("doctor")
    docp.add_argument("--json", action="store_true")
    docp.add_argument("--no-workspace", action="store_true")
    docp.add_argument("--no-backup-check", action="store_true")
    docp.add_argument("--strict-workspace", action="store_true")

    backp = sub.add_parser("backup")
    back_sub = backp.add_subparsers(dest="back_cmd", required=True)
    bc = back_sub.add_parser("create")
    bc.add_argument("--out")
    bc.add_argument("--json", action="store_true")
    bv = back_sub.add_parser("verify")
    bv.add_argument("--in", dest="in_path", required=True)
    bv.add_argument("--json", action="store_true")
    br = back_sub.add_parser("restore")
    br.add_argument("--in", dest="in_path", required=True)
    br.add_argument("--to", required=True)
    br.add_argument("--force", action="store_true")
    br.add_argument("--json", action="store_true")

    srcp = sub.add_parser("sources")
    src_sub = srcp.add_subparsers(dest="src_cmd", required=True)
    srcl = src_sub.add_parser("list")
    srcl.add_argument("--json", action="store_true")

    app = sub.add_parser("approval-preview")
    app.add_argument("--campaign", required=True)
    app.add_argument("--lead", required=True)
    app.add_argument("--out", required=True)
    app.add_argument("--json", action="store_true")

    expp = sub.add_parser("experiment")
    exp_sub = expp.add_subparsers(dest="exp_cmd", required=True)
    expc = exp_sub.add_parser("create")
    expc.add_argument("--id", required=True)
    expc.add_argument("--campaign", required=True)
    expc.add_argument("--name", required=True)
    expc.add_argument("--mode", required=True, choices=["observational_strategy", "randomized_sequence"])
    expc.add_argument("--arm", action="append", required=True, help="name:value[:weight] where value is strategy (observational) or sequence_id (randomized)")
    expc.add_argument("--json", action="store_true")
    expa = exp_sub.add_parser("assign")
    expa.add_argument("--experiment", required=True)
    expa.add_argument("--json", action="store_true")
    expr = exp_sub.add_parser("report")
    expr.add_argument("--experiment", required=True)
    expr.add_argument("--json", action="store_true")
    expl = exp_sub.add_parser("list")
    expl.add_argument("--json", action="store_true")

    leadp = sub.add_parser("lead")
    lead_sub = leadp.add_subparsers(dest="lead_cmd", required=True)
    lev = lead_sub.add_parser("evidence")
    lev_sub = lev.add_subparsers(dest="lev_cmd", required=True)
    leva = lev_sub.add_parser("add")
    leva.add_argument("--campaign", required=True)
    leva.add_argument("--lead", required=True)
    leva.add_argument("--gate", required=True)
    leva.add_argument("--status", required=True, choices=["pass", "fail", "unknown"])
    leva.add_argument("--evidence-ref", required=True)
    leva.add_argument("--evidence-date", required=True)
    leva.add_argument("--note")
    leva.add_argument("--json", action="store_true")
    levl = lev_sub.add_parser("list")
    levl.add_argument("--campaign", required=True)
    levl.add_argument("--lead", required=True)
    levl.add_argument("--json", action="store_true")
    lq = lead_sub.add_parser("qualification")
    lq_sub = lq.add_subparsers(dest="lq_cmd", required=True)
    lqs = lq_sub.add_parser("show")
    lqs.add_argument("--campaign", required=True)
    lqs.add_argument("--lead", required=True)
    lqs.add_argument("--json", action="store_true")
    lqsum = lq_sub.add_parser("summary")
    lqsum.add_argument("--campaign")
    lqsum.add_argument("--json", action="store_true")

    ccp = sub.add_parser("copy-check")
    ccp.add_argument("--campaign")
    ccp.add_argument("--json", action="store_true")
    ccp.add_argument("--strict", action="store_true")

    rmp = sub.add_parser("review-mining")
    rm_sub = rmp.add_subparsers(dest="rm_cmd", required=True)
    rmb = rm_sub.add_parser("build")
    rmb.add_argument("--project", required=True)
    rmb.add_argument("--json", action="store_true")

    dirp = sub.add_parser("directory")
    dir_sub = dirp.add_subparsers(dest="dir_cmd", required=True)
    dbuild = dir_sub.add_parser("build")
    dbuild.add_argument("--campaign", required=True)
    dbuild.add_argument("--out", required=True)
    dbuild.add_argument("--title", default="Developer Launch Channels — Verified Public Directory")
    dbuild.add_argument("--subtitle", default="A curated directory of public newsletters, launch directories and developer communities for sharing developer tools and workspaces.")
    dbuild.add_argument("--disclosure", default="Maintained by Vrooli, which also builds Aquila. No one paid for placement; inclusion is not an endorsement. Any future sponsored placement would be labelled and would never reorder organic entries. This is a prepared proof asset, not a published page.")
    dbuild.add_argument("--json", action="store_true")

    pg = sub.add_parser("packet-generate")
    pg.add_argument("--campaign", required=True)
    pg.add_argument("--lead", required=True)
    pg.add_argument("--force", action="store_true")
    pg.add_argument("--dry-run", action="store_true")
    pg.add_argument("--out-root")
    pg.add_argument("--json", action="store_true")

    planp = sub.add_parser("plan")
    plan_sub = planp.add_subparsers(dest="plan_cmd", required=True)
    pls = plan_sub.add_parser("show")
    pls.add_argument("--json", action="store_true")
    plb = plan_sub.add_parser("build")
    plb.add_argument("--out")
    plb.add_argument("--json", action="store_true")
    plv = plan_sub.add_parser("validate")

    args = ap.parse_args()

    if args.cmd == "summary":
        return summary(args.json)
    if args.cmd == "validate":
        errs = validate()
        pr_hits, pr_errs = privacy_scan()
        errs += pr_errs
        if errs:
            print("outreach pack validation FAILED")
            for e in errs:
                print(" -", e)
            return 1
        print("outreach pack validation OK")
        return 0
    if args.cmd == "privacy-scan":
        hits, errs = privacy_scan()
        if errs:
            print("SCRYR privacy scan FAILED")
            for e in errs:
                print(" -", e)
            return 1
        print("SCRYR privacy scan OK: repo campaign, prepared packets, proof, responses and store contain lead IDs only")
        return 0
    if args.cmd == "packet":
        path = DATA / "prepared" / args.campaign / args.lead / "packet.md"
        if not path.exists():
            print(f"no prepared packet at {path} (use packet-generate)", file=sys.stderr)
            return 1
        print(path.read_text())
        return 0

    # Commands below need the store.
    conn = store.connect()
    store.ensure_db(conn)

    if args.cmd == "plan":
        if args.plan_cmd == "validate":
            errs = planning_mod.validate(conn)
            if errs:
                print("plan validation FAILED")
                for e in errs:
                    print(" -", e)
                return 1
            print("plan validation OK")
            return 0
        if args.plan_cmd == "build":
            try:
                res = planning_mod.build(conn, out_dir=Path(args.out) if getattr(args, "out", None) else None)
            except Exception as exc:
                print(f"plan build failed: {exc}", file=sys.stderr)
                return 1
            if args.json:
                print(json.dumps(res, indent=2))
            else:
                s = res["summary"]
                print(f"plan built: opportunities={res['opportunities']} model={res['model_path']} report={res['report']['out_dir']}/index.html")
                print(f"modeled 30d net={s['modeled_30d_net_usd']} repeatable monthly={s['modeled_monthly_repeatable_net_usd']} day7_cash={s['modeled_cash_by_day7_usd']} sends=0")
            return 0
        if args.plan_cmd == "show":
            model = planning_mod.compute_model(conn)
            if args.json:
                print(json.dumps(model, indent=2))
            else:
                s = model["summary"]
                print(f"opportunities={s['opportunities']} observed={s['observed_evidence_opportunities']} assumed={s['assumed_evidence_opportunities']}")
                print(f"modeled 30d net={s['modeled_30d_net_usd']}")
                print(f"repeatable monthly net={s['modeled_monthly_repeatable_net_usd']}")
                print(f"day7 cash={s['modeled_cash_by_day7_usd']} ({s['day7_note']})")
                for r in model["opportunities"]:
                    scen = r["model"]["scenarios"]
                    cs = r["campaign_state"]
                    live = f" · {cs['qualified']}/{cs['leads']} qualified" if cs and cs.get("present") else ""
                    print(f"  {r['id']} [{r['portfolio_line']}] {r['status']}{live} — net low/base/high {scen['low']['net_usd']}/{scen['base']['net_usd']}/{scen['high']['net_usd']} ({r['evidence_grade']})")
            return 0

    if args.cmd == "db":
        if args.db_cmd == "init":
            store.init_db(conn)
            print(f"outreach store ready at {store.DB_PATH} (schema {store.SCHEMA_VERSION})")
            return 0
        if args.db_cmd == "sync":
            counts = store.sync_registry(conn, DATA)
            print(f"store synced: {counts}")
            return 0
        if args.db_cmd == "status":
            st = store.db_status(conn, DATA)
            if args.json:
                print(json.dumps(st, indent=2))
            else:
                print(f"store: {store.DB_PATH}")
                print(f"campaigns={st['campaigns']} leads={st['leads']} sequences={st['sequences']} suppressions={st['suppressions']} events={st['events']} response_drafts={st['response_drafts']}")
                print(f"conversation_phases={st['conversation_phases']}")
                print(f"approvals={st['approvals']} deliveries={st['deliveries']}")
                print(f"operator_setup={st['operator_setup']}")
            return 0

    if args.cmd == "suppress":
        if args.sup_cmd == "add":
            kind, value = ("email", args.email) if args.email else ("domain", args.domain) if args.domain else ("lead_id", args.lead_id) if args.lead_id else ("campaign", args.campaign)
            row = store.add_suppression(conn, kind, value, args.reason, args.source, export_path=DATA / "suppressions.json")
            if args.json:
                print(json.dumps(row, indent=2))
            else:
                print(f"suppressed {kind}={row['value']} (permanent)")
            return 0
        if args.sup_cmd == "list":
            rows = [dict(r) for r in conn.execute("SELECT * FROM suppressions ORDER BY kind, value").fetchall()]
            if args.json:
                print(json.dumps(rows, indent=2))
            else:
                for r in rows:
                    print(f"{r['kind']}={r['value']} reason={r['reason']} source={r['source']} at={r['created_at']}")
                if not rows:
                    print("no suppressions")
            return 0
        if args.sup_cmd == "check":
            hits = store.suppression_matches(conn, email=args.email, domain=args.domain, lead_id=args.lead_id, campaign_id=args.campaign)
            out = {"match": bool(hits), "hits": hits}
            if args.json:
                print(json.dumps(out, indent=2))
            else:
                print(("SUPPRESSED: " if hits else "not suppressed") + (", ".join(f"{h['kind']}={h['value']}" for h in hits) if hits else ""))
            return 0

    if args.cmd == "rules":
        if args.rules_cmd == "list":
            out = rules_mod.register_summary()
            if args.json:
                print(json.dumps(out, indent=2))
            else:
                print(f"rule register updated {out['updated']} review={out['review_status']}")
                print("jurisdictions:", out["jurisdictions"])
                print("channels:", out["channels"])
                for r in out["rules"]:
                    print(f"  {r['id']} {r['name']} [{r['status']}]")
            return 0
        if args.rules_cmd == "check":
            result = rules_mod.evaluate(conn, args.campaign, args.lead, channel=args.channel,
                                        jurisdiction=args.jurisdiction, stage=args.stage)
            if args.json:
                print(json.dumps(result, indent=2))
            else:
                _print_rules(result)
            return 1 if result["status"] == "blocked" else 0

    if args.cmd == "reply":
        if args.rep_cmd == "classify":
            result = reply_mod.classify(_read_text(args), phase=args.phase)
            if args.json:
                print(json.dumps(result, indent=2))
            else:
                print(f"{result['class']} (confidence={result['confidence']}, reason={result['reason']})")
            return 0
        if args.rep_cmd == "packet-generate":
            try:
                result = reply_packet_mod.generate_reply_packet(
                    conn, args.campaign, args.lead, draft_id=args.draft_id,
                    force=args.force, dry_run=args.dry_run,
                    out_root=Path(args.out_root) if args.out_root else None,
                )
            except (store.StateTransitionError, ValueError, FileExistsError) as exc:
                print(f"reply packet refused: {exc}", file=sys.stderr)
                return 1
            if args.json:
                print(json.dumps(result, indent=2))
            else:
                print(f"reply packet {args.campaign}/{args.lead} draft={result['response_draft_id']} class={result['reply_class']} rules={result['rules_status']} {result.get('packet_path','(dry run)')}")
                if result.get("missing_tokens"):
                    print("missing_tokens=" + ", ".join(result["missing_tokens"]))
            return 0
        if args.rep_cmd == "route":
            try:
                result = reply_mod.route_reply(
                    conn, args.campaign, args.lead, _read_text(args),
                    override_class=args.override_class,
                    dry_run=args.dry_run,
                    write_file=not args.no_file,
                    response_dir=DATA / "responses",
                    suppressions_export=DATA / "suppressions.json",
                )
            except store.StateTransitionError as exc:
                print(f"reply route refused: {exc}", file=sys.stderr)
                return 1
            if args.json:
                print(json.dumps(result, indent=2))
            else:
                _print_reply(result)
            return 0

    if args.cmd == "state":
        state = store.get_state(conn, args.campaign, args.lead)
        if not state:
            print("no state for lead", file=sys.stderr)
            return 1
        out = dict(state)
        if args.json:
            print(json.dumps(out, indent=2))
        else:
            print(f"{args.campaign}/{args.lead}: phase={state['phase']} branch_state={state['branch_state']} strategy={state['strategy']} sequence={state['sequence_id']} node={state['current_node_id']} last_reply_class={state['last_reply_class']}")
        return 0

    if args.cmd == "events":
        q = "SELECT * FROM events WHERE 1=1"
        params: list = []
        if args.campaign:
            q += " AND campaign_id=?"
            params.append(args.campaign)
        if args.lead:
            q += " AND lead_id=?"
            params.append(args.lead)
        q += " ORDER BY id DESC LIMIT ?"
        params.append(args.limit)
        rows = [dict(r) for r in conn.execute(q, params).fetchall()]
        if args.json:
            print(json.dumps(rows, indent=2))
        else:
            for r in rows:
                print(f"#{r['id']} {r['created_at']} {r['kind']} actor={r['actor']} campaign={r['campaign_id']} lead={r['lead_id']} payload={r['payload_json']}")
        return 0

    if args.cmd == "outcome":
        try:
            oid = store.add_outcome(conn, args.campaign, args.lead, args.kind, args.value, args.evidence)
        except Exception as exc:
            print(f"outcome refused: {exc}", file=sys.stderr)
            return 1
        print(f"outcome recorded id={oid}")
        return 0

    if args.cmd == "metrics":
        out = store.metrics(conn)
        if args.json:
            print(json.dumps(out, indent=2))
        else:
            for row in out["strategies"]:
                print(f"{row['campaign']} / {row['strategy']}: sends={row['sends']} replies={row['replies']} engaged={row['engaged_replies']} optouts={row['optouts']} stop_rule={row['stop_rule']}")
                print(f"  {row['stop_rule_note']}")
            if not out["strategies"]:
                print("no strategies in store; run db sync")
        return 0

    if args.cmd == "setup":
        status = store.operator_setup_status(store.load_operator_setup())
        if args.json:
            print(json.dumps(status, indent=2))
        else:
            print(f"operator setup ready={status['ready']} present={status['present']}")
            if status["missing"]:
                print("missing/placeholder: " + ", ".join(status["missing"]))
            print(f"private setup path: {store.PRIVATE_OPERATOR_SETUP}")
            print(f"example template: {store.OPERATOR_SETUP_EXAMPLE}")
        return 0

    if args.cmd == "dashboard":
        if args.dash_cmd == "build":
            try:
                res = dashboard_mod.build_dashboard(conn, Path(args.out))
            except Exception as exc:
                print(f"dashboard build failed: {exc}", file=sys.stderr)
                return 1
            if args.json:
                print(json.dumps(res, indent=2))
            else:
                print(f"dashboard built: {res['out_dir']} leads={res['leads']} qualified={res['qualified']} packets={res['packets']} experiments={res['experiments']} sends=0")
            return 0

    if args.cmd == "rehearsal":
        if args.rh_cmd == "run":
            try:
                result = rehearsal_mod.run_rehearsal(
                    campaign_id=args.campaign, lead_id=args.lead,
                    out_path=Path(args.out) if args.out else None,
                )
            except Exception as exc:
                print(f"rehearsal failed: {exc}", file=sys.stderr)
                return 1
            if args.json:
                print(json.dumps(result, indent=2))
            else:
                print(f"rehearsal OK: synthetic={result['synthetic']} stages={len(result['stages'])} checks={len(result['checks'])} refusals={len(result['refusals'])} final_phase={result['final']['phase']}")
                if args.out:
                    print(f"receipt: {args.out}")
            return 0

    if args.cmd == "doctor":
        try:
            res = ops_mod.doctor(
                conn,
                include_workspace=not args.no_workspace,
                include_backup=not args.no_backup_check,
            )
        except Exception as exc:
            print(f"doctor failed: {exc}", file=sys.stderr)
            return 1
        if args.json:
            print(json.dumps(res, indent=2))
        else:
            print(f"doctor: {res['status']} (errors={len(res['errors'])} warnings={len(res['warnings'])})")
            for c in res["checks"]:
                if c["status"] not in ("pass", "skipped", "info"):
                    print(f"  [{c['status']}] {c['check']}: {c['detail']}")
            if res["errors"]:
                for e in res["errors"]:
                    print(f"  ERROR: {e}")
            if res["warnings"]:
                for w in res["warnings"]:
                    print(f"  WARN: {w}")
        if res["errors"]:
            return 1
        if args.strict_workspace and any(": " in w and "operator_setup" not in w for w in res["warnings"]):
            return 1
        return 0

    if args.cmd == "backup":
        if args.back_cmd == "create":
            try:
                res = ops_mod.create_backup(conn, Path(args.out) if args.out else None)
            except Exception as exc:
                print(f"backup create failed: {exc}", file=sys.stderr)
                return 1
            if args.json:
                print(json.dumps(res, indent=2))
            else:
                print(f"backup created: {res['path']} files={res['files']} bytes={res['bytes']} verified={res['verified']}")
            return 0 if res["verified"] else 1
        if args.back_cmd == "verify":
            res = ops_mod.verify_backup(Path(args.in_path))
            if args.json:
                print(json.dumps(res, indent=2))
            else:
                print(f"backup verify {'OK' if res['ok'] else 'FAILED'}: files={res['files']} db_integrity={res.get('database_integrity')}")
                for e in res.get("errors", []):
                    print(" -", e)
            return 0 if res["ok"] else 1
        if args.back_cmd == "restore":
            try:
                res = ops_mod.restore_backup(Path(args.in_path), Path(args.to), force=args.force)
            except Exception as exc:
                print(f"backup restore failed: {exc}", file=sys.stderr)
                return 1
            if args.json:
                print(json.dumps(res, indent=2))
            else:
                print(f"backup restored: {res['restored_to']} files={res['files']} verified={res['verified']}")
            return 0

    if args.cmd == "sources":
        if args.src_cmd == "list":
            path = DATA / "sources" / "registry.json"
            if not path.exists():
                print("source register missing", file=sys.stderr)
                return 1
            reg = json.loads(path.read_text())
            if args.json:
                print(json.dumps(reg, indent=2))
            else:
                print(f"source register updated {reg.get('updated')} review={reg.get('review_status')}")
                for key, fam in (reg.get("families") or {}).items():
                    print(f"  {key}: {fam.get('status')}")
            return 0

    if args.cmd == "approval-preview":
        try:
            path = approval_mod.write_preview(conn, args.campaign, args.lead, Path(args.out))
        except Exception as exc:
            print(f"approval-preview refused: {exc}", file=sys.stderr)
            return 1
        if args.json:
            print(json.dumps({"out": str(path), "campaign": args.campaign, "lead": args.lead, "external_effects": "none"}, indent=2))
        else:
            print(f"approval preview written: {path}")
        return 0

    if args.cmd == "experiment":
        if args.exp_cmd == "create":
            arms = []
            for spec in args.arm:
                parts = spec.split(":")
                if len(parts) < 2:
                    print(f"invalid --arm {spec}; expected name:value[:weight]", file=sys.stderr)
                    return 1
                item = {"arm": parts[0], "weight": int(parts[2]) if len(parts) > 2 else 1}
                if args.mode == "observational_strategy":
                    item["strategy"] = parts[1]
                else:
                    item["sequence_id"] = parts[1]
                arms.append(item)
            try:
                res = store.create_experiment(conn, args.id, args.campaign, args.name, args.mode, arms)
            except Exception as exc:
                print(f"experiment create refused: {exc}", file=sys.stderr)
                return 1
            print(json.dumps(res, indent=2) if args.json else f"experiment {res['id']} created ({res['mode']}, {len(res['arms'])} arms)")
            return 0
        if args.exp_cmd == "assign":
            try:
                res = store.assign_experiment(conn, args.experiment)
            except Exception as exc:
                print(f"experiment assign refused: {exc}", file=sys.stderr)
                return 1
            if args.json:
                print(json.dumps(res, indent=2))
            else:
                print(f"experiment {args.experiment}: assigned {len(res['assigned'])} leads, skipped {len(res['skipped'])}")
            return 0
        if args.exp_cmd == "report":
            try:
                rep = store.experiment_report(conn, args.experiment)
            except Exception as exc:
                print(f"experiment report refused: {exc}", file=sys.stderr)
                return 1
            if args.json:
                print(json.dumps(rep, indent=2))
            else:
                print(f"{rep['experiment']} ({rep['campaign']}, {rep['mode']}): {rep['name']}")
                for arm in rep["arms"]:
                    print(f"  {arm['arm']}: assigned={arm['assigned_leads']} sends={arm['sends']} replies={arm['replies']} optouts={arm['optouts']} stop_rule={arm['stop_rule']}")
                print("  " + rep["note"])
            return 0
        if args.exp_cmd == "list":
            rows = store.experiment_summary(conn)
            if args.json:
                print(json.dumps(rows, indent=2))
            else:
                for r in rows:
                    print(f"{r['id']} | {r['campaign']} | {r['mode']} | {r['status']} | arms={[a['arm'] for a in r['arms']]} | assigned={r['assignments']}")
            return 0

    if args.cmd == "lead":
        if args.lead_cmd == "evidence" and args.lev_cmd == "add":
            try:
                res = store.record_gate_evidence(
                    conn, args.campaign, args.lead, args.gate, args.status,
                    args.evidence_ref, args.evidence_date, note=args.note or "",
                )
            except Exception as exc:
                print(f"evidence add refused: {exc}", file=sys.stderr)
                return 1
            if args.json:
                print(json.dumps(res, indent=2))
            else:
                q = res["qualification"]
                print(f"{args.campaign}/{args.lead} {args.gate}={args.status}; qualified={q['qualified']} status={q['status']} missing={q['missing']} unknown={q['unknown']} failed={q['failed']}")
            return 0
        if args.lead_cmd == "evidence" and args.lev_cmd == "list":
            rows = [dict(r) for r in conn.execute(
                "SELECT * FROM lead_gate_evidence WHERE campaign_id=? AND lead_id=? ORDER BY gate",
                (args.campaign, args.lead),
            ).fetchall()]
            if args.json:
                print(json.dumps(rows, indent=2))
            else:
                for r in rows:
                    print(f"{r['gate']}={r['status']} date={r['evidence_date']} ref={r['evidence_ref']} note={r['note']}")
                if not rows:
                    print("no gate evidence recorded")
            return 0
        if args.lead_cmd == "qualification" and args.lq_cmd == "show":
            try:
                q = store.lead_qualification(conn, args.campaign, args.lead)
            except Exception as exc:
                print(f"qualification show refused: {exc}", file=sys.stderr)
                return 1
            if args.json:
                print(json.dumps(q, indent=2))
            else:
                print(f"{args.campaign}/{args.lead}: status={q['status']} qualified={q['qualified']}")
                print(f"  required={q['required_gates']}")
                print(f"  passed={q['passed']} missing={q['missing']} unknown={q['unknown']} failed={q['failed']}")
            return 0
        if args.lead_cmd == "qualification" and args.lq_cmd == "summary":
            out = store.qualification_summary(conn, args.campaign)
            if args.json:
                print(json.dumps(out, indent=2))
            else:
                for cid, data in out["campaigns"].items():
                    print(f"{cid}: required={data['required_gates']} counts={data['counts']}")
            return 0

    if args.cmd == "copy-check":
        campaigns = load_campaigns()
        sequences = load_sequences()
        if args.campaign:
            if args.campaign not in campaigns:
                print(f"unknown campaign {args.campaign}", file=sys.stderr)
                return 1
            report = copy_review_mod.review_campaign(args.campaign, campaigns[args.campaign], sequences)
        else:
            report = copy_review_mod.review_all(campaigns, sequences)
        if args.json:
            print(json.dumps(report, indent=2))
        else:
            if "summary" in report:
                print(f"copy-check: campaigns={report['summary']['campaigns']} sequences={report['summary']['sequences']} errors={report['summary']['errors']} warnings={report['summary']['warnings']}")
                for c in report["campaigns"]:
                    print(f"{c['campaign']}: errors={c['errors']} warnings={c['warnings']}")
                    for seq in c["sequences"]:
                        print(f"  {seq['sequence']}: outbound={seq['outbound_nodes']} branches={seq['branches']} errors={seq['errors']} warnings={seq['warnings']}")
                        for issue in seq["issues"]:
                            if issue["severity"] == "error":
                                print(f"    [{issue['severity']}] {issue['code']} {issue.get('node','')} {issue.get('detail','')}")
            else:
                print(f"copy-check {report['campaign']}: errors={report['errors']} warnings={report['warnings']}")
                for seq in report["sequences"]:
                    print(f"  {seq['sequence']}: outbound={seq['outbound_nodes']} branches={seq['branches']} errors={seq['errors']} warnings={seq['warnings']}")
                    for issue in seq["issues"]:
                        if args.strict or issue["severity"] == "error":
                            print(f"    [{issue['severity']}] {issue['code']} {issue.get('node','')} {issue.get('detail','')}")
        errors = report.get("summary", report).get("errors", 0)
        return 1 if (args.strict and errors) else 0

    if args.cmd == "review-mining":
        if args.rm_cmd == "build":
            project_dir = DATA / "review-mining" / args.project
            path = project_dir / "observations.json"
            if not path.exists():
                print(f"review-mining dataset not found: {path}", file=sys.stderr)
                return 1
            try:
                result = review_mining_mod.build_project(path, project_dir)
            except Exception as exc:
                print(f"review-mining refused: {exc}", file=sys.stderr)
                return 1
            if args.json:
                print(json.dumps(result, indent=2))
            else:
                print(f"review-mining report built: {result['out_dir']} observations={result['observation_count']} sources={result['source_count']} themes={result['theme_count']}")
            return 0

    if args.cmd == "directory":
        if args.dir_cmd == "build":
            campaign_path = DATA / "campaigns" / f"{args.campaign}.json"
            if not campaign_path.exists():
                print(f"unknown campaign {args.campaign}", file=sys.stderr)
                return 1
            campaign = json.loads(campaign_path.read_text())
            try:
                result = directory_mod.build_directory(
                    campaign, Path(args.out), title=args.title, subtitle=args.subtitle,
                    disclosure=args.disclosure,
                )
            except Exception as exc:
                print(f"directory build refused: {exc}", file=sys.stderr)
                return 1
            if args.json:
                print(json.dumps(result, indent=2))
            else:
                print(f"directory built: {result['out_dir']} entries={result['entry_count']} categories={result['categories']}")
            return 0

    if args.cmd == "discover":
        campaign_path = DATA / "campaigns" / f"{args.campaign}.json"
        if not campaign_path.exists():
            print(f"unknown campaign {args.campaign}", file=sys.stderr)
            return 1
        try:
            result = discover_mod.discover(
                args.campaign,
                campaign_path=campaign_path,
                queries=args.query or None,
                excluded_hosts=set(args.exclude_host),
                max_per_query=args.max_per_query,
                min_score=args.min_score,
                apply=args.apply,
                out_root=Path(args.out_root) if args.out_root else None,
            )
        except Exception as exc:
            print(f"discover refused: {exc}", file=sys.stderr)
            return 1
        if args.json:
            print(json.dumps({"receipt_path": result["receipt_path"], "accepted": result["accepted"],
                              "added": result["added"]}, indent=2))
        else:
            print(f"discover {args.campaign}: accepted={result['accepted']} added={len(result['added'])} receipt={result['receipt_path']}")
            for lead in result["added"]:
                print(f"  + {lead['lead_id']} {lead.get('organization')} score={lead.get('fit_score')} strategy={lead.get('strategy')}")
        return 0

    if args.cmd == "receipt":
        try:
            receipt = json.loads(Path(args.file).read_text())
            result = store.apply_mail_receipt(conn, receipt)
        except store.StateTransitionError as exc:
            if args.json:
                print(json.dumps({"status": "refused", "reason": str(exc)}))
            else:
                print(f"receipt refused: {exc}")
            return 1
        except Exception as exc:
            print(f"receipt error: {exc}", file=sys.stderr)
            return 1
        print(json.dumps(result, indent=2) if args.json else f"receipt {result['status']}: {result}")
        return 0

    if args.cmd == "packet-generate":
        try:
            root = Path(args.out_root) if args.out_root else None
            result = packet_mod.generate_packet(conn, args.campaign, args.lead, out_root=root,
                                                force=args.force, dry_run=args.dry_run)
        except (store.StateTransitionError, ValueError, FileExistsError) as exc:
            print(f"packet generate refused: {exc}", file=sys.stderr)
            return 1
        if args.json:
            print(json.dumps(result, indent=2))
        else:
            print(f"packet generated for {args.campaign}/{args.lead}: {result.get('packet_path', '(dry run)')}")
            print(f"rules_status={result['rules_status']} missing_tokens={result['missing_tokens']}")
            if result.get("pending"):
                print("pending: " + ", ".join(result["pending"]))
        return 0

    return 2


if __name__ == "__main__":
    raise SystemExit(main())
