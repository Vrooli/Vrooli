#!/usr/bin/env python3
"""Tests for mission_check.py. Run: python3 -I -m unittest test_mission_check (from this directory).

`mission()`, `topic_model()`, `ws()` and `write_topic()` build a topic folder (prose MISSION.md plus
model/MODEL.json); the other research-coordination tests import them.
"""

from __future__ import annotations

import contextlib
import datetime as dt
import io
import json
import os
import shutil
import sys
import tempfile
import time
import unittest
import unittest.mock
from pathlib import Path

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).resolve().parent))
import mission_check as mc  # noqa: E402
from research_model import pace as model_pace  # noqa: E402

DATA = Path(__file__).resolve().parent / "testdata" / "model"


def mission(mode="build", end_state="Everything works end to end at full scale.",
            intent='> "Make it big." — 2026-11-07, chat', review="2026-11-07 ACCEPT", extra=""):
    """A MISSION.md as references/mission.md shapes it: prose only, no tables."""
    return f"""# T — mission

Mode: {mode}
Last architect pass: 2026-11-07 · Last ambition review: {review}

## Operator intent (verbatim)

{intent}

## End state

{end_state}
{extra}
## Approval flow

Build directly.

## Real boundaries

- No money.

## Exemplar

Pinned unit.

## Not this

- Trap one.
- Trap two.
"""


def ws(ident, state="open", size=(40, 80), **extra):
    """A reach workstream finished by one check, `<id>-C` (a `check` reading of 1 finishes it)."""
    row = {"id": ident, "title": f"Land {ident} end to end", "shape": "reach", "state": state, "size_hours": list(size),
           "showcase": f"{ident} demo runs live",
           "measure": {"name": "checks passed", "metric": "check", "unit": "checks"}, "judge": {"kind": "checks"},
           "finish": {"checks": [f"{ident}-C"]}}
    return row | extra


def topic_model(name, workstreams=None, **extra):
    workstreams = workstreams if workstreams is not None else [ws("A1"), ws("A2", size=(30, 60)), ws("A3", "landed"),
                                                               ws("A4", size=(25, 25))]
    return {"schema": "research-desk.topic-model/v1", "topic": name, "workstreams": workstreams,
            "checks": [{"id": f"{w['id']}-C", "name": f"{w['id']} runs", "workstream": w["id"], "targets": ["host"]}
                       for w in workstreams if w["shape"] == "reach"]} | extra


def write_topic(home: Path, name: str, mission_text: str | None = None, model: dict | None = None,
                readme="See [mission](MISSION.md).\n\n<!-- model:status:start (generated) -->\n<!-- model:status:end -->\n"):
    d = home / "topics" / name
    (d / "model").mkdir(parents=True, exist_ok=True)
    if mission_text is not None:
        (d / "MISSION.md").write_text(mission_text, encoding="utf-8")
    if model is not False:
        (d / "model" / "MODEL.json").write_text(json.dumps(model or topic_model(name), indent=2), encoding="utf-8")
    if readme is not None:
        (d / "README.md").write_text(readme, encoding="utf-8")
    return d


def check_reading(ident, value=1, at="2026-12-03T10:00:00Z"):
    return {"at": at, "ws": ident, "reading": "good", "metric": "check", "value": value, "unit": "checks",
            "check": f"{ident}-C", "target": "host", "source": {"kind": "checks", "ref": f"checks:{ident}"}}


def live_commission(home: Path, cid: str, rows, *, age_hours=0.0):
    """A commission whose STATE.md was written `age_hours` ago and whose PACKET.json plans `rows` ((topic, ws))."""
    folder = home / "cohorts" / cid
    folder.mkdir(parents=True, exist_ok=True)
    (folder / "PACKET.json").write_text(json.dumps({"schema": "research-desk.packet/v1", "commission_id": cid,
                                                    "plan": {"rows": [{"topic": t, "ws": w} for t, w in rows]}}))
    (folder / "STATE.md").write_text("Manager: portfolio steward; last blocker removed none\nGoal: active\n")
    stamp = time.time() - age_hours * 3600
    os.utime(folder / "STATE.md", (stamp, stamp))


class MissionCheckTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.home = Path(self.tmp.name)
        (self.home / "topics").mkdir()

    def topic(self, name, mission_text=None, model=None, **kw):
        return write_topic(self.home, name, mission() if mission_text is None else mission_text, model, **kw)

    def report(self, name):
        return next(r for r in mc.portfolio(self.home, name))

    def run_check(self, *extra):
        with contextlib.redirect_stdout(io.StringIO()):
            return mc.main([str(self.home), *extra])

    def test_score_projects_today_target_and_keeps_trend_unknown(self):
        self.topic("score-a")
        board = [{"rows": [{"enrollment": {"effortRef": "effort:a", "destinationRef": "path:topics/score-a/GOAL.md"},
                            "outcome": {"path": "topics/score-a", "state": "available",
                                        "currentValue": 7, "destinationMetric": "accepted checks",
                                        "destinationOp": ">=", "destinationTarget": 10}}]}]
        result = mc.score_report(self.home, board)
        row = result["topics"][0]
        self.assertEqual((row["today"], row["target"]),
                         (7, {"metric": "accepted checks", "op": ">=", "value": 10}))
        self.assertIsNone(row["trend"])
        self.assertIn("no historical trend", row["gaps"][0])

    def test_score_empty_history_is_unknown_not_zero_or_flatline(self):
        self.topic("score-a")
        board = [{"rows": [{"enrollment": {"effortRef": "effort:a", "destinationRef": "path:topics/score-a/GOAL.md"},
                            "goalHome": {"path": "topics/score-a", "state": "partial",
                                         "destinationMetric": "accepted checks", "destinationOp": ">=",
                                         "destinationTarget": 10}}]}]
        row = mc.score_report(self.home, board)["topics"][0]
        self.assertIsNone(row["today"])
        self.assertIsNone(row["trend"])
        self.assertIn("GoalHome current value is unknown", row["gaps"])
        self.assertIn("Agent Manager effort board exposes no historical trend", row["gaps"])

    def test_score_covers_every_real_topic_and_reports_missing_measurements(self):
        self.topic("score-a")
        self.topic("score-b")
        result = mc.score_report(self.home, [{"rows": []}])
        self.assertEqual({r["topic"] for r in result["topics"]}, {"score-a", "score-b"})
        for row in result["topics"]:
            self.assertEqual((row["today"], row["target"], row["trend"]), (None, None, None))
            self.assertTrue(any("no Agent Manager effort" in gap for gap in row["gaps"]))
            self.assertEqual(row["next_owner"], "Agent Manager / Research Desk instrumentation: enroll the topic GoalHome and expose epoch history")

    def test_score_ignores_a_known_fault_with_non_topic_destination(self):
        self.topic("score-a")
        result = mc.score_report(self.home, [{"rows": [{"enrollment": {"effortRef": "effort:fault",
                            "destinationRef": "path:.vrooli/work/delivery/fault"},
                            "goalHome": {"path": ".vrooli/work/delivery/fault", "current": {"value": 999},
                                         "destination": {"metric": "wrong", "target": 1}}}]}])
        row = result["topics"][0]
        self.assertIsNone(row["today"])
        self.assertIn("no Agent Manager effort", row["gaps"][0])

    def test_score_source_failure_is_nonzero_and_explicit(self):
        with contextlib.redirect_stderr(io.StringIO()) as err:
            with unittest.mock.patch.object(mc, "render_score", side_effect=RuntimeError("Agent Manager effort board exited 2: known fault")):
                rc = mc.main(["--score"])
        self.assertEqual(rc, 1)
        self.assertIn("known fault", err.getvalue())

    def test_score_gate_rejects_incomplete_topic_coverage_or_unexplained_unknowns(self):
        row = {"topic": "score-a", "today": None, "target": None, "trend": None,
               "source": "Agent Manager effort board", "gaps": [], "next_owner": "instrumentation"}
        report = {"source": "Agent Manager effort board", "topics": [row]}
        self.assertTrue(any("coverage mismatch" in x for x in mc.score_report_problems(report, ["score-a", "score-b"])))
        self.assertTrue(any("unknown today lacks" in x for x in mc.score_report_problems(report, ["score-a"])))

    def test_strict_score_fails_when_a_topic_is_unknown(self):
        self.topic("score-a")
        report = {"topics": [{"topic": "score-a", "today": None, "target": None, "trend": None,
                              "source": "Agent Manager effort board", "gaps": ["unavailable"]}]}
        with unittest.mock.patch.object(mc, "render_score", return_value=report), \
             unittest.mock.patch("sys.stdout"):
            self.assertEqual(mc.main(["--score", "--strict-score"]), 1)

    def test_status_words_come_from_the_model_and_its_finish_lines(self):
        self.topic("t", model=topic_model("t", [ws("A1"), ws("A2"), ws("A3", "landed"), ws("A4", "paused"),
                                                ws("A5", "proposed"), ws("A6", "declined"), ws("A7", "retired")]))
        with (self.home / "topics/t/model/readings.jsonl").open("w") as fh:
            fh.write(json.dumps(check_reading("A2")) + "\n")  # A2's one finish check passes: it landed
        rep = self.report("t")
        self.assertEqual({w.ident: w.status for w in rep.workstreams},
                         {"A1": "open", "A2": "landed", "A3": "landed", "A4": "paused", "A5": "proposed",
                          "A6": "declined", "A7": "retired"})
        self.assertEqual((rep.finished(), rep.count("landed")), (1, 2))  # A3 landed before the model; A2 by its check
        self.assertNotIn("waiting-operator", mc.STATUSES)
        self.assertNotIn("waiting-time", mc.STATUSES)

    def test_active_means_a_live_commission_plans_the_workstream(self):
        self.topic("act")
        self.assertEqual(self.report("act").count("active"), 0)
        live_commission(self.home, "c1", [("act", "A2")])
        self.assertEqual([w.ident for w in self.report("act").workstreams if w.status == "active"], ["A2"])
        live_commission(self.home, "c1", [("act", "A2")], age_hours=mc.LIVE_WRITE_HOURS + 1)  # the window ended
        self.assertEqual(self.report("act").count("active"), 0)

    def test_a_fresh_post_closeout_write_does_not_reopen_the_window(self):
        self.topic("act")
        live_commission(self.home, "c1", [("act", "A2")])
        state = self.home / "cohorts/c1/STATE.md"
        state.write_text("Goal: active\nallowance_end: 2001-01-01T00:00:00Z\n")
        self.assertEqual(self.report("act").count("active"), 0)
        state.write_text("Goal: paused\nallowance_end: 2999-01-01T00:00:00Z\n")
        self.assertEqual(self.report("act").count("active"), 0)
        state.write_text("Goal: active\nallowance_end: 2999-01-01T00:00:00Z\n")
        self.assertEqual(self.report("act").count("active"), 1)

    def test_an_older_packet_names_its_workstreams_by_order_or_target(self):
        self.assertEqual(mc.planned({"spec": {"order": {"t": ["A1"]}, "landing_targets": [{"topic": "u", "id": "B2"}]}}),
                         [("t", "A1"), ("u", "B2")])
        self.assertEqual(mc.planned({"plan": {"rows": [{"topic": "t", "ws": "A3"}]}, "spec": {"order": {"t": ["A1"]}}}),
                         [("t", "A3")])

    def test_json_carries_the_model_fields_per_row_and_per_topic(self):
        self.topic("rows", model=topic_model("rows", [ws("A1", serves=[{"ref": "step:O3:M1"}]),
                                                      ws("A2"), ws("A3", "landed")],
                                             later=[{"id": "L1", "outcome": "Later work", "size_hours": [20, 40]}],
                                             dimensions=[{"id": "D1", "name": "Reach", "target": "all"}]))
        (self.home / "topics/rows/model/BUDGET.json").write_text(json.dumps({
            "schema": "research-desk.budget/v2", "as_of": dt.date.today().isoformat(), "stale_after_days": 14,
            "needed_by": [{"ref": "step:O3:M1", "date": "2027-01-31", "from": "step wanted date"}], "limits": []}))
        out = self.report("rows").as_dict()
        self.assertEqual(out["workstream_rows"][0], {
            "id": "A1", "destination": "Land A1 end to end", "magnitude": "40–80 agent-hours", "showcase": "A1 demo runs live",
            "status": "open", "shape": "reach", "next_move": "measure",
            "why": "No finish check result is recorded. Bind or cite evidence for A1-C on host first. "
                   "None of the 1 unrun targets has a command or results source.",
            "behind": None, "needed_by": "2027-01-31",
            "finish": "open"})
        self.assertEqual((out["model_ok"], out["status_at"], out["behind"], out["finished"]), (True, None, 0, 0))
        self.assertEqual(out["later"], [{"id": "L1", "outcome": "Later work", "magnitude": "20–40 agent-hours"}])
        self.assertEqual(out["dimensions"], [{"id": "D1", "name": "Reach", "target": "all"}])
        self.assertEqual(out["open_hours"], 80 + 80 + 40)  # remaining size of each open row plus the Later row
        self.assertEqual(out["workstreams"]["later"], 1)
        for gone in ("landed_10d", "last_landed_at", "open_hours_low"):
            self.assertNotIn(gone, out)
        self.assertNotIn("waiting-operator", out["workstreams"])

    def test_remaining_hours_come_from_the_pace_engine_never_recomputed(self):
        self.topic("pace", model=topic_model("pace", [ws("A1")]))
        engine = model_pace.pace_of

        def pace_of(*args):  # the engine's remaining hours, unlike size_hours high less hours spent (80)
            return engine(*args) | {"remaining_hours": [3, 7.5]}

        with unittest.mock.patch.object(model_pace, "pace_of", pace_of):
            out = self.report("pace")
        self.assertEqual(out.workstreams[0].remaining, 7.5)
        self.assertEqual(out.as_dict()["open_hours"], 7.5)

    def test_status_at_reads_the_certified_status_and_flags_it_stale(self):
        d = self.topic("st")
        self.assertTrue(any("no certified STATUS.json" in w for w in self.report("st").warnings))
        status = {"computed_at": "2026-12-04T12:00:00Z",
                  "model_sha256": mc.model.hashlib.sha256((d / "model/MODEL.json").read_bytes()).hexdigest()}
        (d / "model/STATUS.json").write_text(json.dumps(status))
        rep = self.report("st")
        self.assertEqual(rep.status_at, "2026-12-04T12:00:00Z")
        self.assertFalse(any("STATUS.json" in w for w in rep.warnings), rep.warnings)
        (d / "model/moves.jsonl").write_text("")
        future = time.time() + 60
        os.utime(d / "model/moves.jsonl", (future, future))
        self.assertTrue(any("older than moves.jsonl" in w for w in self.report("st").warnings))

    def test_a_topic_without_a_model_is_an_error(self):
        self.topic("bare", model=False)
        rep = self.report("bare")
        self.assertTrue(any("no model/MODEL.json" in e for e in rep.errors), rep.errors)
        self.assertFalse(rep.model_ok)
        self.assertEqual(self.run_check(), 1)

    def test_a_broken_model_is_an_error_and_a_bad_reading_line_a_warning(self):
        broken = topic_model("broken")
        broken["workstreams"][0]["shape"] = "wander"
        self.topic("broken", model=broken)
        self.assertTrue(any(e.startswith("model: MODEL.json") for e in self.report("broken").errors))
        self.topic("noisy")
        (self.home / "topics/noisy/model/readings.jsonl").write_text("not json\n")
        rep = self.report("noisy")
        self.assertEqual(rep.errors, [])
        self.assertFalse(rep.model_ok)
        self.assertTrue(any(w.startswith("model: readings.jsonl:1 ignored") for w in rep.warnings), rep.warnings)

    def test_mission_tables_beside_the_model_are_two_systems(self):
        tables = "\n## Scorecard\n\n| D | T |\n|---|---|\n\n## Workstreams\n\n| ID |\n|---|\n\n## Later\n\n- x\n"
        self.topic("two", mission(extra=tables).replace("Mode: build", "Mode: build\nRetired: 2026-11-01 — done"))
        rep = self.report("two")
        message = "MISSION.md still carries a Scorecard table, a Workstreams table, a Later list, a `Retired:` line"
        self.assertTrue(any(e.startswith(message) for e in rep.errors), rep.errors)  # an error: it refuses a launch
        self.assertFalse(any(w.startswith(message) for w in rep.warnings))
        self.assertEqual(rep.retired, "")  # retirement is the model's; the stale line retires nothing

    def test_retired_topic_is_reported_not_failed(self):
        self.topic("done", model=topic_model("done", [ws("A1", "landed"), ws("A2", "declined")],
                                             retired={"on": "2026-11-15", "why": "every workstream landed",
                                                      "reopen_if": "a regression"},
                                             later=[{"id": "L1", "outcome": "x", "size_hours": [20, 40]}]))
        rep = self.report("done")
        self.assertEqual(rep.errors, [])
        self.assertEqual(rep.retired, "2026-11-15 — every workstream landed; reopen if a regression")
        self.assertEqual([(w.ident, w.status) for w in rep.workstreams], [("A1", "landed"), ("A2", "retired")])  # keeps its landing
        self.assertEqual((rep.later, rep.open_hours()), ([], 0))
        self.assertIn("| [done (retired)](topics/done/MISSION.md) | build | 0 | 0 | 0 | 1 | 0 | never |", mc.render_markdown([rep]))

    def test_open_work_counts_decide_errors_and_warnings(self):
        self.topic("thin", model=topic_model("thin", [ws("A1"), ws("A2", "landed")]))
        thin = self.report("thin")
        self.assertEqual(thin.errors, [])
        self.assertTrue(any("keep at least two" in w for w in thin.warnings), thin.warnings)
        self.topic("held", model=topic_model("held", [ws("A1", "paused"), ws("A2", "landed")]))
        held = self.report("held")  # paused by decision: a state, not a defect
        self.assertEqual(held.errors, [])
        self.assertTrue(any(w.startswith("paused:") for w in held.warnings), held.warnings)
        self.topic("unplanned", model=topic_model("unplanned", [ws("A1", "proposed"), ws("A2", "paused")]))
        self.assertTrue(any("nothing to plan" in e for e in self.report("unplanned").errors))
        self.topic("over", model=topic_model("over", [ws("A1", "landed"), ws("A2", "retired")]))
        over = self.report("over")
        self.assertEqual(over.errors, [])
        self.assertTrue(any("record the topic's retirement" in w for w in over.warnings), over.warnings)

    def test_task_sized_workstream_warns(self):
        self.topic("sizes", model=topic_model("sizes", [ws("A1", size=(4, 8)), ws("A2"), ws("A3")]))
        self.assertTrue(any(w.startswith("A1: 8 h is a task") for w in self.report("sizes").warnings))

    def test_mission_prose_checks(self):
        self.topic("para", mission(intent="The operator wants a good foundation."))
        self.assertTrue(any("quoted operator words" in w for w in self.report("para").warnings))
        self.topic("shrink", mission(end_state="A decision-ready foundation for later work."))
        self.assertTrue(any("decision-ready" in w for w in self.report("shrink").warnings))
        self.topic("evid", mission(mode="evidence", end_state="A decision-ready foundation for later work."))
        self.assertFalse(any("decision-ready" in w for w in self.report("evid").warnings))
        self.topic("pend", mission(review="pending (next commission)"))
        self.assertTrue(any("ambition review pending" in w for w in self.report("pend").warnings))
        self.topic("bad", mission(mode="study"))
        self.assertTrue(any("Mode line" in e for e in self.report("bad").errors))
        self.topic("cut", mission().replace("## Exemplar\n\nPinned unit.\n", ""))
        self.assertIn("section '## Exemplar' missing or empty", self.report("cut").errors)
        self.topic("big", mission(end_state="Everything works end to end at full scale. " * 1200))
        self.assertTrue(any("over the" in w for w in self.report("big").warnings))
        self.assertEqual(self.report("big").errors, [])

    def test_readme_receipts_missing_link_and_status_block(self):
        receipts = "".join(f"## Cohort update — 2026-11-0{i}\n\nx\n" for i in range(1, 5))
        self.topic("log", readme="# Topic\n\n" + receipts)
        warnings = self.report("log").warnings
        for needle in ("README does not link MISSION.md", "receipt headings", "no model status block"):
            self.assertTrue(any(needle in w for w in warnings), (needle, warnings))

    def test_missing_mission_is_an_error(self):
        write_topic(self.home, "bare")
        self.assertIn("MISSION.md missing (references/mission.md)", self.report("bare").errors)

    def test_symlinked_alias_selects_owner_and_dot_folders_are_not_topics(self):
        self.topic("real")
        topics = self.home / "topics"
        (topics / "real" / "background").mkdir()
        (topics / "alias").symlink_to("real")
        (topics / "nested").symlink_to("alias/background")
        (topics / "outside").symlink_to("..")
        (topics / "dangling").symlink_to("missing")
        (topics / ".pytest_cache").mkdir()
        self.assertEqual(mc.topics(self.home, None), [topics / "real"])
        self.assertEqual(mc.topics(self.home, "alias"), [topics / "real"])
        self.assertEqual(mc.topics(self.home, "nested"), [topics / "real"])
        for name in ("outside", "dangling"):
            with self.assertRaises(SystemExit):
                mc.topics(self.home, name)

    def test_portfolio_table_and_write_readme(self):
        self.topic("a")
        live_commission(self.home, "c1", [("a", "A1")])
        table = mc.render_markdown(mc.portfolio(self.home))
        self.assertIn("| Topic | Mode | Open | Active | Behind | Landed | Open agent-hours | Status computed |", table)
        self.assertIn("| [a](topics/a/MISSION.md) | build | 2 | 1 | 0 | 1 | 165 | never |", table)
        (self.home / "README.md").write_text(f"intro\n{mc.PORTFOLIO_START}\nstale\n{mc.PORTFOLIO_END}\noutro\n")
        self.assertEqual(self.run_check("--write-readme"), 0)
        text = (self.home / "README.md").read_text()
        self.assertNotIn("stale", text)
        self.assertTrue(text.startswith("intro\n") and text.endswith("outro\n"))
        (self.home / "README.md").write_text("no markers\n")
        with self.assertRaises(SystemExit):
            self.run_check("--write-readme")
        self.assertEqual((self.home / "README.md").read_text(), "no markers\n")

    def test_the_wave_one_topic_models_check_clean(self):
        """The real wave-1 models in testdata/model with a prose mission each."""
        shutil.rmtree(self.home / "topics")
        shutil.copytree(DATA, self.home / "topics")
        for d in (self.home / "topics").iterdir():
            (d / "MISSION.md").write_text(mission())
            (d / "README.md").write_text("[mission](MISSION.md)\n<!-- model:status:start (generated) -->\n<!-- model:status:end -->\n")
        for rep in mc.portfolio(self.home):
            with self.subTest(topic=rep.topic):
                self.assertEqual(rep.errors, [])
                self.assertTrue(rep.model_ok)
                self.assertTrue(rep.workstreams)
                self.assertTrue(all(w.status in mc.STATUSES and w.shape for w in rep.workstreams))


