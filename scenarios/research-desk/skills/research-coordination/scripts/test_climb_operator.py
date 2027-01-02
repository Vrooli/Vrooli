"""Climb judging and the operator's words (MODEL.md, Climb judging and Operator events). Run: python3 -I test_climb_operator.py.

Every case starts from the book fixture with synthetic absolute scores (NB1: the operator rated nb-print-wrap@v1
over nb-birding-page@v1 and called the birding page unpublishable; critic nb4-blind scored both versions, the three
frozen Book Dash peers, and v3's blind comparisons). Each planted fault changes one thing and must flip the claim in
Python and be refused by Lean when the old claim is kept.
"""

from __future__ import annotations

import copy
import datetime as dt
import io
import json
import shutil
import sys
import tempfile
import unittest
from concurrent.futures import ThreadPoolExecutor
from contextlib import redirect_stderr, redirect_stdout
from fractions import Fraction
from pathlib import Path

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).resolve().parent))
import model  # noqa: E402
import model_verify as mv  # noqa: E402
from research_model import climb, operator  # noqa: E402
from research_model.quantities import wilson  # noqa: E402

DATA = Path(__file__).resolve().parent / "testdata" / "model"
BOOKS = "niche-book-production"
NOW = dt.datetime(2026, 12, 4, 12, 0, tzinfo=dt.timezone.utc)


def lean_missing() -> str | None:
    try:
        lean = mv.runner.toolchain()
    except mv.VerificationUnavailable as exc:
        return str(exc)
    return None if Path(lean).is_file() or shutil.which(lean) else f"{lean} is not installed"


class Home(unittest.TestCase):
    """A fresh copy of the real topic per test; the model's own verbs write to it."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.home = Path(self.tmp.name)
        shutil.copytree(DATA / BOOKS, self.home / "topics" / BOOKS)
        self.dir = self.home / "topics" / BOOKS / "model"

    def tearDown(self):
        self.tmp.cleanup()

    def run_main(self, *args):
        out, err = io.StringIO(), io.StringIO()
        with redirect_stdout(out), redirect_stderr(err):
            code = model.main([*args, "--home", str(self.home)])
        return code, out.getvalue() + err.getvalue()

    def say(self, kind, *args, quote="Not good enough to sell.", source="chat"):
        return self.run_main("operator", kind, "--topic", BOOKS, "--quote", quote, "--source", source, *args)

    def status(self):
        topic = model.Topic(self.home, BOOKS)
        self.assertEqual(model.blocking(topic), [])
        return model.evaluate(topic, NOW)

    def nb1(self):
        return next(w for w in self.status()[0]["workstreams"] if w["id"] == "NB1")

    def readings(self, keep=lambda r: True, add=()):
        path = self.dir / "readings.jsonl"
        rows = [json.loads(line) for line in path.read_text().splitlines() if line.strip()]
        path.write_text("".join(json.dumps(r) + "\n" for r in [*filter(keep, rows), *add]))

    def edit_model(self, change):
        path = self.dir / "MODEL.json"
        data = json.loads(path.read_text())
        change(data)
        path.write_text(json.dumps(data))


def critic(version, value, at="2026-12-03T12:00:00Z", **extra):
    """A planted critic reading by the topic's real critic."""
    return {"at": at, "ws": "NB1", "reading": "good", "metric": extra.pop("metric", "critic_score"), "value": value,
            "unit": extra.pop("unit", "absolute"), "version": version, "judge": "critic:nb4-blind",
            "source": {"kind": "deliverable-records", "ref": f"planted:{version}"}, **extra}


NO_OPERATOR = lambda r: r.get("judge") != "operator"  # noqa: E731  (no operator ratings or verdicts)


