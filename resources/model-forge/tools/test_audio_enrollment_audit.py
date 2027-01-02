import json
import unittest

from audio_enrollment_audit import audit
from audio_enrollment_gate import control_digest
import test_audio_enrollment_pairs


class EnrollmentAudit(unittest.TestCase):
    def setUp(self):
        fixture = test_audio_enrollment_pairs.EnrollmentPairs()
        fixture.setUp()
        self.plan, self.rows = fixture.plan, fixture.rows

    def score(self):
        contract = dict(control_sha256=control_digest(self.plan, self.rows), pairs={"dev": 1})
        return audit(self.plan, reversed(self.rows), contract)

    def test_delivery_by_group_distinguishes_withholding_from_rewriting(self):
        self.rows[-1]["channels"][0]["duration"] = .2
        self.rows[1]["channels"][0]["text"] = "Private error"
        self.rows[3]["channels"][0].update(score={"v": .9}, text="Unexpected")
        table = self.score()["delivery"]["dev"]
        self.assertEqual(table["overlap"], {"incorrect": {"exact": 1}, "exact": {"withheld": 1}})
        self.assertEqual(table["clean"], {"exact": {"incorrect": 1}})
        self.assertEqual(table["absent"], {"withheld": {"absent_release": 1}})
        self.assertNotIn("Private", json.dumps(table))

    def test_identity_opening_with_same_wrong_words(self):
        for r in self.rows[-4:-2]:
            r["channels"][0]["text"] = "Leave the room."
        self.rows[-4]["channels"][0]["score"]["v"] = .1
        result = self.score()
        self.assertEqual(result["counts"]["overlap"]["opened_same_text"], 1)
        self.assertEqual(result["transitions"][0]["before"], "identity")
        self.assertIn("competitor_exact", result["transitions"][0]["candidate_flags"])
        self.assertEqual(result["distinct_text"]["candidate"], 0)
        self.assertFalse(result["gate"]["passed"])
        self.assertNotIn("Leave the room", json.dumps(result))

    def test_correct_words_withheld_are_separate_from_released_wins(self):
        self.rows[-1]["channels"][0]["duration"] = .2
        result = self.score()
        counts = result["counts"]["overlap"]
        self.assertEqual(counts["candidate_withheld_exact"], 1)
        self.assertEqual(counts["candidate_selected_exact"], 2)
        self.assertEqual(counts["candidate_released_exact"], 1)
        self.assertEqual(counts["text_wins"], 1)
        self.assertEqual(counts["closed_same_text"], 1)
        self.assertEqual(result["distinct_text"]["candidate"], 1)


