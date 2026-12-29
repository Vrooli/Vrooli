import copy
import json
import unittest

import test_audio_enrollment_pairs
from audio_checkpoint import select_checkpoint
from audio_enrollment_gate import control_digest


class Checkpoints(unittest.TestCase):
    def setUp(self):
        fixture = test_audio_enrollment_pairs.EnrollmentPairs()
        fixture.setUp()
        self.new = fixture.plan, fixture.rows
        self.old = self.variant("c")
        self.old[1][-3]["channels"][0]["duration"] = .3
        self.contract = dict(pairs={"dev": 1}, control_sha256=control_digest(*self.new))

    def variant(self, letter):
        plan, rows = copy.deepcopy(self.new)
        plan["arms"]["candidate"] = letter * 64
        for row in rows:
            if row["arm"] == "candidate":
                row["route_sha256"] = letter * 64
        return plan, rows

    def score(self, *runs):
        return select_checkpoint(self.contract, self.old, runs or [self.new])

    def test_gain_preserves_previous_words(self):
        result = self.score()
        self.assertEqual(result["selected"], "b"*64)
        self.assertEqual(result["candidates"][0]["gained"], ["overlap"])
        self.assertEqual(result["incumbent"]["pairs_exact"], 0)
        self.assertNotIn("Leave the room", json.dumps(result))

    def test_cannot_trade_away_incumbent_success_for_pair(self):
        for plan, rows in (self.old, self.new):
            rows[0]["channels"][0]["text"] = ""
        self.contract["control_sha256"] = control_digest(*self.new)
        self.new[1][1]["channels"][0]["text"] = ""
        result = self.score()
        row = result["candidates"][0]
        self.assertIsNone(result["selected"])
        self.assertEqual(row["lost"], ["clean"])
        self.assertEqual(row["gate_rejections"], [])

    def test_empty_wrong_speaker_still_rejects_checkpoint(self):
        self.new[1][3]["channels"][0]["score"]["v"] = .8
        result = self.score()
        self.assertIsNone(result["selected"])
        self.assertEqual(result["candidates"][0]["absent_admitted"], ["absent"])

    def test_new_wrong_output_fails_even_if_unflagged(self):
        for plan, rows in (self.old, self.new):
            rows[0]["channels"][0]["text"] = ""
        self.contract["control_sha256"] = control_digest(*self.new)
        self.old[1][1]["channels"][0]["text"] = ""
        self.new[1][1]["channels"][0]["text"] = "Maybe please wait."
        result = self.score()
        self.assertIsNone(result["selected"])
        self.assertEqual(result["candidates"][0]["new_wrong"], ["clean"])

    def test_equal_scores_make_no_arbitrary_choice(self):
        other = self.variant("d")
        result = self.score(self.new, other)
        self.assertEqual(result, self.score(other, self.new))
        self.assertIsNone(result["selected"])
        self.assertEqual(result["tied"], ["b"*64, "d"*64])

    def test_missing_duplicate_and_changed_control_fail_closed(self):
        with self.assertRaises(ValueError):
            select_checkpoint(self.contract, self.old, [])
        for runs in ([self.new, self.new], [self.old]):
            with self.assertRaises(ValueError):
                self.score(*runs)
        self.new[1][0]["channels"][0]["duration"] = 2
        with self.assertRaisesRegex(ValueError, "control changed"):
            self.score()

    def test_mandatory_cases_still_apply(self):
        self.contract["required_cases"] = ["missing"]
        with self.assertRaisesRegex(ValueError, "required cases"):
            self.score()

    def test_same_pair_count_cannot_replace_incumbent(self):
        incumbent = self.variant("c")
        result = select_checkpoint(self.contract, incumbent, [self.new])
        self.assertFalse(result["candidates"][0]["eligible"])
        self.assertIsNone(result["selected"])

    def test_prefer_more_exact_verified_words_when_pairs_tie(self):
        for plan, rows in (self.old, self.new):
            rows[0]["channels"][0]["text"] = ""
        self.old[1][1]["channels"][0]["text"] = ""
        other = self.variant("d")
        other[1][1]["channels"][0]["text"] = ""
        self.contract["control_sha256"] = control_digest(*self.new)
        result = self.score(other, self.new)
        self.assertTrue(all(row["eligible"] for row in result["candidates"]))
        self.assertEqual(result["selected"], "b"*64)

    def test_original_recording_as_incumbent_catches_unflagged_retry(self):
        self.new[1][0]["channels"][0]["text"] = ""
        self.new[1][1]["channels"][0]["text"] = "Maybe please wait."
        self.contract["control_sha256"] = control_digest(*self.new)
        result = select_checkpoint(self.contract, None, iter([self.new]))
        self.assertEqual(result["incumbent"]["route"], "a"*64)
        self.assertEqual(result["incumbent"]["wrong"], 1)
        self.assertEqual(result["candidates"][0]["gate_rejections"], [])
        self.assertEqual(result["candidates"][0]["new_wrong"], ["clean"])
        self.assertIsNone(result["selected"])

    def test_original_comparison_validates_every_control_and_requires_runs(self):
        with self.assertRaises(ValueError):
            select_checkpoint(self.contract, None, iter([]))
        self.old[1][0]["channels"][0]["text"] = "Another command"
        with self.assertRaisesRegex(ValueError, "control changed"):
            select_checkpoint(self.contract, None, iter([self.new, self.old]))

    def test_already_wrong_draft_cannot_drop_correct_content(self):
        for plan, rows in (self.old, self.new):
            rows[0]["channels"][0]["text"] = "Wait now."
        self.old[1][1]["channels"][0]["text"] = "Please wait now."
        self.new[1][1]["channels"][0]["text"] = "Wait now."
        self.contract["control_sha256"] = control_digest(*self.new)
        result = self.score()
        self.assertIsNone(result["selected"])
        candidate = result["candidates"][0]
        self.assertEqual(candidate["gate_rejections"], [])
        self.assertEqual(candidate["coverage_losses"], {"clean": 1})
        self.assertNotIn("Please wait", json.dumps(result))
        # Against the weaker original, the same edit has no loss.
        self.assertEqual(select_checkpoint(self.contract, None, [self.new])["selected"], "b"*64)

    def test_baseline_protects_partial_content_across_challengers(self):
        self.new[1][0]["channels"][0]["text"] = "Please wait now."
        self.new[1][1]["channels"][0]["text"] = "Wait now."
        self.contract["control_sha256"] = control_digest(*self.new)
        other = self.variant("e")
        other[1][1]["channels"][0]["text"] = "Please wait later."
        for runs in ([self.new, other], [other, self.new]):
            result = select_checkpoint(self.contract, None, runs)
            self.assertEqual(result["selected"], "e"*64)
            self.assertEqual(result["candidates"][0]["coverage_losses"], {"clean": 1})

    def test_matrix_records_absent_admission_and_lost_exact_by_profile(self):
        import test_audio_enrollment_gate
        fixture = test_audio_enrollment_gate.EnrollmentGate()
        fixture.setUp()
        fixture.matrix()
        run = fixture.plan, fixture.rows
        fixture.rows[-1]["channels"][0]["score"]["third"] = .6
        result = select_checkpoint(fixture.contract, None, [run])
        candidate = result["candidates"][0]
        changes = candidate["profile_changes"]
        self.assertEqual(changes["profiles"]["third"]["introduced"],
                         [fixture.plan["cases"][-1]["mix_sha256"]])
        self.assertEqual(changes["profiles"]["third"]["targets"], 0)
        self.assertFalse(candidate["eligible"])
        self.assertNotIn("Leave the room", json.dumps(changes))

    def test_matrix_compares_against_the_incumbent(self):
        import test_audio_enrollment_gate
        fixture = test_audio_enrollment_gate.EnrollmentGate()
        fixture.setUp()
        fixture.matrix()
        self.new = fixture.plan, fixture.rows
        self.old = self.variant("c")
        fixture.rows[1]["channels"][0]["text"] = "Wrong words"
        result = select_checkpoint(fixture.contract, self.old, [self.new])
        candidate = result["candidates"][0]
        changes = candidate["profile_changes"]
        self.assertEqual(changes["profiles"]["v"]["lost"],
                         [fixture.plan["cases"][0]["mix_sha256"]])
        self.assertEqual(changes["totals"]["gained"], 0)
        self.assertFalse(candidate["eligible"])