class OperatorVerb(Home):
    def test_words_are_stored_verbatim_with_their_source(self):
        quote = "  absolute garbage — «no one would pay»\n"
        code, out = self.say("veto", "--ws", "NB1", "--version", "nb-print-wrap@v3", quote=quote, source="needs-you:ask-7")
        self.assertEqual(code, 0, out)
        line = json.loads((self.dir / "operator.jsonl").read_text())
        self.assertEqual((line["quote"], line["source"], line["kind"]), (quote, "needs-you:ask-7", "veto"))
        self.assertIn("never ready", out)

    def test_refusals_name_what_is_missing_and_nothing_is_written(self):
        cases = {
            "blank words": (("veto", "--ws", "NB1", "--version", "v"), {"quote": "   "}, "verbatim"),
            "payload": (("rate", "--ws", "NB1", "--version", "nb-print-wrap@v3"), {}, "rate needs score"),
            "workstream": (("veto", "--ws", "NB99", "--version", "v"), {}, "unknown workstream NB99"),
            "source": (("veto", "--ws", "NB1", "--version", "v"), {"source": "hallway"}, "source"),
            "decide": (("decide", "--ws", "NB1", "--ask", "ask-1", "--choice", "land"), {}, "decide needs packet_hash"),
            "copy": (("anchor", "--side", "above", "--path", "inputs/peers/missing.pdf"), {}, "needs a local copy"),
            "both caps": (("prioritise", "--ws", "NB1", "--share", "0.5", "--budget-h", "2"), {}, "not both"),
        }
        for name, (args, kw, why) in cases.items():
            with self.subTest(case=name):
                code, out = self.say(*args, **kw)
                self.assertEqual(code, 1, out)
                self.assertIn(why, out)
        self.assertFalse((self.dir / "operator.jsonl").exists())

    def test_a_hand_edited_bad_line_is_reported_and_never_used(self):
        (self.dir / "operator.jsonl").write_text('{"at": "2026-12-03T00:00:00Z", "kind": "veto", "source": "chat", '
                                                 '"ws": "NB1", "version": "nb-print-wrap@v3"}\n')
        topic = model.Topic(self.home, BOOKS)
        self.assertEqual(topic.operator, [])
        self.assertTrue(any(p.startswith("operator.jsonl:1 ignored") for p in topic.problems))
        self.assertEqual(model.blocking(topic), [], "a bad line is reported, not blocking")

    def test_redirect_sets_a_stance_version_shown_first_and_read_by_the_premise_hook(self):
        before = dt.datetime.now(dt.timezone.utc) - dt.timedelta(seconds=1)
        self.say("redirect", "--stance", "Sell-ready books only.", "--workstreams", "NB1", quote="stop polishing")
        self.say("redirect", "--stance", "Print first.", quote="print first")
        topic = model.Topic(self.home, BOOKS)
        self.assertEqual([e["stance_version"] for e in operator.redirects(topic, "NB1")], [1, 2])
        self.assertEqual([e["stance_version"] for e in operator.redirects(topic, "NB7")], [2])
        self.assertEqual(operator.redirected_since(topic, "NB1", before)["stance"], "Print first.")
        self.assertIsNone(operator.redirected_since(topic, "NB1", dt.datetime.now(dt.timezone.utc)))
        code, out = self.run_main("explain", "--topic", BOOKS)
        self.assertEqual(code, 0, out)
        self.assertTrue(out.startswith('Operator stance v2'), out[:200])

    def test_prioritise_orders_the_window_plan_and_caps_its_hours(self):
        first = [r["ws"] for r in model.plan(self.home, [BOOKS], 40, 4, NOW)["rows"]]
        last = first[-1]
        self.say("prioritise", "--ws", last, "--budget-h", "1.5", quote=f"{last} first")
        plan = model.plan(self.home, [BOOKS], 40, 4, NOW)
        rows = [r for r in plan["rows"] if r["urgency"] is None]
        self.assertEqual(rows[0]["ws"], last, "his priority leads its urgency class")
        self.assertEqual(rows[0]["hours"], 1.5)
        self.assertEqual(model_verify_status(plan), "verified")

    def test_decide_is_stored_for_closure(self):
        code, out = self.say("decide", "--ws", "NB1", "--ask", "ask-9", "--packet-hash", "ab" * 32, "--choice",
                             "continue", "--target", '{"tier": 1}', quote="keep going")
        self.assertEqual(code, 0, out)
        [e] = operator.decisions(model.Topic(self.home, BOOKS), "NB1")
        self.assertEqual((e["choice"], e["target"], e["packet_hash"]), ("continue", {"tier": 1}, "ab" * 32))


def model_verify_status(plan: dict) -> str | None:
    return None if SKIP else mv.receipt(plan["summary"])["status"]


