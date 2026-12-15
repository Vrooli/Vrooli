#!/usr/bin/env python3
"""Regression and state-machine tests for the Content Desk outreach pack."""
import importlib.util
import json
import pathlib
import re
import sys
import tempfile
import unittest

HERE = pathlib.Path(__file__).resolve().parent
if str(HERE) not in sys.path:
    sys.path.insert(0, str(HERE))

spec = importlib.util.spec_from_file_location("outreach", HERE / "outreach.py")
outreach = importlib.util.module_from_spec(spec)
spec.loader.exec_module(outreach)

import outreach_copy_review as copy_review_mod  # noqa: E402
import outreach_directory as directory_mod  # noqa: E402
import outreach_discover as discover_mod  # noqa: E402
import outreach_packet as packet_mod  # noqa: E402
import outreach_reply as reply_mod  # noqa: E402
import outreach_review_mining as review_mining_mod  # noqa: E402
import outreach_rules as rules_mod  # noqa: E402
import outreach_store as store  # noqa: E402


class TempStoreCase(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.tmp_path = pathlib.Path(self.tmp.name)
        self.conn = store.connect(self.tmp_path / "outreach.db")
        store.init_db(self.conn)
        store.sync_registry(self.conn, outreach.DATA)

    def tearDown(self):
        self.conn.close()
        self.tmp.cleanup()


class OutreachPackTest(unittest.TestCase):
    def test_pack_validates(self):
        self.assertEqual(outreach.validate(), [])

    def test_scryr_privacy(self):
        hits, errors = outreach.privacy_scan()
        self.assertEqual(errors, [])
        self.assertEqual(hits, 0)

    def test_counts_and_no_send_state(self):
        campaigns = outreach.load_campaigns()
        self.assertEqual(set(campaigns), {
            "scryr-fence-south-jersey", "aquila-launch-partners",
            "o14-market-scan-buyers", "o2-medical-records-review",
        })
        self.assertEqual(len(campaigns["scryr-fence-south-jersey"]["leads"]), 14)
        self.assertEqual(len(campaigns["aquila-launch-partners"]["leads"]), 20)
        self.assertEqual(len(campaigns["o14-market-scan-buyers"]["leads"]), 27)
        for c in campaigns.values():
            self.assertEqual(c["approval"]["approved_count"], 0)
            self.assertEqual(c["approval"]["submitted_to_mail_count"], 0)
            self.assertEqual(c["approval"]["send_credential"], "none")
            for lead in c["leads"]:
                self.assertEqual(lead["origin"], "public_business")

    def test_scryr_sequences_complete(self):
        seqs = outreach.load_sequences()
        for name in ("a-diagnostic", "b-neighbourhood", "c-capacity-season", "d-bounded-pilot", "e-partner-referral"):
            self.assertIn(name, seqs)
            self.assertGreaterEqual(len(seqs[name]["nodes"]), 4)
            self.assertGreaterEqual(len(seqs[name]["reply_branches"]), 24)

    def test_proof_assets_exist_and_are_linked(self):
        campaigns = outreach.load_campaigns()
        for cid, c in campaigns.items():
            self.assertTrue(c.get("proof_assets"), f"{cid} has no proof assets")
            for asset in c["proof_assets"]:
                path = pathlib.Path(asset["path"])
                self.assertTrue(path.exists(), f"missing proof asset {path}")
        aquila = (outreach.DATA / "proof" / "aquila-launch" / "fact-sheet.md").read_text().lower()
        self.assertIn("verification boundary", aquila)
        self.assertIn("must not say yet", aquila)
        self.assertIn("no user counts", aquila)
        o14 = (outreach.DATA / "proof" / "o14-market-scan-sample" / "sources.json").read_text()
        self.assertIn("calendly.com/pricing", o14)
        self.assertIn("cal.com/pricing", o14)


class StoreAndRulesTest(TempStoreCase):
    def test_sync_counts_and_no_approvals(self):
        status = store.db_status(self.conn, outreach.DATA)
        self.assertEqual(status["campaigns"], 4)
        self.assertEqual(status["leads"], 67)
        self.assertEqual(status["sequences"], 9)
        self.assertEqual(status["approvals"], {})
        self.assertEqual(status["deliveries"], {})
        self.assertEqual(status["external_effects"], "disabled")
        self.assertEqual(status["send_credential"], "none")
        self.assertFalse(status["operator_setup"]["ready"])

    def test_suppression_add_check_and_export(self):
        export = self.tmp_path / "suppressions.json"
        row = store.add_suppression(self.conn, "email", "Owner@Example.com", "asked to stop", export_path=export)
        self.assertEqual(row["value"], "owner@example.com")
        self.assertEqual(row["permanent"], 1)
        hits = store.suppression_matches(self.conn, email="OWNER@example.com")
        self.assertEqual(len(hits), 1)
        dom = store.add_suppression(self.conn, "domain", "www.Example.org", "operator", export_path=export)
        self.assertEqual(dom["value"], "example.org")
        self.assertEqual(len(store.suppression_matches(self.conn, email="any@example.org")), 1)
        lead_sup = store.add_suppression(self.conn, "lead_id", "AQ-001", "test", export_path=export)
        self.assertEqual(lead_sup["value"], "AQ-001")
        self.assertEqual(len(store.suppression_matches(self.conn, lead_id="AQ-001")), 1)
        exported = json.loads(export.read_text())
        self.assertEqual(exported["schema"], "vrooli.outreach.suppressions/v1")
        self.assertEqual(len(exported["entries"]), 3)

    def test_current_pack_not_ready_and_fail_closed(self):
        result = rules_mod.evaluate(self.conn, "aquila-launch-partners", "AQ-001")
        self.assertEqual(result["status"], "not_ready")
        self.assertIn("lead_not_qualified", result["pending"])
        self.assertIn("operator_setup_incomplete", result["pending"])
        # Non-US jurisdiction fails closed.
        blocked = rules_mod.evaluate(self.conn, "aquila-launch-partners", "AQ-001", jurisdiction="EU")
        self.assertEqual(blocked["status"], "blocked")
        self.assertIn("jurisdiction_blocked", blocked["blocks"])
        # Calls are blocked in this slice.
        call = rules_mod.evaluate(self.conn, "aquila-launch-partners", "AQ-001", channel="call")
        self.assertEqual(call["status"], "blocked")
        self.assertIn("channel_blocked", call["blocks"])
        # Held campaign is pending for release.
        held = rules_mod.evaluate(self.conn, "o14-market-scan-buyers", "O14-001")
        self.assertIn("campaign_release_gate", held["pending"])
        # Suppression blocks everything.
        store.add_suppression(self.conn, "lead_id", "AQ-002", "test", export_path=self.tmp_path / "s.json")
        suppressed = rules_mod.evaluate(self.conn, "aquila-launch-partners", "AQ-002")
        self.assertEqual(suppressed["status"], "blocked")
        self.assertIn("suppressed", suppressed["blocks"])

    def _insert_ready_fixture(self):
        now = store.utcnow()
        seq = {
            "schema": "vrooli.outreach.sequence/v1", "id": "s1", "status": "active",
            "nodes": [{"id": "P1", "kind": "outbound", "subject_options": ["A question"],
                       "body": "Hi {{company}} — could this help?"}],
        }
        self.conn.execute(
            """INSERT INTO sequences(id, campaign_id, title, schema_variant, status, channel, sha256, raw_json, imported_at)
               VALUES (?,?,?,?,?,?,?,?,?)""",
            ("s1", "c1", "Synthetic", "v1", "active", "email", "x", json.dumps(seq), now),
        )
        self.conn.execute(
            """INSERT INTO campaigns(id, line, project, title, status, offer_json, audience_json, approval_json,
                   sequence_ids_json, source_log_json, evidence_refs_json, proof_assets_json, origin_policy,
                   raw_sha256, imported_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)""",
            ("c1", "O1", "synthetic", "Synthetic campaign", "prepared_not_approved", "{}", "{}", "{}",
             '["s1"]', "[]", "[]", "[]", "public_business_only", "x", now),
        )
        self.conn.execute(
            """INSERT INTO leads(campaign_id, lead_id, identity_ref, display_label, organization, county,
                   towns_json, tier, score, score_components_json, score_basis, strategy, gates_json, status,
                   origin, source_family, source_date, public_contact, notes, imported_at, updated_at)
               VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)""",
            ("c1", "L1", "l1", "Acme", "Acme", "Camden", "[]", "A", 90, "{}", "fixture",
             "A", json.dumps({"fence": "pass", "real": "pass"}), "qualified", "public_business",
             "public website", store.today().isoformat(), "", "fixture", now, now),
        )
        self.conn.execute(
            """INSERT INTO conversation_state(campaign_id, lead_id, strategy, sequence_id, phase, updated_at)
               VALUES (?,?,?,?,?,?)""",
            ("c1", "L1", "A", "s1", "prepared_not_approved", now),
        )
        self.conn.commit()

    def test_ready_fixture_and_full_receipt_state_machine(self):
        self._insert_ready_fixture()
        setup = {
            "status": "ready", "display_name": "Sam", "business_name": "Sam Co",
            "postal_address": "1 Main St", "sending_address": "sam@example.com",
            "mail_account_id": "acct", "operator_confirmed_at": store.utcnow(),
            "footer": "Sam · Sam Co · 1 Main St\nReply stop to opt out.",
        }
        result = rules_mod.evaluate(self.conn, "c1", "L1", setup=setup)
        self.assertEqual(result["status"], "ready_for_approval", result)
        # Still not send-ready before approval.
        send_check = rules_mod.evaluate(self.conn, "c1", "L1", stage="send", setup=setup)
        self.assertEqual(send_check["status"], "not_ready")
        self.assertIn("operator_approval_not_obtained", send_check["pending"])
        # Submit review.
        r1 = store.apply_mail_receipt(self.conn, {
            "source": "vrooli-mail", "kind": "review_submitted", "campaign_id": "c1", "lead_id": "L1",
            "proposal_id": "p1", "draft_id": "d1", "draft_revision": "3",
            "submitted_at": store.utcnow(), "receipt_ref": "mail:review:1",
        })
        self.assertEqual(r1["state"], "submitted_for_review")
        # Delivery before approval is refused.
        with self.assertRaises(store.StateTransitionError):
            store.apply_mail_receipt(self.conn, {
                "source": "vrooli-mail", "kind": "delivery_result", "proposal_id": "p1",
                "draft_revision": "3", "command_id": "cmd1", "state": "delivered",
                "receipt_ref": "mail:del:1",
            })
        # Wrong revision is refused.
        with self.assertRaises(store.StateTransitionError):
            store.apply_mail_receipt(self.conn, {
                "source": "notification-hub", "kind": "approval_decision", "proposal_id": "p1",
                "draft_revision": "4", "decision": "approved", "decided_at": store.utcnow(),
                "decision_ref": "hub:1", "decided_by": "operator",
            })
        # Exact-revision approval.
        r2 = store.apply_mail_receipt(self.conn, {
            "source": "notification-hub", "kind": "approval_decision", "proposal_id": "p1",
            "draft_revision": "3", "decision": "approved", "decided_at": store.utcnow(),
            "decision_ref": "hub:approve:1", "decided_by": "operator",
        })
        self.assertEqual(r2["state"], "approved")
        send_check = rules_mod.evaluate(self.conn, "c1", "L1", stage="send", setup=setup)
        self.assertEqual(send_check["status"], "ready_for_vrooli_mail_delivery")
        # Idempotent delivery and conflicting command id.
        r3 = store.apply_mail_receipt(self.conn, {
            "source": "vrooli-mail", "kind": "delivery_result", "proposal_id": "p1",
            "draft_revision": "3", "command_id": "cmd1", "state": "delivered",
            "receipt_ref": "mail:del:1",
        })
        self.assertEqual(r3["state"], "delivered")
        r3b = store.apply_mail_receipt(self.conn, {
            "source": "vrooli-mail", "kind": "delivery_result", "proposal_id": "p1",
            "draft_revision": "3", "command_id": "cmd1", "state": "delivered",
            "receipt_ref": "mail:del:1",
        })
        self.assertEqual(r3b["status"], "idempotent")
        with self.assertRaises(store.StateTransitionError):
            store.apply_mail_receipt(self.conn, {
                "source": "vrooli-mail", "kind": "delivery_result", "proposal_id": "p1",
                "draft_revision": "3", "command_id": "cmd1", "state": "failed",
                "receipt_ref": "mail:del:1",
            })
        # No duplicate send after delivered.
        after = rules_mod.evaluate(self.conn, "c1", "L1", stage="send", setup=setup)
        self.assertEqual(after["status"], "blocked")
        self.assertIn("already_delivered", after["blocks"])
        # Missing fields refused without state change.
        with self.assertRaises(store.StateTransitionError):
            store.apply_mail_receipt(self.conn, {"source": "vrooli-mail", "kind": "review_submitted"})

    def test_held_campaign_submission_refused(self):
        with self.assertRaises(store.StateTransitionError):
            store.apply_mail_receipt(self.conn, {
                "source": "vrooli-mail", "kind": "review_submitted",
                "campaign_id": "o14-market-scan-buyers", "lead_id": "O14-001",
                "proposal_id": "p-o14", "draft_id": "d-o14", "draft_revision": "1",
                "submitted_at": store.utcnow(), "receipt_ref": "mail:review:o14",
            })

    def test_metrics_no_sends_and_stop_rule(self):
        out = store.metrics(self.conn)
        self.assertTrue(out["strategies"])
        for row in out["strategies"]:
            self.assertEqual(row["sends"], 0)
            self.assertEqual(row["stop_rule"], "no_sends")
            self.assertIn("unavailable", row["stop_rule_note"])
        # Synthetic test-only rows prove the stop rule denominator behavior.
        self._insert_ready_fixture()
        now = store.utcnow()
        for i in range(30):
            self.conn.execute(
                """INSERT INTO deliveries(command_id, proposal_id, campaign_id, lead_id, draft_revision,
                       state, source_receipt, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?)""",
                (f"cmd-{i}", "p1", "c1", "L1", "3", "delivered", f"receipt-{i}", now, now),
            )
        self.conn.commit()
        row = next(r for r in store.metrics(self.conn)["strategies"] if r["campaign"] == "c1")
        self.assertEqual(row["sends"], 30)
        self.assertEqual(row["stop_rule"], "stop_and_review")


class ReplyRouterTest(TempStoreCase):
    FIXTURES = {
        "positive": "Yes, happy to chat about this.",
        "curious": "Interesting — how does that work?",
        "send_info": "Please send me more info.",
        "price": "How much would this cost?",
        "not_now_dated": "Not now, try me again in March.",
        "not_now_indefinite": "Not now.",
        "no": "Not interested, thanks.",
        "wrong_person": "I'm not the right person for this.",
        "referral": "You should contact Dana at the office.",
        "already_have": "We already have an agency for this.",
        "busy": "Slammed with work right now.",
        "no_mail": "Please don't email me again.",
        "call_requested": "Can we schedule a call tomorrow?",
        "opt_out": "Unsubscribe me.",
        "who_are_you": "Who is this?",
        "how_got_email": "How did you get my email?",
        "after_call": "Thanks for the call today.",
        "proposal_sent": "Here is the proposal for your review.",
        "stall": "Checking back on my last note.",
        "won": "Looks good, let's move forward.",
        "lost": "We're not moving forward, thanks.",
        "reengage": "You mentioned to check back in a few months.",
    }

    def test_all_22_classes(self):
        self.assertEqual(len(self.FIXTURES), 22)
        for cls, text in self.FIXTURES.items():
            with self.subTest(cls=cls):
                got = reply_mod.classify(text)
                self.assertEqual(got["class"], cls, f"{text!r} -> {got}")

    def test_hold_auto_and_quoted_text(self):
        self.assertEqual(reply_mod.classify("Hmm, let me think about it.")["class"], "hold")
        self.assertEqual(reply_mod.classify("Out of office until Monday.")["class"], "hold")
        quoted = "Yes, happy to chat.\n\nOn Mon, Dec 14, 2026 at 9:00 AM Someone <x@example.com> wrote:\n> Unsubscribe me."
        self.assertEqual(reply_mod.classify(quoted)["class"], "positive")
        self.assertEqual(reply_mod.classify("Not interested, and please stop emailing me.")["class"], "opt_out")

    def test_route_dry_run_no_writes(self):
        before_events = self.conn.execute("SELECT COUNT(*) FROM events").fetchone()[0]
        before_drafts = self.conn.execute("SELECT COUNT(*) FROM response_drafts").fetchone()[0]
        result = reply_mod.route_reply(self.conn, "aquila-launch-partners", "AQ-001",
                                       "How much is it?", dry_run=True)
        self.assertEqual(result["classification"]["class"], "price")
        self.assertEqual(result["route"], "branch")
        self.assertIn("no paid placement", result["body"].lower())
        self.assertEqual(self.conn.execute("SELECT COUNT(*) FROM events").fetchone()[0], before_events)
        self.assertEqual(self.conn.execute("SELECT COUNT(*) FROM response_drafts").fetchone()[0], before_drafts)

    def test_route_stages_draft_and_closes_no(self):
        result = reply_mod.route_reply(
            self.conn, "aquila-launch-partners", "AQ-001", "Not interested, thanks.",
            response_dir=self.tmp_path / "responses",
            suppressions_export=self.tmp_path / "suppressions.json",
        )
        self.assertEqual(result["classification"]["class"], "no")
        self.assertEqual(result["phase_after"], "closed")
        state = store.get_state(self.conn, "aquila-launch-partners", "AQ-001")
        self.assertEqual(state["phase"], "closed")
        self.assertEqual(state["last_reply_class"], "no")
        draft = self.conn.execute("SELECT * FROM response_drafts").fetchone()
        self.assertEqual(draft["reply_class"], "no")
        self.assertEqual(draft["state"], "draft_for_operator_review")
        self.assertTrue(pathlib.Path(result["response_file"]).exists())
        # Raw reply text and private content are not stored in the repo event payload.
        payloads = " ".join(r[0] for r in self.conn.execute("SELECT payload_json FROM events").fetchall())
        self.assertNotIn("Not interested", payloads)
        self.assertIn("text_sha256", payloads)

    def test_optout_suppresses_and_held_is_held(self):
        export = self.tmp_path / "suppressions.json"
        result = reply_mod.route_reply(
            self.conn, "aquila-launch-partners", "AQ-001", "Unsubscribe me.",
            response_dir=self.tmp_path / "responses", suppressions_export=export,
        )
        self.assertEqual(result["phase_after"], "suppressed")
        self.assertTrue(store.suppression_matches(self.conn, email="hello@console.dev"))
        self.assertTrue(store.suppression_matches(self.conn, lead_id="AQ-001"))
        self.assertEqual(store.get_state(self.conn, "aquila-launch-partners", "AQ-001")["phase"], "suppressed")
        held = reply_mod.route_reply(
            self.conn, "aquila-launch-partners", "AQ-002", "Hmm, let me think about it.",
            response_dir=self.tmp_path / "responses", suppressions_export=export,
        )
        self.assertEqual(held["classification"]["class"], "hold")
        self.assertFalse(held["response_staged"])
        self.assertEqual(store.get_state(self.conn, "aquila-launch-partners", "AQ-002")["phase"], "held")

    def test_scryr_optout_suppresses_lead_id_only_and_keeps_privacy(self):
        export = self.tmp_path / "suppressions.json"
        result = reply_mod.route_reply(
            self.conn, "scryr-fence-south-jersey", "SJ-CAM-004", "Unsubscribe me.",
            response_dir=self.tmp_path / "responses", suppressions_export=export,
        )
        self.assertEqual(result["phase_after"], "suppressed")
        kinds = {r["kind"] for r in self.conn.execute("SELECT kind FROM suppressions").fetchall()}
        self.assertEqual(kinds, {"lead_id"})
        # SCRYR tokens never render business identity into repo data.
        lead = dict(store.get_lead(self.conn, "scryr-fence-south-jersey", "SJ-CAM-004"))
        body, missing = reply_mod.render_tokens(
            "Hi {{company}} — {{sender_name}}", campaign_id="scryr-fence-south-jersey",
            lead=lead, setup=None,
        )
        self.assertIn("__COMPANY_FROM_PRIVATE_STORE__", body)
        self.assertIn("company", missing)
        # No SCRYR private identity can appear in the rendered response drafts.
        private_path = pathlib.Path.home() / "private" / "scryr" / "prospects" / "outreach-pack-20261215.json"
        if private_path.exists():
            private = json.loads(private_path.read_text())
            drafts = " ".join(r[0] for r in self.conn.execute("SELECT body FROM response_drafts").fetchall())
            for private_lead in private.get("leads", []):
                if private_lead.get("lead_id") == "SJ-CAM-004":
                    self.assertNotIn(private_lead.get("business_name", "").lower(), drafts.lower())
                    self.assertNotIn(private_lead.get("website", "").lower(), drafts.lower())


class PacketGenerationTest(TempStoreCase):
    def test_generate_packet_and_refuse_overwrite(self):
        result = packet_mod.generate_packet(self.conn, "aquila-launch-partners", "AQ-006",
                                            out_root=self.tmp_path / "prepared")
        self.assertEqual(result["rules_status"], "not_ready")
        self.assertIn("operator_setup_incomplete", result["pending"])
        packet_path = pathlib.Path(result["packet_path"])
        self.assertTrue(packet_path.exists())
        draft = json.loads((packet_path.parent / "draft.request.template.json").read_text())
        self.assertEqual(draft["content"]["to"], ["microlaunch@stimpack.io"])
        self.assertIn("MicroLaunch", packet_path.read_text())
        self.assertNotIn("state", draft)
        self.assertNotIn("approval", draft)
        self.assertEqual(draft["content"]["sender"], "__APPROVED_SENDING_ADDRESS__")
        approval = self.conn.execute("SELECT * FROM approvals WHERE proposal_id=?", (result["proposal_id"],)).fetchone()
        self.assertEqual(approval["state"], "prepared_not_submitted")
        self.assertEqual(store.get_state(self.conn, "aquila-launch-partners", "AQ-006")["phase"], "packet_prepared")
        with self.assertRaises(FileExistsError):
            packet_mod.generate_packet(self.conn, "aquila-launch-partners", "AQ-006",
                                       out_root=self.tmp_path / "prepared")
        # Force regeneration keeps the same unsubmitted approval and does not create a second row.
        packet_mod.generate_packet(self.conn, "aquila-launch-partners", "AQ-006",
                                   out_root=self.tmp_path / "prepared", force=True)
        self.assertEqual(self.conn.execute("SELECT COUNT(*) FROM approvals").fetchone()[0], 1)

    def test_suppressed_lead_blocks_packet(self):
        store.add_suppression(self.conn, "lead_id", "AQ-002", "test", export_path=self.tmp_path / "s.json")
        with self.assertRaises(store.StateTransitionError):
            packet_mod.generate_packet(self.conn, "aquila-launch-partners", "AQ-002",
                                       out_root=self.tmp_path / "prepared")

    def test_held_campaign_packet_still_marks_pending(self):
        result = packet_mod.generate_packet(self.conn, "o14-market-scan-buyers", "O14-004",
                                            out_root=self.tmp_path / "prepared")
        self.assertIn("campaign_release_gate", result["pending"])
        self.assertIn("held", result["phase_after"])



class DiscoveryTest(unittest.TestCase):
    def test_url_and_search_parsing(self):
        self.assertEqual(discover_mod.normalize_domain("https://www.Example.com/path"), "example.com")
        self.assertTrue(discover_mod.is_excluded_url("https://www.facebook.com/x", {"facebook.com"}))
        self.assertFalse(discover_mod.is_excluded_url("https://agency.example.org/", {"facebook.com"}))
        rows = discover_mod.parse_search_output({
            "results": [{"url": "https://a.example/", "title": "A", "snippet": "sa"}],
            "brief": {"citations": [{"url": "https://a.example/", "title": "A dup"}, {"url": "https://b.example/", "title": "B"}]},
        })
        self.assertEqual([r["url"] for r in rows], ["https://a.example/", "https://b.example/"])

    def test_extract_facts_and_organization(self):
        html = """<html><head><title>Home - Camden Design Studio</title>
        <meta name="description" content="Brand and web design for small business.">
        <meta property="og:site_name" content="Camden Design Studio - Elevating Your Brand">
        </head><body><form action="/contact"><input type="email"></form>
        <a href="mailto:hello@camdends.com">Email</a> <a href="mailto:you@yourbusiness.com">x</a>
        <p>Philadelphia and South Jersey marketing agency services.</p>
        <script>var x = "hidden@example.com";</script></body></html>"""
        facts = discover_mod.extract_facts(html, "https://www.camdends.com/")
        self.assertEqual(facts["domain"], "camdends.com")
        self.assertEqual(facts["site_name"], "Camden Design Studio - Elevating Your Brand")
        self.assertEqual(facts["public_email"], "hello@camdends.com")
        self.assertTrue(facts["has_form"])
        self.assertNotIn("hidden@example.com", facts["emails"])
        self.assertEqual(discover_mod.infer_organization(facts), "Camden Design Studio")

    def test_score_candidate_and_lead_shape(self):
        facts = {
            "url": "https://newagency.example/", "domain": "newagency.example",
            "title": "New Agency | Philadelphia Web Design",
            "description": "Marketing and web design agency serving small business clients in Philadelphia.",
            "text": "Marketing for small business clients in Philadelphia and South Jersey.",
            "status": 200, "has_form": True, "public_email": "hello@newagency.example", "source_url": "https://newagency.example/",
        }
        score, comps = discover_mod.score_candidate("o14-market-scan-buyers", facts)
        self.assertGreaterEqual(score, 80)
        self.assertEqual(sum(comps.values()), score)
        lead = discover_mod.candidate_to_lead("o14-market-scan-buyers", facts, "O14-999", "2026-12-15", score, comps)
        self.assertEqual(lead["origin"], "public_business")
        self.assertEqual(lead["status"], "prepared_awaiting_offer_release")
        self.assertEqual(lead["public_email"], "hello@newagency.example")
        self.assertNotIn("fit_score", lead.get("gates", {}))
        with self.assertRaises(ValueError):
            discover_mod.candidate_to_lead("scryr-fence-south-jersey", facts, "SJ-999", "2026-12-15", 90, {"x": 90})

    def test_apply_dedupes_and_assigns_sequential_ids(self):
        campaign = {"leads": [{"lead_id": "AQ-017", "url": "https://existing.example/"}], "source_log": []}
        facts_new = {"url": "https://new.example/", "domain": "new.example", "title": "New Dev Newsletter",
                     "description": "Weekly developer newsletter for devtools.", "text": "developer newsletter",
                     "status": 200, "has_form": True, "public_email": "", "source_url": "https://new.example/"}
        facts_dup = {"url": "https://existing.example/", "domain": "existing.example", "title": "Existing",
                     "description": "", "text": "", "status": 200, "has_form": False, "public_email": "", "source_url": ""}
        accepted = [
            {"facts": facts_dup, "score": 90, "components": {"a": 90}, "date": "2026-12-15", "snippet": ""},
            {"facts": facts_new, "score": 90, "components": {"a": 90}, "date": "2026-12-15", "snippet": ""},
        ]
        added = discover_mod.apply_candidates_to_campaign(campaign, "aquila-launch-partners", accepted,
                                                          [{"query": "q", "date": "2026-12-15"}], "receipt.json")
        self.assertEqual([l["lead_id"] for l in added], ["AQ-018"])
        self.assertEqual(len(campaign["leads"]), 2)
        self.assertEqual(campaign["leads"][1]["strategy"], "partner-email")
        self.assertEqual(campaign["source_log"][0]["query"], "q")

    def test_discover_runner_with_fake_search_and_fetch(self):
        with tempfile.TemporaryDirectory() as tmp:
            tmp_path = pathlib.Path(tmp)
            campaign_path = tmp_path / "campaign.json"
            campaign_path.write_text(json.dumps({
                "id": "aquila-launch-partners", "leads": [], "source_log": [],
            }))
            def fake_search(query):
                return {"results": [{"url": "https://newdev.example/", "title": "New Dev Newsletter", "snippet": "dev newsletter"}]}
            def fake_fetch(url):
                return {
                    "url": url, "source_url": url, "domain": "newdev.example",
                    "title": "New Dev Newsletter", "description": "Weekly newsletter for developer tools.",
                    "site_name": "New Dev Newsletter", "text": "developer newsletter devtools",
                    "status": 200, "has_form": True, "public_email": "", "phones": [], "emails": [],
                }
            result = discover_mod.discover(
                "aquila-launch-partners", campaign_path=campaign_path, queries=["q"],
                max_per_query=3, min_score=60, apply=True, out_root=tmp_path / "disc",
                date="2026-12-15", search_fn=fake_search, fetch_fn=fake_fetch,
            )
            self.assertEqual(result["accepted"], 1)
            self.assertEqual(len(result["added"]), 1)
            self.assertEqual(result["added"][0]["lead_id"], "AQ-001")
            receipt = json.loads(pathlib.Path(result["receipt_path"]).read_text())
            self.assertEqual(receipt["external_effects"], "none")
            saved = json.loads(campaign_path.read_text())
            self.assertEqual(saved["leads"][0]["organization"], "New Dev Newsletter")
            self.assertIn("discovery_receipt", saved["source_log"][0])




class DirectoryTest(unittest.TestCase):
    def test_build_directory_public_safe(self):
        campaign = {
            "id": "synthetic-campaign",
            "leads": [
                {"lead_id": "X-1", "organization": "Example Dev Newsletter", "url": "https://news.example/",
                 "strategy": "partner-email", "origin": "public_business", "source_date": "2026-12-15",
                 "source_family": "public page", "notes": "Weekly newsletter. Contact editor@example.com or (856) 555-1212."},
                {"lead_id": "X-2", "organization": "Missing URL", "url": "", "origin": "public_business"},
                {"lead_id": "X-3", "organization": "Private Lead", "url": "https://private.example/",
                 "strategy": "partner-email", "origin": "unknown", "source_date": "2026-12-15"},
            ],
        }
        with tempfile.TemporaryDirectory() as tmp:
            out = pathlib.Path(tmp) / "directory"
            result = directory_mod.build_directory(
                campaign, out, title="Synthetic Directory", subtitle="Test",
                disclosure="Maintained by test; no paid placement.", generated_at="2026-12-15T00:00:00Z",
            )
            self.assertEqual(result["entry_count"], 1)
            self.assertEqual(result["categories"], ["Newsletters & Editorial"])
            html = (out / "index.html").read_text()
            self.assertIn("Synthetic Directory", html)
            self.assertIn("Maintained by test; no paid placement.", html)
            self.assertIn("Last verified 2026-12-15", html)
            self.assertNotIn("editor@example.com", html)
            self.assertNotIn("555-1212", html)
            self.assertNotIn("private.example", html)
            data = json.loads((out / "directory.json").read_text())
            self.assertEqual(data["entry_count"], 1)
            self.assertEqual(data["entries"][0]["name"], "Example Dev Newsletter")
            self.assertNotIn("@example.com", json.dumps(data))

    def test_validate_entries_catches_leaks(self):
        entries = [{"name": "Bad", "url": "https://x.example/", "note": "mail a@b.com",
                    "source_family": "x", "last_verified": "2026-12-15", "category": "c", "route_label": "r"}]
        errors = directory_mod.validate_entries(entries)
        self.assertTrue(any("email-like" in e for e in errors))


class ReviewMiningTest(unittest.TestCase):
    DATASET = outreach.DATA / "review-mining" / "aquila-remote-coding-workspaces" / "observations.json"

    def test_real_dataset_validates_and_reports(self):
        dataset = review_mining_mod.load_dataset(self.DATASET)
        self.assertEqual(review_mining_mod.validate_dataset(dataset), [])
        report = review_mining_mod.build_report(dataset)
        self.assertEqual(report["observation_count"], 18)
        self.assertEqual(report["source_count"], 15)
        self.assertEqual(report["theme_count"], 8)
        self.assertEqual(sum(r["observations"] for r in report["theme_gap_matrix"]), 18)
        self.assertGreaterEqual(len(report["offer_hypotheses"]), 5)
        self.assertTrue(all(h["evidence_count"] >= 1 for h in report["offer_hypotheses"]))
        md = review_mining_mod.render_markdown(report)
        self.assertIn("read before reuse", md.lower())
        self.assertIn("not demand proof", md.lower())
        html = review_mining_mod.render_html(report)
        self.assertIn("Gap matrix", html)
        self.assertNotIn("<script", html.lower())

    def test_invalid_dataset_reports_errors(self):
        dataset = {
            "schema": "vrooli.outreach.review-mining/v1", "project": "x", "title": "x",
            "collected_at": "2026-12-15", "method": "x", "limits": ["x"], "themes": {"t": {"label": "T"}},
            "sources": [{"id": "S1", "url": "https://example.com", "title": "x", "date": "2026-01-01"}],
            "observations": [{"id": "O1", "source_id": "S9", "segment": "s", "theme": "t",
                              "evidence_kind": "public_discussion", "confidence": "medium",
                              "paraphrase": "p", "workaround": "w", "implication": "i"}],
        }
        errors = review_mining_mod.validate_dataset(dataset)
        self.assertTrue(any("unknown source_id" in e for e in errors))
        with self.assertRaises(ValueError):
            review_mining_mod.build_report(dataset)

    def test_html_escaping(self):
        report = {
            "project": "p", "title": "<script>alert(1)</script>", "category": "c", "for_projects": [],
            "collected_at": "2026-12-15", "method": "m", "limits": ["l"],
            "theme_gap_matrix": [], "offer_hypotheses": [], "design_experiments": [],
            "sources": [], "observations": [],
        }
        html = review_mining_mod.render_html(report)
        self.assertNotIn("<script>alert(1)</script>", html)
        self.assertIn("&lt;script&gt;", html)




class CopyReviewTest(unittest.TestCase):
    def _clean_sequence(self):
        nodes = [{
            "id": "P1", "kind": "outbound", "delay_days": 0,
            "subject_options": ["A specific question for {{company}}"],
            "body": "Hi {{first_name}} — does this workflow happen at {{company}}? If not, a one-line no is fine. No leads are promised.",
            "send_guard": "artifact_only; never send",
        }]
        for cls in reply_mod.CLASSES:
            nodes.append({
                "id": f"BR-{cls.upper()}", "kind": "branch", "trigger_class": cls,
                "body": "Thanks — should I close the loop or send one page?",
                "next_state": "qualify", "send_guard": "artifact_only; never send",
            })
        return {
            "schema": "vrooli.outreach.sequence/v1", "id": "clean",
            "footer_requirements": "include sender, address and opt-out", "nodes": nodes,
            "status": "draft_for_operator_review",
        }

    def test_clean_sequence_has_no_errors(self):
        result = copy_review_mod.review_sequence("clean", self._clean_sequence())
        self.assertEqual(result["errors"], 0, result["issues"])
        self.assertEqual(result["branches"], 22)

    def test_flags_slop_claims_length_tokens_branches(self):
        seq = self._clean_sequence()
        seq["nodes"][0]["body"] = "Just checking in — we guarantee results for [company]. " + "word " * 125
        seq["nodes"] = seq["nodes"][:-1]  # drop one branch class
        result = copy_review_mod.review_sequence("bad", seq)
        codes = {(i["code"], i["severity"]) for i in result["issues"]}
        self.assertIn(("slop_phrase", "warn"), codes)
        self.assertIn(("unsupported_claim_needs_review", "warn"), codes)
        self.assertIn(("generic_token", "error"), codes)
        self.assertIn(("over_word_limit", "error"), codes)
        self.assertIn(("missing_branch_classes", "error"), codes)

    def test_real_packs_have_no_copy_errors(self):
        report = copy_review_mod.review_all(outreach.load_campaigns(), outreach.load_sequences())
        self.assertEqual(report["summary"]["errors"], 0)
        self.assertEqual(report["summary"]["campaigns"], 4)
        self.assertEqual(report["summary"]["sequences"], 9)




class ExpansionAssetsTest(unittest.TestCase):
    def test_directory_proof_is_public_safe(self):
        base = outreach.DATA / "proof" / "developer-launch-directory"
        html = (base / "index.html").read_text()
        data = json.loads((base / "directory.json").read_text())
        self.assertEqual(data["status"], "prepared_proof_not_published")
        self.assertGreaterEqual(data["entry_count"], 20)
        self.assertIn("Maintained by Vrooli", html)
        self.assertIn("Last verified", html)
        self.assertNotIn("@", data["entries"][0]["name"])
        for blob in [html, json.dumps(data), (base / "sources.json").read_text()]:
            self.assertIsNone(re.search(r"[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}", blob))

    def test_free_tool_is_browser_only_and_not_live_capture(self):
        html = (outreach.DATA / "proof" / "outreach-readiness-tool" / "index.html").read_text()
        self.assertNotIn("<script src", html.lower())
        self.assertNotIn("fetch(", html)
        self.assertNotIn("XMLHttpRequest", html)
        self.assertIn("Vrooli Mail", html)
        self.assertIn("landing-page-business-suite", html)
        self.assertIn("funnel-builder", html)
        self.assertIn("not connected here", html.lower())
        self.assertIn("No address is collected", html)

    def test_review_mining_report_files_exist(self):
        base = outreach.DATA / "review-mining" / "aquila-remote-coding-workspaces"
        for name in ("report.md", "report.json", "index.html", "observations.json"):
            self.assertTrue((base / name).exists(), name)
        report = json.loads((base / "report.json").read_text())
        self.assertEqual(report["observation_count"], 18)
        self.assertIn("not demand proof", (base / "report.md").read_text().lower())

    def test_discovery_added_real_leads_with_sources(self):
        campaigns = outreach.load_campaigns()
        o14 = campaigns["o14-market-scan-buyers"]
        aquila = campaigns["aquila-launch-partners"]
        self.assertGreaterEqual(len(o14["leads"]), 27)
        self.assertGreaterEqual(len(aquila["leads"]), 20)
        self.assertTrue(any(l.get("lead_id") == "AQ-018" and l.get("strategy") == "directory-launch" for l in aquila["leads"]))
        self.assertTrue(any(l.get("lead_id") == "O14-010" for l in o14["leads"]))
        receipts = list((outreach.DATA / "discovery").glob("*.json"))
        self.assertTrue(any(r.name.startswith("o14-market-scan-buyers-") for r in receipts))
        self.assertTrue(any(r.name.startswith("aquila-launch-partners-") for r in receipts))



if __name__ == "__main__":
    unittest.main()
