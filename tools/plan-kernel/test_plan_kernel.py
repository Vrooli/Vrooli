"""Tests for plan_kernel.py.

Run: python3 -m unittest discover -s tools/plan-kernel
"""
import copy
import datetime as dt
from fractions import Fraction
import importlib.util
import json
from pathlib import Path
import re
import unittest

import plan_kernel as pk

HERE = Path(__file__).resolve().parent
REPO = HERE.parents[1]
# Every JSON Schema copy of the reference grammar: (file, path of keys to the pattern).
PATTERN_COPIES = [
    (HERE / "kernel.schema.json", ("$defs", "ref", "pattern")),
    (REPO / "scenarios/research-desk/skills/research-coordination/references/model.schema.json", ("$defs", "ref", "pattern")),
]
D = dt.date(2026, 12, 5)


class Refs(unittest.TestCase):
    GOOD = ["step:O3:M1", "step:O1:M2a", "step:PARTNER:M12", "line:O15", "goal:monthly-income",
            "cap:cap.book-engine", "risk:O1:R2", "route:O3:H4", "proposed:O2:P7", "none",
            "work:niche-book-production:NB1", "work:debt-reduction:AGENT-CONTINUITY", "topic:debt-reduction",
            "work:O1:send-approval-cards", "work:O2:exec-O2-replacement-buyer-20261202T0220", "work:O5:O15", "work:O3:operator"]
    BAD = ["", "step:O3", "step:o3:M1", "step:O3:X1", "line:O3:M1", "cap:book-engine", "risk:O1:2", "route:O1:R2",
           "work:Debt:NB1", "work:debt-reduction", "work:O_1:x", "work:O1:-x", "topic:Debt", "none:x", "goal:Monthly", "step:O3:M1 ", "milestone:O3:M1",
           "line:ABCDEFGHIJKLMNOPQ", None, 3]

    def test_every_kind_parses_and_prints_canonically(self):
        for text in self.GOOD:
            ref = pk.Ref.parse(text)
            self.assertEqual(str(ref), text)
            self.assertEqual(pk.Ref.parse(str(ref)), ref)
        self.assertEqual(pk.Ref.parse("risk:O1:R2"), pk.Ref("risk", ("O1", "R2")))
        self.assertEqual({pk.Ref.parse(t).kind for t in self.GOOD}, set(pk.REF_KINDS))

    def test_anything_else_is_a_ref_error(self):
        for text in self.BAD:
            with self.subTest(text=text), self.assertRaises(pk.RefError):
                pk.Ref.parse(text)
        self.assertTrue(issubclass(pk.RefError, ValueError))

    def test_a_ref_built_directly_is_checked_too(self):
        for kind, parts in (("step", ("O3",)), ("line", ("o3",)), ("nothing", ()), ("none", ("x",))):
            with self.subTest(kind=kind), self.assertRaises(pk.RefError):
                pk.Ref(kind, parts)

    def test_every_schema_copy_of_the_grammar_is_the_kernels(self):
        for path, keys in PATTERN_COPIES:
            node = json.loads(path.read_text(encoding="utf-8"))
            for key in keys:
                node = node[key]
            self.assertEqual(node, pk.REF_PATTERN, f"{path} carries its own reference grammar")


class Stall(unittest.TestCase):
    def test_stalled_only_when_the_last_n_runs_all_moved_nothing(self):
        self.assertTrue(pk.stalled([False], 1))
        self.assertFalse(pk.stalled([False, True], 1))
        self.assertTrue(pk.stalled([True, False], 1))
        self.assertFalse(pk.stalled([False], 2))
        self.assertTrue(pk.stalled([True, False, False], 2))
        self.assertFalse(pk.stalled([], 1))
        with self.assertRaises(ValueError):
            pk.stalled([False], 0)

class Quantities(unittest.TestCase):
    def test_weakest_is_the_worst_grade_and_refuses_unknown_words(self):
        self.assertEqual(pk.weakest("measured", "assumed", "sourced"), "assumed")
        self.assertEqual(pk.weakest("measured"), "measured")
        self.assertEqual(pk.weakest(), "unknown")
        with self.assertRaises(ValueError):
            pk.weakest("measured", "guess")

    def test_q_reads_a_json_number_exactly(self):
        self.assertEqual(pk.q(0.1), Fraction(1, 10))
        self.assertIsNone(pk.q(None))

    def test_any_unknown_part_makes_the_total_unknown(self):
        self.assertEqual(pk.total([Fraction(1, 3), Fraction(2, 3)]), 1)
        self.assertEqual(pk.total([]), 0)
        self.assertIsNone(pk.total([Fraction(1), None, Fraction(2)]))
        self.assertIsNone(pk.total(iter([None])))

    def test_currencies_never_add(self):
        self.assertEqual(pk.add(pk.Money(Fraction(1), "cash_usd"), pk.Money(Fraction(2), "cash_usd")),
                         pk.Money(Fraction(3), "cash_usd"))
        self.assertEqual(pk.add(pk.Money(None, "gpu_s"), pk.Money(Fraction(2), "gpu_s")), pk.Money(None, "gpu_s"))
        with self.assertRaises(pk.CurrencyError):
            pk.add(pk.Money(Fraction(1), "cash_usd"), pk.Money(Fraction(1), "gpu_s"))

    def test_stale_is_never_known(self):
        self.assertEqual(pk.state(None, None, D), "unknown")
        self.assertEqual(pk.state(D, D, D), "known")
        self.assertEqual(pk.state(D, D - dt.timedelta(days=1), D), "stale")
        self.assertEqual(pk.state(D, None, D), "known")
        self.assertEqual(pk.state(0, 86400, 86401), "stale")
        self.assertEqual(pk.state(0, 86400, 86400), "known")