class Calibration(Home):
    def test_absolute_operator_order_calibrates_the_critic(self):
        w = self.nb1()
        self.assertEqual((w["judge"]["calibration_basis"], w["judge"]["calibrated"]), ("operator", True))

    def test_relative_preference_survives_without_certifying_the_critic(self):
        # Aquila's 8.5 meant better than earlier attempts. Replay on isolated versions with a planted control.
        self.readings(NO_OPERATOR)
        for version, score in (("nb-print-wrap@v1", "6"), ("nb-print-wrap@v3", "8.5")):
            code, out = self.say("rate", "--ws", "NB1", "--version", version, "--score", score, "--scale", "relative")
            self.assertEqual(code, 0, out)
            self.assertIn("relative feedback", out)
        status, summary = self.status()
        w = nb1(status)
        self.assertEqual([(r["score"], r["scale"]) for r in w["progress"]["rated"]], [(6, "relative"), (8.5, "relative")])
        self.assertEqual(w["operator"]["rated"], ["nb-print-wrap@v1", "nb-print-wrap@v3"])
        self.assertEqual((w["judge"]["agreement"]["pairs"], w["judge"]["calibration_basis"]), (0, None))
        self.assertIsNone(w["measure"]["value"])
        self.assertIn("absolute", w["next"]["why"])
        if not SKIP:
            self.assertEqual(outcome(summary), "verified")

    def test_scale_correction_removes_the_pair_without_erasing_the_veto(self):
        self.say("rate", "--ws", "NB1", "--version", "nb-birding-page@v1", "--score", "3", "--scale", "relative")
        w = self.nb1()
        self.assertEqual((w["judge"]["agreement"]["pairs"], w["judge"]["calibrated"]), (0, False))
        self.assertFalse(w["progress"]["rated"][0]["publish_as_is"])
        self.assertEqual(w["judge"]["agreement"]["anchors"]["below"], 1)

    def test_a_relative_rating_cannot_reverse_a_valid_absolute_pair(self):
        self.say("rate", "--ws", "NB1", "--version", "nb-print-wrap@v3", "--score", "1", "--scale", "relative")
        w = self.nb1()
        self.assertEqual((w["judge"]["agreement"]["pairs"], w["judge"]["calibrated"]), (1, True))

    def test_no_numeric_pair_without_a_declared_release_scale_on_both_sides(self):
        rs = [critic("a", 8), critic("b", 6)]
        rs += [dict(r, judge="operator") for r in rs]
        for row in range(len(rs)):
            for scale in ("relative", "unstated", "score/10"):
                with self.subTest(row=row, scale=scale):
                    cal = climb.calibration("critic:nb4-blind", rs + [dict(rs[row], unit=scale)], set())
                    self.assertEqual((cal["agreement"]["pairs"], cal["basis"], cal["calibrated"]), (0, None, False))

    def test_planted_operator_rate_contradicting_the_critic_uncalibrates_it(self):
        self.say("rate", "--ws", "NB1", "--version", "nb-print-wrap@v3", "--score", "1", "--scale", "absolute")
        w = self.nb1()
        self.assertFalse(w["judge"]["calibrated"])
        self.assertEqual((w["next"]["rung"], w["next"]["move"]), (1, "measure"))
        self.assertIn("against him", w["next"]["why"])
        self.assertEqual(w["operator"]["rated"], ["nb-print-wrap@v3"])

    def test_planted_veto_of_a_version_the_critic_gave_a_win_uncalibrates_it(self):
        self.say("veto", "--ws", "NB1", "--version", "nb-print-wrap@v3")
        w = self.nb1()
        self.assertFalse(w["judge"]["agreement"]["unpublishable_below"])
        self.assertFalse(w["judge"]["calibrated"])
        self.assertEqual(w["operator"]["vetoed"], ["nb-print-wrap@v3"])

    def test_planted_seeded_only_critic_judging_good_is_uncalibrated(self):
        self.readings(NO_OPERATOR, [critic(f"seed-{i}", 1, metric="seeded_defect", unit="found", target=f"d{i}")
                                    for i in range(3)])
        w = self.nb1()
        self.assertEqual((w["judge"]["calibration_basis"], w["judge"]["calibrated"]), ("seeded", False))
        self.assertIn("seeded defects cannot calibrate a craft critic", w["next"]["why"])

    def anchored(self, below_scores):
        """No operator ratings; the three frozen Book Dash peers are above-anchors (scored as ref:), two operator
        below-anchors with planted scores; the vetoed birding page is the third below."""
        self.readings(lambda r: NO_OPERATOR(r) or r["metric"] == "publish_as_is",
                      [critic(f"anchor:dull-{i}", s) for i, s in enumerate(below_scores)])
        self.edit_model(lambda m: m["references"].__setitem__("anchors", [
            {"id": i, "side": "above", "path": f"inputs/peers/{i}.pdf", "frozen_on": "2026-12-02",
             "frozen_by": "NB4 reviewer (not a maker)"} for i in ("bookdash-elephant", "bookdash-river", "bookdash-moon")]))
        for i in range(len(below_scores)):
            (self.dir.parent / f"dull-{i}.txt").write_text("planted below-anchor copy")
            code, out = self.say("anchor", "--side", "below", "--path", f"dull-{i}.txt", "--id", f"dull-{i}")
            self.assertEqual(code, 0, out)
        return self.nb1()

    def test_anchors_on_both_sides_calibrate_a_craft_critic_without_the_operator(self):
        w = self.anchored([5, 4.5])
        self.assertEqual(w["judge"]["agreement"]["anchors"], {"above": 3, "below": 3, "needed": 3, "ordered": True,
                                                                   "registered": {"above": 3, "below": 3}})
        self.assertEqual((w["judge"]["calibration_basis"], w["judge"]["calibrated"]), ("anchors", True))

    def test_relative_feedback_preserves_independent_anchors_but_cannot_replace_one(self):
        self.anchored([5, 4.5])
        self.say("rate", "--ws", "NB1", "--version", "nb-print-wrap@v3", "--score", "1", "--scale", "relative")
        self.assertEqual(self.nb1()["judge"]["calibration_basis"], "anchors")
        self.readings(add=[critic("anchor:dull-0", 1, unit="relative")])
        w = self.nb1()
        self.assertEqual((w["judge"]["agreement"]["anchors"]["below"], w["judge"]["calibrated"]), (2, False))

    def test_planted_below_anchor_scored_over_an_above_anchor_uncalibrates(self):
        w = self.anchored([5, 9.05])  # above bookdash-river's 8.8
        self.assertEqual((w["judge"]["calibration_basis"], w["judge"]["calibrated"]), ("anchors", False))
        self.assertIn("below-anchor at or above an above-anchor", w["next"]["why"])

    def test_anchors_freeze_and_need_a_local_copy(self):
        self.anchored([5, 4.5])
        status, _ = self.status()
        (self.dir / "STATUS.json").write_text(json.dumps(status))
        self.assertEqual({a["id"] for a in status["anchors"]} >= {"dull-0", "bookdash-moon"}, True)
        (self.dir.parent / "dull-0.txt").unlink()
        topic = model.Topic(self.home, BOOKS)
        self.assertIn(f"{climb.ANCHOR_UNACQUIRED}: dull-0 (dull-0.txt); attach a copy", topic.problems)
        self.edit_model(lambda m: m["references"].pop("anchors"))
        self.assertTrue(any("anchor bookdash-moon was removed" in p for p in model.blocking(model.Topic(self.home, BOOKS))))


