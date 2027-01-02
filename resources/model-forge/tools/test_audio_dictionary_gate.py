import json
import unittest

from audio_dictionary_gate import screen


class GateTest(unittest.TestCase):
    def setUp(self):
        self.plan = dict(routes={"a": "1", "b": "2"}, baseline="a",
                         dictionary_terms=["Vrooli", "API"], cases=[])
        self.rows = []
        groups = {}
        self.report = dict(routes=self.plan["routes"], baseline="a",
                           after_default_unary_text_policy=dict(conditions=groups))
        for i, (group, text) in enumerate([("target", "API"), ("near", "ape"),
                                           ("noise", ""), ("noise", "")]):
            key = dict(condition=group, case_key=str(i))
            self.plan["cases"].append(dict(key, reference_text=text))
            for arm in "ab":
                self.rows.append(dict(key, route_id=arm, hypothesis_text=text))
                groups.setdefault(group, {}).setdefault(arm, dict(paired_cases=[]))[
                    "paired_cases"].append(dict(case_key=str(i), errors=0, no_target=not text))
        self.groups = groups

    def result_for_candidate(self):
        return screen(self.plan, reversed(self.rows), self.report)["candidates"][0]

    def test_gain(self):
        self.rows[0]["hypothesis_text"] = "api"
        result = self.result_for_candidate()
        self.assertEqual(result["raw"]["gained"], 1)
        self.assertFalse(result["reject"])

    def test_swap(self):
        for i, arm in enumerate("ab"):
            self.groups["noise"][arm]["paired_cases"][i]["errors"] = 1
        result = self.result_for_candidate()
        self.assertEqual(result["regressions"], {"new_policy_release": [3]})
        self.assertEqual(result["policy_controls"]["prevented"], [2])
        self.assertTrue(result["reject"])

    def test_spelling_and_intrusion(self):
        self.rows[1]["hypothesis_text"] = "api"
        self.rows[3]["hypothesis_text"] = "vrooli"
        result = self.result_for_candidate()
        self.assertEqual(result["regressions"]["lost"], [0])
        self.assertEqual(result["regressions"]["new_folded_extra"], [1])
        self.assertNotIn("vrooli", json.dumps(result).lower())

    def test_missing_pair(self):
        self.groups["noise"]["b"]["paired_cases"].pop()
        with self.assertRaises(ValueError):
            self.result_for_candidate()

    def test_missing_near(self):
        self.plan["cases"][1]["reference_text"] = "API"
        with self.assertRaises(ValueError):
            self.result_for_candidate()

    def test_duplicate_record(self):
        self.rows.append(self.rows[0])
        with self.assertRaises(ValueError):
            self.result_for_candidate()
