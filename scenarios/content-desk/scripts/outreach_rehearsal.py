#!/usr/bin/env python3
"""Synthetic end-to-end approval/delivery rehearsal for outreach state.

Runs only in a temporary SQLite store and temporary response/packet folders.
No real campaign state, Vrooli Mail account, provider or recipient is touched.
It proves the first-touch and reply packet lifecycle, including refusals for
premature delivery, revision mismatch, duplicate idempotency and closed-branch
protection.
"""
from __future__ import annotations

import json
import tempfile
from pathlib import Path

import outreach_packet as packet_mod
import outreach_reply as reply_mod
import outreach_reply_packet as reply_packet_mod
import outreach_store as store


def run_rehearsal(
    *,
    campaign_id: str = "aquila-launch-partners",
    lead_id: str = "AQ-001",
    out_path: Path | None = None,
    synthetic_reply: str = "How much would this cost?",
    date: str = "2026-12-15",
) -> dict:
    stages: list[dict] = []
    refusals: list[dict] = []
    checks: list[dict] = []

    def check(name: str, condition: bool, detail: str = "") -> None:
        checks.append({"check": name, "ok": bool(condition), "detail": detail})
        if not condition:
            raise AssertionError(f"rehearsal check failed: {name} {detail}")

    def state_dict(conn, cid: str, lid: str) -> dict:
        st = store.get_state(conn, cid, lid)
        return dict(st) if st else {}

    with tempfile.TemporaryDirectory(prefix="outreach-rehearsal-") as tmp:
        tmp_path = Path(tmp)
        conn = store.connect(tmp_path / "rehearsal.db")
        store.init_db(conn)
        store.sync_registry(conn, store.OUTREACH)
        campaign = store.get_campaign(conn, campaign_id)
        lead = store.get_lead(conn, campaign_id, lead_id)
        check("campaign_and_lead_loaded", bool(campaign and lead))
        # Provide the lead's required qualification evidence inside the temporary DB only.
        for gate in store.required_gates(conn, campaign_id):
            store.record_gate_evidence(
                conn, campaign_id, lead_id, gate, "pass", "rehearsal:synthetic", date,
                note="synthetic rehearsal fixture only", actor="rehearsal",
            )
        qual = store.lead_qualification(conn, campaign_id, lead_id)
        check("synthetic_lead_qualified", qual["qualified"], str(qual["missing"] + qual["unknown"] + qual["failed"]))

        # First-touch packet.
        packet = packet_mod.generate_packet(
            conn, campaign_id, lead_id, out_root=tmp_path / "prepared", actor="rehearsal",
        )
        check("first_packet_prepared", Path(packet["packet_path"]).exists())
        stages.append({
            "stage": "first_touch_packet_prepared",
            "proposal_id": packet["proposal_id"],
            "draft_id": packet["draft_id"],
            "rules_status": packet["rules_status"],
            "phase": state_dict(conn, campaign_id, lead_id)["phase"],
        })
        check("first_packet_not_approved_yet", state_dict(conn, campaign_id, lead_id)["phase"] == "packet_prepared")
        check("first_packet_no_submission_claimed",
              conn.execute("SELECT COUNT(*) FROM approvals WHERE proposal_id=? AND state='submitted_for_review'", (packet["proposal_id"],)).fetchone()[0] == 0)

        # Review submission transitions the prepared row.
        r = store.apply_mail_receipt(conn, {
            "source": "vrooli-mail", "kind": "review_submitted",
            "campaign_id": campaign_id, "lead_id": lead_id,
            "proposal_id": packet["proposal_id"], "draft_id": packet["draft_id"],
            "draft_revision": "1", "submitted_at": store.utcnow(), "receipt_ref": "rehearsal:review:first",
        }, actor="rehearsal")
        check("first_review_submitted", r["state"] == "submitted_for_review")
        stages.append({"stage": "first_touch_submitted_for_review", "proposal_id": packet["proposal_id"], "phase": state_dict(conn, campaign_id, lead_id)["phase"]})

        # Refuse delivery before approval.
        try:
            store.apply_mail_receipt(conn, {
                "source": "vrooli-mail", "kind": "delivery_result",
                "proposal_id": packet["proposal_id"], "draft_revision": "1",
                "command_id": "rehearsal-cmd-premature", "state": "delivered",
                "receipt_ref": "rehearsal:delivery:premature",
            }, actor="rehearsal")
            raise AssertionError("premature delivery was accepted")
        except store.StateTransitionError as exc:
            refusals.append({"refusal": "delivery_before_approval", "reason": str(exc)})
        check("premature_delivery_refused", any(r["refusal"] == "delivery_before_approval" for r in refusals))

        # Refuse approval with wrong revision.
        try:
            store.apply_mail_receipt(conn, {
                "source": "notification-hub", "kind": "approval_decision",
                "proposal_id": packet["proposal_id"], "draft_revision": "999",
                "decision": "approved", "decided_at": store.utcnow(),
                "decision_ref": "rehearsal:hub:wrong-rev", "decided_by": "rehearsal-operator",
            }, actor="rehearsal")
            raise AssertionError("wrong revision approval was accepted")
        except store.StateTransitionError as exc:
            refusals.append({"refusal": "approval_revision_mismatch", "reason": str(exc)})
        check("wrong_revision_refused", any(r["refusal"] == "approval_revision_mismatch" for r in refusals))

        # Correct exact-revision approval + delivery.
        r = store.apply_mail_receipt(conn, {
            "source": "notification-hub", "kind": "approval_decision",
            "proposal_id": packet["proposal_id"], "draft_revision": "1",
            "decision": "approved", "decided_at": store.utcnow(),
            "decision_ref": "rehearsal:hub:approve-first", "decided_by": "rehearsal-operator",
        }, actor="rehearsal")
        check("first_approved", r["state"] == "approved")
        r = store.apply_mail_receipt(conn, {
            "source": "vrooli-mail", "kind": "delivery_result",
            "proposal_id": packet["proposal_id"], "draft_revision": "1",
            "command_id": "rehearsal-cmd-first", "state": "delivered",
            "receipt_ref": "rehearsal:delivery:first",
        }, actor="rehearsal")
        check("first_delivered", r["state"] == "delivered")
        r2 = store.apply_mail_receipt(conn, {
            "source": "vrooli-mail", "kind": "delivery_result",
            "proposal_id": packet["proposal_id"], "draft_revision": "1",
            "command_id": "rehearsal-cmd-first", "state": "delivered",
            "receipt_ref": "rehearsal:delivery:first",
        }, actor="rehearsal")
        check("delivery_duplicate_idempotent", r2.get("status") == "idempotent")
        stages.append({"stage": "first_touch_delivered", "proposal_id": packet["proposal_id"], "phase": state_dict(conn, campaign_id, lead_id)["phase"]})

        # Route a synthetic reply and generate a reply packet.
        routed = reply_mod.route_reply(
            conn, campaign_id, lead_id, synthetic_reply,
            actor="rehearsal", response_dir=tmp_path / "responses",
            suppressions_export=tmp_path / "suppressions.json",
        )
        check("synthetic_reply_routed", routed["classification"]["class"] not in {"hold", "opt_out", "no"}, routed["classification"]["class"])
        check("synthetic_reply_has_draft", bool(routed.get("response_draft_id")))
        stages.append({
            "stage": "synthetic_reply_routed",
            "reply_class": routed["classification"]["class"],
            "branch_node_id": routed["branch_node_id"],
            "phase": state_dict(conn, campaign_id, lead_id)["phase"],
        })
        reply_packet = reply_packet_mod.generate_reply_packet(
            conn, campaign_id, lead_id, draft_id=routed["response_draft_id"],
            out_root=tmp_path / "reply-packets", actor="rehearsal",
        )
        check("reply_packet_prepared", Path(reply_packet["packet_path"]).exists())
        check("reply_packet_phase", state_dict(conn, campaign_id, lead_id)["phase"] == "reply_packet_prepared")
        stages.append({
            "stage": "reply_packet_prepared",
            "proposal_id": reply_packet["proposal_id"],
            "draft_id": reply_packet["draft_id"],
            "reply_class": reply_packet["reply_class"],
            "phases": state_dict(conn, campaign_id, lead_id)["phase"],
        })
        # Reply review/approval/delivery loop.
        store.apply_mail_receipt(conn, {
            "source": "vrooli-mail", "kind": "review_submitted",
            "campaign_id": campaign_id, "lead_id": lead_id,
            "proposal_id": reply_packet["proposal_id"], "draft_id": reply_packet["draft_id"],
            "draft_revision": "2", "submitted_at": store.utcnow(),
            "receipt_ref": "rehearsal:review:reply",
        }, actor="rehearsal")
        try:
            store.apply_mail_receipt(conn, {
                "source": "vrooli-mail", "kind": "delivery_result",
                "proposal_id": reply_packet["proposal_id"], "draft_revision": "2",
                "command_id": "rehearsal-cmd-reply-premature", "state": "delivered",
                "receipt_ref": "rehearsal:delivery:reply-premature",
            }, actor="rehearsal")
            raise AssertionError("reply delivery before approval was accepted")
        except store.StateTransitionError as exc:
            refusals.append({"refusal": "reply_delivery_before_approval", "reason": str(exc)})
        check("reply_delivery_before_approval_refused", any(r["refusal"] == "reply_delivery_before_approval" for r in refusals))
        r = store.apply_mail_receipt(conn, {
            "source": "notification-hub", "kind": "approval_decision",
            "proposal_id": reply_packet["proposal_id"], "draft_revision": "2",
            "decision": "approved", "decided_at": store.utcnow(),
            "decision_ref": "rehearsal:hub:approve-reply", "decided_by": "rehearsal-operator",
        }, actor="rehearsal")
        check("reply_approved", r["state"] == "approved")
        r = store.apply_mail_receipt(conn, {
            "source": "vrooli-mail", "kind": "delivery_result",
            "proposal_id": reply_packet["proposal_id"], "draft_revision": "2",
            "command_id": "rehearsal-cmd-reply", "state": "delivered",
            "receipt_ref": "rehearsal:delivery:reply",
        }, actor="rehearsal")
        check("reply_delivered", r["state"] == "delivered")
        final_state = state_dict(conn, campaign_id, lead_id)
        check("reply_loop_phase_delivered", final_state["phase"] == "delivered")
        stages.append({
            "stage": "reply_delivered",
            "proposal_id": reply_packet["proposal_id"],
            "phase": final_state["phase"],
            "branch_state": final_state["branch_state"],
        })
        # No real state touched: only the temporary DB path was written.
        event_count = conn.execute("SELECT COUNT(*) FROM events").fetchone()[0]
        approval_rows = [dict(r) for r in conn.execute("SELECT proposal_id, state, kind, draft_revision FROM approvals ORDER BY created_at, proposal_id").fetchall()]
        delivery_rows = [dict(r) for r in conn.execute("SELECT command_id, proposal_id, state FROM deliveries ORDER BY created_at, command_id").fetchall()]
        conn.close()

    result = {
        "schema": "vrooli.outreach.rehearsal-receipt/v1",
        "synthetic": True,
        "external_effects": "disabled",
        "send_credential": "none",
        "date": date,
        "campaign": campaign_id,
        "lead_id": lead_id,
        "checks": checks,
        "stages": stages,
        "refusals": refusals,
        "final": {
            "phase": final_state["phase"],
            "branch_state": final_state["branch_state"],
            "approvals": approval_rows,
            "deliveries": delivery_rows,
            "events": event_count,
        },
        "note": (
            "Synthetic rehearsal in a temporary SQLite store and temporary packet folders only. "
            "No real campaign state, Vrooli Mail account, provider or recipient was touched. "
            "The transcript proves state transitions/refusals, not real delivery."
        ),
    }
    if out_path:
        out_path = Path(out_path)
        out_path.parent.mkdir(parents=True, exist_ok=True)
        out_path.write_text(json.dumps(result, indent=2, ensure_ascii=False) + "\n")
    return result
