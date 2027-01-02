"""Tests for model.py. Run: python3 -I test_model.py.

The proving ground is the wave-1 topic models in testdata/model/ (books, video, device control, income).
Each test copies them into a temporary research home and evaluates at a fixed moment.
"""

from __future__ import annotations

import datetime as dt
import hashlib
import importlib.util
import io
import json
import os
import shutil
import sys
import tempfile
import unittest
from contextlib import redirect_stderr, redirect_stdout
from pathlib import Path
from unittest import mock

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).resolve().parent))
import model  # noqa: E402
import model_verify  # noqa: E402
import needs_you  # noqa: E402
from model_collectors import failures  # noqa: E402
from research_model import climb, record  # noqa: E402
from research_model.status import pace_text  # noqa: E402
from research_model.schema import schema, validate  # noqa: E402
INBOX_SPEC = importlib.util.spec_from_file_location("research_inbox", Path(__file__).with_name("inbox.py"))
assert INBOX_SPEC and INBOX_SPEC.loader
research_inbox = importlib.util.module_from_spec(INBOX_SPEC)
INBOX_SPEC.loader.exec_module(research_inbox)

DATA = Path(__file__).resolve().parent / "testdata" / "model"
NOW = dt.datetime(2026, 12, 4, 12, 0, tzinfo=dt.timezone.utc)
BOOKS, VIDEO, DEVICES, INCOME = ("niche-book-production", "ai-video-production-and-funnels",
                                 "device-control-and-ambient-devices", "portfolio-income-modeling")


