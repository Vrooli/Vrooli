"""Tests for model_verify.py and the checker in verification/ (Research.lean and its Research/ modules). Run: python3 -I test_model_verify.py.

Each test certifies a real summary that model.py emits for a wave-1 topic, or that summary with one planted
fault. Lean tests skip with the reason when the pinned toolchain is absent.
"""

from __future__ import annotations

import copy
import datetime as dt
import io
import json
import os
import shutil
import sys
import tempfile
import unittest
from concurrent.futures import ThreadPoolExecutor
from contextlib import redirect_stdout
from pathlib import Path
from unittest import mock

sys.dont_write_bytecode = True
sys.path.insert(0, str(Path(__file__).resolve().parent))
import model  # noqa: E402
import model_verify as mv  # noqa: E402
from research_model import rules  # noqa: E402

DATA = Path(__file__).resolve().parent / "testdata" / "model"
NOW = dt.datetime(2026, 12, 4, 12, 0, tzinfo=dt.timezone.utc)
BOOKS, DEVICES, INCOME = "niche-book-production", "device-control-and-ambient-devices", "portfolio-income-modeling"


def lean_missing() -> str | None:
    try:
        lean = mv.runner.toolchain()
    except mv.VerificationUnavailable as exc:
        return str(exc)
    return None if Path(lean).is_file() or shutil.which(lean) else f"{lean} is not installed"


SKIP = lean_missing()


