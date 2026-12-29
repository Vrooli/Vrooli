import json
import unittest

import test_audio_enrollment_pairs
from audio_enrollment_gate import control_digest, evaluate, replay_contract


class EnrollmentGate(unittest.TestCase):
    def setUp(self):
        fixture = test_audio_enrollment_pairs.EnrollmentPairs()
        fixture.setUp()
        self.plan, self.rows = fixture.plan, fixture.rows
        self.contract = dict(control_sha256=control_digest(self.plan, self.rows), pairs={"dev": 1})

    def score(self):
        return evaluate(self.plan, reversed(self.rows), self.contract)

    def test_gain_and_redacted_report(self):
        result = self.score()
        self.assertTrue(result["passed"])
        self.assertEqual(result["joint_delta"], 1)
        self.assertNotIn("Leave the room", json.dumps(result))

    def test_no_control_drift(self):
        self.plan["thresholds"]["verification_floor"] = .01
        with self.assertRaisesRegex(ValueError, "control changed"):
            self.score()
        self.plan["thresholds"]["verification_floor"] = .4
        self.rows[0]["channels"][0]["text"] = "different"
        with self.assertRaisesRegex(ValueError, "control changed"):
            self.score()

    def test_pair_gain_does_not_excuse_clean_loss_or_absent_release(self):
        self.rows[1]["channels"][0]["text"] = "Wait."
        self.rows[3]["channels"][0]["score"]["v"] = .9
        self.rows[3]["channels"][0]["text"] = "Unwanted."
        result = self.score()
        self.assertEqual(result["joint_delta"], 1)
        self.assertFalse(result["passed"])
        self.assertEqual(result["losses"], ["clean"])
        self.assertIn("absent_release", result["rejections"])

    def test_rival_even_on_previously_incorrect_turn(self):
        self.rows[-3]["channels"][0]["text"] = "Leave the room."
        result = self.score()
        self.assertFalse(result["passed"])
        self.assertEqual(result["opposite_added"], ["overlap"])
        self.assertIn("new_opposite_release", result["rejections"])
        self.assertEqual(result["losses"], [])

    def test_required_correct_even_when_both_arms_miss(self):
        for row in self.rows[:2]:
            row["channels"][0]["text"] = ""
        self.contract["control_sha256"] = control_digest(self.plan, self.rows)
        self.assertTrue(self.score()["passed"])
        self.contract["required_cases"] = ["clean", "absent"]
        result = self.score()
        self.assertFalse(result["passed"])
        self.assertEqual(result["required_failures"], {"clean": "missing_text"})
        self.assertIn("required_case_failed", result["rejections"])
        self.rows[1]["channels"][0]["text"] = "Please wait."
        self.rows[1]["channels"][0]["duration"] = .5
        self.assertEqual(self.score()["required_failures"], {"clean": "duration"})
        self.rows[1]["channels"][0]["duration"] = 2
        self.assertTrue(self.score()["passed"])

    def test_required_absence_must_reject_audio_even_on_empty_decode(self):
        self.contract["required_cases"] = ["absent"]
        self.rows[3]["channels"][0]["score"]["v"] = .9
        result = self.score()
        self.assertFalse(result["passed"])
        self.assertEqual(result["required_failures"], {"absent": "absent_accepted"})
        self.assertNotIn("absent_release", result["rejections"])

    def test_required_wrong_text_redacted_and_value_aliases_respected(self):
        self.contract["required_cases"] = ["clean"]
        self.plan["aliases"]["wait"].append("stay")
        self.contract["control_sha256"] = control_digest(self.plan, self.rows)
        self.rows[1]["channels"][0]["text"] = "Please stay."
        self.assertTrue(self.score()["passed"])
        self.rows[1]["channels"][0]["text"] = "Private material."
        result = self.score()
        self.assertEqual(result["required_failures"], {"clean": "wrong_text"})
        self.assertNotIn("Private material", json.dumps(result))

    def test_invalid_required_cases_are_not_silently_skipped(self):
        for bad in (None, [], "clean", ["missing"], ["clean", "clean"], [{}]):
            with self.subTest(bad=bad), self.assertRaisesRegex(ValueError, "required cases"):
                self.contract["required_cases"] = bad
                self.score()

    def test_shared_replay_preserves_equivalence_without_exporting_words(self):
        self.plan["aliases"]["wait"].append("stay")
        self.rows[1]["channels"][0]["text"] = "Please stay!"
        self.contract["control_sha256"] = control_digest(self.plan, self.rows)
        report = replay_contract(self.plan, self.rows, self.contract)
        clean = next(r for r in report["replay"]["cases"] if r["id"] == "clean")
        self.assertEqual(clean["baseline"]["text_id"], clean["candidate"]["text_id"])
        for private in ("Please", "stay", "wait", "room"):
            self.assertNotIn(private, json.dumps(report))

    def test_available_includes_unselected_channels_and_normalizes_values(self):
        self.plan["aliases"]["wait"].append("stay")
        self.contract["control_sha256"] = control_digest(self.plan, self.rows)
        self.rows[1]["channels"][0]["text"] = "Something else"
        self.rows[1]["channels"][1]["text"] = "Please stay!"
        def clean():
            report = replay_contract(self.plan, self.rows, self.contract)
            return next(r for r in report["replay"]["cases"] if r["id"] == "clean")["candidate"]
        self.assertTrue(clean()["available_match"])
        self.assertFalse(clean()["selected_match"])
        self.rows[1]["channels"][1]["text"] = ""
        self.assertFalse(clean()["available_match"])
        self.rows[1]["channels"][0]["text"] = "Please stay!"
        self.assertTrue(clean()["released_match"])
        self.assertTrue(clean()["available_match"])

    def matrix(self):
        profiles = {"v": "e"*64, "second": "d"*64, "third": "c"*64}
        for case in self.plan["cases"][:3]:
            for voice, digest in profiles.items():
                if any(c["mix_sha256"] == case["mix_sha256"] and c["voice"] == voice
                       for c in self.plan["cases"]):
                    continue
                extra = dict(case, id=case["id"] + "-" + voice, voice=voice,
                             enrollment_sha256=digest, reference=None, other=None)
                self.plan["cases"].append(extra)
                for arm, pin in self.plan["arms"].items():
                    channels = [dict(index=i, text="", selection=.5, score={voice: .1},
                                     duration=2, decoded_sha256="b"*64, verified_sha256="b"*64)
                                for i in range(2)]
                    self.rows.append(dict(extra, arm=arm, route_sha256=pin, channels=channels))
        self.contract.update(profile_matrix=profiles, control_sha256=control_digest(self.plan, self.rows))

    def test_matrix_requires_all_absent_checks_even_when_decoder_is_empty(self):
        self.matrix()
        self.assertTrue(self.score()["passed"])
        self.rows[-1]["channels"][0]["score"]["third"] = .6
        result = self.score()
        self.assertFalse(result["passed"])
        self.assertEqual(result["required_failures"], {"overlap-third": "absent_accepted"})

    def test_matrix_rejects_missing_identity_even_if_control_is_recomputed(self):
        self.matrix()
        self.plan["cases"].pop()
        del self.rows[-2:]
        self.contract["control_sha256"] = control_digest(self.plan, self.rows)
        with self.assertRaisesRegex(ValueError, "profile matrix"):
            self.score()

    def test_matrix_rejects_drift_and_duplicated_enrollment(self):
        self.matrix()
        for bad in [None, {}, [], {"v": "e"*64, "second": "d"*64, "third": "d"*64},
                    dict(self.contract["profile_matrix"], third="a"*64)]:
            with self.subTest(bad=bad), self.assertRaisesRegex(ValueError, "profile matrix"):
                self.contract["profile_matrix"] = bad
                self.score()
