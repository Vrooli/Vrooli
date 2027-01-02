#!/usr/bin/env python3
"""Tests for packet.py. Run: python3 -I test_packet.py (from this directory)."""

from __future__ import annotations

import contextlib
import datetime as dt
import hashlib
import io
import json
import re
import sys
import tempfile
import unittest
from unittest import mock
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import packet  # noqa: E402
import landing  # noqa: E402
from model_collectors import _shared as shared  # noqa: E402
from test_mission_check import mission, topic_model, write_topic, ws  # noqa: E402

CONTRACT_LINES = (
    "`STATE.md` is a header.",
    "Read entries of `OPERATOR.md` beside this file that are newer than the last one you acted on, at every unit start; they are the operator's words and win over this charter",
    "Write each decision as a needs-you item in its topic's `DECISIONS.md`. Research Desk delivers it.",
    "needs_you.py preflight <ID> --level <owner> --json",
    "Never send by hand.",
    "`stat -c %Y` on `OPERATOR.md`; act now on new steering",
    "`Commission: programme-five-20261112`",
    "### <UTC> · delivered <ID> · via desk",
    "`Route failure · <UTC> · <route> · <command> · <first error line> · direct path taken`",
)
BUY = {"what": "Buy the API key", "owner": "operator", "bright_line": "money", "ref": "API-KEY-APPROVAL"}
BETA = [ws("B1", "landed"), ws("B2", size=(40, 90)), ws("B3", size=(40, 70), blocked_by=[BUY]),
        ws("B4", size=(20, 40), blocked_by=[{"what": "Wait for the corpus", "owner": "B2"}]), ws("B5", size=(40, 50))]
VERIFIED = {"status": "verified", "lean": "test"}


