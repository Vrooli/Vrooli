"""Bounded OE1 runtime cases: current rule data must gate exact review cards fail closed."""
from __future__ import annotations

import outreach_approval
import outreach_rules
import outreach_store


def store_for(tmp_path):
    conn = outreach_store.connect(tmp_path / "oe1.db")
    outreach_store.init_db(conn)
    outreach_store.sync_registry(conn)
    # Synthetic source-backed profile for the positive US B2B case; no real lead is sent.
    conn.execute(
        "UPDATE leads SET gates_json=? WHERE campaign_id=?",
        ('{"audience_profile_json":"{\\"recipient_language\\":\\"en\\",\\"recipient_type\\":\\"business\\",\\"audience_evidence_ref\\":\\"https://evidence.invalid/oe1-us-b2b\\"}"}',
         "aquila-launch-partners"),
    )
    conn.commit()
    return conn


def test_oe1_send_gate_us_b2b_allowed(tmp_path):
    conn = store_for(tmp_path)
    try:
        verdict = outreach_rules.evaluate(
            conn, "aquila-launch-partners", "AQ-001", channel="email", jurisdiction="US", stage="send"
        )
        assert verdict["status"] != "blocked"
        assert verdict["external_effects"] == "disabled"
        assert verdict["send_credential"] == "none"
        audience = next(row for row in verdict["checks"] if row["id"] == "audience_eligibility")
        assert audience["status"] == "pass"
    finally:
        conn.close()


def test_oe1_audience_profile_import_stays_separate_from_qualification(tmp_path):
    root = tmp_path / "registry"
    (root / "campaigns").mkdir(parents=True)
    (root / "sequences").mkdir()
    (root / "campaigns" / "fixture.json").write_text(__import__("json").dumps({
        "schema": "vrooli.outreach.campaign/v1", "id": "fixture", "status": "prepared_not_approved",
        "qualification": {"required_gates": ["public_business_page"]},
        "leads": [{"lead_id": "F1", "gates": {"public_business_page": "pass"},
                   "audience_profile": {"recipient_language": "en", "recipient_type": "business",
                                        "audience_evidence_ref": "https://evidence.invalid/fixture"}}],
    }))
    conn = outreach_store.connect(tmp_path / "import.db")
    try:
        outreach_store.init_db(conn)
        outreach_store.sync_registry(conn, outreach_dir=root)
        lead = outreach_store.get_lead(conn, "fixture", "F1")
        qualification = outreach_store.lead_qualification(conn, "fixture", "F1")
        assert qualification["required_gates"] == ["public_business_page"]
        assert "audience_profile_json" not in qualification["missing"]
        profile = outreach_rules._audience_profile(lead)
        assert profile["recipient_type"] == "business"
        assert profile["audience_evidence_ref"] == "https://evidence.invalid/fixture"
    finally:
        conn.close()


def test_oe1_send_gate_missing_audience_facts_fail_closed(tmp_path):
    conn = store_for(tmp_path)
    try:
        conn.execute("UPDATE leads SET gates_json='{}' WHERE campaign_id=? AND lead_id=?",
                     ("aquila-launch-partners", "AQ-001"))
        conn.commit()
        verdict = outreach_rules.evaluate(
            conn, "aquila-launch-partners", "AQ-001", channel="email", jurisdiction="US", stage="send"
        )
        assert verdict["status"] == "blocked"
        assert "audience_ineligible_or_unverified" in verdict["blocks"]
    finally:
        conn.close()


def test_oe1_send_gate_non_english_or_non_business_fails_closed(tmp_path):
    conn = store_for(tmp_path)
    try:
        conn.execute(
            "UPDATE leads SET gates_json=? WHERE campaign_id=? AND lead_id=?",
            ('{"audience_profile_json":"{\\"recipient_language\\":\\"fr\\",\\"recipient_type\\":\\"individual\\",\\"audience_evidence_ref\\":\\"https://evidence.invalid/excluded\\"}"}',
             "aquila-launch-partners", "AQ-001"),
        )
        conn.commit()
        verdict = outreach_rules.evaluate(
            conn, "aquila-launch-partners", "AQ-001", channel="email", jurisdiction="US", stage="send"
        )
        assert verdict["status"] == "blocked"
        assert "audience_ineligible_or_unverified" in verdict["blocks"]
    finally:
        conn.close()