class VerdictProvenanceTest(unittest.TestCase):
    def test_pasted_stance_unsourced_and_corrected_verdicts(self):
        with tempfile.TemporaryDirectory() as tmp:
            home = Path(tmp)
            reviews = home / "reviews"
            stance = "Note how the agent spent most of its time trying to progress our work directly."
            for rid, topic in (("r1", "alpha"), ("r2", "beta")):
                (reviews / rid).mkdir(parents=True)
                (reviews / rid / "VERDICTS.md").write_text(
                    f"# Verdicts\n\n### 2026-11-14T05:09:15Z · verdict {topic} · via hand\n{stance}\n")
            (reviews / "r3").mkdir()
            (reviews / "r3" / "VERDICTS.md").write_text(
                "# Verdicts\n\n### 2026-11-12T16:20:00Z · verdict gamma, delta · via hand\nOne joint verdict.\n\n"
                "### 2026-11-16T09:00:00Z · verdict gamma · via hand\nKeep going.\n")
            reps = [mc.TopicReport(t) for t in ("alpha", "beta", "gamma", "delta")]
            mc.check_verdicts(home, reps)
            warn = {r.topic: r.warnings for r in reps}
            self.assertIn("separate topic verdicts", " ".join(warn["alpha"]))  # one stance filed per topic
            self.assertIn("separate topic verdicts", " ".join(warn["beta"]))
            self.assertEqual(warn["delta"], [])                                # a joint verdict is the operator's choice
            self.assertIn("no Source: line", " ".join(warn["gamma"]))         # new and unsourced
            with (reviews / "r2" / "VERDICTS.md").open("a") as f:
                f.write("\n### 2026-11-15T08:20:00Z · provenance correction · via audit (not an operator verdict)\nA delegate.\n")
            reps = [mc.TopicReport(t) for t in ("alpha", "beta")]
            mc.check_verdicts(home, reps)
            self.assertEqual([r.warnings for r in reps], [[], []])            # the correction voids it; alpha stands alone


if __name__ == "__main__":
    unittest.main()