class Days(unittest.TestCase):
    def test_day_numbers(self):
        self.assertEqual(pk.day("2026-12-05"), D.toordinal())
        self.assertEqual(pk.day(D), D.toordinal())
        self.assertEqual(pk.day(dt.datetime(2026, 12, 5, 23)), D.toordinal())
        self.assertEqual(pk.day(7), 7)
        self.assertIsNone(pk.day(None))

    def test_a_day_range_is_ordered_and_round_trips(self):
        r = pk.DayRange(D, D + dt.timedelta(days=2), D + dt.timedelta(days=9))
        self.assertEqual(r.to_json(), {"earliest": "2026-12-05", "expected": "2026-12-07", "latest": "2026-12-14"})
        self.assertEqual(pk.DayRange.from_json(r.to_json()), r)
        with self.assertRaises(ValueError):
            pk.DayRange(D, D - dt.timedelta(days=1), D)
        with self.assertRaises(TypeError):
            pk.DayRange(D, dt.datetime(2026, 12, 6), D + dt.timedelta(days=2))

    def test_duration_is_the_schedulers_ceiling(self):
        self.assertEqual(pk.duration_days(10, 7), 10)
        self.assertEqual(pk.duration_days(Fraction(15, 4), 3), 9)   # ceil(26.25 / 3)
        self.assertEqual(pk.duration_days(0, 5), 0)
        self.assertEqual(pk.duration_days(1, 168), 1)
        for hours, rate in ((None, 5), (5, None), (5, 0), (5, -1)):
            self.assertIsNone(pk.duration_days(hours, rate))
        with self.assertRaises(ValueError):
            pk.duration_days(-1, 5)

    def test_projection_spans_the_hours_and_expects_the_midpoint_without_a_rate(self):
        r = pk.project(10, 30, 7, D)
        self.assertEqual((r.earliest, r.expected, r.latest),
                         (D + dt.timedelta(days=10), D + dt.timedelta(days=20), D + dt.timedelta(days=30)))
        self.assertIsNone(pk.project(10, 30, None, D))
        self.assertIsNone(pk.project(10, 30, 0, D))
        self.assertIsNone(pk.project(None, 30, 7, D))

    def test_a_finish_past_the_century_horizon_is_beyond_a_known_state(self):
        self.assertEqual((pk.project(10, pk.HORIZON_DAYS, 7, D).latest - D).days, pk.HORIZON_DAYS)
        self.assertIs(pk.project(10, pk.HORIZON_DAYS + 1, 7, D), pk.BEYOND)
        self.assertIs(pk.project(10, 30, Fraction(1, 10**9), D), pk.BEYOND)  # long before the calendar's end
        self.assertIs(pk.project(10, 30, 7, D, rate=Fraction(1, 10**6), remaining_measure=1), pk.BEYOND)
        self.assertIs(copy.deepcopy(pk.BEYOND), pk.BEYOND)
        self.assertEqual(pk.projection_json(pk.BEYOND), {"range": None, "beyond_horizon": True})
        self.assertEqual(pk.projection_json(None), {"range": None, "beyond_horizon": False})
        r = pk.project(10, 30, 7, D)
        self.assertEqual(pk.projection_json(r), {"range": r.to_json(), "beyond_horizon": False})

    def test_a_measured_rate_sets_expected_and_widens_the_range_when_outside(self):
        # 2 measure left at 1 per 10 h and 7 h a week: floor(70 * 2 / 7) = 20 days, inside 10..30
        self.assertEqual(pk.project(10, 30, 7, D, rate=1, remaining_measure=2).expected, D + dt.timedelta(days=20))
        late = pk.project(10, 30, 7, D, rate=Fraction(1, 10), remaining_measure=2)   # 200 days
        self.assertEqual((late.expected - D).days, 200)
        self.assertEqual((late.earliest - D).days, 10)
        self.assertEqual(late.latest, late.expected)
        done = pk.project(10, 30, 7, D, rate=1, remaining_measure=0)
        self.assertEqual((done.earliest, done.expected), (D, D))
        self.assertTrue(pk.measured_expectation(1, 2) and pk.measured_expectation(None, 0))
        self.assertFalse(pk.measured_expectation(0, 2) or pk.measured_expectation(None, 2) or pk.measured_expectation(1, None))
        # a rate that is not positive falls back to the midpoint
        self.assertEqual((pk.project(10, 30, 7, D, rate=0, remaining_measure=2).expected - D).days, 20)