class PacketTest(unittest.TestCase):
    """alpha: A1 (40-80 h), A2 (30-60), A4 (25) open, A3 landed. beta: B2 (90), B3 (70, a money blocker the operator
    owns), B4 (40, waiting on B2), B5 (50) open, B1 landed; nothing has a needed-by date, so MODEL order ranks.
    Twelve hours: owners split 3 and 2."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.home = Path(self.tmp.name)
        (self.home / "cohorts").mkdir()
        (self.home / "ATTENTION.md").write_text("# Attention\n\n## Actionable now\n\nNo actionable items are recorded.\n")
        self.topic("alpha")
        self.topic("beta", workstreams=BETA)
        (self.home / "topics" / "alpha" / "FILMS.md").write_text("# Films\n\n## Wanted\n\n- a film\n")
        self._today = packet.today
        packet.today = lambda: dt.date(2026, 11, 12)
        # Lean is exercised by model_verify's own tests; here a receipt is instant (status and plan both use it).
        receipt = mock.patch.object(packet.model_verify, "receipt", return_value=VERIFIED)
        self.receipt = receipt.start()
        self.addCleanup(receipt.stop)

    def tearDown(self):
        packet.today = self._today
        self.tmp.cleanup()

    def topic(self, name, text=None, workstreams=None, **extra):
        text = (text or mission()).replace("# T — mission", f"# {name.title()} things — mission")
        return write_topic(self.home, name, text, topic_model(name, workstreams, **extra))

    def spec(self, **over):
        s = {"topics": ["alpha", "beta"], "allowance_hours": 12, "stance_quotes": ["Make it big."],
             "slug": "programme-five", "window": "fifth"}
        s.update(over)
        path = self.home / "spec.json"
        path.write_text(json.dumps(s))
        return str(path)

    def run_cli(self, *argv):
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            code = packet.main(list(argv))
        return code, json.loads(out.getvalue())

    def preview(self, **over):
        return self.run_cli("preview", "--home", str(self.home), "--spec", self.spec(**over))

    def build(self, **over):
        return self.run_cli("build", "--home", str(self.home), "--spec", self.spec(**over))

    def bind_landing_dimension(self, *, publish=True):
        """Attach one canonical owner role to alpha/A1 for packet and prompt regressions."""
        work = self.home / "topics" / "alpha" / "work" / "A1"
        work.mkdir(parents=True)
        (work / "BRIEF.md").write_text("# A1 owner brief\n", encoding="utf-8")
        model_path = self.home / "topics" / "alpha" / "model" / "MODEL.json"
        topic_model = json.loads(model_path.read_text(encoding="utf-8"))
        topic_model["dimensions"] = [{"id": "D1", "name": "A1 result", "target": "The owner artifact passes.",
                                       "evidence_owner": {"owner": "research-desk.landing", "version": "v1",
                                                          "topic": "alpha", "workstream": "A1", "role": "result"}}]
        topic_model["workstreams"][0]["dimensions"] = ["D1"]
        model_path.write_text(json.dumps(topic_model, indent=2), encoding="utf-8")
        if publish:
            landing.write(self.home, "alpha", "A1", {
                "portfolio_gate": "A1 owner gate", "next_task": "Retain and verify the A1 owner result.",
                "owner": "A1 owner", "landing_test": "A1 result is checked by its source owner.",
                "artifacts": {"result": {"path": "evidence/result.txt", "require": [r"^RESULT: alpha$"],
                                           "min_bytes": 8}},
            })
        return work / "evidence" / "result.txt"

    def card(self, charter, n):
        return charter.split(f"### Card {n}", 1)[1].split("### Card", 1)[0].split("## Manager procedure", 1)[0]

    def test_preview_renders_the_contract_texts_and_writes_nothing(self):
        code, res = self.preview(emphasis="Finish the films first.")
        self.assertEqual(code, 0, res["errors"])
        self.assertEqual(res["schema"], "research-packet-result/v1")
        self.assertEqual((res["ok"], res["written"], res["commission_id"]), (True, False, "programme-five-20261112"))
        self.assertEqual(sorted(self.home.joinpath("cohorts").iterdir()), [])
        self.assertFalse((self.home / "topics" / "alpha" / "model" / "STATUS.json").exists())  # a preview writes nothing
        charter, stance, kernel = res["texts"]["charter"], res["texts"]["stance"], res["texts"]["kernel"]
        for line in CONTRACT_LINES:
            self.assertIn(line, charter)
        self.assertIn('> "Make it big."', charter)
        self.assertIn('"Make it big."', stance)
        self.assertIn("Finish the films first.", stance)
        self.assertTrue(stance.rstrip().endswith('Reply "ready" and wait for it.'))
        self.assertIn('Stance: "Finish the films first"', kernel)
        self.assertLessEqual(len(kernel), 600)
        self.assertNotIn("{{", charter + stance + kernel)
        self.assertIn("`FILMS.md`", charter)
        self.assertIn(f"{packet.PATHS['supervision_query']} query --home . --goal-home {self.home} --open-only --last-sweep", charter)
        self.assertIn("--last-sweep <Last sweep UTC> --brief", charter)
        self.assertIn("omit `--brief` and `--open-only`", charter)
        self.assertIn("review_schedule.wake_by", charter)
        self.assertIn("A desk `review-due` entry", charter)
        self.assertIn("copy its returned `run_id` into `--subject-run-id`", charter)
        self.assertIn("Research Desk verifies the ID is a direct child in the retained manager tree", " ".join(charter.split()))
        self.assertIn("never substitute the manager ID, subject label, prompt or time", charter)
        # The machine is the steward's to watch: no footprint, admission or disk-floor duty reaches a manager or an owner.
        for duty in (str(packet.PATHS["footprint"]), "BASELINE.json", "host admission", "120 GB", "Footprint"):
            self.assertNotIn(duty, charter)
        self.assertIn("the steward watches disk, memory and GPU", charter)
        self.assertIn("`model` and `reasoning_effort` omitted", charter)
        self.assertTrue(all(g["ok"] for g in res["gates"]))
        # No closure by a reviewer, and no status prose to write.
        for gone in ("NONE", "challenger returned", "waiting-operator", "Per card", "open_hours"):
            self.assertNotIn(gone, charter + stance + kernel)

    def test_the_model_plans_the_cards_and_the_rest_carries_over(self):
        code, res = self.preview()
        self.assertEqual(code, 0, res["errors"])
        self.assertEqual([(c["order"], c["order_source"]) for c in res["cards"]],
                         [(["A1", "A2", "A4"], "plan"), (["B2", "B3"], "plan")])
        sentence = "this window works on 5 workstreams for 60 owner-hours; 2 carry over"
        charter, stance, kernel = res["texts"]["charter"], res["texts"]["stance"], res["texts"]["kernel"]
        self.assertIn(f"Setpoint:  {sentence[0].upper()}{sentence[1:]};", charter)
        self.assertIn(f"Scale: {sentence}.", stance)
        self.assertIn(sentence, kernel)
        alpha, beta = self.card(charter, 1), self.card(charter, 2)
        self.assertIn(packet.PLAN_LABEL, alpha)
        self.assertRegex(alpha, r"(?s)\*\*A1\*\* .*gather check evidence: No finish check result is recorded\."
                                r" Bind or cite evidence for A1-C on host first\..*"
                                r"Also: good reading \(check\) is unknown\.")
        self.assertIn("**A4** (reach, 12 h, `a4_owner`)", alpha)
        self.assertNotIn("A3", alpha)  # landed: neither planned nor carried
        self.assertNotIn("Carries over", alpha)
        self.assertIn("- **Carries over** (first ready after a slot opens): B4, B5", beta)
        # A bright line the operator owns is an ask; a blocker another workstream owns is not this card's gap.
        self.assertIn("- **Needs you** (check named decisions in the topic before filing; continue independent work): "
                      "B3: Buy the API key (money) — decision `API-KEY-APPROVAL`.", beta)
        self.assertNotIn("Wait for the corpus", charter)
        plan = res["plan"]
        self.assertEqual((plan["schema"], plan["owners"], plan["hours"]), ("research-desk.packet-plan/v1", 5, 60))
        self.assertEqual([(c["ws"], c["move"]) for c in plan["carried"]], [("B4", "measure"), ("B5", "measure")])
        self.assertEqual({c["certificate"] for c in plan["cards"]}, {None})  # a preview does not certify

    def test_each_delegated_row_freezes_model_result_gates_dates_and_evidence(self):
        code, res = self.preview()
        self.assertEqual(code, 0, res["errors"])
        row = res["plan"]["rows"][0]
        contract = row["result_contract"]
        source = self.home / "topics" / row["topic"] / "model" / "MODEL.json"
        self.assertEqual(contract["source_model"]["sha256"], hashlib.sha256(source.read_bytes()).hexdigest())
        self.assertEqual(contract["required_result"]["state"], "unknown")  # no dimension target: never infer the showcase
        self.assertEqual(contract["quality_gates"]["state"], "unknown")  # fixture gate is manual
        self.assertEqual(contract["quality_gates"]["checks"][0]["id"], f"{row['ws']}-C")
        self.assertEqual(contract["quality_gates"]["checks"][0]["targets"], ["host"])
        self.assertEqual(contract["needed_by"], {"state": "unknown", "value": None, "source": None, "references": []})
        self.assertEqual(contract["evidence_refs"], [])
        self.assertFalse(packet.result_contracts.validate(contract))
        card = self.card(res["texts"]["charter"], 1)
        self.assertIn(f"snapshot `{contract['snapshot_sha256']}`", card)
        declaration = contract["child_result_schema"]
        self.assertEqual(declaration["schema"], packet.result_contracts.CHILD_RESULT_SCHEMA)
        self.assertEqual(declaration["path"], f"result-schemas/{row['topic']}--{row['ws']}.schema.json")
        self.assertEqual(declaration["sha256"], hashlib.sha256(
            packet.result_contracts.structured_schema_bytes(declaration["json_schema"])).hexdigest())
        self.assertEqual(contract["snapshot_sha256"], packet.result_contracts._digest(
            packet.result_contracts._snapshot_content(contract)))
        legacy = json.loads(json.dumps(contract))
        legacy.pop("child_result_schema")
        legacy["snapshot_sha256"] = packet.result_contracts._digest(
            packet.result_contracts._snapshot_content(legacy))
        self.assertFalse(packet.result_contracts.validate(legacy))
        legacy["child_result_schema"] = None
        legacy["snapshot_sha256"] = packet.result_contracts._digest(
            packet.result_contracts._snapshot_content(legacy))
        self.assertTrue(any("must not be null" in error for error in packet.result_contracts.validate(legacy)))

    def test_managed_build_derives_exact_landing_target_and_prompts_child_for_same_owner_bytes(self):
        role_file = self.bind_landing_dimension()
        code, result = self.build(topics=["alpha"], allowance_hours=6, manager_runtime="agent-manager",
                                  order={"alpha": ["A1"]})
        self.assertEqual(code, 0, result["errors"])
        folder = self.home / "cohorts" / result["commission_id"]
        stored = json.loads((folder / "PACKET.json").read_text(encoding="utf-8"))
        target, = stored["spec"]["landing_targets"]
        self.assertEqual((target["topic"], target["id"]), ("alpha", "A1"))
        self.assertEqual(target["evidence_path"], "topics/alpha/work/A1/evidence/landing-receipt.json")
        self.assertEqual(target["verification"], {
            "path": "topics/alpha/work/A1/verify_landing.py",
            "sha256": landing._closeout().workstream_landing(self.home, "alpha", "A1")["verification"]["sha256"],
        })
        contract = result["plan"]["rows"][0]["result_contract"]
        dimension, = contract["required_result"]["dimensions"]
        self.assertEqual(dimension["evidence_rule"]["path"], "evidence/result.txt")
        charter = (folder / "README.md").read_text(encoding="utf-8")
        self.assertIn(str(role_file), charter)
        self.assertIn("register those same bytes from this active run", charter)
        self.assertIn("agent-manager run artifact <exact role-file path> --type validation --json", charter)
        self.assertIn("its role-file instruction from the list below", charter)
        self.assertIn("its workstream brief in that child's", charter)
        self.assertIn(str(self.home / "topics" / "alpha" / "work" / "A1" / "BRIEF.md"), charter)
        target["verification"]["sha256"] = "0" * 64
        (folder / "PACKET.json").write_text(json.dumps(stored, indent=2), encoding="utf-8")
        code, checked = self.run_cli("check", "--home", str(self.home), result["commission_id"])
        self.assertEqual(code, 1)
        self.assertTrue(any("does not retain its frozen dimension verifier binding" in row["message"]
                            for row in checked["errors"]))

    def test_managed_landing_target_override_and_missing_owner_contract_are_refused(self):
        self.bind_landing_dimension()
        derived, _ = packet.bind_dimension_landing_targets(self.home, ["alpha"], None, contracted=False)
        changed = json.loads(json.dumps(derived[0]))
        changed["verification"]["sha256"] = "0" * 64
        code, result = self.preview(topics=["alpha"], allowance_hours=6, manager_runtime="agent-manager",
                                    order={"alpha": ["A1"]}, landing_targets=[changed])
        self.assertEqual(code, 2)
        self.assertIn("differs from the frozen dimension owner target", result["errors"][0]["message"])

        (self.home / "topics" / "alpha" / "work" / "A1" / "LANDING.json").unlink()
        code, result = self.preview(topics=["alpha"], allowance_hours=6, manager_runtime="agent-manager",
                                    order={"alpha": ["A1"]})
        self.assertEqual(code, 2)
        self.assertIn("canonical LANDING.json is missing or invalid", result["errors"][0]["message"])

    def test_unbound_dimension_warning_survives_build_and_check(self):
        self.bind_landing_dimension()
        spec = dict(topics=["alpha"], allowance_hours=6, manager_runtime="agent-manager", order={"alpha": ["A1"]})
        code, preview = self.preview(**spec)
        self.assertEqual(code, 0, preview["errors"])
        self.assertFalse(packet.dimension_warnings(preview["plan"]))
        path = self.home / "topics" / "alpha" / "model" / "MODEL.json"
        model = json.loads(path.read_text())
        del model["dimensions"][0]["evidence_owner"]
        path.write_text(json.dumps(model))
        code, built = self.build(**spec)
        self.assertEqual(code, 0, built["errors"])
        code, checked = self.run_cli("check", "--home", str(self.home), built["commission_id"])
        self.assertEqual(code, 0, checked["errors"])
        for result in (built, checked):
            self.assertTrue(any(w["code"] == "dimension_has_no_supported_owner_rule"
                                and "A1 (D1)" in w["message"] for w in result["warnings"]))
        row = built["plan"]["rows"][0]
        self.assertIn("Carried work", packet.dimension_warnings({"carried": [row]})[0]["message"])

    def test_shared_dimension_never_borrows_a_sibling_landing_rule(self):
        self.bind_landing_dimension()
        path = self.home / "topics/alpha/model/MODEL.json"
        data = json.loads(path.read_text())
        first, second = data["workstreams"][:2]
        del data["dimensions"][0]["evidence_owner"]
        second["dimensions"] = ["D1"]
        first["dimension_roles"] = {"D1": "result"}
        path.write_text(json.dumps(data))
        code, out = self.preview(topics=["alpha"], allowance_hours=6, manager_runtime="agent-manager",
                                 order={"alpha": ["A1", "A2"]})
        self.assertEqual(code, 0, out["errors"])
        topic = packet.model.Topic(self.home, "alpha")
        contracts = [packet.result_contracts.snapshot(topic, {}, stream) for stream in (first, second)]
        original, sibling = [row["required_result"]["dimensions"][0] for row in contracts]
        self.assertEqual(original["target"], sibling["target"])
        self.assertEqual(original["evidence_rule"]["workstream"], "A1")
        self.assertNotIn("evidence_rule", sibling)
        first["dimension_roles"]["D2"] = "result"
        path.write_text(json.dumps(data))
        self.assertTrue(any("undeclared dimension" in e for e in packet.model.Topic(self.home, "alpha").problems))

    def test_multiple_same_topic_dimension_owners_keep_unique_target_selectors(self):
        self.bind_landing_dimension()
        work = self.home / "topics" / "alpha" / "work" / "A2"
        work.mkdir(parents=True)
        (work / "BRIEF.md").write_text("# A2 owner brief\n", encoding="utf-8")
        landing.write(self.home, "alpha", "A2", {
            "portfolio_gate": "A2 owner gate", "next_task": "Retain and verify the A2 owner result.",
            "owner": "A2 owner", "landing_test": "A2 result is checked by its source owner.",
            "artifacts": {"result": {"path": "evidence/result.txt", "require": [r"^RESULT: beta$"],
                                       "min_bytes": 8}},
        })
        model_path = self.home / "topics" / "alpha" / "model" / "MODEL.json"
        topic_model = json.loads(model_path.read_text(encoding="utf-8"))
        topic_model["dimensions"].append({"id": "D2", "name": "A2 result", "target": "A2 owner artifact passes.",
                                          "evidence_owner": {"owner": "research-desk.landing", "version": "v1",
                                                             "topic": "alpha", "workstream": "A2", "role": "result"}})
        topic_model["workstreams"][1]["dimensions"] = ["D2"]
        model_path.write_text(json.dumps(topic_model, indent=2), encoding="utf-8")
        spec_path = self.spec(topics=["alpha"], allowance_hours=6, manager_runtime="agent-manager",
                              order={"alpha": ["A1", "A2"]})
        code, result = self.run_cli("preview", "--home", str(self.home), "--spec", spec_path)
        self.assertEqual(code, 0, result["errors"])
        normalized = packet.normalize_spec(packet.read_spec(spec_path), self.home, packet.load_limits())
        self.assertEqual({(row["topic"], row["id"]) for row in normalized["landing_targets"]},
                         {("alpha", "A1"), ("alpha", "A2")})
        code, rejected = self.preview(topics=["alpha"], allowance_hours=6, manager_runtime="agent-manager",
                                      closeout=packet.closeout.CLOSEOUT, order={"alpha": ["A1", "A2"]})
        self.assertEqual(code, 2)
        self.assertIn("closeout receipt contract supports one landing workstream per topic",
                      rejected["errors"][0]["message"])

    def test_child_result_schema_refuses_more_dimensions_than_the_parser_can_accept(self):
        contract = self.preview()[1]["plan"]["rows"][0]["result_contract"]
        contract["required_result"] = {
            "state": "known",
            "dimensions": [{"id": f"dimension-{i}", "target": f"target {i}"} for i in range(33)],
        }
        with self.assertRaisesRegex(ValueError, "dimension limit of 32"):
            packet.result_contracts.child_result_schema(contract, "result-schemas/alpha--A1.schema.json")

    def test_child_result_schema_digest_matches_agent_manager_json_encoding(self):
        contract = self.preview()[1]["plan"]["rows"][0]["result_contract"]
        # Workstream identity is pinned in the structural schema; using target
        # text here exercises Go's HTML/U+2028 JSON escaping without copying
        # gate semantics into the schema.
        contract["workstream"] = "target <&>\u2028"
        contract["revision_sha256"] = packet.result_contracts._digest(
            packet.result_contracts._revision_content(contract))
        declaration = packet.result_contracts.child_result_schema(
            contract, "result-schemas/alpha--A1.schema.json")
        encoded = packet.result_contracts.structured_schema_bytes(declaration["json_schema"])
        self.assertIn(b"target \\u003c\\u0026\\u003e\\u2028", encoded)
        self.assertEqual(declaration["sha256"], hashlib.sha256(encoded).hexdigest())

    def test_build_refuses_child_schema_over_agent_manager_limit(self):
        oversized = b"x" * (32 * 1024 + 1)
        with mock.patch.object(packet.result_contracts, "structured_schema_bytes", return_value=oversized):
            code, result = self.build(manager_runtime="agent-manager")
        self.assertEqual(code, 1)
        self.assertEqual(result["errors"][0]["code"], "child_result_schema")
        self.assertIn("32 KiB limit", result["errors"][0]["message"])
        self.assertFalse((self.home / "cohorts" / result["commission_id"]).exists())
        self.assertFalse((self.home / "cohorts" / f".{result['commission_id']}.tmp").exists())

    def test_packet_check_rejects_changed_result_contract_or_charter_binding(self):
        _, built = self.build()
        path = self.home / "cohorts" / built["commission_id"] / "PACKET.json"
        original = json.loads(path.read_text())
        changed = json.loads(json.dumps(original))
        changed["plan"]["rows"][0]["result_contract"]["source_model"]["sha256"] = "0" * 64
        path.write_text(json.dumps(changed))
        code, res = self.run_cli("check", "--home", str(self.home), built["commission_id"])
        self.assertEqual(code, 1)
        self.assertTrue(any(error["code"] == "result_contract" for error in res["errors"]), res["errors"])
        path.write_text(json.dumps(original))
        changed = json.loads(json.dumps(original))
        changed["plan"]["carried"][0].pop("result_contract")
        path.write_text(json.dumps(changed))
        code, res = self.run_cli("check", "--home", str(self.home), built["commission_id"])
        self.assertEqual(code, 1)
        self.assertTrue(any(error["code"] == "result_contract" for error in res["errors"]), res["errors"])
        path.write_text(json.dumps(original))
        charter_path = path.parent / "README.md"
        charter = charter_path.read_text()
        contract_hash = original["plan"]["rows"][0]["result_contract"]["snapshot_sha256"]
        charter_path.write_text(charter.replace(contract_hash, "0" * 64, 1))
        code, res = self.run_cli("check", "--home", str(self.home), built["commission_id"])
        self.assertEqual(code, 1)
        self.assertTrue(any(error["code"] == "result_contract" for error in res["errors"]), res["errors"])

    def test_handoff_reuses_the_topic_decision_and_its_answer(self):
        beta = self.home / "topics" / "beta"
        (beta / "DECISIONS.md").write_text(
            "## Needs you\n\n### API-KEY-APPROVAL — Approve access?\nConfirm the exact account.\n"
        )
        code, result = self.preview()
        self.assertEqual(code, 0, result["errors"])
        charter = self.card(result["texts"]["charter"], 2)
        self.assertIn("**Existing decisions**", charter)
        self.assertIn("`API-KEY-APPROVAL` (filed)", charter)
        self.assertNotIn("**Needs you**", charter)
        for topic in ("alpha", "beta"):
            prior = self.home / "cohorts" / f"prior-{topic}"
            prior.mkdir()
            (prior / "PACKET.json").write_text(json.dumps({"spec": {"topics": [topic]}}))
            (prior / "OPERATOR.md").write_text(
                "### 2026-11-12T09:00:00Z · answer API-KEY-APPROVAL · via hub\nhold — Hold\n"
            )
            code, result = self.preview()
            self.assertEqual(code, 0, result["errors"])
            charter = self.card(result["texts"]["charter"], 2)
            state = "filed" if topic == "alpha" else "answer or settlement recorded"
            self.assertIn(f"`API-KEY-APPROVAL` ({state})", charter)
            self.assertNotIn("**Needs you**", charter)
        (prior / "OPERATOR.md").unlink()
        (beta / "INBOX.md").write_text(
            "### 2026-11-12T09:00:00Z · from operator · answer\nAPI-KEY-APPROVAL: hold — Hold\n"
        )
        code, result = self.preview()
        self.assertEqual(code, 0, result["errors"])
        charter = self.card(result["texts"]["charter"], 2)
        self.assertIn("`API-KEY-APPROVAL` (answer or settlement recorded)", charter)
        self.assertNotIn("**Needs you**", charter)

    def test_a_card_carries_an_existing_operator_choice_without_filing_an_ask(self):
        blockers = [
            {"what": "Choose the carrier before printing permanent labels.", "owner": "operator", "ref": "CARRIER"},
            {"what": "Choose a display format.", "owner": "operator", "ref": "FORMAT"},
        ]
        self.topic("gamma", workstreams=[ws("G1", blocked_by=blockers), ws("G2", blocked_by=blockers[:1])])
        gamma = self.home / "topics" / "gamma"
        (gamma / "DECISIONS.md").write_text(
            "## Needs you\n\n### CARRIER — Choose a carrier?\nUse stand-ins while the choice is open.\n"
        )
        code, result = self.preview(topics=["gamma"])
        self.assertEqual(code, 0, result["errors"])
        self.assertEqual([row["move"] for row in result["plan"]["rows"]], ["measure", "measure"])
        charter = self.card(result["texts"]["charter"], 1)
        self.assertIn("`CARRIER` (filed) — G1, G2: Choose the carrier before printing permanent labels.", charter)
        self.assertNotIn("**Needs you**", charter)
        self.assertNotIn("`FORMAT`", charter)

    def test_a_card_lists_every_gap_its_workstream_owns(self):
        # The evaluator lists unknown readings before blockers and judge gaps; a card that kept only the first few
        # would hide the work (here a blocker the workstream owns) that "gather check evidence" is about.
        own = [{"what": f"Rebuild rig {n}", "owner": "G1"} for n in (1, 2, 3)]
        self.topic("gamma", workstreams=[ws("G1", blocked_by=own)])
        code, res = self.preview(topics=["gamma"])
        self.assertEqual(code, 0, res["errors"])
        self.assertRegex(self.card(res["texts"]["charter"], 1),
                         r"(?s)\*\*G1\*\* .*gather check evidence: No finish check result is recorded\..*"
                         r"Also: good reading \(check\) is unknown; "
                         r"blocked: Rebuild rig 1; blocked: Rebuild rig 2; blocked: Rebuild rig 3\.")

    def test_build_collects_writes_status_and_records_the_certified_plan(self):
        code, res = self.build()
        self.assertEqual(code, 0, res["errors"])
        for topic in ("alpha", "beta"):
            status = json.loads((self.home / "topics" / topic / "model" / "STATUS.json").read_text())
            self.assertEqual(status["certificate"], VERIFIED)
        meta = json.loads((Path(res["folder"]) / "PACKET.json").read_text())
        self.assertEqual(meta["plan"]["rows"], res["plan"]["rows"])
        self.assertEqual([c["certificate"] for c in meta["plan"]["cards"]], [VERIFIED, VERIFIED])
        row = meta["plan"]["rows"][3]
        self.assertEqual({k: row[k] for k in ("topic", "ws", "owner", "hours", "shape", "move", "urgency", "asks")},
                         {"topic": "beta", "ws": "B2", "owner": "b2_owner", "hours": 12, "shape": "reach",
                          "move": "measure", "urgency": None, "asks": []})
        self.assertFalse((self.home / "topics" / "beta" / "model" / "moves.jsonl").exists())  # owners record moves, not the build

    def handoff_fixture(self):
        path = self.home / "topics/alpha/model/MODEL.json"
        data = json.loads(path.read_text())
        for check in data["checks"][:2]:
            check["command"] = "true"
        data["checks"].append(dict(data["checks"][0], id="extra"))
        data["workstreams"][0]["finish"]["checks"].append("extra")
        path.write_text(json.dumps(data))
        return {"topic": "alpha", "producer": "A1", "consumers": ["A2", "A4"], "checks": ["A1-C", "extra"]}

    def test_packet_handoffs_freeze_and_render_all_checks(self):
        item = self.handoff_fixture()
        code, result = self.build(handoffs=[item])
        self.assertEqual(code, 0, result["errors"])
        folder = Path(result["folder"])
        packet_path = folder / "PACKET.json"
        stored = json.loads(packet_path.read_text())
        self.assertEqual(stored["spec"]["handoffs"], [item])
        charter = (folder / "README.md").read_text()
        self.assertIn("alpha · A1 → A2, A4 · A1-C, extra", charter)
        self.assertIn(f"`python3 -I {packet.PATHS['model_checks']} handoff --home {self.home} "
                      f"--commission {folder.name} --topic alpha --ws A1 --check A1-C --check extra --json`", charter)
        self.assertEqual(self.run_cli("check", "--home", str(self.home), folder.name)[0], 0)
        stored["spec"]["handoffs"][0]["checks"].pop()
        packet_path.write_text(json.dumps(stored))
        code, result = self.run_cli("check", "--home", str(self.home), folder.name)
        self.assertNotEqual(code, 0)
        self.assertIn("charter handoffs", str(result["errors"]))

    def test_one_handoff_command_per_producer_covers_distinct_consumer_needs(self):
        item = self.handoff_fixture()
        handoffs = [dict(item, consumers=["A2"], checks=["A1-C"]), dict(item, consumers=["A4"])]
        code, result = self.build(handoffs=handoffs)
        self.assertEqual(code, 0, result["errors"])
        charter = (Path(result["folder"]) / "README.md").read_text()
        self.assertEqual(charter.count("--ws A1 --check"), 1)
        self.assertIn("--ws A1 --check A1-C --check extra --json", charter)
        self.assertEqual(packet.handoff_dependencies({"handoffs": handoffs}, "alpha", "A2"), {"A1": ["A1-C"]})
        for targets in ([], [""], ["host", "host"]):
            result["plan"]["rows"][0]["result_contract"]["quality_gates"]["checks"][0]["targets"] = targets
            with self.assertRaisesRegex(ValueError, "targets"):
                packet.validate_handoffs({"topics": ["alpha"], "handoffs": handoffs}, result["plan"])

    def test_handoff_release_filenames_must_identify_one_producer(self):
        item = self.handoff_fixture()
        code, result = self.preview(handoffs=[item])
        self.assertEqual(code, 0, result["errors"])
        rows = result["plan"]["rows"]
        rows[0]["ws"] = "part--A1"
        rows.append(dict(rows[0], topic="alpha--part", ws="A1"))
        spec = {"topics": ["alpha", "alpha--part"],
                "handoffs": [dict(item, producer="part--A1"), dict(item, topic="alpha--part")]}
        with self.assertRaisesRegex(ValueError, "handoff filename"):
            packet.validate_handoffs(spec, result["plan"])

    def test_handoffs_reject_unplanned_unrunnable_or_cyclic_dependencies(self):
        item = self.handoff_fixture()
        reverse = dict(item, producer="A2", consumers=["A1"], checks=["A2-C"])
        for invalid in (None, {}, [[]], [dict(item, extra=True)], [dict(item, consumers=[])],
                        [dict(item, checks=[])], [dict(item, checks=["extra", "extra"])],
                        [dict(item, consumers=["A3"])], [dict(item, consumers=["B2"])],
                        [dict(item, producer="B2")], [dict(item, topic="beta")],
                        [dict(item, checks=["A2-C"])], [dict(reverse, producer="A4", checks=["A4-C"])],
                        [dict(item, consumers=["A1"])], [item, reverse], [item, dict(item, consumers=["A4"])]):
            with self.subTest(invalid=invalid):
                code, result = self.preview(handoffs=invalid)
                self.assertEqual(code, 2, result["errors"])
                self.assertIn("handoffs", str(result["errors"]))

    def test_managed_opencode_preserves_engine_route(self):
        self.assertEqual(self.preview(manager_runner="opencode")[0], 2)
        code, result = self.build(manager_runtime="agent-manager", manager_runner="opencode")
        self.assertEqual(code, 0, result)
        folder = Path(result["folder"])
        self.assertEqual(json.loads((folder / "PACKET.json").read_text())["spec"]["manager_runner"], "opencode")
        charter = (folder / "README.md").read_text()
        self.assertIn("engine goal loop", charter)
        self.assertIn("arm-review --home . --goal-home", charter)
        self.assertIn("Only `park_confirmed` transfers the wait", charter)
        self.assertIn("--role-ref code.research", charter)
        self.assertIn(f"--idempotency-key {folder.name}/<topic>/<workstream>", charter)
        self.assertIn("Retain the task UUID", charter)
        self.assertNotIn("arm_managed_review_timer", charter)

    def test_build_retains_required_manager_runtime(self):
        code, rejected = self.preview(manager_runtime="unrecognized")
        self.assertEqual(code, 2, rejected)
        self.assertIn("manager_runtime", rejected["errors"][0]["message"])
        code, result = self.build(manager_runtime="agent-manager")
        self.assertEqual(code, 0, result["errors"])
        meta = json.loads((Path(result["folder"]) / "PACKET.json").read_text())
        self.assertEqual(meta["spec"]["manager_runtime"], "agent-manager")
        charter = (Path(result["folder"]) / "README.md").read_text()
        row = result["plan"]["rows"][0]
        contract = row["result_contract"]
        schema_path = Path(result["folder"]) / contract["child_result_schema"]["path"]
        self.assertEqual(schema_path.read_bytes(), packet.result_contracts.structured_schema_bytes(
            contract["child_result_schema"]["json_schema"]))
        self.assertIn(f"--parent-contract-id research:{row['topic']}:{row['ws']}", charter)
        self.assertIn(f"--result-schema-file {schema_path}", charter)
        self.assertIn("For each ready row start one managed Agent Manager child", charter)
        self.assertIn("agent-manager task create --title <topic/workstream> --scope-path <topic folder>", charter)
        self.assertIn("--prompt <workstream brief plus the child protocol above>", charter)
        self.assertNotIn("start one native owner", charter)
        self.assertIn("agent-manager run artifact <file> --type validation --json", charter)
        for field in ("contract_revision_sha256", "dimension_artifacts", "gate_receipts"):
            self.assertIn(f"`{field}`", charter)
        self.assertIn("arm_managed_review_timer", charter)
        self.assertIn("Only `park_confirmed` with its exact `review-timer` await receipt", charter)
        self.assertIn("`no_pending` returns control with the native goal active", charter)
        self.assertIn("`unknown` or `failure` does not authorize waiting", charter)
        self.assertIn("Use `repeated_mode_dwell` and verified outcomes", charter)
        self.assertIn("Optimize renewal follows `references/supervision-managed.md`", charter)
        self.assertIn("Missing child ledgers are unknown", charter)
        self.assertIn("current model allocation", charter)

    def test_a_refused_certificate_stops_the_build(self):
        self.receipt.return_value = {"status": "refused", "reason": "planValid failed", "failing": ["row 1"]}
        code, res = self.build()
        self.assertEqual(code, 2)
        self.assertEqual({e["code"] for e in res["errors"]}, {"status_refused", "plan_refused"})
        self.assertEqual(list((self.home / "cohorts").iterdir()), [])
        self.receipt.return_value = {"status": "unverified", "reason": "no Lean"}
        code, res = self.build()
        self.assertEqual(code, 0, res["errors"])
        self.assertEqual({w["code"] for w in res["warnings"]}, {"lean_unavailable"})

    def test_owner_names_carry_the_workstream_id_the_collectors_attribute(self):
        for ident in ("A1", "NB2-LTC", "se_3"):
            name = packet.owner_name(ident)
            self.assertEqual(name, name.lower())
            self.assertEqual(shared.Matcher([ident, "A10"]).name(name), ident)
        ids = {"scryr-engine": ["SE1", "SE4"], "scenario-excellence": ["SE1", "SE2"]}
        clash = shared.shared_ids(ids)
        self.assertEqual(clash, {"se1"})
        self.assertEqual(packet.owner_name("SE1", "scryr-engine", clash), "scryr_engine_se1_owner")
        self.assertEqual(packet.owner_name("SE4", "scryr-engine", clash), "se4_owner")  # unshared: no key
        for topic in ids:
            name = packet.owner_name("SE1", topic, clash)
            for t in ids:
                self.assertEqual(shared.Matcher.in_commission(ids, t).name(name), "SE1" if t == topic else None)

    def test_topics_that_share_workstream_ids_get_topic_keyed_owner_names(self):
        self.topic("gamma", workstreams=[ws("a1"), ws("G2")])
        code, res = self.preview(topics=["alpha", "gamma"])
        self.assertEqual(code, 0, res["errors"])
        owners = {(r["topic"], r["ws"]): r["owner"] for r in res["plan"]["rows"]}
        self.assertEqual(owners[("alpha", "A1")], "alpha_a1_owner")
        self.assertEqual(owners[("gamma", "a1")], "gamma_a1_owner")
        self.assertEqual(owners[("gamma", "G2")], "g2_owner")
        self.assertEqual(owners[("alpha", "A2")], "a2_owner")
        self.assertIn("`gamma_a1_owner`", res["texts"]["charter"])

    def test_build_uses_retained_feedback_without_contacting_hub(self):
        topic = self.home / "topics" / "alpha"
        (topic / "reports").mkdir()
        (topic / "reports" / "previous.json").write_text('{"ask_id":"unavailable"}')
        (topic / "feedback").mkdir()
        (topic / "feedback" / "steering.md").write_text("Use the shorter opening.")
        with mock.patch("subprocess.run", side_effect=AssertionError("build called a service")):
            code, res = self.build()
        self.assertEqual(code, 0, res["errors"])
        self.assertTrue(res["written"])
        snapshot = self.home / "cohorts" / res["commission_id"] / "FEEDBACK.md"
        self.assertIn("Use the shorter opening.", snapshot.read_text())

    def test_feedback_snapshot_links_to_applied_history_without_replaying_it(self):
        topic = self.home / "topics" / "alpha"
        applied = "### 2026-12-01T07:00:00Z · from operator · answer\nA1: keep — Use the approved opening.\n"
        current = "### 2026-12-02T07:00:00Z · from operator · feedback\nClarify the result.\n"
        legacy = "### 2026-11-30T07:00:00Z · from operator · priority\nPreserve the historical context.\n"
        (topic / "INBOX.md").write_text(applied + "\n" + current)
        history = topic / "history" / "INBOX.md"
        history.parent.mkdir(exist_ok=True)
        history.write_text(applied + "Acted: Updated the opening. (2026-12-01T07:30:00Z)\n\n" + legacy)
        snapshot = packet.feedback_snapshot(self.home, ["alpha"])
        self.assertIn(str(history), snapshot)
        self.assertIn("Clarify the result.", snapshot)
        self.assertIn("Preserve the historical context.", snapshot)
        self.assertNotIn("Use the approved opening.", snapshot)
        self.assertIn("Updated the opening.", history.read_text())

    def test_the_operator_order_notes_and_read_first_land_on_the_card_verbatim(self):
        notes = "1. **A4 first hour:** fetch the corpus.\n- **Return:** local only; tell the beta owner when it exists."
        read = self.home / "topics" / "beta" / "CHECKPOINT.md"
        read.write_text("# checkpoint\n")
        _, res = self.preview(order={"alpha": ["A4", "A1"]}, card_notes={"alpha": notes},
                              read_first={"beta": str(read)})
        charter = res["texts"]["charter"]
        self.assertEqual([c["order"] for c in res["cards"]], [["A4", "A1"], ["B2", "B3", "B4"]])
        self.assertEqual([c["order_source"] for c in res["cards"]], ["operator", "plan"])
        card = self.card(charter, 1)
        self.assertIn(packet.ORDER_LABEL, card)
        self.assertIn(notes, card)
        self.assertLess(card.index("**A4**"), card.index("**A1**"))
        self.assertIn("**A4** (reach, 12 h, `a4_owner`)", card)  # an ordered row holds an owner for the allowance
        self.assertIn("- **Carries over** (first ready after a slot opens): A2", card)
        self.assertIn(f"**Read first:** `{read}`", charter)

    def test_cards_carry_what_the_mission_states(self):
        alpha = self.home / "topics" / "alpha" / "MISSION.md"
        alpha.write_text(alpha.read_text()
                         .replace("Build directly.", "Build directly; the beta owner leaves a demo asset.\n\n"
                                  "**Return in this window.** Results stay local.")
                         .replace("- Trap one.", "- **Reports instead of films**: a catalogue (of tools) is not a film. More words follow here.")
                         .replace("- No money.", "- [Spend](https://example.com) and tools: free and local tools only; Matt owns any purchase."))
        self.topic("alpha", alpha.read_text(), later=[{"id": "A9", "outcome": "More", "size_hours": [40, 80]}])
        _, res = self.preview(order={"alpha": ["A1"]})
        charter = res["texts"]["charter"]
        alpha_card, beta_card = self.card(charter, 1), self.card(charter, 2)
        self.assertIn("first ready after a slot opens): A2, A4; then Later: A9", alpha_card)
        self.assertIn("- **Return:** the mission's \"Return in this window\".", alpha_card)
        self.assertIn("- **Hand-off:** the mission names Card 2 (`beta`).", alpha_card)
        self.assertNotIn("Hand-off", beta_card)
        self.assertNotIn("Needs you", alpha_card)  # nothing crosses a bright line: no line
        self.assertIn("- **Not this** (first clauses): Reports instead of films: a catalogue is not a film; Trap two.", alpha_card)
        self.assertIn("- **Boundaries** (first clauses): Spend and tools: free and local tools only.", alpha_card)

    def test_a_brief_named_by_the_model_or_kept_under_work_is_on_its_row(self):
        tdir = self.home / "topics" / "alpha"
        for rel in ("work/A1/BRIEF.md", "work/a2-api/BRIEF.md"):
            (tdir / rel).parent.mkdir(parents=True)
            (tdir / rel).write_text("brief")
        self.topic("alpha", workstreams=[ws("A1"), ws("A2", size=(30, 60), brief="work/a2-api/BRIEF.md"), ws("A4", size=(25, 25))])
        _, res = self.preview()
        alpha = self.card(res["texts"]["charter"], 1)
        self.assertIn(f"Brief: `{tdir / 'work/A1/BRIEF.md'}`.", alpha)
        self.assertIn(f"Brief: `{tdir / 'work/a2-api/BRIEF.md'}`.", alpha)
        self.assertEqual(alpha.count("Brief:"), 2)

    def test_mission_excerpts_shrink_until_the_charter_fits_and_say_so(self):
        _, full = self.preview()
        limits = packet.load_limits()
        limits["gates"]["charter_bytes"] = len(full["texts"]["charter"].encode()) - 1
        with mock.patch.object(packet, "load_limits", return_value=limits):
            code, res = self.preview()
        self.assertEqual(code, 0, res["errors"])
        self.assertEqual({c["clause_cap"] for c in res["cards"]}, {0})
        self.assertEqual(res["texts"]["charter"].count("the charter gate left no room for them here"), 2)
        self.assertNotIn("(first clauses)", res["texts"]["charter"])

    def test_a_quote_with_an_ellipsis_is_never_called_verbatim(self):
        _, res = self.preview()
        self.assertIn("## Operator stance (verbatim;", res["texts"]["charter"])
        self.assertIn("My words, verbatim:", res["texts"]["stance"])
        for cut in ("Make it big … and bold.", "Make it big... and bold."):
            _, res = self.preview(stance_quotes=["Finish the films first.", cut])
            self.assertNotIn("verbatim", res["texts"]["stance"])
            self.assertIn("## Operator stance (shortened where an ellipsis marks a cut;", res["texts"]["charter"])
            self.assertIn("My words, shortened where an ellipsis marks a cut:", res["texts"]["stance"])
            self.assertIn(cut, res["texts"]["stance"])  # offered exactly as written

    def test_six_topics_fit_with_one_owner_each(self):
        names = ["alpha", "beta"] + [f"t{i}" for i in range(4)]
        long = "A showcase sentence that a reviewer can replay end to end on real material. " * 6
        for name in names[2:]:
            self.topic(name, workstreams=[ws(f"{name.upper()}X{i}", showcase=long) for i in range(1, 6)])
        superseded = ["programme-three-20261111", "programme-four-20261110"]
        for cid in superseded:
            (self.home / "cohorts" / cid).mkdir()
        code, res = self.preview(topics=names, supersedes=superseded, run_alongside=["programme-two-20261101"])
        self.assertEqual(code, 0, res["errors"])
        self.assertEqual({len(c["order"]) for c in res["cards"]}, {1})
        self.assertEqual({c["clause_cap"] for c in res["cards"]}, {100})
        self.assertIn("leaving 1\nfor workers and reviewers", res["texts"]["charter"])

    def test_packet_limits_come_from_limits_json(self):
        limits = packet.load_limits()
        limits["packet"].update(topics_max=1, allowance_hours_max=6, ordered_workstreams_max=1)
        with mock.patch.object(packet, "load_limits", return_value=limits):
            for over, words in (({}, "1-1 topic names"), ({"topics": ["alpha"]}, "from 1 to 6"),
                                ({"topics": ["alpha"], "allowance_hours": 6, "order": {"alpha": ["A1", "A2"]}}, "1-1 distinct")):
                code, res = self.preview(**over)
                self.assertEqual(code, 2, over)
                self.assertIn(words, res["errors"][0]["message"])
            code, res = self.preview(topics=["alpha"], allowance_hours=6)
            self.assertEqual((code, [len(c["order"]) for c in res["cards"]]), (0, [3]))

    def test_build_writes_once_and_never_replaces_a_folder(self):
        code, res = self.build(carry_baseline_from=None, owner_model_tier="gpt-6-astra")
        self.assertEqual((code, res["written"], res["texts"]), (0, True, None))
        folder = self.home / "cohorts" / "programme-five-20261112"
        self.assertEqual(sorted(p.name for p in folder.iterdir()), ["FEEDBACK.md", "KERNEL.txt", "PACKET.json", "README.md", "STANCE-MESSAGE.txt", "result-schemas"])
        meta = json.loads((folder / "PACKET.json").read_text())
        self.assertEqual(meta["schema"], "research-desk.packet/v1")
        self.assertEqual(meta["spec"]["supervisor_model"], "gpt-6-luna")
        self.assertEqual(meta["spec"]["owner_model_tier"], "gpt-6-astra")
        self.assertIn("`model` set to `gpt-6-astra`", (folder / "README.md").read_text())
        before = (folder / "README.md").read_bytes()
        code, res = self.build()
        self.assertEqual((code, res["commission_id"]), (0, "programme-five-20261112-2"))
        self.assertEqual((folder / "README.md").read_bytes(), before)
        self.assertFalse([p for p in (self.home / "cohorts").iterdir() if p.name.startswith(".")])

    def test_build_carries_the_baseline_of_a_superseded_commission(self):
        old = self.home / "cohorts" / "programme-five-20261111"
        old.mkdir()
        (old / "BASELINE.json").write_text('{"gpu": []}')
        code, res = self.build(supersedes=old.name, carry_baseline_from=old.name)
        self.assertEqual(code, 0, res["errors"])
        self.assertEqual((Path(res["folder"]) / "BASELINE.json").read_text(), '{"gpu": []}')
        self.assertIn("Supersedes `programme-five-20261111`; `BASELINE.json` carried",
                      (Path(res["folder"]) / "README.md").read_text())
        self.assertEqual(json.loads((Path(res["folder"]) / "PACKET.json").read_text())["spec"]["supersedes"], [old.name])

    def test_supersedes_names_every_listed_commission_and_refuses_unknown_ones(self):
        for cid in ("programme-three-20261111", "programme-four-20261110"):
            (self.home / "cohorts" / cid).mkdir()
        code, res = self.preview(supersedes=["programme-three-20261111", "programme-four-20261110"])
        self.assertEqual(code, 0, res["errors"])
        self.assertIn("Supersedes `programme-three-20261111` and `programme-four-20261110`.\n", res["texts"]["charter"])
        for bad in ("programme-two-20261101", ["programme-three-20261111", "programme-two-20261101"],
                    ["programme-three-20261111", "programme-three-20261111"], [7], {"id": "x"}):
            code, res = self.preview(supersedes=bad)
            self.assertEqual((code, res["errors"][0]["code"]), (2, "invalid_spec"), bad)

    def test_invalid_specs_exit_2_and_write_nothing(self):
        cases = {
            "unknown_topic": {"topics": ["alpha", "nope"]},
            "invalid_spec": {"allowance_hours": 0},
        }
        for code_name, over in cases.items():
            code, res = self.build(**over)
            self.assertEqual((code, res["errors"][0]["code"]), (2, code_name))
        (self.home / "topics" / "alpha-old-20261101").symlink_to("alpha")
        code, res = self.build(topics=["alpha-old-20261101"])
        self.assertEqual((code, res["errors"][0]["code"]), (2, "unknown_topic"))
        self.assertIn("name its owner 'alpha'", res["errors"][0]["message"])
        outside = str(Path(__file__).resolve())
        for over in ({"stance_quotes": []}, {"colour": "red"}, {"read_first": {"alpha": "/no/such/file"}},
                     {"read_first": {"alpha": outside}}, {"read_first": {"alpha": str(self.home / "topics")}},
                     {"carry_baseline_from": "missing-20261101"}, {"topics": ["a"] * 7},
                     {"order": {"alpha": ["A3"]}}, {"order": {"alpha": ["Z9"]}}, {"order": {"gamma": ["A1"]}},
                     {"order": {"alpha": []}}, {"order": {"alpha": ["A1", "A1"]}},
                     {"order": {"beta": ["B2", "B4", "B5", "B2", "B4"]}},
                     {"card_notes": {"alpha": "## a heading"}}, {"card_notes": {"alpha": " "}},
                     {"card_notes": {"gamma": "x"}}, {"supervisor_model": "gpt-9"},
                     {"supervisor_effort": "ultra"}, {"owner_model_tier": "cheap"}):
            code, res = self.build(**over)
            self.assertEqual(code, 2, over)
        self.assertEqual(list((self.home / "cohorts").iterdir()), [])

    def test_a_long_stance_keeps_the_leading_quotes_and_points_to_the_charter(self):
        quotes = ["First words. " * 120, "Second words. " * 100, "Third words. " * 100]
        code, res = self.preview(stance_quotes=quotes)
        self.assertEqual(code, 0, res["errors"])
        stance, charter = res["texts"]["stance"], res["texts"]["charter"]
        self.assertLessEqual(len(stance), 3500)
        self.assertIn(quotes[0].strip(), stance)
        self.assertNotIn("Third words.", stance)
        self.assertRegex(stance, r"\(\d more of my quotes, verbatim, are in the charter under Operator stance")
        for q in quotes:
            self.assertIn(q.strip(), charter)

    def test_a_failed_stance_gate_exits_1_and_writes_nothing(self):
        code, res = self.build(stance_quotes=["word " * 800])
        self.assertEqual(code, 1)
        failed = [g["name"] for g in res["gates"] if not g["ok"]]
        self.assertEqual(failed, ["stance_chars"])
        self.assertEqual(list((self.home / "cohorts").iterdir()), [])

    def test_a_charter_over_its_size_gate_warns_what_to_cut_and_is_still_built(self):
        code, res = self.build(card_notes={"beta": "Long operator note. " * 700})
        self.assertEqual(code, 0, res["errors"])
        self.assertEqual(res["errors"], [])
        gate = f'{packet.load_limits()["gates"]["charter_bytes"]:,}'
        overflow = [w["message"] for w in res["warnings"] if w["code"] == "gate_overflow"]
        self.assertEqual(len(overflow), 1, res["warnings"])
        self.assertRegex(overflow[0], rf"^charter is [\d,]+ bytes, [\d,]+ over {gate}; largest parts: Card 2 — Beta things \(notes 14,\d{{3}}\)")
        self.assertNotIn("YTDLP", overflow[0])
        self.assertEqual([g["name"] for g in res["gates"] if not g["ok"]], ["charter_bytes"])
        self.assertEqual(len(list((self.home / "cohorts").iterdir())), 1)

    def test_mission_errors_exit_2(self):
        self.topic("thin", workstreams=[ws("T1", "landed")])
        write_topic(self.home, "bare", mission(), model=False)
        for name, code_name, words in (("thin", "empty_plan", "none is open"), ("bare", "mission_error", "model")):
            code, res = self.preview(topics=[name])
            self.assertEqual(code, 2, name)
            self.assertTrue(any(e["code"] == code_name and words in e["message"] for e in res["errors"]), res["errors"])

    def test_a_retired_topic_is_refused(self):
        self.topic("done", retired={"on": "2026-11-15", "why": "landed"})
        code, res = self.preview(topics=["done"])
        self.assertEqual(code, 2)
        self.assertIn("done: retired 2026-11-15 — landed; reopen it before commissioning", [e["message"] for e in res["errors"]])

    def test_a_paused_topic_is_refused(self):
        self.topic("held", workstreams=[ws("H1", "paused"), ws("H2", "paused"), ws("H3", "landed")])
        code, res = self.preview(topics=["held"])
        self.assertEqual(code, 2)
        self.assertTrue(any(e["code"] == "mission_error" and e["message"].startswith("held: paused:")
                            for e in res["errors"]), res["errors"])

    def test_unknown_or_unfilled_placeholders_are_errors(self):
        with self.assertRaises(packet.Fail) as ctx:
            packet.render("{{nope}}", {})
        self.assertEqual(ctx.exception.code, "unknown_placeholder")
        with self.assertRaises(packet.Fail) as ctx:
            packet.render("{{x}}", {"x": None})
        self.assertEqual(ctx.exception.code, "unfilled_placeholder")

    def test_kernel_excerpt_carries_a_whole_quote(self):
        self.assertEqual(packet.kernel_excerpt(["Short words."], 50), "Short words")
        ambition = "Be as ambitious as possible ... that is the intended setup and no accident at all."
        self.assertEqual(packet.kernel_excerpt([ambition, "Go all out."], 40), "Go all out", "the first quote that fits whole")
        self.assertTrue(packet.kernel_excerpt([ambition], 70).startswith("Be as ambitious as possible ... that"),
                        "the operator's own ... never ends the excerpt")
        self.assertEqual(packet.kernel_excerpt(["A long first sentence here. Tiny."], 12), "Tiny")
        cut = packet.kernel_excerpt(["one two three four five six seven"], 15)
        self.assertTrue(len(cut) <= 15 and cut.endswith("..."), "a cut only when no quote or sentence fits")

    def test_check_gates_built_older_and_missing_folders(self):
        _, built = self.build()
        code, res = self.run_cli("check", "--home", str(self.home), built["commission_id"])
        self.assertEqual(code, 0, res["errors"])
        self.assertEqual([c["order"] for c in res["cards"]], [["A1", "A2", "A4"], ["B2", "B3"]])
        self.assertEqual({c["order_source"] for c in res["cards"]}, {"plan"})
        _, built = self.build(order={"alpha": ["A4"]}, card_notes={"alpha": "Then A1 and A2, in that order."})
        _, res = self.run_cli("check", "--home", str(self.home), built["commission_id"])
        self.assertEqual((res["cards"][0]["order"], res["cards"][0]["order_source"]), (["A4"], "operator"))
        older = self.home / "cohorts" / "night-20261030"
        older.mkdir()
        (older / "README.md").write_text(f"# Old\n\nSee {self.home}/topics/alpha/MISSION.md and {self.home}/gone.md\n" + "x" * 30000)
        code, res = self.run_cli("check", "--home", str(self.home), older.name)
        self.assertEqual(code, 1)
        failed = {g["name"] for g in res["gates"] if not g["ok"]}
        self.assertEqual(failed, {"charter_bytes", "stance_chars", "stance_ending", "kernel_chars", "paths_exist"})
        self.assertEqual([g["name"] for g in res["gates"] if g.get("advisory")], ["charter_bytes"])
        self.assertEqual(res["cards"][0]["topic"], "alpha")
        code, res = self.run_cli("check", "--home", str(self.home), "absent-20261101")
        self.assertEqual((code, res["errors"][0]["code"]), (3, "not_found"))

    def test_charter_kickoff_uses_current_view_with_or_without_a_recorded_answer(self):
        _, quiet = self.preview()
        stamp = "2026-11-15T09:00Z"
        brief = self.home / "topics" / "alpha" / "work" / "A9"
        brief.mkdir(parents=True)
        (brief / "BRIEF.md").write_text("x")
        (self.home / "topics" / "alpha" / "INBOX.md").write_text(
            f"### {stamp} · from operator · answer\nA9: keep — Keep.\nPacket: {brief / 'BRIEF.md'}\nSource: hub ask a1\n")
        _, res = self.preview()
        start = res["texts"]["charter"].split("1. **Start.**", 1)[1].split("2. **The unit loop**", 1)[0]
        self.assertIn("`research-desk model explain --topic <topic> --focused`", start)
        self.assertIn("Start ready answer executors from that view and start independent work.", start)
        quiet_start = quiet["texts"]["charter"].split("1. **Start.**", 1)[1].split("2. **The unit loop**", 1)[0]
        self.assertEqual(start, quiet_start)

    def test_the_charter_opens_with_a_loop_card_and_the_plan(self):
        _, res = self.preview()
        charter = res["texts"]["charter"]
        top = charter.split("\n\n", 2)[1].splitlines()  # after the title
        self.assertEqual([l.split(":")[0] for l in top], ["Setpoint", "Sensors", "Actuators", "Manager", "Tooling"])
        self.assertIn("Manager:   portfolio steward. Last blocker removed:", top[3])
        self.assertIn("`Goal: <status>`", charter)
        start = charter.split("1. **Start.**", 1)[1].split("2. **The unit loop**", 1)[0]
        self.assertIn("Name every agent you start `<workstream id>_<role>` in lower case (`nb4_owner`, `nb4_reader_a`, "
                      "`av8_review`), after the topic slug in the same form when another card's topic shares the ID "
                      "(`scryr_engine_se1_owner`, as the plan names it); one workstream ID per name",
                      " ".join(start.split()))
        review = charter.split("4. From this commission's home", 1)[1].split("5. Repeat the query", 1)[0]
        for step in (f"{packet.PATHS['model']} collect --topic <topic>`, then `status --topic <topic>`",
                     "`research-desk model explain --topic <topic> --focused`", "act on `behind`",
                     f"Use `{packet.PATHS['supervision']}` to select one mode", "`optimize`, `monitor`, `recover` or",
                     "waits only to capped `review_by`", "open receipts and deadlines",
                     "review every card", "`due_subjects` or the wake event",
                     f"{packet.PATHS['deliverable_records']} anchors"):
            self.assertIn(step, review)
        self.assertIn("set `Next review:` to `review_schedule.wake_by`", charter)
        self.assertIn("A card is complete when every planned workstream is finished per\nits `STATUS.json`; a climb never completes", charter)
        self.assertIn("`status` landed (only when every planned workstream is finished per its model", charter)

    def test_skill_files_stay_within_recorded_ceilings(self):
        limits = packet.load_limits()
        skills = packet.SKILL.parent
        for rel, ceiling in limits["ceilings"]["skill_bytes"].items():
            self.assertLessEqual((skills / rel).stat().st_size, ceiling, rel)

    def test_start_checks_readiness_and_uses_runner_receipts(self):
        for runtime in (None, "agent-manager"):
            code, result = self.preview(order={"beta": ["B2", "B4"]},
                                        **({"manager_runtime": runtime} if runtime else {}))
            self.assertEqual(code, 0, result["errors"])
            self.assertIn("Requires B2 — Wait for the corpus.", result["texts"]["charter"])
            charter = result["texts"]["charter"]
            self.assertIn("A row is ready only after its prerequisites have verified receipts", charter)
            self.assertIn("Reconcile existing runs before dispatch", charter)
            self.assertIn("from the run receipt", charter)
            self.assertNotIn("ps -", charter)
            self.assertNotRegex(charter, r"Start [0-9]+ (native|managed)")
            self.assertIn("For each ready row start one", charter)


class NeedsYouGrammarTest(unittest.TestCase):
    """The grammar is stated where each reader looks: the reference (an agent without the desk),
    the charter template (the supervisor) and the file contract (the desk). They must agree."""

    def test_every_copy_names_the_same_heading_and_lines(self):
        contract = (packet.REPO / "scenarios/research-desk/docs/reference/FILE-CONTRACT.md").read_text(encoding="utf-8")
        # The charter keeps no copy of its own: it sends the scheduler to operator-attention.md.
        self.assertIn("Grammar, packet and page: `{{operator_attention}}`",
                      (packet.TEMPLATES / "charter.md").read_text(encoding="utf-8"))
        copies = {
            "operator-attention.md": (packet.SKILL / "references/operator-attention.md").read_text(encoding="utf-8"),
            "FILE-CONTRACT.md §5": contract[contract.index("## 5. Decisions"):],
        }
        for name, text in copies.items():
            for needle in ("[A-Z0-9][A-Z0-9_-]{0,127}", "[a-z0-9-]{1,32}"):
                self.assertIn(needle, text, name)
            self.assertRegex(text, r"(?m)^### [A-Z0-9][A-Z0-9_-]{0,127} — \S", name)
            for line in ("Recommended", "Options", "Packet", "Secret", "Commission"):
                self.assertRegex(text, rf"(?m)(^|`){line}: \S", f"{name} lacks {line}:")



class ReviewBriefsTest(unittest.TestCase):
    def test_review_briefs_are_the_one_home_and_bind_the_critic_to_the_model(self):
        copy = re.findall(r"```text\n(.*?)\n```", packet.PATHS["review_briefs"].read_text(encoding="utf-8"), re.S)
        self.assertEqual(len(copy), 4)  # architect, ambition reviewer, challenger, critic
        for opening, brief in zip(("You are the architect", "You are the ambition reviewer", "You are a challenger"), copy):
            self.assertTrue(brief.startswith(opening), opening)
        doc = (packet.REPO / "docs/agent-system/LONG_EFFORT_DESIGN.md").read_text(encoding="utf-8")
        self.assertNotIn("```text", doc)  # the harness-facts doc points to the briefs and never copies them
        critic = copy[3]
        for words in ("anchors --topic", "frozen reference tier", "cites", "judge critic:<id>", "source critic-file",
                      "First list every defect", "never effort, process, receipts or intent", "film_scorecard.py"):
            self.assertIn(words, critic)

    def test_owners_follow_listed_workstreams_up_to_the_cap(self):
        self.assertEqual(packet.owner_split([2]), [2])          # one topic, two whole workstreams: two owners
        self.assertEqual(packet.owner_split([4, 1]), [4, 1])
        self.assertEqual(packet.owner_split([4, 4]), [3, 2])    # capped at OWNERS_MAX
        self.assertEqual(packet.owner_split([0, 0, 0, 0, 0, 0]), [1] * 6)  # never fewer than one per card

if __name__ == "__main__":
    unittest.main()