def test_oe1_send_gate_eu_uk_canada_refused(tmp_path):
    conn = store_for(tmp_path)
    try:
        for territory in ("EU", "UK", "CA"):
            verdict = outreach_rules.evaluate(
                conn, "aquila-launch-partners", "AQ-001", channel="email", jurisdiction=territory
            )
            assert verdict["status"] == "blocked", (territory, verdict)
            assert "jurisdiction_blocked" in verdict["blocks"]
    finally:
        conn.close()


def test_oe1_send_gate_uncertain_origin_fails_closed(tmp_path):
    conn = store_for(tmp_path)
    try:
        conn.execute(
            "UPDATE leads SET origin=? WHERE campaign_id=? AND lead_id=?",
            ("uncertain", "aquila-launch-partners", "AQ-001"),
        )
        conn.commit()
        verdict = outreach_rules.evaluate(
            conn, "aquila-launch-partners", "AQ-001", channel="email", jurisdiction="US"
        )
        assert verdict["status"] == "blocked"
        assert "origin_not_allowed" in verdict["blocks"]
        assert verdict["external_effects"] == "disabled"
    finally:
        conn.close()


def test_oe1_send_gate_marketplace_source_cannot_be_relabelled_public_business(tmp_path):
    conn = store_for(tmp_path)
    try:
        conn.execute(
            "UPDATE leads SET origin=?, source_family=? WHERE campaign_id=? AND lead_id=?",
            ("public_business", "fiverr.com", "aquila-launch-partners", "AQ-001"),
        )
        conn.commit()
        verdict = outreach_rules.evaluate(
            conn, "aquila-launch-partners", "AQ-001", channel="email", jurisdiction="US"
        )
        assert verdict["status"] == "blocked"
        assert "marketplace_origin_channel_mismatch" in verdict["blocks"]
        assert verdict["external_effects"] == "disabled"
    finally:
        conn.close()


def test_oe1_send_gate_detects_known_fault_missing_source_clause(tmp_path):
    """Known fault: removing a platform's clause must hold the route before any card can open."""
    conn = store_for(tmp_path)
    try:
        register = outreach_rules.load_register()
        register["platform_clauses"] = [
            row for row in register["platform_clauses"] if row["platform"] != "Fiverr"
        ]
        verdict = outreach_rules.evaluate(
            conn, "aquila-launch-partners", "AQ-001", channel="email", jurisdiction="US", register=register
        )
        assert verdict["status"] == "blocked"
        assert "platform_rule_register_invalid" in verdict["blocks"]
        assert "Fiverr" in verdict["checks"][0]["detail"]
    finally:
        conn.close()


def test_oe1_send_gate_rule_verdict_is_visible_on_exact_card(tmp_path):
    conn = store_for(tmp_path)
    try:
        card = outreach_approval.build_preview(conn, "aquila-launch-partners", "AQ-006")
        rendered = outreach_approval.render_preview_html(card)
        assert card["rules"]["status"] in {"not_ready", "ready_for_approval"}
        assert "Rule verdict (prepare stage)" in rendered
        assert "https://www.ftc.gov/business-guidance/resources/can-spam-act-compliance-guide-business" in rendered
        assert "exact-revision operator approval" in rendered
        assert card["rules"]["external_effects"] == "disabled"
        send_verdict = outreach_rules.evaluate(
            conn, "aquila-launch-partners", "AQ-006", channel="email", jurisdiction="US", stage="send"
        )
        assert send_verdict["status"] == "not_ready"
        assert "operator_approval_not_obtained" in send_verdict["pending"]
        assert send_verdict["external_effects"] == "disabled"
    finally:
        conn.close()


def test_oe1_blocked_route_becomes_source_linked_hold_card(tmp_path):
    conn = store_for(tmp_path)
    try:
        conn.execute(
            "UPDATE leads SET origin=?, source_family=? WHERE campaign_id=? AND lead_id=?",
            ("uncertain", "fiverr.com", "aquila-launch-partners", "AQ-001"),
        )
        conn.commit()
        card = outreach_approval.build_preview(conn, "aquila-launch-partners", "AQ-001")
        rendered = outreach_approval.render_preview_html(card)
        assert card["hold_card"] is True
        assert card["rules"]["status"] == "blocked"
        assert "Withheld while the route is blocked" in rendered
        assert "Communication through third-party tools is permitted only after an order has been placed." in rendered
        assert "Approve exact revision" not in rendered
        assert "hello@console.dev" not in rendered
        assert "No contact or message is prepared for approval while this route is blocked." in rendered
    finally:
        conn.close()