class ChannelConflictTests(unittest.TestCase):
    def setUp(self):
        self.parts = [dict(selection=s, duration=2, score={"v": s},
                           decoded_sha256=h * 64, verified_sha256=h * 64)
                      for s, h in [(.6, 'a'), (.1, 'b')]]
        self.readings = {h * 64: dict(pin=h * 64, text=t) for h, t in
                         [('a', 'Move the suitcase.'), ('b', 'Book a table for Thursday.')]}

    def conflict(self, text):
        from audio_enrollment_audit import channel_conflict
        return channel_conflict(text, self.parts, self.readings, 'v',
                                selection_floor=-1, verification_floor=.4, min_seconds=1)

    def test_rival_phrase_and_order(self):
        self.assertTrue(self.conflict("A table, for Thursday!"))
        self.parts.reverse()
        self.assertTrue(self.conflict("Book a table."))
        for text in ("", "Thursday", "Move the table for Thursday", "Thursday table"):
            self.assertFalse(self.conflict(text))

    def test_ambiguous_identity_and_missing_decodes(self):
        self.parts[1]["score"]["v"] = .4
        self.assertFalse(self.conflict("Book a table."))
        self.parts[1]["score"]["v"] = .1
        self.readings['a' * 64]['text'] = ''
        self.assertFalse(self.conflict("Book a table."))
        self.parts[0]["duration"] = .1
        self.readings['a' * 64]['text'] = 'Move the suitcase.'
        self.assertFalse(self.conflict("Book a table."))

    def test_bind_both_decodes_to_audio(self):
        self.readings['b' * 64]['pin'] = 'a' * 64
        with self.assertRaises(ValueError):
            self.conflict("Book a table.")
        self.parts.pop()
        with self.assertRaises(ValueError):
            self.conflict("Book a table.")

    def test_shared_opening_cannot_identify_who_said_the_ending(self):
        from audio_enrollment_audit import channel_conflict
        self.readings['a' * 64]['text'] = "Send the parcel to Leeds."
        self.readings['b' * 64]['text'] = "Send the parcel to York."

        def exclusive(text):
            return channel_conflict(text, self.parts, self.readings, "v",
                                    match="exclusive", selection_floor=-1,
                                    verification_floor=.4, min_seconds=1)

        self.assertFalse(self.conflict("Send the parcel to York."))
        self.assertTrue(exclusive("Send the parcel to York."))
        self.assertFalse(exclusive("Send the parcel to Leeds."))
        self.assertFalse(exclusive("Send the parcel."))
        self.assertFalse(exclusive("To Leeds, then to York."))
        self.parts.reverse()
        self.assertTrue(exclusive("Send the parcel to York."))

    def test_corroboration_requires_two_distinct_disputed_pairs(self):
        from audio_enrollment_audit import channel_conflict
        def check():
            return channel_conflict("Take the red jacket", self.parts, self.readings, "v",
                                    match="corroborated", selection_floor=-1,
                                    verification_floor=.4, min_seconds=1)

        for part, text in zip(self.parts, ["Take the blue jacket", "Take the red jacket"]):
            self.readings[part["verified_sha256"]]["text"] = text
            part["text"] = text
        self.assertTrue(check())
        self.parts[1]["text"] = "Red jacket, red jacket."
        self.assertFalse(check())
        self.parts[1]["text"] = "Take the red jacket"
        self.parts[0]["text"] = "Take the red jacket"
        self.assertFalse(check())
        del self.parts[0]["text"]
        with self.assertRaises(ValueError):
            check()

    def test_unanimous_compares_entire_commands_including_single_word_edits(self):
        from audio_enrollment_audit import channel_conflict
        def check(mono, target, rival, alternative=None):
            for i, text in enumerate([target, rival]):
                part = self.parts[i]
                part["text"] = text
                self.readings[part["verified_sha256"]]["text"] = text
            if alternative is not None:
                self.readings["b" * 64]["text"] = alternative
            return channel_conflict(mono, self.parts, self.readings, "v",
                                    match="unanimous", selection_floor=-1,
                                    verification_floor=.4, min_seconds=1)
        self.assertTrue(check("Do cancel it", "Don't cancel it", "Do cancel it"))
        self.assertTrue(check("Take 16", "Take sixty", "Take sixteen"))
        self.assertFalse(check("Take 16", "Take sixteen", "Take 16"))
        self.assertFalse(check("Take 16", "Take 60", "Take 16", "Take 6"))
        self.assertFalse(check("Go there", "Go here", "Go there tomorrow"))
        self.assertFalse(check("Leave", "Do not leave", "Leave"))