class Order(unittest.TestCase):
    def test_plan_class(self):
        t = 100
        cases = [((None, None), 2), ((None, 121), 1), ((None, 122), 2), ((150, 149), 0), ((150, 157), 1),
                 ((150, 158), 2), ((150, None), 2)]
        for (projected, needed), cls in cases:
            self.assertEqual(pk.plan_class(t, projected, needed), cls, (projected, needed))
        self.assertEqual(pk.plan_class(D, D + dt.timedelta(days=3), D), 0)

    def test_beyond_is_behind_any_needed_by_day_and_otherwise_ranks_as_unknown(self):
        for needed in (101, 150, 100 + pk.HORIZON_DAYS * 2):
            self.assertEqual(pk.plan_class(100, pk.BEYOND, needed), 0)
        self.assertEqual(pk.plan_class(100, pk.BEYOND, None), pk.plan_class(100, None, None))
        self.assertEqual([pk.behind(pk.BEYOND, 150), pk.behind(pk.BEYOND, None), pk.behind(None, 150)], [True, None, None])
        self.assertEqual([pk.behind(151, 150), pk.behind(150, 150), pk.behind(D, D)], [True, False, False])
        self.assertEqual(pk.need(pk.BEYOND, 10, "measured"), "unblock")
        self.assertEqual(pk.need(pk.BEYOND, 10, "assumed"), "measure")
        self.assertEqual(pk.need(pk.BEYOND, None, "measured"), "measure")

    def test_plan_key_ranks_urgent_by_date_then_the_rest_by_position(self):
        rows = [{"id": "rest-late", "class": 2, "needed": None, "position": 0, "topic_ix": 1},
                {"id": "risk", "class": 1, "needed": 30, "position": 5, "topic_ix": 0},
                {"id": "behind", "class": 0, "needed": 40, "position": 9, "topic_ix": 0},
                {"id": "rest-dated", "class": 2, "needed": 10, "position": 0, "topic_ix": 0},
                {"id": "risk-sooner", "class": 1, "needed": 20, "position": 7, "topic_ix": 0}]
        self.assertEqual([r["id"] for r in sorted(rows, key=pk.plan_key)],
                         ["behind", "risk-sooner", "risk", "rest-dated", "rest-late"])

    def test_need_is_total_and_never_acts_on_a_guess(self):
        self.assertEqual(pk.need(None, 10, "measured"), "measure")
        self.assertEqual(pk.need(10, None, "measured"), "measure")
        self.assertEqual(pk.need(20, 10, "measured"), "unblock")
        self.assertEqual(pk.need(20, 10, "sourced"), "unblock")
        self.assertEqual(pk.need(20, 10, "assumed"), "measure")
        self.assertEqual(pk.need(8, 10, "measured"), "respond")
        self.assertEqual(pk.need(8, 10, "unknown"), "measure")
        self.assertEqual(pk.need(1, 10, "assumed"), "push")
        self.assertEqual(pk.need(D, D + dt.timedelta(days=30), "measured"), "push")
        for p in (None, 1, 5, 9, 20, pk.BEYOND):
            for e in (None, 10):
                for b in pk.BASIS:
                    self.assertIn(pk.need(p, e, b), pk.NEEDS)
        with self.assertRaises(ValueError):
            pk.need(1, 2, "guess")


def _runner():
    spec = importlib.util.spec_from_file_location("lean_runner", HERE.parent / "lean-runner" / "lean_runner.py")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


LEAN = _runner()
try:
    LEAN.toolchain()
    NO_LEAN = None
except LEAN.VerificationUnavailable as exc:
    NO_LEAN = str(exc)


@unittest.skipIf(NO_LEAN, NO_LEAN)
class Proofs(unittest.TestCase):
    def test_every_kernel_theorem_is_proved_on_the_classical_axioms_alone(self):
        kernel = HERE / "Kernel.lean"
        names = re.findall(r"^theorem (\w+)", kernel.read_text(encoding="utf-8"), re.MULTILINE)
        self.assertGreaterEqual(len(names), 10)
        proof = "import Kernel\n" + "".join(f"#print axioms PlanKernel.{n}\n" for n in names)
        run = LEAN.run(proof.encode(), len(names), refused="Lean refused the kernel", timeout=120, imports=[kernel])
        self.assertEqual(run.imports, {"Kernel.lean": LEAN.sha(kernel.read_bytes())})
        self.assertTrue(all("sorryAx" not in line for line in run[1]))


if __name__ == "__main__":
    unittest.main()
