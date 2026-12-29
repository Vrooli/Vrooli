import copy
import json
import unittest

from audio_enrollment_coverage import coverage
from audio_enrollment_gate import control_digest
import test_audio_enrollment_pairs


class Coverage(unittest.TestCase):
    def setUp(self):
        fixture = test_audio_enrollment_pairs.EnrollmentPairs()
        fixture.setUp()
        self.plan, self.rows = fixture.plan, fixture.rows
        self.contract = dict(control_sha256=control_digest(self.plan, self.rows), pairs={"dev": 1})

    def test_different_routes_for_each_voice(self):
        self.rows[-1]["channels"][0]["text"] = "Wrong."
        result = coverage(self.contract, [(self.plan, reversed(self.rows))])
        self.assertEqual(result["released"], dict(requests=2, independent_pairs=1, same_route_pairs=0))
        self.assertNotIn("Leave the room", json.dumps(result))

    def test_never_borrow_release_from_other_route(self):
        self.rows[-3]["channels"][0]["duration"] = .1
        result = coverage(self.contract, [(self.plan, self.rows)])
        self.assertEqual(result["only_withheld"], ["overlap"])
        self.assertEqual(result["selected"]["same_route_pairs"], 1)
        self.assertEqual(result["released"]["requests"], 1)
        self.rows[-3]["channels"][0]["text"] = "Wrong."
        self.assertEqual(coverage(self.contract, [(self.plan, self.rows)])["never_exact"], ["overlap"])

    def test_order_and_control_integrity(self):
        run = self.plan, self.rows
        plan, rows = copy.deepcopy(run)
        plan["arms"]["candidate"] = "c"*64
        for row in rows:
            if row["arm"] == "candidate":
                row["route_sha256"] = "c"*64
        other = plan, rows
        self.assertEqual(coverage(self.contract, [run, other]), coverage(self.contract, [other, run]))
        rows[0]["channels"][0]["text"] = "Changed."
        for runs in ([], [run, run], [run, other]):
            with self.assertRaises(ValueError):
                coverage(self.contract, runs)

    def test_required_cases_distinguish_independent_from_single_route(self):
        self.contract["required_cases"] = ["overlap", "absent"]
        self.rows[3]["channels"][0]["score"]["v"] = .9
        result = coverage(self.contract, [(self.plan, self.rows)])
        self.assertEqual(result["required"], {"unreachable": [], "common_routes": []})
        self.rows[-3]["channels"][0]["duration"] = .1
        result = coverage(self.contract, [(self.plan, self.rows)])
        self.assertEqual(result["required"]["unreachable"], ["overlap"])
        self.rows[-3]["channels"][0]["duration"] = 2
        self.rows[3]["channels"][0]["score"]["v"] = .1
        result = coverage(self.contract, [(self.plan, self.rows)])
        self.assertEqual(result["required"]["common_routes"], [self.plan["arms"]["candidate"]])

    def test_no_unknown_required_case(self):
        self.contract["required_cases"] = ["unknown"]
        with self.assertRaisesRegex(ValueError, "required cases"):
            coverage(self.contract, [(self.plan, self.rows)])


class ChannelBound(unittest.TestCase):
    def setUp(self):
        from audio_enrollment_coverage import channel_bound
        self.bound = lambda: channel_bound(self.report, "picked", ["one", "two"])

        def arm(a, b, false):
            rows = [dict(case_key=k, no_target=w == 0, words=w, errors=e)
                    for k, w, e in (("a", 2, a), ("b", 3, b), ("c", 0, false))]
            return dict(positive=2, controls=1, words=5, edits=a+b, paired_cases=rows)

        self.arms = dict(one=arm(1, 3, 1), two=arm(4, 2, 0), picked=arm(4, 3, 1))
        self.report = dict(conditions=dict(overlap=self.arms))

    def test_per_case_choice_excludes_negative_controls(self):
        self.arms["two"]["paired_cases"].reverse()
        self.assertEqual(self.bound(), dict(overlap=dict(
            words=5, minimum_edits=3, excess_edits=4, suboptimal_cases=2)))

    def test_reject_missing_or_repeated_rows(self):
        self.arms["one"]["paired_cases"].pop()
        with self.assertRaises(ValueError):
            self.bound()
        self.arms["one"]["paired_cases"].append(self.arms["one"]["paired_cases"][0])
        with self.assertRaises(ValueError):
            self.bound()

    def test_reject_edits_not_in_choices(self):
        self.arms["picked"]["paired_cases"][0]["errors"] = 0
        self.arms["picked"]["edits"] = 3
        with self.assertRaises(ValueError):
            self.bound()

    def test_case_diagnostics_preserve_ties_and_exclude_controls(self):
        from audio_enrollment_coverage import channel_bound
        self.arms["one"]["paired_cases"][0]["errors"] = 4
        self.arms["one"]["edits"] = 7
        self.arms["two"]["paired_cases"].reverse()
        result = channel_bound(self.report, "picked", ["two", "one"], include_cases=True)
        cases = result["overlap"].pop("cases")
        self.assertEqual(result, self.bound())
        self.assertEqual(cases, {
            "a": dict(minimum_edits=4, excess_edits=0, best_routes=["one", "two"]),
            "b": dict(minimum_edits=2, excess_edits=1, best_routes=["two"]),
        })
