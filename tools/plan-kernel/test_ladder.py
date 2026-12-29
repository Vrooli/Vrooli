"""The supervision ladder (ladder.py) and its proofs (Ladder.lean): run with `python3 -m unittest test_ladder` here."""
from pathlib import Path
import sys
import unittest

HERE = Path(__file__).resolve().parent
sys.path[:0] = [str(HERE), str(HERE.parent / "lean-runner")]
import ladder  # noqa: E402
import plan_kernel  # noqa: E402
import lean_runner  # noqa: E402


def job(jid, cls=2, fits=False, **more):
    return {"id": jid, "moves": True, "stalled": False, "class": cls, "fits": fits, **more}


class LadderTest(unittest.TestCase):
    def test_ladder_uses_the_shared_kernel_stall_predicate(self):
        self.assertIs(ladder.stalled, plan_kernel.stalled)

    def test_a_stalled_job_or_one_that_moves_nothing_never_ranks(self):
        ranked = ladder.rank([job("a"), job("b", stalled=True), job("c", moves=False), job("d", cls=0)])
        self.assertEqual([j["id"] for j in ranked], ["d", "a"])

    def test_class_then_fit_then_sized_effect_then_expected_by_then_weight_then_id(self):
        jobs = [
            job("rest-fit", 2, True),
            job("risk", 1),
            job("behind-late", 0, expected_by="2026-12-20"),
            job("behind-fit", 0, True),
            job("behind-dollars", 0, effect={"unit": "usd_per_month", "amount": 300}),
            job("behind-days", 0, effect={"unit": "days", "amount": 2}),
            job("behind-more-dollars", 0, effect={"unit": "usd_per_month", "amount": "450.5"}),
            job("behind-soon", 0, expected_by="2026-12-08"),
            job("behind-soon-heavy", 0, expected_by="2026-12-08", weight=3),
            job("behind-z"),
        ]
        jobs[-1]["class"] = 0
        order = [j["id"] for j in ladder.rank(jobs)]
        self.assertEqual(order, ["behind-fit", "behind-days", "behind-more-dollars", "behind-dollars", "behind-soon-heavy",
                                 "behind-soon", "behind-late", "behind-z", "risk", "rest-fit"])

    def test_measuring_is_the_first_rung_of_a_child_never_a_class_above_behind(self):
        measure_on_pace = job("measure", 2, True)
        push_behind = job("push", 0, False)
        self.assertEqual([j["id"] for j in ladder.rank([measure_on_pace, push_behind])], ["push", "measure"])

    def test_a_job_outside_the_scales_is_refused(self):
        for bad in (job("x", cls=3), job("x", effect={"unit": "hours", "amount": 1}), job("x", effect={"unit": "days", "amount": -1}),
                    {"id": "x", "moves": True}):
            with self.assertRaises(ladder.LadderError):
                ladder.rank_key(bad)


class LadderProofTest(unittest.TestCase):
    def test_the_theorems_check_with_the_pinned_lean(self):
        try:
            lean_runner.toolchain()
        except lean_runner.VerificationUnavailable:
            self.skipTest("Lean 4.33.1 is unavailable")
        theorems = ("stalledNeverRanked", "classOrdered", "behindNeverPassedOver", "rankIsPermutationOfEligible")
        proof = (HERE / "Ladder.lean").read_bytes() + ("\nnamespace SupervisionLadder\n" + "".join(f"#print axioms {t}\n" for t in theorems)
                                                       + "end SupervisionLadder\n").encode()
        kernel = [HERE / "Kernel.lean"]
        _, audit = lean_runner.run(proof, len(theorems), refused="Lean refused Ladder.lean", imports=kernel)
        self.assertEqual(len(audit), len(theorems))
        broken = proof.replace(b"rest.all (before a) && sortedAll rest", b"sortedAll rest")   # a ranking with no order proves nothing
        with self.assertRaises(lean_runner.VerificationError):
            lean_runner.run(broken, len(theorems), refused="Lean refused Ladder.lean", imports=kernel)


if __name__ == "__main__":
    unittest.main()
