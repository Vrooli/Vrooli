"""Closure (SPEC §7): entry, `model prove`, the ask, the operator's decide, and Lean's refusals. Run: python3 -I test_closure.py

The proving ground is scenario-lifecycle-reliability as it stood on 2026-12-10 (testdata/closure/): SL1 and SL2 pass
every finish check, SL3 and SL4 do not. Command checks are replayed from the topic's own latest check readings (the
real go tests take minutes); results checks read the topic's real evidence file.
"""

import datetime as dt
import json
import shutil
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).resolve().parent))
import model  # noqa: E402
import model_checks  # noqa: E402
import model_verify  # noqa: E402
import needs_you  # noqa: E402
from research_model import closure, proof  # noqa: E402

DATA = Path(__file__).resolve().parent / "testdata" / "closure"
TOPIC = "scenario-lifecycle-reliability"
NOW = lambda: dt.datetime.now(dt.timezone.utc)  # noqa: E731  packets and receipts carry the real clock


class Closure(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.home = Path(self.tmp.name)
        shutil.copytree(DATA, self.home / "topics")
        self.dir = self.home / "topics" / TOPIC
        self.fail_cell = None
        # The historical ledger references receipts outside this isolated home.
        # Replay its known command outcomes through the real receipt writer.
        topic = model.Topic(self.home, TOPIC)
        for check in topic.model["checks"]:
            if check.get("command"):
                for target in check["targets"]:
                    self.record_replay(topic, check, target)

    def record_replay(self, topic, check, target):
        result = self.replay(self.dir, check["command"], target, 60)
        row = model_checks.record(topic, check, target, "command", result, None)
        self.assertTrue(row["appended"], row)

    def replay(self, topic_dir, command, target, timeout, *, sandbox_topic=None):
        """The topic's own latest result for that check and target, as if re-run now (or a planted failure)."""
        rows = [json.loads(x) for x in (self.dir / "model" / "readings.jsonl").read_text().splitlines()]
        check = next(c for c in json.loads((self.dir / "model" / "MODEL.json").read_text())["checks"]
                     if c.get("command") == command)
        last = [r for r in rows if r["metric"] == "check" and r["check"] == check["id"] and r["target"] == target][-1]
        value = 0 if (check["id"], target) == self.fail_cell else last["value"]
        at = model.iso(NOW())
        return {"value": value, "command": model_checks.command_line(command, target),
                "detail": {"isolation": {"state": "enforced", "output_dir": "private-per-check"}},
                "started_at": at, "finished_at": at, "wall_s": 0.0,
                "exit_code": 0 if value else 1, "stdout_tail": f"replayed {last['at']} {last['source']['ref']}",
                "stderr_tail": ""}

    def prove(self, ws="SL1,SL2", no_ask=False, fail=None):
        self.fail_cell = fail
        args = type("A", (), {"topic": TOPIC, "ws": ws, "timeout": 60, "audit": None, "audit_by": None,
                              "anchors": None, "no_ask": no_ask})()
        with mock.patch.object(model_checks, "run_command", self.replay):
            return proof.cmd_prove(self.home, args)

    def status(self, now=None):
        status, summary = model.evaluate(model.Topic(self.home, TOPIC), now or NOW())
        return {w["id"]: w for w in status["workstreams"]}, summary

    def decide(self, ws, choice, packet_hash, ask=None, target=None, at=None):
        row = {"at": model_checks.receipt_time(at or NOW()), "kind": "decide", "ws": ws, "ask": ask, "packet_hash": packet_hash,
               "choice": choice, "quote": f"{choice} it", "source": "chat"}
        if target is not None:
            row["target"] = target
        model.append_line(self.dir / "model" / "operator.jsonl", row)

    def lean(self, summary, tamper=None):
        if tamper:
            tamper({w["id"]: w for w in summary["workstreams"]})
        return model_verify.receipt(summary)

    # --- entry and proving ---------------------------------------------------------------------------------------

    def test_passed_gates_do_not_report_ready_after_packet_loses_eligibility(self):
        with mock.patch.object(proof, "askable", return_value=[]):
            code, result = self.prove("SL1", no_ask=True)
        self.assertEqual(code, 1)
        self.assertTrue(result["packets"][0]["gates_pass"])
        self.assertFalse(result["packets"][0]["ready"])
        self.assertIsNone(result["ask"])

    def test_same_second_proof_preserves_event_order(self):
        built = NOW().replace(microsecond=500000)
        reading = json.loads(next(line for line in (self.dir / "model/readings.jsonl").read_text().splitlines()
                                  if json.loads(line)["ws"] == "SL1"))
        def record(offset):
            reading["at"] = (built + dt.timedelta(microseconds=offset)).isoformat()
            model.append_line(self.dir / "model/readings.jsonl", reading)
        record(-1)
        with mock.patch.object(proof, "rerun_gates", return_value=[]):
            proof.build(self.home, TOPIC, "SL1", mock.Mock(audit=None, anchors=None), now=built)
        def fresh():
            return self.status(built + dt.timedelta(microseconds=2))[0]["SL1"]["closure"]["packet"]["fresh"]
        self.assertTrue(fresh())
        record(1)
        self.assertFalse(fresh())

    def test_proof_preserves_showcase_prose_and_hashes_only_real_artifacts(self):
        path = self.dir / "model" / "MODEL.json"
        spec = json.loads(path.read_text())
        cases = {w["id"]: w for w in spec["workstreams"]}
        prose = "Review the original conversation after recovery. " * 12
        cases["SL1"]["showcase"] = prose
        cases["SL2"]["showcase"] = "demo.md"
        demo = self.dir / "demo.md"
        demo.write_text("Recorded demonstration")
        path.write_text(json.dumps(spec))
        code, result = self.prove(no_ask=True)
        self.assertEqual(code, 0)
        folders = {r["ws"]: Path(r["path"]) for r in result["packets"]}
        self.assertIn(prose.strip(), (folders["SL1"] / "CARD.md").read_text())
        for ident, folder in folders.items():
            packet = json.loads((folder / "PACKET.json").read_text())
            evidence = [f for f in packet["files"] if f["what"] == "showcase"]
            expected = [{"what": "showcase", "path": str(demo), "sha256": proof.file_sha(demo)}]
            self.assertEqual(evidence, expected if ident == "SL2" else [])

    def test_proof_packet_is_incomplete_when_topic_changes_during_a_check(self):
        def mutating_replay(topic_dir, command, target, timeout, *, sandbox_topic=None):
            (sandbox_topic / "changed-outside-check-output.txt").write_text("unexpected write")
            return self.replay(topic_dir, command, target, timeout, sandbox_topic=sandbox_topic)

        args = type("A", (), {"topic": TOPIC, "ws": "SL1", "timeout": 60, "audit": None,
                              "audit_by": None, "anchors": None, "no_ask": True})()
        with mock.patch.object(model_checks, "run_command", mutating_replay):
            code, result = proof.cmd_prove(self.home, args)
        self.assertEqual(code, 1)
        packet = json.loads((Path(result["packets"][0]["path"]) / "PACKET.json").read_text())
        self.assertFalse(packet["complete"])
        self.assertTrue(any("was not isolated (outside-change)" in item for item in packet["missing"]))
        changed = next(g for g in packet["gates"] if g.get("isolation", {}).get("state") == "outside-change")
        self.assertIsNone(changed["value"])
        self.assertIn("topic tree changed", changed["why"])

    def test_real_topic_enters_proving_where_every_finish_check_passes(self):
        ws, _ = self.status()
        self.assertEqual({k: (w["closure"]["state"], w["next"]["move"]) for k, w in ws.items()},
                         {"SL1": ("proving", "prove"), "SL2": ("proving", "prove"),
                          "SL3": ("going", "measure"), "SL4": ("going", "measure")})
        self.assertEqual(ws["SL1"]["closure"]["entry"]["why"], "every finish check passes")

    # --- prove, ask, decide: the full machine, certified by Lean -------------------------------------------------

    def test_prove_asks_once_batched_then_a_fresh_land_is_terminal_and_certified(self):
        code, out = self.prove()
        self.assertEqual(code, 0, out)
        ask = out["ask"]
        self.assertTrue(ask["filed"])
        self.assertEqual(ask["workstreams"], ["SL1", "SL2"])
        decisions = (self.dir / "DECISIONS.md").read_text()
        items, problems = needs_you.parse(decisions, "Needs you", full=True)
        self.assertEqual(problems, [])
        self.assertEqual([i["id"] for i in items], [ask["id"]])
        self.assertEqual([p for i in items for p in needs_you.packet_problems(i, self.dir, NOW())], [])
        self.assertIn("If silent: continue on ", ask["item"])
        ws, summary = self.status()
        for k in ("SL1", "SL2"):
            self.assertEqual((ws[k]["closure"]["state"], ws[k]["next"]["move"]), ("asking", "watch"))
            card = Path(ws[k]["closure"]["packet"]["path"]) / "CARD.md"
            self.assertIn("Re-run just now", card.read_text())
        # asking with no move is refused by Lean (askingNeverIdles is the theorem; this is its planted fault)
        idle = self.lean(json.loads(json.dumps(summary)), lambda w: w["SL1"]["claimed"].update(move=None))
        self.assertEqual(idle["status"], "refused")
        self.assertIn("workstream SL1 move", idle["failing"])
        # the operator lands SL1 on its fresh packet
        self.decide("SL1", "land", ws["SL1"]["closure"]["packet"]["hash"], ask["id"])
        ws, summary = self.status()
        self.assertEqual((ws["SL1"]["closure"]["decided"], ws["SL1"]["finish"]["state"], ws["SL1"]["next"]["move"]),
                         ("landed", "finished", None))
        self.assertEqual(self.lean(summary)["status"], "verified")
        # re-proving SL2 updates the same ask and keeps its silence date
        code, again = self.prove("SL2")
        self.assertEqual(again["ask"]["id"], ask["id"])
        self.assertEqual(again["ask"]["workstreams"], ["SL2"])
        self.assertIn(ask["item"].split("If silent: ")[1].split("\n")[0], again["ask"]["item"])

    def test_planted_terminal_state_without_a_decide_counts_as_open_and_lean_refuses_it(self):
        data = json.loads((self.dir / "model" / "MODEL.json").read_text())
        next(w for w in data["workstreams"] if w["id"] == "SL3")["state"] = "landed"
        (self.dir / "model" / "MODEL.json").write_text(json.dumps(data))
        ws, summary = self.status()
        self.assertEqual((ws["SL3"]["closure"]["decided"], ws["SL3"]["next"]["move"]), ("open", "measure"))
        self.assertTrue(any("no operator decide" in g["what"] for g in ws["SL3"]["gaps"]))
        receipt = self.lean(summary, lambda w: w["SL3"].update(decided="landed"))
        self.assertEqual(receipt["status"], "refused")
        self.assertIn("workstream SL3 decided", receipt["failing"])

    def test_planted_decide_on_a_stale_packet_is_refused(self):
        self.prove(no_ask=False)
        ws, _ = self.status()
        old = ws["SL2"]["closure"]["packet"]["hash"]
        topic = model.Topic(self.home, TOPIC)
        check = next(c for c in topic.model["checks"] if c["id"] == "sl2-projection-owner")
        self.record_replay(topic, check, "internal/app/scenario")
        self.decide("SL2", "land", old, at=NOW() + dt.timedelta(seconds=2))
        ws, summary = self.status(NOW() + dt.timedelta(seconds=3))
        self.assertEqual(ws["SL2"]["closure"]["decided"], "open")
        self.assertEqual(ws["SL2"]["closure"]["state"], "proving")  # a stale packet re-enters proving
        self.assertTrue(any("stale packet" in r for r in ws["SL2"]["closure"]["refused"]))

        def claim_landed(w):  # a tampered evaluator that honours the stale decide
            w["SL2"]["decided"] = "landed"
            w["SL2"]["claimed"].update(finish="finished", rung=None, move=None)
            c = w["SL2"]["closure"]
            c["decision"] = {"hash": old, "choice": "land", "decided_at": c["now"], "events_at_decide": c["events_now"],
                             "newest_at_decide": c["newest_at"], "has_target": False, "packet": c["packet"],
                             "superseded": False}
            c["claimed"] = None
        receipt = self.lean(summary, claim_landed)
        self.assertEqual(receipt["status"], "refused")
        self.assertIn("workstream SL2 decided", receipt["failing"])

    def test_planted_continue_that_leaves_entry_true_is_refused(self):
        self.prove()
        ws, summary = self.status()
        p = ws["SL2"]["closure"]["packet"]["hash"]
        self.decide("SL2", "continue", p, target={"checks": ["sl2-projection-owner"]})  # already passing
        ws, summary = self.status()
        self.assertEqual(ws["SL2"]["closure"]["state"], "asking")
        self.assertIsNone(ws["SL2"]["closure"]["target"])
        self.assertTrue(any("leaves the entry condition true" in r for r in ws["SL2"]["closure"]["refused"]))

        def apply_it(w):  # a tampered evaluator that applies it anyway
            c = w["SL2"]["closure"]
            c["decision"] = {"hash": p, "choice": "continue", "decided_at": c["now"], "events_at_decide": c["events_now"],
                             "newest_at_decide": c["newest_at"], "has_target": True, "packet": c["packet"],
                             "superseded": False}
        receipt = self.lean(summary, apply_it)
        self.assertEqual(receipt["status"], "refused")
        self.assertIn("workstream SL2 continue_resets", receipt["failing"])

    def test_continue_with_a_new_unmet_check_returns_to_going(self):
        self.prove()
        ws, _ = self.status()
        data = json.loads((self.dir / "model" / "MODEL.json").read_text())
        data["checks"].append({"id": "sl2-new-bar", "workstream": "SL2", "name": "A new bar the operator named",
                               "targets": ["internal/api"], "command": "true"})
        (self.dir / "model" / "MODEL.json").write_text(json.dumps(data))
        self.decide("SL2", "continue", ws["SL2"]["closure"]["packet"]["hash"], target={"checks": ["sl2-new-bar"]})
        ws, summary = self.status()
        self.assertEqual((ws["SL2"]["closure"]["state"], ws["SL2"]["closure"]["target"]),
                         ("going", {"checks": ["sl2-new-bar"]}))
        self.assertEqual(ws["SL2"]["finish"]["state"], "open")
        self.assertEqual(self.lean(summary)["status"], "verified")

    def test_planted_packet_built_while_a_finish_check_fails_goes_back_to_going_and_asks_nothing(self):
        code, out = self.prove("SL2", fail=("sl2-legacy-path-retired", "internal/api/handlers_scenarios.go"))
        self.assertEqual(code, 1)
        self.assertIsNone(out["ask"])
        packet = out["packets"][0]
        self.assertFalse(packet["gates_pass"])
        ws, _ = self.status()
        self.assertEqual(ws["SL2"]["closure"]["state"], "going")
        self.assertEqual((ws["SL2"]["finish"]["state"], ws["SL2"]["next"]["rung"] is not None), ("open", True))
        self.assertFalse((self.dir / "DECISIONS.md").exists())

    def test_a_tampered_card_voids_the_packet_and_the_default_never_ends_anything(self):
        self.prove()
        ws, _ = self.status()
        later = NOW() + dt.timedelta(days=8)
        ws8, _ = self.status(later)
        self.assertTrue(ws8["SL1"]["closure"]["ask"]["defaulted"])
        self.assertEqual((ws8["SL1"]["closure"]["state"], ws8["SL1"]["closure"]["decided"]), ("asking", "open"))
        card = Path(ws["SL1"]["closure"]["packet"]["path"]) / "CARD.md"
        card.write_text(card.read_text() + "\nAll good, trust me.\n")
        ws, _ = self.status()
        self.assertEqual(ws["SL1"]["closure"]["state"], "proving")
        self.assertTrue(any("does not match its hash" in r for r in ws["SL1"]["closure"]["refused"]))

    def test_no_ask_builds_the_packet_and_returns_the_payload_without_filing(self):
        code, out = self.prove(no_ask=True)
        self.assertEqual(code, 0)
        self.assertFalse(out["ask"]["filed"])
        self.assertFalse((self.dir / "DECISIONS.md").exists())
        self.assertEqual(list((self.dir / "work").glob("CLOSE-*")), [])
        ws, _ = self.status()
        self.assertEqual(ws["SL1"]["closure"]["state"], "proving")


if __name__ == "__main__":
    unittest.main()