class Readiness(unittest.TestCase):
    def test_lower_bound_matches_the_displayed_wilson_interval(self):
        for n in range(1, 13):
            for halves in range(0, 2 * n + 1):
                wins = Fraction(halves, 2)
                for bar in (Fraction(1, 2), Fraction(2, 3)):
                    low = wilson(float(wins), n)[0]
                    if abs(low - float(bar)) > 1e-3:
                        with self.subTest(n=n, wins=wins, bar=bar):
                            self.assertEqual(climb.lower_bound_meets(wins, n, bar), low >= float(bar))

    def test_two_of_three_passes_the_point_estimate_but_not_the_lower_bound(self):
        self.assertGreater(Fraction(2, 3), Fraction(1, 2))
        self.assertFalse(climb.lower_bound_meets(Fraction(2), 3, Fraction(1, 2)))
        self.assertFalse(climb.lower_bound_meets(Fraction(3), 3, Fraction(1, 2)), "3/3: 3/6.84 = 0.44")
        self.assertTrue(climb.lower_bound_meets(Fraction(4), 4, Fraction(1, 2)), "4/4: 4/7.84 = 0.51")


class RaisingTheBar(Home):
    def raise_tier(self, wins_vs_moon):
        """NB1's kept v3 has real blind results vs elephant (0) and river (1); tier 1 reuses those peers' copies."""
        status, _ = self.status()
        (self.dir / "STATUS.json").write_text(json.dumps(status))
        if wins_vs_moon is not None:
            self.readings(add=[critic("nb-print-wrap@v3", wins_vs_moon, metric="win", unit="win", target="bookdash-moon",
                                      critical=0, kept=True, at="2026-12-03T12:30:00Z")])
        self.edit_model(lambda m: m["references"]["tiers"].append(
            {**m["references"]["tiers"][0], "tier": 1, "frozen_on": "2026-12-04"}))
        return [p for p in model.Topic(self.home, BOOKS).problems if "raises the bar" in p]

    def test_planted_raise_without_three_comparisons_is_refused_by_check(self):
        [problem] = self.raise_tier(None)
        self.assertIn("1 blind wins in 2 comparisons", problem)

    def test_planted_easier_tier_is_refused_by_check(self):
        [problem] = self.raise_tier(1)
        self.assertIn("2 blind wins in 3 comparisons", problem)

    def test_a_tier_the_best_kept_version_fails_may_be_frozen(self):
        self.assertEqual(self.raise_tier(0), [])
        topic = model.Topic(self.home, BOOKS)
        self.assertEqual(climb.raises(topic), [{"lane": "", "tier": 1, "ws": "NB1", "version": "nb-print-wrap@v3",
                                                "critic": "critic:nb4-blind", "wins": "1/1", "comparisons": 3,
                                                "bar": "1/2"}])


