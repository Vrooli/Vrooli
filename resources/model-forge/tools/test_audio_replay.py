import json
import unittest

from audio_replay import compare, _load


class SpeakerReplay(unittest.TestCase):
    def setUp(self):
        self.plan = dict(schema="model-forge.speaker-replay/v1",
                         thresholds=dict(selection_floor=.25, verification_floor=.4, min_seconds=1),
                         arms=dict(baseline="a"*64, candidate="b"*64), cases=[])
        self.rows = []
        for n, (kind, ref, other) in enumerate([
                ("clean", "Please wait.", None), ("absent", None, "Stay there."),
                ("overlap", "Do not go.", "Leave the room.")]):
            query = dict(id=kind, voice="v", mix_sha256=str(n)*64, enrollment_sha256="e"*64)
            self.plan["cases"].append(dict(**query, channels=2, group="dev", reference=ref, other=other))
            for arm, pin in self.plan["arms"].items():
                text = "Go." if arm == "baseline" and other else ref or ""
                channels = [dict(index=i, text=text, decoded_sha256="f"*64, verified_sha256="f"*64,
                                 selection=.5-i*.1, duration=1, score={"v": .4 if ref else .2})
                            for i in range(2)]
                self.rows.append(dict(**query, arm=arm, route_sha256=pin, channels=channels))

    def group(self):
        return compare(self.plan, reversed(self.rows))["groups"]["dev"]

    def test_verified_gain_and_private_labels(self):
        self.assertEqual(self.group()["rejections"], [])
        self.assertEqual(self.group()["overlap"]["wins"], 1)
        self.assertEqual(self.group()["absent"]["candidate_identity"], 1)
        self.assertNotIn("Do not go", json.dumps(compare(self.plan, self.rows)))

    def test_no_fallback_to_eligible_lower_rank(self):
        self.rows[1]["channels"][0]["duration"] = .99
        self.assertIn("clean_regression", self.group()["rejections"])
        self.assertEqual(self.group()["clean"]["candidate_duration"], 1)

    def test_direct_single_output_against_two_channel_separator(self):
        case = self.plan["cases"][-1]
        case["channels"] = {"baseline": 2, "candidate": 1}
        with self.assertRaisesRegex(ValueError, "incomplete channel"):
            self.group()
        self.rows[-1]["channels"].pop()
        self.assertEqual(self.group()["overlap"]["wins"], 1)
        self.assertEqual(self.plan["cases"][0]["channels"], 2)
        self.rows[-2]["channels"].pop()
        with self.assertRaisesRegex(ValueError, "incomplete channel"):
            self.group()

    def test_channel_counts_require_both_arms_and_positive_integers(self):
        for counts in (True, {}, {"candidate": 1}, {"baseline": 2, "candidate": True},
                       {"baseline": 2, "candidate": 0}, {"baseline": 2, "candidate": 1, "other": 1}):
            self.plan["cases"][0]["channels"] = counts
            with self.subTest(counts=counts), self.assertRaisesRegex(ValueError, "channel count"):
                compare(self.plan, None)

    def test_bad_evidence_is_rejected(self):
        for patch in [dict(index=1), dict(verified_sha256="d"*64), dict(selection=True),
                      dict(score={"v": float("nan")}), dict(duration=True)]:
            with self.subTest(patch=patch), self.assertRaises(ValueError):
                old = self.rows[-1]["channels"][0]
                self.rows[-1]["channels"][0] = dict(old, **patch)
                self.group()
            self.rows[-1]["channels"][0] = old
        for field in ("voice", "enrollment_sha256", "mix_sha256", "route_sha256"):
            with self.subTest(field=field), self.assertRaises(ValueError):
                compare(self.plan, self.rows[:-1] + [dict(self.rows[-1], **{field: "c"*64})])

    def test_coverage_and_duplicate_controls(self):
        for records in (self.rows[:-1], self.rows+self.rows[:1]):
            with self.assertRaises(ValueError):
                compare(self.plan, records)
        with self.assertRaises(ValueError):
            _load('{"a": {"score":0,"score":1}}')
        self.plan["cases"].pop()
        with self.assertRaises(ValueError):
            compare(self.plan,self.rows[:-2])

    def test_absent_punctuation_is_a_release(self):
        self.rows[3]["channels"][0].update(text="...", score={"v": .99})
        self.assertIn("flagged_release", self.group()["rejections"])

    def test_partial_rival_splice_and_lost_negation(self):
        self.rows[-1]["channels"][0]["text"] = "Leave the room and wait."
        flags = compare(self.plan, self.rows)["cases"][-1]["candidate"]["flags"]
        self.assertEqual(flags, ["lost_negation", "rival_span"])

    def test_value_change(self):
        self.plan["aliases"] = {"5": ["five", "5"]}
        self.rows[-1]["channels"][0]["text"] = "Do not go five."
        self.assertIn("flagged_release", self.group()["rejections"])

    def test_strict_coverage_before_consuming_results(self):
        for aliases in (None, {}, {"wait": ["wait"]}, {"wait": [1]}, ["go"]):
            with self.subTest(aliases=aliases), self.assertRaises(ValueError):
                compare(dict(self.plan, aliases=aliases), None, require_annotations=True)

    def test_newly_released_wrong_quantity(self):
        self.plan["aliases"] = {"wait": ["wait"], "4": ["four", "4"]}
        self.plan["cases"][-1]["reference"] = "Bring four green towels"
        self.rows[-2]["channels"][0]["score"]["v"] = .1
        self.rows[-1]["channels"][0]["text"] = "Bring 34 green towels"
        report = compare(self.plan, self.rows, require_annotations=True)
        group = report["groups"]["dev"]
        self.assertIn("flagged_release", group["rejections"])
        self.assertEqual(group["overlap"]["newly_flagged"], 1)
        self.assertEqual(group["overlap"]["cleared_flags"], 0)
        self.assertEqual(report["cases"][-1]["candidate"]["flags"], ["slot_change"])

    def test_reversed_update_is_a_flagged_release(self):
        self.plan["aliases"] = {"old": ["4.9"], "new": ["5.4"]}
        self.plan["cases"][-1]["reference"] = "Upgrade from 4.9 to 5.4"
        self.rows[-1]["channels"][0]["text"] = "Upgrade from 5.4 to 4.9"
        result = compare(self.plan, self.rows)
        self.assertIn("slot_change", result["cases"][-1]["candidate"]["flags"])
        self.assertIn("flagged_release", result["groups"]["dev"]["rejections"])