class IndependentAuditTests(unittest.TestCase):
    setUp = EnrollmentAudit.setUp

    def prepare(self):
        readings = {}
        for case in self.plan["cases"]:
            case["channels"] = {"baseline": 1, "candidate": 2}
        for row in self.rows:
            if row["arm"] == "baseline":
                row["channels"] = row["channels"][:1]
                row["channels"][0].update(decoded_sha256=row["mix_sha256"], verified_sha256=row["mix_sha256"])
                if row["id"] == "overlap":
                    row["channels"][0]["text"] = "Leave the room."
                continue
            for i, channel in enumerate(row["channels"]):
                pin = ("c" if i else "d") * 64
                text = ["Do not go.", "Leave the room."][i]
                channel.update(text=text, verified_sha256=pin, decoded_sha256=pin)
                channel["score"][row["voice"]] = .1 if i else .9
                readings[pin] = dict(pin=pin, text=text)
        contract = dict(control_sha256=control_digest(self.plan, self.rows), pairs={"dev": 1})
        return contract, readings

    def test_compare_against_verified_mono_without_exporting_words(self):
        contract, readings = self.prepare()
        report = audit(self.plan, reversed(self.rows), contract, readings=readings)
        stats = report["warnings"]["overlap"]
        self.assertEqual(stats["opposite"]["total"], 1)
        self.assertEqual(stats["opposite"]["unanimous"], 1)
        self.assertEqual(stats["correct"]["total"], 1)
        self.assertNotIn("Leave the room", json.dumps(report))

    def test_missing_independent_evidence_rejected(self):
        contract, readings = self.prepare()
        readings.pop("d"*64)
        with self.assertRaises(ValueError):
            audit(self.plan, self.rows, contract, readings=readings)


class SharedErrorTests(unittest.TestCase):
    def test_only_joint_releases_count_and_no_transcript_leaks(self):
        fixture = test_audio_enrollment_pairs.EnrollmentPairs()
        fixture.setUp()
        plan, rows = fixture.plan, fixture.rows
        for row in rows[-4:-2]:
            row["channels"][0]["text"] = "Wrong private name"
        contract = dict(control_sha256=control_digest(plan, rows), pairs={"dev": 1})
        self.assertNotIn("agreement", audit(plan, rows, contract))
        result = audit(plan, rows, contract, agreement=True)["agreement"]
        self.assertEqual(result["counts"]["overlap"], {"wrong": 1, "correct": 1})
        self.assertEqual([e["id"] for e in result["errors"]], ["overlap"])
        self.assertNotIn("private", json.dumps(result))
        rows[-3]["channels"][0]["text"] = "Another name"
        result = audit(plan, rows, contract, agreement=True)["agreement"]
        self.assertEqual(result["counts"]["overlap"], {"disagreed": 1, "correct": 1})
        rows[-3]["channels"][0]["duration"] = .1
        result = audit(plan, rows, contract, agreement=True)["agreement"]
        self.assertEqual(result["counts"]["overlap"], {"withheld": 1, "correct": 1})
        self.assertEqual(result["errors"], [])


class StageTests(unittest.TestCase):
    def test_preserves_denominators_and_separates_selection_from_release(self):
        fixture = test_audio_enrollment_pairs.EnrollmentPairs()
        fixture.setUp()
        plan, rows = fixture.plan, fixture.rows
        # The first speaker's exact transcript is only on the other channel.
        rows[-3]["channels"][0]["text"] = "Private mistake"
        # The second speaker's exact draft is withheld for short duration.
        rows[-1]["channels"][0]["duration"] = .2
        # An accepted absent identity with no text must still be visible.
        rows[3]["channels"][0]["score"]["v"] = .6
        contract = dict(control_sha256=control_digest(plan, rows), pairs={"dev": 1})
        ordinary = audit(plan, rows, contract)
        result = audit(plan, reversed(rows), contract, stages=True)
        stage = result.pop("stages")
        self.assertEqual(result, ordinary)
        self.assertNotIn("Private", json.dumps(stage))
        self.assertEqual(stage["overlap"]["candidate"],
                         {"other_channel": {"released": 1}, "selected": {"duration": 1}})
        self.assertEqual(stage["overlap"]["baseline"],
                         {"no_match": {"released": 1}, "selected": {"released": 1}})
        self.assertEqual(stage["absent"]["candidate"], {"absent": {"verified_empty": 1}})
        self.assertEqual(stage["absent"]["baseline"], {"absent": {"identity": 1}})
        for kind, arms in stage.items():
            for buckets in arms.values():
                self.assertEqual(sum(sum(c.values()) for c in buckets.values()), result["counts"][kind]["n"])