class Readings(Home):
    def test_override_budget_reading_counts_the_last_recorded_moves(self):
        lines = [{"at": f"2026-12-0{d}T10:00:00Z", "ws": "NB1", "said": "measure", "did": "push",
                  "reason": "planted override to test O1", "by": "owner"} for d in (1, 2, 3)]
        with (self.dir / "moves.jsonl").open("a") as fh:
            fh.write("".join(json.dumps(x) + "\n" for x in lines))
        self.assertEqual(self.nb1()["moves"]["override_budget"], {"recent": 3, "budget": 2, "over": True})

    def test_target_tier_is_met_only_with_the_bar(self):
        self.edit_model(lambda m: next(w for w in m["workstreams"] if w["id"] == "NB1").__setitem__("target", {"tier": 0}))
        self.assertEqual(self.nb1()["progress"]["target"], {"lane": None, "tier": 0, "met": False})
        self.edit_model(lambda m: next(w for w in m["workstreams"] if w["id"] == "NB1").__setitem__("target", {"tier": 0, "lane": "x"}))
        self.assertTrue(any("target tier belongs to a climb" in p for p in model.Topic(self.home, BOOKS).problems))


SKIP = lean_missing()


def tamper(summary, change):
    out = copy.deepcopy(summary)
    change(out)
    return out


def nb1(s):
    return next(w for w in s["workstreams"] if w["id"] == "NB1")


def outcome(summary):
    try:
        return mv.attest(summary)["status"]
    except mv.VerificationError as exc:
        return exc.failing