class Base(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.tmp = tempfile.TemporaryDirectory()
        cls.home = Path(cls.tmp.name)
        shutil.copytree(DATA, cls.home / "topics")
        cls.summaries = {t: model.evaluate(model.Topic(cls.home, t), NOW)[1] for t in (BOOKS, DEVICES, INCOME)}

    @classmethod
    def tearDownClass(cls):
        cls.tmp.cleanup()

    def summary(self, topic=BOOKS):
        return copy.deepcopy(self.summaries[topic])


class Witness(Base):
    def test_witness_renders_every_summary_field(self):
        text = mv.witness(self.summary())
        self.assertIn('id := "NB1", shape := .climb, decided := .live', text)
        self.assertIn("claimedMove := (some .push)", text)
        self.assertIn('{ lane := "", tier := 0, items := ["bookdash-elephant", "bookdash-river", "bookdash-moon"], '
                      'unacquired := [] }', text)
        self.assertIn("theorem checkedStatus", text)
        for name in mv.THEOREMS:
            self.assertIn(f"#print axioms {name}", text)


    def test_invalid_summary_fails_before_lean(self):
        bad = self.summary()
        bad["workstreams"][0]["works"][0]["comparisons"] = -1
        with self.assertRaises(mv.VerificationError):
            mv.witness(bad)

    def test_a_projection_renders_as_the_kernels_estimate_and_beyond_carries_no_dates(self):
        self.assertEqual([mv._estimate(mv._nat)(pair) for pair in ((None, False), (7, False), (None, True))],
                         [".unknown", "(.known 7)", ".beyond"])
        for pair in ((7, True), (None, None)):
            with self.subTest(pair=pair), self.assertRaises(mv.VerificationError):
                mv._estimate(mv._nat)(pair)

    def test_every_theorem_named_in_the_runner_is_stated(self):
        sources = {"": mv.checker().decode(), "PlanKernel": mv.KERNEL.read_text()}
        for name in mv.THEOREMS:
            home, _, theorem = name.rpartition(".")
            self.assertIn(f"theorem {theorem} ", sources[home])

    def test_the_checker_imports_the_kernel_and_restates_none_of_it(self):
        source, kernel = mv.checker().decode(), mv.KERNEL.read_text()
        self.assertTrue(source.startswith("import Kernel\n"))
        for line in kernel.splitlines():
            if line.startswith(("def ", "theorem ", "structure ", "inductive ")):
                self.assertNotIn(line.split()[1], {l.split()[1] for l in source.splitlines() if l.startswith(("def ", "theorem ", "structure ", "inductive "))} - {"planClass", "planKey"},
                                 f"Research.lean restates the kernel's {line.split()[1]}")

    def test_the_root_imports_every_module_and_modules_come_after_their_imports(self):
        order = [p.stem for p in mv.modules()]
        self.assertEqual(sorted(order), sorted(p.stem for p in mv.MODULES.glob("*.lean")))
        for position, path in enumerate(mv.modules()):
            for name in mv.IMPORT.findall(path.read_text()):
                self.assertTrue(name == "Kernel" or order.index(name) < position, f"{path.name} imports {name}")
        self.assertTrue(mv.checker().startswith(b"import Kernel\n"))
        self.assertNotIn(b"\nimport ", mv.checker())

    def test_the_checker_uses_the_generated_vocabulary_and_states_none_by_hand(self):
        generated = (mv.MODULES / "Generated.lean").read_text()
        for name, values in rules.LEAN.items():
            for constructor in values.values():
                self.assertIn(f" {constructor}", generated, f"{name}: {constructor}")
        hand = [p for p in mv.modules() if p.stem != "Generated"]
        for path in hand:
            self.assertNotRegex(path.read_text(), r"(?m)^inductive (Shape|Decided|Kind|Finish|Move)\b", path.name)
        self.assertNotIn("define", generated)

    def test_missing_toolchain_is_unverified_never_verified(self):
        with mock.patch.dict(os.environ, {mv.runner.ENV: str(self.home / "no-lean")}):
            receipt = mv.receipt(self.summary())
        self.assertEqual(receipt["status"], "unverified")

    def test_the_desk_runs_lean_through_the_repos_one_runner_with_its_own_policy(self):
        self.assertEqual(Path(mv.runner.__file__).name, "lean_runner.py")
        self.assertEqual(Path(mv.runner.__file__).parent.name, "lean-runner")
        self.assertIs(mv.VerificationError, mv.runner.VerificationError)
        seen = {}

        def run(proof, audited, axioms=mv.runner.CLASSICAL, **kwargs):
            seen.update(audited=audited, axioms=axioms, **kwargs)
            return mv.runner.Run("Lean (version 4.33.1)", ["audit"], {"Kernel.lean": "k" * 64})

        with mock.patch.object(mv.runner, "run", run):
            receipt = mv.attest(self.summary())
        self.assertEqual(receipt["axiom_audit"], ["audit"])
        self.assertEqual((seen["imports"], receipt["kernel_sha256"]), ([mv.KERNEL], "k" * 64))
        self.assertEqual(mv.KERNEL.parent.name, "plan-kernel")
        self.assertEqual((seen["audited"], seen["axioms"], seen["timeout"], seen["retries"]),
                         (len(mv.THEOREMS) + 1, mv.runner.CLASSICAL, 300, 0))
        self.assertEqual(seen["failing"]("ok\nFAIL plan\nFAIL workstream NB1 pace\n"), ["plan", "workstream NB1 pace"])

    def test_a_refusal_carries_the_reason_and_the_diagnostics_apart(self):
        refusal = mv.VerificationError("Lean refused the status certificate; failing rows: plan", failing=["plan"],
                                       diagnostics="Snapshot.lean:1:1: error")
        with mock.patch.object(mv, "attest", side_effect=refusal):
            receipt = mv.receipt(self.summary())
        self.assertEqual((receipt["status"], receipt["failing"], receipt["diagnostics"]),
                         ("refused", ["plan"], "Snapshot.lean:1:1: error"))
        self.assertEqual(receipt["reason"], "Lean refused the status certificate; failing rows: plan")


def tamper(summary, change):
    """A deep copy of a summary with one planted change."""
    out = copy.deepcopy(summary)
    change(out)
    return out


def ws_row(summary, ws_id):
    return next(w for w in summary["workstreams"] if w["id"] == ws_id)


def outcome(summary):
    """Lean's verdict on one summary: "verified", or the failing rows of a refusal."""
    try:
        return mv.attest(summary)
    except mv.VerificationUnavailable:
        raise
    except mv.VerificationError as exc:
        return exc.failing


@unittest.skipIf(SKIP, f"Lean toolchain absent: {SKIP}")
class ItemGraph(Base):
    def receipt_for(self, items):
        summary = self.summary()
        summary["items"] = items
        return mv.receipt(summary)

    def test_topological_index_certifies_an_explicit_graph(self):
        receipt = self.receipt_for([
            {"id": "TASK-A", "deps": []},
            {"id": "TASK-B", "deps": ["TASK-A"]},
        ])
        self.assertEqual(receipt["status"], "verified", receipt)

    def test_cycle_is_refused_with_item_ids_named(self):
        receipt = self.receipt_for([
            {"id": "TASK-A", "deps": ["TASK-B"]},
            {"id": "TASK-B", "deps": ["TASK-A"]},
        ])
        self.assertEqual(receipt["status"], "refused", receipt)
        self.assertTrue(any("TASK-A" in row and "TASK-B" in row for row in receipt["failing"]), receipt)

    def test_missing_dependency_is_refused_with_both_ids_named(self):
        receipt = self.receipt_for([{"id": "TASK-A", "deps": ["TASK-MISSING"]}])
        self.assertEqual(receipt["status"], "refused", receipt)
        self.assertTrue(any("TASK-A" in row and "TASK-MISSING" in row for row in receipt["failing"]), receipt)


@unittest.skipIf(SKIP, f"Lean toolchain absent: {SKIP}")
class SupervisorInvariants(Base):
    def check(self, field, facts):
        summary = self.summary()
        summary[field] = facts
        return mv.receipt(summary)

    def test_valid_history_verification_and_dispatch_are_certified(self):
        summary = self.summary()
        summary["item_history"] = [{"id": "SUP-OK", "was_live": True, "is_present": True,
                                    "events": ["claim", "submit"], "reason_length": 0}]
        summary["verifications"] = [{"id": "SUP-OK", "is_done": True, "claimer": "worker",
                                     "verifier": "manager", "evidence_hash_present": True,
                                     "submitted_at": 2, "verified_at": 3, "proof_rerun_at": 4}]
        summary["dispatches"] = [{"id": "SUP-OK", "cap": 2, "ready": 3, "quota_slots": 2,
                                  "quota_known": True, "route_known": True, "age_known": True,
                                  "shared_scope_path": False, "dispatched": 2}]
        receipt = mv.receipt(summary)
        self.assertEqual(receipt["status"], "verified", receipt)
        # The receipt lists names as invoked inside namespace ResearchModel.
        # Lean itself prints the fully qualified constants in the axiom audit.
        audited = {line.split()[0].strip("'") for line in receipt["axiom_audit"]}
        for theorem in ("itemSetNeverShrinksSound", "dropAndSplitHaveReasonsSound",
                        "doneNeedsIndependentVerifySound", "dispatchBoundedSound", "unknownNeverActsSound"):
            self.assertIn(theorem, receipt["theorems"])
            self.assertIn("ResearchModel." + theorem, audited)

    def test_item_history_rejects_unrecorded_deletion_and_short_drop_reason(self):
        deleted = self.check("item_history", [{"id": "SUP-A", "was_live": True, "is_present": False,
                                               "events": [], "reason_length": 0}])
        self.assertEqual(deleted["status"], "refused", deleted)
        self.assertTrue(any("SUP-A" in row and "without a drop event" in row for row in deleted["failing"]))

        short_drop = self.check("item_history", [{"id": "SUP-B", "was_live": True, "is_present": False,
                                                   "events": ["drop"], "reason_length": 7}])
        self.assertEqual(short_drop["status"], "refused", short_drop)
        self.assertTrue(any("SUP-B" in row and "shorter than 8" in row for row in short_drop["failing"]))

    def test_done_item_requires_independent_hashed_post_submit_verification(self):
        base = {"id": "SUP-C", "is_done": True, "claimer": "worker", "verifier": "worker",
                "evidence_hash_present": True, "submitted_at": 2, "verified_at": 3, "proof_rerun_at": 4}
        self_verify = self.check("verifications", [base])
        self.assertEqual(self_verify["status"], "refused", self_verify)
        self.assertTrue(any("self-verified" in row for row in self_verify["failing"]))

        missing_hash = {**base, "verifier": "manager", "evidence_hash_present": False}
        unhashed = self.check("verifications", [missing_hash])
        self.assertEqual(unhashed["status"], "refused", unhashed)
        self.assertTrue(any("no evidence hash" in row for row in unhashed["failing"]))

        before_submit = {**base, "verifier": "manager", "verified_at": 1, "proof_rerun_at": 1}
        early = self.check("verifications", [before_submit])
        self.assertEqual(early["status"], "refused", early)
        self.assertTrue(any("before submit" in row for row in early["failing"]))

    def test_dispatch_is_bounded_and_stale_quota_never_acts(self):
        over = self.check("dispatches", [{"id": "SUP-D", "cap": 2, "ready": 3, "quota_slots": 3,
                                           "quota_known": True, "route_known": True, "age_known": True,
                                           "shared_scope_path": False, "dispatched": 3}])
        self.assertEqual(over["status"], "refused", over)
        self.assertTrue(any("exceeds min(cap, ready, quota_slots)" in row for row in over["failing"]))

        stale = self.check("dispatches", [{"id": "SUP-E", "cap": 2, "ready": 2, "quota_slots": 2,
                                             "quota_known": False, "route_known": True, "age_known": True,
                                             "shared_scope_path": False, "dispatched": 1}])
        self.assertEqual(stale["status"], "refused", stale)
        self.assertTrue(any("unknown or stale quota" in row for row in stale["failing"]))


@unittest.skipIf(SKIP, f"Lean toolchain absent: {SKIP}")
class Modules(unittest.TestCase):
    def test_each_module_compiles_on_its_own_in_import_order_and_every_rule_stays_proved(self):
        # each module is compiled as its own Lean file against the ones before it; the root then audits every theorem
        audits = "\n".join(f"#print axioms {name}" for name in mv.THEOREMS)
        proof = mv.SOURCE.read_bytes() + f"\nnamespace ResearchModel\n{audits}\nend ResearchModel\n".encode()
        run = mv.runner.run(proof, len(mv.THEOREMS), refused="a module does not compile", timeout=600, retries=0,
                            imports=[mv.KERNEL, *mv.modules()])
        self.assertEqual(sorted(run.imports), sorted([mv.KERNEL.name, *(p.name for p in mv.modules())]))
        self.assertEqual(len(run[1]), len(mv.THEOREMS))


@unittest.skipIf(SKIP, f"Lean toolchain absent: {SKIP}")
class Lean(Base):
    """Every summary below is certified once, concurrently, in setUpClass; each test reads its verdicts."""

    @classmethod
    def setUpClass(cls):
        super().setUpClass()
        books, devices = cls.summaries[BOOKS], cls.summaries[DEVICES]
        real = Path(cls.tmp.name) / "real"
        shutil.copytree(DATA.parent / "model-wave1", real / "topics")
        plan = model.plan(cls.home, [BOOKS, DEVICES], 16, 2, NOW)["summary"]
        risk = Path(cls.tmp.name) / "risk"
        shutil.copytree(cls.home / "topics", risk / "topics")
        path = risk / "topics" / BOOKS / "model" / "MODEL.json"
        data = json.loads(path.read_text())
        next(w for w in data["workstreams"] if w["id"] == "NB2")["serves"] = [{"ref": "step:O3:M2"}]
        path.write_text(json.dumps(data))
        card = path.with_name("BUDGET.json")
        card.write_text(json.dumps({**json.loads(card.read_text()), "as_of": NOW.date().isoformat(),
                                    "needed_by": [{"ref": "step:O3:M2", "date": "2026-12-12", "from": "step wanted date"}]}))
        cls.risk_plan = model.plan(risk, [BOOKS, DEVICES], 16, 2, NOW)
        # 10-30 h at 5 h a week: 14 to 42 days; 70 x 1/4 / (1/10 x 5) = 35 days measured; needed in 30 days
        paced = {"low": "10", "high": "30", "per_week": "5", "rate": "1/10", "remaining": "1/4", "behind": True,
                 "basis": "measured", "need": "unblock"}

        def pace(**fields):
            def change(s):
                p = ws_row(s, "NB1")["pace"]
                day = p["now_day"]
                p.update(paced, range={"earliest": day + 14, "expected": day + 35, "latest": day + 42}, needed=day + 30)
                p.update({k: v(day) if callable(v) else v for k, v in fields.items()})
            return tamper(books, change)

        def claim(ws_id, **claimed):
            return lambda s: ws_row(s, ws_id)["claimed"].update(claimed)

        cases = {
            **{f"real {p.name}": model.evaluate(model.Topic(real, p.name), NOW)[1] for p in (real / "topics").iterdir()},
            "books": books,
            "unpublishable ready": tamper(books, lambda s: (
                ws_row(s, "NB1")["works"].append({"candidate": "nb-birding-page@v1", "wins": "3", "comparisons": 3,
                                                  "critical": 0}),
                claim("NB1", bar_met=True, move="raise-bar")(s))),
            "flattering critic": tamper(books, lambda s: ws_row(s, "NB1")["calib"].update(
                critic=[["nb-birding-page@v1", "89/10", "absolute"], ["nb-print-wrap@v1", "87/10", "absolute"]])),  # 3/10 above 9/10
            "weak reference": tamper(books, lambda s: ws_row(s, "NB1")["calib"]["critic"].append(
                ["nb-print-wrap@v4", "179/20", "absolute"])),  # 8.95 beats the 8.8 reference with no cited pages
            "weak reference excused": tamper(books, lambda s: (
                ws_row(s, "NB1")["calib"]["critic"].append(["nb-print-wrap@v4", "179/20", "absolute"]),
                ws_row(s, "NB1")["calib"]["excepted"].append("nb-print-wrap@v4"))),
            "uncited win": tamper(books, lambda s: ws_row(s, "NB1")["calib"].update(uncited_wins=1)),
            # seeded defects calibrate only a judge of something other than good (craft); NB1's critic judges good
            "seeded basis": tamper(books, lambda s: (ws_row(s, "NB1")["calib"].update(operator=[], seeded=3, seeded_found=3,
                                                                                      good=False),
                                                     claim("NB1", basis="seeded")(s))),
            "seeded short": tamper(books, lambda s: (ws_row(s, "NB1")["calib"].update(operator=[], seeded=3, seeded_found=2,
                                                                                      good=False),
                                                     claim("NB1", basis="seeded")(s))),
            "seeded craft": tamper(books, lambda s: (ws_row(s, "NB1")["calib"].update(operator=[], seeded=3, seeded_found=3),
                                                     claim("NB1", basis="seeded")(s))),
            "spend cap unclaimed": tamper(books, lambda s: ws_row(s, "NB1")["rungs"]["limits"].append(["11/2", "5"])),
            "spend cap": tamper(books, lambda s: (ws_row(s, "NB1")["rungs"]["limits"].append(["11/2", "5"]),
                                                  claim("NB1", rung=4, move="cheapen")(s))),
            "tie as a win": tamper(books, lambda s: (ws_row(s, "NB1")["works"][0].update(wins="3/2", comparisons=4),
                                                     claim("NB1", bar_met=True, move="raise-bar")(s))),
            "plan": plan,
            "plan over full": tamper(plan, lambda s: s["plan"][0].update(alloc=s["window"])),
            "plan extra owner": tamper(plan, lambda s: s["plan"][2].update(alloc=800)),  # a third share for two owners
            "plan at risk": cls.risk_plan["summary"],
            "plan at risk passed over": tamper(plan, lambda s: s["plan"][-1].update(needed=s["today"] + 5)),
            "plan at risk moved last": tamper(cls.risk_plan["summary"], lambda s: s["plan"].append(s["plan"].pop(0))),
            "pace": pace(),
            "pace on time claimed": pace(behind=False),
            "pace day off by one": pace(range=lambda d: {"earliest": d + 14, "expected": d + 34, "latest": d + 42}),
            "pace range narrowed": pace(range=lambda d: {"earliest": d + 20, "expected": d + 35, "latest": d + 42}),
            # without the rate the midpoint, 28 days, is 2 days before the needed-by day: at risk on a guess
            "pace guess claimed measured": pace(rate=None, behind=False, need="respond",
                                                range=lambda d: {"earliest": d + 14, "expected": d + 28, "latest": d + 42}),
            "pace guess acted on": pace(rate=None, behind=False, basis="assumed", need="respond",
                                        range=lambda d: {"earliest": d + 14, "expected": d + 28, "latest": d + 42}),
            "pace unknown rate": pace(rate=None, behind=False, basis="assumed", need="measure",
                                      range=lambda d: {"earliest": d + 14, "expected": d + 28, "latest": d + 42}),
            "pace unknown hours a week": pace(per_week=None, range=None, behind=None, basis="unknown", need="measure"),
            "pace unknown projection claimed": pace(per_week=None, behind=None, basis="unknown", need="measure"),
            # 10-400000 h at 5 h a week: past the century horizon, known to miss the needed-by day
            "pace beyond": pace(rate=None, high="400000", range=None, beyond_horizon=True, behind=True,
                                basis="assumed", need="measure"),
            "pace beyond hidden as unknown": pace(rate=None, high="400000", range=None, beyond_horizon=False,
                                                  behind=None, basis="unknown", need="measure"),
            "pace beyond on time claimed": pace(rate=None, high="400000", range=None, beyond_horizon=True,
                                                behind=False, basis="assumed", need="measure"),
            "pace beyond pushed": pace(high="400000", range=None, beyond_horizon=True, behind=True, basis="measured",
                                       need="push"),
            "plan beyond passed over": tamper(plan, lambda s: s["plan"][-1].update(
                projected=None, beyond_horizon=True, needed=s["today"] + 400)),
            "unknown cost": tamper(books, lambda s: next(r for r in s["recipes"] if r["currency"] == "quota_pct")
                                   ["parts"][0].update(tries=None)),
            "rung": tamper(devices, claim("DC1", rung=6, move="push")),
            "stale reading": tamper(books, lambda s: ws_row(s, "NB1")["readings"][0].update(age_seconds=31 * 86400)),
            "tier drop": tamper(books, lambda s: s.update(
                previous_tiers=[{"lane": "", "tier": 0, "items": ["bookdash-elephant", "retired-peer"]}])),
            "unacquired item": tamper(books, lambda s: s["tiers"][0]["unacquired"].append("bookdash-moon")),
            "copy attached": tamper(books, lambda s: s.update(
                previous_tiers=[{"lane": "", "tier": 0, "items": ["bookdash-elephant", "bookdash-river", "bookdash-moon"]}])),
            "override": tamper(books, lambda s: s["moves"].append({"said": "measure", "did": "push", "reason_length": 3})),
        }
        with ThreadPoolExecutor(max_workers=8) as pool:
            cls.out = dict(zip(cases, pool.map(outcome, cases.values())))
        cls.cases = cases

    def verified(self, name):
        self.assertIsInstance(self.out[name], dict, f"{name}: {self.out[name]}")
        self.assertEqual(self.out[name]["status"], "verified")

    def test_wave_one_statuses_verify_with_the_full_axiom_audit(self):
        for name in [n for n in self.out if n.startswith("real ")] + ["books", "plan", "plan at risk"]:
            with self.subTest(case=name):
                self.verified(name)
                receipt = self.out[name]
                self.assertEqual(len(receipt["axiom_audit"]), len(mv.THEOREMS) + 1)
                self.assertTrue(all("sorryAx" not in line for line in receipt["axiom_audit"]))
                self.assertEqual(receipt["summary_sha256"], mv.runner.sha(mv.summary_bytes(self.cases[name])))
        self.assertEqual(sum(n.startswith("real ") for n in self.out), 4)

    def test_planted_ready_verdict_on_an_unpublishable_version_is_refused(self):
        self.assertIn("workstream NB1 bar_met", self.out["unpublishable ready"])
        self.assertIn("workstream NB1 move", self.out["unpublishable ready"])

    def test_planted_flattering_critic_claimed_calibrated_is_refused(self):
        self.assertIn("workstream NB1 calibrated", self.out["flattering critic"])

    def test_planted_weak_reference_and_uncited_win_claimed_calibrated_are_refused(self):
        self.assertIn("workstream NB1 calibrated", self.out["weak reference"])
        self.verified("weak reference excused")
        self.assertIn("workstream NB1 calibrated", self.out["uncited win"])

    def test_seeded_defects_are_the_basis_only_without_operator_ratings(self):
        self.verified("seeded basis")
        self.assertIn("workstream NB1 calibrated", self.out["seeded short"])
        self.assertIn("workstream NB1 calibrated", self.out["seeded craft"])

    def test_topic_spend_cap_over_its_limit_is_rung_four(self):
        self.assertIn("workstream NB1 rung", self.out["spend cap unclaimed"])
        self.verified("spend cap")

    def test_planted_tie_counted_as_a_whole_win_is_refused(self):
        self.assertIn("workstream NB1 bar_met", self.out["tie as a win"])

    def test_planted_over_full_window_and_extra_owner_share_are_refused(self):
        self.assertEqual(self.out["plan over full"], ["plan"])
        self.assertEqual(self.out["plan extra owner"], ["plan"])

    def test_planted_urgent_workstream_passed_over_is_refused(self):
        self.assertEqual([r["ws"] for r in self.risk_plan["rows"]], ["NB2", "NB1"], "at risk first, then MODEL order")
        self.verified("plan at risk")
        self.assertEqual(self.out["plan at risk passed over"], ["plan"])
        self.assertEqual(self.out["plan at risk moved last"], ["plan"])
        self.assertEqual(self.out["plan beyond passed over"], ["plan"], "beyond the horizon is behind its needed-by day")

    def test_planted_pace_claims_are_refused(self):
        self.verified("pace")
        self.verified("pace unknown rate")
        self.verified("pace unknown hours a week")
        self.verified("pace beyond")
        for name in ("pace on time claimed", "pace day off by one", "pace range narrowed", "pace guess claimed measured",
                     "pace guess acted on", "pace unknown projection claimed", "pace beyond hidden as unknown",
                     "pace beyond on time claimed", "pace beyond pushed"):
            with self.subTest(case=name):
                self.assertEqual(self.out[name], ["workstream NB1 pace"])

    def test_planted_unknown_cost_claimed_known_is_refused(self):
        self.assertIn("recipe picture-book quota_pct", self.out["unknown cost"])

    def test_planted_tampered_rung_and_stale_reading_are_refused(self):
        self.assertIn("workstream DC1 rung", self.out["rung"])
        self.assertIn("workstream NB1 readings", self.out["stale reading"])

    def test_planted_tier_drop_is_refused(self):
        self.assertIn("a frozen reference tier was removed, unfrozen or changed", self.out["tier drop"])

    def test_planted_frozen_item_without_a_local_copy_is_refused_by_name(self):
        self.assertEqual(self.out["unacquired item"], ["frozen reference tier 0 (lane none) item bookdash-moon has no local copy"])

    def test_a_frozen_tier_keeps_its_items_when_a_copy_is_attached(self):
        self.verified("copy attached")

    def test_planted_override_without_reason_is_refused(self):
        self.assertIn("override without a reason", self.out["override"])

    def test_cli_exit_codes_and_proof_output(self):
        path, proof = self.home / "summary.json", self.home / "Status.lean"
        path.write_text(json.dumps(self.summary(INCOME)))
        with redirect_stdout(io.StringIO()) as out:
            self.assertEqual(mv.main([str(path), "--proof-output", str(proof)]), 0)
        receipt = json.loads(out.getvalue())
        self.assertEqual((receipt["status"], receipt["proof_sha256"]), ("verified", mv.runner.sha(proof.read_bytes())))
        self.assertEqual(receipt, mv.attest(self.summary(INCOME)))
        bad = self.summary(INCOME)
        bad["moves"] = [{"said": "push", "did": "fix", "reason_length": 0}]
        path.write_text(json.dumps(bad))
        with redirect_stdout(io.StringIO()) as out:
            self.assertEqual(mv.main([str(path)]), 1)
        self.assertEqual(json.loads(out.getvalue())["failing"], ["override without a reason"])


if __name__ == "__main__":
    unittest.main()
