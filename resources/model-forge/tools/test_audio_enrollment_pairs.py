import json
import unittest
import test_audio_replay
from audio_enrollment_pairs import enrollment_pairs


class EnrollmentPairs(unittest.TestCase):
    def setUp(self):
        fixture = test_audio_replay.SpeakerReplay()
        fixture.setUp()
        self.plan, self.rows = fixture.plan, fixture.rows
        self.plan["aliases"] = {"go": ["go"], "room": ["room"], "wait": ["wait"]}
        first = self.plan["cases"][-1]
        second = dict(first, id="second", enrollment_sha256="d"*64, voice="second",
                      reference=first["other"], other=first["reference"])
        self.plan["cases"].append(second)
        for arm, pin in self.plan["arms"].items():
            parts = [dict(index=i, text=second["reference"], decoded_sha256="c"*64,
                          verified_sha256="c"*64, selection=.6-i*.1, duration=2,
                          score={"second": .7}) for i in range(2)]
            self.rows.append(dict(second, arm=arm, route_sha256=pin, channels=parts))

    def score(self):
        return enrollment_pairs(self.plan, self.rows, expected={"dev": 1})

    def test_both_words_and_both_releases_required(self):
        result = self.score()
        self.assertEqual(result["groups"]["dev"]["wins"], 1)
        self.assertNotIn("Leave the room", json.dumps(result))
        self.rows[-1]["channels"][0]["duration"] = .1
        group = self.score()["groups"]["dev"]
        self.assertEqual(group["candidate_distinct_audio"], 1)
        self.assertEqual(group["candidate_selected_exact"], 1)
        self.assertEqual(group["candidate_exact"], 0)

    def test_rejects_missing_pair_or_wrong_counterpart(self):
        with self.assertRaisesRegex(ValueError, "incomplete dual"):
            enrollment_pairs(self.plan, self.rows, expected={"dev": 2})
        self.plan["cases"][-1]["other"] = "Unrelated."
        with self.assertRaisesRegex(ValueError, "reciprocal"):
            self.score()

    def test_spoken_room_number_and_digits_identify_same_competitor(self):
        self.plan["aliases"].update({"16": ["sixteen", "16"], "60": ["sixty", "60"]})
        a, b = self.plan["cases"][-2:]
        a["reference"] = b["other"] = "Go to room sixty."
        b["reference"] = a["other"] = "Go to room sixteen."
        for row in self.rows[-4:]:
            row["channels"][0]["text"] = "Go to room 16."
        result = self.score()
        self.assertEqual(result["groups"]["dev"]["candidate_opposite_releases"], 1)
        self.assertEqual(result["opposite"]["candidate"], ["overlap"])
        self.rows[-3]["channels"][0]["duration"] = .1
        self.assertEqual(self.score()["opposite"]["candidate"], [])