@unittest.skipIf(SKIP, SKIP or "")
class Lean(unittest.TestCase):
    """Each planted fault keeps the evaluator's old claim; Lean must refuse it by name."""

    @classmethod
    def setUpClass(cls):
        tmp = tempfile.TemporaryDirectory()
        shutil.copytree(DATA / BOOKS, Path(tmp.name) / "topics" / BOOKS)
        books = model.evaluate(model.Topic(Path(tmp.name), BOOKS), NOW)[1]
        tmp.cleanup()
        tier0 = books["tiers"][0]
        tier1 = {**tier0, "tier": 1}

        def calib(**fields):
            return tamper(books, lambda s: nb1(s)["calib"].update(fields))

        def anchors(second, scale="absolute"):
            return claim(calib(operator=[], below=[["a", "5", "absolute"], ["b", second, scale]],
                               above=nb1(books)["calib"]["refs"]), basis="anchors")

        def claim(s, **fields):
            nb1(s)["claimed"].update(fields)
            return s

        def ready(wins, n):
            return tamper(books, lambda s: (nb1(s)["works"].__setitem__(0, {"candidate": "nb-print-wrap@v3", "wins": wins,
                                                                             "comparisons": n, "critical": 0}),
                                            claim(s, bar_met=True, move="raise-bar")))

        def tiers(raises):
            return tamper(books, lambda s: s.update(previous_tiers=[{k: tier0[k] for k in ("lane", "tier", "items")}],
                                                    tiers=[tier0, tier1], raises=raises))

        anchor = {"id": "dull-0", "lane": "", "above": False, "acquired": True}
        cases = {
            "books": books,
            "mixed scales": tamper(books, lambda s: nb1(s)["calib"]["operator"][0].__setitem__(2, "relative")),
            "relative only": calib(operator=[[v, value, "relative"] for v, value, _ in nb1(books)["calib"]["operator"]]),
            "unknown critic scale": tamper(books, lambda s: nb1(s)["calib"]["critic"][0].__setitem__(2, "unstated")),
            "old score pairs": calib(operator=[r[:2] for r in nb1(books)["calib"]["operator"]]),
            "seeded good": claim(calib(operator=[], seeded=3, seeded_found=3), basis="seeded"),
            "seeded sound": claim(calib(operator=[], seeded=3, seeded_found=3, good=False), basis="seeded"),
            "anchors": anchors("9/2"),
            "anchor misordered": anchors("181/20"),
            "relative anchor": anchors("9/2", "relative"),
            "veto win": tamper(books, lambda s: nb1(s)["calib"]["won_by"].append("nb-birding-page@v1")),
            "rate contradicts": tamper(books, lambda s: nb1(s)["calib"]["operator"].append(["nb-print-wrap@v3", "1", "absolute"])),
            "basis hidden": tamper(books, lambda s: claim(s, basis=None)),
            "veto not joined": tamper(books, lambda s: nb1(s)["operator"].update(vetoed=["nb-print-wrap@v3"])),
            "two of three": ready("2", 3),
            "five of five": ready("5", 5),
            "easier tier": tiers([{"lane": "", "tier": 1, "wins": "2", "comparisons": 3, "bar": "1/2"}]),
            "harder tier": tiers([{"lane": "", "tier": 1, "wins": "1", "comparisons": 3, "bar": "1/2"}]),
            "raise without evidence": tiers([]),
            "anchor removed": tamper(books, lambda s: s.update(previous_anchors=[anchor], anchors=[])),
            "anchor without copy": tamper(books, lambda s: s.update(anchors=[{**anchor, "acquired": False}])),
        }
        with ThreadPoolExecutor(max_workers=8) as pool:
            cls.out = dict(zip(cases, pool.map(outcome, cases.values())))

    def refused(self, name, row):
        self.assertIsInstance(self.out[name], list, f"{name}: {self.out[name]}")
        self.assertIn(row, self.out[name])

    def test_the_real_summary_and_honest_claims_verify(self):
        for name in ("books", "seeded sound", "anchors", "five of five", "harder tier"):
            with self.subTest(case=name):
                self.assertEqual(self.out[name], "verified")

    def test_planted_faults_are_refused_by_name(self):
        for name, row in (("seeded good", "workstream NB1 calibrated"),
                          ("mixed scales", "workstream NB1 calibration_basis"),
                          ("relative only", "workstream NB1 calibrated"),
                          ("unknown critic scale", "workstream NB1 calibrated"),
                          ("old score pairs", "workstream NB1 calibration_basis"),
                          ("anchor misordered", "workstream NB1 calibrated"),
                          ("relative anchor", "workstream NB1 calibration_basis"),
                          ("veto win", "workstream NB1 calibrated"),
                          ("rate contradicts", "workstream NB1 calibrated"),
                          ("basis hidden", "workstream NB1 calibration_basis"),
                          ("veto not joined", "workstream NB1 operator"),
                          ("two of three", "workstream NB1 bar_met"),
                          ("anchor removed", "a frozen anchor was removed or changed"),
                          ("anchor without copy", "anchor dull-0 has no local copy")):
            with self.subTest(case=name):
                self.refused(name, row)
        for name in ("easier tier", "raise without evidence"):
            with self.subTest(case=name):
                self.refused(name, "frozen reference tier 1 (lane none) raises the bar without evidence that the best "
                                   "kept version fails it")

    def test_the_new_theorems_are_audited(self):
        for name in ("anchorsGateGood", "operatorOutranks", "vetoUncalibrates", "readyImpliesLowerBound",
                     "raiseIsHarder", "vetoNeverReady"):
            self.assertIn(name, mv.THEOREMS)


if __name__ == "__main__":
    unittest.main()