class ModelCase(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.home = Path(self.tmp.name)
        (self.home / "cohorts").mkdir()
        shutil.copytree(DATA, self.home / "topics")

    def folder(self, topic):
        return self.home / "topics" / topic / "model"

    def edit_model(self, topic, change):
        path = self.folder(topic) / "MODEL.json"
        data = json.loads(path.read_text())
        change(data)
        path.write_text(json.dumps(data, indent=2))

    def serve(self, topic, ws_id, needed_by):
        """The workstream serves one plan step, and the steward's card dates that step."""
        ref = f"step:O3:M{''.join(c for c in ws_id if c.isdigit())}"
        self.edit_model(topic, lambda d: next(w for w in d["workstreams"] if w["id"] == ws_id).update(serves=[{"ref": ref}]))
        path = self.folder(topic) / "BUDGET.json"
        card = json.loads(path.read_text()) if path.is_file() else {
            "schema": "research-desk.budget/v2", "as_of": NOW.date().isoformat(), "stale_after_days": 14, "needed_by": [], "limits": []}
        card["needed_by"] = [d for d in card["needed_by"] if d["ref"] != ref] + [{"ref": ref, "date": needed_by, "from": "step wanted date"}]
        path.write_text(json.dumps(card))

    def add_readings(self, topic, *rows):
        with (self.folder(topic) / "readings.jsonl").open("a") as fh:
            for row in rows:
                fh.write((row if isinstance(row, str) else json.dumps(row)) + "\n")

    def status(self, topic, now=NOW):
        topic_obj = model.Topic(self.home, topic)
        self.assertEqual(model.blocking(topic_obj), [])
        return model.evaluate(topic_obj, now)

    def ws(self, topic, ws_id, now=NOW):
        return next(w for w in self.status(topic, now)[0]["workstreams"] if w["id"] == ws_id)

    def make_nb10_behind(self):
        """NB10 projected 2026-12-18 against a needed-by of 2026-12-10."""
        self.serve(BOOKS, "NB10", "2026-12-10")
        self.add_readings(BOOKS, reading("NB10", "agent_h", 10, reading="fast", unit="h", per="window", at="2026-12-03T09:00:00Z"),
                          reading("NB10", "check", 1, check="nb10-creator-export", target="agent-4", at="2026-12-03T10:00:00Z"),
                          reading("NB10", "check", 1, check="nb10-creator-export", target="agent-5", at="2026-12-03T11:00:00Z"))

    def run_main(self, *args):
        out, err = io.StringIO(), io.StringIO()
        with redirect_stdout(out), redirect_stderr(err):
            code = model.main([*args, "--home", str(self.home)])
        return code, out.getvalue(), err.getvalue()


def reading(ws, metric, value, at="2026-12-03T10:00:00Z", reading="good", unit="pass", **extra):
    return {"at": at, "ws": ws, "reading": reading, "metric": metric, "value": value, "unit": unit,
            "source": {"kind": "deliverable-records", "ref": f"deliverable-records:{ws}-{metric}"}, **extra}


class InterventionAssess(ModelCase):
    def test_every_single_condition_fault_selects_its_first_action_and_replays_in_lean(self):
        from research_model.rules import INTERVENTIONS, INTERVENTION_BUCKETS, INTERVENTION_CONDITION, INTERVENTION_SCOPE

        scopes = []
        for rule in INTERVENTIONS:
            bucket = INTERVENTION_CONDITION[rule]
            scopes.append({"id": f"fault-{rule}", "scope": INTERVENTION_SCOPE[rule],
                           "buckets": {name: name == bucket for name in INTERVENTION_BUCKETS}})
        conflict = {name: False for name in INTERVENTION_BUCKETS}
        conflict[INTERVENTION_CONDITION["I4"]] = True
        conflict[INTERVENTION_CONDITION["I3"]] = True
        scopes.append({"id": "item-conflict", "scope": "item", "buckets": conflict})
        facts = model.assess(scopes)
        input_path = Path(self.tmp.name) / "intervention-buckets.json"
        input_path.write_text(json.dumps({"scopes": scopes}))
        code, output, error = self.run_main("assess", "--input", str(input_path), "--json")
        self.assertEqual((code, error), (0, ""), output)
        self.assertEqual(json.loads(output)["matches"], facts)
        for fact, source in zip(facts[:-1], scopes[:-1]):
            with self.subTest(rule=source["id"]):
                self.assertEqual(fact["matches"], [source["id"].removeprefix("fault-")])
                self.assertEqual(fact["selected"], source["id"].removeprefix("fault-"))
                self.assertTrue(fact["action"])
        self.assertEqual(facts[-1]["matches"], ["I4", "I3"])
        self.assertEqual(facts[-1]["selected"], "I4")
        from research_model.rules import INSTRUCTION
        self.assertEqual(facts[-1]["action"], INSTRUCTION["I4"])

        summary = model.evaluate(model.Topic(self.home, BOOKS), NOW)[1]
        summary["interventions"] = facts
        receipt = model_verify.receipt(summary)
        self.assertEqual(receipt["status"], "verified", receipt)
        self.assertIn("interventionTotal", receipt["theorems"])


    def test_bucket_vectors_are_complete_and_scopes_are_unique(self):
        from research_model.rules import INTERVENTION_BUCKETS

        buckets = {name: False for name in INTERVENTION_BUCKETS}
        with self.assertRaisesRegex(ValueError, "every registered boolean condition"):
            model.assess([{"id": "list", "scope": "effort", "buckets": {}}])
        with self.assertRaisesRegex(ValueError, "unique and non-empty"):
            model.assess([{"id": "list", "scope": "effort", "buckets": buckets},
                          {"id": "list", "scope": "effort", "buckets": buckets}])

    def test_lean_rejects_tampered_intervention_output_and_scope(self):
        from research_model.rules import INTERVENTION_BUCKETS, INTERVENTION_CONDITION, INSTRUCTION

        overlap_buckets = {name: False for name in INTERVENTION_BUCKETS}
        overlap_buckets[INTERVENTION_CONDITION["I4"]] = True
        overlap_buckets[INTERVENTION_CONDITION["I3"]] = True
        base = model.assess([{"id": "good-overlap", "scope": "item", "buckets": overlap_buckets}])[0]
        bad_matches = {**base, "id": "bad-matches", "matches": ["I3", "I4"]}
        bad_selected = {**base, "id": "bad-selected", "selected": "I3", "action": INSTRUCTION["I3"]}
        bad_action = {**base, "id": "bad-action", "action": "forged action"}
        bad_buckets = {**base, "id": "bad-buckets", "buckets": base["buckets"][:-1]}
        empty = model.assess([{"id": "empty", "scope": "effort",
                               "buckets": {name: False for name in INTERVENTION_BUCKETS}}])[0]
        bad_scope = {**empty, "id": "bad-scope", "scope": "ws"}

        summary = model.evaluate(model.Topic(self.home, BOOKS), NOW)[1]
        summary["interventions"] = [base, bad_matches, bad_selected, bad_action, bad_buckets, bad_scope]
        receipt = model_verify.receipt(summary)
        self.assertEqual(receipt["status"], "refused", receipt)
        for finding in ("bad-matches matches", "bad-selected selected", "bad-action action",
                        "bad-buckets buckets", "bad-scope scope"):
            self.assertTrue(any(finding in row for row in receipt["failing"]), receipt)


class ChecklistShape(ModelCase):
    def test_twenty_items_are_reported_and_certified_by_phase(self):
        phases = []
        states = ("open", "claimed", "submitted", "done", "blocked")
        for phase in range(4):
            phases.append({"id": f"P{phase + 1}", "gate_passed": True,
                           "items": [{"id": f"SUP-{phase * 5 + i + 1}", "state": states[i]}
                                     for i in range(5)]})
        self.edit_model(BOOKS, lambda data: next(w for w in data["workstreams"] if w["id"] == "NB10").update(
            shape="checklist", checklist={"phases": phases}))
        out_dir = Path(self.tmp.name) / "certified"
        code, output, error = self.run_main("status", "--topic", BOOKS, "--out", str(out_dir))
        self.assertEqual((code, error), (0, ""), output)
        status = json.loads((out_dir / BOOKS / "STATUS.json").read_text())
        self.assertEqual(validate(status, schema()["$defs"]["status"], schema()), [])
        self.assertEqual(status["certificate"]["status"], "verified", status["certificate"])
        workstream = next(w for w in status["workstreams"] if w["id"] == "NB10")
        self.assertEqual([(p["id"], [(i["id"], i["state"]) for i in p["items"]])
                          for p in workstream["checklist"]],
                         [(p["id"], [(i["id"], i["state"]) for i in p["items"]]) for p in phases])
        code, output, error = self.run_main("explain", "--topic", BOOKS, "--json")
        self.assertEqual((code, error), (0, ""), output)
        lines = json.loads(output)["lines"]
        self.assertEqual(sum("NB10 phase " in line for line in lines), 4)


class ProvingGround(ModelCase):
    def test_dimension_accepts_typed_measuring_command_contract_and_rejects_bad_unit(self):
        root = schema()
        definition = root["properties"]["dimensions"]["items"]
        good = {"id": "computed-measures", "name": "Computed delivery measures", "target": "At least 436",
                "unit": "dimensions", "target_expression": {"op": ">=", "value": 436},
                "measuring_command": ["python3", "-I", "measure.py", "--home", "/research"]}
        self.assertEqual(validate(good, definition, root), [])
        bad = dict(good, unit="Dimension Count", target_expression={"op": "~", "value": 436},
                   measuring_command=[])
        errors = validate(bad, definition, root)
        self.assertTrue(any("does not match" in item for item in errors), errors)
        self.assertTrue(any("is not one of" in item for item in errors), errors)
        self.assertTrue(any("needs at least 1 items" in item for item in errors), errors)

    def test_every_wave_one_topic_checks_and_its_status_matches_the_schema(self):
        root = schema()
        for topic in (BOOKS, VIDEO, DEVICES, INCOME):
            with self.subTest(topic=topic):
                self.assertEqual(model.Topic(self.home, topic).problems, [])
                status, summary = self.status(topic)
                self.assertEqual(validate(status, root["$defs"]["status"], root), [])
                self.assertEqual(len(summary["workstreams"]), len(status["workstreams"]))

    def test_a_workstream_blocker_keeps_its_ask_and_bright_line_in_a_status_the_schema_accepts(self):
        blocker = {"what": "Approve the spend", "owner": "operator", "ref": "NB-SPEND-1", "bright_line": "money"}
        self.edit_model(BOOKS, lambda d: d["workstreams"][0].update(blocked_by=[blocker]))
        status, _ = self.status(BOOKS)
        self.assertEqual(status["workstreams"][0]["blocked_by"], [blocker])
        root = schema()
        self.assertEqual(validate(status, root["$defs"]["status"], root), [])

    def test_the_real_wave_one_models_check_and_compute(self):
        """testdata/model-wave1 holds the topics' own MODEL.json files as written on 2026-12-04."""
        with tempfile.TemporaryDirectory() as tmp:
            shutil.copytree(DATA.parent / "model-wave1", Path(tmp) / "topics")
            root = schema()
            for topic in (BOOKS, VIDEO, DEVICES, INCOME):
                with self.subTest(topic=topic):
                    t = model.Topic(Path(tmp), topic)
                    self.assertEqual(t.problems, [])
                    status, _ = model.evaluate(t, NOW)
                    self.assertEqual(validate(status, root["$defs"]["status"], root), [])
                    self.assertTrue(all(w["next"]["move"] in (None, "measure") for w in status["workstreams"]),
                                    "with almost no readings yet, every open workstream fixes its measuring")

    def test_books_rule_outcomes(self):
        status, _ = self.status(BOOKS)
        moves = {w["id"]: (w["next"]["rung"], w["next"]["move"]) for w in status["workstreams"]}
        self.assertEqual(moves, {"NB1": (6, "push"), "NB4": (1, "measure"), "NB7": (1, "measure"), "NB9": (2, "fix"),
                                 "NB10": (2, "fix"), "NB11": (1, "measure"), "NB2": (6, "push"), "NB3": (None, None)})
        nb3 = next(w for w in status["workstreams"] if w["id"] == "NB3")
        self.assertEqual(nb3["finish"], {"state": "finished", "why": "landed before the model"})
        nb11 = next(w for w in status["workstreams"] if w["id"] == "NB11")  # a reach whose checks have no command yet
        self.assertTrue(nb11["next"]["why"].startswith("No finish check result is recorded. Bind or cite evidence for "
                                                       "nb11-briefs-frozen on workplace workbook first."))

    def test_climb_measure_counts_one_calibrated_critic_against_the_current_tier(self):
        nb1 = self.ws(BOOKS, "NB1")
        self.assertEqual(nb1["judge"]["critic"], "critic:nb4-blind")
        self.assertTrue(nb1["judge"]["calibrated"])
        self.assertEqual((nb1["progress"]["wins"], nb1["progress"]["comparisons"]), (1, 2))
        self.assertEqual(nb1["progress"]["win_rate"], 0.5)
        self.assertFalse(nb1["bar_met"], "two comparisons are fewer than the three the bar needs")
        self.assertIsNone(nb1["pace"]["remaining"], "no remaining distance is projected from fewer than 3 comparisons")
        rated = {r["version"]: r for r in nb1["progress"]["rated"]}
        self.assertEqual((rated["nb-print-wrap@v1"]["score"], rated["nb-birding-page@v1"]["publish_as_is"]), (9, False))
        works = {w["work"]: (w["candidate"], w["comparisons"]) for w in nb1["progress"]["works"]}
        self.assertEqual(works, {"nb-print-wrap": ("nb-print-wrap@v3", 2), "nb-birding-page": (None, 0)})
        self.assertEqual(nb1["progress"]["best_work"], "nb-print-wrap")

    def test_recipe_card_uses_the_cheapest_unblocked_measured_route_per_currency(self):
        status, summary = self.status(BOOKS)
        card = status["recipes"][0]
        self.assertEqual(card["route"], {"pictures": "drawn"})
        # base 6% + 32 pages x 0.04% x 3 tries; hours 4.5 + 32 x 0.025 x 3
        self.assertEqual(card["cost"], {"cash_usd": 0, "quota_pct": 9.84})
        self.assertEqual(card["hours"], 6.9)
        self.assertEqual(card["state"], "known")
        self.assertEqual({r["currency"] for r in summary["recipes"]}, {"cash_usd", "quota_pct", "hours"})

    def test_route_figures_are_the_mean_of_fresh_readings_with_seconds_in_hours(self):
        def route(metric, value, at, kind="cheap", unit="%"):
            return {**reading("NB9", metric, value, at=at, reading=kind, unit=unit), "per": "picture",
                    "capability": "pictures", "route": "drawn"}
        self.add_readings(BOOKS, route("quota_pct", 0.08, "2026-12-03T14:00:00Z"),
                          route("quota_pct", 5, "2026-10-01T14:00:00Z"),  # older than 30 days: not averaged
                          route("wall_s", 98, "2026-12-03T14:00:00Z", kind="fast", unit="s"))
        status, _ = self.status(BOOKS)
        drawn = next(r for r in status["capabilities"][0]["routes"] if r["id"] == "drawn")
        self.assertEqual((drawn["cost_per_unit"]["quota_pct"]["value"], drawn["cost_per_unit"]["quota_pct"]["n"]), (0.06, 2))
        # agent_h 0.025 h and wall_s 98 s = 0.027222 h: a 98 s picture never reads as 98 h
        self.assertEqual((drawn["hours_per_unit"]["value"], drawn["hours_per_unit"]["n"], drawn["hours_per_unit"]["unit"]),
                         (round((0.025 + 98 / 3600) / 2, 6), 2, "h"))
        self.assertEqual(status["recipes"][0]["cost"]["quota_pct"], round(6 + 32 * 0.06 * 3, 6))

    def test_a_wall_seconds_reading_is_hours_per_unit_in_hours(self):
        self.add_readings(DEVICES, reading("DC1", "wall_s", 90, reading="fast", unit="s", per="attempt"))
        fast = self.ws(DEVICES, "DC1")["readings"]["fast"]
        self.assertEqual((fast["metric"], fast["value"], fast["unit"]), ("wall_s", 0.025, "h"))

    def test_supervision_readings_belong_to_the_topic(self):
        self.add_readings(BOOKS, reading("_supervision", "agent_h", 3, reading="fast", unit="h", per="window"),
                          reading("_supervision", "record_share", 0.75, reading="sound", unit="share"),
                          reading("_supervision", "tokens", 120000, reading="cheap", unit="tokens"))
        status, _ = self.status(BOOKS)
        self.assertEqual(status["research"]["supervision"], {"hours": 3, "record_share": 0.75})
        self.assertEqual(status["inputs"]["readings_rejected"], 0)
        self.assertIn("unknown workstream _other", model.Topic(self.home, BOOKS).reading_problems(
            reading("_other", "agent_h", 1)))

    def test_a_check_results_rule_is_checked_by_its_tool(self):
        rule = {"files": "results/*.csv", "where": {"device": "<target>"}, "rate": "passed", "min": 0.8,
                "each": "suite", "min_rows": 3, "version_column": "build"}
        self.edit_model(DEVICES, lambda d: d["checks"][0].update(results=rule))
        self.assertEqual(model.Topic(self.home, DEVICES).problems, [])
        self.edit_model(DEVICES, lambda d: d["checks"][0].update(results={"files": "results/*.csv", "rate": "passed"}))
        self.assertTrue(any("a rate rule needs min" in p for p in model.Topic(self.home, DEVICES).problems))
        self.edit_model(DEVICES, lambda d: d["checks"][0].update(results={"files": "x", "column": "ms", "stat": "p99",
                                                                          "below": 5}))
        self.assertTrue(any("stat" in p for p in model.Topic(self.home, DEVICES).problems))

    def test_device_rule_outcomes(self):
        status, _ = self.status(DEVICES)
        got = {w["id"]: (w["next"]["move"], w["finish"]["state"]) for w in status["workstreams"]}
        self.assertEqual(got["DC1"], ("fix", "open"))           # 4 of the last 10 runs failed
        self.assertEqual(got["DC2"], ("prove", "finished"))     # every finish cell passes: closure proves it
        self.assertEqual(got["DC7"], ("cheapen", "open"))       # 0.12% quota per task over its 0.05% limit
        dc7 = next(w for w in status["workstreams"] if w["id"] == "DC7")
        self.assertEqual(dc7["next"]["stopped_by"]["metric"], "quota_pct")

    def test_video_run_and_a_climb_without_instruments(self):
        av13 = self.ws(VIDEO, "AV13")
        self.assertEqual([p["value"] for p in av13["progress"]["periods"]], [2, 4, 4])
        self.assertEqual(av13["progress"]["in_band_periods"], 2)
        self.assertEqual((av13["finish"]["state"], av13["next"]["move"]), ("open", "push"))
        av4 = self.ws(VIDEO, "AV4")
        self.assertEqual((av4["next"]["rung"], av4["next"]["move"]), (1, "measure"))


class Readings(ModelCase):
    def test_mode_dwell_allocation_requires_a_resolvable_hash_bound_source(self):
        evidence = self.home / "evidence" / "mode-dwell.md"
        evidence.parent.mkdir(parents=True)
        evidence.write_text("commissioned per-mode allocation evidence\n", encoding="utf-8")
        digest = hashlib.sha256(evidence.read_bytes()).hexdigest()
        self.edit_model(BOOKS, lambda data: next(w for w in data["workstreams"] if w["id"] == "NB1").update(
            mode_dwell={"seconds": {"optimize": 300}, "basis": "commissioned",
                        "evidence": [{"path": "evidence/mode-dwell.md", "sha256": digest}],
                        "revision": "goal-r1"}))
        topic = model.Topic(self.home, BOOKS)
        self.assertFalse(topic.problems, topic.problems)
        evidence.write_text("changed evidence\n", encoding="utf-8")
        topic = model.Topic(self.home, BOOKS)
        self.assertTrue(any("mode_dwell evidence hash changed" in problem for problem in topic.problems), topic.problems)

    def test_a_stale_required_reading_sends_the_move_to_measure(self):
        later = NOW + dt.timedelta(days=40)
        nb1 = self.ws(BOOKS, "NB1", later)
        self.assertEqual(nb1["readings"]["good"]["state"], "stale")
        self.assertEqual(nb1["next"]["move"], "measure")
        self.assertEqual(nb1["next"]["stopped_by"]["state"], "stale")

    def test_required_readings_follow_the_roles_table(self):
        status, _ = self.status(BOOKS)
        req = {w["id"]: {k: v["required"] for k, v in w["readings"].items()} for w in status["workstreams"]}
        self.assertTrue(all(req["NB1"].values()))
        self.assertEqual(req["NB4"], {"good": True, "cheap": False, "fast": False, "sound": True})
        self.assertEqual(req["NB2"], {"good": True, "cheap": False, "fast": False, "sound": False})
        # NB11 has no recorded hours or measured reading yet: sound interest is not applicable until work starts.
        self.assertEqual(req["NB11"], {"good": True, "cheap": False, "fast": False, "sound": False})
        av11 = self.ws(VIDEO, "AV11")  # a reach workstream whose limits name cash: cost becomes required
        self.assertTrue(av11["readings"]["cheap"]["required"])
        self.assertEqual(av11["next"]["move"], "measure")

    def test_history_rows_are_read_by_the_kernels_event_reader_one_per_newline(self):
        # a line separator (U+2028) inside a JSON string is not a line break: the row stays whole and is read
        row = reading("NB4", "check", 1, check="nb4-seeded-defects", target="picture book")
        row["unit"] = "pass\u2028note"
        self.add_readings(BOOKS, json.dumps(row, ensure_ascii=False))
        topic = model.Topic(self.home, BOOKS)
        self.assertEqual(topic.rejected_readings, 0, topic.problems)
        self.assertIn("pass\u2028note", [r.get("unit") for r in topic.readings])

    def test_planted_reading_with_no_source_is_refused_by_check_and_ignored(self):
        bad = reading("NB4", "check", 1, check="nb4-seeded-defects", target="picture book")
        del bad["source"]
        self.add_readings(BOOKS, bad, "not json")
        code, out, _ = self.run_main("check", "--topic", BOOKS)
        self.assertEqual(code, 1)
        self.assertIn("readings.jsonl:55 ignored", out)
        self.assertIn("missing source", out)
        self.assertIn("readings.jsonl:56 ignored", out)
        status, _ = self.status(BOOKS)
        self.assertEqual(status["inputs"]["readings_rejected"], 2)
        nb4 = next(w for w in status["workstreams"] if w["id"] == "NB4")
        seeded = [c for c in nb4["progress"]["cells"] if c["check"] == "nb4-seeded-defects"]
        self.assertEqual(seeded[0]["state"], "unrun", "the unsourced reading is never used")

    def test_semantic_reading_checks(self):
        topic = model.Topic(self.home, BOOKS)
        self.assertIn("win reading needs critical", topic.reading_problems(
            reading("NB1", "win", 1, version="v", target="bookdash-river", judge="critic:x")))
        self.assertIn("unknown check nope", topic.reading_problems(reading("NB4", "check", 1, check="nope", target="t")))
        self.assertIn("unknown target pixel-phone-other for check dc7-suite-90",
                      model.Topic(self.home, DEVICES).reading_problems(
                          reading("DC7", "check", 1, check="dc7-suite-90", target="pixel-phone-other")))
        self.assertIn("range value must lie between low and high", topic.reading_problems(
            reading("NB2", "range", 5, option="workbooks", low=10, high=20)))
        self.assertIn("unknown workstream NB99", topic.reading_problems(reading("NB99", "count", 1)))

    def test_manual_reading_without_its_file_is_a_gap(self):
        row = reading("NB10", "check", 1, check="nb10-creator-export", target="agent-4")
        row["source"] = {"kind": "manual", "ref": "topics/niche-book-production/missing.md#L3"}
        self.add_readings(BOOKS, row)
        status, _ = self.status(BOOKS)
        self.assertTrue(any("has no source file" in g["what"] for g in status["gaps"]))
        self.assertEqual(status["research"]["manual_share"], round(1 / 55, 6))


class Climb(ModelCase):
    def only_critic(self, critic):
        path = self.folder(BOOKS) / "readings.jsonl"
        rows = [json.loads(x) for x in path.read_text().splitlines()]
        path.write_text("".join(json.dumps(r) + "\n" for r in rows if r.get("judge") in (None, "operator", critic)))

    def test_planted_flattering_critic_is_not_calibrated(self):
        # critic:nb-dec2 scores the operator's 3/10 birding page above his 9/10 print wrap
        self.only_critic("critic:nb-dec2")
        nb1 = self.ws(BOOKS, "NB1")
        self.assertFalse(nb1["judge"]["calibrated"])
        self.assertFalse(nb1["judge"]["agreement"]["order_ok"])
        self.assertEqual((nb1["next"]["move"], nb1["next"]["stopped_by"]["metric"]), ("measure", "calibration"))
        self.assertIsNone(nb1["measure"]["value"], "an uncalibrated critic's wins never become the measure")

    def test_ties_within_half_a_point_accept_either_order(self):
        cal = climb.calibration("critic:a", [
            reading("NB1", "critic_score", 7, judge="operator", version="a", unit="absolute"),
            reading("NB1", "critic_score", 6.6, judge="operator", version="b", unit="absolute"),
            reading("NB1", "critic_score", 2, judge="operator", version="c", unit="absolute"),
            reading("NB1", "critic_score", 6, judge="critic:a", unit="absolute", version="a"),
            reading("NB1", "critic_score", 6.5, judge="critic:a", unit="absolute", version="b"),
            reading("NB1", "critic_score", 3, judge="critic:a", unit="absolute", version="c"),
            reading("NB1", "critic_score", 9, judge="critic:a", unit="absolute", version="ref:peer")], {"peer"})
        self.assertEqual(cal["agreement"], {"pairs": 3, "concordant": 2, "ties": 1, "order_ok": True, "seeded": 0,
                                            "seeded_found": 0, "refs_above": True, "uncited_wins": 0,
                                            "unpublishable_below": True,
                                            "anchors": {"above": 0, "below": 0, "needed": 3, "ordered": True,
                                                        "registered": {"above": 0, "below": 0}}})
        self.assertEqual(cal["basis"], "operator")
        self.assertTrue(cal["calibrated"])

    def test_without_operator_ratings_seeded_defects_never_calibrate_a_craft_critic(self):
        path = self.folder(BOOKS) / "readings.jsonl"
        rows = [json.loads(x) for x in path.read_text().splitlines()]
        path.write_text("".join(json.dumps(r) + "\n" for r in rows if r.get("judge") != "operator"))
        nb1 = self.ws(BOOKS, "NB1")
        self.assertEqual((nb1["judge"]["calibration_basis"], nb1["judge"]["calibrated"]), (None, False))
        self.assertEqual(nb1["next"]["move"], "measure")
        self.assertTrue(any(g["what"].startswith("critic critic:nb4-blind is not calibrated: no basis") for g in nb1["gaps"]))
        seeded = [reading("NB1", "seeded_defect", v, judge="critic:nb4-blind", version="nb-print-wrap@seeded",
                          target=f"defect-{i}", unit="found", at="2026-12-03T12:00:00Z") for i, v in enumerate((1, 1, 0))]
        self.add_readings(BOOKS, *seeded)
        nb1 = self.ws(BOOKS, "NB1")
        self.assertEqual((nb1["judge"]["calibration_basis"], nb1["judge"]["calibrated"]), ("seeded", False),
                         "two of three found is under four fifths")
        self.add_readings(BOOKS, reading("NB1", "seeded_defect", 1, judge="critic:nb4-blind", version="nb-print-wrap@seeded",
                                         target="defect-2", unit="found", at="2026-12-03T12:30:00Z"))
        nb1 = self.ws(BOOKS, "NB1")
        self.assertEqual((nb1["judge"]["calibration_basis"], nb1["judge"]["agreement"]["seeded_found"]), ("seeded", 3),
                         "the later line for defect-2 replaces the miss")
        self.assertFalse(nb1["judge"]["calibrated"], "the critic judges good (craft): seeded defects alone never do")
        self.assertIn("seeded defects cannot calibrate a craft critic", nb1["next"]["why"])

    def test_planted_weak_reference_uncalibrates_unless_the_win_cites_pages(self):
        self.add_readings(BOOKS, reading("NB1", "critic_score", 8.95, judge="critic:nb4-blind", version="nb-print-wrap@v4",
                                         kept=True, unit="absolute", at="2026-12-03T12:00:00Z"))
        nb1 = self.ws(BOOKS, "NB1")
        self.assertFalse(nb1["judge"]["agreement"]["refs_above"], "v4 outscores the 8.8 reference with no cited pages")
        self.assertFalse(nb1["judge"]["calibrated"])
        cited = reading("NB1", "win", 1, judge="critic:nb4-blind", version="nb-print-wrap@v4", target="bookdash-river",
                        critical=0, kept=True, unit="win", at="2026-12-03T12:10:00Z")
        cited["source"]["ref"] = "deliverable-records:nb-print-wrap@v4#page=12-14"
        self.add_readings(BOOKS, cited)
        nb1 = self.ws(BOOKS, "NB1")
        self.assertTrue(nb1["judge"]["agreement"]["refs_above"])
        self.assertTrue(nb1["judge"]["calibrated"])

    def bar(self, value):
        """Set NB1's bar; three blind wins have a Wilson lower bound of 3/6.84 = 0.44."""
        path = self.folder(BOOKS) / "MODEL.json"
        data = json.loads(path.read_text())
        next(w for w in data["workstreams"] if w["id"] == "NB1")["measure"]["target"] = value
        path.write_text(json.dumps(data))

    def three_wins(self, version, at="2026-12-03T13:00:00Z", values=(1, 1, 1)):
        rows = [reading("NB1", "win", v, judge="critic:nb4-blind", version=version, target=t, critical=0, kept=True,
                        unit="win", at=at) for v, t in zip(values, ("bookdash-elephant", "bookdash-river", "bookdash-moon"))]
        for row in rows:
            row["source"]["ref"] = f"deliverable-records:{version}/{row['target']}#p=3-9"
        return rows

    def test_an_uncited_win_or_tie_against_a_reference_uncalibrates_the_critic(self):
        for value in (1, 0.5):
            with self.subTest(value=value):
                self.setUp()
                tie = reading("NB1", "win", value, judge="critic:nb4-blind", version="nb-print-wrap@v3",
                              target="bookdash-moon", critical=0, unit="win", at="2026-12-03T12:00:00Z")
                self.add_readings(BOOKS, tie)
                nb1 = self.ws(BOOKS, "NB1")
                self.assertEqual(nb1["judge"]["agreement"]["uncited_wins"], 1)
                self.assertFalse(nb1["judge"]["calibrated"])

    def test_a_tie_counts_as_half_a_win(self):
        self.add_readings(BOOKS, *self.three_wins("nb-print-wrap@v5", values=(1, 0.5, 0)))
        nb1 = self.ws(BOOKS, "NB1")
        self.assertEqual((nb1["progress"]["candidate"], nb1["progress"]["wins"], nb1["progress"]["win_rate"]),
                         ("nb-print-wrap@v5", 1.5, 0.5))
        self.assertFalse(nb1["bar_met"], "1.5 of 3 meets a 0.5 bar on the point estimate, not on its lower bound")
        self.assertIn("win value must be 1, 0.5 (a tie) or 0",
                      model.Topic(self.home, BOOKS).reading_problems(reading("NB1", "win", 0.7, version="v",
                                                                             target="bookdash-moon", judge="critic:x", critical=0)))

    def test_the_latest_keep_verdict_replaces_an_earlier_one(self):
        self.add_readings(BOOKS, *self.three_wins("nb-print-wrap@v5"))
        self.assertEqual(self.ws(BOOKS, "NB1")["progress"]["candidate"], "nb-print-wrap@v5")
        self.add_readings(BOOKS, reading("NB1", "critic_score", 8.5, judge="critic:nb4-blind", version="nb-print-wrap@v5",
                                         kept=False, unit="score/10", at="2026-12-03T15:00:00Z"))
        nb1 = self.ws(BOOKS, "NB1")
        self.assertEqual(nb1["progress"]["candidate"], "nb-print-wrap@v3", "v5 was later not kept; v3 stays the candidate")
        self.assertFalse(nb1["bar_met"])

    def test_each_work_climbs_on_its_own_candidate(self):
        self.bar(0.4)
        self.add_readings(BOOKS, reading("NB1", "critic_score", 6.0, judge="critic:nb4-blind", version="nb-birding-page@v2",
                                         kept=True, unit="score/10", at="2026-12-03T12:30:00Z"),
                          *self.three_wins("nb-print-wrap@v5", at="2026-12-03T12:00:00Z"))
        nb1 = self.ws(BOOKS, "NB1")
        works = {w["work"]: (w["candidate"], w["comparisons"], w["bar_met"]) for w in nb1["progress"]["works"]}
        self.assertEqual(works, {"nb-print-wrap": ("nb-print-wrap@v5", 3, True),
                                 "nb-birding-page": ("nb-birding-page@v2", 0, False)},
                         "a newer kept birding page does not replace the print wrap's candidate")
        self.assertEqual((nb1["progress"]["best_work"], nb1["measure"]["value"], nb1["next"]["move"]),
                         ("nb-print-wrap", 1, "raise-bar"))

    def test_bar_met_raises_the_bar(self):
        self.add_readings(BOOKS, *self.three_wins("nb-print-wrap@v5"))
        self.assertFalse(self.ws(BOOKS, "NB1")["bar_met"], "3 of 3: the lower bound 0.44 is under the 0.5 bar")
        self.bar(0.4)
        nb1 = self.ws(BOOKS, "NB1")
        self.assertTrue(nb1["bar_met"])
        self.assertEqual((nb1["next"]["move"], nb1["progress"]["win_rate"]), ("raise-bar", 1))

    def test_planted_ready_verdict_on_an_unpublishable_version_is_never_bar_met(self):
        self.add_readings(BOOKS, *self.three_wins("nb-birding-page@v1"))
        status, summary = self.status(BOOKS)
        nb1 = next(w for w in status["workstreams"] if w["id"] == "NB1")
        birding = next(w for w in nb1["progress"]["works"] if w["work"] == "nb-birding-page")
        self.assertEqual((birding["candidate"], birding["comparisons"], birding["bar_met"]), ("nb-birding-page@v1", 3, False))
        self.assertFalse(nb1["bar_met"])
        self.assertFalse(nb1["judge"]["agreement"]["unpublishable_below"], "the critic gave a win to an unpublishable version")
        self.assertEqual(nb1["next"]["move"], "measure")

    def test_comparisons_count_only_the_current_frozen_tier_of_the_lane(self):
        def lanes(d):
            d["references"]["tiers"][0]["lane"] = "picture-book"
            d["references"]["tiers"].append({"tier": 2, "lane": "picture-book", "items": [
                {"id": "candidate-peer", "title": "Not frozen yet"}]})
            d["references"]["tiers"].append({"tier": 1, "lane": "workbook", "frozen_on": "2026-12-03", "frozen_by": "NB4",
                                             "items": [{"id": "globish-g1", "title": "Globish G1"}]})
            d["workstreams"][0]["lane"] = "picture-book"
        self.edit_model(BOOKS, lanes)
        self.add_readings(BOOKS, reading("NB1", "win", 1, judge="critic:nb4-blind", version="nb-print-wrap@v3", target="globish-g1",
                                         critical=0, kept=True, unit="win", at="2026-12-03T12:00:00Z"),
                          reading("NB1", "win", 1, judge="critic:nb4-blind", version="nb-print-wrap@v3", target="candidate-peer",
                                  critical=0, kept=True, unit="win", at="2026-12-03T12:00:00Z"))
        status, _ = self.status(BOOKS)
        nb1 = status["workstreams"][0]
        self.assertEqual((nb1["progress"]["lane"], nb1["progress"]["tier"], nb1["progress"]["comparisons"]),
                         ("picture-book", 0, 2))
        tiers = {(t["lane"], t["tier"]): (t["frozen"], t["current"]) for t in status["tiers"]}
        self.assertEqual(tiers, {("picture-book", 0): (True, True), ("picture-book", 2): (False, False),
                                 ("workbook", 1): (True, True)})

    def test_an_unfrozen_reference_item_without_a_local_copy_warns_without_failing_the_check(self):
        absolute = self.home / "elsewhere" / "candidate"
        absolute.mkdir(parents=True)
        self.edit_model(BOOKS, lambda d: d["references"]["tiers"].append({"tier": 1, "items": [
            {"id": "url-only", "title": "Named by URL only", "url": "https://example.org/book"},
            {"id": "local-folder", "title": "Acquired folder", "path": str(absolute)}]}))
        code, out, _ = self.run_main("check", "--topic", BOOKS)
        self.assertEqual(code, 0, "an unfrozen item without a copy is a warning, never a failure")
        self.assertIn("warning: tier 1 (lane none) item url-only has no local copy: acquire before freezing", out)
        self.assertNotIn("local-folder", out, "an absolute folder is a local copy")
        self.assertNotIn("bookdash", out, "paths relative to the topic folder that exist are acquired")
        status, summary = self.status(BOOKS)
        self.assertEqual({t["tier"]: t["unacquired"] for t in status["tiers"]}, {0: [], 1: ["url-only"]})
        self.assertEqual(summary["tiers"], [{"lane": "", "tier": 0, "unacquired": [],
                                             "items": ["bookdash-elephant", "bookdash-river", "bookdash-moon"]}],
                         "only frozen tiers reach Lean")

    def test_planted_frozen_item_without_a_local_copy_fails_check_and_reaches_lean(self):
        (self.home / "topics" / BOOKS / "inputs" / "peers" / "bookdash-moon.pdf").unlink()
        code, out, _ = self.run_main("check", "--topic", BOOKS)
        self.assertEqual(code, 1)
        self.assertIn("reference item bookdash-moon of frozen tier 0 (lane none) has no local copy; attach one as its path", out)
        status, summary = self.status(BOOKS)  # written, so Lean names the refusal
        self.assertEqual(summary["tiers"][0]["unacquired"], ["bookdash-moon"])
        self.assertEqual(status["tiers"][0]["unacquired"], ["bookdash-moon"])

    def test_attaching_a_local_copy_to_a_frozen_item_keeps_the_tier(self):
        code, _, _ = self.run_main("status", "--topic", BOOKS)
        self.assertEqual(code, 0)
        self.edit_model(BOOKS, lambda d: d["references"]["tiers"][0]["items"][0].update(
            path="inputs/peers/bookdash-river.pdf", url="https://example.org/elephant"))
        self.assertEqual(model.Topic(self.home, BOOKS).problems, [])

    def test_a_corpus_is_current_stale_or_missing_and_only_a_gap(self):
        folder = self.home / "topics" / BOOKS / "inputs" / "inspiration"
        before = self.ws(BOOKS, "NB1")["next"]
        status, _ = self.status(BOOKS)
        self.assertEqual([(c["id"], c["state"], c["age_days"], c["stale_after_days"]) for c in status["corpora"]],
                         [("picture-book-examples", "missing", 0, 90)])
        self.assertIn({"ws": None, "what": "corpus picture-book-examples is missing: no local copy at inputs/inspiration",
                       "owner": BOOKS}, status["gaps"])
        folder.mkdir(parents=True)
        self.assertEqual(self.status(BOOKS)[0]["corpora"][0]["state"], "current")
        later = NOW + dt.timedelta(days=91)
        status, _ = self.status(BOOKS, later)
        self.assertEqual((status["corpora"][0]["state"], status["corpora"][0]["age_days"]), ("stale", 91))
        self.assertIn("corpus picture-book-examples is stale: refreshed 2026-12-04, 91 days ago, past its 90-day limit",
                      [g["what"] for g in status["gaps"]])
        self.edit_model(BOOKS, lambda d: d["references"]["corpora"][0].update(stale_after_days=120))
        self.assertEqual(self.status(BOOKS, later)[0]["corpora"][0]["state"], "current", "the topic's own limit applies")
        self.edit_model(BOOKS, lambda d: d["references"]["corpora"][0].update(stale_after_days=1))
        self.assertEqual(self.ws(BOOKS, "NB1")["next"], before, "a stale corpus never changes the rung")
        root = schema()
        self.assertEqual(validate(self.status(BOOKS)[0], root["$defs"]["status"], root), [])

    def test_the_replaced_inspiration_field_is_refused(self):
        self.edit_model(BOOKS, lambda d: d["references"].update(inspiration="inputs/inspiration"))
        self.assertIn("MODEL.json $.references: unexpected field inspiration", model.Topic(self.home, BOOKS).problems)

    def test_planted_tier_drop_is_refused_by_check(self):
        code, _, _ = self.run_main("status", "--topic", BOOKS)
        self.assertEqual(code, 0)
        self.edit_model(BOOKS, lambda d: d["references"]["tiers"][0]["items"].pop())
        code, out, _ = self.run_main("check", "--topic", BOOKS)
        self.assertEqual(code, 1)
        self.assertIn("frozen reference tier 0 (lane none) was removed, unfrozen or changed", out)
        code, out, _ = self.run_main("status", "--topic", BOOKS)
        self.assertEqual(code, 1)
        self.assertIn("not written", out)

    def test_flat_attempts_try_a_new_route(self):
        rows = []
        for i in range(5):
            rows.append(reading("NB1", "critic_score", 8, judge="critic:nb4-blind", version=f"nb-print-wrap@flat{i}", kept=False,
                                unit="score/10", at=f"2026-12-03T14:0{i}:00Z"))
        self.add_readings(BOOKS, *rows)
        nb1 = self.ws(BOOKS, "NB1")
        self.assertEqual((nb1["next"]["rung"], nb1["next"]["move"]), (5, "route"))


class ShapesAndRungs(ModelCase):
    def test_reach_finishes_then_watches_then_regresses_to_fix(self):
        dc2 = self.ws(DEVICES, "DC2")
        self.assertEqual(dc2["finish"]["state"], "finished")
        code, _, _ = self.run_main("status", "--topic", DEVICES)
        self.assertEqual(code, 0)
        dc2 = self.ws(DEVICES, "DC2")
        self.assertEqual((dc2["finish"]["state"], dc2["next"]["move"]), ("watching", "prove"))  # closure: prove first
        source = {"kind": "deliverable-records", "ref": "deliverable-records:dc2-pixel-regression"}
        self.add_readings(DEVICES, reading("DC2", "check", 0, check="dc2-30fps", target="pixel-phone",
                                           at="2026-12-04T09:00:00Z", source=source))
        dc2 = self.ws(DEVICES, "DC2")
        self.assertEqual((dc2["finish"]["state"], dc2["next"]["rung"], dc2["next"]["move"]), ("open", 2, "fix"))
        regressed = [c for c in dc2["progress"]["cells"] if c["regressed"]]
        self.assertEqual(len(regressed), 1)
        self.assertEqual(regressed[0]["target"], "pixel-phone")
        self.assertEqual(regressed[0]["at"], "2026-12-04T09:00:00Z")
        self.assertEqual(regressed[0]["source"], source)

    def test_debt_interest_above_a_quarter_cleans_up(self):
        self.add_readings(DEVICES, reading("DC7", "interest_h", 2, reading="sound", unit="h", at="2026-12-03T11:00:00Z"))
        dc7 = self.ws(DEVICES, "DC7")
        self.assertEqual(dc7["debt"]["share"], 0.5)
        self.assertEqual((dc7["next"]["rung"], dc7["next"]["move"]), (3, "clean"))

    def test_debt_projects_collected_hours_without_summing_projected_shares(self):
        window = {"at": "2026-12-03T11:00:00Z", "per": "window"}
        self.add_readings(DEVICES,
                          reading("DC7", "interest_h", 0.5, reading="sound", unit=failures.INTEREST_UNIT, **window),
                          reading("DC7", "interest_h", 0.9, reading="sound", unit="share of hours", **window))
        dc7 = self.ws(DEVICES, "DC7")
        self.assertEqual(dc7["debt"], {"interest_h": 1, "hours": 5, "share": 0.2, "limit": 0.25})
        self.assertEqual(dc7["readings"]["sound"]["unit"], "share of hours")

    def test_guard_checks_on_a_climb_send_a_failure_to_fix(self):
        self.edit_model(BOOKS, lambda d: d["checks"].append(
            {"id": "nb1-print-pdf", "name": "Print PDF passes preflight", "workstream": "NB1", "targets": ["picture book"]}))
        self.add_readings(BOOKS, reading("NB1", "check", 0, check="nb1-print-pdf", target="picture book"))
        nb1 = self.ws(BOOKS, "NB1")
        self.assertEqual(nb1["guards"][0]["state"], "fail")
        self.assertEqual((nb1["next"]["rung"], nb1["next"]["move"]), (2, "fix"))
        self.assertIn("guard check nb1-print-pdf fails", nb1["next"]["why"])

    def test_own_blocker_counts_as_a_failure_and_others_only_show(self):
        self.edit_model(DEVICES, lambda d: d["workstreams"][3].update(blocked_by=[
            {"what": "operator chooses Home app", "owner": "operator", "since": "2026-12-03"}]))
        dc5 = self.ws(DEVICES, "DC5")
        self.assertEqual(dc5["finish"]["state"], "finished", "nothing waits on the operator")
        self.edit_model(DEVICES, lambda d: d["workstreams"][2].update(blocked_by=[{"what": "suite runner flakes", "owner": "DC7"}]))
        status, _ = self.status(DEVICES)
        dc7 = next(w for w in status["workstreams"] if w["id"] == "DC7")
        self.assertEqual((dc7["next"]["rung"], dc7["next"]["move"]), (2, "fix"))
        self.assertEqual(dc7["next"]["stopped_by"]["metric"], "blocked_by")
        owners = {g["owner"] for g in status["gaps"] if g["what"].startswith("blocked:")}
        self.assertEqual(owners, {"operator", "DC7"})

    def test_topic_blockers_apply_to_every_open_workstream(self):
        hold = {"what": "commissioning hold", "owner": "steward", "since": "2026-11-26", "ref": "LMP-HOLD-1126"}
        self.edit_model(DEVICES, lambda d: d.update(blocked_by=[hold]))
        status, _ = self.status(DEVICES)
        self.assertEqual(status["blocked_by"], [hold])
        held = {g["ws"]: g for g in status["gaps"] if g["what"].startswith("blocked: commissioning hold")}
        self.assertEqual(set(held), {"DC1", "DC7"}, "every open workstream; DC2 and DC5 are finished")
        self.assertEqual((held["DC1"]["owner"], held["DC1"]["ref"]), ("steward", "LMP-HOLD-1126"))
        self.assertEqual({w["id"]: w["next"]["move"] for w in status["workstreams"]}["DC7"], "cheapen",
                         "another owner's hold waits on nothing")
        self.edit_model(DEVICES, lambda d: d.update(blocked_by=[{**hold, "owner": DEVICES}]))
        dc7 = self.ws(DEVICES, "DC7")
        self.assertEqual((dc7["next"]["move"], dc7["next"]["stopped_by"]["metric"]), ("fix", "blocked_by"))

    def test_a_retired_topic_has_no_moves_and_no_plan(self):
        self.edit_model(DEVICES, lambda d: d.update(retired={"on": "2026-12-04", "why": "folded into ambient devices",
                                                             "reopen_if": "a second device line is funded"}))
        status, summary = self.status(DEVICES)
        self.assertEqual(status["retired"]["why"], "folded into ambient devices")
        self.assertTrue(all(w["next"]["move"] is None for w in status["workstreams"]))
        self.assertEqual({w["finish"]["why"] for w in status["workstreams"] if w["state"] != "landed"}, {"topic retired"})
        self.assertEqual({w["decided"] for w in summary["workstreams"]}, {"retired"})
        self.assertEqual(model.plan(self.home, [DEVICES], 20, 2, NOW)["rows"], [])

    def test_a_landed_workstream_is_history_and_needs_no_finish(self):
        def bare(d):
            nb3 = next(w for w in d["workstreams"] if w["id"] == "NB3")
            for key in ("measure", "judge", "finish"):
                nb3.pop(key)
            d["later"][0]["state"] = "declined"
        self.edit_model(BOOKS, bare)
        self.assertEqual(model.Topic(self.home, BOOKS).problems, [])
        nb3 = self.ws(BOOKS, "NB3")
        self.assertEqual((nb3["finish"]["state"], nb3["next"]["move"]), ("finished", None))
        self.edit_model(BOOKS, lambda d: [d["workstreams"][1].pop("finish"), d["workstreams"][2].pop("judge"),
                                          d["later"][0].update(state="dropped")])
        problems = model.Topic(self.home, BOOKS).problems
        self.assertTrue(any("later[0].state" in p for p in problems), problems)
        self.edit_model(BOOKS, lambda d: d["later"][0].update(state="retired"))
        self.assertEqual(model.Topic(self.home, BOOKS).problems, ["NB4: a reach workstream needs finish.checks",
                                                                  "NB7: an unlanded workstream needs judge"])

    def test_run_proves_after_its_hold_periods(self):
        self.add_readings(VIDEO, reading("AV13", "count", 4, at="2026-11-04T12:00:00Z", unit="cuts"))
        av13 = self.ws(VIDEO, "AV13", NOW + dt.timedelta(days=7))
        self.assertEqual([p["value"] for p in av13["progress"]["periods"]], [4, 2, 4, 4, 5])
        self.assertEqual((av13["progress"]["in_band_periods"], av13["finish"]["state"]), (3, "finished"))
        self.assertEqual(av13["next"]["move"], "prove")  # only the operator's decide hands it over (SPEC §7)

    def test_two_blocks_shared_by_two_answer_workstreams(self):
        """The income shape: PA2 holds the options, PA3 measures the swing inputs; two targets are two blocks."""
        def income(d):
            d["workstreams"].append({"id": "PA2", "title": "Evaluate conditional financial effects", "shape": "answer",
                                     "state": "open", "size_hours": [24, 60],
                                     "measure": {"name": "Monthly income by allocation", "metric": "range", "unit": "USD"},
                                     "judge": {"kind": "engine"}})
            d["options"] = [
                {"id": "repeatable-1000", "workstreams": ["PA2", "PA3"], "source": "OPTIONS.json",
                 "decision": {"line": 1000, "unit": "USD repeatable monthly net earnings", "better": "higher", "by": "2026-12-31"}},
                {"id": "cumulative-1000", "workstreams": ["PA2", "PA3"], "source": "OPTIONS.json",
                 "decision": {"line": 1000, "unit": "USD cumulative", "better": "higher", "by": "2027-01-31"}}]
        self.edit_model(INCOME, income)
        path = self.folder(INCOME) / "readings.jsonl"
        rows = [json.loads(x) for x in path.read_text().splitlines()]
        rows = [r for r in rows if r["ws"] != "PA3"]  # the old single-block readings carry no decision
        path.write_text("".join(json.dumps(r) + "\n" for r in rows))
        self.add_readings(INCOME, reading("PA3", "range", 400, option="a", low=300, high=600, decision="repeatable-1000"))
        refused = reading("PA2", "range", 1, option="a", low=0, high=2)
        self.assertIn("range reading needs decision: PA2 is in 2 decision blocks",
                      model.Topic(self.home, INCOME).reading_problems(refused))
        self.add_readings(INCOME,
                          reading("PA2", "range", 900, option="b", low=700, high=1100, decision="repeatable-1000"),
                          reading("PA2", "range", 1500, option="a", low=1200, high=1800, decision="cumulative-1000"),
                          reading("PA2", "range", 600, option="b", low=200, high=1300, decision="cumulative-1000"),
                          reading("PA3", "swing", None, input="contract week rate", low=500, high=2500, decision="cumulative-1000"))
        status, summary = self.status(INCOME)
        pa2, pa3 = (next(w for w in status["workstreams"] if w["id"] == i) for i in ("PA2", "PA3"))
        for w in (pa2, pa3):
            blocks = {b["block"]: b for b in w["progress"]["blocks"]}
            self.assertTrue(blocks["repeatable-1000"]["separated"], "b's 700 low beats a's 600 high")
            self.assertFalse(blocks["cumulative-1000"]["separated"])
            self.assertEqual(blocks["repeatable-1000"]["leader"], "b")
            self.assertEqual(w["finish"]["state"], "open", "finished only when every block is")
            self.assertIn("contract week rate", w["next"]["why"])
        self.assertEqual(len(next(s for s in summary["workstreams"] if s["id"] == "PA3")["answers"]), 2)
        self.add_readings(INCOME, reading("PA3", "swing", 1800, input="contract week rate", low=500, high=2500,
                                          decision="cumulative-1000", at="2026-12-03T11:00:00Z"))
        self.assertEqual(self.ws(INCOME, "PA2")["finish"]["state"], "finished")

    def test_income_single_block_separates_and_finishes(self):
        pa3 = self.ws(INCOME, "PA3")
        self.assertEqual(pa3["finish"]["state"], "finished")
        self.assertEqual(pa3["progress"]["blocks"][0]["leader"], "protect-release-test-contract")


class Money(ModelCase):
    def test_unknown_part_makes_its_currency_unknown_and_currencies_never_mix(self):
        status, summary = self.status(VIDEO)
        card = status["recipes"][0]
        self.assertEqual(card["route"], {"narration": "local-tts"})
        self.assertEqual(card["cost"], {"cash_usd": None, "gpu_s": None}, "no base reading per film yet")
        self.assertEqual(card["state"], "unknown")
        self.add_readings(VIDEO, reading("AV9", "gpu_s", 120, reading="cheap", unit="s", per="explainer-film"))
        card = self.status(VIDEO)[0]["recipes"][0]
        self.assertEqual(card["cost"], {"cash_usd": None, "gpu_s": 480}, "120 + 6 min x 40 s x 1.5 tries; cash stays unknown")
        self.assertEqual(card["state"], "partial")

    def test_topic_spend_cap_sends_every_open_workstream_to_prove(self):
        self.edit_model(BOOKS, lambda d: d.update(limits={"total": {"cash_usd": 5}}))
        status, _ = self.status(BOOKS)
        self.assertEqual(status["limits"], {"total": [{"currency": "cash_usd", "cap": 5, "spent": 0, "over": False}]},
                         "per-deliverable recipe costs are not spend")
        self.add_readings(BOOKS, reading("NB9", "cash_usd", 3, reading="cheap", unit="USD", per="run"),
                          reading("NB1", "cash_usd", 2.5, reading="cheap", unit="USD"))
        status, _ = self.status(BOOKS)
        self.assertEqual(status["limits"]["total"][0]["spent"], 5.5)
        nb1 = next(w for w in status["workstreams"] if w["id"] == "NB1")
        self.assertEqual((nb1["next"]["rung"], nb1["next"]["move"]), (4, "prove"))  # the cap is reached: ask (SPEC §7)
        self.assertEqual(nb1["closure"]["entry"]["why"], "exhausted: the topic's spend cap is reached")
        self.add_readings(BOOKS, reading("NB2", "cash_usd", None, reading="cheap", unit="USD", per="window"))
        status, _ = self.status(BOOKS)
        self.assertIsNone(status["limits"]["total"][0]["spent"])
        self.assertIn({"ws": None, "what": "topic cash_usd spend is unknown, so its cap of 5 cannot be checked",
                       "owner": BOOKS}, status["gaps"])
        self.assertEqual(next(w for w in status["workstreams"] if w["id"] == "NB1")["next"]["move"], "push")

    def test_planted_stale_money_card_makes_its_limits_unknown(self):
        path = self.folder(BOOKS) / "BUDGET.json"
        budget = json.loads(path.read_text())
        budget["limits"][0]["max_cost"]["quota_pct"] = 5  # the recipe's 9.84% is over this limit
        path.write_text(json.dumps(budget))
        nb1 = self.ws(BOOKS, "NB1")
        self.assertEqual((nb1["next"]["move"], nb1["next"]["stopped_by"]["metric"]), ("cheapen", "quota_pct"))
        budget["as_of"] = "2026-11-01"
        path.write_text(json.dumps(budget))
        status, summary = self.status(BOOKS)
        nb1 = status["workstreams"][0]
        self.assertTrue(status["budget"]["stale"])
        self.assertNotEqual(nb1["next"]["move"], "cheapen", "a stale card's limit is unknown, never applied")
        self.assertEqual(summary["workstreams"][0]["rungs"]["limits"], [["0/1", "0/1"]], "only the workstream's own cash limit")
        self.assertTrue(any(g["owner"] == "portfolio steward" for g in status["gaps"]))
        self.assertIsNone(nb1["pace"]["needed_by"], "a stale card's dates read unknown, never silently old")
        self.assertIn("needed-by dates and limits read unknown", next(g["what"] for g in status["gaps"] if g["owner"] == "portfolio steward"))

    def test_blocked_choice_and_route_never_carry_the_card(self):
        self.edit_model(BOOKS, lambda d: d["deliverables"][0]["drivers"].update(size="full"))
        card = self.status(BOOKS)[0]["recipes"][0]
        self.assertEqual(card["route"], {"pictures": "drawn"})
        self.assertAlmostEqual(card["cost"]["quota_pct"], 6 + 32 * 2.6 * 0.04 * 3)


class Plan(ModelCase):
    def open_ids(self, *topics):
        return {(t, w["id"]) for t in topics for w in self.status(t)[0]["workstreams"]
                if w["state"] == "open" and w["finish"]["state"] == "open"}

    def test_planted_over_full_window_gives_whole_shares_to_at_most_the_owners(self):
        result = model.plan(self.home, [BOOKS, DEVICES, VIDEO], 24, 3, NOW)
        rows = result["rows"]
        self.assertTrue(all(r["hours"] == min(r["remaining_h"], 8) for r in rows), "each gets a whole owner share")
        self.assertEqual(result["allocated"] + result["unallocated"], 24)
        self.assertLessEqual(result["allocated"], 24)
        # nothing is behind or at risk, so each topic's first workstream in MODEL order wins, a needed-by day
        # breaking the tie (NB1 2027-01-31, AV9 2027-02-15, DC1 none); DC1's rung 2 and NB1's rung 6 play no part
        self.assertEqual([r["ws"] for r in rows], ["NB1", "AV9", "DC1"])
        self.assertEqual({(r["topic"], r["ws"]) for r in rows + result["unselected"]},
                         self.open_ids(BOOKS, DEVICES, VIDEO), "nothing is dropped")
        self.assertEqual({r["reason"] for r in result["unselected"]}, {"not this window"})
        self.assertTrue(all(r["why"] for r in rows))

    def test_rung_and_remaining_size_never_rank(self):
        self.edit_model(BOOKS, lambda d: d["workstreams"][0].update(size_hours=[10, 14]))  # NB1: rung 6, 1.5 h left
        result = model.plan(self.home, [BOOKS], 24, 3, NOW)
        self.assertEqual([(r["ws"], r["rung"]) for r in result["rows"]], [("NB1", 6), ("NB4", 1), ("NB7", 1)])

    def test_at_risk_outranks_model_order_soonest_first(self):
        self.serve(BOOKS, "NB2", "2026-12-20")  # 16 days, pace unknown
        self.serve(BOOKS, "NB11", "2026-12-12")
        result = model.plan(self.home, [BOOKS], 32, 4, NOW)
        # NB1's remaining 207.5-347.5 h at 3.125 h a week land in 2028, after its card's 2027-01-31: behind
        self.assertEqual([(r["ws"], r["urgency"]) for r in result["rows"]],
                         [("NB1", "behind"), ("NB11", "at risk"), ("NB2", "at risk"), ("NB4", None)])

    def test_behind_comes_before_at_risk(self):
        self.serve(BOOKS, "NB2", "2026-12-06")  # at risk, sooner than NB10's date
        self.make_nb10_behind()
        result = model.plan(self.home, [BOOKS], 24, 3, NOW)
        self.assertEqual([(r["ws"], r["urgency"]) for r in result["rows"]],
                         [("NB10", "behind"), ("NB1", "behind"), ("NB2", "at risk")], "behind by needed-by day, then at risk")

    def test_a_nearly_finished_workstream_is_never_starved(self):
        # DC1 has 7 agent hours spent; a size of 8.5 leaves it 1.5 h, under any minimum share
        self.edit_model(DEVICES, lambda d: d["workstreams"][0].update(size_hours=[8, 8.5]))
        result = model.plan(self.home, [DEVICES], 12, 2, NOW)
        self.assertEqual({r["ws"]: r["hours"] for r in result["rows"]}, {"DC1": 1.5, "DC7": 6})
        self.assertEqual(result["allocated"], 7.5, "the hours its small allocation leaves are not redistributed")
        self.edit_model(DEVICES, lambda d: d["workstreams"][0].update(size_hours=[5, 7]))
        result = model.plan(self.home, [DEVICES], 12, 2, NOW)
        self.assertEqual([(r["ws"], r["reason"]) for r in result["unselected"]], [("DC1", "no size left")])

    def test_plan_skips_finished_and_landed_work(self):
        result = model.plan(self.home, [BOOKS, DEVICES], 100, 20, NOW)
        ids = {r["ws"] for r in result["rows"] + result["unselected"]}
        self.assertNotIn("NB3", ids)
        self.assertNotIn("DC2", ids)

    def test_plan_surfaces_answer_recovery_without_reallocating_work(self):
        baseline = model.plan(self.home, [BOOKS, DEVICES], 10, 2, NOW)
        inbox = self.folder(BOOKS).parent / "INBOX.md"
        inbox.write_text(
            "### 2026-12-01T09:00:00Z · from operator · answer\n"
            "NB-PICK: keep — Keep\nSource: hub ask ask-1\n"
        )
        report = model.plan(self.home, [BOOKS, DEVICES], 10, 2, NOW)
        problem, = report["answer_recovery"]
        self.assertEqual((problem["topic"], problem["id"]), (BOOKS, "NB-PICK"))
        self.assertIn("answer names no packet", problem["problems"][0])
        self.assertEqual(report["rows"], baseline["rows"])
        self.assertEqual(report["summary"], baseline["summary"])

    def test_failed_execution_keeps_the_exact_recovery_reference(self):
        topic = self.folder(BOOKS).parent
        inbox = topic / "INBOX.md"
        stamp = "2026-12-01T09:00:00Z"
        inbox.write_text(
            f"### {stamp} · from operator · answer\n"
            "NB-PICK: keep — Keep\nSource: hub ask ask-1\n"
            "Hub resolution: answered 2026-12-01T08:59:00Z\n"
        )
        self.assertEqual(research_inbox.main([
            "fail", str(topic), "--entry", stamp, "--reason", "Operation timed out. Check the existing run."
        ]), 0)
        report = model.plan(self.home, [BOOKS], 8, 1, NOW)
        recovery, = report["answer_recovery"]
        self.assertEqual(report["answers_ready"], [])
        self.assertEqual((recovery["stamp"], recovery["answer_inbox"], recovery["choice"]), (stamp, str(inbox), "keep"))
        self.assertEqual(recovery["hub_resolution"]["ask_id"], "ask-1")
        self.assertIn("Operation timed out", recovery["execution_failure"]["reason"])
        for args in (("plan", "--topics", BOOKS, "--hours", "8", "--owners", "1"),
                     ("explain", "--topic", BOOKS)):
            code, out, _ = self.run_main(*args)
            self.assertEqual(code, 0)
            self.assertIn(f"Answer entry · {inbox} · {stamp}", out)
            self.assertIn(f"Executor idempotency key · {recovery['executor_key']}", out)

    def test_plan_surfaces_a_ready_answer_without_reallocating_work(self):
        baseline = model.plan(self.home, [BOOKS, DEVICES], 10, 2, NOW)
        topic = self.folder(BOOKS).parent
        packet = topic / "work" / "NB-PICK" / "BRIEF.md"
        packet.parent.mkdir(parents=True)
        packet.write_text(
            "Checked: 2026-12-01 The choice is still open.\n\n"
            "## On each answer\n- `keep`: Keep the existing scope.\n- `other`: Record their exact words.\n\n"
            "## Stance\nWork only on the reviewed scope.\n"
        )
        (topic / "INBOX.md").write_text(
            "### 2026-12-01T09:00:00Z · from operator · answer\n"
            "NB-PICK: hold — Hold\nSource: hub ask ask-1\n\n"
            "### 2026-12-01T10:00:00Z · from notification-hub · answer\n"
            "NB-PICK: keep — Keep\nPacket: work/NB-PICK/BRIEF.md\nSource: hub ask ask-2\n"
        )
        report = model.plan(self.home, [BOOKS, DEVICES], 10, 2, NOW)
        ready, = report["answers_ready"]
        self.assertEqual((ready["topic"], ready["id"], ready["choice"]), (BOOKS, "NB-PICK", "keep"))
        self.assertTrue(ready["defaulted"])
        self.assertFalse(ready["delegated"])
        pending = needs_you.waiting_answers(topic, [], NOW)
        self.assertIn("applied the configured default", pending[-1]["spawn"])
        inbox = topic / "INBOX.md"
        inbox.write_text(inbox.read_text().replace("from notification-hub", "from operator") +
                         "Answered by: agent run run-1 under the operator's operation grant grant-1\n")
        delegated, = model.plan(self.home, [BOOKS, DEVICES], 10, 2, NOW)["answers_ready"]
        self.assertTrue(delegated["delegated"])
        self.assertFalse(delegated["defaulted"])
        pending = needs_you.waiting_answers(topic, [], NOW)
        self.assertIn("receipt attributes this choice to a delegated agent", pending[-1]["spawn"])
        self.assertEqual(report["answer_recovery"], [])
        self.assertEqual(report["rows"], baseline["rows"])
        self.assertEqual(report["summary"], baseline["summary"])

    def test_plan_needs_an_owner(self):
        code, _, err = self.run_main("plan", "--topics", BOOKS, "--hours", "8", "--owners", "0")
        self.assertEqual((code, err.strip()), (2, "--owners must be at least 1"))


class Pace(ModelCase):
    def test_a_measured_rate_sets_the_expected_day_inside_the_kernels_hours_range(self):
        self.make_nb10_behind()
        status, summary = self.status(BOOKS)
        pace = next(w for w in status["workstreams"] if w["id"] == "NB10")["pace"]
        # gain 2 checks over 15 h = 4/3 per 10 h; 15 h in 28 days = 15/4 h a week; 1 check left = 70/5 = 14 days
        self.assertEqual((pace["rate_per_10h"], pace["hours_per_week"], pace["remaining"]), (1.333333, 3.75, 1))
        self.assertEqual((pace["projected"], pace["needed_by"], pace["behind"]), ("2026-12-18", "2026-12-10", True))
        # size 100-160 h less 15 spent: 85-145 h at 3.75 h a week is ceil(158.7) to ceil(270.7) days; the measured
        # 14 days falls before that, so it widens the range
        self.assertEqual(pace["remaining_hours"], [85, 145])
        self.assertEqual(pace["range"], {"earliest": "2026-12-18", "expected": "2026-12-18", "latest": "2027-09-01"})
        self.assertEqual((pace["basis"], pace["need"]), ("measured", "unblock"))
        lean = next(w for w in summary["workstreams"] if w["id"] == "NB10")["pace"]
        self.assertEqual((lean["rate"], lean["per_week"], lean["low"], lean["high"]), ("4/3", "15/4", "85/1", "145/1"))
        day = lean["now_day"]
        self.assertEqual(lean["range"], {"earliest": day + 14, "expected": day + 14, "latest": day + 271})

    def test_without_a_measured_rate_the_size_is_projected_at_the_weekly_hours_and_behind_needs_measuring(self):
        pace = self.ws(BOOKS, "NB1")["pace"]
        # 220-360 h less 12.5 spent at 3.125 h a week: 465 to 779 days, expected at the 622-day midpoint
        self.assertEqual(pace["range"], {"earliest": "2028-03-13", "expected": "2028-08-17", "latest": "2029-01-21"})
        self.assertEqual((pace["projected"], pace["basis"], pace["needed_by"], pace["behind"], pace["need"]),
                         ("2028-08-17", "assumed", "2027-01-31", True, "measure"))

    def test_without_the_stewards_card_the_projection_stands_and_only_the_date_is_unknown(self):
        (self.folder(BOOKS) / "BUDGET.json").unlink()
        pace = self.ws(BOOKS, "NB1")["pace"]
        self.assertEqual((pace["projected"], pace["basis"]), ("2028-08-17", "assumed"))
        self.assertEqual((pace["needed_by"], pace["behind"], pace["need"]), (None, None, "measure"))

    def test_no_hours_per_week_leaves_the_projection_unknown(self):
        pace = self.ws(BOOKS, "NB4")["pace"]
        self.assertEqual((pace["remaining_hours"], pace["hours_per_week"]), ([60, 120], None))
        self.assertEqual((pace["projected"], pace["range"], pace["basis"], pace["need"]), (None, None, "unknown", "measure"))
        self.assertFalse(pace["beyond_horizon"])

    def test_a_finish_past_a_century_is_beyond_a_known_state_behind_any_needed_by_day(self):
        self.edit_model(BOOKS, lambda d: d["workstreams"][0].update(size_hours=[220, 400000]))  # NB1, 3.125 h a week
        pace = self.ws(BOOKS, "NB1")["pace"]
        self.assertEqual((pace["beyond_horizon"], pace["range"], pace["projected"]), (True, None, None))
        self.assertEqual((pace["basis"], pace["needed_by"], pace["behind"], pace["need"]),
                         ("assumed", "2027-01-31", True, "measure"))
        self.assertEqual(pace_text(pace), "does not finish within 100 years at the current pace (assumed) (behind)")
        self.assertEqual(pace_text({"beyond_horizon": True, "hours_spent": 0.134, "basis": "assumed", "behind": False}),
                         "not enough recorded time for a pace (0.134 h recorded) — no forecast")
        result = model.plan(self.home, [BOOKS], 24, 3, NOW)
        self.assertEqual((result["rows"][0]["ws"], result["rows"][0]["urgency"]), ("NB1", "behind"))
        row = next(r for r in result["summary"]["plan"] if r["id"].endswith("/NB1"))
        self.assertEqual((row["projected"], row["beyond_horizon"]), (None, True))
        (self.folder(BOOKS) / "BUDGET.json").unlink()  # without a needed-by day it ranks as an unknown projection
        pace = self.ws(BOOKS, "NB1")["pace"]
        self.assertEqual((pace["beyond_horizon"], pace["behind"], pace["need"]), (True, None, "measure"))
        self.assertIsNone(model.urgency(pace, NOW.date().toordinal()))


    def test_needed_by_is_the_soonest_card_date_of_the_refs_the_workstream_serves(self):
        self.assertEqual(self.ws(BOOKS, "NB1")["pace"]["needed_by"], "2027-01-31")   # goal:fallback on the card
        self.serve(BOOKS, "NB2", "2026-12-20")
        path = self.folder(BOOKS) / "BUDGET.json"
        card = json.loads(path.read_text())
        card["needed_by"] += [{"ref": "step:O3:M40", "date": "2026-12-06", "from": "step wanted date"}]   # served by no one
        path.write_text(json.dumps(card))
        self.edit_model(BOOKS, lambda d: next(w for w in d["workstreams"] if w["id"] == "NB1")["serves"].append({"ref": "step:O3:M7"}))
        self.assertEqual(self.ws(BOOKS, "NB1")["pace"]["needed_by"], "2027-01-31", "a ref the card does not date adds nothing")
        self.edit_model(BOOKS, lambda d: next(w for w in d["workstreams"] if w["id"] == "NB1")["serves"].append({"ref": "step:O3:M40"}))
        self.assertEqual(self.ws(BOOKS, "NB1")["pace"]["needed_by"], "2026-12-06", "the soonest of its dated refs")
        self.assertEqual(self.ws(BOOKS, "NB2")["pace"]["needed_by"], "2026-12-20")
        path.unlink()
        self.assertIsNone(self.ws(BOOKS, "NB1")["pace"]["needed_by"], "no card: the date is unknown")

    def test_serves_holds_one_typed_ref_and_never_a_date(self):
        root = schema()
        for entry in ({"ref": "step:O3:M2b"}, {"ref": "line:PARTNER", "why": "w"}, {"ref": "cap:cap.book-engine"},
                      {"ref": "goal:monthly-income"}):
            with self.subTest(entry=entry):
                self.edit_model(BOOKS, lambda d: d["workstreams"][0].update(serves=[entry]))
                self.assertEqual(model.Topic(self.home, BOOKS).problems, [])
        for entry in ({"project": "O3", "milestone": "M2", "needed_by": "2026-12-10"}, {"ref": "step:O3:M2", "needed_by": "2026-12-10"},
                      {"ref": "O3:M2"}, {"ref": "step:O3"}, {"ref": "cap:device-control"}, {"ref": "line:o3"}):
            with self.subTest(entry=entry):
                self.edit_model(BOOKS, lambda d: d["workstreams"][0].update(serves=[entry]))
                self.assertTrue(model.Topic(self.home, BOOKS).problems)
        self.assertNotIn("needed_by", root["$defs"]["workstream"]["properties"]["serves"]["items"]["properties"])

    def test_an_old_or_malformed_card_is_reported_and_its_dates_read_unknown(self):
        path = self.folder(BOOKS) / "BUDGET.json"
        path.write_text(json.dumps({"schema": "research-desk.budget/v1", "as_of": "2026-12-01", "stale_after_days": 14,
                                    "items": [{"deliverable": "picture-book", "needed_by": "2027-01-31"}]}))
        topic = model.Topic(self.home, BOOKS)
        self.assertIsNone(topic.budget)
        self.assertTrue(any(p.startswith("BUDGET.json") for p in topic.problems))
        self.assertIsNone(self.ws(BOOKS, "NB1")["pace"]["needed_by"])


class Verbs(ModelCase):
    def test_status_readme_block_shows_paused_workstream_state(self):
        self.edit_model(BOOKS, lambda m: m["workstreams"][0].update(state="paused"))
        readme = self.home / "topics" / BOOKS / "README.md"
        readme.write_text(f"# Books\n\n{model.README_START}\nold\n{model.README_END}\n")
        code, _, _ = self.run_main("status", "--topic", BOOKS)
        self.assertEqual(code, 0)
        text = readme.read_text()
        self.assertIn("| Workstream | State | Shape | Measure | Next move | Pace | Finish state |", text)
        self.assertIn("| NB1 · Complete original books and editorial workflow | paused | climb |", text)
        self.assertIn("| paused |", text)

    def test_status_writes_atomically_and_rewrites_the_readme_block(self):
        readme = self.home / "topics" / BOOKS / "README.md"
        readme.write_text(f"# Books\n\n{model.README_START}\nold\n{model.README_END}\n\nkept\n")
        with mock.patch.object(model_verify, "receipt", return_value={"status": "unverified", "reason": "test"}):
            code, out, _ = self.run_main("status", "--topic", BOOKS)
        self.assertEqual(code, 0)
        self.assertIn("8 workstreams", out)
        self.assertIn("Lean structural certificate unverified", out)
        text = readme.read_text()
        self.assertIn("Lean structural certificate: unverified. Finish evidence is tracked below.", text)
        self.assertIn("| NB1 · Complete original books and editorial workflow | open | climb |", text)
        self.assertTrue(text.endswith("\n\nkept\n"))
        self.assertNotIn("old", text)
        self.assertEqual(json.loads((self.folder(BOOKS) / "STATUS.json").read_text())["certificate"]["status"], "unverified")
        self.assertEqual(list(self.folder(BOOKS).glob(".STATUS.json.*")), [])

    def test_explain_is_one_plain_line_per_workstream(self):
        code, out, _ = self.run_main("explain", "--topic", BOOKS)
        self.assertEqual(code, 0)
        lines = out.strip().splitlines()
        self.assertEqual(len(lines), 9, "one line per workstream, then one per corpus that is not current")
        self.assertTrue(lines[2].startswith("NB7 climb · measure unknown · next: gather check evidence (good reading (win) is unknown;"))
        self.assertIn("· needed unknown · pace unknown", lines[2])
        self.assertEqual(lines[8], "corpus picture-book-examples is missing: no local copy at inputs/inspiration")
        (self.home / "topics" / BOOKS / "inputs" / "inspiration").mkdir(parents=True)
        code, out, _ = self.run_main("explain", "--topic", BOOKS, "--json")
        self.assertEqual(len(json.loads(out)["workstreams"]), 8)
        self.assertEqual(len(json.loads(out)["lines"]), 8, "a current corpus adds no line")

    def test_focused_explain_bounds_feedback_and_workstream_detail(self):
        feedback = [{"deliverable_id": f"deliverable-{i}", "version": "v1", "ref": f"verdict-{i}",
                     "problem": {"state": "open", "note": "x" * 10000}} for i in range(25)]
        with mock.patch.object(model.deliverables, "operator_feedback", return_value=feedback):
            code, out, _ = self.run_main("explain", "--topic", BOOKS, "--focused", "--json")
        self.assertEqual(code, 0)
        report = json.loads(out)
        self.assertEqual(report["deliverable_feedback_summary"], {"open_or_revising": 25, "shown": 10, "omitted": 15})
        self.assertEqual(len(report["deliverable_feedback"]), 10)
        self.assertNotIn("note", report["deliverable_feedback"][0])
        self.assertEqual(set(report["workstreams"][0]), {"id", "next", "owner_request", "brief", "measure_target"})
        self.assertLess(len(out), 12000, f"focused explain should stay compact, got {len(out)} bytes")
        with mock.patch.object(model.deliverables, "operator_feedback", return_value=feedback):
            _, text, _ = self.run_main("explain", "--topic", BOOKS, "--focused")
        self.assertIn("Deliverable feedback · 25 open or revising", text)
        self.assertIn("verdict verdict-0", text)

    def test_explain_shows_waiting_answers_without_replacing_workstream_moves(self):
        self.edit_model(BOOKS, lambda model: model["workstreams"][0].update(blocked_by=[
            {"what": "The print order requires approval.", "owner": "operator", "ref": "NB-PICK", "bright_line": "money"}
        ]))
        _, baseline, _ = self.run_main("explain", "--topic", BOOKS, "--json")
        inbox = self.folder(BOOKS).parent / "INBOX.md"
        inbox.write_text(
            "### 2026-12-01T09:00:00Z · from operator · answer\n"
            "NB-PICK: keep — Keep\nSource: hub ask ask-1\n"
        )
        code, out, _ = self.run_main("explain", "--topic", BOOKS, "--json")
        self.assertEqual(code, 0)
        report = json.loads(out)
        self.assertEqual(report["workstreams"], json.loads(baseline)["workstreams"])
        answer, = report["waiting_answers"]
        self.assertEqual(answer["id"], "NB-PICK")
        self.assertEqual(answer["workstreams"], [report["workstreams"][0]["id"]])
        self.assertIsNone(answer["spawn"])
        self.assertIn("answer names no packet", answer["problems"][0])
        _, text, _ = self.run_main("explain", "--topic", BOOKS)
        self.assertIn("Recorded answer for NB-PICK needs attention", text)

    def test_worker_views_show_pending_hold_without_changing_allocation(self):
        # The CLI plan uses the real clock, so keep the fixture budget fresh for today as well as NOW.
        budget_path = self.folder(BOOKS) / "BUDGET.json"
        budget = json.loads(budget_path.read_text())
        budget["as_of"] = dt.datetime.now(dt.timezone.utc).date().isoformat()
        budget_path.write_text(json.dumps(budget))
        baseline = model.plan(self.home, [BOOKS], 8, 1, NOW)
        (self.folder(BOOKS).parent / "DECISIONS.md").write_text(
            "## Needs you\n\n### NB-PICK — Approve the print order?\n"
            "The order has a charge.\n"
        )
        self.edit_model(BOOKS, lambda model: model["workstreams"][0].update(blocked_by=[
            {"what": "The print order requires approval.", "owner": "operator", "ref": "NB-PICK", "bright_line": "money"}
        ]))
        code, out, _ = self.run_main("explain", "--topic", BOOKS, "--json")
        self.assertEqual(code, 0)
        report = json.loads(out)
        pending, = report["pending_decisions"]
        self.assertEqual(pending["id"], "NB-PICK")
        self.assertEqual(pending["workstreams"], [report["workstreams"][0]["id"]])
        self.assertEqual(pending["holds"], ["The print order requires approval."])
        self.assertEqual(report["answer_inbox"], str(self.folder(BOOKS).parent / "INBOX.md"))
        self.edit_model(BOOKS, lambda data: data["workstreams"][1].update(blocked_by=[
            {"what": "The physical qualification requires the operator's choice of print format.",
             "owner": "operator", "ref": "NB-PICK"},
            {"what": "The steward needs to choose a reviewer.", "owner": "steward", "ref": "NB-PICK"},
        ]))
        code, out, _ = self.run_main("explain", "--topic", BOOKS, "--json")
        self.assertEqual(code, 0)
        report = json.loads(out)
        pending, = report["pending_decisions"]
        streams = {row["id"]: row for row in report["workstreams"]}
        self.assertEqual(len(pending["workstreams"]), 2)
        self.assertIn("reach", {streams[key]["shape"] for key in pending["workstreams"]})
        self.assertEqual(len(pending["holds"]), 2)
        plan = model.plan(self.home, [BOOKS], 8, 1, NOW)
        hold, = plan["pending_holds"]
        self.assertEqual(hold["id"], pending["id"])
        self.assertEqual(hold["workstreams"], pending["workstreams"])
        self.assertEqual(hold["holds"], pending["holds"])
        self.assertEqual(hold["answer_inbox"], report["answer_inbox"])
        self.assertEqual(plan["rows"], baseline["rows"])
        self.assertEqual(plan["summary"], baseline["summary"])
        source = str(self.folder(BOOKS).parent / "DECISIONS.md")
        delivery = {"id": "NB-PICK", "sources": [source], "reason": "DELIVERY_REASON_PACKET_NOT_READY",
                    "why": "Held for source review: explainer_restates"}
        unrelated = delivery | {"sources": ["/different/research/home/DECISIONS.md"], "why": "Different topic"}
        with mock.patch.dict(os.environ, {"RESEARCH_DESK_WORKER_COURIER": json.dumps([delivery, unrelated])}):
            _, out, _ = self.run_main("explain", "--topic", BOOKS, "--json")
            _, plan_out, _ = self.run_main("plan", "--topics", BOOKS, "--hours", "8", "--owners", "1", "--json")
        self.assertEqual(json.loads(out)["pending_decisions"][0]["courier"], delivery)
        self.assertEqual(json.loads(plan_out)["pending_holds"][0]["courier"], delivery)
        hub_offline = {"items": [], "hub_reason": "notification-hub is unreachable"}
        with mock.patch.dict(os.environ, {"RESEARCH_DESK_WORKER_COURIER": json.dumps(hub_offline)}):
            _, out, _ = self.run_main("plan", "--topics", BOOKS, "--hours", "8", "--owners", "1", "--json")
        disconnected = json.loads(out)
        # Compare the two CLI plans at today's reading age. The fixed-date model baseline may still have fresh readings.
        self.assertEqual(disconnected["rows"], json.loads(plan_out)["rows"])
        self.assertEqual(disconnected["summary"], json.loads(plan_out)["summary"])
        self.assertEqual(disconnected["pending_holds"][0]["holds"], pending["holds"])
        self.assertIn("Notification Hub was not read by the courier. notification-hub is unreachable",
                      disconnected["decision_problems"])
        with mock.patch.dict(os.environ, {"RESEARCH_DESK_WORKER_COURIER": "unavailable"}):
            _, out, _ = self.run_main("plan", "--topics", BOOKS, "--hours", "8", "--owners", "1", "--json")
        offline = json.loads(out)
        self.assertNotIn("courier", offline["pending_holds"][0])
        self.assertIn("Live courier status unavailable. File records are shown.", offline["decision_problems"])
        delivery["sources"] = ["/different/research/home/DECISIONS.md"]
        with mock.patch.dict(os.environ, {"RESEARCH_DESK_WORKER_COURIER": json.dumps([delivery])}):
            _, out, _ = self.run_main("explain", "--topic", BOOKS, "--json")
        self.assertNotIn("courier", json.loads(out)["pending_decisions"][0])

    def test_explain_shows_recent_recorded_effect_from_topic_history(self):
        history = self.folder(BOOKS).parent / "history" / "INBOX.md"
        history.parent.mkdir(exist_ok=True)
        stamp = model.iso(dt.datetime.now(dt.timezone.utc) - dt.timedelta(minutes=2))
        history.write_text(
            f"### {stamp} · from operator · answer\n"
            "NB-PICK: keep — Keep\n"
            f"Acted: Kept the existing edition. ({stamp})\n"
        )
        code, out, _ = self.run_main("explain", "--topic", BOOKS, "--json")
        self.assertEqual(code, 0)
        report = json.loads(out)
        effect, = report["recent_answer_effects"]
        self.assertEqual(effect["detail"], "Kept the existing edition.")
        self.assertEqual(effect["source"], str(history))
        self.assertEqual(report["waiting_answers"], [])
        old_stamp = model.iso(dt.datetime.now(dt.timezone.utc) - dt.timedelta(days=2))
        older_stamp = model.iso(dt.datetime.now(dt.timezone.utc) - dt.timedelta(days=3))
        history.write_text(history.read_text().replace(stamp, old_stamp) +
                           f"\n### {older_stamp} · from operator · answer\n"
                           f"NB-OLD: hold — Hold\nActed: Held the first draft. ({older_stamp})\n")
        code, out, _ = self.run_main("explain", "--topic", BOOKS, "--json")
        self.assertEqual(code, 0)
        report = json.loads(out)
        self.assertEqual(report["recent_answer_effects"], [])
        self.assertEqual(report["last_recorded_answer_effect"]["id"], "NB-PICK")
        self.assertEqual(report["last_recorded_answer_effect"]["recorded_at"], old_stamp)
        self.assertEqual(report["waiting_answers"], [])

    def test_explain_rechecks_exact_operator_holds_against_recorded_answers(self):
        folder = self.folder(BOOKS).parent
        history = folder / "history" / "INBOX.md"
        history.parent.mkdir(exist_ok=True)
        now = dt.datetime.now(dt.timezone.utc)
        stamp = model.iso(now - dt.timedelta(days=2))
        older = model.iso(now - dt.timedelta(days=3))
        history.write_text(
            f"### {older} · from operator · answer\n"
            "NB-COMPARE: hold — Hold\n"
            f"Acted: Kept the operational hold. ({older})\n\n"
            f"### {stamp} · from operator · answer\n"
            "NB-COMPARE: design — Design\n"
            f"Acted: Started source design only. ({stamp})\n"
        )
        holds = [
            {"owner": "operator", "ref": "NB-COMPARE", "what": "Explicit design decision."},
            {"owner": "operator", "what": "Existing older prose (NB-COMPARE)."},
            {"owner": "operator", "what": "Different decision (NB-COMPARE-OTHER)."},
            {"owner": "operator", "ref": "NB-OTHER", "what": "Typed ref takes precedence over NB-COMPARE."},
            {"owner": "steward", "ref": "NB-COMPARE", "what": "Owner work remains."},
        ]
        self.edit_model(BOOKS, lambda data: data["workstreams"][0].update(blocked_by=holds))
        code, out, _ = self.run_main("explain", "--topic", BOOKS, "--json")
        self.assertEqual(code, 0)
        report = json.loads(out)
        candidate, = report["recorded_answer_holds"]
        self.assertEqual(candidate["id"], "NB-COMPARE")
        self.assertEqual(candidate["answer"], "design")
        self.assertEqual(candidate["answer_stamp"], stamp)
        self.assertEqual(candidate["source"], str(history))
        self.assertEqual(candidate["recorded_effect"], "Started source design only.")
        self.assertEqual([row["what"] for row in candidate["holds"]], [row["what"] for row in holds[:2]])
        authored = json.loads((self.folder(BOOKS) / "MODEL.json").read_text())
        self.assertEqual(authored["workstreams"][0]["blocked_by"], holds)
        with mock.patch.object(needs_you, "topic_open_items", return_value=[{"id": "NB-COMPARE"}]):
            code, out, _ = self.run_main("explain", "--topic", BOOKS, "--json")
        self.assertEqual(code, 0)
        self.assertEqual(json.loads(out)["recorded_answer_holds"], [])

    def test_planted_override_without_reason_is_refused(self):
        code, out, err = self.run_main("move", "--topic", DEVICES, "--ws", "DC1", "--did", "push", "--reason", "short")
        self.assertEqual(code, 1)
        self.assertIn("needs a reason of at least 8 characters", err)
        code, _, _ = self.run_main("move", "--topic", DEVICES, "--ws", "DC1", "--did", "push",
                                   "--reason", "the four failures share one fixed root cause", "--hours", "2", "--window", "w3")
        self.assertEqual(code, 0)
        line = json.loads((self.folder(DEVICES) / "moves.jsonl").read_text().splitlines()[-1])
        self.assertEqual((line["said"], line["did"], line["hours"]), ("fix", "push", 2))
        with (self.folder(DEVICES) / "moves.jsonl").open("a") as fh:
            fh.write(json.dumps({"at": "2026-12-04T00:00:00Z", "ws": "DC1", "said": "fix", "did": "push", "by": "x"}) + "\n")
        code, out, _ = self.run_main("check", "--topic", DEVICES)
        self.assertEqual(code, 1)
        self.assertIn("moves.jsonl:4 ignored: an override (fix -> push) needs a reason", out)

    def test_moves_summary_scores_overrides(self):
        dc7 = self.ws(DEVICES, "DC7")
        self.assertEqual(dc7["moves"]["window"], "device-fast-control-20261201")
        self.assertEqual(dc7["moves"]["said_done"], [{"said": "push", "did": "cheapen"}])
        self.assertEqual(dc7["moves"]["overrides"], 1)

    def test_manual_reading_needs_an_existing_source_file(self):
        code, _, err = self.run_main("reading", "--topic", DEVICES, "--ws", "DC7", "--reading", "good", "--metric", "check",
                                     "--value", "1", "--unit", "pass", "--source", str(self.home / "nope.md"),
                                     "--field", "check=dc7-suite-90", "--field", "target=pixel-phone")
        self.assertEqual(code, 1)
        self.assertIn("not an existing file", err)
        evidence = self.home / "topics" / DEVICES / "suite.md"
        evidence.write_text("20 of 30\n")
        code, out, _ = self.run_main("reading", "--topic", DEVICES, "--ws", "DC7", "--reading", "good", "--metric", "check",
                                     "--value", "1", "--unit", "pass", "--source", str(evidence),
                                     "--field", "check=dc7-suite-90", "--field", "target=pixel-phone")
        self.assertEqual(code, 0, out)
        line = json.loads((self.folder(DEVICES) / "readings.jsonl").read_text().splitlines()[-1])
        self.assertEqual(line["source"], {"kind": "manual", "ref": f"topics/{DEVICES}/suite.md",
                                          "sha256": hashlib.sha256(evidence.read_bytes()).hexdigest()})
        self.assertEqual(model.Topic(self.home, DEVICES).problems, [])
        readings = self.folder(DEVICES) / "readings.jsonl"
        before = len(readings.read_text().splitlines())
        code, _, err = self.run_main("reading", "--topic", DEVICES, "--ws", "DC7", "--reading", "good", "--metric", "check",
                                     "--value", "1", "--unit", "pass", "--source", str(evidence),
                                     "--field", "check=dc7-suite-90", "--field", "target=pixel-phone-other")
        self.assertEqual(code, 1)
        self.assertIn("unknown target pixel-phone-other for check dc7-suite-90", err)
        self.assertEqual(len(readings.read_text().splitlines()), before, "mismatched evidence must not be appended")

    def test_manual_source_drift_excludes_reading_until_restored(self):
        evidence = self.home / "measurement.json"
        evidence.write_bytes(b'{"errors":371}')
        code, _, err = self.run_main("reading", "--topic", DEVICES, "--ws", "DC7", "--reading", "good",
                                     "--metric", "word_errors", "--value", "371", "--unit", "words", "--source", str(evidence))
        self.assertEqual(code, 0, err)
        for content in [b'{"errors":111}', None, b'{"errors":371}']:
            if content is None:
                evidence.unlink()
            else:
                evidence.write_bytes(content)
            topic = model.Topic(self.home, DEVICES)
            present = any(r["metric"] == "word_errors" for r in topic.readings)
            self.assertEqual(present, content == b'{"errors":371}')
            if not present:
                self.assertIn("measurement.json", " ".join(topic.problems))

    def test_reading_fields_cannot_replace_provenance_or_measurements(self):
        path = self.folder(DEVICES) / "MODEL.json"
        for field in ['source={"kind":"manual","ref":"missing"}', "value=0", "ws=DC7", "metric=other"]:
            code, _, err = self.run_main("reading", "--topic", DEVICES, "--ws", "DC7", "--reading", "good",
                                         "--metric", "error_count", "--value", "1", "--unit", "errors",
                                         "--source", str(path), "--field", field)
            self.assertEqual(code, 1, field)
            self.assertIn("--field", err)

    def test_collect_without_collectors_reports_cleanly(self):
        with mock.patch.object(record, "COLLECTORS", self.home / "none"):
            code, out, _ = self.run_main("collect", "--topic", BOOKS)
        self.assertEqual((code, out.strip()), (0, "no collectors"))

    def test_collect_validates_dedupes_and_isolates_a_failing_collector(self):
        folder = self.home / "collectors"
        folder.mkdir()
        good = reading("NB10", "check", 1, check="nb10-creator-export", target="agent-4")
        (folder / "records.py").write_text(
            "def collect(topic_dir, model, since):\n"
            f"    return [{good!r}, {good!r}, {{'ws': 'NB10'}}]\n")
        (folder / "broken.py").write_text("def collect(topic_dir, model, since):\n    raise RuntimeError('tool down')\n")
        with mock.patch.object(record, "COLLECTORS", folder):
            code, out, _ = self.run_main("collect", "--topic", BOOKS, "--json")
            again = json.loads(self.run_main("collect", "--topic", BOOKS, "--json")[1])
        result = {r["collector"]: r for r in json.loads(out)["results"]}
        self.assertEqual(code, 1)
        self.assertEqual(result["broken"]["error"], "RuntimeError: tool down")
        self.assertEqual((result["records"]["appended"], result["records"]["duplicates"], len(result["records"]["rejected"])),
                         (1, 1, 1))
        self.assertEqual({r["collector"]: r["appended"] for r in again["results"]}["records"], 0)

    def test_bad_model_blocks_status(self):
        self.edit_model(BOOKS, lambda d: d["workstreams"][1]["finish"].update(checks=[]))
        code, out, _ = self.run_main("status", "--topic", BOOKS)
        self.assertEqual(code, 1)
        self.assertIn("NB4: a reach workstream needs finish.checks", out)
        self.assertFalse((self.folder(BOOKS) / "STATUS.json").exists())

    def test_cross_references(self):
        def broken(d):
            d["workstreams"][2]["id"] = "NB1"
            d["deliverables"][0]["uses"] = ["paint"]
            d["options"][0]["workstreams"].append("NB4")
            d["references"]["tiers"][0].pop("frozen_by")
            corpus = d["references"]["corpora"][0]
            d["references"]["corpora"].append({**corpus, "workstreams": ["NB99"], "lanes": ["comics"]})
        self.edit_model(BOOKS, broken)
        problems = model.Topic(self.home, BOOKS).problems
        for expected in ("duplicate workstream id NB1", "deliverable picture-book: unknown capability paint",
                         "decision block niche-first: NB4 is a reach workstream, not answer",
                         "tier 0: frozen_on and frozen_by go together",
                         "duplicate reference corpus id picture-book-examples",
                         "corpus picture-book-examples: unknown workstream NB99",
                         "corpus picture-book-examples: unknown lane comics"):
            self.assertIn(expected, problems)

    def test_landing_dimension_owner_is_explicit_and_workstream_scoped(self):
        data = json.loads((self.folder(BOOKS) / "MODEL.json").read_text())
        dimension, stream = next((dimension, stream) for dimension in data["dimensions"]
                                 for stream in data["workstreams"]
                                 if dimension["id"] in stream.get("dimensions", []) and
                                 sum(dimension["id"] in row.get("dimensions", []) for row in data["workstreams"]) == 1)
        selector = {"owner": "research-desk.landing", "version": "v1", "topic": BOOKS,
                    "workstream": stream["id"], "role": "result"}
        self.edit_model(BOOKS, lambda model_data: next(d for d in model_data["dimensions"]
                                                       if d["id"] == dimension["id"]).update(evidence_owner=selector))
        self.assertEqual(model.Topic(self.home, BOOKS).problems, [])
        self.edit_model(BOOKS, lambda model_data: next(d for d in model_data["dimensions"]
                                                       if d["id"] == dimension["id"])["evidence_owner"].update(topic="other"))
        self.assertTrue(any("topic must match" in problem for problem in model.Topic(self.home, BOOKS).problems))
        self.edit_model(BOOKS, lambda model_data: next(d for d in model_data["dimensions"]
                                                       if d["id"] == dimension["id"])["evidence_owner"].update(topic=BOOKS, workstream="unknown"))
        self.assertTrue(any("unknown workstream" in problem for problem in model.Topic(self.home, BOOKS).problems))


if __name__ == "__main__":
    unittest.main()
